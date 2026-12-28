#!/bin/sh
# Exercise the installed entrypoint from outside the checkout.
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/ai-install-test.XXXXXXXX")
# Keep the isolated installation for inspection.
make -C "$root" install PREFIX="$tmp" >/dev/null
cd "$tmp"
output=$(env -u TINYACTOR_HOME "$tmp/bin/ai" --help)
printf '%s\n' "$output" | grep -q 'serve, watch, send, kill, ls, acp'
test -f "$tmp/bin/ai6/"bundle.*/build/task_worker.tabc
printf '%s\n' 'install smoke: PASS'
