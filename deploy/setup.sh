#!/bin/sh
# Idempotent bootstrap for the primary self-hosted desk.
set -eu
cd "$(dirname "$0")"
umask 077
help(){
  echo '用法  ./deploy/setup.sh example.com [--plan|--check]' >&2
  echo '自定义域名  ./deploy/setup.sh desk.example.com view.example.com [personal] [--plan|--check]' >&2
  exit 2
}
mode=
case "$#" in
  2) case "$2" in --plan|--check) mode=$2;set -- "$1";; esac;;
  3) case "$3" in --plan|--check) mode=$3;set -- "$1" "$2";; esac;;
  4) case "$4" in --plan|--check) mode=$4;set -- "$1" "$2" "$3";; *) help;; esac;;
esac
case "$#" in
  1)
    case "$1" in *[!a-z0-9.-]*|'') help;; esac
    printf '%s\n' "$1" | LC_ALL=C grep -Eq '\.[a-z][a-z0-9-]*$' || help
    host=desk.$1; domain=view.$1; group=personal ;;
  2|3) host=$1; domain=$2; group=${3:-personal} ;;
  *) help ;;
esac
case "$host$domain$group" in *[!a-z0-9.-]*) help;; esac
valid_host(){
  printf '%s\n' "$1" | LC_ALL=C grep -Eq '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$'
}
[ "${#host}" -le 253 ] && [ "${#domain}" -le 220 ] && valid_host "$host" && valid_host "$domain" || help
printf '%s\n' "$group" | LC_ALL=C grep -Eq '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$' || help
case "$host" in "$domain"|*."$domain") help;; esac
case "$domain" in *."$host") help;; esac
if [ "$mode" = --plan ];then
  echo "请在域名服务商添加两条 A 记录，均指向服务器的公网 IPv4 地址。"
  echo "  $host     手机控制"
  echo "  *.$domain   网页预览"
  echo "服务器需安装 Docker、Compose 和 OpenSSL，开放并留出 TCP 80、443 端口。"
  exit 0
fi
for tool in docker openssl; do command -v "$tool" >/dev/null || { echo "缺少 $tool"; exit 1; };done
docker compose version >/dev/null
unset THREADLINE_RELAY_KEY DESK_HOST
[ ! -L routes ] && [ ! -L private ] && [ ! -L .env ] || help
fresh=0
if [ ! -e .env ]; then fresh=1; fi
./up.sh "$host" --check
route="routes/$host.route"
if [ -L "$route" ];then help;fi
if [ ! -e "$route" ];then ./register.sh "$host" "$domain" "$group";fi
read -r name suffix team digest extra < "$route"
key=$(sed -n 's/^THREADLINE_RELAY_KEY=//p' .env)
actual=$(printf '%s' "$key" | openssl dgst -sha256 -r | awk '{print $1}')
unset key
if [ "$name" != "$host" ] || [ "$suffix" != "$domain" ] || [ "$team" != "$group" ] || [ "$actual" != "$digest" ] || [ -n "$extra" ];then
  echo '已有路由与指定域名、分组或凭据不符，请核对，未覆盖原站点。' >&2
  exit 1
fi
if [ "$fresh" = 1 ];then printf 'THREADLINE_PREVIEW_DOMAIN=%s\n' "$domain" >> .env;fi
if grep -q '^THREADLINE_PREVIEW_DOMAIN=' .env && [ "$(sed -n 's/^THREADLINE_PREVIEW_DOMAIN=//p' .env)" != "$domain" ];then
  echo '已有站点文件中的预览域名不匹配。' >&2; exit 1
fi
if [ "$mode" = --check ];then echo '主站、预览域、分组和站点凭据一致。未启动容器。';exit 0;fi
docker info >/dev/null
docker compose --env-file .env -f compose.yaml up --build --force-recreate -d --wait
echo "容器已启动。请核对 $host 与 *.$domain 的公网 DNS 和证书。"
echo "手动安装请将 deploy/.env 安全传至 Mac 并导入。新版站点文件会自动填入 ${domain}。"
