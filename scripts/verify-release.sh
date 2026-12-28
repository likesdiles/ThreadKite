#!/bin/bash
# Run after verify-package and portable, in a fresh release directory.
set -eu
cd "$(dirname "$0")/.."
version=$(cat internal/buildinfo/VERSION)
test "$version" = "$(plutil -extract CFBundleShortVersionString raw macos/Info.plist)"
apk=$(THREADKITE_REQUIRE_APK=1 sh scripts/android-package.sh)
test -n "$apk"
apk="$PWD/$apk"
cd .local/packages
test -s ThreadKite-Setup.exe
shasum -a 256 ThreadKite-Setup.exe | cmp - ThreadKite-Setup.exe.sha256
shasum -a 256 -c ./*.sha256
for file in threadkite-"$version"-linux-{amd64,arm64}.tar.gz; do
  tar -xzOf "$file" "${file%.tar.gz}/ThreadKite-android.apk" | cmp - "$apk"
done
for file in threadkite-"$version"-windows-{amd64,arm64}.zip; do
  unzip -p "$file" "${file%.zip}/ThreadKite-android.apk" | cmp - "$apk"
done
