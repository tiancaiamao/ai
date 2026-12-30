#!/bin/bash
# tests/pool.sh — 并发跑 tests/*_test.ta 的最小调度器（Makefile test target 调用）。
#
# 每个测试是独立进程（$(TA) run 各自编译 + 运行），串行 for 循环把多核晾着：
# CI 实测 36 个文件串行 19m42s。把文件摊到 $JOBS 个 worker 并发跑，各自输出
# 落盘，结束后按命令行顺序重放日志——stdout 时序与串行一致，结论语义不变：
# 按序遇到第一个失败（含 wall-clock 超时）即以其 rc 退出。
#
# 共享状态审计（2026-12-09，并行化的前提）：tests/tmp 下所有路径要么带
# monotonic_ms 后缀（acp-client-timeout-*.sock、ai6-w23-*），要么固定名但全库
# 仅一个测试文件使用（w11-prod-filter、scenarios_fake_llm_requests.jsonl）；
# unix socket 路径同理。新增测试往 tests/tmp 写文件时必须保持这条纪律，
# 否则并行会互相踩踏。
#
# 每文件 wall-clock 秒数记录在 <out>/<name>.secs：重放头标注 `[Ns]`，PASS 行
# 后附最慢 5 个文件——CI 分片（Makefile SHARD=i/n）调平与回归排查的数据面，
# 不改变任何语义（顺序/rc 与原来逐字节一致）。
#
# 环境由 Makefile export：TA / TIMEOUT / AI6_TEST_TIMEOUT / TA_TEST_HEAP / TEST_JOBS。
# JOBS = TEST_JOBS 显式值（=1 退回串行，定位单个文件时用）；否则取核数封顶 8
# （CI ubuntu runner 4 核）。不感知 jobserver：本 target 只被无 -j 的 make 调用，
# 不存在两层并发。

jobs="${TEST_JOBS:-}"
if [ -z "$jobs" ]; then
  jobs=$(nproc 2>/dev/null || sysctl -n hw.ncpu 2>/dev/null || echo 1)
  [ "$jobs" -gt 8 ] && jobs=8
fi
[ "$jobs" -lt 1 ] && jobs=1

if [ -z "$1" ]; then echo "usage: pool.sh <out_dir> <file.ta>..." >&2; exit 2; fi
out_dir="$1"; shift
mkdir -p "$out_dir"

pids=()
for f in "$@"; do
  base=$(basename "$f" .ta)
  (
    t0=$(date +%s)
        "$TIMEOUT" --signal=TERM --kill-after=5s "$AI6_TEST_TIMEOUT" \
      env TA_ACTOR_HEAP="$TA_TEST_HEAP" "$TA" run "$f"
    echo $? > "$out_dir/$base.status"
    echo $(( $(date +%s) - t0 )) > "$out_dir/$base.secs"
  ) > "$out_dir/$base.log" 2>&1 &
  pids+=("$!")
  # 跑满 jobs 个就等最旧的一个结束腾出空位（wait -n 需要 bash 4，macOS 自带 3.2）
  if [ "${#pids[@]}" -ge "$jobs" ]; then
    wait "${pids[0]}" || true
    pids=("${pids[@]:1}")
  fi
done
for p in ${pids[@]+"${pids[@]}"}; do wait "$p" || true; done

# 按原顺序重放：输出与串行一致；第一个失败以其 rc 退出。
for f in "$@"; do
  base=$(basename "$f" .ta)
  secs=""
  [ -f "$out_dir/$base.secs" ] && secs=" [$(cat "$out_dir/$base.secs")s]"
  echo "== $f ==$secs"
  cat "$out_dir/$base.log"
  if [ -f "$out_dir/$base.status" ]; then
    st=$(cat "$out_dir/$base.status")
  else
    st=1  # worker 被外力杀死，连 status 都没写出来
  fi
  if [ "$st" -ne 0 ]; then
    if [ "$st" -eq 124 ] || [ "$st" -eq 137 ]; then
      echo "FAIL - $f: wall-clock timeout after ${AI6_TEST_TIMEOUT}s" >&2
    fi
    exit "$st"
  fi
done
echo "test-pool: PASS ($# files, jobs=$jobs)"
{
  for s_file in "$out_dir"/*.secs; do
    [ -e "$s_file" ] || continue
    echo "$(basename "$s_file" .secs) $(cat "$s_file")"
  done
} | sort -k2 -rn | head -5 | awk '{ printf "slowest: %s %ss\n", $1, $2 }'