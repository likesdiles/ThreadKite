#!/bin/sh
# Local sideload build. No enrollment data or credentials are shipped.
set -eu
umask 077
cd "$(dirname "$0")/.."
base="$PWD/.local/droid"
src="$PWD/android/src/main"
sdk="${ANDROID_HOME:-$base/sdk}"
bt="$sdk/build-tools/36.0.0"
jar="$sdk/platforms/android-36/android.jar"
if [ -z "${KOTLIN_HOME:-}" ]; then
  KOTLIN_HOME="$(cd "$(dirname "$(command -v kotlinc)")/.." && pwd)"
fi
test -x "$bt/d8" && test -f "$jar" && test -f "$KOTLIN_HOME/lib/kotlin-stdlib.jar" || {
  echo 'Set ANDROID_HOME (platform 36, build-tools 36.0.0) and KOTLIN_HOME' >&2
  exit 1
}
mkdir -p "$base/deps" .local/packages
out=$(mktemp -d "$base/build.XXXXXXXX")
trap 'case "$out" in "$base"/build.*) rm -rf -- "$out";; esac' EXIT
mkdir -p "$out/gen" "$out/classes" "$out/dex" "$out/assets"
fetch() {
  path=$1
  dest="$base/deps/${path##*/}"
  if [ ! -f "$dest" ]; then
    curl -fsS --proto '=https' --retry 2 "https://repo.maven.apache.org/maven2/$path" -o "$out/lib.jar"
    echo "$2  $out/lib.jar" | shasum -a 256 -c -
    mv "$out/lib.jar" "$dest"
  fi
  echo "$2  $dest" | shasum -a 256 -c -
}
fetch com/squareup/okhttp3/okhttp/4.12.0/okhttp-4.12.0.jar b1050081b14bb7a3a7e55a4d3ef01b5dcfabc453b4573a4fc019767191d5f4e0
fetch com/squareup/okio/okio-jvm/3.6.0/okio-jvm-3.6.0.jar 67543f0736fc422ae927ed0e504b98bc5e269fda0d3500579337cb713da28412
fetch com/google/zxing/core/3.5.3/core-3.5.3.jar 8d8064c1636fdaef7189dd9055c7d59950a8940a12f2293956446ec3c109fd82
fetch org/jetbrains/kotlin/kotlin-stdlib/2.1.21/kotlin-stdlib-2.1.21.jar 263bdc679e1f62012db7b091796279b6d71cf36f4797a98ff1ace05835f201c8
stdlib="$base/deps/kotlin-stdlib-2.1.21.jar"
cp LICENSE android/NOTICE "$out/assets/"
mode=${1:-release}
case "$mode" in
  release)
    if [ "${THREADKITE_OFFICIAL:-0}" = 1 ]; then
      node scripts/check-release-version.mjs
      dest="$PWD/.local/packages"
    else
      dest="$PWD/.local/development"
      mkdir -p "$dest"
    fi
    prefix=ThreadKite-android
    if [ "${THREADKITE_OFFICIAL:-0}" != 1 ]; then prefix=ThreadKite-dev-android; fi
    apk="$dest/$prefix.apk"
    cp "$src/AndroidManifest.xml" "$out/"
    ;;
  qa)
    apk="$base/qa.apk"
    sed 's/android:usesCleartextTraffic="false"/android:usesCleartextTraffic="true" android:debuggable="true"/' "$src/AndroidManifest.xml" > "$out/AndroidManifest.xml"
    ;;
  *) echo 'Usage: android.sh [release|qa]' >&2; exit 1;;
esac
set -- "$base/deps/okhttp-4.12.0.jar" "$base/deps/okio-jvm-3.6.0.jar" "$base/deps/core-3.5.3.jar"
"$bt/aapt2" compile --dir "$src/res" -o "$out/res.zip"
"$bt/aapt2" link -o "$out/base.apk" -I "$jar" --manifest "$out/AndroidManifest.xml" -A "$out/assets" --java "$out/gen" "$out/res.zip"
javac --release 8 -d "$out/classes" "$out/gen/org/threadline/mobile/R.java"
jar cf "$out/res.jar" -C "$out/classes" .
"$KOTLIN_HOME/bin/kotlinc" -language-version 2.1 -no-stdlib -no-reflect -jvm-target 1.8 -classpath "$jar:$out/classes:$1:$2:$3:$stdlib" "$src/kotlin/org/threadline/mobile/"*.kt -d "$out/kotlin.jar"
"$bt/d8" --release --min-api 28 --lib "$jar" --output "$out/dex" "$out/kotlin.jar" "$out/res.jar" "$stdlib" "$@"
(cd "$out/dex"; zip -q "$out/base.apk" classes*.dex)
"$bt/zipalign" -P 16 -f 4 "$out/base.apk" "$out/aligned.apk"
keys="$base/signing/$mode"
if [ "$mode" = release ] && [ "${THREADKITE_OFFICIAL:-0}" = 1 ]; then
  keys=${THREADKITE_SIGNING_DIR:-$keys}
  test -s "$keys/signing.p12" && test -s "$keys/password" || { echo "Missing release signing key" >&2; exit 1; }
else
  if [ "$mode" = release ]; then keys="$base/signing/development"; fi
  if [ ! -d "$keys" ]; then
  mkdir -p "$keys"
  openssl rand -hex 32 > "$keys/password"
  keytool -genkeypair -keystore "$keys/signing.p12" -storetype PKCS12 -storepass:file "$keys/password" -alias threadline -dname "CN=ThreadKite local $mode" -keyalg RSA -keysize 3072 -validity 10000
  fi
fi
"$bt/apksigner" sign --ks "$keys/signing.p12" --ks-pass "file:$keys/password" --v4-signing-enabled false --out "$out/app.apk" "$out/aligned.apk"
if [ "$mode" = release ]; then
  ./scripts/verify-android.sh "$out/app.apk" "$out/meta"
else
  "$bt/apksigner" verify "$out/app.apk"
fi
mv "$out/app.apk" "$apk"
(cd "$(dirname "$apk")"; name=$(basename "$apk"); shasum -a 256 "$name" > "$name.sha256")
if [ "$mode" = release ]; then
  version=$(sed -n 's/.*android:versionName="\([0-9.]*\)".*/\1/p' "$src/AndroidManifest.xml")
  (cd "$dest"; file="$prefix-$version.apk"; cp "$apk" "$file"; shasum -a 256 "$file" > "$file.sha256"; mv "$out/meta" "$file.meta")
fi
echo "$apk"
