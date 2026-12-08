#!/bin/sh
# Downloads the pinned build assets for Docker, CI and development.
# Usage: build/fetch.sh <typst|fonts> <target-dir> [amd64|arm64]
set -eu

usage() {
	echo "usage: $0 <typst|fonts> <target-dir> [amd64|arm64]" >&2
	exit 2
}

[ $# -ge 2 ] || usage
kind=$1
target=$2
locks=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

download() { # url file
	curl -fsSL --retry 3 --retry-delay 2 -o "$2" "$1"
}

verify() { # file sha256 name
	actual=$(sha256sum <"$1" | cut -d' ' -f1)
	if [ "$actual" != "$2" ]; then
		echo "checksum mismatch for $3: expected $2, got $actual" >&2
		exit 1
	fi
}

install_file() { # source destination mode
	mkdir -p "$(dirname -- "$2")"
	cp "$1" "$2"
	chmod "$3" "$2"
}

fetch_typst() {
	arch=${1:-$(uname -m)}
	case $arch in
	x86_64) arch=amd64 ;;
	aarch64) arch=arm64 ;;
	esac
	found=
	# "|| [ -n ... ]" keeps a last line that has no trailing newline.
	while read -r lock_arch sha dest url || [ -n "$lock_arch" ]; do
		[ "$lock_arch" = "$arch" ] || continue
		found=yes
		download "$url" "$tmp/typst.tar.xz"
		verify "$tmp/typst.tar.xz" "$sha" "$url"
		mkdir "$tmp/typst"
		tar -xJf "$tmp/typst.tar.xz" -C "$tmp/typst" --strip-components=1
		install_file "$tmp/typst/typst" "$target/$dest" 755
		install_file "$tmp/typst/LICENSE" "$target/LICENSE" 644
		install_file "$tmp/typst/NOTICE" "$target/NOTICE" 644
	done <"$locks/typst.lock"
	if [ -z "$found" ]; then
		echo "no Typst build locked for architecture: $arch" >&2
		exit 1
	fi
}

fetch_fonts() {
	count=0
	while read -r sha dest url member archive_sha || [ -n "$sha" ]; do
		case $sha in '' | '#'*) continue ;; esac
		if [ -z "$member" ]; then
			download "$url" "$tmp/file"
		else
			archive=$tmp/$archive_sha.zip
			if [ ! -f "$archive" ]; then
				download "$url" "$archive"
				verify "$archive" "$archive_sha" "$url"
			fi
			unzip -p "$archive" "$member" >"$tmp/file"
		fi
		verify "$tmp/file" "$sha" "$dest"
		install_file "$tmp/file" "$target/$dest" 644
		count=$((count + 1))
	done <"$locks/fonts.lock"
	if [ "$count" -eq 0 ]; then
		echo "fonts.lock lists no files" >&2
		exit 1
	fi
	echo "fetched $count font files into $target"
}

case $kind in
typst) fetch_typst "${3:-}" ;;
fonts) fetch_fonts ;;
*) usage ;;
esac
