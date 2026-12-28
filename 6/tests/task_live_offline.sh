#!/bin/sh
# 使用编译后的独立 worker 核实实际前台完成和持久交接。
set -eu
cd "$(dirname "$0")/.."
ta=${TA:-vendor/tinyactor/tinyactor}
ta=$(command -v "$ta")
tavm=$(cd "$(dirname "$ta")" && pwd -P)/tavm
root=$(mktemp -d "${TMPDIR:-/tmp}/ai6-task-live.XXXXXX")
root=$(cd "$root" && pwd -P)
trap 'for d in "$root/tasks/"*; do
  if [ -d "$d" ]; then
    for f in "$d/"*; do if [ -f "$f" ]; then rm "$f"; fi; done
    rmdir "$d"
  fi
done
if [ -f "$root/tasks/.registry.lock" ]; then rm "$root/tasks/.registry.lock"; fi
rmdir "$root/tasks"
for image in "$root/test.tabc" "$root/worker.tabc"; do
  if [ -f "$image" ]; then rm "$image"; fi
done
rmdir "$root"' EXIT
mkdir "$root/tasks"
"$ta" build src/task_worker_main.ta "$root/worker.tabc"
"$ta" build tests/task_live_preview.ta "$root/test.tabc"
"$tavm" -q "$root/test.tabc" "$tavm" "$root/worker.tabc" "$root/tasks"