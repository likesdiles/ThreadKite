#!/bin/sh
# Register a host without publishing any control or pairing secrets.
set -eu
cd "$(dirname "$0")"
umask 077
host=${1:-}
domain=${2:-}
group=${3:-}
case "$host$domain$group" in *[!a-z0-9.-]*) echo '域名或分组不合法' >&2;exit 2;; esac
for field in "$host" "$domain"; do
  printf '%s\n' "$field" | LC_ALL=C grep -Eq '^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$' || exit 2
done
printf '%s\n' "$group" | LC_ALL=C grep -Eq '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$' || exit 2
if [ ! -f .env ] || [ -L .env ]; then echo '请先用 up.sh 初始化主站点。' >&2; exit 2; fi
case "$host" in "$domain"|*."$domain") echo '控制域名与预览域冲突。' >&2;exit 1;; esac
case "$domain" in *."$host") echo '控制域名与预览域冲突。' >&2;exit 1;; esac
primary=$(sed -n 's/^DESK_HOST=//p' .env)
mkdir -p private routes
chmod 700 private
chmod 755 routes
conf=private/$host.env
route=routes/$host.route
if [ -e "$route" ] || [ -e "$conf" ]; then echo '已有该站点，不覆盖。' >&2; exit 1; fi
if [ "$host" = "$primary" ]; then
  conf=.env
  key=$(sed -n 's/^THREADLINE_RELAY_KEY=//p' .env)
else
  if [ ! -f "routes/$primary.route" ]; then echo '请先注册主站点。' >&2; exit 1; fi
  key=$(openssl rand -hex 32)
fi
for existing in routes/*.route; do
  [ -f "$existing" ] || continue
  read -r name suffix team digest < "$existing"
  case "$host" in "$suffix"|*."$suffix") echo '控制域名与预览域冲突。' >&2;exit 1;; esac
  case "$name" in "$domain"|*."$domain") echo '预览域与控制域名冲突。' >&2;exit 1;; esac
  case "$suffix" in *."$host") echo '控制域名与预览域冲突。' >&2;exit 1;; esac
  case "$domain" in *."$name") echo '预览域与控制域名冲突。' >&2;exit 1;; esac
  if [ "$suffix" = "$domain" ]; then echo '每台电脑需要独立的预览后缀。' >&2;exit 1;fi
done
[ "${#key}" -eq 64 ] || exit 1
digest=$(printf '%s' "$key" | openssl dgst -sha256 -r | awk '{print $1}')
[ "${#digest}" -eq 64 ] || exit 1
if [ "$conf" != .env ]; then
 (set -C; printf 'DESK_HOST=%s\nTHREADLINE_RELAY_KEY=%s\n' "$host" "$key" > "$conf")
fi
(set -C; printf '%s %s %s %s\n' "$host" "$domain" "$group" "$digest" > "$route")
chmod 644 "$route"
echo "已登记 ${host}，凭据在 deploy/${conf}。重启 relay 后生效。"
