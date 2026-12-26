#!/bin/sh
set -eu
folder=${1:?release directory}
app="$folder/ThreadKite.app"
dir="$app/Contents"
mkdir -p "$dir/Resources" "$dir/MacOS"
cp macos/Info.plist "$dir/"
cp "$folder/threadline" "$folder/native.sh" "$folder/agent.sh" docs/native.md "$folder/THIRD_PARTY_NOTICES.txt" LICENSE "$dir/Resources/"
cp docs/deploy.md "$dir/Resources/"
cp macos/ThreadKite.icns macos/MenuTemplate*.png "$dir/Resources/"
cp web/public/icon-192.png "$dir/Resources/ThreadKite.png"
cp scripts/relay-remote.sh deploy/setup.sh "$dir/Resources/"
./scripts/relay-archive.sh "$dir/Resources/relay.tar.gz"
if [ -f "$folder/ThreadKite-android.apk" ]; then
  cp "$folder/ThreadKite-android.apk" "$dir/Resources/"
fi
node scripts/release-tree.mjs menu "$dir/Resources"
xcrun swiftc -parse-as-library -swift-version 5 -Osize -whole-module-optimization -target arm64-apple-macosx13.0 -module-cache-path "$PWD/.local/swift-cache" macos/*.swift -o "$dir/MacOS/ThreadKite"
codesign --force --sign - --timestamp=none "$app"
codesign --verify --deep --strict "$app"
