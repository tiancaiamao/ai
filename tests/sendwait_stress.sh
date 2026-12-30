#!/bin/bash
# tests/sendwait_stress.sh — B2：N 次真实模型 send --wait 存活性压测（默认 10）。
# 不在四门/默认 smoke 中运行；make test-sendwait-stress 或 check-real 带 AI6_SENDWAIT_STRESS=1 调用。
# 每次断言 exit=0 且恰好一个 TurnEnd(done)；任一超时即判失败，不用客户端超时掩盖丢事件。
set -euo pipefail

ROOT=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
AI="$ROOT/bin/ai"
MODEL="${AI6_REAL_MODEL:-ollama/qwen}"
N="${AI6_SENDWAIT_N:-10}"
LOG_DIR="$ROOT/tests/tmp"
mkdir -p "$LOG_DIR"

die() {
  echo "SENDWAIT-STRESS-FAIL: $*" >&2
  exit 1
}

limited() {
  local tmo=$1 out=$2 err=$3; shift 3
  set +e
  timeout "$tmo" "$@" > "$out" 2> "$err"
  local code=$?
  set -e
  [ "$code" -ne 124 ] && [ "$code" -ne 137 ] || \
    die "timeout(${tmo}s) exit=$code: $* (stderr: $(head -c 300 "$err"))"
  return "$code"
}

WORK=""
TMUX_SOCK=""
RUN_ID=""
cleanup() {
  local code=$?
  set +e
  if [ -n "$RUN_ID" ] && [ -n "$TMUX_SOCK" ]; then
    tmux -L "$TMUX_SOCK" kill-session -t "$RUN_ID" 2>/dev/null
  fi
  if [ -n "$WORK" ] && [ -d "$WORK" ]; then
    if [ "$code" -eq 0 ]; then /bin/rm -rf -- "$WORK"; else \
      echo "SENDWAIT-STRESS-FAIL workspace kept: $WORK" >&2; fi
  fi
  set -e
  return "$code"
}

main() {
  [ -x "$AI" ] || die "bin/ai missing; run make build first"
  command -v tmux >/dev/null || die "tmux not found"
  command -v timeout >/dev/null || die "timeout not found"

  WORK=$(mktemp -d "${TMPDIR:-/tmp}/ai6-sendwait-stress.XXXXXX")
  trap cleanup EXIT INT TERM
  TMUX_SOCK="b2stress-$$"
  RUN_ID="b2-sendwait-$$-$RANDOM"
  local IDFILE="$WORK/run.id"
  tmux -L "$TMUX_SOCK" new-session -d -s "$RUN_ID" \
    "cd '$ROOT' && '$AI' serve --model '$MODEL' --id '$RUN_ID' --id-file '$IDFILE' > '$WORK/serve.log' 2>&1"

  local ready=0 i
  for i in $(seq 1 150); do
    if [ -s "$IDFILE" ]; then ready=1; break; fi
    sleep 0.2
  done
  [ "$ready" -eq 1 ] || die "serve 未在 30s 内写出 id-file (stderr: $(head -c 300 "$WORK/serve.log"))"

  for i in $(seq 1 "$N"); do
    local code=0
    limited 180 "$WORK/send-$i.out" "$WORK/send-$i.err" \
            "$AI" send --id "$RUN_ID" --wait "只回复 STRESS-OK-${i}，不要调用任何工具。" || code=$?
    [ "$code" -eq 0 ] || die "send #$i exit=$code (stderr: $(head -c 400 "$WORK/send-$i.err"))"
    python3 - "$WORK/send-$i.out" "$i" <<'PY'
import json, sys
path, idx = sys.argv[1], sys.argv[2]
reasons = []
usage = []
for line in open(path, encoding='utf-8', errors='replace'):
    if not line.strip():
        continue
    ev = json.loads(line)
    if ev.get('method') == 'update':

        event = ev.get('params', {}).get('event', {})
        if event.get('type') == 'TurnEnd':
            reasons.append(event.get('reason'))
        # D19/W3-4b：usage_update 只落 ContextUsage(used,size)，旧 TokenUsage 是回归。
        if event.get('type') in ('ContextUsage', 'TokenUsage'):
            usage.append(event)

if reasons != ['done']:
    print('SENDWAIT-STRESS-FAIL: send #%s TurnEnd=%r want [done]' % (idx, reasons),
          file=sys.stderr)
    raise SystemExit(1)
bad_usage = [e for e in usage
             if e.get('type') != 'ContextUsage'
             or not isinstance(e.get('used'), int)
             or not isinstance(e.get('size'), int)]
if not usage or bad_usage:
    print('SENDWAIT-STRESS-FAIL: send #%s usage=%r want ContextUsage(used,size)'
          % (idx, usage[:2]), file=sys.stderr)
    raise SystemExit(1)
print('  ok send #%s exit=0 TurnEnd=done ContextUsage=%d' % (idx, len(usage)))
PY
  done

  local kcode=0
  limited 30 "$WORK/kill.out" "$WORK/kill.err" "$AI" kill --id "$RUN_ID" || kcode=$?
  [ "$kcode" -eq 0 ] || die "kill exit=$kcode (stderr: $(head -c 300 "$WORK/kill.err"))"
  echo "SENDWAIT-STRESS PASS: n=$N model=$MODEL run=$RUN_ID"
}

main "$@"