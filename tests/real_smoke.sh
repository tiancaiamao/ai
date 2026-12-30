#!/bin/bash
# tests/real_smoke.sh — L3-real：真实模型 / 真实 HOME 的机械流程门禁。
# serve → send --wait（工具改文件）→ WAL/meta → watch --follow → /compact（无 --wait）
# → 归档页/快照 → 原版 ai history 交叉读 → ai ls → ai kill → 只清理自己的临时目录。
# 绝不删除 / 改写既有会话；每个等待都有显式 timeout；失败保留 WORK 供诊断。
set -euo pipefail

ROOT=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
AI="$ROOT/bin/ai"
ORIG_AI="${AI6_ORIG_AI:-/Users/genius/go/bin/ai}"
MODEL="${AI6_REAL_MODEL:-ollama/qwen}"
# macOS TMPDIR 常以 / 结尾：原生拼接会产生 T//...，真模型把双斜杠判为非法路径。
TMP_ROOT="${TMPDIR:-/tmp}"
TMP_ROOT="${TMP_ROOT%/}"
LOG_DIR="$ROOT/tests/tmp"

LOG="$LOG_DIR/real_smoke.log"
mkdir -p "$LOG_DIR"
: > "$LOG"
exec > >(tee "$LOG") 2>&1

# W2-4c：非 --wait 与原版一致，写完帧即返回；WAL 断言改由脚本侧有界轮询。
# 沿用 B3.2 纪律：任何等待都有明确上限，超时必须显式报错而不是静默通过。
COMPACT_SEND_TIMEOUT=120
COMPACT_WAL_WAIT_SEC=60

die() {
  echo "REAL-SMOKE-FAIL: $*" >&2
  exit 1
}

ok() { echo "  ok $*"; }

check_file_contains() {
  local file=$1 needle=$2 label=$3
  grep -Fq -- "$needle" "$file" || die "$label: 未找到 [$needle]，文件=$file"
  ok "$label: $needle"
}

check_no_diagnostics() {
  local file=$1 label=$2
  if grep -Eq '^(ai6: legacy base|ai: )' "$file"; then
    die "$label: stdout 混入诊断: $(grep -E '^(ai6: legacy base|ai: )' "$file" | head -2)"
  fi
  python3 - "$file" "$label" <<'PY'
import json, sys
bad = []
for i, ln in enumerate(open(sys.argv[1], encoding='utf-8', errors='replace'), 1):
    if not ln.strip():
        continue
    try:
        json.loads(ln)
    except Exception as exc:
        bad.append(f"line {i}: {exc}: {ln[:80]}")
if bad:
    print("REAL-SMOKE-FAIL: " + sys.argv[2] + " stdout not NDJSON: " + "; ".join(bad[:3]),
          file=sys.stderr)
    raise SystemExit(1)
print("  ok " + sys.argv[2] + " stdout NDJSON (all lines parse)")
PY
}

# D19/W3-4b：usage_update 的 stdout 字面行只认 ContextUsage(used,size)。
# 形状校验与存在性要求分开：原版 replayHistory 不发 usage_update
# （/Users/genius/project/ai/pkg/protocol/acp.go:350-410），
# watch --follow --session 1 的事后回放可以没有 usage 行；send 的新 turn 仍必须有。
check_usage_shape() {
  local file=$1 label=$2
  python3 - "$file" "$label" <<'PY'
import json, sys
path, label = sys.argv[1], sys.argv[2]
legacy, context, bad = 0, 0, []
for ln in open(path, encoding='utf-8', errors='replace'):
    if not ln.strip():
        continue
    event = json.loads(ln).get('params', {}).get('event', {})
    if event.get('type') == 'TokenUsage':
        legacy += 1
    elif event.get('type') == 'ContextUsage':
        context += 1
        if not isinstance(event.get('used'), int) or not isinstance(event.get('size'), int):
            bad.append(event)
if legacy or bad:
    print("REAL-SMOKE-FAIL: %s usage line shape: TokenUsage=%d ContextUsage=%d bad=%r"
          % (label, legacy, context, bad[:2]), file=sys.stderr)
    raise SystemExit(1)
print("  ok %s usage line shape: ContextUsage=%d, no legacy TokenUsage" % (label, context))
PY
}

check_usage_present() {
  local file=$1 label=$2
  check_usage_shape "$file" "$label"
  grep -Fq '"type":"ContextUsage"' "$file" || die "$label: 缺少 ContextUsage(used,size) 行"
    ok "$label: ContextUsage 存在"
}

# 用本轮随机 nonce 的目标路径定位本轮 WAL；run id / 固定文件名可能被别的会话回显。
# 早于 /compact 调用一次拿到 toolCall args，/compact 之后可再调用一次复核。
find_session_dir() {
  local out="$1" nonce="$2"
  python3 - "$HOME" "$ROOT" "$START_TS" "$WORK" "$out" "$nonce" <<'PY'
import os, sys
home, repo_root, after, work, out, nonce = sys.argv[1:]

sanitized = "--" + repo_root.lstrip("/").replace("/", "-").replace("\\", "-").replace(":", "-") + "--"
root = os.path.join(home, ".ai", "sessions", sanitized)
marker = os.path.join(work, "marker-" + nonce + ".py")
found = []
for name in os.listdir(root):
    p = os.path.join(root, name, "messages.jsonl")
    if not os.path.isfile(p):
        continue
    try:
        if os.path.getmtime(p) < float(after) - 2:
            continue
        with open(p, encoding="utf-8", errors="replace") as fh:
            if not any(marker in line for line in fh):
                continue
    except OSError:
        continue
    found.append(p)
if len(found) != 1:
    print("REAL-SMOKE-FAIL: 本轮 WAL 不唯一: " + repr(found), file=sys.stderr)
    raise SystemExit(1)
path = os.path.dirname(found[0])
open(out, "w").write(path + "\n")
print("  ok session dir (by unique prompt target): " + path)
PY
}

# 每个外部等待都带 timeout；124/137 明确报超时，不静默。
limited() {
  local tmo=$1 out=$2 err=$3; shift 3
  set +e
  timeout "$tmo" "$@" > "$out" 2> "$err"
  local code=$?
  set -e
  if [ "$code" -eq 124 ] || [ "$code" -eq 137 ]; then
    die "timeout(${tmo}s) exit=$code: $* (stderr: $(head -c 300 "$err"))"
  fi
  return "$code"
}

# 单调时钟毫秒数，避免 macOS date 不支持 %N。
now_ms() {
  python3 -c 'import time; print(int(time.monotonic() * 1000))'
}

elapsed_ms() {
  python3 - "$1" "$2" <<'PY'
import sys
print(int(sys.argv[2]) - int(sys.argv[1]))
PY
}

# 非 --wait 的 /compact 不再靠 CLI 阻塞凑时序：有界轮询 WAL，超时明确失败。
wait_wal_compaction() {
  local wal=$1 deadline=$((SECONDS + COMPACT_WAL_WAIT_SEC))
  while :; do
    if grep -Fq -- '"type":"compaction"' "$wal"; then
      ok "WAL compaction via bounded wait (<=${COMPACT_WAL_WAIT_SEC}s)"
      return 0
    fi
    [ "$SECONDS" -lt "$deadline" ] || break
    sleep 0.5
  done
  die "WAL compaction 未在 ${COMPACT_WAL_WAIT_SEC}s 内出现（有界等待超时）: $wal"
}
# 真模型为了读仓库外 temp 路径，偶尔在 cwd 建 ai6-real-smoke.* symlink；

# 只清理指向本脚本临时目录家族的 symlink，绝不删普通文件/目录。
cleanup_model_links() {
  local link target
  for link in "$ROOT"/ai6-real-smoke.*; do
    [ -L "$link" ] || continue
    target=$(readlink "$link" || true)
    case "$target" in
      "$TMP_ROOT"/ai6-real-smoke.*|/tmp/ai6-real-smoke.*|/var/folders/*/ai6-real-smoke.*)
        /bin/rm -f -- "$link"
        echo "cleanup: removed model-created symlink $link -> $target"
        ;;
    esac
  done
}

WORK=""
TMUX_SOCK=""
RUN_ID=""
cleanup() {
  local code=$?
  set +e
  cleanup_model_links
  if [ -n "$RUN_ID" ] && [ -n "$TMUX_SOCK" ]; then
    tmux -L "$TMUX_SOCK" kill-session -t "$RUN_ID" 2>/dev/null
  fi
  if [ -n "$WORK" ] && [ -d "$WORK" ]; then
    if [ -n "$RUN_ID" ]; then
      local KEEP="$LOG_DIR/runs/$RUN_ID"
      mkdir -p "$KEEP"
      cp "$WORK"/*.log "$WORK"/*.out "$WORK"/*.err "$WORK"/marker-*.py "$WORK"/check-*.py "$KEEP"/ 2>/dev/null || true
      echo "artifacts: $KEEP"
    fi
    if [ "$code" -eq 0 ]; then
      /bin/rm -rf -- "$WORK"
      echo "cleanup: removed temporary workspace $WORK (session dirs kept)"
    else
      echo "REAL-SMOKE-FAIL workspace kept for diagnosis: $WORK" >&2
    fi
  fi
  set -e
  return "$code"
}

main() {
  [ -x "$AI" ] || die "bin/ai missing; run make build first"
  command -v tmux >/dev/null || die "tmux not found"
  command -v timeout >/dev/null || die "timeout not found"
  [ -x "$ORIG_AI" ] || die "original ai not found: $ORIG_AI (override AI6_ORIG_AI)"
  python3 - "$HOME" "$MODEL" <<'PY'
import json, pathlib, sys
home = pathlib.Path(sys.argv[1])
model = sys.argv[2]
auth = home / ".ai" / "auth.json"
models = home / ".ai" / "models.json"
if not auth.is_file() or not models.is_file():
    print("REAL-SMOKE-FAIL: 缺少真实端点配置 " + str(auth) + " / " + str(models), file=sys.stderr)
    raise SystemExit(1)
a = json.loads(auth.read_text())
m = json.loads(models.read_text())
provider = model.split("/", 1)[0] if "/" in model else ""
entry = a.get(provider) if provider else None
key = ""
if isinstance(entry, str):
    key = entry
elif isinstance(entry, dict):
    key = entry.get("apiKey") or entry.get("key") or entry.get("token") or ""
if not key and not any(mid in str(m) for mid in [model.split("/", 1)[-1]]):
    print("REAL-SMOKE-FAIL: 模型/凭据不可用: " + model, file=sys.stderr)
    raise SystemExit(1)
if not key:
    print("REAL-SMOKE-FAIL: auth.json 无 provider 凭据: " + provider, file=sys.stderr)
    raise SystemExit(1)
print("  ok 真实端点配置存在: auth.json + models.json (model=" + model + ", key not printed)")
PY

    cleanup_model_links
  # 工作目录放在仓库内，prompt 用相对路径，避免真模型去猜仓库外路径/建 symlink。
  WORK=$(mktemp -d "$LOG_DIR/ai6-real-smoke.XXXXXX")
  trap cleanup EXIT INT TERM
  TMUX_SOCK="b1real-$$"
  RUN_ID="b1-real-$$-$RANDOM"
  local IDFILE="$WORK/run.id"
    local NONCE
  NONCE=$(python3 -c 'import secrets; print(secrets.token_hex(8))')
  local REL_TARGET="${WORK#$ROOT/}"
  local TARGET="$WORK/marker-$NONCE.py"
  local CHECK="$WORK/check-$NONCE.py"
  local OLD_MARKER="MARKER-BEFORE-$NONCE"
  local NEW_MARKER="MARKER-AFTER-$NONCE"
  local START_TS
  START_TS=$(python3 -c 'import time; print(time.time())')
  printf '# %s\n' "$OLD_MARKER" > "$TARGET"
  python3 - "$CHECK" "$OLD_MARKER" "$NEW_MARKER" <<'PY'
import pathlib, sys
out, old, new = sys.argv[1:4]
pathlib.Path(out).write_text(
    "from pathlib import Path\nimport sys\n"
    "s = Path(sys.argv[1]).read_text()\n"
    f"assert {new!r} in s, 'missing new marker'\n"
    f"assert {old!r} not in s, 'old marker still present'\n"
    "print('CHECK-OK')\n"
)
PY
  local PROMPT="请用 read(path=\"${REL_TARGET}/marker-${NONCE}.py\") 读取文件；再用 edit(path=\"${REL_TARGET}/marker-${NONCE}.py\", oldText=\"${OLD_MARKER}\", newText=\"${NEW_MARKER}\") 精确替换这个唯一标记，不要改其他内容，最后回复 REAL-EDIT-DONE。"


  tmux -L "$TMUX_SOCK" new-session -d -s "$RUN_ID" \
    "cd '$ROOT' && '$AI' serve --model '$MODEL' --id '$RUN_ID' --id-file '$IDFILE' > '$WORK/serve.log' 2>&1"
  echo "serve: started run=$RUN_ID model=$MODEL tmux=$TMUX_SOCK"

  local waited=0
  while [ ! -s "$IDFILE" ] && [ "$waited" -lt 60 ]; do sleep 0.5; waited=$((waited + 1)); done
  [ -s "$IDFILE" ] || { echo "serve.log: $(cat "$WORK/serve.log")"; die "60s 内 no id-file: $IDFILE"; }
  python3 - "$IDFILE" "$RUN_ID" <<'PY'
import pathlib, sys
raw = pathlib.Path(sys.argv[1]).read_bytes()
want = sys.argv[2].encode() + b"\n"
if raw != want:
    print("REAL-SMOKE-FAIL: id-file bytes " + repr(raw[:120]) + " want " + repr(want), file=sys.stderr)
    raise SystemExit(1)
print("  ok id-file bytes = id + LF (plain, original format)")
PY
  if [ -d "$HOME/.ai6/sessions" ]; then
    check_file_contains "$WORK/serve.log" 'legacy base' 'serve stderr: legacy hint on stderr'
  fi
    waited=0
  while [ ! -s "$HOME/.ai/runs/$RUN_ID/run.json" ] && [ "$waited" -lt 40 ]; do
    sleep 0.5; waited=$((waited + 1))
  done
  [ -s "$HOME/.ai/runs/$RUN_ID/run.json" ] || die "internal run.json never appeared"
  check_file_contains "$HOME/.ai/runs/$RUN_ID/run.json" '"socket"' 'internal run.json meta'

  local code=0
  local send_wait_start send_wait_end send_wait_ms
  send_wait_start=$(now_ms)
  limited 240 "$WORK/send.out" "$WORK/send.err" "$AI" send --id "$RUN_ID" --wait "$PROMPT" || code=$?
  send_wait_end=$(now_ms)
  send_wait_ms=$(elapsed_ms "$send_wait_start" "$send_wait_end")
  [ "$code" -eq 0 ] || die "send --wait exit=$code (stderr: $(head -c 400 "$WORK/send.err"))"
  ok "timing: send --wait=${send_wait_ms}ms"

  check_no_diagnostics "$WORK/send.out" 'send stdout'
  check_usage_present "$WORK/send.out" 'send stdout'
  if [ -d "$HOME/.ai6/sessions" ]; then
    check_file_contains "$WORK/send.err" 'legacy base' 'send stderr: legacy hint'
  fi
  check_file_contains "$TARGET" "$NEW_MARKER" 'send --wait: tool really replaced marker'
  if grep -Fq -- "$OLD_MARKER" "$TARGET"; then
    die "send --wait: old marker still in $TARGET"
  fi
  ok "send --wait: old marker absent"
  # 验证测试由门禁真跑：模型负责改文件，harness 负责执行断言，避免把算术正确性强加给模型。
  limited 30 "$WORK/check.out" "$WORK/check.err" python3 "$CHECK" "$TARGET" ||     die "marker check failed (stderr: $(head -c 300 "$WORK/check.err"))"
    check_file_contains "$WORK/check.out" 'CHECK-OK' 'marker check really ran'
  find_session_dir "$WORK/session_dir" "$NONCE"
  SDIR=$(cat "$WORK/session_dir")
  python3 - "$WORK/send.out" "$SDIR" "$NONCE" "$OLD_MARKER" "$NEW_MARKER" "$REL_TARGET" "$TARGET" <<'PY'
import json, os, sys
send_out, sdir, nonce, old, new, rel, absolute = sys.argv[1:]
starts, ends, turns, text = [], {}, [], ""
for ln in open(send_out, encoding='utf-8', errors='replace'):
    if not ln.strip():
        continue
    ev = json.loads(ln).get("params", {}).get("event", {})
    if ev.get("type") == "ToolStart":
        starts.append((ev.get("id", "?"), ev.get("name", "?")))
    elif ev.get("type") == "ToolEnd":
        ends[ev.get("id", "?")] = (bool(ev.get("ok", False)), ev.get("output", ""))
    elif ev.get("type") == "TurnEnd":
        turns.append(ev.get("reason", "?"))
    elif ev.get("type") == "TextDelta":
        text += ev.get("text", "")
names = [n for _, n in starts]
ok_ids = {i for i, (ok, _) in ends.items() if ok}
print("  ok send: tool calls=" + str(len(starts)) + " names=" + ",".join(names[:8])
      + " ToolEnd(ok)=" + str(len(ok_ids)) + " TurnEnd=" + str(turns)
      + " answer=" + repr(text[-80:]))

def bad(msg):
    print("REAL-SMOKE-FAIL: " + msg, file=sys.stderr)
    raise SystemExit(1)

if not {"read", "edit"}.issubset(set(names)):
    bad("缺少 read/edit 工具链: " + repr(names))
if not any(n == "edit" and i in ok_ids for i, n in starts):
    bad("edit 工具没有成功结束")
if turns != ["done"]:
    bad("TurnEnd != ['done']: " + repr(turns))

# ToolStart 只带 id/name；path/args 在同轮 WAL 的同 id toolCall 里，ToolEnd 带 output。
wal_calls = {}
wal_path = os.path.join(sdir, "messages.jsonl")
for ln in open(wal_path, encoding='utf-8', errors='replace'):
    if not ln.strip():
        continue
    msg = json.loads(ln).get("message", {})
    for c in msg.get("content", []) or []:
        if c.get("type") == "toolCall" and c.get("id"):
            wal_calls[c["id"]] = (c.get("name", ""), c.get("arguments", {}))

target_name = "marker-" + nonce + ".py"
rel_target = rel + "/" + target_name

def right_path(p):
    return p == absolute or p == rel_target or p.endswith("/" + rel_target)

def tool_id(name):
    for i, n in starts:
        if n == name and wal_calls.get(i, ("", {}))[0] == name:
            return i
    bad("WAL 中缺少与 NDJSON ToolStart 同 id 的 " + name + " toolCall")

rid, eid = tool_id("read"), tool_id("edit")
rargs = wal_calls[rid][1]
eargs = wal_calls[eid][1]
if not right_path(str(rargs.get("path", ""))):
    bad("read path 不指向本轮目标: " + repr(rargs.get("path")))
if not right_path(str(eargs.get("path", ""))):
    bad("edit path 不指向本轮目标: " + repr(eargs.get("path")))
if eargs.get("oldText") != old or eargs.get("newText") != new:
    bad("edit args 未精确引用本轮标记: " + repr(eargs))
rok, rout = ends.get(rid, (False, ""))
eok, eout = ends.get(eid, (False, ""))
if not rok or old not in rout:
    bad("read ToolEnd 未成功或输出不含旧标记: " + repr((rok, rout[:120])))
if not eok or target_name not in eout:
    bad("edit ToolEnd 未成功或输出不指向目标文件: " + repr((eok, eout[:120])))
print("  ok read/edit args+output: read=" + repr(right_path(str(rargs.get("path", ""))))
      + " edit_old=" + repr(eargs.get("oldText") == old)
      + " edit_new=" + repr(eargs.get("newText") == new)
      + " read_old_in_output=" + repr(old in rout))
PY
  ok "send --wait exit=0 stdout NDJSON"

  code=0
  limited 60 "$WORK/watch.out" "$WORK/watch.err" "$AI" watch --id "$RUN_ID" --follow --session 1 || code=$?
  [ "$code" -eq 0 ] || die "watch --follow exit=$code (stderr: $(head -c 400 "$WORK/watch.err"))"
  check_no_diagnostics "$WORK/watch.out" 'watch stdout'
  check_usage_shape "$WORK/watch.out" 'watch stdout'
  check_file_contains "$WORK/watch.out" '"type":"ToolStart"' 'watch: ToolStart'
  check_file_contains "$WORK/watch.out" '"type":"TurnEnd"' 'watch: TurnEnd'
  ok "watch --follow exit=0"

  code=0
  local compact_start compact_end compact_ms
  compact_start=$(now_ms)
  limited "$COMPACT_SEND_TIMEOUT" "$WORK/compact.out" "$WORK/compact.err" "$AI" send --id "$RUN_ID" '/compact' || code=$?
  compact_end=$(now_ms)
  compact_ms=$(elapsed_ms "$compact_start" "$compact_end")
  [ "$code" -eq 0 ] || die "/compact (no --wait) exit=$code (stderr: $(head -c 400 "$WORK/compact.err"))"
  if grep -Fq '"type":"TurnEnd"' "$WORK/compact.out"; then
    die '/compact 不应发 TurnEnd（与原版一致）'
  fi
  ok "/compact exit=0 without TurnEnd"
  ok "timing: send without --wait (compact)=${compact_ms}ms; wait turn=${send_wait_ms}ms"

        find_session_dir "$WORK/session_dir" "$NONCE"


  local SDIR
  SDIR=$(cat "$WORK/session_dir")
  local WAL="$SDIR/messages.jsonl"
  local WAL_LINES
  WAL_LINES=$(wc -l < "$WAL" | tr -d ' ')
  [ "$WAL_LINES" -gt 0 ] || die "WAL empty: $WAL"
  wait_wal_compaction "$WAL"
  echo "  ok WAL lines=$WAL_LINES"

  local ARCH="$SDIR/compactions/archived_00001.jsonl"
  [ -s "$ARCH" ] || die "missing archive page: $ARCH"
  local ARCH_LINES
  ARCH_LINES=$(wc -l < "$ARCH" | tr -d ' ')
  [ "$ARCH_LINES" -gt 0 ] || die "archive page empty: $ARCH"
  local SNAP
  SNAP=$(find "$SDIR/compactions" -maxdepth 1 -type f -name 'compaction_*.jsonl' -size +0c | head -1)
  [ -n "$SNAP" ] || die "missing compaction snapshot in $SDIR/compactions"
  echo "  ok archived_00001.jsonl lines=$ARCH_LINES snapshot=$(basename "$SNAP")"

  local hcode=0
  limited 60 "$WORK/hist-windows.out" "$WORK/hist-windows.err" \
    "$ORIG_AI" history windows --session "$SDIR" --json || hcode=$?
  echo "  ok original ai history windows exit=$hcode"
  [ "$hcode" -eq 0 ] || die "history windows failed (stderr: $(head -c 300 "$WORK/hist-windows.err"))"
  hcode=0
  limited 60 "$WORK/hist-list.out" "$WORK/hist-list.err" \
    "$ORIG_AI" history list --session "$SDIR" --json || hcode=$?
  echo "  ok original ai history list exit=$hcode"
  [ "$hcode" -eq 0 ] || die "history list failed (stderr: $(head -c 300 "$WORK/hist-list.err"))"
  hcode=0
  limited 60 "$WORK/hist-search.out" "$WORK/hist-search.err" \
                "$ORIG_AI" history search "marker-$NONCE.py" --session "$SDIR" --json || hcode=$?
  echo "  ok original ai history search exit=$hcode"
  [ "$hcode" -eq 0 ] || die "history search failed (stderr: $(head -c 300 "$WORK/hist-search.err"))"

  # 非 --wait 的普通 prompt 也必须在写帧后立即收口；墙钟时间要与一次真实 turn 对照。
  code=0
  local plain_start plain_end plain_ms
  plain_start=$(now_ms)
  limited 30 "$WORK/nonwait.out" "$WORK/nonwait.err" "$AI" send --id "$RUN_ID" "ping-$NONCE" || code=$?
  plain_end=$(now_ms)
  plain_ms=$(elapsed_ms "$plain_start" "$plain_end")
  [ "$code" -eq 0 ] || die "non-wait plain prompt exit=$code (stderr: $(head -c 400 "$WORK/nonwait.err"))"
  check_file_contains "$WORK/nonwait.out" "message sent to run $RUN_ID" 'non-wait plain prompt: immediate enqueue ack'
  ok "timing: send without --wait (plain prompt)=${plain_ms}ms; wait turn=${send_wait_ms}ms"

  code=0
  limited 30 "$WORK/ls.out" "$WORK/ls.err" "$AI" ls || code=$?
  [ "$code" -eq 0 ] || die "ai ls exit=$code"
  check_file_contains "$WORK/ls.out" "$RUN_ID" 'ai ls: run visible'

  code=0
  limited 30 "$WORK/kill.out" "$WORK/kill.err" "$AI" kill --id "$RUN_ID" || code=$?
  [ "$code" -eq 0 ] || die "ai kill exit=$code (stderr: $(head -c 400 "$WORK/kill.err"))"
  ok "ai kill exit=0"
  code=0
  limited 30 "$WORK/ls-after.out" "$WORK/ls-after.err" "$AI" ls || code=$?
  check_file_contains "$WORK/ls-after.out" "$RUN_ID killed" 'ai ls: run killed after kill'

  echo "REAL-SMOKE PASS: run=$RUN_ID session=$SDIR model=$MODEL"
  echo "artifacts: $LOG (workspace $WORK removed on success)"
}

main "$@"