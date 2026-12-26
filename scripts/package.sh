#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
mkdir -p .local/packages
folder=threadkite-darwin-arm64
dst=.local/packages
tmp=$(mktemp -d "$PWD/.local/package.XXXXXXXX")
mkdir "$tmp/$folder"
flags="-s -w"
if [ -n "${THREADKITE_REPOSITORY:-}" ]; then
  printf '%s\n' "$THREADKITE_REPOSITORY" | grep -Eq '^[a-zA-Z0-9._-]+/[a-zA-Z0-9._-]+$'
  flags="$flags -X threadline/internal/buildinfo.Repository=$THREADKITE_REPOSITORY"
fi
apk=$(sh scripts/android-package.sh)
if [ -n "$apk" ]; then
  cp "$apk" "$tmp/$folder/ThreadKite-android.apk"
  digest=$(shasum -a 256 "$tmp/$folder/ThreadKite-android.apk" | cut -d' ' -f1)
  flags="$flags -X main.androidSHA=$digest"
  appversion=$(sed -n 's/.*android:versionName="\([0-9.]*\)".*/\1/p' android/src/main/AndroidManifest.xml)
  if [ "${THREADKITE_DEV_APK:-0}" != 1 ]; then
    flags="$flags -X threadline/internal/buildinfo.Android=$appversion -X threadline/internal/buildinfo.AndroidSigner=$(cat android/release-cert.sha256)"
  fi
fi
MACOSX_DEPLOYMENT_TARGET=13.0 CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build -tags webui -trimpath -ldflags="$flags" -o "$tmp/$folder/threadline" ./cmd/threadline
node scripts/notices.mjs > "$tmp/$folder/THIRD_PARTY_NOTICES.txt"
cp LICENSE "$tmp/$folder/"
node scripts/release-tree.mjs desktop "$tmp/$folder"
mkdir -p "$tmp/$folder/brand/threadkite"
cp brand/threadkite/horizontal-light.svg brand/threadkite/horizontal-dark.svg "$tmp/$folder/brand/threadkite/"
cp scripts/agent.sh scripts/native.sh "$tmp/$folder/"
cp scripts/Install.command scripts/Deploy.command "$tmp/$folder/"
./scripts/menu.sh "$tmp/$folder"
COPYFILE_DISABLE=1 tar -C "$tmp" -czf "$dst/$folder.tar.gz" "$folder"
(cd "$dst"; shasum -a 256 "$folder.tar.gz" > "$folder.tar.gz.sha256")
echo "$dst/$folder.tar.gz"
