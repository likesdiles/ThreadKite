#!/bin/sh
# Secrets are supplied only to the protected release step.
set -eu
umask 077
cd "$(dirname "$0")/.."
test "${THREADKITE_OFFICIAL:-}" = 1
test "${GITHUB_REF_NAME:-}" = "v$(cat internal/buildinfo/VERSION)"
: "${ANDROID_SIGNING_P12:?Missing Android signing key}"
: "${ANDROID_SIGNING_PASSWORD:?Missing keystore password}"
keys=$(mktemp -d "${RUNNER_TEMP:?}/threadkite.XXXXXXXX")
trap 'rm -rf -- "$keys"' EXIT
printf '%s' "$ANDROID_SIGNING_P12" | base64 --decode > "$keys/signing.p12"
printf '%s\n' "$ANDROID_SIGNING_PASSWORD" > "$keys/password"
unset ANDROID_SIGNING_P12 ANDROID_SIGNING_PASSWORD
THREADKITE_SIGNING_DIR="$keys" ./scripts/android.sh
