#!/bin/sh
# Install the standalone, unprivileged STUN responder. No firewall changes.
set -eu
[ "$(id -u)" = 0 ] || { echo 'Run with sudo and the path to the compiled Linux binary'; exit 1; }
src=${1:?path to threadline-stun}
[ -f "$src" ] && [ ! -L "$src" ]
unit=/etc/systemd/system/threadline-stun.service
dst=/usr/local/bin/threadline-stun
if [ -e "$unit" ] || [ -e "$dst" ]; then
  grep -qx '# Threadline managed binding responder' "$unit" || exit 1
  [ ! -L "$dst" ] && [ ! -L "$unit" ]
  if [ -f "$dst" ]; then cp -p "$dst" "$dst.previous"; fi
elif ss -H -uln 'sport = :3478' | grep -q .; then
  echo "UDP 3478 is in use"; exit 1
fi
install -m 0755 -o root -g root "$src" "$dst"
cat > "$unit" <<'UNIT'
# Threadline managed binding responder
[Unit]
Description=ThreadKite STUN binding responder
After=network.target
[Service]
ExecStart=/usr/local/bin/threadline-stun -listen :3478
DynamicUser=yes
NoNewPrivileges=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectSystem=strict
ProtectHome=yes
CapabilityBoundingSet=
RestrictAddressFamilies=AF_INET AF_INET6
MemoryMax=48M
Restart=on-failure
RestartSec=5
[Install]
WantedBy=multi-user.target
UNIT
systemctl daemon-reload
systemctl enable threadline-stun
systemctl restart threadline-stun
sleep 1
systemctl is-active threadline-stun
"$dst" -check 127.0.0.1:3478
