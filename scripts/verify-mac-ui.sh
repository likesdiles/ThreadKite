#!/bin/sh
set -eu
umask 077
cd "$(dirname "$0")/.."
mkdir -p .local
qa=$(mktemp -d "$PWD/.local/panel-test.XXXXXXXX")
trap 'case "$qa" in "$PWD"/.local/panel-test.*) rm -rf -- "$qa";; esac' EXIT
mkdir -p "$qa/home/.codex"
cp web/public/icon-192.png "$qa/ThreadKite.png"
printf '%s\n' '#!/bin/sh' '[ "$1" = inspect ] || exit 1' 'echo "Codex test fixture"' > "$qa/native.sh"
chmod +x "$qa/native.sh"
xcrun swiftc -parse-as-library -D MENU_QA -swift-version 5 -Osize -whole-module-optimization \
  -target arm64-apple-macosx13.0 -module-cache-path "$PWD/.local/swift-cache" \
  macos/*.swift scripts/mac-ui-check.swift -o "$qa/PanelCheck"
HOME="$qa/home" CODEX_HOME="$qa/home/.codex" "$qa/PanelCheck"
