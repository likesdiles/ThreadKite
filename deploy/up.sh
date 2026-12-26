#!/bin/sh
set -eu
cd "$(dirname "$0")"
umask 077
host=${1:-}
if ! printf '%s\n' "$host" | LC_ALL=C grep -Eq '^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$'; then
  echo '用法  deploy/up.sh desk.example.com [--check]' >&2
  exit 2
fi
case "${2:-}" in ""|--check) ;; *) exit 2 ;; esac
unset THREADLINE_RELAY_KEY DESK_HOST
if [ -L .env ]; then echo '不允许 .env 符号链接' >&2; exit 1; fi
if [ ! -e .env ]; then
  key=$(openssl rand -hex 32)
  (set -C; printf 'DESK_HOST=%s\nTHREADLINE_RELAY_KEY=%s\n' "$host" "$key" > .env)
fi
chmod 600 .env
if ! grep -Fxq "DESK_HOST=$host" .env || ! grep -Eq '^THREADLINE_RELAY_KEY=[0-9a-f]{64}$' .env; then
  echo '已有 .env 与配置不符，请先核对部署目录。未覆盖密钥。' >&2
  exit 1
fi
docker compose --env-file .env -f compose.yaml config --quiet
if [ "${2:-}" = "--check" ]; then echo 'Compose 配置检查通过'; exit 0; fi
docker compose --env-file .env -f compose.yaml up --build -d
echo "中继已启动，请安全传输 deploy/.env 到工作电脑，并以 https://$host 连接。"
