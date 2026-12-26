#!/bin/sh
# Only a release built with the published certificate can pass the official gate.
set -eu
cd "$(dirname "$0")/.."
bt="${ANDROID_HOME:-$PWD/.local/droid/sdk}/build-tools/36.0.0"
apk=${1:-.local/packages/ThreadKite-android.apk}
manifest=android/src/main/AndroidManifest.xml
version=$(sed -n 's/.*android:versionName="\([0-9.]*\)".*/\1/p' "$manifest")
code=$(sed -n 's/.*android:versionCode="\([0-9]*\)".*/\1/p' "$manifest")
test -n "$version" && test -n "$code" || exit 1
info=$("$bt/aapt2" dump badging "$apk")
printf '%s\n' "$info" | grep -Fq "package: name='org.threadline.mobile' versionCode='$code' versionName='$version'"
if printf '%s\n' "$info" | grep -q 'application-debuggable'; then exit 1; fi
certs=$("$bt/apksigner" verify --print-certs "$apk")
cert=$(printf '%s\n' "$certs" | sed -n 's/^Signer #[0-9]* certificate SHA-256 digest: //p')
test "${#cert}" = 64
if [ "${THREADKITE_OFFICIAL:-0}" = 1 ] && [ "$cert" != "$(cat android/release-cert.sha256)" ]; then
  echo 'Unexpected Android signing certificate' >&2
  exit 1
fi
if [ -n "${2:-}" ]; then
  printf '%s %s %s %s\n' "$version" "$code" "$cert" "$(shasum -a 256 "$apk" | cut -d' ' -f1)" > "$2"
fi
printf 'Verified org.threadline.mobile %s (%s), SHA-256 certificate %s\n' "$version" "$code" "$cert"
