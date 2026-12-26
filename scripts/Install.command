#!/bin/sh
# Install or upgrade a local release. Never remove quarantine or trust a network download.
set -eu
here=$(CDPATH='' cd "$(dirname "$0")" && pwd)
source="$here/ThreadKite.app"
dst="$HOME/Applications"
[ "$(uname -s)" = Darwin ] && [ "$(uname -m)" = arm64 ] || { echo '需要 Apple Silicon Mac。'; exit 1; }
codesign --verify --deep --strict "$source"
[ "$(plutil -extract CFBundleIdentifier raw "$source/Contents/Info.plist")" = org.threadline.menu ]
if pgrep -x -u "$(id -u)" 'Threadline|ThreadKite' >/dev/null; then echo '请先退出菜单栏中的 ThreadKite 或旧版 Threadline，桌面客户端无需退出。';exit 1;fi
echo "将安装至 $dst/ThreadKite.app。请先核对下载来源和 SHA-256。输入 y 继续。"
read -r reply
[ "$reply" = y ] || exit 0
mkdir -p "$dst"
target="$dst/ThreadKite.app"
prior=
for candidate in "$target" "$dst/Threadline.app"; do
  if [ -e "$candidate" ] || [ -L "$candidate" ]; then
    [ -z "$prior" ] || { echo '新旧版应用同时存在，请先核对并移走其中一个。';exit 1; }
    [ ! -L "$candidate" ] && [ "$(plutil -extract CFBundleIdentifier raw "$candidate/Contents/Info.plist")" = org.threadline.menu ] || { echo '目标不是已知版本，不会覆盖。';exit 1; }
    prior="$candidate"
  fi
done
stage=$(mktemp -d "$dst/.threadline.XXXXXXXX")
ditto "$source" "$stage/ThreadKite.app"
codesign --verify --deep --strict "$stage/ThreadKite.app"
old=
if [ -n "$prior" ]; then
  old="$stage/previous.app"
  mv "$prior" "$old"
fi
if ! mv "$stage/ThreadKite.app" "$target"; then
  if [ -n "$old" ];then mv "$old" "$prior"; fi
  exit 1
fi
if [ -n "$old" ];then echo "旧版保留在 $old";else rmdir "$stage";fi
echo '安装完成。可以从个人应用程序文件夹打开 ThreadKite。'
