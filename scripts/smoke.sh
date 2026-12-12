#!/usr/bin/env bash
# Boots an image and probes it. This is one of the two approved direct Typst calls (design 7.3).
# Usage: scripts/smoke.sh <image>
set -euo pipefail
export MSYS_NO_PATHCONV=1 # keep Git Bash from rewriting container paths

image=${1:?usage: scripts/smoke.sh <image>}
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
| Idle RAM (\`docker stats\`) | $idle_ram |"
echo "$report"
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
	echo "$report" >>"$GITHUB_STEP_SUMMARY"
fi
