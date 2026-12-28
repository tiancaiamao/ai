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
run6_help=$(env -u TINYACTOR_HOME "$tmp/bin/ai" run6 --help 2>&1)
printf '%s\n' "$run6_help" | grep -q 'interactive TUI frontend'
test -f "$tmp/bin/ai6/"bundle.*/build/task_worker.tabc
(cd "$root" && AI_INSTALL_TEST_BIN="$tmp/bin/ai" go test ./subcommand/run -run '^TestInstalledRun6$' -count=1)
printf '%s\n' 'install smoke: PASS'
