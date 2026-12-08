#!/bin/sh
# Proves that the checksum and notices checks fail on bad input. Needs curl and go; no network.
set -eu

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
# Git Bash needs the Windows form of the path for file:// URLs.
tmp_url=$(cd "$tmp" && (pwd -W 2>/dev/null || pwd))

fail() {
	echo "FAIL: $1" >&2
	exit 1
}

mkdir "$tmp/build"
cp "$root/build/fetch.sh" "$tmp/build/"
printf 'asset\n' >"$tmp/asset"
good=$(sha256sum <"$tmp/asset" | cut -d' ' -f1)
bad=0000000000000000000000000000000000000000000000000000000000000000

echo "$good  ok.txt  file://$tmp_url/asset" >"$tmp/build/fonts.lock"
sh "$tmp/build/fetch.sh" fonts "$tmp/good" >/dev/null || fail "a correct checksum was rejected"

echo "$bad  bad.txt  file://$tmp_url/asset" >"$tmp/build/fonts.lock"
if sh "$tmp/build/fetch.sh" fonts "$tmp/bad" >"$tmp/log" 2>&1; then
	fail "a wrong checksum was accepted"
fi
grep -q 'checksum mismatch' "$tmp/log" || fail "fetch failed for a reason other than the checksum"
[ ! -e "$tmp/bad/bad.txt" ] || fail "a file with a wrong checksum was installed"

printf '%s  last.txt  file://%s/asset' "$bad" "$tmp_url" >"$tmp/build/fonts.lock"
if sh "$tmp/build/fetch.sh" fonts "$tmp/unterminated" >"$tmp/log" 2>&1; then
	fail "a lock line without a trailing newline was skipped"
fi
grep -q 'checksum mismatch' "$tmp/log" || fail "the unterminated lock line was not checked"

mkdir -p "$tmp/mod/dep"
printf 'module example.test/app\n\ngo 1.27\n\nrequire example.test/dep v0.0.0\n\nreplace example.test/dep => ./dep\n' >"$tmp/mod/go.mod"
printf 'package main\n\nimport "example.test/dep"\n\nfunc main() { dep.Do() }\n' >"$tmp/mod/main.go"
printf 'module example.test/dep\n\ngo 1.27\n' >"$tmp/mod/dep/go.mod"
printf 'package dep\n\nfunc Do() {}\n' >"$tmp/mod/dep/dep.go"
(cd "$tmp/mod" && GOWORK=off GOFLAGS= go build -o app .)

printf 'nothing here\nexample.test/dependency\n' >"$tmp/notices"
if sh "$root/scripts/check-notices.sh" "$tmp/mod/app" "$tmp/notices" >/dev/null 2>&1; then
	fail "an unlisted linked module was accepted"
fi
echo 'Another component, which also uses example.test/dep (see above).' >>"$tmp/notices"
if sh "$root/scripts/check-notices.sh" "$tmp/mod/app" "$tmp/notices" >/dev/null 2>&1; then
	fail "a mention in prose was accepted as a notice entry"
fi
echo 'example.test/dep (used by the renderer) is optional.' >>"$tmp/notices"
if sh "$root/scripts/check-notices.sh" "$tmp/mod/app" "$tmp/notices" >/dev/null 2>&1; then
	fail "prose that starts with a module path was accepted as a notice entry"
fi
echo '  example.test/dep (MIT)' >>"$tmp/notices"
sh "$root/scripts/check-notices.sh" "$tmp/mod/app" "$tmp/notices" >/dev/null || fail "a listed module was rejected"

echo "checksum and notices checks reject bad input"
