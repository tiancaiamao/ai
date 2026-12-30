#!/bin/bash
# tests/daily_smoke.sh — L3 日常 smoke（design.md §6.5）。
# 自包含：临时 HOME / 独立配置 / 临时 git 仓库 / 自选端口 / 隔离 tmux socket；
# 自带脚本化 fake LLM（read -> edit -> 文本回复 -> 第二个 prompt 文本回复）与产物断言。
set -euo pipefail

ROOT=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
LOG_DIR="$ROOT/tests/tmp"
LOG="$LOG_DIR/smoke.log"
mkdir -p "$LOG_DIR"
: > "$LOG"
exec > >(tee "$LOG") 2>&1

AI="$ROOT/bin/ai"
WORK=""
LLM_PID=""
SERVE_PID=""
WATCH_PID=""
COLD_WATCH_PID=""
COLD_SERVE_PID=""
COLD_LLM_PID=""
FAKE_ACP_PID=""


cleanup() {
  local code=$?
  set +e
    if [ -n "$WATCH_PID" ]; then kill "$WATCH_PID" 2>/dev/null; fi
  if [ -n "$COLD_WATCH_PID" ]; then kill "$COLD_WATCH_PID" 2>/dev/null; fi
  if [ -n "$FAKE_ACP_PID" ]; then kill "$FAKE_ACP_PID" 2>/dev/null; fi
  if [ -n "$SERVE_PID" ] && kill -0 "$SERVE_PID" 2>/dev/null; then
    kill -TERM "$SERVE_PID" 2>/dev/null
  fi
  if [ -n "$COLD_SERVE_PID" ] && kill -0 "$COLD_SERVE_PID" 2>/dev/null; then
    kill -TERM "$COLD_SERVE_PID" 2>/dev/null
  fi
  if [ -n "$LLM_PID" ] && kill -0 "$LLM_PID" 2>/dev/null; then
    kill -TERM "$LLM_PID" 2>/dev/null
  fi
  if [ -n "$COLD_LLM_PID" ] && kill -0 "$COLD_LLM_PID" 2>/dev/null; then
    kill -TERM "$COLD_LLM_PID" 2>/dev/null
  fi
  if [ -n "$WORK" ] && [ -d "$WORK" ]; then
    case "$WORK" in
      */ai6-smoke.*)
        if [ "$code" -eq 0 ]; then
          /bin/rm -rf -- "$WORK"
        else
          echo "SMOKE-FAIL workspace kept: $WORK" >&2
        fi
        ;;
    esac
  fi
  set -e
  return "$code"
}

# W15-fix4：SMOKE-FAIL 时自动倾倒现场。CI 的 /tmp 现场随 runner 焚毁
# （run 47527215229 的 /tmp/ai6-smoke.KavVKo 已不可考），失败必须自带证据。
# 覆盖任务书 C 清单：serve.log / llm.log 全文、llm_requests 前 20 行、
# WAL 目录列表 + 各 WAL 尾 50 行、ai ls、watch.log（watch 失败路径已另行 echo，此处兜底）。
dump_scene() {
  if [ -d "${WORK:-}" ]; then
    {
      echo "===== SMOKE SCENE DUMP ($WORK) ====="
      echo "--- serve.log ---"; cat "$WORK/serve.log" 2>/dev/null
      echo "--- llm.log ---"; cat "$WORK/llm.log" 2>/dev/null
      echo "--- llm_requests.jsonl (head 20) ---"; head -20 "$WORK/llm_requests.jsonl" 2>/dev/null
      echo "--- WAL files (tail 50 each) ---"
      for w in "$WORK"/home/.ai/runs/*/events.jsonl; do
        [ -f "$w" ] || continue
        echo "  == $w =="; tail -50 "$w"
      done
      echo "--- runs listing ---"; ls -la "$WORK"/home/.ai/runs/ 2>/dev/null
      echo "--- ai ls ---"
      HOME="$WORK/home" AI_CONFIG_PATH="$WORK/config.json" TMUX_TMPDIR="$WORK/tmux" \
        "$AI" ls 2>&1
      echo "--- watch.log ---"; cat "$WORK/watch.log" 2>/dev/null
      echo "===== END DUMP ====="
    } >&2
  fi
}

die() {
  dump_scene
  echo "SMOKE-FAIL: $*" >&2
  exit 1
}

# assert_contains <file> <needle> <label>
assert_contains() {
  if ! grep -Fq -- "$2" "$1"; then
    echo "ASSERT-CONTAINS FAIL $3: want=[$2] got=[$(tr '\n' ' ' < "$1" | cut -c1-600)]" >&2
    dump_scene
    exit 1
  fi
  echo "  ok $3: $2"
}

# assert_not_contains <file> <needle> <label>
assert_not_contains() {
  if grep -Fq -- "$2" "$1"; then
    echo "ASSERT-NOT-CONTAINS FAIL $3: unexpected=[$2] got=[$(tr '\n' ' ' < "$1" | cut -c1-600)]" >&2
    exit 1
  fi
  echo "  ok $3: absent $2"
}

# W15-fix3：慢 runner（CI）时限旋钮。AI6_SMOKE_SLOW=<正整数倍率> 缩放所有
# 「等待 agent turn 完成 / 进程就绪」类时限；未设 = 1，所有现值（20s / 5s /
# run_cli 40/20 / seq 50·100 / wait-port 10 / idfile 15）逐字不变。
# 不变量：外层 run_cli 上限与内层 --timeout 同倍率缩放，恒保持外层 > 内层
# （内层未超时外层先杀的局面不会出现）。断言与超时后的失败语义不在此列。
AI6_SMOKE_SLOW="${AI6_SMOKE_SLOW:-1}"
smoke_tmo() { echo $(( $1 * AI6_SMOKE_SLOW )); }

# Long-run knob: extra one-response prompts after the normal two turns.
# Default 0 keeps the daily smoke short; >0 forces the bounded ring to wrap
# while the span ledger must still retain the whole business hierarchy.
EXTRA_TURNS="${AI6_SMOKE_EXTRA_TURNS:-0}"
case "$EXTRA_TURNS" in
  ''|*[!0-9]*) die "AI6_SMOKE_EXTRA_TURNS must be a non-negative integer: got=$EXTRA_TURNS" ;;
esac

# run_cli <timeout-sec> <log-file> <exit-file> <command...>

# 用 Python 子进程超时，避免快/慢 LLM 或断连时 smoke 永久卡住。
run_cli() {
    local tmo=$1 out=$2 exf=$3; shift 3

  python3 "$HELPER" runcli "$tmo" "$exf" "$out" "$@" >/dev/null
  cat "$exf"
}

main() {
  case "$AI6_SMOKE_SLOW" in
    ''|*[!0-9]*|0) die "AI6_SMOKE_SLOW must be a positive integer, got: '$AI6_SMOKE_SLOW'" ;;
  esac
  WORK=$(mktemp -d "${TMPDIR:-/tmp}/ai6-smoke.XXXXXX")
  trap cleanup EXIT INT TERM
  local HOME_DIR="$WORK/home" CFG="$WORK/config.json" REPO="$WORK/repo"
  local TMUX_TMP="$WORK/tmux" TASK="$WORK/task.txt"
    local RUN_ID="smoke-$$" LLM_PORT HELPER="$WORK/smoke_helper.py"
  local FAKE_USAGE_VECTOR="$ROOT/tests/vectors/acp/daily-smoke-usage-frame.json"
  local IDFILE="$HOME_DIR/.ai/runs/$RUN_ID/id.json"


  command -v python3 >/dev/null || die "python3 not found"
  command -v git >/dev/null || die "git not found"
  command -v tmux >/dev/null || die "tmux not found"
  [ -x "$AI" ] || die "bin/ai missing; run make build first"
  LLM_PORT=$(python3 - "$HELPER" <<'PY'
import socket, sys
s = socket.socket()
s.bind(('127.0.0.1', 0))
print(s.getsockname()[1])
s.close()
PY
)
  cat > "$HELPER" <<'PY'
# smoke 内置辅助器：fake LLM / 超时子进程 / 缓存探针 / WAL+trace 断言。
import json
import os
import signal
import socket
import subprocess
import sys
import time
from datetime import datetime, timezone
from http.server import BaseHTTPRequestHandler, HTTPServer


def stop(msg):
    print('SMOKE-FAIL: ' + str(msg), file=sys.stderr)
    sys.exit(1)


def free_port():
    s = socket.socket()
    s.bind(('127.0.0.1', 0))
    print(s.getsockname()[1])
    s.close()


def wait_port(port, timeout):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        try:
            s = socket.create_connection(('127.0.0.1', int(port)), 0.3)
            s.close()
            print('port-open:' + str(port))
            return
        except OSError:
            time.sleep(0.05)
    stop('port never opened: ' + str(port))


def sse_body(spec):
    frames = []
    if spec.get('text'):
        frames.append({'choices': [{'delta': {'content': spec['text']}}],
                       'usage': {'prompt_tokens': 1, 'completion_tokens': 1}})
    for call in spec.get('calls', []):
        tc = {'id': call['id'], 'type': 'function',
              'function': {'name': call['name'],
                           'arguments': json.dumps(call['arguments'], separators=(',', ':'))}}
        frames.append({'choices': [{'delta': {'tool_calls': [tc]}}],
                       'usage': {'prompt_tokens': 2, 'completion_tokens': 2}})
    if not frames:
        frames.append({'choices': [{'delta': {'content': ''}}]})
    return ''.join('data: ' + json.dumps(f, separators=(',', ':')) + '\n\n' for f in frames) + 'data: [DONE]\n\n'


def fake_llm(port, config_path, request_log):
    spec = json.load(open(config_path, encoding='utf-8'))
    responses = spec['responses']
    delay = spec.get('delay_ms', 0) / 1000.0

    class Handler(BaseHTTPRequestHandler):
        protocol_version = 'HTTP/1.1'

        def do_POST(self):
            n = int(self.headers.get('Content-Length', '0'))
            body = self.rfile.read(n).decode('utf-8', 'replace')
            idx = self.server.counter
            self.server.counter += 1
            with open(request_log, 'a', encoding='utf-8') as out:
                out.write(json.dumps({'index': idx, 'body': body}, ensure_ascii=False) + '\n')
            if idx < len(responses):
                raw = sse_body(responses[idx]).encode('utf-8')
                content_type, status = 'text/event-stream', 200
                time.sleep(delay)
            else:
                raw = b'{"error":"unexpected extra LLM request"}'
                content_type, status = 'application/json', 500
            self.send_response(status)
            self.send_header('Content-Type', content_type)
            self.send_header('Content-Length', str(len(raw)))
            self.send_header('Connection', 'close')
            self.end_headers()
            self.wfile.write(raw)
            self.wfile.flush()

        def log_message(self, *_args):
            pass

    httpd = HTTPServer(('127.0.0.1', int(port)), Handler)
    httpd.counter = 0
    httpd.serve_forever()


def run_cli(timeout, exit_path, out_path, argv):
    with open(out_path, 'wb') as out:
        proc = subprocess.Popen(argv, stdout=out, stderr=subprocess.STDOUT,
                                start_new_session=True)
        try:
            code = proc.wait(timeout=float(timeout))
        except subprocess.TimeoutExpired:
            try:
                os.killpg(proc.pid, signal.SIGTERM)
            except ProcessLookupError:
                pass
            try:
                proc.wait(timeout=2)
            except subprocess.TimeoutExpired:
                try:
                    os.killpg(proc.pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
                proc.wait(timeout=2)
            code = 124
    with open(exit_path, 'w', encoding='utf-8') as out:
        out.write(str(code))
    print('cli-exit:' + str(code))


def id_file(path, key, timeout):
    # 公开 id-file 已是纯 id + LF（B1 与原版逐字对齐）；控制面字段在同级 run.json。
    # 仍接受旧 JSON 文件，便于旧脚本过渡。
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        try:
            with open(path, 'rb') as src:
                raw = src.read()
            text = raw.decode('utf-8').strip()
            if raw.endswith(b'\n') and text and '\n' not in text and not text.startswith('{'):
                meta = os.path.join(os.path.dirname(path), 'run.json')
                with open(meta, encoding='utf-8') as src:
                    value = json.load(src)[key]
            else:
                value = json.loads(text)[key]
            print(value)
            return
        except (OSError, ValueError, KeyError, TypeError, UnicodeDecodeError):
            time.sleep(0.05)
    stop('id-file timeout: ' + path)


def cache(port, from_seq, out_path, settle):
    sock = socket.create_connection(('127.0.0.1', int(port)), 3)
    sock.settimeout(0.4)
    request = {'id': 77, 'method': 'subscribe', 'params': {'fromSeq': int(from_seq)}}
    sock.sendall((json.dumps(request) + '\n').encode('utf-8'))
    lines, replied, seqs = [], False, []
    end = time.monotonic() + float(settle)
    while time.monotonic() < end and not replied:
        try:
            data = sock.recv(65536)
        except socket.timeout:
            continue
        if not data:
            break
        for line in data.decode('utf-8', 'replace').splitlines():
            if not line.strip():
                continue
            lines.append(line)
            try:
                obj = json.loads(line)
            except ValueError:
                continue
            if obj.get('method') == 'update':
                seqs.append(int(obj.get('params', {}).get('seq', -1)))
            if obj.get('id') == 77:
                replied = True
    sock.close()
    with open(out_path, 'w', encoding='utf-8') as out:
        out.write('\n'.join(lines) + ('\n' if lines else ''))
    print(max(seqs) if seqs else -1)


def pick_wal(sessions_root):
    best, best_n = '', 0
    found = []
    for dirpath, _dirs, files in os.walk(sessions_root):
        for name in files:
            if name != 'messages.jsonl':
                continue
            path = os.path.join(dirpath, name)
            n = sum(1 for line in open(path, encoding='utf-8') if line.strip())
            found.append((path, n))
            if n > best_n:
                best, best_n = path, n
    if len(found) > 1:
        print('WAL-CANDIDATES ' + repr(found), file=sys.stderr)
    if not best:
        stop('no WAL found under ' + sessions_root)
    print(best)



def check_wal(path, markers):
    raw = open(path, 'rb').read()
    if not raw or not raw.endswith(b'\n'):
        stop('WAL missing or truncated last line: ' + path)
    lines = raw.decode('utf-8').splitlines()
    try:
        header = json.loads(lines[0])
    except ValueError as exc:
        stop('WAL header invalid JSON: %s' % exc)
    if header.get('type') != 'session' or header.get('version') != 1:
        stop('WAL header got=%r want type=session version=1' % header)
    if not header.get('id') or not header.get('timestamp'):
        stop('WAL header missing id/timestamp: %r' % header)
    entries = []
    parent = None  # 契约 §3.2：首条 entry 的 parentId=null
    for i, line in enumerate(lines[1:], 1):
        try:
            entry = json.loads(line)
        except ValueError as exc:
            stop('WAL line %d invalid JSON: %s' % (i, exc))
        if entry.get('type') != 'message' or entry.get('seq') != i:
            stop('WAL line %d got type/seq=%r want=(message,%d)' % (
                i, (entry.get('type'), entry.get('seq')), i))
        if not entry.get('id') or not entry.get('timestamp') or entry.get('parentId') != parent:
            stop('WAL line %d broken id/timestamp/parent chain: %r want parent=%r' % (
                i, entry, parent))
        parent = entry['id']
        msg = entry.get('message', {})
        if not isinstance(msg.get('role'), str) or not isinstance(msg.get('content'), list):
            stop('WAL line %d message missing role/content' % i)
        entries.append(msg)
    texts, tools = [], []
    for msg in entries:
        for block in msg['content']:
            if not isinstance(block, dict):
                continue
            if block.get('type') == 'text':
                texts.append(block.get('text', ''))
            if block.get('type') == 'toolCall':
                tools.append(block.get('name', ''))
    for marker in markers:
        if not any(marker in text for text in texts):
            stop('WAL replay missing marker %r in %s; got entries=%s' % (
                marker, path, json.dumps(entries, ensure_ascii=False)[:1200]))
    for tool in ('read', 'edit'):
        if tool not in tools:
            stop('WAL replay missing tool call %r; got tools=%r; entries=%s' % (
                tool, tools, json.dumps(entries, ensure_ascii=False)[:1200]))
    roles = [msg['role'] for msg in entries]
    if roles[0] != 'user' or roles[-1] != 'assistant':
        stop('WAL replay role order: got=%r want user...assistant' % roles)
    print('WAL-OK lines=%d roles=%s tools=%s parent-chain=ok' % (
        len(entries), ','.join(roles), ','.join(tools)))


ORIGINAL_HISTORY = '/Users/genius/go/bin/ai'


def check_original_history(wal_path):
    """原版 CLI 必须读到 ai6 写入的时刻，而不是它读命令执行时的 now()。"""
    if not os.path.exists(ORIGINAL_HISTORY):
        print('ORIGINAL-HISTORY-SKIP binary missing: ' + ORIGINAL_HISTORY)
        return
    lines = [line for line in open(wal_path, encoding='utf-8').read().splitlines() if line.strip()]
    want = [json.loads(line)['timestamp'] for line in lines[1:]]
    for stamp in want:
        if not (len(stamp) >= 20 and stamp[19] in ('Z', '.') and
                datetime.fromisoformat(stamp.replace('Z', '+00:00')).tzinfo == timezone.utc):
                        stop('WAL timestamp not RFC3339Nano: %r' % stamp)
    before = time.time()
    # Original history list clamps --limit at session.HistoryMaxLimit (100);
    # request a page no larger than that, comparing exactly within the page.
    limit = min(max(20, len(want)), 100)
    proc = subprocess.run([ORIGINAL_HISTORY, 'history', 'list',
                           '--session', os.path.dirname(wal_path),
                           '--json', '--limit', str(limit), '--oldest-first'],
                          capture_output=True, text=True,
                          timeout=20 * int(os.environ.get('AI6_SMOKE_SLOW', '1')))
    after = time.time()
    if proc.returncode != 0:
        stop('original history list failed: code=%d stderr=%r' % (proc.returncode, proc.stderr[:400]))
    got = [obj.get('timestamp') for obj in
           (json.loads(line) for line in proc.stdout.splitlines() if line.strip())]
    # Limit is sized to the WAL; a short WAL must match exactly, not by prefix.
    if not got or got != want[:limit]:
        stop('original history timestamps differ from written WAL: got=%r want=%r' % (got, want[:limit]))
    for stamp in want:
        written = datetime.fromisoformat(stamp.replace('Z', '+00:00')).timestamp()
        if written > before or written < before - 3600:
            stop('timestamp looks like now() at read time: written=%r read=[%r,%r]' %
                 (stamp, before, after))
    print('ORIGINAL-HISTORY-OK entries=%d timestamps=written-not-now' % len(want))


def check_trace(run_dir, decoder, extra_turns=0):
    import glob
    files = sorted(glob.glob(os.path.join(run_dir, 'trace-*.bin')))
    if not files:
        stop('trace ring missing: got=no-file want=trace-*.bin at ' + run_dir)
    ring_files = [f for f in files if os.path.basename(f) != 'trace-spans.bin']
    if extra_turns and len(ring_files) < 4:
        stop('trace ring did not wrap: got=%d want=4 ring files' % len(ring_files))
    ledger = os.path.join(run_dir, 'trace-spans.bin')
    if not (os.path.isfile(ledger) and os.path.getsize(ledger) > 0):
        stop('span ledger missing or empty: ' + ledger)
    raw = subprocess.run([decoder] + files, stdout=subprocess.PIPE,
                         stderr=subprocess.PIPE, text=True)
    if raw.returncode != 0:
        stop('trace_decode failed: %s' % raw.stderr[:400])
    rows = []
    for line in raw.stdout.splitlines():
        if not line.strip():
            continue
        try:
            rows.append(json.loads(line))
        except ValueError as exc:
            stop('trace_decode line invalid JSON: %s' % exc)
    payloads = [r.get('payload') for r in rows if r.get('kind') == 'business']
    if not payloads:
        stop('trace decode has no business events')
    for i, event in enumerate(payloads, 1):
        if not isinstance(event, dict):
            stop('trace business payload %d not an object' % i)
        for key in ('name', 'phase', 'cat', 'fields'):
            if key not in event:
                stop('trace business payload %d missing %s' % (i, key))
    names = {(e['name'], e['phase']) for e in payloads}
    for pair in (('turn', 'B'), ('turn', 'E')):
        if pair not in names:
            stop('trace missing %r; got=%r' % (pair, sorted(names)))
    #617: loop guard diagnostics reach the production ring by default (real serve
    # + fake provider). When the ring wraps (EXTRA_TURNS forces it), early events may be
    # evicted, so skip instead of false-alarming.
    if not extra_turns:
        want_guards = sorted([
            ('detected 7 consecutive identical tool calls (read)', 1, False, 1),
            ('detected 8 consecutive identical tool calls (read)', 1, False, 2),
            ('detected 9 consecutive identical tool calls (read)', 1, True, 0)])
        got_guards = sorted(
            (e['fields'].get('reason'), e['fields'].get('call_count'),
             e['fields'].get('hard_abort'), e['fields'].get('feedback_attempt'))
            for e in payloads if e['name'] == 'tool_loop_guard_triggered')
        if got_guards != want_guards:
            stop('loop guard events (#617): got=%r\n     want=%r' % (got_guards, want_guards))
        print('GUARD-OK events=%d fields=reason/call_count/hard_abort/feedback_attempt'
              % len(got_guards))
    else:
        print('GUARD-SKIPPED ring wrapped (extra_turns=%d)' % extra_turns)
    perf = subprocess.run([decoder, '--perfetto'] + files, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE, text=True)
    if perf.returncode != 0:
        stop('trace_decode --perfetto failed: %s' % perf.stderr[:400])
    try:
        perf_doc = json.loads(perf.stdout)
    except ValueError as exc:
        stop('trace_decode --perfetto invalid JSON: %s' % exc)
    perf_events = perf_doc.get('traceEvents') if isinstance(perf_doc, dict) else None
    if not isinstance(perf_events, list) or not perf_events:
        stop('trace_decode --perfetto missing traceEvents array')
    for i, ev in enumerate(perf_events, 1):
        for key in ('name', 'cat', 'ph', 'ts', 'pid', 'tid'):
            if key not in ev:
                stop('trace perfetto event %d missing %s' % (i, key))
        if not isinstance(ev['ts'], int):
            stop('trace perfetto event %d ts not integer microseconds' % i)
    biz_perf = [e for e in perf_events
                if e.get('name') in {p['name'] for p in payloads}
                and e.get('cat') in {p['cat'] for p in payloads}]
    if len(biz_perf) != len(payloads):
        stop('trace perfetto business count: got=%d want=%d'
             % (len(biz_perf), len(payloads)))
    for i, (payload, ev) in enumerate(zip(payloads, biz_perf), 1):
        want_ph = payload['phase'] if payload['phase'] in ('X', 'B', 'I', 'E') else 'i'
        if want_ph == 'I':
            want_ph = 'i'
        for key, want in (('name', payload['name']), ('cat', payload['cat']),
                          ('ph', want_ph), ('pid', 1), ('tid', 1)):
            if ev.get(key) != want:
                stop('trace perfetto business %d %s: got=%r want=%r'
                     % (i, key, ev.get(key), want))
        if ev.get('args') != payload.get('fields', {}):
            stop('trace perfetto business %d lost fields-as-args' % i)
        if want_ph == 'i' and ev.get('s') != 't':
            stop('trace perfetto business %d instant missing scope' % i)
        if want_ph == 'X':
            want_dur = payload.get('fields', {}).get('dur_ms',
                       payload.get('fields', {}).get('duration_ms', 0)) * 1000
            if want_dur and ev.get('dur') != want_dur:
                stop('trace perfetto business %d dur: got=%r want=%r'
                     % (i, ev.get('dur'), want_dur))
    perf_pairs = {(e['name'], e['ph']) for e in biz_perf}
    for pair in (('turn', 'B'), ('turn', 'E')):
        if pair not in perf_pairs:
            stop('trace perfetto missing %r; got=%r' % (pair, sorted(perf_pairs)))
    from collections import Counter
    begun = Counter(e['name'] for e in biz_perf if e['ph'] == 'B')
    ended = Counter(e['name'] for e in biz_perf if e['ph'] == 'E')
    if begun != ended:
        stop('trace perfetto unbalanced B/E: got=%r want=%r' % (dict(begun), dict(ended)))
    stack = []
    for i, ev in enumerate(biz_perf, 1):
        if ev['ph'] == 'B':
            stack.append((ev['name'], i))
        elif ev['ph'] == 'E':
            if not stack:
                stop('trace perfetto orphan E at event %d: %r' % (i, ev.get('name')))
            name, opened = stack.pop()
            if name != ev['name']:
                stop('trace perfetto crossed B/E: event %d %r closes event %d %r'
                     % (i, ev.get('name'), opened, name))
    if stack:
        stop('trace perfetto unclosed B: %r' % (stack[:5],))
    # The full business hierarchy must survive even after the bounded ring wraps.
    required_spans = {'prompt', 'event_loop', 'turn', 'llm_call', 'tool_execution'}
    missing = required_spans - set(begun)
    if missing:
        stop('trace perfetto missing span hierarchy: %r; got=%r'
             % (sorted(missing), sorted(begun)))
    if extra_turns and begun.get('turn', 0) < 2 + extra_turns:
        stop('trace ledger lost turns: got=%d want>=%d'
             % (begun.get('turn', 0), 2 + extra_turns))
    jsonl_parks = [r for r in rows if r.get('kind') == 'park']
    perf_parks = [e for e in perf_events
                  if e.get('name') == 'park' and e.get('ph') == 'i'
                  and e.get('s') == 't']
    if len(perf_parks) != len(jsonl_parks):
        stop('trace perfetto park count: got=%d want=%d'
             % (len(perf_parks), len(jsonl_parks)))
    # The runtime group is opt-in; a vacuous park-only check would pass even
    # when sched/gc are still off. Require real run X spans and flow arrows.
    jsonl_runs = [r for r in rows if r.get('kind') == 'run']
    perf_runs = [e for e in perf_events
                 if e.get('name') == 'run' and e.get('ph') == 'X'
                 and isinstance(e.get('dur'), int)]
    if not jsonl_runs or len(perf_runs) != len(jsonl_runs):
        stop('trace runtime run X count: got=%d want=%d'
             % (len(perf_runs), len(jsonl_runs)))
    if not any(e.get('dur', 0) > 0 for e in perf_runs):
        stop('trace runtime run X missing positive integer dur: %r' % (perf_runs[:3],))
    perf_flows = [e for e in perf_events if e.get('flow_ids')]
    if not perf_flows:
        stop('trace runtime spawn/send -> run flows missing')
    if any(e.get('name') == 'child' for e in perf_events):
        stop('trace perfetto still emits misnamed child events')

    print('TRACE-OK files=%d ring=%d decoded=%d biz=%d perfetto_events=%d ledger=%d runtime_run=%d flows=%d'
          % (len(files), len(ring_files), len(rows), len(payloads), len(perf_events),
             os.path.getsize(ledger), len(perf_runs), len(perf_flows)))


def check_llm_log(path, want):
    requests = [json.loads(line) for line in open(path, encoding='utf-8') if line.strip()]
    if len(requests) != want:
        stop('LLM request count: got=%d want=%d' % (len(requests), want))
    if [r['index'] for r in requests] != list(range(want)):
        stop('LLM request indexes not sequential')
    print('LLM-REQUESTS-OK count=%d' % len(requests))


def check_usage_lines(path, label, strict, vector_path):
    """usage 行形状：strict 只用于 fake ACP usage_update 帧；legacy 允许 ctl 原有 TokenUsage。"""
    want = json.load(open(vector_path, encoding='utf-8'))['input']['expect_usage_event']
    context, legacy = 0, 0
    for lineno, line in enumerate(open(path, encoding='utf-8', errors='replace'), 1):
        if not line.strip():
            continue
        try:
            obj = json.loads(line)
        except ValueError:
            continue
        if not isinstance(obj, dict):
            continue
        params = obj.get('params')
        event = params.get('event') if isinstance(params, dict) else None
        if not isinstance(event, dict):
            continue
        kind = event.get('type')
        if kind == 'ContextUsage':
            if (set(event) != {'type', 'used', 'size'} or
                    any(not isinstance(event[k], int) or isinstance(event[k], bool)
                        for k in ('used', 'size'))):
                stop('%s ContextUsage shape: line=%d got=%r want={type,used:int,size:int}'
                     % (label, lineno, event))
            if strict and (event['used'], event['size']) != (want['used'], want['size']):
                stop('%s ContextUsage values: line=%d got=%r want=%r' %
                     (label, lineno, event, want))
            context += 1
        elif kind == 'TokenUsage':
            if strict:
                stop('%s: legacy TokenUsage from usage_update: line=%d got=%r' %
                     (label, lineno, event))
            if (set(event) != {'type', 'input', 'output'} or
                    any(not isinstance(event[k], int) or isinstance(event[k], bool)
                        for k in ('input', 'output'))):
                stop('%s legacy ctl TokenUsage shape: line=%d got=%r' % (label, lineno, event))
            legacy += 1
    if strict and context != 1:
        stop('%s usage_update ContextUsage count: got=%d want=1' % (label, context))
    print('  ok %s usage lines: ContextUsage=%d legacy-ctl-TokenUsage=%d' %
          (label, context, legacy))


def fake_acp_usage(run_dir, vector_path):
    """短路径 UDS + 单连接假 ACP：只发一条 usage_update 帧，取证 client 的 stdout 字面行。"""
    import tempfile
    frames = json.load(open(vector_path, encoding='utf-8'))['input']
    sid = 'session-smoke-usage-fake'
    meta = {'id': 'smoke-usage-fake', 'acpSocket': '', 'session': sid,
            'pid': os.getpid(), 'socket': '127.0.0.1:0', 'status': 'running'}
    sock_dir = tempfile.mkdtemp(prefix='ai6-usage-', dir='/tmp')
    meta['acpSocket'] = os.path.join(sock_dir, 'u.sock')
    with open(os.path.join(run_dir, 'run.json'), 'w', encoding='utf-8') as out:
        json.dump(meta, out)
    srv = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    srv.bind(meta['acpSocket'])
    srv.listen(1)
    srv.settimeout(10)
    ready = os.path.join(run_dir, 'ready')
    with open(ready, 'w', encoding='utf-8') as out:
        out.write('1')
    try:
        conn, _ = srv.accept()
        conn.settimeout(10)
        buf = b''

        def read_frame():
            nonlocal buf
            while b'\n' not in buf:
                chunk = conn.recv(4096)
                if not chunk:
                    stop('fake ACP eof before frame')
                buf += chunk
            line, buf = buf.split(b'\n', 1)
            return json.loads(line.decode('utf-8'))

        def send(obj):
            conn.sendall((json.dumps(obj, separators=(',', ':')) + '\n').encode('utf-8'))

        init = read_frame()
        if init.get('method') != 'initialize':
            stop('fake ACP frame: want initialize got=%r' % init)
        send({'jsonrpc': '2.0', 'id': 1, 'result': {'protocolVersion': 1}})
        load = read_frame()
        if load.get('method') != 'session/load':
            stop('fake ACP frame: want session/load got=%r' % load)
        send({'jsonrpc': '2.0', 'id': 2, 'result': {}})
        send(frames['usage_frame'])
        send(frames['turn_end_frame'])
        end = time.monotonic() + 5
        while time.monotonic() < end:
            try:
                if not conn.recv(4096):
                    break
            except socket.timeout:
                break
        conn.close()
    finally:
        srv.close()
        for path in (meta['acpSocket'], ready):
            try:
                os.unlink(path)
            except FileNotFoundError:
                pass
        try:
            os.rmdir(sock_dir)
        except OSError:
            pass


def postcheck(port, pid, registry_path, idfile_path, kill_log_path):
    try:
        s = socket.create_connection(('127.0.0.1', int(port)), 1)
        s.close()
        stop('port still open after kill: ' + str(port))
    except (ConnectionRefusedError, OSError):
        print('PORT-CLOSED:' + str(port))
    try:
        os.kill(int(pid), 0)
        stop('PID still alive after kill: ' + str(pid))
    except ProcessLookupError:
        print('PID-GONE:' + str(pid))
    # W13-R：registry.json 已退役（src 不读不写）；kill 的落盘标记是每 run 的
    # status.json（runs/<run_dir_name>/status.json，短 id 目录名 == id）。
    st = json.load(open(registry_path, encoding='utf-8'))
    if st.get('status') != 'killed':
        stop('status.json not killed: got=%r' % st)
    with open(idfile_path, 'rb') as src:
        idfile_bytes = src.read()
    want_id = os.environ.get('SMOKE_RUN_ID', '').encode()
    if idfile_bytes != want_id + b'\n':
        stop('id-file not plain id + LF: ' + repr(idfile_bytes[:120]))
    print('IDFILE-PLAIN-ID-NL')

    with open(kill_log_path, encoding='utf-8') as src:
        kill_output = src.read()
    if 'tmux' in kill_output or "can't find session" in kill_output:
        stop('kill output has tmux noise: ' + repr(kill_output))
    print('KILL-OUTPUT-NO-TMUX')
    print('KILL-CLEAN-OK status=killed pid-gone port-closed')


argv = sys.argv[1:]
if not argv:
    stop('missing subcommand')
cmd = argv[0]
if cmd == 'free-port':
    free_port()
elif cmd == 'wait-port':
    wait_port(argv[1], float(argv[2]))
elif cmd == 'llm':
    fake_llm(argv[1], argv[2], argv[3])
elif cmd == 'runcli':
    run_cli(argv[1], argv[2], argv[3], argv[4:])
elif cmd == 'idfile':
    id_file(argv[1], argv[2], float(argv[3]))
elif cmd == 'cache':
    cache(argv[1], argv[2], argv[3], float(argv[4]))
elif cmd == 'pick-wal':
    pick_wal(argv[1])
elif cmd == 'check-wal':
    check_wal(argv[1], argv[2:])
elif cmd == 'check-original-history':
    check_original_history(argv[1])
elif cmd == 'check-trace':
    check_trace(argv[1], argv[2], int(argv[3]) if len(argv) > 3 else 0)
elif cmd == 'check-llm':
    check_llm_log(argv[1], int(argv[2]))
elif cmd == 'check-usage':
    check_usage_lines(argv[1], argv[2], argv[3] == 'strict', argv[4])
elif cmd == 'fake-acp-usage':
    fake_acp_usage(argv[1], argv[2])
elif cmd == 'postcheck':
    postcheck(argv[1], argv[2], argv[3], argv[4], argv[5])
else:
    stop('unknown subcommand: ' + cmd)
PY

  # ---------- 1. fake LLM ----------
  echo "STEP 1/8: 起脚本化 fake LLM (port=$LLM_PORT)"
  python3 - "$WORK/fake_llm.json" "$EXTRA_TURNS" <<'PY'
import json, sys
cfg = {
  'delay_ms': 350,
  'responses': [
    {'text': 'READING-L3', 'calls': [
      {'id': 'c1', 'name': 'read', 'arguments': {'path': 'a.txt'}}]},
    {'calls': [
      {'id': 'c2', 'name': 'edit', 'arguments': {
        'path': 'a.txt', 'oldText': 'SMOKE-BEFORE', 'newText': 'SMOKE-AFTER-P5T2B'}}]},
    {'text': 'TASK-DONE-L3'},
    {'text': 'SECOND-TURN-DONE'},
    # #617: nine identical read calls (same name, same args) drive the loop guard —
    # soft feedback on calls 7/8, hard abort on call 9, then the finale text. The guard
    # diagnostics must land in the production trace ring (check-trace asserts).
  ] + [
    {'calls': [{'id': 'g%d' % (i + 1), 'name': 'read',
                'arguments': {'path': 'a.txt'}}]} for i in range(9)
  ] + [
    # No compact ask fires at contextWindow=20000 (see STEP 2), so this slot is
    # always the guard turn's recovery/finale request.
    {'text': 'GUARD-DONE-L3'}
  ]
}
cfg['responses'].extend([{'text': 'LONG-TURN-DONE'}] * int(sys.argv[2]))
json.dump(cfg, open(sys.argv[1], 'w', encoding='utf-8'), ensure_ascii=False)
PY
  python3 "$HELPER" llm "$LLM_PORT" "$WORK/fake_llm.json" "$WORK/llm_requests.jsonl" \
    > "$WORK/llm.log" 2>&1 &
  LLM_PID=$!
  python3 "$HELPER" wait-port "$LLM_PORT" "$(smoke_tmo 10)"
  echo "  fake LLM up: pid=$LLM_PID log=$WORK/llm.log"

  # ---------- 2. serve ----------
  echo "STEP 2/8: 独立 HOME/配置/git 仓库 + bin/ai serve"
  mkdir -p "$HOME_DIR/.ai/roles/coder" "$HOME_DIR/.ai/runs" "$TMUX_TMP" "$REPO"

  printf 'version: 1\nname: coder\n' > "$HOME_DIR/.ai/roles/coder/agent.yaml"

  # The guard smoke never tests compaction: contextWindow 20000 puts the soft
  # threshold (0.25×window = 5000, budget.decide) above every scripted-context
  # estimate (recovery request measured 3976 tokens in CI job 52696522365 and
  # 4015 locally), so decide is None everywhere and no optional compact ask
  # consumes a response slot. At the previous 8000, tierHigh 4000 sat within
  # ~25 tokens of that estimate and the ask appeared on one platform but not
  # the other.
  cat > "$CFG" <<JSON
{"model":{"id":"smoke-fake","provider":"fake","baseUrl":"http://127.0.0.1:$LLM_PORT/v1","api":"openai-completions","contextWindow":20000,"maxTokens":100}}
JSON
  git init -q "$REPO"
  git -C "$REPO" config user.email smoke@example.invalid
  git -C "$REPO" config user.name smoke
  printf 'SMOKE-BEFORE\n' > "$REPO/a.txt"
  git -C "$REPO" add a.txt
  git -C "$REPO" commit -q -m init
  printf 'Read a.txt, then edit the marker in a.txt.' > "$TASK"
  export HOME="$HOME_DIR" AI_CONFIG_PATH="$CFG" TMUX_TMPDIR="$TMUX_TMP"
  export SMOKE_RUN_ID="$RUN_ID"
  (
    cd "$REPO"
    exec "$AI" serve --role coder --id "$RUN_ID" --id-file "$IDFILE" \
      --name smoke --input-file "$TASK"
  ) > "$WORK/serve.log" 2>&1 &
  SERVE_PID=$!
  local PORT SPID PORT_NUM
  PORT=$(python3 "$HELPER" idfile "$IDFILE" socket "$(smoke_tmo 15)")
  PORT_NUM=${PORT##*:}
  SPID=$(python3 "$HELPER" idfile "$IDFILE" pid "$(smoke_tmo 15)")
  echo "  serve up: id=$RUN_ID pid=$SPID socket=$PORT"

  # D20：pid_start_time 必须写出（原版 meta.go 用 LC_TIME=C 解析 ps lstart）。
  # 取不到时 ai ls 会退化为只查 kill -0，无法检测 PID 复用；smoke 在这里拦住。
  local RUN_META="$HOME_DIR/.ai/runs/$RUN_ID/run.json"
  python3 - "$RUN_META" <<'PY'
import json, sys
meta = json.load(open(sys.argv[1], encoding='utf-8'))
start = meta.get('pid_start_time', 0)
if not isinstance(start, int) or start <= 0:
    print('SMOKE-FAIL: pid_start_time missing or zero: %r' % meta, file=sys.stderr)
    sys.exit(1)
print('  ok pid_start_time: %d' % start)
started = meta.get('started_at')
if not isinstance(started, int) or str(started) != meta.get('createdAt'):
    print('SMOKE-FAIL: createdAt must mirror started_at: %r' % meta, file=sys.stderr)
    sys.exit(1)
print('  ok createdAt==started_at: %d' % started)
PY

  # W15-fix4：等首轮 turn（serve --input-file）收口再连 watch。
  # 根因（run 47527215229，本地短路径复现）：ACP 路由下 watch 的 session/load 只回放
  # 连接时刻已落盘的消息快照；serve 首轮 turn 由 legacy ctl 侧发起，其 live 事件只回给
  # 发起 prompt 的连接，不推送 ACP watch。watch 在 turn 进行中连接 → replay 无 TurnEnd、
  # live 收不到 → 只能干等到 --timeout（CI 160s 亦然）。legacy 路由的 watch 从 ctl WAL
  # replay 完整历史，所以只在 ACP 路由（Linux 短 socket 路径）暴露。等 agent_end 落 WAL
  # 再 watch，被测语义与 legacy 路由一致：断言的帧同样来自 replay。live 推送缺口在
  # tests/ORIGIN.md 登记（ai6 实现，非测试问题）。
  local FIRST_WAL="$HOME_DIR/.ai/runs/$RUN_ID/events.jsonl"
  for _i in $(seq 1 "$(smoke_tmo 100)"); do
    grep -q '"type":"agent_end"' "$FIRST_WAL" 2>/dev/null && break
    sleep 0.2
  done
  grep -q '"type":"agent_end"' "$FIRST_WAL" \
    || die "first turn did not finish: no agent_end in $FIRST_WAL"
  echo "  ok first turn settled (agent_end in WAL)"

  # ---------- 3. watch 第一轮 ----------
  echo "STEP 3/8: watch --follow 断言工具名与 TurnEnd"
  local watch_code
  watch_code=$(run_cli "$(smoke_tmo 40)" "$WORK/watch.log" "$WORK/watch.exit" \
    "$AI" watch --id-file "$IDFILE" --follow --timeout "$(smoke_tmo 20)s")
  if [ "$watch_code" != 0 ]; then
    echo "WATCH output: $(cat "$WORK/watch.log")" >&2
    die "watch exit: got=$watch_code want=0"
  fi
  assert_contains "$WORK/watch.log" '"type":"ToolStart"' 'watch ToolStart'
  assert_contains "$WORK/watch.log" '"name":"read"' 'watch read tool'
  assert_contains "$WORK/watch.log" '"name":"edit"' 'watch edit tool'
  assert_contains "$WORK/watch.log" 'TASK-DONE-L3' 'watch text delta'
    assert_contains "$WORK/watch.log" '"type":"TurnEnd"' 'watch TurnEnd'
    # D19/W3-4b：fake LLM 的 smoke 因 ACP socket path_too_long 走 legacy ctl 路由，
  # agent 的 TokenUsage（R6.8）仍照原样出现；这里只校验 usage 行形状，不要求 usage_update 存在。
  # usage_update 的 ContextUsage(used,size) / 无 legacy TokenUsage 由 STEP 3c 假 ACP 帧专检。
  python3 "$HELPER" check-usage "$WORK/watch.log" watch legacy "$FAKE_USAGE_VECTOR"
  # LLM 请求必须带真实 tool schema（原版 buildTools 携带 description/parameters JSON）。
  # 缺 schema 时真模型（qwen 等）会退化成空参 tool_calls 死循环，内层循环永不收敛。
  if grep -Fq 'parameters\":null' "$WORK/llm_requests.jsonl"; then
    die "LLM request tools: 出现 parameters:null（tool schema 未接线）"
  fi
  if ! grep -Fq 'Read a file with 1-indexed offset and line limit.' "$WORK/llm_requests.jsonl"; then
    die "LLM request tools: read 工具缺 description/schema"
  fi
  echo "  ok LLM request tools: 真实 schema（无 parameters:null）"
  # runtime 组默认关；显式开启后，第二段 prompt 才会产出可断言的 sched 事件。
  echo "STEP 3b/8: 显式开启 runtime trace 组（默认关闭）"
  local toggle_code
  toggle_code=$(run_cli "$(smoke_tmo 20)" "$WORK/toggle.log" "$WORK/toggle.exit" \
    "$AI" send --id-file "$IDFILE" '/set trace-events enable sched gc')
  if [ "$toggle_code" != 0 ]; then
    echo "TOGGLE output: $(cat "$WORK/toggle.log")" >&2
    die "runtime trace toggle exit: got=$toggle_code want=0"
  fi
    local FIRST_MAX
  FIRST_MAX=$(python3 "$HELPER" cache "$PORT_NUM" 1 "$WORK/cache-first.log" 2)
  echo "  first turn cached max seq=$FIRST_MAX"

# ---------- 3c. fake ACP usage_update 帧（W3-4b 回退敏感） ----------
  echo "STEP 3c/8: 假 ACP usage_update 帧只落 ContextUsage(used,size)"
  local FAKE_USAGE_DIR="$WORK/usage-fake"
  mkdir -p "$FAKE_USAGE_DIR"
  python3 "$HELPER" fake-acp-usage "$FAKE_USAGE_DIR" "$FAKE_USAGE_VECTOR" \
    > "$WORK/usage-fake-server.log" 2>&1 &
  FAKE_ACP_PID=$!
  for _i in $(seq 1 "$(smoke_tmo 50)"); do
    [ -f "$FAKE_USAGE_DIR/ready" ] && break
    sleep 0.1
  done
  [ -f "$FAKE_USAGE_DIR/ready" ] || die "fake ACP not ready: $(cat "$WORK/usage-fake-server.log")"
  local fake_usage_code
  fake_usage_code=$(run_cli "$(smoke_tmo 20)" "$WORK/usage-fake.log" "$WORK/usage-fake.exit" \
    "$AI" watch --id-file "$FAKE_USAGE_DIR/run.json" --follow --timeout "$(smoke_tmo 5)s")
  if [ "$fake_usage_code" != 0 ]; then
    echo "FAKE ACP WATCH output: $(cat "$WORK/usage-fake.log")" >&2
    die "fake ACP watch exit: got=$fake_usage_code want=0"
  fi
  assert_contains "$WORK/usage-fake.log" '"type":"TurnEnd"' 'fake ACP TurnEnd'
  python3 "$HELPER" check-usage "$WORK/usage-fake.log" 'fake ACP usage_update' strict "$FAKE_USAGE_VECTOR"
  wait "$FAKE_ACP_PID" || die "fake ACP server failed: $(cat "$WORK/usage-fake-server.log")"
  FAKE_ACP_PID=""

# ---------- 3b. watch --since 字节旁路（W3-2 向量 2/3/5） ----------
  echo "STEP 3b/8: watch --since 字节旁路（不连 ACP，末尾 __offset）"
  local EVENTS="$HOME_DIR/.ai/runs/$RUN_ID/events.jsonl"
  local SOCKET_COUNT="$WORK/fake-acp-connections.txt"
  local FAKE_SOCK="$WORK/fake-acp.sock"
  [ -f "$EVENTS" ] || die "events.jsonl missing: $EVENTS"
  local EV_LINES EV_SIZE
  EV_LINES=$(wc -l < "$EVENTS" | tr -d ' ')
  EV_SIZE=$(wc -c < "$EVENTS" | tr -d ' ')
  if [ "$EV_LINES" != 1 ]; then
    die "events.jsonl lines: got=$EV_LINES want=1 content=$(cat "$EVENTS")"
  fi
  assert_contains "$EVENTS" '"type":"agent_end"' 'events.jsonl only agent_end'
  # 计数监听器：--since 若误走 ACP attach 会在这里留下连接。
  python3 - "$FAKE_SOCK" "$SOCKET_COUNT" <<'PY' &
import os, socket, sys, time
sock_path, count_path = sys.argv[1], sys.argv[2]
open(count_path, 'w').write('0')
try:
    os.unlink(sock_path)
except FileNotFoundError:
    pass
srv = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
srv.bind(sock_path)
srv.listen(8)
srv.settimeout(0.2)
n = 0
deadline = time.time() + 120
while time.time() < deadline:
    try:
        conn, _ = srv.accept()
    except socket.timeout:
        if os.path.exists(count_path + '.stop'):
            break
        continue
    n += 1
    open(count_path, 'w').write(str(n))
    conn.close()
srv.close()
PY
  local LISTENER_PID=$!
  for _ in $(seq 1 "$(smoke_tmo 50)"); do [ -S "$FAKE_SOCK" ] && break; sleep 0.1; done
  [ -S "$FAKE_SOCK" ] || die "counting listener did not start at $FAKE_SOCK"
  # 完成态 run：run.json 的 acpSocket 指向计数 socket，证明 --since 不碰 ACP 也能读。
  local SINCE_RUN="SINCE-RUN-$$" SINCE_DIR="$HOME_DIR/.ai/runs/SINCE-RUN-$$"
  local SINCE_IDFILE="$WORK/since-id.json"
  mkdir -p "$SINCE_DIR"
  printf '{"id":"%s","status":"done","acpSocket":"%s","pid":0}\n' "$SINCE_RUN" "$FAKE_SOCK" \
    > "$SINCE_DIR/run.json"
  printf '{"id":"%s"}\n' "$SINCE_RUN" > "$SINCE_IDFILE"
  printf '{"type":"agent_end","success":true,"error":"","timestamp":1700000000}\n' \
    > "$SINCE_DIR/events.jsonl"
  local SINCE_SIZE SINCE_CODE
  SINCE_SIZE=$(wc -c < "$SINCE_DIR/events.jsonl" | tr -d ' ')
  SINCE_CODE=$(run_cli "$(smoke_tmo 20)" "$WORK/since.log" "$WORK/since.exit" \
    "$AI" watch --id-file "$SINCE_IDFILE" --since 0)
  if [ "$SINCE_CODE" != 0 ]; then
    die "watch --since exit: got=$SINCE_CODE want=0 output=$(cat "$WORK/since.log" 2>/dev/null)"
  fi
  assert_contains "$WORK/since.log" '"type":"agent_end"' 'watch --since prints events bytes'
  assert_contains "$WORK/since.log" "__offset:$SINCE_SIZE" 'watch --since trailing __offset'
  : > "$SOCKET_COUNT.stop"
  wait "$LISTENER_PID" 2>/dev/null || true
  local SOCK_CONNS
  SOCK_CONNS=$(cat "$SOCKET_COUNT" 2>/dev/null || echo 0)
  if [ "$SOCK_CONNS" != 0 ]; then
    die "watch --since connected ACP: got=$SOCK_CONNS want=0"
  fi
  echo "  ok watch --since did not touch ACP socket: connections=$SOCK_CONNS"
  # 向量 3：文件未增长时只输出 __offset，不重播事件。
  local NOTGROWN_CODE
  NOTGROWN_CODE=$(run_cli "$(smoke_tmo 20)" "$WORK/since2.log" "$WORK/since2.exit" \
    "$AI" watch --id-file "$SINCE_IDFILE" --since "$SINCE_SIZE")
  if [ "$NOTGROWN_CODE" != 0 ]; then
    die "watch --since (not grown) exit: got=$NOTGROWN_CODE want=0"
  fi
  if grep -Fq '"type":"agent_end"' "$WORK/since2.log"; then
    die "watch --since (not grown) reprinted events: $(cat "$WORK/since2.log")"
  fi
  assert_contains "$WORK/since2.log" "__offset:$SINCE_SIZE" 'watch --since not-grown __offset'
  # --follow 优先（原版 watch_model.go:436 先于 :460）：同给 --since 时不走字节旁路。
  local BOTH_CODE
  BOTH_CODE=$(run_cli "$(smoke_tmo 20)" "$WORK/since3.log" "$WORK/since3.exit" \
    "$AI" watch --id-file "$SINCE_IDFILE" --since 0 --follow --timeout "$(smoke_tmo 5)s")
  if [ "$BOTH_CODE" = 0 ] || grep -Fq '__offset:' "$WORK/since3.log"; then
    die "watch --since --follow: got exit=$BOTH_CODE want!=0 and no __offset (follow must win)"
  fi
  echo "  ok --follow wins over --since: exit=$BOTH_CODE, no __offset"
  # 向量 5：镜像不污染 WAL —— 事件 1 行，WAL 仍有多行。
  local WAL_PATH WAL_LINES
  WAL_PATH=$(python3 "$HELPER" pick-wal "$HOME_DIR/.ai/sessions")
  WAL_LINES=$(wc -l < "$WAL_PATH" | tr -d ' ')
  if [ "$WAL_LINES" -lt 2 ]; then
    die "messages.jsonl lines: got=$WAL_LINES want>=2 (events=$EV_LINES)"
  fi
  echo "  ok mirror isolated: events lines=$EV_LINES wal lines=$WAL_LINES"  # ---------- 4. send 第二轮 ----------
  echo "STEP 4/8: send --wait 第二个 prompt（新 TurnEnd，非回放）"
  local send_code
  send_code=$(run_cli "$(smoke_tmo 40)" "$WORK/send.log" "$WORK/send.exit" \
    "$AI" send --id-file "$IDFILE" --wait 'SECOND PROMPT L3')
  if [ "$send_code" != 0 ]; then
    echo "SEND output: $(cat "$WORK/send.log")" >&2
    die "send --wait exit: got=$send_code want=0"
  fi
  local LAST_MAX
  LAST_MAX=$(python3 "$HELPER" cache "$PORT_NUM" 1 "$WORK/cache-second.log" 2)
  if [ "$LAST_MAX" -le "$FIRST_MAX" ]; then
    die "second turn did not complete: max seq got=$LAST_MAX want > $FIRST_MAX"
  fi
  assert_contains "$WORK/cache-second.log" 'SECOND-TURN-DONE' 'send second turn text'
  assert_contains "$WORK/cache-second.log" '"type":"TurnEnd"' 'send second TurnEnd'
    python3 "$HELPER" check-usage "$WORK/send.log" send legacy "$FAKE_USAGE_VECTOR"
  echo "  second turn done: seq $FIRST_MAX -> $LAST_MAX"

  # ---------- 4a. loop guard turn (#617) ----------
  # Nine identical read calls → the production ring must carry exactly 3
  # tool_loop_guard_triggered events; check-trace reads them back and asserts the four
  # fields reason/call_count/hard_abort/feedback_attempt.
  echo "STEP 4a/8: send guard prompt → tool_loop_guard_triggered 进生产 ring（#617）"
  local guard_code
  guard_code=$(run_cli "$(smoke_tmo 40)" "$WORK/guard.log" "$WORK/guard.exit" \
    "$AI" send --id-file "$IDFILE" --wait 'GUARD PROMPT L3')
  if [ "$guard_code" != 0 ]; then
    echo "GUARD send output: $(cat "$WORK/guard.log")" >&2
    die "guard send --wait exit: got=$guard_code want=0"
  fi
  assert_contains "$WORK/guard.log" 'GUARD-DONE-L3' 'guard turn final text'

  if [ "$EXTRA_TURNS" -gt 0 ]; then
    echo "STEP 4b/8: long run ($EXTRA_TURNS extra prompts) → ring wrap"
    local i=1 long_code long_log
    while [ "$i" -le "$EXTRA_TURNS" ]; do
      long_log="$WORK/long-$i.log"
      long_code=$(run_cli "$(smoke_tmo 40)" "$long_log" "$WORK/long-$i.exit" \
        "$AI" send --id-file "$IDFILE" --wait "LONG PROMPT $i")
      if [ "$long_code" != 0 ]; then
        echo "LONG send output: $(cat "$long_log")" >&2
        die "long send --wait #$i exit: got=$long_code want=0"
      fi
      if [ $(( i % 20 )) -eq 0 ] || [ "$i" -eq "$EXTRA_TURNS" ]; then
        assert_contains "$long_log" 'LONG-TURN-DONE' "long turn $i text"
      fi
      i=$((i + 1))
    done
  fi

  # ---------- 5. kill ----------
  echo "STEP 5/8: kill 清理进程/端口/status 标记（无 tmux 噪音）"
  local kill_code
  kill_code=$(run_cli "$(smoke_tmo 20)" "$WORK/kill.log" "$WORK/kill.exit" \
    "$AI" kill --id "$RUN_ID")
  if [ "$kill_code" != 0 ]; then
    echo "KILL output: $(cat "$WORK/kill.log")" >&2
    die "kill exit: got=$kill_code want=0"
  fi
  python3 "$HELPER" postcheck "$PORT_NUM" "$SPID" \
    "$HOME_DIR/.ai/runs/$RUN_ID/status.json" "$IDFILE" "$WORK/kill.log"
  SERVE_PID=""

  # ---------- 6. 产物检查 ----------
  echo "STEP 6/8: 文件改动 / WAL 重放 / trace ring + span ledger"
  assert_contains "$REPO/a.txt" 'SMOKE-AFTER-P5T2B' 'edited file marker'
  local WAL TRACE_DIR DECODER
  WAL=$(python3 "$HELPER" pick-wal "$HOME_DIR/.ai/sessions")
  TRACE_DIR="$HOME_DIR/.ai/runs/$RUN_ID"
  DECODER="$ROOT/vendor/tinyactor/tools/trace_decode"
  [ -x "$DECODER" ] || die "trace_decode missing: $DECODER"
  python3 "$HELPER" check-wal "$WAL" TASK-DONE-L3 SECOND-TURN-DONE
  python3 "$HELPER" check-original-history "$WAL"
  python3 "$HELPER" check-trace "$TRACE_DIR" "$DECODER" "$EXTRA_TURNS"
  # 14 base fake responses (4 pre-guard + 9 guard reads + guard finale; no compact ask
  # fires at contextWindow=20000, see STEP 2), plus one LONG-TURN-DONE per extra turn.
  python3 "$HELPER" check-llm "$WORK/llm_requests.jsonl" "$((14 + EXTRA_TURNS))"
  echo "  artifacts: file=$REPO/a.txt wal=$WAL trace=$TRACE_DIR"

  # ---------- 7. 冷启动空缓存：serve 无 input-file → watch --follow → send ----------
  echo "STEP 7/8: 冷启动 serve（无 input-file）→ watch --follow → send → 工具名/TurnEnd"
  local COLD_RUN_ID="smoke-cold-$$" COLD_LLM_PORT COLD_HOME="$WORK/cold-home"
  local COLD_CFG="$WORK/cold-config.json" COLD_REPO="$WORK/cold-repo"
  local COLD_TMUX_TMP="$WORK/cold-tmux" COLD_IDFILE
  COLD_IDFILE="$COLD_HOME/.ai/runs/$COLD_RUN_ID/id.json"
  COLD_LLM_PORT=$(python3 "$HELPER" free-port)
  python3 - "$WORK/cold-llm.json" <<'PY'
import json, sys
cfg = {
  'delay_ms': 200,
  'responses': [
    {'text': 'COLD-READING', 'calls': [
      {'id': 'c1', 'name': 'read', 'arguments': {'path': 'a.txt'}}]},
    {'calls': [
      {'id': 'c2', 'name': 'edit', 'arguments': {
        'path': 'a.txt', 'oldText': 'SMOKE-BEFORE', 'newText': 'COLD-AFTER'}}]},
    {'text': 'COLD-DONE-L3'}
  ]
}
json.dump(cfg, open(sys.argv[1], 'w', encoding='utf-8'), ensure_ascii=False)
PY
  python3 "$HELPER" llm "$COLD_LLM_PORT" "$WORK/cold-llm.json" "$WORK/cold-llm-requests.jsonl" \
    > "$WORK/cold-llm.log" 2>&1 &
  COLD_LLM_PID=$!
  python3 "$HELPER" wait-port "$COLD_LLM_PORT" "$(smoke_tmo 10)"
  mkdir -p "$COLD_HOME/.ai/roles/coder" "$COLD_HOME/.ai/runs" "$COLD_TMUX_TMP" "$COLD_REPO"
  printf 'version: 1\nname: coder\n' > "$COLD_HOME/.ai/roles/coder/agent.yaml"
  cat > "$COLD_CFG" <<JSON
{"model":{"id":"smoke-fake","provider":"fake","baseUrl":"http://127.0.0.1:$COLD_LLM_PORT/v1","api":"openai-completions","contextWindow":8000,"maxTokens":100}}
JSON
  git init -q "$COLD_REPO"
  git -C "$COLD_REPO" config user.email smoke@example.invalid
  git -C "$COLD_REPO" config user.name smoke
  printf 'SMOKE-BEFORE\n' > "$COLD_REPO/a.txt"
  git -C "$COLD_REPO" add a.txt
  git -C "$COLD_REPO" commit -q -m init
  export HOME="$COLD_HOME" AI_CONFIG_PATH="$COLD_CFG" TMUX_TMPDIR="$COLD_TMUX_TMP"
  (
    cd "$COLD_REPO"
    exec "$AI" serve --role coder --id "$COLD_RUN_ID" --id-file "$COLD_IDFILE" --name cold
  ) > "$WORK/cold-serve.log" 2>&1 &
  COLD_SERVE_PID=$!
  local COLD_PORT COLD_PORT_NUM COLD_SPID COLD_MAX
  COLD_PORT=$(python3 "$HELPER" idfile "$COLD_IDFILE" socket "$(smoke_tmo 15)")
  COLD_PORT_NUM=${COLD_PORT##*:}
  COLD_SPID=$(python3 "$HELPER" idfile "$COLD_IDFILE" pid "$(smoke_tmo 15)")
  # watch 先于任何 prompt 订阅：若空缓存仍报 gap，watch 会立刻退出并写下 exit-file。
  python3 "$HELPER" runcli "$(smoke_tmo 40)" "$WORK/cold-watch.exit" "$WORK/cold-watch.log" \
    "$AI" watch --id-file "$COLD_IDFILE" --follow --pretty --timeout "$(smoke_tmo 20)s" \
    >/dev/null 2>&1 &
  COLD_WATCH_PID=$!
  sleep 1
  if [ -f "$WORK/cold-watch.exit" ]; then
    echo "COLD WATCH output: $(cat "$WORK/cold-watch.log")" >&2
    die "cold watch exited before prompt: got=$(cat "$WORK/cold-watch.exit") want=alive"
  fi
  COLD_MAX=$(python3 "$HELPER" cache "$COLD_PORT_NUM" 1 "$WORK/cold-cache-empty.log" 1)
  if [ "$COLD_MAX" != -1 ]; then
    die "cold cache should be empty: got=$COLD_MAX want=-1"
  fi
  assert_not_contains "$WORK/cold-cache-empty.log" '"code":"gap"' 'cold empty cache subscribe not gap'
  local cold_send_code
  cold_send_code=$(run_cli "$(smoke_tmo 40)" "$WORK/cold-send.log" "$WORK/cold-send.exit" \
    "$AI" send --id-file "$COLD_IDFILE" --wait 'Read a.txt, then edit the marker in a.txt.')
  if [ "$cold_send_code" != 0 ]; then
    echo "COLD SEND output: $(cat "$WORK/cold-send.log")" >&2
    die "cold send --wait exit: got=$cold_send_code want=0"
  fi
  for _i in $(seq 1 "$(smoke_tmo 100)"); do
    [ -f "$WORK/cold-watch.exit" ] && break
    sleep 0.2
  done
  if [ ! -f "$WORK/cold-watch.exit" ]; then
    COLD_WATCH_PID=""
    die "cold watch did not finish after TurnEnd: got=timeout want=exit 0 within $(smoke_tmo 20)s"
  fi
  local cold_watch_code
  cold_watch_code=$(cat "$WORK/cold-watch.exit")
  if [ "$cold_watch_code" != 0 ]; then
    echo "COLD WATCH output: $(cat "$WORK/cold-watch.log")" >&2
    die "cold watch --follow exit: got=$cold_watch_code want=0"
  fi
    assert_not_contains "$WORK/cold-watch.log" '"code":"gap"' 'cold watch never saw gap'
  # I-3：--pretty（对齐原版 subcommand/run/watch_model.go:696-760）只吐可读文本，
  # 不再混 raw JSON 帧；这里就是 smoke 里唯一的 --pretty 覆盖点。
  assert_contains "$WORK/cold-watch.log" '  tool: read start (path=a.txt)' 'cold watch read tool'
  assert_contains "$WORK/cold-watch.log" '  tool: edit start (path=a.txt)' 'cold watch edit tool'
  assert_contains "$WORK/cold-watch.log" '  tool: read done' 'cold watch tool done'
  assert_contains "$WORK/cold-watch.log" 'COLD-DONE-L3' 'cold watch final text'
  assert_contains "$WORK/cold-watch.log" 'ai: turn complete' 'cold watch TurnEnd'
  assert_not_contains "$WORK/cold-watch.log" '"sessionUpdate"' 'cold watch --pretty 不吐 raw 事件'
    python3 "$HELPER" check-usage "$WORK/cold-watch.log" 'cold watch' legacy "$FAKE_USAGE_VECTOR"
  assert_contains "$COLD_REPO/a.txt" 'COLD-AFTER' 'cold edited file marker'
  local cold_kill_code
  cold_kill_code=$(run_cli "$(smoke_tmo 20)" "$WORK/cold-kill.log" "$WORK/cold-kill.exit" \
    "$AI" kill --id "$COLD_RUN_ID")
  if [ "$cold_kill_code" != 0 ]; then
    echo "COLD KILL output: $(cat "$WORK/cold-kill.log")" >&2
    die "cold kill exit: got=$cold_kill_code want=0"
  fi
  SMOKE_RUN_ID="$COLD_RUN_ID" python3 "$HELPER" postcheck "$COLD_PORT_NUM" "$COLD_SPID" \
    "$COLD_HOME/.ai/runs/$COLD_RUN_ID/status.json" "$COLD_IDFILE" "$WORK/cold-kill.log"
  COLD_SERVE_PID=""

  # STEP 8/8: W7 secret 注入 E2E（W9-5-fix）。自包含真实进程 case：独立临时 HOME +
  # 脚本化 fake LLM + PATH 前端 fake sudo shim（不写共享 ~/.ai、不连真 provider、
  # 不执行真实 sudo），oracle = tests/vectors/tools/sudo/env-injection-e2e.json。
  # 门禁对象：密文禁入 /bin/sh -c 命令行（env 前缀）、密码经 stdin 注入、
  # 无密码走 sudo -n + 静态 hint——三类回归（密码进 argv / hint 含密码 /
  # 删 stdin 注入）任一出现都会让本步 FAIL（变异证据见 tests/ORIGIN.md W9-5-fix）。
  echo "STEP 8/8: W7 secret 注入 E2E（sudo_env_smoke.sh）"
  "$ROOT/tests/sudo_env_smoke.sh"

          # #558：默认 ACP 入口 + 配套 worker，覆盖前台交接、硬截止和独立唤醒。
  python3 "$ROOT/tests/task_wake_smoke.py" "$AI"

  echo "smoke: PASS (8/8 + task wake)"
}

main "$@"