#!/bin/sh
# Install a versioned TinyActor bundle, then atomically switch the entrypoint.
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
prefix=${PREFIX:-"$HOME/.local"}
mkdir -p "$prefix/bin/ai6"
bindir=$(CDPATH= cd -- "$prefix/bin" && pwd)
make -C "$root/6" build
ta=${TA:-${TINYACTOR_HOME:-}}
if [ -z "$ta" ]; then
  compiler=$(command -v tinyactor 2>/dev/null || true)
  if [ -n "$compiler" ]; then ta=$(dirname "$compiler"); else ta="$root/6/vendor/tinyactor"; fi
elif [ ! -d "$ta" ]; then
  ta=$(dirname "$ta")
fi
bundle=$(mktemp -d "$bindir/ai6/bundle.XXXXXXXX")
mkdir -p "$bundle/bin" "$bundle/build" "$bundle/runtime/lib"
cp "$root/6/bin/ai" "$bundle/bin/ai6"
cp "$root/6/build/ai6.tabc" "$root/6/build/task_worker.tabc" "$bundle/build/"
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
id=${bundle##*/}
tmp=$(mktemp "$bindir/.ai-install.XXXXXXXX")
(cd "$root" && go build -ldflags "-X github.com/tiancaiamao/ai/subcommand/run.run6BundleID=$id" -o "$tmp" ./cmd/ai)
mv -f "$tmp" "$bindir/ai"
printf 'Installed %s with bundle %s\n' "$bindir/ai" "$bundle"
