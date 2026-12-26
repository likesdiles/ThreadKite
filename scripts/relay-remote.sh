# Sent through SSH by Deploy.command. Standard input is the release archive.
# Only the three explicitly selected fields travel back on stdout.
set -eu
umask 077
exec 3>&1
exec 1>&2
fail() { echo "$1"; exit 1; }
case "$base" in ''|*[!a-z0-9.-]*) fail '域名不合法。';; esac
[ "$(uname -s)" = Linux ] || fail '中继需要 Linux 服务器。'
case "$(uname -m)" in x86_64|aarch64|arm64) ;; *) fail '请使用 x86_64 或 ARM64 Linux 服务器。';; esac
for tool in docker tar openssl; do command -v "$tool" >/dev/null || fail "服务器缺少 ${tool}。"; done
docker compose version </dev/null >/dev/null || fail '请先安装 Docker Compose 插件。'
docker info </dev/null >/dev/null 2>&1 || fail '当前账号无法使用 Docker。请检查 Docker 服务和账号权限。'
unset DESK_HOST THREADLINE_RELAY_KEY COMPOSE_FILE
export COMPOSE_PROJECT_NAME=threadline-easy
dir="$HOME/threadline-relay"
projects=$(docker ps -a --filter "label=com.docker.compose.project=$COMPOSE_PROJECT_NAME" \
  --format '{{.Label "com.docker.compose.project.working_dir"}}' </dev/null)
if [ -e "$dir" ] || [ -L "$dir" ]; then
  [ -d "$dir" ] && [ ! -L "$dir" ] && [ "$(stat -c %u:%a "$dir")" = "$(id -u):700" ] &&
  [ -f "$dir/.threadline-site" ] && [ ! -L "$dir/.threadline-site" ] &&
  [ "$(cat "$dir/.threadline-site")" = "$base" ] || fail '服务器已有其他部署目录，未覆盖。'
  if [ -n "$projects" ] && printf '%s\n' "$projects" | grep -Fxvq "$dir/deploy"; then
    fail '同名容器项目属于其他目录，未修改。'
  fi
  [ -f "$dir/deploy/.env" ] && [ ! -L "$dir/deploy/.env" ] &&
    [ -f "$dir/deploy/routes/desk.$base.route" ] ||
    fail '服务器原有的密钥或路由文件丢失，请从备份恢复。未重新生成。'
  # Drain the archive so a retry cannot replace installed code or credentials.
  cat >/dev/null
  (cd "$dir" && ./deploy/setup.sh "$base" --check)
  echo '已找到相同站点，保留原有安装和密钥。'
else
  [ -z "$projects" ] || fail '服务器已有同名容器项目，未修改。'
  stage=$(mktemp -d "$HOME/.threadline-setup.XXXXXXXX")
  trap 'case "$stage" in "$HOME"/.threadline-setup.*) rm -rf -- "$stage";; esac' EXIT
  tar -xzf - -C "$stage"
  (cd "$stage" && ./deploy/setup.sh "$base" --check)
  printf '%s\n' "$base" > "$stage/.threadline-site"
  mv -Tn "$stage" "$dir"
  [ ! -d "$stage" ] || fail '有另一份部署正在运行，请稍后重试。'
  trap - EXIT
fi
cd "$dir"
compose() { docker compose --env-file deploy/.env -f deploy/compose.yaml "$@"; }
running=$(compose ps --services --status running)
if ! printf '%s\n' "$running" | grep -Fxq 'relay' || ! printf '%s\n' "$running" | grep -Fxq 'caddy'; then
  compose up --build -d --wait || fail '启动失败，请检查端口占用及 Docker 镜像下载，修复后可再次运行。'
fi
echo '中继和 HTTPS 服务已启动。'
# The Mac checks every field before committing the file. Never echo the key to the terminal.
[ ! -t 3 ] || fail '请从 Mac 部署助手运行。'
sed -n -e '/^DESK_HOST=/p' -e '/^THREADLINE_RELAY_KEY=/p' deploy/.env >&3
printf 'THREADLINE_PREVIEW_DOMAIN=view.%s\n' "$base" >&3
