#!/bin/sh
# Compile an offline current-user installer. Use the exact desktop binaries
# from the requested build, including their signatures and optional APK.
set -eu
cd "$(dirname "$0")/.."
command -v makensis >/dev/null || { echo 'Install NSIS 3.09+ (macOS: brew install makensis)' >&2; exit 1; }
version=$(cat internal/buildinfo/VERSION)
tmp=$(mktemp -d "$PWD/.local/windows-setup.XXXXXXXX")
trap 'case "$tmp" in "$PWD"/.local/windows-setup.*) rm -rf -- "$tmp";; esac' EXIT
case "${1:-}" in
  preview)
    dst="$PWD/.local/windows"
    for arch in amd64 arm64; do
      (cd "$dst/$arch" && shasum -a 256 -c ThreadKite.exe.sha256)
    done
    amd="$dst/amd64"
    arm="$dst/arm64"
    set --
    ;;
  packaged)
    dst="$PWD/.local/packages"
    amd="$tmp/threadkite-$version-windows-amd64"
    arm="$tmp/threadkite-$version-windows-arm64"
    for dir in "$amd" "$arm"; do
      base=${dir##*/}
      (cd "$dst" && shasum -a 256 -c "$base.zip.sha256")
      mkdir "$dir"
      for file in ThreadKite.exe LICENSE THIRD_PARTY_NOTICES.txt ThreadKite-android.apk; do
        unzip -p "$dst/$base.zip" "$base/$file" > "$dir/$file"
        test -s "$dir/$file"
      done
    done
    apk=$(THREADKITE_REQUIRE_APK=1 sh scripts/android-package.sh)
    cmp "$amd/ThreadKite-android.apk" "$apk"
    cmp "$arm/ThreadKite-android.apk" "$apk"
    set -- "-DAPK=$amd/ThreadKite-android.apk"
    ;;
  *) echo 'Usage: windows-setup.sh preview|packaged' >&2; exit 2 ;;
esac
file=ThreadKite-Setup.exe
makensis -WX -V2 "-DVERSION=$version" "-DOUT=$tmp/$file" "-DAMD64=$amd" "-DARM64=$arm" "$@" scripts/windows-setup.nsi
if [ -n "${THREADKITE_WIN_CERT:-}${THREADKITE_WIN_KEY:-}" ]; then
  : "${THREADKITE_WIN_CERT:?Authenticode certificate required}"
  : "${THREADKITE_WIN_KEY:?Signing key required}"
  : "${THREADKITE_WIN_TIMESTAMP:?Timestamp server required}"
  osslsigncode sign -certs "$THREADKITE_WIN_CERT" -key "$THREADKITE_WIN_KEY" -h sha256 -ts "$THREADKITE_WIN_TIMESTAMP" -in "$tmp/$file" -out "$tmp/signed.exe"
  osslsigncode verify -in "$tmp/signed.exe"
  mv "$tmp/signed.exe" "$tmp/$file"
fi
mv "$tmp/$file" "$dst/$file"
(cd "$dst"; shasum -a 256 "$file" > "$file.sha256"; shasum -a 256 -c "$file.sha256")
