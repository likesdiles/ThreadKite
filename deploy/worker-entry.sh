#!/bin/sh
set -eu
umask 077
case "${1:-run}" in
 run) set -- -quiet ;;
 pair) set -- -invite-only ;;
 reset) set -- -reset-devices ;;
 check) unset THREADLINE_RELAY_KEY; exec threadline -check-provider ;;
 *) exit 2 ;;
esac
if [ "${ENABLE_TERMINAL:-no}" = yes ]; then set -- "$@" -terminal; fi
exec threadline -project /work -control -relay -origin "https://$DESK_HOST" -preview-domain "$PREVIEW_DOMAIN" "$@"
