#!/bin/sh
# 用独立 VM 验证启动方退出后再读取输入，以及无会话 VM 时的硬截止。
set -eu
cd "$(dirname "$0")/.."
ta=${TA:-vendor/tinyactor/tinyactor}
root=$(mktemp -d "${TMPDIR:-/tmp}/ai6-worker-offline.XXXXXX")
root=$(cd "$root" && pwd -P)
trap 'for d in "$root/input" "$root/deadline"; do
  for f in meta.json result.json launch claimed output.log owner.lock route.lock go ready; do
    if [ -f "$d/$f" ]; then rm "$d/$f"; fi
  done
  if [ -d "$d" ]; then rmdir "$d"; fi
done
for image in "$root/test.tabc" "$root/worker.tabc"; do
  if [ -f "$image" ]; then rm "$image"; fi
done
rmdir "$root"' EXIT
# 独立启动 API 需要实际可执行文件的绝对路径。
ta=$(command -v "$ta")
tavm=$(cd "$(dirname "$ta")" && pwd -P)/tavm
image=$root/worker.tabc
"$ta" build src/task_worker_main.ta "$image"
"$ta" build tests/task_worker_preview.ta "$root/test.tabc"
await_result() {
  i=0
  while [ ! -f "$1/result.json" ] && [ "$i" -lt 400 ]; do
    sleep .025
    i=$((i + 1))
  done
  test -f "$1/result.json"
}
AI6_TASK_TEST_ENV='inherited value' "$tavm" -q "$root/test.tabc" launch "$tavm" "$image" "$root/input" input
test ! -e "$root/input/result.json"
: > "$root/input/go"
await_result "$root/input"
"$tavm" -q "$root/test.tabc" verify "$root/input" input
"$tavm" -q "$root/test.tabc" launch "$tavm" "$image" "$root/deadline" deadline
test ! -e "$root/deadline/result.json"
await_result "$root/deadline"
"$tavm" -q "$root/test.tabc" verify "$root/deadline" deadline
