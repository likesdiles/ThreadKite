#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
mkdir -p .local
tmp=$(mktemp -d "$PWD/.local/alerts.XXXXXXXX")
trap 'case "$tmp" in "$PWD"/.local/alerts.*) rm -rf -- "$tmp";; esac' EXIT
source_dir=android/src/main/kotlin/org/threadline/mobile
"${KOTLIN_HOME:+$KOTLIN_HOME/bin/}kotlinc" "$source_dir/WorkspacePolicy.kt" "$source_dir/DeliveryPolicy.kt" "$source_dir/Alerts.kt" "$source_dir/ConnectionGate.kt" android/src/test/AlertsTest.kt -include-runtime -d "$tmp/test.jar"
java -jar "$tmp/test.jar"
