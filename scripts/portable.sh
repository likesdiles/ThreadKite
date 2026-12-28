#!/bin/sh
# Build after the web bundle. Windows and Linux use the same authenticated
# protocol, web UI and optional signed Android distribution as macOS.
set -eu
cd "$(dirname "$0")/.."
dst=.local/packages
mkdir -p "$dst"
tmp=$(mktemp -d "$PWD/.local/portable.XXXXXXXX")
trap 'case "$tmp" in "$PWD"/.local/portable.*) rm -rf -- "$tmp";; esac' EXIT
test -f cmd/threadline/panel/dist/index.html || npm --prefix web run desktop
node scripts/notices.mjs > "$tmp/THIRD_PARTY_NOTICES.txt"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 THREADKITE_PANEL_NOTICES=1 node scripts/notices.mjs > "$tmp/WINDOWS_NOTICES.txt"
apk=$(sh scripts/android-package.sh)
flags="-s -w"
if [ -n "${THREADKITE_REPOSITORY:-}" ]; then
  printf '%s\n' "$THREADKITE_REPOSITORY" | grep -Eq '^[a-zA-Z0-9._-]+/[a-zA-Z0-9._-]+$'
  flags="$flags -X threadline/internal/buildinfo.Repository=$THREADKITE_REPOSITORY"
fi
if [ -n "$apk" ];then
  digest=$(shasum -a 256 "$apk" | cut -d' ' -f1)
  flags="$flags -X main.androidSHA=$digest"
  appversion=$(sed -n 's/.*android:versionName="\([0-9.]*\)".*/\1/p' android/src/main/AndroidManifest.xml)
  if [ "${THREADKITE_DEV_APK:-0}" != 1 ]; then
    flags="$flags -X threadline/internal/buildinfo.Android=$appversion -X threadline/internal/buildinfo.AndroidSigner=$(cat android/release-cert.sha256)"
  fi
fi
version=$(sed -n 's|.*CFBundleShortVersionString</key><string>\([0-9.]*\)</string>.*|\1|p' macos/Info.plist)
test -n "$version"
for target in linux-amd64 linux-arm64 windows-amd64 windows-arm64; do
  os=${target%-*}
  arch=${target#*-}
  base="threadkite-$version-$target"
  dir="$tmp/$base"
  mkdir "$dir"
  cp LICENSE docs/resident.md "$tmp/THIRD_PARTY_NOTICES.txt" "$dir/"
  if [ -n "$apk" ];then cp "$apk" "$dir/ThreadKite-android.apk";fi
  if [ "$os" = windows ];then
    cp scripts/install-windows.ps1 "$dir/"
    cp "$tmp/WINDOWS_NOTICES.txt" "$dir/THIRD_PARTY_NOTICES.txt"
    mkdir -p "$dir/docs/screens"
    cp docs/antigravity.md "$dir/docs/"
    cp docs/screens/antigravity*.png docs/screens/windows-*.png "$dir/docs/screens/"
    node --input-type=module - "$dir/docs" <<'NODE'
import { readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
const docs = process.argv[2]
for (const [,target] of readFileSync(join(docs, 'antigravity.md'),'utf8').matchAll(/!?\[[^\]]*\]\((screens\/[^)]+)\)/g)) {
  if (!statSync(join(docs, target)).size) throw Error('Missing screenshot: ' + target)
}
NODE
    bin="$dir/threadline.exe"
  else
    cp scripts/install-linux.sh "$dir/"
    cp web/public/icon-512.png "$dir/ThreadKite.png"
    bin="$dir/threadline"
    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$dir/threadline-stun" ./cmd/threadline-stun
    cp deploy/stun.sh "$dir/"
  fi
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -tags webui -trimpath -ldflags="$flags" -o "$bin" ./cmd/threadline
  if [ "$os" = windows ]; then
    CGO_ENABLED=0 GOOS=windows GOARCH="$arch" go build -tags webui,desktop,production -trimpath -ldflags="$flags -H windowsgui" -o "$dir/ThreadKite.exe" ./cmd/threadline
    if [ -n "${THREADKITE_WIN_CERT:-}${THREADKITE_WIN_KEY:-}" ]; then
      : "${THREADKITE_WIN_CERT:?Authenticode certificate required}"
      : "${THREADKITE_WIN_KEY:?Signing key required}"
      : "${THREADKITE_WIN_TIMESTAMP:?Timestamp server required}"
      for bin in "$bin" "$dir/ThreadKite.exe"; do
        osslsigncode sign -certs "$THREADKITE_WIN_CERT" -key "$THREADKITE_WIN_KEY" -h sha256 -ts "$THREADKITE_WIN_TIMESTAMP" -in "$bin" -out "$tmp/signed.exe"
        osslsigncode verify -in "$tmp/signed.exe"
        mv "$tmp/signed.exe" "$bin"
      done
    fi
    file="$base.zip"
    (cd "$tmp";zip -Xqr "$file" "$base";unzip -tq "$file")
    mv "$tmp/$file" "$dst/"
  else
    file="$base.tar.gz"
    COPYFILE_DISABLE=1 tar -czf "$dst/$file" -C "$tmp" "$base"
    tar -tzf "$dst/$file" >/dev/null
  fi
  (cd "$dst";shasum -a 256 "$file" > "$file.sha256";shasum -a 256 -c "$file.sha256")
done
