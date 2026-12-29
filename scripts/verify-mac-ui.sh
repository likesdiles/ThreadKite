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
cat > "$qa/agent.sh" <<'EOF'
#!/bin/sh
case " $* " in
  *" -list-devices "*) echo '[{"id":"0123456789abcdef0123456789abcdef","name":"Pixel 9","role":"owner","issued":1761234567},{"id":"abcdef0123456789abcdef0123456789","name":"iPad","role":"reader","issued":1761234000}]' ;;
  *) exit 1 ;;
esac
EOF
cat > "$qa/threadline" <<'EOF'
#!/bin/sh
[ "$1" = -antigravity-status ] || exit 1
echo '{"Online":true,"Configured":true,"UserHook":true,"Rules":[{"Device":"abcdef0123456789","Root":"*","Projects":3,"Workspaces":2,"Mode":"all","Sessions":18}]}'
EOF
chmod +x "$qa/native.sh" "$qa/agent.sh" "$qa/threadline"
xcrun swiftc -parse-as-library -D MENU_QA -swift-version 5 -Osize -whole-module-optimization \
  -target arm64-apple-macosx13.0 -module-cache-path "$PWD/.local/swift-cache" \
  macos/*.swift scripts/mac-ui-check.swift -o "$qa/PanelCheck"
HOME="$qa/home" CODEX_HOME="$qa/home/.codex" "$qa/PanelCheck"
