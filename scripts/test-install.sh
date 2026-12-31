#!/bin/sh
# Exercise the installed entrypoints from outside the checkout.
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/ai-install-test.XXXXXXXX")
# Keep the isolated installation for inspection.
make -C "$root" install PREFIX="$tmp" >/dev/null
cd "$tmp"
output=$(env -u TINYACTOR_HOME "$tmp/bin/ai" --help)
# Top-level help must name every installed subcommand and point at per-command help.
for cmd in serve watch send kill ls acp history; do
  printf '%s\n' "$output" | grep -q "^  $cmd " || {
    printf '%s\n' "$output" >&2
    echo "install smoke: --help is missing '$cmd'" >&2
    exit 1
  }
done
printf '%s\n' "$output" | grep -q 'per-command usage: ai <command> --help'
airun_help=$(env -u TINYACTOR_HOME "$tmp/bin/airun" --help 2>&1)
printf '%s\n' "$airun_help" | grep -q 'interactive TUI frontend'
# "ai run6" stays a working alias for the airun launcher.
alias_help=$(env -u TINYACTOR_HOME "$tmp/bin/ai" run6 --help 2>&1)
printf '%s\n' "$alias_help" | grep -q 'interactive TUI frontend'
test -f "$tmp/bin/ai6/"bundle.*/build/task_worker.tabc
test -x "$tmp/bin/ai6-tui"
# Offline startup failure: with an empty HOME the backend has no auth, so
# serve dies during startup; airun must report it and leave the stderr log.
home=$(mktemp -d)
rc=0
out=$(env -u TINYACTOR_HOME HOME="$home" "$tmp/bin/airun" --id install-offline-test 2>&1) || rc=$?
if [ "$rc" -eq 0 ]; then
  printf '%s\n' "$out" >&2
  echo 'install smoke: airun should fail without backend auth' >&2
  exit 1
fi
printf '%s\n' "$out" | grep -q 'serve process exited during startup'
log=$(ls "$home"/.ai/runs/.ai-stderr-*.log 2>/dev/null | head -n1)
if [ -z "$log" ]; then
  printf '%s\n' "$out" >&2
  echo 'install smoke: no backend stderr log' >&2
  exit 1
fi
grep -q 'empty baseUrl' "$log"
# 回归：控制命令在非仓库 cwd 中不得执行 git 或加载 agent 配置。
mkdir -p "$tmp/shim" "$tmp/watch-home/.ai"
printf '%s\n' '#!/bin/sh' 'echo called >> "$GIT_CALL_LOG"' 'exit 1' > "$tmp/shim/git"
chmod +x "$tmp/shim/git"
rc=0
out=$(env -u TINYACTOR_HOME HOME="$tmp/watch-home" GIT_CALL_LOG="$tmp/git-calls" PATH="$tmp/shim:$PATH" "$tmp/bin/ai" watch --id missing 2>&1) || rc=$?
if [ "$rc" -eq 0 ] || [ -e "$tmp/git-calls" ]; then
  printf '%s\n' "$out" >&2
  echo 'install smoke: watch must not invoke git' >&2
  exit 1
fi
printf '%s\n' "$out" | grep -q 'no running run found'
if printf '%s\n' "$out" | grep -Eq 'WARN (models|missing API key)'; then
  printf '%s\n' "$out" >&2
  echo 'install smoke: watch must not initialize agent configuration' >&2
  exit 1
fi
printf '%s\n' 'install smoke: PASS'