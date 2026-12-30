#!/bin/sh
# tests/e2e/skip_gate.sh — W9-2 G9.2：E2E skip 契约自动化门。
#
# 契约（T7/T8 + .pge/tasks/task-W9-2.md）：
#   E2E_BASE_URL 指向必然拒绝的本地端口（127.0.0.1:9）+ E2E_ALLOW_UNREACHABLE=1
#   → runner 必须 SKIP（exit 0 且输出明确 SKIP 标记），而不是崩/失败。
#
# 对照场景（不设 E2E_ALLOW_UNREACHABLE 时不得静默 SKIP）会真跑 case，
# 不进日常门；实测证据登记在 tests/ORIGIN.md W9-2 节。
# 变异演练（反转/删除 skip 判断本门必须变红）记录在同一节。
set -u
cd "$(dirname "$0")/../.." || exit 1

CASE=tests/e2e/cases/file-read-answer.json
if [ ! -f "$CASE" ]; then
  echo "FAIL skip-gate: missing $CASE"
  exit 1
fi

out=$(E2E_BASE_URL=http://127.0.0.1:9/v1 E2E_ALLOW_UNREACHABLE=1 \
  python3 tests/e2e/run_cases.py --model ollama/qwen "$CASE" 2>&1)
rc=$?
printf '%s\n' "$out"

if [ "$rc" -ne 0 ]; then
  echo "FAIL skip-gate: exit=$rc (want 0: unreachable must SKIP, not fail)"
  exit 1
fi
if ! printf '%s\n' "$out" | grep -q "SKIP"; then
  echo "FAIL skip-gate: no SKIP marker in output"
  exit 1
fi
echo "skip-gate: PASS"