#!/bin/sh
# Build from a fixed list. Never package the live deploy directory or .env.
set -eu
cd "$(dirname "$0")/.."
out=${1:?output path}
tmp=$(mktemp -d "$PWD/.local/relay-release.XXXXXXXX")
trap 'case "$tmp" in "$PWD"/.local/relay-release.*) rm -rf -- "$tmp";; esac' EXIT
mkdir -p "$tmp/bin" "$tmp/deploy/routes"
for arch in amd64 arm64;do
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$tmp/bin/threadline-$arch" ./cmd/threadline
done
cp deploy/Prebuilt.Dockerfile "$tmp/deploy/Dockerfile"
sed 's/^name: threadline$/name: threadline-easy/' deploy/compose.yaml > "$tmp/deploy/compose.yaml"
cp deploy/Caddyfile deploy/setup.sh deploy/up.sh deploy/register.sh "$tmp/deploy/"
cp LICENSE "$tmp/"
printf '%s\n' '**' '!bin/' '!bin/threadline-*' > "$tmp/.dockerignore"
COPYFILE_DISABLE=1 tar -C "$tmp" -czf "$out" .dockerignore LICENSE bin deploy
