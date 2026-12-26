#!/bin/bash
# Compile only the previously released Android sources with the same disposable
# QA identity. Never import the previous build scripts or release credentials.
set -euo pipefail
tag=$(node -p "require('./android/previous-release.json').tag")
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]
if ! git rev-parse --verify --quiet "refs/tags/$tag" >/dev/null; then
  if [[ "$GITHUB_REPOSITORY" = likesdiles/ThreadKite ]]; then exit 1; fi
  exit 0
fi
prev="$RUNNER_TEMP/previous-qa"
mkdir -p "$prev/scripts" "$prev/.local/droid/signing"
git archive "$tag" android/src/main android/NOTICE LICENSE | tar xf - -C "$prev"
cp scripts/android.sh "$prev/scripts/"
cp -R .local/droid/signing/qa "$prev/.local/droid/signing/"
cp -R .local/droid/deps "$prev/.local/droid/"
"$prev/scripts/android.sh" qa
echo "THREADKITE_PREVIOUS_QA=$prev/.local/droid/qa.apk" >> "$GITHUB_ENV"
