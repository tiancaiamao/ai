#!/bin/sh
# Offline test of the airun launcher with a stub backend and stub TUI:
# flag forwarding, run-id/socket handshake, TUI invocation, serve cleanup,
# and exit-code propagation. No TA build or network needed.
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/airun-test.XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/home"

# Stub backend: records args, publishes a run id, fakes the control socket,
# then idles until TERM'd (like the real serve).
cat > "$tmp/backend" <<EOF
#!/bin/sh
for a in "\$@"; do printf '%s\n' "\$a" >> "$tmp/backend.args"; done
idfile=""
prev=""
for a in "\$@"; do
  if [ "\$prev" = "--id-file" ]; then idfile="\$a"; fi
  prev="\$a"
done
runid="stub-run-\$\$"
printf '%s' "\$runid" > "\$idfile"
mkdir -p "$tmp/home/.ai/runs/\$runid"
: > "$tmp/home/.ai/runs/\$runid/control.sock"
printf '%s\n' "\$\$" > "$tmp/backend.pid"
printf '%s\n' "\$runid" > "$tmp/runid"
trap 'kill \$child 2>/dev/null; exit 0' TERM INT
sleep 300 &
child=\$!
wait \$child
EOF

# Stub TUI: records args; exit code controlled by STUB_TUI_RC.
cat > "$tmp/tui" <<EOF
#!/bin/sh
for a in "\$@"; do printf '%s\n' "\$a" >> "$tmp/tui.args"; done
exit "\${STUB_TUI_RC:-0}"
EOF

cat > "$tmp/tui-fail" <<EOF
#!/bin/sh
for a in "\$@"; do printf '%s\n' "\$a" >> "$tmp/tui.args"; done
exit 3
EOF
chmod +x "$tmp/backend" "$tmp/tui" "$tmp/tui-fail"

# --- existing literal template must not block startup on BSD mktemp ---
printf 'preserve' > "$tmp/ai6-run-XXXXXX.id"
TMPDIR="$tmp" HOME="$tmp/home" "$root/scripts/airun" \
  --backend "$tmp/backend" --tui "$tmp/tui"
[ "$(cat "$tmp/ai6-run-XXXXXX.id")" = preserve ] || { echo 'airun: clobbered existing file' >&2; exit 1; }

# --- happy path: flags forwarded, TUI gets the run id, serve is stopped ---
HOME="$tmp/home" "$root/scripts/airun" \
  --backend "$tmp/backend" --tui "$tmp/tui" \
  --name "stub test" --role coder --input "hello there"
rc=$?
[ "$rc" -eq 0 ] || { echo "airun: happy path exit = $rc" >&2; exit 1; }

grep -qx -- '--id-file' "$tmp/backend.args" || { echo "airun: backend missing --id-file" >&2; exit 1; }
grep -qx -- '--name' "$tmp/backend.args" || { echo "airun: backend missing --name" >&2; exit 1; }
grep -qx -- 'stub test' "$tmp/backend.args" || { echo "airun: backend missing --name value" >&2; exit 1; }
grep -qx -- '--role' "$tmp/backend.args" || { echo "airun: backend missing --role" >&2; exit 1; }

runid=$(cat "$tmp/runid")
grep -qx -- '--id' "$tmp/tui.args" || { echo "airun: tui missing --id" >&2; exit 1; }
grep -qxF -- "$runid" "$tmp/tui.args" || { echo "airun: tui missing run id $runid" >&2; exit 1; }
grep -qx -- '--input' "$tmp/tui.args" || { echo "airun: tui missing --input" >&2; exit 1; }
grep -qxF -- 'hello there' "$tmp/tui.args" || { echo "airun: tui missing input text" >&2; exit 1; }

# The real serve must be gone once airun returns (cleanup trap).
backend_pid=$(cat "$tmp/backend.pid")
if kill -0 "$backend_pid" 2>/dev/null; then
  echo "airun: stub backend $backend_pid still running after exit" >&2
  exit 1
fi

# --- exit code propagates from the TUI ---
rm -f "$tmp/backend.args" "$tmp/tui.args"
rc=0
HOME="$tmp/home" "$root/scripts/airun" \
  --backend "$tmp/backend" --tui "$tmp/tui-fail" || rc=$?
[ "$rc" -eq 3 ] || { echo "airun: exit propagation = $rc, want 3" >&2; exit 1; }

# --- unknown flag is rejected ---
rc=0
HOME="$tmp/home" "$root/scripts/airun" --bogus || rc=$?
[ "$rc" -eq 2 ] || { echo "airun: unknown-flag exit = $rc, want 2" >&2; exit 1; }

printf '%s\n' 'airun launcher test: PASS'