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
if [ -n "${THREADKITE_DEVELOPER_ID:-}${THREADKITE_NOTARY_PROFILE:-}" ]; then
  : "${THREADKITE_DEVELOPER_ID:?Developer ID Application identity required}"
  : "${THREADKITE_NOTARY_PROFILE:?Use a notarytool keychain profile}"
  codesign --force --options runtime --timestamp --sign "$THREADKITE_DEVELOPER_ID" "$dir/Resources/threadline"
  cp "$dir/Resources/threadline" "$folder/threadline"
  codesign --force --options runtime --timestamp --sign "$THREADKITE_DEVELOPER_ID" "$app"
  ditto -c -k --keepParent "$app" "$folder/notarize.zip"
  xcrun notarytool submit "$folder/notarize.zip" --keychain-profile "$THREADKITE_NOTARY_PROFILE" --wait
  rm "$folder/notarize.zip"
  xcrun stapler staple "$app"
  xcrun stapler validate "$app"
  spctl --assess --type execute "$app"
elif [ "${THREADKITE_OFFICIAL:-0}" != 1 ] && [ "${GITHUB_ACTIONS:-false}" != true ] &&
  { [ -e "$HOME/Library/Application Support/Threadline/Signing" ] ||
    [ -e "$HOME/Applications/ThreadKite.app/Contents/Resources/local-signing.sha1" ]; }; then
  ./scripts/sign-local.sh "$app"
  installed="$HOME/Applications/ThreadKite.app"
  if [ -f "$installed/Contents/Resources/local-signing.sha1" ]; then
    ./scripts/verify-local-signing.sh "$installed" "$app"
  fi
  cp "$dir/Resources/threadline" "$folder/threadline"
else
  codesign --force --sign - --timestamp=none "$app"
fi
codesign --verify --deep --strict "$app"
