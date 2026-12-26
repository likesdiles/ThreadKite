#!/bin/sh
# Match the exact version. Never guess by mtime or accept a generic leftover.
set -eu
manifest=android/src/main/AndroidManifest.xml
version=$(sed -n 's/.*android:versionName="\([0-9.]*\)".*/\1/p' "$manifest")
code=$(sed -n 's/.*android:versionCode="\([0-9]*\)".*/\1/p' "$manifest")
dir=.local/packages
prefix=ThreadKite-android
dev=0
if [ "${THREADKITE_DEV_APK:-0}" = 1 ]; then
  test "${THREADKITE_OFFICIAL:-0}" != 1
  dir=.local/development
  prefix=ThreadKite-dev-android
  dev=1
fi
name=$prefix-$version.apk
if [ ! -s "$dir/$name" ]; then
  if [ "${THREADKITE_REQUIRE_APK:-0}" = 1 ]; then echo "Missing Android $version" >&2; exit 1; fi
  if [ -e "$dir/$prefix.apk" ]; then echo "Skipping stale Android package" >&2; fi
  exit 0
fi
pin=$(cat android/release-cert.sha256)
(
  cd "$dir"
  cmp "$name" "$prefix.apk" >&2
  for f in "$name" "$prefix.apk"; do shasum -a 256 "$f" | cmp - "$f.sha256" >&2; done
  read -r recordedVersion recordedCode cert hash < "$name.meta"
  test "$recordedVersion" = "$version" && test "$recordedCode" = "$code" || exit 1
  test "$hash" = "$(shasum -a 256 "$name" | cut -d' ' -f1)"
  if [ "$dev" = 0 ]; then test "$cert" = "$pin" || { echo "Unexpected Android signer" >&2; exit 1; }; fi
)
THREADKITE_OFFICIAL=$((1-dev)) scripts/verify-android.sh "$dir/$name" >&2
printf '%s\n' "$dir/$name"
