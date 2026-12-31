#!/bin/sh
# Run the macOS agent using the relay's private env file. Never evaluate its contents.
set -eu
umask 077
here=$(CDPATH='' cd "$(dirname "$0")" && pwd)
bin="$here/threadline"
if [ ! -x "$bin" ]; then bin="$here/../.local/threadline"; fi
label=org.threadline.agent
plist="$HOME/Library/LaunchAgents/$label.plist"
domain=gui/$(id -u)
# The menu supplies a complete, validated argument vector for the same
# project scope on start, invite and reset. Never pass a relay key in argv.
if [ "${1:-}" = menu ]; then
  conf=$2
  shift 2
  [ -f "$conf" ] && [ ! -L "$conf" ] && [ "$(stat -f '%u:%Lp' "$conf")" = "$(id -u):600" ] || exit 2
  host=$(sed -n 's/^DESK_HOST=//p' "$conf")
  key=$(sed -n 's/^THREADLINE_RELAY_KEY=//p' "$conf")
  case "$host" in ''|*[!a-z0-9.-]*) exit 2 ;; esac
  case "$key" in *[!0-9a-f]*) exit 2 ;; esac
  [ "${#key}" = 64 ] || exit 2
  # An explicitly empty menu value disables Web Push, even on legacy sites.
  if [ -z "${THREADLINE_CONTACT+x}" ]; then
    contact=$(sed -n 's/^THREADLINE_CONTACT=//p' "$conf")
    if [ -n "$contact" ]; then export THREADLINE_CONTACT="$contact"; fi
  fi
  export THREADLINE_RELAY_KEY="$key"
  exec "$bin" -relay -origin "https://$host" "$@"
fi
if [ "${1:-}" = stop ]; then
  launchctl bootout "$domain/$label"
  exit 0
fi
if [ "$#" -ne 4 ]; then
  echo '用法  agent.sh run|pair|desktop|install|service|check PROJECT PRIVATE_ENV PREVIEW_DOMAIN' >&2
  exit 2
fi
mode=$1
root=$(CDPATH='' cd "$2" && pwd -P)
conf=$(CDPATH='' cd "$(dirname "$3")" && pwd -P)/$(basename "$3")
preview=$4
if [ ! -x "$bin" ] || [ ! -f "$conf" ] || [ -L "$conf" ] || [ "$(stat -f %Lp "$conf")" != 600 ] || [ "$(stat -f %u "$conf")" != "$(id -u)" ]; then
  echo '请先构建程序，并确认部署凭据是权限 600 的普通文件。' >&2; exit 1
fi
host=$(sed -n 's/^DESK_HOST=//p' "$conf")
key=$(sed -n 's/^THREADLINE_RELAY_KEY=//p' "$conf")
case "$host$preview$key" in *[!a-z0-9.-]*) exit 2;; esac
[ "${#key}" -eq 64 ] && [ -n "$host" ] || exit 2
socket=$(sed -n 's/^THREADLINE_SOCKET=//p' "$conf")
case "$socket" in
  ''|auto|/*) ;;
  *) echo 'THREADLINE_SOCKET 必须为 auto 或可信的绝对路径。' >&2; exit 2 ;;
esac
case "$mode" in
  native-service) socket=auto; set -- -quiet ;;
  native-pair) socket=auto; set -- -invite-only -require-running ;;
  native-reset) socket=auto; set -- -reset-devices ;;
  desktop)
    sock=$(THREADLINE_RELAY_KEY="$key" "$bin" -project "$root" -socket "$socket" -control -origin "https://$host" -preview-domain "$preview" -relay -print-socket)
    unset THREADLINE_RELAY_KEY
    cd "$root"
    exec codex --remote "unix://$sock" ;;
  run) set -- ;;
  pair) set -- -invite-only ;;
  service) set -- -quiet ;;
  install|check)
    command -v codex >/dev/null
    if [ "$mode" = install ]; then
      if [ -e "$plist" ] || [ -L "$plist" ]; then echo "已存在 $plist，请先核对现有服务" >&2; exit 1; fi
      mkdir -p "$HOME/Library/LaunchAgents"
      target=$plist
    else
      target=$(mktemp)
      trap 'unlink "$target"' EXIT
    fi
    plutil -create xml1 "$target"
    plutil -insert Label -string "$label" "$target"
    plutil -insert KeepAlive -bool YES "$target"
    plutil -insert ThrottleInterval -integer 15 "$target"
    plutil -insert EnvironmentVariables -dictionary "$target"
    plutil -insert EnvironmentVariables.PATH -string "$PATH" "$target"
    plutil -insert ProgramArguments -array "$target"
    n=0
    for arg in /bin/sh "$here/agent.sh" service "$root" "$conf" "$preview"; do
      plutil -insert "ProgramArguments.$n" -string "$arg" "$target"
      n=$((n+1))
    done
    plutil -lint "$target"
    if [ "$mode" = install ]; then
      launchctl bootstrap "$domain" "$plist"
      exec "$here/agent.sh" pair "$root" "$conf" "$preview"
    fi
    exit 0 ;;
  *) exit 2 ;;
esac
export THREADLINE_RELAY_KEY="$key"
contact=$(sed -n 's/^THREADLINE_CONTACT=//p' "$conf")
if [ -n "$contact" ]; then export THREADLINE_CONTACT="$contact"; fi
exec "$bin" -project "$root" -socket "$socket" -control -origin "https://$host" -preview-domain "$preview" -relay "$@"
