#!/bin/sh
# macOS only. The URL override is an observed desktop feature, not a stable public API.
set -eu
umask 077
here=$(CDPATH='' cd "$(dirname "$0")" && pwd)
bin="$here/threadline"
if [ ! -x "$bin" ]; then bin="$here/../.local/threadline"; fi
fail() { echo "$1" >&2; exit 1; }
mode=${1:-check}
case "$mode" in inspect|check|start|url|serve|recover|open) ;; *) fail '用法  native.sh inspect|check|start|url|serve|open' ;; esac
[ "$(uname -s)" = Darwin ] || fail '需要 macOS。'
[ -x "$bin" ] || fail '请先运行 make build 或使用解压后的 macOS 包。'
gui=
for dir in /Applications "$HOME/Applications"; do
 for name in ChatGPT Codex; do
  app="$dir/$name.app/Contents"
  [ -f "$app/Info.plist" ] || continue
  [ "$(/usr/bin/plutil -extract CFBundleIdentifier raw "$app/Info.plist" 2>/dev/null)" = com.openai.codex ] || continue
  exe=$(/usr/bin/plutil -extract CFBundleExecutable raw "$app/Info.plist") || continue
  case "$exe" in ChatGPT|Codex) ;; *) continue ;; esac
  [ -x "$app/MacOS/$exe" ] || continue
  runtime="$app/Resources/codex-cli/CodexCLI.app/Contents/MacOS"
  if [ ! -x "$runtime/codex" ]; then runtime="$app/Resources"; fi
  [ -x "$runtime/codex" ] || continue
  LC_ALL=C /usr/bin/grep -aFq 'CODEX_APP_SERVER_WS_URL' "$app/Resources/app.asar" || continue
  gui="$app/MacOS/$exe"
  break 2
 done
done
[ -n "$gui" ] || fail '未找到支持共享地址的官方 Codex。请在应用程序目录安装兼容的桌面版，打开并完成首次登录。'
[ "${CODEX_APP_SERVER_FORCE_CLI:-}" != 1 ] || fail '已设置强制独立 CLI 模式，无法使用共享地址。'
PATH="$runtime:$PATH"
export PATH
unset THREADLINE_RELAY_KEY THREADLINE_WEBHOOK THREADLINE_CONTACT
home=${CODEX_HOME:-"$HOME/.codex"}
case "$home" in /*) ;; *) fail 'CODEX_HOME 必须为绝对路径。' ;; esac
case "$home" in *[!a-zA-Z0-9_./-]*) fail '此实验入口要求 CODEX_HOME 路径不包含空格、特殊字符或非英文字符。' ;; esac
sock="$home/app-server-control/app-server-control.sock"
url="ws+unix://localhost$sock:/rpc"
case "$mode" in
 inspect)
  printf '%s · %s\n' "$name" "$(/usr/bin/plutil -extract CFBundleShortVersionString raw "$app/Info.plist")"
  exit 0 ;;
 check)
  echo "桌面客户端 $(/usr/bin/plutil -extract CFBundleShortVersionString raw "$app/Info.plist") · 检测到实验性共享地址开关"
  if [ -n "${2:-}" ]; then exec "$bin" -doctor -project "$2"; fi
  exec "$bin" -doctor ;;
 url)
  "$bin" -doctor >&2
  printf '%s\n' "$url"
  exit 0 ;;
esac

# Never quit, signal or redirect an existing desktop window.
ensure_closed() {
 # macOS can rename the Electron process. Match the executable path, without CLI arguments.
 active=$(/bin/ps -ax -o uid=,comm=) || fail '无法确认桌面端状态，未启动。'
 state=$(printf '%s\n' "$active" | /usr/bin/awk -v user="$(id -u)" -v app="$gui" '
  $1 == user {
    seen=1
    sub(/^[[:space:]]*[0-9]+[[:space:]]+/, "")
    if ($0 == app || $0 == "ChatGPT" || $0 == "Codex" || $0 ~ /\/(ChatGPT|Codex)\.app\/Contents\/MacOS\/(ChatGPT|Codex)$/) running=1
  }
  END { print !seen ? "unknown" : running ? "running" : "closed" }
 ')
 case "$state" in
  closed) ;;
  running) fail 'ChatGPT 已在运行。请先保存工作并自行完全退出，再执行 start。现有窗口未改动。' ;;
  *) fail '无法确认桌面端状态，未启动。' ;;
 esac
}
# The menu may restore an endpoint it has already used after a disconnect.
# This mode never launches, closes or redirects a desktop window.
if [ "$mode" != recover ]; then ensure_closed; fi
[ -z "${CODEX_APP_SERVER_WS_URL:-}" ] || [ "$CODEX_APP_SERVER_WS_URL" = "$url" ] || fail '已有自定义服务地址，未覆盖。'
unset CODEX_APP_SERVER_WS_URL
[ -z "${CODEX_ELECTRON_USER_DATA_PATH:-}" ] || fail '检测到自定义桌面配置目录，请单独核对，不自动启动。'
cd "$HOME"
if [ "$mode" = serve ] || [ "$mode" = recover ]; then
  [ ! -e "$sock" ] && [ ! -L "$sock" ] || fail '已有共享端点，拒绝覆盖。'
  exec "$runtime/codex" app-server --listen unix://
fi
if [ "$mode" = open ]; then
  "$bin" -doctor || fail '共享服务未就绪。'
  ensure_closed
  export CODEX_APP_SERVER_WS_URL="$url"
  exec "$gui"
fi
server=
if [ -S "$sock" ]; then
 "$bin" -doctor || fail '已有套接字未通过握手。请核对官方服务状态。'
else
 echo '正在启动本机 Codex 共享服务。请保持此终端打开，按 Ctrl+C 停止自己启动的服务。'
 "$runtime/codex" app-server --listen unix:// &
 server=$!
 stop_own_server() {
  if [ -n "$server" ]; then
   kill -TERM "$server" 2>/dev/null || true
   wait "$server" 2>/dev/null || true
  fi
 }
 trap stop_own_server EXIT
 trap 'exit 130' INT TERM HUP
 n=0
 until [ -S "$sock" ] && "$bin" -doctor >/dev/null 2>&1; do
  n=$((n+1))
  if ! kill -0 "$server" 2>/dev/null || [ "$n" -ge 100 ]; then fail '共享服务未就绪，未启动桌面端。'; fi
  sleep 0.1
 done
fi
ensure_closed
echo '将用本机共享地址启动官方客户端。请在另一终端启动 ThreadKite，并加上 -socket auto。'
# Pass the setting only to this launch, not to the shell, launchd or other applications.
if [ -z "$server" ]; then
 export CODEX_APP_SERVER_WS_URL="$url"
 exec "$gui"
fi
CODEX_APP_SERVER_WS_URL="$url" "$gui" &
wait "$server"
server=
