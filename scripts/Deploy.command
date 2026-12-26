#!/bin/sh
# Interactive setup for a new, dedicated Linux relay. SSH owns authentication.
set -eu
umask 077
cd "$(dirname "$0")"
resources="$PWD/ThreadKite.app/Contents/Resources"
fail() { echo "$1" >&2; exit 1; }
[ -r "$resources/relay.tar.gz" ] || fail '请在完整的 Mac 安装包中打开 Deploy.command。'
[ "$#" -eq 0 ] || fail '请直接双击运行，无需命令行参数。'
echo 'ThreadKite · 在自己的 Linux 服务器上启用跨网访问'
printf '输入域名，如 example.com（不含 https:// 或星号）  '
read -r base
base=$(printf '%s' "$base" | tr '[:upper:]' '[:lower:]')
case "$base" in ''|*[!a-z0-9.-]*) fail '请仅填写域名，如 example.com。';; esac
sh "$resources/setup.sh" "$base" --plan
host=desk.$base
printf 'SSH 登录地址，直接回车使用 ubuntu@%s  ' "$host"
read -r login
login=${login:-ubuntu@$host}
printf '%s\n' "$login" | LC_ALL=C grep -Eq '^([a-zA-Z0-9_][a-zA-Z0-9_.-]*@)?[a-zA-Z0-9][a-zA-Z0-9.-]*$' ||
  fail '请输入 用户名@服务器地址 或本机 SSH 别名。'
echo "将使用 ${login}，在服务器 ~/threadline-relay 部署中继和 Caddy。"
echo '仅上传安装包内的中继程序和部署文件。相同站点会复用现有密钥。'
echo '请先核实 DNS 和服务器身份。SSH 可能要求核对主机指纹或输入密码。'
printf '确认部署并将站点配置保存到这台 Mac？[y/N]  '
read -r yes
case "$yes" in y|Y) ;; *) echo '已取消，未连接服务器。';exit 0;; esac

root="$HOME/Library/Application Support/Threadline"
sites="$root/Sites"
for d in "$root" "$sites"; do
  if [ ! -e "$d" ]; then mkdir -p "$d"; fi
  [ ! -L "$d" ] && [ -d "$d" ] && [ "$(stat -f '%u:%Lp' "$d")" = "$(id -u):700" ] ||
    fail '本机配置目录权限异常，请检查 Threadline 目录。'
done
file="$sites/$host.threadline"
tmp=$(mktemp "$sites/.import.XXXXXXXX")
trap 'unlink "$tmp"' EXIT
# The SSH argument contains only a validated domain and a local script, never credentials.
remote=$(cat "$resources/relay-remote.sh")
ssh -T -a -x -o ClearAllForwardings=yes -o StrictHostKeyChecking=ask -o ConnectTimeout=15 "$login" \
  "base=$base
$remote" <"$resources/relay.tar.gz" >"$tmp" ||
  fail '跨网部署未完成。请检查上方 SSH 或服务器提示，再次运行可复用已创建的站点。'
[ "$(wc -c < "$tmp")" -lt 1024 ] &&
  awk -v host="$host" -v domain="view.$base" '
    NR==1 && $0=="DESK_HOST=" host {ok++}
    NR==2 && $0~/^THREADLINE_RELAY_KEY=[a-f0-9]+$/ && length($0)==length("THREADLINE_RELAY_KEY=")+64 {ok++}
    NR==3 && $0=="THREADLINE_PREVIEW_DOMAIN=" domain {ok++}
    END {exit !(NR==3 && ok==3)}' "$tmp" ||
  fail '服务器返回的站点信息不完整，未保存。请检查 SSH 登录脚本是否输出了额外文字。'
if [ -e "$file" ] || [ -L "$file" ];then
  [ -f "$file" ] && [ ! -L "$file" ] && [ "$(stat -f '%u:%Lp' "$file")" = "$(id -u):600" ] &&
    cmp -s "$file" "$tmp" || fail '本机已有不同的站点配置，未覆盖。请先核对服务器和原配置。'
else
  ln "$tmp" "$file"
fi
echo "站点已保存。请安装并打开 ThreadKite.app，选择「跨网访问 · ${host}」。"
echo '应用已打开时，请重新进入菜单栏的共享设置。无需手动复制密钥。'
echo '首次访问需等待 DNS 生效和证书签发。若手机提示证书异常，请先检查域名解析和 80、443 端口。'
