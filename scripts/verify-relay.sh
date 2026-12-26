#!/bin/sh
# Run a self-contained two-agent proof. No public ports, permanent DNS or system trust changes.
set -eu
cd "$(dirname "$0")/.."
umask 077
mkdir -p .local
qa=$(mktemp -d "$PWD/.local/relay-verify.XXXXXXXX")
export TL_QA_DIR="$qa"
project=tlproof$(date +%s)$$
unset THREADLINE_RELAY_KEY DESK_HOST
cp deploy/register.sh deploy/up.sh deploy/setup.sh deploy/compose.yaml deploy/Caddyfile "$qa/"
mkdir "$qa/routes"
manifest=deploy/compose.yaml
if [ -n "${RELAY_ARCHIVE:-}" ];then
  mkdir "$qa/kit"
  tar -xzf "$RELAY_ARCHIVE" -C "$qa/kit"
  manifest="$qa/kit/deploy/compose.yaml"
fi
"$qa/setup.sh" threadline.test --plan >/dev/null
[ ! -e "$qa/.env" ]
"$qa/setup.sh" threadline.test --check
grep -Fxq 'THREADLINE_PREVIEW_DOMAIN=view.threadline.test' "$qa/.env"
"$qa/setup.sh" desk.threadline.test view.threadline.test personal --check
if "$qa/setup.sh" desk.threadline.test other.threadline.test personal --check >/dev/null 2>&1;then echo 'conflicting configuration accepted';exit 1;fi
"$qa/register.sh" dev.threadline.test second.threadline.test personal
"$qa/register.sh" third.threadline.test thirdview.threadline.test separate
cat > "$qa/compose.override.yaml" <<'YAML'
services:
  relay:
    restart: "no"
    volumes: !override
      - ${TL_QA_DIR}/routes:/routes:ro
  caddy:
    restart: "no"
    ports: !override
      - "127.0.0.1::443"
    volumes: !override
      - ${TL_QA_DIR}/Caddyfile:/etc/caddy/Caddyfile:ro
      - certificates:/data
      - caddy_config:/config
YAML
# Exercise the real on-demand ask path. Only the issuer and local trust
# settings differ, and no host trust store is modified.
awk 'NR==1 {print;print "    local_certs";print "    skip_install_trust";print "    auto_https disable_redirects";next} {print}' deploy/Caddyfile > "$qa/Caddyfile"
compose() {
 docker compose --project-name "$project" --env-file "$qa/.env" -f "$manifest" -f "$qa/compose.override.yaml" "$@"
}
cleanup() {
 compose down --volumes --remove-orphans --rmi local >/dev/null 2>&1 || true
 case "$qa" in "$PWD"/.local/relay-verify.*) rm -rf -- "$qa" ;; esac
}
trap cleanup EXIT
trap 'exit 1' INT TERM
compose config --quiet
compose up -d --build
n=0
until compose cp caddy:/data/caddy/pki/authorities/local/root.crt "$qa/root.crt" >/dev/null 2>&1; do
 n=$((n+1))
 if [ "$n" -gt 20 ];then compose logs --tail 20 caddy;exit 1;fi
 sleep 1
done
# Trust the isolated issuer in the test process only. WebKitGTK opens
# cross-origin frame connections in a separate network process.
if [ "$(uname -s)" = Linux ]; then
  cat /etc/ssl/certs/ca-certificates.crt "$qa/root.crt" > "$qa/trust.crt"
  export SSL_CERT_FILE="$qa/trust.crt"
fi
export TL_QA_PORT=$(compose port caddy 443 | sed 's/.*://')
[ -n "$TL_QA_PORT" ]
if [ -d "$PWD/.local/browsers" ];then export PLAYWRIGHT_BROWSERS_PATH="$PWD/.local/browsers";fi
npm --prefix web test -- https.spec.ts projects.spec.ts --grep '隔离 HTTPS 子域|文件拖入草稿' --output="$qa/test-results"
if openssl s_client -connect "127.0.0.1:$TL_QA_PORT" -servername "00000000000000000000000000000000.view.threadline.test" -showcerts </dev/null 2>/dev/null | grep -q 'BEGIN CERTIFICATE';then
 echo 'unexpected certificate for inactive preview' >&2;exit 1
fi
echo 'Verified on-demand TLS through the relay with a temporary local CA.'
