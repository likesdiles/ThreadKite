#!/bin/sh
# Sign only a locally built Mac menu bundle. The login keychain owns the
# private key. Never embed the user's signing configuration in a release.
set -eu
app=${1:?path to a locally built ThreadKite.app}
agent="$app/Contents/Resources/threadline"
config="$HOME/Library/Application Support/Threadline/Signing"
pin="$config/local-signing.sha1"
installed="$HOME/Applications/ThreadKite.app"
marker=Contents/Resources/local-signing.sha1
fail() { echo "$*" >&2; exit 1; }
[ -d "$app" ] && [ ! -L "$app" ] && [ -f "$agent" ] && [ ! -L "$agent" ] ||
  fail '缺少本机应用或代理。'
[ "$(plutil -extract CFBundleIdentifier raw "$app/Contents/Info.plist")" = org.threadline.menu ] ||
  fail '应用标识不匹配。'
[ -f "$pin" ] && [ ! -L "$config" ] && [ ! -L "$pin" ] &&
  [ "$(stat -f %u "$pin")" = "$(id -u)" ] || fail '缺少本机签名配置，请恢复原证书指纹。'
identity=$(cat "$pin")
[ "${#identity}" = 40 ] && printf '%s\n' "$identity" | grep -Eq '^[0-9A-Fa-f]{40}$' ||
  fail '本机签名证书指纹无效。'
if [ -f "$installed/$marker" ]; then
  cmp -s "$pin" "$installed/$marker" || fail '本机签名与已安装版本不符。'
fi
# Self-signed identities need not be globally trusted. Validate the actual
# leaf and stable identifiers explicitly instead of trusting a display name.
kc="$HOME/Library/Keychains/login.keychain-db"
/usr/bin/security find-identity -p codesigning "$kc" | grep -Fiq " $identity " ||
  fail '登录钥匙串缺少已配置的签名身份，请恢复原证书和私钥。'
sign_component() {
  target=$1
  ident=$2
  /usr/bin/codesign --force --timestamp=none --keychain "$kc" --sign "$identity" --identifier "$ident" "$target"
  /usr/bin/codesign --verify --strict -R="identifier \"$ident\" and certificate leaf = H\"$identity\"" "$target"
}
[ ! -L "$app/$marker" ] || fail '签名记录路径无效。'
cp "$pin" "$app/$marker"
sign_component "$agent" org.threadline.menu.agent
sign_component "$app" org.threadline.menu
/usr/bin/codesign --verify --deep --strict "$app"
