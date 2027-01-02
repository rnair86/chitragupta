#!/usr/bin/env bash
# Boots an image and probes it. This is one of the two approved direct Typst calls (design 7.3).
# Usage: scripts/smoke.sh <image>
set -euo pipefail
export MSYS_NO_PATHCONV=1 # keep Git Bash from rewriting container paths

image=${1:?usage: scripts/smoke.sh <image>}
repo_root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
port=${SMOKE_PORT:-18080}
name=chitragupta-smoke-$$
volume=chitragupta-smoke-data-$$
fonts=/usr/share/chitragupta/fonts
typst=/usr/local/bin/typst
base=http://127.0.0.1:$port
work=$(mktemp -d)

cleanup() {
	docker rm -f "$name" >/dev/null 2>&1 || true
	docker volume rm -f "$volume" >/dev/null 2>&1 || true
	rm -rf "$work"
}
trap cleanup EXIT

fail() {
	echo "FAIL: $1" >&2
	docker logs "$name" >&2 2>/dev/null || true
	exit 1
}

arch=$(docker image inspect -f '{{.Architecture}}' "$image")
[ "$arch" = "$(docker version -f '{{.Server.Arch}}')" ] || fail "image architecture $arch is not native to this runner"
user=$(docker image inspect -f '{{.Config.User}}' "$image")
[ "$user" = "65532:65532" ] || fail "image user is '$user', want 65532:65532"

docker volume create "$volume" >/dev/null
docker run -d --name "$name" -v "$volume:/data" -p "127.0.0.1:$port:8080" \
	-e "APP_BASE_URL=$base" \
	-e "ADMIN_USERNAME=smokeadmin" \
	-e "ADMIN_PASSWORD=smoke-test-password-123" \
	"$image" >/dev/null

health=
for _ in $(seq 60); do
	health=$(docker inspect -f '{{.State.Health.Status}}' "$name")
	[ "$health" = healthy ] && break
	sleep 0.5
done
[ "$health" = healthy ] || fail "container HEALTHCHECK is '$health'"

# No -o /dev/null: with path conversion off, Windows curl cannot open it.
status() { curl -sS -w '\n%{http_code}' "$@" | tail -n 1; }
[ "$(status "$base/health")" = 200 ] || fail "/health did not return 200"
[ "$(status -H 'Host: evil.test' "$base/")" = 421 ] || fail "a mismatched Host was not rejected with 421"
page=$(curl -fsS "$base/")
[[ $page != *chitragupta-placeholder* ]] || fail "the image serves the placeholder page, not the built SPA"
# Browser tests run on amd64 only, so check on every architecture that the page's scripts are served.
assets=$(grep -oE '"[^"]*_app/immutable/[^"]+\.js"' <<<"$page" | tr -d '"' | sort -u) || fail "the page references no built scripts"
for asset in $assets; do
	[[ $asset == /_app/immutable/* ]] || fail "unexpected script URL in the page: $asset"
	served=$(curl -sS -w '\n%{http_code} %{content_type}' "$base$asset" | tail -n 1)
	[[ ${served%%;*} == "200 text/javascript" ]] || fail "$asset was served as '$served'"
done
ids=$(docker top "$name" -o uid,gid,pid | awk 'NR == 2 { print $1 ":" $2 }')
[ "$ids" = "65532:65532" ] || fail "server runs as $ids, want 65532:65532"

# Measured before any compile, so it reflects the idle server.
sleep 5
idle_ram=$(docker stats --no-stream --format '{{.MemUsage}}' "$name" | cut -d/ -f1 | tr -d ' ')

version=$(docker exec "$name" "$typst" --version)
[[ $version == "typst 0.15.1 "* ]] || fail "unexpected Typst version: $version"

variants=$(docker exec "$name" "$typst" fonts --ignore-system-fonts --ignore-embedded-fonts --font-path "$fonts" --variants |
	awk '/^[^ ]/ && !/[├└│]/ { family = $0 } /Style:/ { sub(/^.*Style: /, ""); print family "|" $0 }')
for family in 'Inter' 'Source Sans 3' 'Source Serif 4' 'IBM Plex Serif' 'Lato'; do
	for style in 'Normal, Weight: 400' 'Italic, Weight: 400' 'Normal, Weight: 700' 'Italic, Weight: 700'; do
		grep -qF -- "$family|$style," <<<"$variants" || fail "missing font variant: $family $style"
	done
done

fixture='= Fictional fixture
#for family in ("Inter", "Source Sans 3", "Source Serif 4", "IBM Plex Serif", "Lato") [
  #set text(font: family, fallback: false)
  Ada Example, *engineer*, _writer_, *_both_*.
]'

# compile <output-name> [docker exec options...] -- [typst options...]
# Writing into /data also proves the volume is writable by the image user.
compile() {
	local out=$1
	shift
	local exec_options=()
	while [ "$1" != -- ]; do
		exec_options+=("$1")
		shift
	done
	shift
	sleep 1.1 # an ignored timestamp must not match by landing in the same second
	docker exec -i "${exec_options[@]}" "$name" "$typst" compile --ignore-system-fonts --font-path "$fonts" "$@" - "/data/$out" \
		<<<"$fixture" 2>"$work/typst.log" || fail "Typst compile failed: $(cat "$work/typst.log")"
	if grep -q 'unknown font family' "$work/typst.log"; then
		fail "Typst could not find a bundled font: $(cat "$work/typst.log")"
	fi
	# Streamed as tar so no host path crosses into the Docker CLI.
	docker cp "$name:/data/$out" - | tar -x -C "$work"
}

compile flag-a.pdf -- --creation-timestamp 1000000000
compile flag-a2.pdf -- --creation-timestamp 1000000000
compile flag-b.pdf -- --creation-timestamp 1500000000
compile env-a.pdf -e SOURCE_DATE_EPOCH=1000000000 --
compile env-b.pdf -e SOURCE_DATE_EPOCH=1500000000 --

[ "$(head -c 5 "$work/flag-a.pdf")" = '%PDF-' ] || fail "the compile did not produce a PDF"
cmp -s "$work/flag-a.pdf" "$work/flag-a2.pdf" || fail "--creation-timestamp does not give byte-identical output"
if cmp -s "$work/flag-a.pdf" "$work/flag-b.pdf"; then
	fail "--creation-timestamp has no effect on the output"
fi
if cmp -s "$work/env-a.pdf" "$work/flag-a.pdf" && cmp -s "$work/env-b.pdf" "$work/flag-b.pdf"; then
	source_date_epoch="supported (same bytes as the flag)"
else
	source_date_epoch="not equivalent to the flag"
fi

# Phase 12 standalone cover-letter compile probe (design §14.2, independent of MCP tools).
mkdir -p "$work/cover-letter-probe"
cp "$repo_root/backend/templates/cover-letter-classic/main.typ" "$work/cover-letter-probe/main.typ"
cp "$repo_root/docs/contracts/fixtures/template-data.v1/cover-letter-data.json" "$work/cover-letter-probe/data.json"
cp "$repo_root/docs/contracts/fixtures/template-data.v1/cover-letter-theme.json" "$work/cover-letter-probe/theme.json"
chmod 755 "$work/cover-letter-probe"
chmod 644 "$work/cover-letter-probe/main.typ" "$work/cover-letter-probe/data.json" "$work/cover-letter-probe/theme.json"
tar -c -C "$work" cover-letter-probe | docker cp - "$name:/data"
docker exec "$name" "$typst" compile \
	--root /data/cover-letter-probe \
	--ignore-system-fonts --ignore-embedded-fonts \
	--font-path "$fonts" \
	--creation-timestamp 1000000000 \
	/data/cover-letter-probe/main.typ /data/cover-letter.pdf \
	2>"$work/cover-letter.log" || fail "Cover-letter Typst compile failed: $(cat "$work/cover-letter.log")"
if grep -q 'unknown font family' "$work/cover-letter.log"; then
	fail "Cover-letter compile could not find a bundled font: $(cat "$work/cover-letter.log")"
fi
docker cp "$name:/data/cover-letter.pdf" - | tar -x -C "$work"
[ "$(head -c 5 "$work/cover-letter.pdf")" = '%PDF-' ] || fail "cover-letter compile did not produce a PDF"
tail -c 64 "$work/cover-letter.pdf" | tr '\r\n' '  ' | grep -aqE 'startxref +[0-9]+ +%%EOF *$' || fail "cover-letter PDF does not end with startxref and %%EOF"
cover_letter_bytes=$(wc -c <"$work/cover-letter.pdf" | tr -d ' ')

# Phase 5 MCP smoke checks (design §12.4): seed must run before any admin create-user.
docker exec "$name" /usr/local/bin/chitragupta seed >/dev/null || fail "seed command failed"
docker exec -i "$name" /usr/local/bin/chitragupta admin create-user smokeuser <<<'smoke-user-password-123' >/dev/null || fail "admin create-user failed"
mcp_token=$(docker exec "$name" /usr/local/bin/chitragupta admin create-token smokeuser --scopes read,documents:write --print) || fail "admin create-token failed"
[[ $mcp_token == cgt_* ]] || fail "admin create-token did not emit a cgt_ token"

mcp_init='{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"1.0"}}}'
mcp_list='{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}'
mcp_get_profile='{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get_profile","arguments":{}}}'

[ "$(status -X GET "$base/mcp")" = 405 ] || fail "GET /mcp did not return 405"
[ "$(status -X POST -H 'Host: evil.test' -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -d "$mcp_init" "$base/mcp")" = 421 ] || fail "mismatched Host POST /mcp did not return 421"
[ "$(status -X POST -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -d "$mcp_init" "$base/mcp")" = 401 ] || fail "unauthenticated POST /mcp did not return 401"
[ "$(status -X POST -H 'Origin: http://evil.test' -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -H "Authorization: Bearer $mcp_token" -d "$mcp_init" "$base/mcp")" = 403 ] || fail "bad Origin POST /mcp did not return 403"

init_out=$(curl -fsS -X POST -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -H "Authorization: Bearer $mcp_token" -d "$mcp_init" "$base/mcp") || fail "MCP initialize failed"
grep -q '"protocolVersion"' <<<"$init_out" || fail "MCP initialize response missing protocolVersion"

list_out=$(curl -fsS -X POST -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -H "Authorization: Bearer $mcp_token" -d "$mcp_list" "$base/mcp") || fail "MCP tools/list failed"
grep -q '"get_profile"' <<<"$list_out" || fail "MCP tools/list missing get_profile"

profile_out=$(curl -fsS -X POST -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -H "Authorization: Bearer $mcp_token" -d "$mcp_get_profile" "$base/mcp") || fail "MCP get_profile failed"
grep -q '"view":"full"' <<<"$profile_out" || fail "MCP get_profile missing full view"

# Phase 7 journey, as the seeded fictional user demo (the smokeuser profile above is empty): live IDs from get_profile
# feed save_resume, render_document renders it, and the signed link serves a PDF.
journey_token=$(docker exec "$name" /usr/local/bin/chitragupta admin create-token demo --scopes read,documents:write --print) || fail "admin create-token for demo failed"
[[ $journey_token == cgt_* ]] || fail "admin create-token for demo did not emit a cgt_ token"
# An MCP reply is plain JSON or one SSE event; keep the JSON either way.
mcp_call() {
	curl -fsS -X POST -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' -H "Authorization: Bearer $journey_token" -d "$1" "$base/mcp" | awk '/^data: /{sub(/^data: /,""); print; next} /^\{/{print}'
}
tool_call() { # <id> <tool> <arguments-json>
	jq -cn --argjson id "$1" --arg name "$2" --argjson args "$3" '{jsonrpc:"2.0",id:$id,method:"tools/call",params:{name:$name,arguments:$args}}'
}

profile_out_json=$(mcp_call "$mcp_get_profile") || fail "MCP get_profile as demo failed"
summary_id=$(jq -r '.result.structuredContent.basics.summary_variants[0].id // empty' <<<"$profile_out_json")
section_json=$(jq -c '[.result.structuredContent.sections[] | select((.entries | length) > 0)][0] // empty' <<<"$profile_out_json")
[ -n "$section_json" ] || fail "get_profile returned no section with entries"
save_args=$(jq -c --arg summary "$summary_id" '{
	schema_version: 1,
	title: "Smoke resume",
	content: ({sections: [{section_id: .id, entries: [{entry_id: .entries[0].id}]}]}
		+ (if $summary == "" then {} else {summary_variant_id: $summary} end))
}' <<<"$section_json")
save_out=$(mcp_call "$(tool_call 4 save_resume "$save_args")") || fail "MCP save_resume failed"
[ "$(jq -r '.result.isError // false' <<<"$save_out")" = false ] || fail "save_resume returned an error: $(jq -c '.result.structuredContent' <<<"$save_out")"
document_id=$(jq -r '.result.structuredContent.document.id' <<<"$save_out")
[ -n "$document_id" ] && [ "$document_id" != null ] || fail "save_resume returned no document_id"

render_out=$(mcp_call "$(tool_call 5 render_document "$(jq -cn --arg d "$document_id" '{document_id:$d}')")") || fail "MCP render_document failed"
[ "$(jq -r '.result.isError // false' <<<"$render_out")" = false ] || fail "render_document returned an error: $(jq -c '.result.structuredContent' <<<"$render_out")"
download_url=$(jq -r '.result.structuredContent.download_url' <<<"$render_out")
[[ $download_url == "$base"/dl/* ]] || fail "download_url is not a signed link on the base URL" # never print it: the link is a credential
# Redirects instead of -o/-D: with path conversion off, Windows curl cannot open a /tmp path.
curl -fsS -i "$download_url" >"$work/dl.raw" || fail "fetching the signed link failed"
# One response: split the headers from the body at the first blank line, by byte offset.
# n counts the header bytes up to and including the blank line (lines end in CRLF; tr keeps the byte count and spares awk the CRs).
header_bytes=$(head -c 8192 "$work/dl.raw" | tr '\r' '~' | LC_ALL=C awk '{ n += length($0) + 1 } $0 == "~" { print n; exit }')
[ -n "$header_bytes" ] || fail "the signed link response has no header block"
head -c "$header_bytes" "$work/dl.raw" >"$work/dl.headers"
tail -c +"$((header_bytes + 1))" "$work/dl.raw" >"$work/dl.pdf"
head -n 1 "$work/dl.headers" | grep -q ' 200' || fail "the signed link did not return 200: $(head -n 1 "$work/dl.headers")"
[ "$(head -c 4 "$work/dl.pdf")" = '%PDF' ] || fail "the signed link did not serve a PDF"
# A complete PDF ends with startxref, the cross-reference offset and %%EOF; a truncated body does not.
tail -c 64 "$work/dl.pdf" | tr '\r\n' '  ' | grep -aqE 'startxref +[0-9]+ +%%EOF *$' || fail "the served PDF does not end with startxref and %%EOF (truncated?)"
grep -qiE '^content-type: application/pdf[[:space:]]*(;.*)?$' "$work/dl.headers" || fail "the signed link is not served as application/pdf"
grep -qiE '^content-disposition: inline[[:space:]]*(;.*)?$' "$work/dl.headers" || fail "the signed link is not served inline"
expected_sha=$(jq -r '.result.structuredContent.sha256' <<<"$render_out")
[ "$(sha256sum "$work/dl.pdf" | cut -d' ' -f1)" = "$expected_sha" ] || fail "the served PDF does not match the reported sha256"
# Change the first payload character: the last signature character holds padding bits that a decoder may ignore.
link_token=${download_url##*/dl/}
[ "${link_token:0:1}" = A ] && swap=B || swap=A
tampered=$base/dl/$swap${link_token:1}
[ "$(status "$tampered")" = 404 ] || fail "a tampered signed link was not rejected with 404"
pdf_bytes=$(wc -c <"$work/dl.pdf" | tr -d ' ')
[ "$pdf_bytes" = "$(jq -r '.result.structuredContent.size_bytes' <<<"$render_out")" ] || fail "the served PDF size does not match the reported size_bytes"

# Measured after the render, so it shows what one compile leaves behind (the idle figure above excludes it).
sleep 2
after_ram=$(docker stats --no-stream --format '{{.MemUsage}}' "$name" | cut -d/ -f1 | tr -d ' ')

report="### Smoke test: linux/$arch

| Check | Result |
| --- | --- |
| HEALTHCHECK and \`/health\` | healthy, 200 |
| Mismatched \`Host\` | 421 |
| Server UID:GID | $ids |
| Typst | $version |
| PDF from bundled fonts | ok, 5 families in 4 styles |
| \`--creation-timestamp\` | byte-identical for one value, differs between values |
| \`SOURCE_DATE_EPOCH\` | $source_date_epoch |
| Cover letter (\`cover-letter-classic\`) | ok, $cover_letter_bytes-byte PDF (\`%PDF-\` .. \`%%EOF\`) |
| MCP HTTP gates | 401 unauth, 403 bad Origin, 405 GET, 421 bad Host |
| MCP \`initialize\`, \`tools/list\`, \`get_profile\` | 200 with \`get_profile\` full view (CLI token, no Origin) |
| MCP \`save_resume\` then \`render_document\` | signed link, $pdf_bytes-byte PDF, sha256 matches |
| Signed link \`/dl/<token>\` | 200, \`%PDF\`, \`application/pdf\`, inline; tampered link 404 |
| Idle RAM (\`docker stats\`) | $idle_ram |
| RAM after one render (\`docker stats\`) | $after_ram |"
echo "$report"
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
	echo "$report" >>"$GITHUB_STEP_SUMMARY"
fi
