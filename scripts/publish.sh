#!/bin/bash
# The workflow provides a read-back token only to this step.
set -euo pipefail
repo=$GITHUB_REPOSITORY
tag=$GITHUB_REF_NAME
test "$tag" = "v$(cat internal/buildinfo/VERSION)"
previous=$(node -p "require('./android/previous-release.json').tag")
latest() { gh api "repos/$repo/releases/latest" --jq .tag_name; }
check_previous() {
  test "$(latest)" = "$previous"
  gh api "repos/$repo/releases/latest" > "$RUNNER_TEMP/latest.json"
  node - "$RUNNER_TEMP/latest.json" <<'JS'
const p=require('./android/previous-release.json'), release=require(process.argv[2])
if(release.tag_name!==p.tag || !release.assets.some(a=>a.name==='ThreadKite-android-'+p.version+'.apk' && a.digest==='sha256:'+p.sha256))throw Error('Previous APK changed')
JS
}
cd packages
sha256sum --check *.sha256
ls -1 | LC_ALL=C sort > "$RUNNER_TEMP/expected-assets"
cd ..
if [[ "$(latest)" != "$tag" ]]; then
  check_previous
  # Resume a failed upload only when our tag still has an unpublished draft.
  draft=$(gh api "repos/$repo/releases" --jq ".[] | select(.tag_name==\"$tag\" and .draft) | .id")
  if [[ -z "$draft" ]]; then
    gh release create "$tag" --repo "$repo" --verify-tag --draft --title "ThreadKite $tag" --notes-file "$RUNNER_TEMP/notes.md"
    # The releases list may briefly lag a successful draft creation.
    for attempt in {1..10}; do
      draft=$(gh api "repos/$repo/releases" --jq ".[] | select(.tag_name==\"$tag\" and .draft) | .id")
      [[ -n "$draft" ]] && break
      sleep 2
    done
  fi
  [[ "$draft" =~ ^[0-9]+$ ]]
  gh release upload "$tag" --repo "$repo" --clobber packages/*
  gh api "repos/$repo/releases/$draft/assets?per_page=100" --jq '.[].name' | LC_ALL=C sort | cmp - "$RUNNER_TEMP/expected-assets"
  mkdir "$RUNNER_TEMP/readback"
  gh release download "$tag" --repo "$repo" --pattern '*' --dir "$RUNNER_TEMP/readback"
  for file in packages/*; do cmp "$file" "$RUNNER_TEMP/readback/$(basename "$file")"; done
  check_previous
  gh release edit "$tag" --repo "$repo" --draft=false --latest
fi
# Independent public readback with no authentication. A mismatch stops downstream
# delivery. Never overwrite an asset on a published release.
for file in packages/*; do
  url="https://github.com/$repo/releases/download/$tag/$(basename "$file")"
  curl --proto '=https' --proto-redir '=https' --retry 5 --retry-all-errors --max-time 180 -fsSL "$url" -o "$RUNNER_TEMP/public"
  cmp "$file" "$RUNNER_TEMP/public"
done
test "$(latest)" = "$tag"
