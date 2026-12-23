#!/bin/sh
# Fails when a Go coverage profile is below a package's minimum or the total minimum.
# Each package is measured by its own tests, so the profile must come from a run without -coverpkg.
# A package of the checkout that has statements and is absent from the profile fails too.
# Usage: scripts/check-coverage.sh <profile>. Needs go.
set -eu

[ $# -eq 1 ] || {
	echo "usage: $0 <profile>" >&2
	exit 2
}

backend=$(CDPATH='' cd -- "$(dirname -- "$0")/../backend" && pwd -P)
export backend
# Each package with its source files, under the build constraints of this platform.
packages=$(cd "$backend" && go list -f '{{.ImportPath}}{{range .GoFiles}} {{.}}{{end}}{{range .CgoFiles}} {{.}}{{end}}' ./...)

# A missing or unreadable profile stops here: awk exits non-zero on it.
printf '%s\n' "$packages" | awk '
BEGIN {
	prefix = "github.com/rnair86/chitragupta/backend/"
	total_min = 90
	new_package_min = 75
	min["cmd/chitragupta"] = 85
	min["internal/adapters/argon2"] = 90
	min["internal/adapters/sqlite"] = 76
	min["internal/adapters/typst"] = 85
	min["internal/app"] = 95
	min["internal/domain"] = 95
	min["internal/sandbox"] = 20
	min["internal/transport/http"] = 85
	min["internal/transport/mcp"] = 85
	# Not measured and left out of the total.
	skip["cmd/gen-openapi"]
	skip["internal/sandbox/testhelper"]
	skip["internal/transport/http/web"]
	skip["seeddata"]
	skip["templates"]
}
# Standard input is the package list, then comes the profile.
FILENAME == "-" {
	if (index($1, prefix) == 1) sources[substr($1, length(prefix) + 1)] = $0
	next
}
FNR == 1 {
	if ($1 != "mode:") { bad = "not a coverage profile"; exit }
	next
}
{
	if (NF != 3 || index($1, prefix) != 1) { bad = "unexpected line " FNR ": " $0; exit }
	statements[$1] = $2
	if ($3 > 0) hit[$1] = 1
}
END {
	if (bad != "") {
		print "coverage check: " bad > "/dev/stderr"
		exit 1
	}
	for (block in statements) {
		package = substr(block, length(prefix) + 1)
		sub(/\/[^\/]*$/, "", package)
		if (package in skip) continue
		all[package] += statements[block]
		sum += statements[block]
		if (block in hit) {
			covered[package] += statements[block]
			sum_covered += statements[block]
		}
	}
	if (sum == 0) {
		print "coverage check: the profile holds no statements" > "/dev/stderr"
		exit 1
	}
	for (package in min) {
		if (!(package in all)) {
			print "coverage check: " package " has a minimum but is not in the profile" > "/dev/stderr"
			failed = 1
		}
	}
	# The profile says nothing about a package it does not name, so ask the checkout.
	for (package in sources) {
		listed++
		if (package in skip || package in all || package in min) continue
		if (has_statements(package)) {
			print "coverage check: " package " has statements but is not in the profile" > "/dev/stderr"
			failed = 1
		}
	}
	if (!listed) {
		print "coverage check: the checkout lists no packages" > "/dev/stderr"
		exit 1
	}
	# Sorted, so two runs read the same.
	for (package in all) names[++count] = package
	for (i = 2; i <= count; i++) {
		name = names[i]
		for (j = i - 1; j >= 1 && names[j] > name; j--) names[j + 1] = names[j]
		names[j + 1] = name
	}
	for (i = 1; i <= count; i++) {
		package = names[i]
		check(package, covered[package], all[package], (package in min) ? min[package] : new_package_min)
	}
	check("total", sum_covered, sum, total_min)
	exit failed
}
# A package of declarations only never appears in a profile. The cover tool tells them apart: it
# adds a counter for every block of statements.
function has_statements(package,    fields, n, i, command, line, found) {
	n = split(sources[package], fields, " ")
	for (i = 2; i <= n; i++) {
		command = "go tool cover -mode=set -var=CovProbe \"$backend/" package "/" fields[i] "\""
		while ((command | getline line) > 0)
			if (index(line, "CovProbe.Count[")) found = 1
		if (close(command) != 0) {
			print "coverage check: could not read " package "/" fields[i] > "/dev/stderr"
			failed = 1
		}
	}
	return found
}
function check(name, got, of, floor,    line) {
	line = sprintf("%-30s %6.2f%% (%d/%d), minimum %d%%", name, 100 * got / of, got, of, floor)
	# Whole numbers on both sides, so a package exactly at its minimum passes.
	if (100 * got >= floor * of) {
		print "ok   " line
	} else {
		print "FAIL " line > "/dev/stderr"
		failed = 1
	}
}
' - "$1"
