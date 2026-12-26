#!/bin/sh
# Per-user service. Run as your own account, never via sudo.
set -eu
umask 077
[ "$(uname -s)" = Linux ] && [ "$(id -u)" != 0 ] || { echo 'Use your regular Linux desktop account.'; exit 1; }
dir="$HOME/.local/share/threadline"
unit="$HOME/.config/systemd/user/threadline.service"
here=$(CDPATH='' cd "$(dirname "$0")" && pwd)
case "${1:-install}" in
 pair|check) exec "$dir/threadline" -resident "$1" ;;
 stop) exec systemctl --user disable --now threadline.service ;;
 start) exec systemctl --user enable --now threadline.service ;;
 install) ;;
 *) echo 'Usage: install-linux.sh [install|pair|check|start|stop]';exit 2;;
esac
command -v codex >/dev/null || { echo 'Install Codex CLI and sign in first.'; exit 1; }
systemctl --user show-environment >/dev/null
if [ -e "$unit" ] && ! grep -qx '# Threadline user service' "$unit"; then
  echo 'A different threadline.service already exists.';exit 1
fi
mkdir -p "$dir" "$(dirname "$unit")"
if [ ! -e "${XDG_CONFIG_HOME:-$HOME/.config}/Threadline/Resident/profile.json" ]; then
  printf 'Authorized project directory: '; read -r project
  printf 'Station file (Enter for LAN): ';read -r site
  printf 'Preview ports e.g. 5173,8080 (Enter for automatic only): ';read -r ports
  printf 'Use an existing official shared socket? [y/N] ';read -r shared
  socket=stdio; if [ "$shared" = y ];then socket=auto;fi
  "$here/threadline" -resident setup -project "$project" -site "$site" -ports "$ports" -socket "$socket"
fi
"$here/threadline" -resident check
install -m 700 "$here/threadline" "$dir/threadline.next"
mv -f "$dir/threadline.next" "$dir/threadline"
install -m 600 "$here/ThreadKite.png" "$dir/ThreadKite.png"
if [ -f "$here/ThreadKite-android.apk" ];then install -m 600 "$here/ThreadKite-android.apk" "$dir/ThreadKite-android.apk";fi
# Import only the user's executable search path. No login scripts or secrets.
printf '%s\n' "$PATH" > "$dir/path"
cat > "$dir/run" <<'RUN'
#!/bin/sh
set -eu
IFS= read -r PATH < "$HOME/.local/share/threadline/path"
export PATH
exec "$HOME/.local/share/threadline/threadline" -resident start
RUN
chmod 700 "$dir/run"
cat > "$unit" <<'UNIT'
# Threadline user service
[Unit]
Description=ThreadKite Codex agent
StartLimitIntervalSec=0
[Service]
ExecStart=%h/.local/share/threadline/run
Restart=on-failure
RestartSec=15
UMask=0077
[Install]
WantedBy=default.target
UNIT
systemctl --user daemon-reload
systemctl --user enable threadline.service
systemctl --user restart threadline.service
sleep 2
systemctl --user is-active threadline.service
exec "$dir/threadline" -resident pair
