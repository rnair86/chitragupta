#!/bin/sh
# Proves that the checksum, notices and coverage checks fail on bad input. Needs curl and go; no network.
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

# profile <covered> <missed> [package...]: one block of each kind per package.
profile() {
	covered=$1
	missed=$2
	shift 2
	echo 'mode: atomic'
	for package in "$@"; do
		echo "github.com/rnair86/chitragupta/backend/$package/a.go:1.1,2.2 $covered 1"
		echo "github.com/rnair86/chitragupta/backend/$package/a.go:3.1,4.2 $missed 0"
	done
}
listed='cmd/chitragupta internal/adapters/argon2 internal/adapters/sqlite internal/adapters/typst internal/app internal/domain internal/sandbox internal/transport/http internal/transport/mcp'
# The script reads the packages to expect from the checkout it sits in, so it gets a small one.
module="$tmp/checkout/backend"
mkdir -p "$tmp/checkout/scripts" "$module"
cp "$root/scripts/check-coverage.sh" "$tmp/checkout/scripts/"
printf 'module github.com/rnair86/chitragupta/backend\n\ngo 1.27\n' >"$module/go.mod"
# source_file <package> <declaration>
source_file() {
	mkdir -p "$module/$1"
	printf 'package p\n\n%s\n' "$2" >"$module/$1/a.go"
}
for package in $listed cmd/gen-openapi; do
	source_file "$package" 'func F() { println() }'
done
# No statements, so no profile can name it.
source_file internal/types 'type T struct{}'
coverage() {
	sh "$tmp/checkout/scripts/check-coverage.sh" "$tmp/profile" >"$tmp/log" 2>&1
}

# shellcheck disable=SC2086
profile 95 5 $listed >"$tmp/profile"
coverage || fail "a profile at every minimum was rejected"
# shellcheck disable=SC2086
{
	profile 95 5 $listed
	echo 'github.com/rnair86/chitragupta/backend/cmd/gen-openapi/main.go:1.1,2.2 1000 0'
} >"$tmp/profile"
coverage || fail "an excluded package counted against the total"
# shellcheck disable=SC2086
{
	profile 96 4 $listed | sed '/internal\/domain\//d'
	profile 94 6 internal/domain | sed 1d
} >"$tmp/profile"
if coverage; then fail "a package below its minimum was accepted"; fi
grep -q 'FAIL internal/domain .*94.00%.*minimum 95%' "$tmp/log" || fail "the low package was not named"
# shellcheck disable=SC2086
profile 89 11 $listed >"$tmp/profile"
if coverage; then fail "a total below its minimum was accepted"; fi
grep -q 'FAIL total .*minimum 90%' "$tmp/log" || fail "the low total was not reported"
# shellcheck disable=SC2086
{
	profile 99 1 $listed
	profile 74 26 internal/adapters/new | sed 1d
} >"$tmp/profile"
if coverage; then fail "a new package below the default minimum was accepted"; fi
grep -q 'FAIL internal/adapters/new .*minimum 75%' "$tmp/log" || fail "the new package was not named"
profile 100 0 internal/domain >"$tmp/profile"
if coverage; then fail "a profile without the listed packages was accepted"; fi
grep -q 'internal/app has a minimum but is not in the profile' "$tmp/log" || fail "the missing package was not named"
for content in '' 'mode: atomic' 'nothing here'; do
	printf '%s\n' "$content" >"$tmp/profile"
	if coverage; then fail "a profile holding '$content' was accepted"; fi
done
: >"$tmp/profile"
if coverage; then fail "an empty profile was accepted"; fi
rm "$tmp/profile"
if coverage; then fail "a missing profile was accepted"; fi

# From here on the checkout holds a package the profiles above did not need.
# shellcheck disable=SC2086
profile 95 5 $listed >"$tmp/profile"
mv "$module/go.mod" "$tmp/go.mod"
if coverage; then fail "a checkout whose packages cannot be listed was accepted"; fi
mv "$tmp/go.mod" "$module/go.mod"
coverage || fail "a package without statements was expected in the profile"
source_file internal/adapters/new 'func F() { println() }'
if coverage; then fail "a profile without a new package was accepted"; fi
grep -q 'internal/adapters/new has statements but is not in the profile' "$tmp/log" || fail "the absent package was not named"

echo "checksum, notices and coverage checks reject bad input"
