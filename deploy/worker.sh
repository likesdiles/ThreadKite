#!/bin/sh
# Each host has a separate home, workspace, network and Docker project.
set -eu
umask 077
cd "$(dirname "$0")"
op=${1:-}
host=${2:-}
case "$host" in *[!a-z0-9.-]*|'') exit 2;; esac
conf="private/$host.env"
route="routes/$host.route"
if [ ! -f "$conf" ] || [ ! -f "$route" ] || [ -L "$conf" ]; then
 echo '请为协作者登记独立站点，不能用主机的凭据。' >&2;exit 1
fi
read -r name preview team expected < "$route"
[ "$host" = "$name" ] || exit 2
grep -Fxq "DESK_HOST=$host" "$conf" || exit 2
key=$(sed -n 's/^THREADLINE_RELAY_KEY=//p' "$conf")
digest=$(printf '%s' "$key" | openssl dgst -sha256 -r | awk '{print $1}')
[ "$digest" = "$expected" ] || exit 2
unset DESK_HOST THREADLINE_RELAY_KEY THREADLINE_CONTACT ENABLE_TERMINAL
export PREVIEW_DOMAIN="$preview"
project=tlworker-$(printf '%s' "$host" | openssl dgst -sha256 -r | cut -c1-16)
compose(){
 docker compose --project-name "$project" --env-file "$conf" -f worker.yaml "$@"
}
case "$op" in
 check) compose config --quiet ;;
 up) compose up -d --build ;;
 pair) compose exec agent worker-entry pair ;;
 reset) compose exec -T agent worker-entry reset ;;
 test-provider) compose exec -T agent worker-entry check ;;
 login) compose exec agent sh -c 'unset THREADLINE_RELAY_KEY; exec codex login --device-auth' ;;
 provider)
  # Only import explicitly staged files for this one site. Never read the operator's profile.
  src="private/$host.codex"
  if [ ! -d "$src" ] || [ -L "$src" ]; then
    echo "请在 deploy/$src 内准备该站点的专用 config.toml 和可选的 auth.json。" >&2; exit 1
  fi
  set -- config.toml
  if [ -e "$src/auth.json" ] || [ -L "$src/auth.json" ]; then set -- "$@" auth.json; fi
  for item in "$@"; do
    if [ ! -f "$src/$item" ] || [ -L "$src/$item" ] || [ ! -s "$src/$item" ];then
      echo '拒绝链接、空文件或非普通文件。' >&2; exit 1
    fi
  done
  tmp=$(mktemp)
  trap 'unlink "$tmp"' EXIT
  COPYFILE_DISABLE=1 tar -cf "$tmp" -C "$src" "$@"
  compose exec -T agent sh -ec '
    umask 077
    cd "$HOME/.codex"
    for file in auth.json config.toml; do
      if [ -e "$file" ] || [ -L "$file" ]; then echo "已有 Codex 配置或登录，拒绝覆盖。" >&2;exit 1;fi
    done
    tar -xkf -
    chmod 600 config.toml
    if [ -f auth.json ];then chmod 600 auth.json;fi
  ' < "$tmp"
  echo '配置已导入。请在首次配对前重启该工作环境使配置生效。' ;;
 restart) compose restart agent ;;
 seed)
  src=${3:?Provide an absolute path to a reviewed Git repository}
  case "$src" in /*) ;; *) echo '需要绝对路径' >&2;exit 2;; esac
  tmp=$(mktemp)
  trap 'unlink "$tmp"' EXIT
  git -C "$src" archive --format=tar --output="$tmp" HEAD -- . ':(exclude,glob)**/.env*' ':(exclude,glob)**/*.key' ':(exclude,glob)**/*.pem' ':(exclude,glob)**/.codex/**'
  compose exec -T agent sh -c 'test -z "$(ls -A /work)" || { echo "工作区非空，拒绝覆盖。" >&2; exit 1; }; tar -xf - -C /work' < "$tmp" ;;
 down) compose down ;;
 *) echo '用法  deploy/worker.sh check|up|seed|provider|login|restart|pair|test-provider|reset|down HOST [REPO]' >&2;exit 2 ;;
esac
