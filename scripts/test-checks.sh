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

mkdir -p "$tmp/pack/top/go"
printf 'binary\n' >"$tmp/pack/gitleaks"
printf 'rule\n' >"$tmp/pack/top/go/rule.yaml"
(cd "$tmp/pack" && tar -czf ../gitleaks.tar.gz gitleaks && tar -czf ../rules.tar.gz top)
for entry in 'gitleaks gitleaks.tar.gz gitleaks' 'opengrep asset opengrep' 'opengrep-rules rules.tar.gz go/rule.yaml'; do
	# shellcheck disable=SC2086
	set -- $entry
	sum=$(sha256sum <"$tmp/$2" | cut -d' ' -f1)
	echo "$1 $sum file://$tmp_url/$2" >"$tmp/build/scanners.lock"
	sh "$tmp/build/fetch.sh" "$1" "$tmp/$1-good" amd64 >/dev/null || fail "$1: a correct checksum was rejected"
	[ -f "$tmp/$1-good/$3" ] || fail "$1: $3 was not installed"

	echo "$1 $bad file://$tmp_url/$2" >"$tmp/build/scanners.lock"
	if sh "$tmp/build/fetch.sh" "$1" "$tmp/$1-bad" amd64 >"$tmp/log" 2>&1; then
		fail "$1: a wrong checksum was accepted"
	fi
	grep -q 'checksum mismatch' "$tmp/log" || fail "$1: fetch failed for a reason other than the checksum"
	[ ! -e "$tmp/$1-bad" ] || fail "$1: a download with a wrong checksum was installed"
done
if sh "$tmp/build/fetch.sh" gitleaks "$tmp/arm" arm64 >"$tmp/log" 2>&1; then
	fail "an unlocked scanner architecture was accepted"
fi
grep -q 'no gitleaks build locked' "$tmp/log" || fail "the architecture error was not reported"
if sh "$tmp/build/fetch.sh" opengrep-rules "$tmp/rules-arch" nonsense >"$tmp/log" 2>&1; then
	fail "an invalid architecture was accepted for the rules"
fi
if sh "$tmp/build/fetch.sh" nosuchkind "$tmp/unknown" >"$tmp/log" 2>&1; then
	fail "an unknown kind was accepted"
fi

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
