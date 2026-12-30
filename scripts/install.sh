#!/bin/sh
# Install a versioned TinyActor bundle, then atomically switch the entrypoint.
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
prefix=${PREFIX:-"$HOME/.local"}
mkdir -p "$prefix/bin/ai6"
bindir=$(CDPATH= cd -- "$prefix/bin" && pwd)
make -C "$root" build
ta=${TA:-${TINYACTOR_HOME:-}}
if [ -z "$ta" ]; then
  compiler=$(command -v tinyactor 2>/dev/null || true)
  if [ -n "$compiler" ]; then ta=$(dirname "$compiler"); else ta="$root/vendor/tinyactor"; fi
elif [ ! -d "$ta" ]; then
  ta=$(dirname "$ta")
fi
bundle=$(mktemp -d "$bindir/ai6/bundle.XXXXXXXX")
mkdir -p "$bundle/bin" "$bundle/build" "$bundle/runtime/lib"
cp "$root/bin/ai" "$bundle/bin/ai6"
cp "$root/build/ai6.tabc" "$root/build/task_worker.tabc" "$bundle/build/"
cp "$ta/tavm" "$bundle/runtime/tavm"
for lib in "$ta"/lib/*.so "$ta"/lib/*.dylib; do
  if [ -f "$lib" ]; then cp "$lib" "$bundle/runtime/lib/"; fi
done
cat > "$bundle/bin/ai" <<'WRAPPER'
#!/bin/sh
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
TINYACTOR_HOME="$root/runtime"; export TINYACTOR_HOME
exec "$root/bin/ai6" "$@"
WRAPPER
chmod +x "$bundle/bin/ai" "$bundle/bin/ai6" "$bundle/runtime/tavm"
# Point "current" at the fresh bundle; older bundles stay for running processes.
ln -sfn "$bundle" "$bindir/ai6/current"

# ai entrypoint: forward to the current bundle's wrapper, which resolves the
# bundled runtime. Resolve through PATH when invoked by bare name.
tmp=$(mktemp "$bindir/.ai-entry.XXXXXXXX")
cat > "$tmp" <<'WRAPPER'
#!/bin/sh
self=$0
case $self in
  */*) ;;
  *) self=$(command -v -- "$self" 2>/dev/null || true) ;;
esac
[ -n "$self" ] || self=$0
bindir=$(CDPATH= cd -- "$(dirname -- "$self")" && pwd)
if [ "${1:-}" = "run6" ]; then shift; exec "$bindir/airun" "$@"; fi
exec "$bindir/ai6/current/bin/ai" "$@"
WRAPPER
chmod +x "$tmp"
mv -f "$tmp" "$bindir/ai"

# TUI frontend (pure ACP client) and the airun launcher script.
tmp=$(mktemp "$bindir/.ai6-tui.XXXXXXXX")
# -mod=mod: the root vendor/ tree belongs to TinyActor deps (no modules.txt),
# so Go must not switch into auto vendor mode.
(cd "$root" && go build -mod=mod -o "$tmp" ./cmd/ai6-tui)
mv -f "$tmp" "$bindir/ai6-tui"
tmp=$(mktemp "$bindir/.airun.XXXXXXXX")
cp "$root/scripts/airun" "$tmp"
chmod +x "$tmp"
mv -f "$tmp" "$bindir/airun"
printf 'Installed %s with bundle %s\n' "$bindir/ai" "$bundle"
