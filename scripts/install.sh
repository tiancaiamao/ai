#!/bin/sh
# Install one immutable ai6 bundle and the matching Go frontend.
set -eu
bindir=${GOBIN:-$(go env GOBIN)}
if [ -z "$bindir" ]; then bindir="$(go env GOPATH | cut -d: -f1)/bin"; fi
mkdir -p "$bindir/ai6"
bindir=$(CDPATH= cd -- "$bindir" && pwd)
make -C 6 build
# The build gate verifies this toolchain against 6/tinyactor.lock.
ta=${TA:-${TINYACTOR_HOME:-}}
if [ -z "$ta" ]; then
  compiler=$(command -v tinyactor 2>/dev/null || true)
  if [ -n "$compiler" ]; then ta=$(dirname "$compiler"); else ta="$PWD/6/vendor/tinyactor"; fi
elif [ ! -d "$ta" ]; then
  ta=$(dirname "$ta")
fi
bundle=$(mktemp -d "$bindir/ai6/bundle.XXXXXXXX")
id=${bundle##*/}
mkdir -p "$bundle/bin" "$bundle/build" "$bundle/runtime"
cp 6/bin/ai "$bundle/bin/ai6"
cp 6/build/ai6.tabc 6/build/task_worker.tabc "$bundle/build/"
cp "$ta/tavm" "$bundle/runtime/tavm"
mkdir -p "$bundle/runtime/lib"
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
# Build beside the destination, then rename so a failed build leaves ai intact.
tmp=$(mktemp "$bindir/.ai-install.XXXXXXXX")
go build -ldflags "-X github.com/tiancaiamao/ai/subcommand/run.run6BundleID=$id" -o "$tmp" ./cmd/ai
mv -f "$tmp" "$bindir/ai"
printf 'Installed %s with ai6 bundle %s\n' "$bindir/ai" "$id"