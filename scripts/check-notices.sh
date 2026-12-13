#!/bin/sh
# Fails when a Go binary links a module that THIRD_PARTY_NOTICES does not mention.
# Usage: scripts/check-notices.sh <binary> [notices-file]
set -eu

binary=$1
notices=${2:-$(dirname -- "$0")/../THIRD_PARTY_NOTICES}
info=$(go version -m "$binary")

# A binary without build info would otherwise pass with nothing to check.
if ! printf '%s\n' "$info" | grep -q '^[[:space:]]path[[:space:]]'; then
	echo "no Go build info in $binary" >&2
	exit 1
fi

# "=>" lines name a replacement module; local directory replacements are not modules.
modules=$(printf '%s\n' "$info" | awk '($1 == "dep" || $1 == "=>") && $2 !~ /^[.\/]/ && $2 !~ /^[A-Za-z]:/ { print $2 }')

missing=0
for module in $modules; do
	# Only an entry heading, "<module> (<license>)", counts; a mention in prose does not.
	if ! awk -v m="$module" '$1 == m && $2 ~ /^\(/ && /\)[[:space:]]*$/ { found = 1 } END { exit !found }' "$notices"; then
		echo "linked module missing from $notices: $module" >&2
		missing=1
	fi
done
[ "$missing" -eq 0 ] || exit 1
echo "all linked Go modules are listed in the notices"
