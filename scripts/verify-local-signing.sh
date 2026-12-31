#!/bin/sh
# Check both directions of the macOS designated requirement (DR).
# Neither bundle is launched, and no signing key is needed.
set -eu
prior=${1:?first locally signed .app}
next=${2:?second locally signed .app}
pin="$HOME/Library/Application Support/Threadline/Signing/local-signing.sha1"
identity=$(cat "$pin")
[ "${#identity}" = 40 ] && printf '%s\n' "$identity" | grep -Eq '^[0-9A-Fa-f]{40}$' || exit 1
for app in "$prior" "$next"; do
  /usr/bin/codesign --verify --deep --strict "$app"
  cmp "$pin" "$app/Contents/Resources/local-signing.sha1"
done
verify_component() {
  a=$1
  b=$2
  ident=$3
  for file in "$a" "$b"; do
    /usr/bin/codesign --verify --strict -R="identifier \"$ident\" and certificate leaf = H\"$identity\"" "$file"
  done
  for file in "$a" "$b"; do
    dr=$(/usr/bin/codesign -d -r- "$file" 2>&1 | sed -n 's/^designated => //p')
    case "$dr" in ''|*cdhash*) echo "Unstable requirement for $ident" >&2; exit 1;; esac
    /usr/bin/codesign --verify --strict -R="$dr" "$a"
    /usr/bin/codesign --verify --strict -R="$dr" "$b"
  done
  echo "Verified matching signing identity and compatible requirements for $ident"
}
verify_component "$prior" "$next" org.threadline.menu
verify_component "$prior/Contents/Resources/threadline" "$next/Contents/Resources/threadline" org.threadline.menu.agent
