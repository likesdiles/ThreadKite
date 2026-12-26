#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
dst=.local/packages
mkdir -p "$dst"
tmp=$(mktemp -d "$PWD/.local/source.XXXXXXXX")
src="$tmp/threadline"
node scripts/release-tree.mjs source "$src"
COPYFILE_DISABLE=1 tar --exclude='.DS_Store' --exclude='.env*' --exclude='*.threadline' --exclude='*.key' --exclude='*.pem' --exclude='*.sqlite*' -C "$tmp" -czf "$dst/threadkite-source.tar.gz" threadline
(cd "$dst"; shasum -a 256 threadkite-source.tar.gz > threadkite-source.tar.gz.sha256)
echo "$dst/threadkite-source.tar.gz"
