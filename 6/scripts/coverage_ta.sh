#!/bin/bash
# 单测和场景各自编译成插桩镜像，保留每个镜像独立的 map/dump。
set -eu
root=$(pwd -P)
ta_root=$(cd "$(dirname "$TA")" && pwd -P)
out=$(mktemp -d "$root/build/coverage-ta.XXXXXXXX")
mkdir -p "$out/raw/maps" "$out/raw/dumps" "$out/images" "$out/cache"
echo "coverage-ta output: $out"
for source in "$@"; do
  name=$(basename "$source" .ta)
  map_dir="$out/raw/maps/$name"
  dump_dir="$out/raw/dumps/$name"
  mkdir -p "$map_dir" "$dump_dir"
  echo "== $source =="
  (cd "$ta_root" && TA_ACTOR_HEAP=1073741824 ./tavm -q lib/bootstrap.tabc --cov "$root/$source" "$out/images/$name.tabc" "$out/cache")
  cp "$out/images/$name.tabc.covmap" "$map_dir/map.covmap"
  if ! "$TIMEOUT" --signal=TERM --kill-after=5s "$AI6_TEST_TIMEOUT" env \
    TA_ACTOR_HEAP="$TA_TEST_HEAP" TA_COV_DUMP_DIR="$dump_dir" NWORKERS="$NWORKERS" \
    AI6_HYDRATE_COMPACTION_CORPUS="${AI6_HYDRATE_COMPACTION_CORPUS:-/tmp/W4-2-compaction-corpus.jsonl}" \
    "$ta_root/tavm" -q "$out/images/$name.tabc" > "$out/$name.log" 2>&1; then
    cat "$out/$name.log"
    exit 1
  fi
  cat "$out/$name.log"
  if grep -q 'FAIL -' "$out/$name.log"; then
    echo "coverage-ta: failure marker in $source" >&2
    exit 1
  fi
done
python3 scripts/coverage_report.py "$root" "$out/raw" "$out/report.txt"
if [ -d "$out/raw/maps/scenarios_test" ]; then
  python3 scripts/coverage_report.py "$root" "$out/raw" "$out/scenarios.txt" scenarios_test
  unit_names=()
  for map in "$out"/raw/maps/*; do
    name=$(basename "$map")
    [ "$name" = scenarios_test ] || unit_names+=("$name")
  done
  if [ "${#unit_names[@]}" -gt 0 ]; then
    python3 scripts/coverage_report.py "$root" "$out/raw" "$out/unit.txt" "${unit_names[@]}"
  fi
fi
