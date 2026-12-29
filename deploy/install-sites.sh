#!/bin/sh
# Install a separate systemd service from a trusted, unpacked sites bundle.
set -eu
cd "$(dirname "$0")"
export LC_ALL=C
domain=${1:-}
case "$domain" in
    ''|*[!a-z0-9.-]*) echo 'Usage: sudo sh install-sites.sh pool.example.org' >&2; exit 2 ;;
esac
if [ "${#domain}" -gt 209 ] || ! printf '%s\n' "$domain" | grep -Eq '^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$'; then
    echo 'Invalid base domain' >&2; exit 2
fi
case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) echo 'Requires Linux x86_64 or arm64' >&2; exit 2 ;;
esac
test -f "bin/threadline-$arch"
unit=threadkite-sites.service
render() {
    cat <<UNIT
[Unit]
Description=ThreadKite private site manager
After=network.target

[Service]
Type=simple
User=threadkite-sites
Group=threadkite-sites
StateDirectory=threadkite-sites
StateDirectoryMode=0700
Environment=THREADLINE_ADMIN_DIR=/var/lib/threadkite-sites
Environment=THREADLINE_SITE_DOMAIN=$domain
ExecStart=/opt/threadkite-sites/threadline -relay-server
Restart=on-failure
RestartSec=5s
UMask=0077
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
CapabilityBoundingSet=
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX

[Install]
WantedBy=multi-user.target
UNIT
}
if [ "${2:-}" = --print-unit ]; then render; exit 0; fi
if [ "$#" -ne 1 ] || [ "$(uname -s)" != Linux ] || [ "$(id -u)" != 0 ] || [ ! -d /run/systemd/system ]; then
    echo 'Run with sudo on a Linux systemd host' >&2; exit 2
fi
for tool in systemctl useradd getent install; do command -v "$tool" >/dev/null; done
for name in "/etc/systemd/system/$unit" /opt/threadkite-sites /var/lib/threadkite-sites; do
    if [ -e "$name" ] || [ -L "$name" ]; then echo "Already exists: $name. Installation cancelled." >&2; exit 1; fi
done
if getent passwd threadkite-sites >/dev/null || getent group threadkite-sites >/dev/null || systemctl cat "$unit" >/dev/null 2>&1; then
    echo 'An existing service or account was found. Installation cancelled.' >&2; exit 1
fi
umask 022
useradd --system --user-group --no-create-home --home-dir /var/lib/threadkite-sites --shell /usr/sbin/nologin threadkite-sites
install -d -m 0755 /opt/threadkite-sites
install -m 0755 "bin/threadline-$arch" /opt/threadkite-sites/threadline
render > "/etc/systemd/system/$unit"
systemctl daemon-reload
systemctl enable --now "$unit"
sleep 1
systemctl is-active --quiet "$unit" && test -s /var/lib/threadkite-sites/admin.key || {
    echo 'Check journalctl -u threadkite-sites and local ports 9081/18080.' >&2; exit 1
}
echo 'Private console on 127.0.0.1:9081. Forward only 127.0.0.1:18080 from your HTTPS proxy.'
