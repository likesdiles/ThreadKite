#!/bin/sh
# Keep test workers completely offline. Seed only a generated disposable repository.
set -eu
cd "$(dirname "$0")/.."
umask 077
mkdir -p .local
base=$PWD
qa=$(mktemp -d "$PWD/.local/worker-check.XXXXXXXX")
id="$(date +%s)$$"
host1="one-$id.threadline.test"
host2="two-$id.threadline.test"
image="tlworker-proof-$id:local"
compose(){
 worker=$1
 shift
 tag=$(printf '%s' "$worker" | openssl dgst -sha256 -r | cut -c1-16)
 PREVIEW_DOMAIN="verify.threadline.test" docker compose -p "tlworker-$tag" --env-file "$qa/private/$worker.env" -f "$qa/worker.yaml" "$@"
}
cleanup(){
 cd "$base" || return 1
 for h in "$host1" "$host2";do
  if [ -f "$qa/private/$h.env" ];then compose "$h" down --volumes >/dev/null 2>&1 || true;fi
 done
 docker image rm "$image" >/dev/null 2>&1 || true
 case "$qa" in "$PWD"/.local/worker-check.*) rm -rf -- "$qa";; esac
}
trap cleanup EXIT
trap 'exit 1' INT TERM
unset THREADLINE_RELAY_KEY DESK_HOST THREADLINE_CONTACT ENABLE_TERMINAL
cp deploy/register.sh deploy/worker.sh "$qa/"
mkdir -p "$qa/repo"
printf 'DESK_HOST=desk.threadline.test\nTHREADLINE_RELAY_KEY=%s\n' "$(openssl rand -hex 32)" > "$qa/.env"
"$qa/register.sh" desk.threadline.test view.threadline.test personal
"$qa/register.sh" "$host1" oneview.threadline.test one
"$qa/register.sh" "$host2" twoview.threadline.test two
docker build -t "$image" -f deploy/Workerfile .
awk -v img="$image" '/    build:/{print "    image: " img;print "    network_mode: none";skip=1} /    user:/{skip=0} !skip' deploy/worker.yaml > "$qa/worker.yaml"
for h in "$host1" "$host2"; do
 "$qa/worker.sh" check "$h"
 compose "$h" up -d
done
cd "$qa/repo"
git init -q
printf 'isolated\n' > readme.txt
printf 'fixture\n' > .env
git add -f .env readme.txt
git -c user.name=Fixture -c user.email=fixture@example.invalid commit -qm seed
cd "$qa"
./worker.sh seed "$host1" "$qa/repo"
if ./worker.sh seed "$host1" "$qa/repo" >/dev/null 2>&1;then echo 'seed overwrote a populated workspace' >&2;exit 1;fi
compose "$host1" exec -T agent sh -ec 'test "$(id -u)" = 1000;test -f /work/readme.txt;test ! -e /work/.env;test ! -e /work/.git;test ! -e /var/run/docker.sock;test ! -e "$HOME/.codex/auth.json";touch "$HOME/only-one";codex --version'
compose "$host2" exec -T agent sh -ec 'test ! -e /work/readme.txt;test ! -e "$HOME/only-one";test ! -e "$HOME/.codex/auth.json"'
mkdir -p "private/$host1.codex"
printf 'model = "fixture"\n' > "private/$host1.codex/config.toml"
printf '{}\n' > "private/$host1.codex/auth.json"
printf 'excluded\n' > "private/$host1.codex/not-imported"
./worker.sh provider "$host1"
if ./worker.sh provider "$host1" >/dev/null 2>&1; then echo 'provider overwrote a populated home' >&2;exit 1;fi
compose "$host1" exec -T agent sh -ec 'cd "$HOME/.codex";test -s config.toml;test "$(stat -c %a auth.json)" = 600;test ! -e not-imported'
compose "$host2" exec -T agent sh -ec 'test ! -e "$HOME/.codex/auth.json"'
./worker.sh restart "$host1"
for h in "$host1" "$host2"; do
 n=0
 until compose "$h" exec -T agent sh -ec 'test -S "$(threadline -project /work -control -relay -origin "https://$DESK_HOST" -preview-domain "$PREVIEW_DOMAIN" -print-socket)"' >/dev/null 2>&1; do
 n=$((n+1))
 if [ "$n" -gt 10 ];then compose "$h" logs --tail 5 agent;exit 1;fi
 sleep 1
 done
 compose "$h" exec -T agent worker-entry pair | grep -q "^https://$h/#"
done
echo 'Verified independent workspaces, enrollment, Codex sockets, private provider config, home volumes and protected seed.'
