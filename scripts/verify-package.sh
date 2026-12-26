#!/bin/sh
# Inspect only locally produced artifacts. No installation or change to login items.
set -eu
cd "$(dirname "$0")/.."
(cd .local/packages && shasum -a 256 -c ./*.sha256)
qa=$(mktemp -d "$PWD/.local/unpack.XXXXXXXX")
trap 'case "$qa" in "$PWD"/.local/unpack.*) rm -rf -- "$qa";; esac' EXIT
for file in .local/packages/threadkite-darwin-arm64.tar.gz .local/packages/threadkite-source.tar.gz;do
  tar -xzf "$file" -C "$qa"
done
pkg="$qa/threadkite-darwin-arm64"
app="$pkg/ThreadKite.app"
codesign --verify --deep --strict "$app"
codesign --verify "$pkg/threadline"
otool -L "$pkg/threadline" | grep -q '/ImageIO.framework/'
cmp "$pkg/threadline" "$app/Contents/Resources/threadline"
for icon in ThreadKite.icns MenuTemplate.png MenuTemplate1x.png; do
  cmp "macos/$icon" "$app/Contents/Resources/$icon"
done
test "$(plutil -extract CFBundleIconFile raw "$app/Contents/Info.plist")" = ThreadKite.icns
test "$(plutil -extract CFBundleDisplayName raw "$app/Contents/Info.plist")" = ThreadKite
cmp web/public/icon-192.png "$app/Contents/Resources/ThreadKite.png"
for theme in light dark; do
  logo="brand/threadkite/horizontal-$theme.svg"
  cmp "$logo" "$pkg/$logo"
  cmp "$logo" "$qa/threadline/$logo"
done
test -x "$qa/threadline/scripts/verify-mac-ui.sh"
test -f "$qa/threadline/macos/PanelSession.swift"
test -f "$qa/threadline/android/src/main/AndroidManifest.xml"
test -x "$qa/threadline/scripts/android.sh"
apk=$(sh scripts/android-package.sh)
if [ -n "$apk" ]; then
  cmp "$pkg/ThreadKite-android.apk" "$app/Contents/Resources/ThreadKite-android.apk"
  cmp "$pkg/ThreadKite-android.apk" "$apk"
else
  test ! -e "$pkg/ThreadKite-android.apk"
  test ! -e "$app/Contents/Resources/ThreadKite-android.apk"
fi
"$app/Contents/MacOS/ThreadKite" --self-check
for s in "$pkg/Install.command" "$pkg/Deploy.command" "$pkg/agent.sh" "$pkg/native.sh" "$qa/threadline/deploy/setup.sh" "$qa/threadline/scripts/relay-archive.sh";do
  test -x "$s"
  sh -n "$s"
done
test -f "$qa/threadline/deploy/Prebuilt.Dockerfile"
for f in web/static.go deploy/Dockerfile deploy/Workerfile .dockerignore scripts/install-windows.ps1 scripts/install-linux.sh deploy/stun.sh;do
  cmp "$f" "$qa/threadline/$f"
done
scripts/verify-onboarding.sh "$pkg"
test -f "$qa/threadline/.github/workflows/release.yml"
if [ -d "$PWD/.local/browsers" ];then export PLAYWRIGHT_BROWSERS_PATH="$PWD/.local/browsers";fi
node web/tests/package.cjs "$pkg"
echo 'Verified macOS binary, menu, installer, source and release files.'
