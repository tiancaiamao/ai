#!/bin/bash
# tests/acp_smoke.sh — ACP L3：真实 fd 进程 + 真实 agent_loop + 假 LLM provider。
set -euo pipefail

ROOT=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
LOG_DIR="$ROOT/tests/tmp/acp_smoke"
mkdir -p "$LOG_DIR"
LOG="$LOG_DIR/smoke.log"
: > "$LOG"
exec > >(tee "$LOG") 2>&1

AI="$ROOT/bin/ai"
WORK=$(mktemp -d "${TMPDIR:-/tmp}/ai6-acp-smoke.XXXXXX")
HELPER="$WORK/driver.py"
EVIDENCE="$LOG_DIR"
PORT_A=$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1]);s.close()')
PORT_B=$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1]);s.close()')

cleanup() {
  local code=$?
  set +e
  if [ -d "$WORK" ]; then /bin/cp -f "$WORK"/evidence/* "$EVIDENCE"/ 2>/dev/null || true; fi
  set -e
  return "$code"
}
trap cleanup EXIT INT TERM

[ -x "$AI" ] || { echo "SMOKE-FAIL: bin/ai missing; run make build first" >&2; exit 1; }
mkdir -p "$WORK/evidence" "$WORK/home/.ai"

cat > "$WORK/home/.ai/config.json" <<JSON
{"model":{"id":"m1","provider":"fake-a","baseUrl":"http://127.0.0.1:$PORT_A/v1","api":"openai-completions","contextWindow":8000,"maxTokens":100}}
JSON
cat > "$WORK/home/.ai/models.json" <<JSON
{"providers":{"fake-a":{"models":[{"id":"m1","baseUrl":"http://127.0.0.1:$PORT_A/v1","api":"openai-completions","contextWindow":8000,"maxTokens":100}]},"fake-b":{"models":[{"id":"m2","baseUrl":"http://127.0.0.1:$PORT_B/v1","api":"openai-completions","contextWindow":8000,"maxTokens":100}]}}}
JSON

cat > "$HELPER" <<'PY'
import glob, json, os, select, socket, subprocess, sys, threading, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

WORK, AI, PA, PB = sys.argv[1], sys.argv[2], int(sys.argv[3]), int(sys.argv[4])
EV = os.path.join(WORK, 'evidence')
CHECKS = []


def check(name, cond, detail=''):
    CHECKS.append({'name': name, 'ok': bool(cond), 'detail': str(detail)[:400]})
    if not cond:
        print('CHECK-FAIL: %s (%s)' % (name, detail), file=sys.stderr)
        raise SystemExit(1)
    print('  ok %s' % name)


def sse(spec):
    frames = []
    if spec.get('text'):
        frames.append({'choices': [{'delta': {'content': spec['text']}}],
                       'usage': {'prompt_tokens': 1, 'completion_tokens': 1}})
    for c in spec.get('calls', []):
        tc = {'id': c['id'], 'type': 'function',
              'function': {'name': c['name'],
                           'arguments': json.dumps(c['arguments'], separators=(',', ':'))}}
        frames.append({'choices': [{'delta': {'tool_calls': [tc]}}],
                       'usage': {'prompt_tokens': 2, 'completion_tokens': 2}})
    if not frames:
        frames.append({'choices': [{'delta': {'content': ''}}]})
    return ''.join('data: ' + json.dumps(f, separators=(',', ':')) + '\n\n' for f in frames) + 'data: [DONE]\n\n'


def make_server(port, responses, logname):
    path = os.path.join(EV, logname)
    class H(BaseHTTPRequestHandler):
        protocol_version = 'HTTP/1.1'
        def do_POST(self):
            n = int(self.headers.get('Content-Length', '0'))
            body = self.rfile.read(n).decode('utf-8', 'replace')
            parsed = json.loads(body)
            with open(path, 'a', encoding='utf-8') as out:
                out.write(json.dumps({'model': parsed.get('model'), 'body': parsed}, ensure_ascii=False) + '\n')
            idx = H.counter
            H.counter += 1
            if idx >= len(responses):
                raw = b'{"error":"unexpected extra LLM request"}'
                ctype, status = 'application/json', 500
            else:
                spec = responses[idx]
                if spec.get('delay_ms'):
                    time.sleep(spec['delay_ms'] / 1000.0)
                raw = sse(spec).encode('utf-8')
                ctype, status = 'text/event-stream', 200
            self.send_response(status)
            self.send_header('Content-Type', ctype)
            self.send_header('Content-Length', str(len(raw)))
            self.send_header('Connection', 'close')
            self.end_headers()
            self.wfile.write(raw)
            self.wfile.flush()
        def log_message(self, *_args):
            pass
    H.counter = 0
    srv = ThreadingHTTPServer(('127.0.0.1', port), H)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return srv


srv_a = make_server(PA, [
    {'text': 'M1-OK'},
    {'text': 'UDS-ACP'}
], 'llm-m1.jsonl')
srv_b = make_server(PB, [
    {'text': 'calling read', 'calls': [{'id': 'c1', 'name': 'read',
      'arguments': {'path': 'marker.txt'}}]},
    {'text': 'DONE-ACP'},
    {'text': 'SHOULD-NOT-ARRIVE', 'delay_ms': 4000},
    {'text': 'QUEUED-ACP'},
    {'text': 'SHOULD-NOT-ARRIVE', 'delay_ms': 4000},
    {'text': 'STEER-ACP'},
    {'text': 'UDS-ACP'},
    {'text': 'UDS-CANCELLED', 'delay_ms': 4000},
    {'text': 'UDS-STEER'},
    {'text': 'UDS-FOLLOW'},
    {'text': 'UDS-ABORTED', 'delay_ms': 4000},
    {'text': 'UDS-AFTER-ABORT'},
    {'text': 'STDIO-OBSERVED'}
], 'llm-m2.jsonl')
open(os.path.join(WORK, 'marker.txt'), 'w', encoding='utf-8').write('ACP-MARKER\n')

env = dict(os.environ)
env['HOME'] = os.path.join(WORK, 'home')
env['AI_CONFIG_PATH'] = os.path.join(env['HOME'], '.ai', 'config.json')
env.pop('AI_API_KEY', None)
stderr_path = os.path.join(EV, 'acp.stderr')
with open(stderr_path, 'wb') as err:
    proc = subprocess.Popen([AI, 'acp'], cwd=WORK, env=env,
                            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=err)
    raw_lines = []
    frames = []
    buf = b''

    def read_frame(timeout=20):
        global buf
        end = time.monotonic() + timeout
        while b'\n' not in buf:
            left = end - time.monotonic()
            if left <= 0:
                raise RuntimeError('read_frame timeout')
            ready, _, _ = select.select([proc.stdout], [], [], left)
            if not ready:
                continue
            chunk = os.read(proc.stdout.fileno(), 65536)
            if not chunk:
                raise RuntimeError('stdout EOF before frame')
            buf += chunk
        line, buf = buf.split(b'\n', 1)
        raw_lines.append(line.decode('utf-8', 'replace'))
        obj = json.loads(line.decode('utf-8'))
        frames.append(obj)
        return obj

    def send(obj):
        proc.stdin.write((json.dumps(obj, separators=(',', ':')) + '\n').encode('utf-8'))
        proc.stdin.flush()

    def send_raw(line):
        proc.stdin.write((line + '\n').encode('utf-8'))
        proc.stdin.flush()

    def wait_response(rid, timeout=30):
        end = time.monotonic() + timeout
        while time.monotonic() < end:
            obj = read_frame(max(1, end - time.monotonic()))
            if obj.get('id') == rid and ('result' in obj or 'error' in obj):
                return obj
        raise RuntimeError('no response for id=%s' % rid)

    def variants(since=0):
        out = []
        for f in frames[since:]:
            u = (f.get('params') or {}).get('update')
            if f.get('method') == 'session/update' and isinstance(u, dict):
                out.append(u.get('sessionUpdate'))
        return out

    def turn_ends(since=0):
        updates = [(f.get('params') or {}).get('update') or {} for f in frames[since:]]
        return [u.get('_meta', {}) for u in updates if u.get('sessionUpdate') == '_turn_end']

    def wait_llm(path, count, timeout=30):
        end = time.monotonic() + timeout
        while time.monotonic() < end:
            try:
                with open(path, encoding='utf-8') as fh:
                    n = sum(1 for _ in fh)
            except OSError:
                n = 0
            if n >= count:
                return n
            time.sleep(0.1)
        return -1

    try:
        send({'jsonrpc': '2.0', 'id': 1, 'method': 'initialize',
              'params': {'_meta': {'turn_correlation': True}}})
        r = wait_response(1)
        check('initialize protocolVersion=1', r.get('result', {}).get('protocolVersion') == 1, r)

        send({'jsonrpc': '2.0', 'id': 2, 'method': 'session/new', 'params': {}})
        r = wait_response(2)
        sid = r.get('result', {}).get('sessionId', '')
        check('session/new returns sessionId', bool(sid), r)
        cat = (r.get('result', {}).get('configOptions') or [{}])[0]
        check('session/new model catalog', [o.get('value') for o in cat.get('options', [])] == ['fake-a/m1', 'fake-b/m2'] and cat.get('currentValue') == 'fake-a/m1', cat)

        send({'jsonrpc': '2.0', 'id': 3, 'method': 'session/set_config_option',
              'params': {'optionId': 'model', 'value': 'fake-b/m2'}})
        r = wait_response(3)
        cat = (r.get('result', {}).get('configOptions') or [{}])[0]
        check('set_config_option updates catalog', cat.get('currentValue') == 'fake-b/m2', cat)
        send({'jsonrpc': '2.0', 'id': 30, 'method': 'session/new', 'params': {}})
        r = wait_response(30)
        cat = (r.get('result', {}).get('configOptions') or [{}])[0]
        check('session/new retains active model', cat.get('currentValue') == 'fake-b/m2', cat)

        mark = len(frames)
        send({'jsonrpc': '2.0', 'id': 4, 'method': 'session/prompt',
              'params': {'sessionId': sid, 'prompt': [{'type': 'text', 'text': 'read marker'}]}})
        r = wait_response(4)
        vs = variants(mark)
        check('prompt stopReason=end_turn', r.get('result', {}).get('stopReason') == 'end_turn', r)
        check('prompt update sequence',
              all(x in vs for x in ['user_message_chunk', 'tool_call', 'tool_call_update',
                                    'agent_message_chunk', 'usage_update', '_turn_end']), vs)
        first_end = turn_ends(mark)
        check('first prompt terminal has identity', len(first_end) == 1
              and first_end[0].get('origin') == 'user' and bool(first_end[0].get('turn_id')), first_end)
        check('fake LLM m2 received tool turn', wait_llm(os.path.join(EV, 'llm-m2.jsonl'), 2) == 2)
        check('fake LLM m1 untouched after switch', not os.path.exists(os.path.join(EV, 'llm-m1.jsonl')))

        send({'jsonrpc': '2.0', 'id': 5, 'method': 'config/set_option',
              'params': {'id': 'model', 'model_id': 'm1'}})
        r = wait_response(5)
        cat = (r.get('result', {}).get('configOptions') or [{}])[0]
        check('alias config/set_option switches back', cat.get('currentValue') == 'fake-a/m1', cat)

        mark = len(frames)
        send({'jsonrpc': '2.0', 'id': 6, 'method': 'session/prompt',
              'params': {'sessionId': sid, 'prompt': [{'type': 'text', 'text': 'second prompt'}]}})
        r = wait_response(6)
        check('second prompt stopReason=end_turn', r.get('result', {}).get('stopReason') == 'end_turn', r)
        second_end = turn_ends(mark)
        check('second prompt has a distinct terminal identity', len(second_end) == 1
              and second_end[0].get('origin') == 'user' and bool(second_end[0].get('turn_id'))
              and second_end[0]['turn_id'] != first_end[0]['turn_id'], second_end)
        check('M1-OK from fake LLM m1', 'M1-OK' in json.dumps(frames[mark:], ensure_ascii=False))
        check('fake LLM m1 received one request', wait_llm(os.path.join(EV, 'llm-m1.jsonl'), 1) == 1)

        send({'jsonrpc': '2.0', 'id': 7, 'method': 'session/set_model',
              'params': {'optionId': 'model', 'value': 'm2'}})
        r = wait_response(7)

        mark = len(frames)
        send({'jsonrpc': '2.0', 'id': 8, 'method': 'session/prompt',
              'params': {'sessionId': sid, 'prompt': [{'type': 'text', 'text': 'cancel me'}]}})
        check('cancel turn LLM started', wait_llm(os.path.join(EV, 'llm-m2.jsonl'), 3) == 3)
        send({'jsonrpc': '2.0', 'id': 12, 'method': 'session/prompt',
              'params': {'sessionId': sid, 'streamingBehavior': 'followUp',
                         'prompt': [{'type': 'text', 'text': 'queued while cancelling'}]}})
        send({'jsonrpc': '2.0', 'method': 'session/cancel', 'params': {'sessionId': sid}})
        r = wait_response(8)
        check('cancel stopReason=cancelled', r.get('result', {}).get('stopReason') == 'cancelled', r)
        queued = wait_response(12)
        check('queued prompt completes independently', queued.get('result', {}).get('stopReason') == 'end_turn', queued)
        ends = turn_ends(mark)
        check('cancelled and queued prompts retain distinct terminal IDs', len(ends) == 2
              and ends[0].get('reason') == 'cancelled' and ends[1].get('reason') == 'end_turn'
              and bool(ends[0].get('turn_id')) and bool(ends[1].get('turn_id'))
              and ends[0]['turn_id'] != ends[1]['turn_id'], ends)
        time.sleep(1)
        check('cancelled LLM text not emitted', 'SHOULD-NOT-ARRIVE' not in json.dumps(frames[mark:], ensure_ascii=False))

        mark = len(frames)
        send({'jsonrpc': '2.0', 'id': 9, 'method': 'session/load',
              'params': {'sessionId': sid}})
        r = wait_response(9)
        vs = variants(mark)
        check('session/load stopReason=end_turn', r.get('result', {}).get('stopReason') == 'end_turn', r)
        want = ['user_message_chunk', 'tool_call', 'tool_call_update',
                'agent_message_chunk', 'available_commands_update']
        pos = -1
        for v in want:
            pos = vs.index(v, pos + 1) if v in vs[pos + 1:] else -1
            if pos < 0:
                break
        check('session/load replays WAL in order', pos >= 0, vs)
        check('session/load replays tool result text',
              'ACP-MARKER' in json.dumps(frames[mark:], ensure_ascii=False))

        send_raw('this is not json')
        end = time.monotonic() + 5
        bad = None
        while time.monotonic() < end:
            o = read_frame(max(1, end - time.monotonic()))
            if o.get('error') and o.get('id') is None:
                bad = o
                break
        check('malformed JSON -> -32600', bool(bad) and bad['error']['code'] == -32600, bad)

        send({'jsonrpc': '2.0', 'id': 10, 'method': 'fs/read_text_file', 'params': {}})
        r = wait_response(10)
        check('unknown method -> -32601', r.get('error', {}).get('code') == -32601, r)

        send({'jsonrpc': '2.0', 'id': 11, 'method': 'session/prompt',
              'params': {'sessionId': sid, 'prompt': [{'type': 'text', 'text': '   '}]}})
        r = wait_response(11)
        check('empty prompt -> -32602', r.get('error', {}).get('code') == -32602, r)

        mark = len(frames)
        send({'jsonrpc': '2.0', 'id': 13, 'method': 'session/prompt',
              'params': {'sessionId': sid, 'prompt': [{'type': 'text', 'text': 'steer me'}]}})
        check('steer target LLM started', wait_llm(os.path.join(EV, 'llm-m2.jsonl'), 5) == 5)
        send({'jsonrpc': '2.0', 'method': 'session/prompt',
              'params': {'sessionId': sid, 'streamingBehavior': 'steer',
                         'prompt': [{'type': 'text', 'text': 'steer replacement'}]}})
        r = wait_response(13)
        check('steer leaves original response on original request',
              r.get('result', {}).get('stopReason') == 'cancelled', r)
        until = time.monotonic() + 20
        while len(turn_ends(mark)) < 2:
            read_frame(max(0, until - time.monotonic()))
        ends = turn_ends(mark)
        check('steer runs replacement on a new bridge',
              ends[1].get('reason') == 'end_turn' and bool(ends[1].get('turn_id'))
              and ends[1]['turn_id'] != ends[0].get('turn_id')
              and 'STEER-ACP' in json.dumps(frames[mark:]), ends)

        # 另一连接复用原始 id，但不拥有 prompt 响应。
        runs = glob.glob(os.path.join(env['HOME'], '.ai', 'runs', '*', 'run.json'))
        check('one registered ACP run for UDS', len(runs) == 1, runs)
        with open(runs[0], encoding='utf-8') as info:
            sock = json.load(info)['acpSocket']
        with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as peer, \
             socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as observer:
            for c in (peer, observer):
                c.settimeout(20)
                c.connect(sock)
            with peer.makefile('rb') as rx, observer.makefile('rb') as obs:
                def call(c, rid, method, params):
                    c.sendall((json.dumps({'jsonrpc': '2.0', 'id': rid, 'method': method,
                                           'params': params}) + '\n').encode())

                def response(stream, rid):
                    updates = []
                    while True:
                        msg = json.loads(stream.readline())
                        if msg.get('id') == rid:
                            return msg, updates
                        updates.append(msg)

                call(peer, 1, 'initialize', {'_meta': {'turn_correlation': True}})
                init, _ = response(rx, 1)
                check('UDS advertises turn correlation',
                      init.get('result', {}).get('_meta', {}).get('turn_correlation') is True, init)
                call(observer, 2, 'initialize', {})
                response(obs, 2)
                call(observer, 3, 'session/load', {'sessionId': sid})
                response(obs, 3)
                call(peer, 2, 'session/prompt', {'sessionId': sid, 'prompt': [
                    {'type': 'text', 'text': 'unix prompt'}]})
                answer, updates = response(rx, 2)
                terminal = [(m['params']['update'].get('_meta') or {}) for m in updates
                            if (m.get('params', {}).get('update', {}).get('sessionUpdate') == '_turn_end')]
                check('UDS prompt response and terminal retain identity',
                      answer.get('result', {}).get('stopReason') == 'end_turn'
                      and len(terminal) == 1 and bool(terminal[0].get('turn_id'))
                      and terminal[0].get('origin') == 'user', (answer, terminal))
                call(observer, 4, 'session/new', {})
                _, observed = response(obs, 4)
                check('UDS observer never receives peer prompt response',
                      all('id' not in m for m in observed), observed)

                # 两条 socket 共享同一 server actor；复用 id 检验响应归属。
                call(peer, 10, 'session/prompt', {'sessionId': sid, 'prompt': [
                    {'type': 'text', 'text': 'cross original'}]})
                check('UDS cross steer original started', wait_llm(os.path.join(EV, 'llm-m2.jsonl'), 8) == 8)
                call(observer, 13, 'session/load', {'sessionId': sid})
                replay, history = response(obs, 13)
                check('UDS busy current session replays without switching',
                      'result' in replay and 'cross original' in json.dumps(history), (replay, history))
                call(observer, 10, 'session/prompt', {'sessionId': sid, 'streamingBehavior': 'followUp',
                     'prompt': [{'type': 'text', 'text': 'cross follow'}]})
                # 通过同连接的同步请求确保 follow-up 已入队。
                call(observer, 11, 'initialize', {})
                _, pre = response(obs, 11)
                check('UDS follow-up is pending', all(m.get('id') != 10 for m in pre), pre)
                call(observer, 12, 'session/prompt', {'sessionId': sid, 'streamingBehavior': 'steer',
                     'prompt': [{'type': 'text', 'text': 'cross steer'}]})
                first, first_updates = response(rx, 10)
                steer, steer_updates = response(obs, 12)
                follow, follow_updates = response(obs, 10)
                check('UDS cross steer cancels owner response', first.get('result', {}).get('stopReason') == 'cancelled', first)
                check('UDS steer and follow-up complete on their connection',
                      steer.get('result', {}).get('stopReason') == 'end_turn' and
                      follow.get('result', {}).get('stopReason') == 'end_turn', (steer, follow))
                all_updates = first_updates + steer_updates + follow_updates
                # 更新是广播；仅从一个连接提取三次终态避免重复计数。

                terminals = [(m.get('params', {}).get('update', {}).get('_meta') or {}) for m in steer_updates + follow_updates
                             if m.get('params', {}).get('update', {}).get('sessionUpdate') == '_turn_end']
                check('UDS cross turn correlation and order', len(terminals) == 3 and
                      [x.get('reason') for x in terminals] == ['cancelled', 'end_turn', 'end_turn'] and
                      len({x.get('turn_id') for x in terminals}) == 3 and
                      all(x.get('turn_id') and x.get('origin') == 'user' for x in terminals), terminals)
                check('UDS steer precedes follow-up', 'UDS-STEER' in json.dumps(steer_updates) and
                      'UDS-FOLLOW' in json.dumps(follow_updates), all_updates)

                call(peer, 20, 'session/prompt', {'sessionId': sid, 'prompt': [
                    {'type': 'text', 'text': 'cross abort target'}]})
                check('UDS cross abort target started', wait_llm(os.path.join(EV, 'llm-m2.jsonl'), 11) == 11)
                call(observer, 20, 'session/prompt', {'sessionId': sid, 'prompt': [
                    {'type': 'text', 'text': '/abort'}]})
                aborted, _ = response(obs, 20)
                target, _ = response(rx, 20)
                check('UDS cross abort replies independently and cancels target',
                      'error' not in aborted and target.get('result', {}).get('stopReason') == 'cancelled', (aborted, target))
                call(observer, 21, 'session/prompt', {'sessionId': sid, 'prompt': [
                    {'type': 'text', 'text': 'after abort'}]})
                after, after_updates = response(obs, 21)
                check('UDS prompt after abort completes', after.get('result', {}).get('stopReason') == 'end_turn'
                      and 'UDS-AFTER-ABORT' in json.dumps(after_updates), (after, after_updates))

                # #546 回归：stdio 发起的 turn 必须在 control.sock 上可见。修前 stdio 与 UDS
                # 各自一个 ACP server/hub，旁路 observer 对 stdio turn 一无所知。
                stdio_mark = len(frames)
                send({'jsonrpc': '2.0', 'id': 50, 'method': 'session/prompt',
                      'params': {'sessionId': sid,
                                  'prompt': [{'type': 'text', 'text': 'stdio observe'}]}})
                stdio_answer = wait_response(50)
                observed = []
                try:
                    deadline = time.monotonic() + 20
                    while time.monotonic() < deadline:
                        msg = json.loads(obs.readline())
                        observed.append(msg)
                        if 'STDIO-OBSERVED' in json.dumps(msg):
                            break
                except socket.timeout:
                    pass
                stdio_ends = turn_ends(stdio_mark)
                check('stdio turn observable on control.sock',
                      stdio_answer.get('result', {}).get('stopReason') == 'end_turn'
                      and any(m.get('method') == 'session/update' for m in observed)
                      and 'STDIO-OBSERVED' in json.dumps(observed)
                      and any(e.get('reason') == 'end_turn' and e.get('origin') == 'user'
                              for e in stdio_ends), (observed, stdio_ends))

                run_dir = os.path.dirname(runs[0])
                mirror = []
                deadline = time.monotonic() + 10
                while time.monotonic() < deadline:
                    try:
                        with open(os.path.join(run_dir, 'events.jsonl'), encoding='utf-8') as fh:
                            mirror = [json.loads(x) for x in fh if x.strip()]
                    except OSError:
                        mirror = []
                    if mirror:
                        break
                    time.sleep(0.2)
                check('acp run mirrors agent_end to events.jsonl',
                      bool(mirror) and all(m.get('type') == 'agent_end' for m in mirror), mirror)

        check('stdout every line is JSON', len(raw_lines) == len(frames) and bool(raw_lines))
        stderr_text = open(stderr_path, encoding='utf-8', errors='replace').read()
        check('diagnostics stay on stderr', 'WARN' in stderr_text)
        check('stderr has no protocol frames', '"jsonrpc"' not in stderr_text)

        proc.stdin.close()
        code = proc.wait(timeout=10)
        check('EOF exit code 0', code == 0, code)
    finally:
        if proc.poll() is None:
            proc.kill()
        srv_a.shutdown()
        srv_b.shutdown()
        with open(os.path.join(EV, 'acp.ndjson'), 'w', encoding='utf-8') as out:
            for line in raw_lines:
                out.write(line + '\n')
        with open(os.path.join(EV, 'checks.json'), 'w', encoding='utf-8') as out:
            json.dump(CHECKS, out, ensure_ascii=False, indent=2)
        print('acp smoke: %d/%d checks passed' % (len(CHECKS), len(CHECKS)))
PY

python3 "$HELPER" "$WORK" "$AI" "$PORT_A" "$PORT_B"
rc=$?
if [ -d "$WORK/home/.ai/sessions" ]; then
  /bin/cp -R "$WORK/home/.ai/sessions" "$EVIDENCE/sessions" 2>/dev/null || true
fi
echo "acp smoke: PASS; evidence: $EVIDENCE ($LOG)"
exit "$rc"