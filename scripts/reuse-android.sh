#!/bin/bash
set -euo pipefail
tag=$(node -p "require('./android/previous-release.json').tag")
version=$(node -p "require('./android/previous-release.json').version")
hash=$(node -p "require('./android/previous-release.json').sha256")
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ && "$hash" =~ ^[a-f0-9]{64}$ ]]
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
git diff --exit-code "$tag" HEAD -- android/src/main android/NOTICE android/release-cert.sha256 scripts/android.sh LICENSE
dest=.local/packages
mkdir -p "$dest"
name=ThreadKite-android-$version.apk
gh release download "$tag" --pattern "$name" --dir "$dest"
echo "$hash  $dest/$name" | sha256sum -c -
THREADKITE_OFFICIAL=1 scripts/verify-android.sh "$dest/$name" "$dest/$name.meta"
cd "$dest"
cp "$name" ThreadKite-android.apk
for apk in "$name" ThreadKite-android.apk; do sha256sum "$apk" > "$apk.sha256"; done
