#!/bin/sh
# Run the shipped interactive scripts with two disposable home directories.
# No network or real Docker daemon. verify-relay.sh tests the actual image separately.
set -eu
umask 077
pkg=$(cd "${1:?unpacked Mac release}" && pwd)
cd "$(dirname "$0")/.."
qa=$(mktemp -d "$PWD/.local/onboarding-test.XXXXXXXX")
trap 'case "$qa" in "$PWD"/.local/onboarding-test.*) rm -rf -- "$qa";; esac' EXIT
export qa
export HOME="$qa/test Mac"
mkdir "$HOME" "$qa/server" "$qa/fixtures" "$qa/linux"
resources="$pkg/ThreadKite.app/Contents/Resources"
sh -n "$resources/relay-remote.sh"
tar -tzf "$resources/relay.tar.gz" | LC_ALL=C sort > "$qa/actual"
cat > "$qa/expected" <<'LIST'
.dockerignore
LICENSE
bin/
bin/threadline-amd64
bin/threadline-arm64
deploy/
deploy/Caddyfile
deploy/Dockerfile
deploy/compose.yaml
deploy/register.sh
deploy/routes/
deploy/setup.sh
deploy/up.sh
LIST
cmp "$qa/actual" "$qa/expected"

# Exercise the packaged menu launcher without contacting a relay.
cp "$resources/agent.sh" "$qa/fixtures/"
printf '%s\n' '#!/bin/sh' 'test "${THREADLINE_CONTACT-unset}" = "$EXPECTED"' > "$qa/fixtures/threadline"
chmod +x "$qa/fixtures/threadline"
printf 'DESK_HOST=desk.sample.test\nTHREADLINE_RELAY_KEY=%064d\nTHREADLINE_CONTACT=old@example.org\n' 0 > "$qa/site.env"
(
  unset THREADLINE_CONTACT
  EXPECTED=old@example.org sh "$qa/fixtures/agent.sh" menu "$qa/site.env"
  EXPECTED=new@example.org THREADLINE_CONTACT=new@example.org sh "$qa/fixtures/agent.sh" menu "$qa/site.env"
  EXPECTED='' THREADLINE_CONTACT='' sh "$qa/fixtures/agent.sh" menu "$qa/site.env"
)

# Switching terminal access back must not reactivate the old pairing.
# Check the shipped agent with an isolated database and no listening service.
menu_invite() {
  "$resources/threadline" -project "$qa/fixtures" -socket stdio -control -invite-only \
    -origin https://desk.sample.test -data "$qa/pairings" "$@" >/dev/null
}
menu_invite
menu_invite -terminal -menu-pairing-epoch 11111111111111111111111111111111
menu_invite -menu-pairing-epoch 22222222222222222222222222222222
THREADLINE_CONTACT=new@example.org menu_invite -menu-pairing-epoch 22222222222222222222222222222222
if menu_invite -menu-pairing-epoch invalid 2>/dev/null; then exit 1; fi
test "$(sqlite3 "$qa/pairings/devices.sqlite" 'SELECT count(*),count(DISTINCT scope) FROM devices')" = '4|3'

cat > "$qa/fixtures/ssh" <<'SSH'
#!/bin/sh
set -eu
touch "$qa/ssh-used"
[ "$1" = -T ]
while [ "$#" -gt 2 ];do shift;done
case "$1" in ubuntu@desk.sample.test|relay-test) ;; *) exit 2;; esac
if [ -e "$qa/banner" ];then echo 'unexpected shell text';fi
export HOME="$qa/server" PATH="$qa/linux:$PATH"
exec /bin/sh -c "$2"
SSH
cat > "$qa/linux/uname" <<'OS'
#!/bin/sh
case "$1" in -s) echo Linux;; -m) echo aarch64;; *) exit 1;; esac
OS
cat > "$qa/linux/stat" <<'STAT'
#!/bin/sh
[ "$1" = -c ] && [ "$2" = '%u:%a' ] || exit 1
exec /usr/bin/stat -f '%u:%Lp' "$3"
STAT
cat > "$qa/linux/mv" <<'MV'
#!/bin/sh
[ "$1" = -Tn ] || exit 1
shift
exec /bin/mv -n "$@"
MV
cat > "$qa/linux/docker" <<'DOCKER'
#!/bin/sh
set -eu
case "$*" in
  info|'compose version') exit 0;;
  'ps -a --filter label=com.docker.compose.project=threadline-easy '*)
    if [ -e "$qa/conflict" ];then echo /unrelated
    elif [ -f "$qa/starts" ];then echo "$HOME/threadline-relay/deploy";fi;;
  'compose --env-file .env -f compose.yaml config --quiet')
    grep -Fxq 'name: threadline-easy' compose.yaml;;
  'compose --env-file deploy/.env -f deploy/compose.yaml ps --services --status running')
    if [ -f "$qa/starts" ];then printf 'relay\ncaddy\n';fi;;
  'compose --env-file deploy/.env -f deploy/compose.yaml up --build -d --wait')
    [ ! -e "$qa/offline" ] || exit 1
    echo start >> "$qa/starts";;
  *) exit 1;;
esac
DOCKER
chmod +x "$qa/fixtures/ssh" "$qa/linux/"*
export PATH="$qa/fixtures:/usr/bin:/bin:/usr/sbin:/sbin"
[ "$(command -v ssh)" = "$qa/fixtures/ssh" ]
run() { printf '%b' "$1" | "$pkg/Deploy.command" >>"$qa/log" 2>&1; }
reject() { if run "$1";then echo 'Unsafe deployment case accepted' >&2;exit 1;fi; }
normal='Sample.test\n\ny\n'
retry='sample.test\nrelay-test\ny\n'
sites="$HOME/Library/Application Support/Threadline/Sites"
saved="$sites/desk.sample.test.threadline"
dir="$qa/server/threadline-relay"
env="$dir/deploy/.env"

run 'sample.test\n\nn\n'
reject 'sample.test;echo nope\n\ny\n'
reject 'sample.test\n-ProxyCommand=no\ny\n'
[ ! -e "$qa/ssh-used" ] && [ ! -e "$sites" ] || exit 1
touch "$qa/conflict"
reject "$normal"
[ ! -e "$dir" ]
unlink "$qa/conflict"
mkdir "$dir"
reject "$normal"
rmdir "$dir"
ln -s "$qa/server" "$dir"
reject "$normal"
unlink "$dir"
touch "$qa/offline"
reject "$normal"
[ -f "$env" ] && [ ! -e "$saved" ] || exit 1
cp "$env" "$qa/original"
unlink "$qa/offline"
touch "$qa/banner"
reject "$normal"
[ ! -e "$saved" ]
unlink "$qa/banner"
run "$normal"
cmp "$env" "$saved"
[ "$(stat -f '%Lp' "$saved")" = 600 ]
[ "$(stat -f '%Lp' "$sites")" = 700 ]
[ "$(awk 'END {print NR}' "$saved")" = 3 ]
grep -Fxq 'THREADLINE_PREVIEW_DOMAIN=view.sample.test' "$saved"
grep -Fxq 'DESK_HOST=desk.sample.test' "$saved"
grep -Eq '^THREADLINE_RELAY_KEY=[0-9a-f]{64}$' "$saved"
file "$dir/bin/threadline-amd64" | grep -Eq 'ELF.*x86-64'
file "$dir/bin/threadline-arm64" | grep -Eq 'ELF.*aarch64'
run "$retry"
reject 'other.test\nrelay-test\ny\n'
touch "$qa/conflict"
reject "$retry"
unlink "$qa/conflict"
cmp "$qa/original" "$env"
cmp "$qa/original" "$saved"
mv "$env" "$qa/detached"
reject "$retry"
[ ! -e "$env" ]
mv "$qa/detached" "$env"
echo existing > "$saved"
reject "$retry"
grep -Fxq existing "$saved"
unlink "$saved"
ln -s "$env" "$saved"
reject "$retry"
[ -L "$saved" ]
cmp "$qa/original" "$env"
[ "$(awk 'END {print NR}' "$qa/starts")" = 1 ]
[ -z "$(find "$sites" -name '.import.*' -print)" ]
if grep -Eq '[0-9a-f]{64}|THREADLINE_RELAY_KEY=' "$qa/log";then
  echo 'Deployment printed a credential' >&2
  exit 1
fi
echo 'Verified onboarding with simulated SSH, Linux and Compose, including failure recovery and private site import.'
