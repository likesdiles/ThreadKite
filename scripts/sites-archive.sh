#!/bin/sh
# Build the independent systemd relay, without any live sites or credentials.
set -eu
cd "$(dirname "$0")/.."
mkdir -p .local/packages
tmp=$(mktemp -d "$PWD/.local/sites-release.XXXXXXXX")
trap 'case "$tmp" in "$PWD"/.local/sites-release.*) rm -rf -- "$tmp";; esac' EXIT
pkg="$tmp/threadkite-sites"
mkdir -p "$pkg/bin"
for arch in amd64 arm64; do
    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$pkg/bin/threadline-$arch" ./cmd/threadline
done
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 node scripts/notices.mjs > "$pkg/THIRD_PARTY_NOTICES.txt"
cp LICENSE deploy/install-sites.sh docs/sites.md "$pkg/"
sh "$pkg/install-sites.sh" pool.example.org --print-unit | grep -qx 'Environment=THREADLINE_SITE_DOMAIN=pool.example.org'
for invalid in '.localhost' '127.0.0.1' 'a..com' 'a.example/x' 'a.example space' '-a.example'; do
    if sh "$pkg/install-sites.sh" "$invalid" --print-unit >/dev/null 2>&1; then exit 1; fi
done
name=threadkite-sites-linux.tar.gz
COPYFILE_DISABLE=1 tar -C "$tmp" -czf ".local/packages/$name" threadkite-sites
(cd .local/packages && shasum -a 256 "$name" > "$name.sha256")
echo ".local/packages/$name"
