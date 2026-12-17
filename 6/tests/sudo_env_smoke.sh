#!/bin/bash
# tests/sudo_env_smoke.sh — W9-5（W7-P2-1 下半）真实进程观察：
# 真实 bin/ai serve（独立 HOME + 脚本化 fake LLM）上执行
#   ai send --id <id> "/env set SUDO_PASSWORD 0101001"
# 再 prompt 让 agent 用 sudo 执行无害只读命令，断言 W7-4 secret 注入契约
# （sudo -S -p '' 重写、密码经 stdin、密文不进 argv/watch/trace/WAL/stderr、
#   无密码走 sudo -n 且失败输出静态 hint）。
# 宿主 sudo 需真实 root 口令/TTY，无法做无害观察，故按 T12 用 PATH 前端
# fake sudo shim（受控 fake）：记录自身 argv、PPID(/bin/sh) 的 argv 与 stdin。
# 期望值 oracle 在 tests/vectors/tools/sudo/env-injection-e2e.json。
set -euo pipefail

ROOT=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
LOG_DIR="$ROOT/tests/tmp"
LOG="$LOG_DIR/sudo_env_smoke.log"
mkdir -p "$LOG_DIR"
: > "$LOG"
exec > >(tee "$LOG") 2>&1

AI="$ROOT/bin/ai"
VEC="$ROOT/tests/vectors/tools/sudo/env-injection-e2e.json"
WORK=""
LLM_PID=""
SERVE_PID=""

cleanup() {
  local code=$?
  set +e
  if [ -n "$SERVE_PID" ] && kill -0 "$SERVE_PID" 2>/dev/null; then
    kill -TERM "$SERVE_PID" 2>/dev/null
  fi
  if [ -n "$LLM_PID" ] && kill -0 "$LLM_PID" 2>/dev/null; then
    kill -TERM "$LLM_PID" 2>/dev/null
  fi
  if [ -n "$WORK" ] && [ -d "$WORK" ]; then
    case "$WORK" in
      */ai6-sudo-env-smoke.*)
        if [ "$code" -eq 0 ]; then
          /bin/rm -rf -- "$WORK"
        else
          echo "SUDO-ENV-SMOKE workspace kept: $WORK" >&2
        fi
        ;;
    esac
  fi
  set -e
  return "$code"
}

die() {
  echo "SUDO-ENV-SMOKE-FAIL: $*" >&2
  exit 1
}

assert_contains() {
  if ! grep -Fq -- "$2" "$1"; then
    echo "ASSERT-CONTAINS FAIL $3: want=[$2] got=[$(tr '\n' ' ' < "$1" | cut -c1-800)]" >&2
    exit 1
  fi
  echo "  ok $3"
}

assert_not_contains() {
  if grep -Fq -- "$2" "$1"; then
    echo "ASSERT-NOT-CONTAINS FAIL $3: unexpected=[$2] got=[$(tr '\n' ' ' < "$1" | cut -c1-800)]" >&2
    exit 1
  fi
  echo "  ok absent $3 ($4)"
}

run_cli() {
  local tmo=$1 out=$2 exf=$3; shift 3
  python3 "$HELPER" runcli "$tmo" "$exf" "$out" "$@" >/dev/null
  cat "$exf"
}

main() {
  # W9-6-fix：变异演练开关已退役——核心密文断言与 unset 对照路径不可跳过。
  [ -z "${SUDO_ENV_KNOWN_LEAK_SH:-}" ] || die "SUDO_ENV_KNOWN_LEAK_SH retired; leak assertion is mandatory"
  [ -z "${SUDO_ENV_SKIP_UNSET:-}" ] || die "SUDO_ENV_SKIP_UNSET retired; unset control path is mandatory"
  WORK=$(mktemp -d "${TMPDIR:-/tmp}/ai6-sudo-env-smoke.XXXXXX")
  trap cleanup EXIT INT TERM
  local RUN_ID="sudo-env-$$"
  local HOME_DIR="$WORK/home" CFG="$WORK/config.json" REPO="$WORK/repo"
  local TMUX_TMP="$WORK/tmux" SHIM="$WORK/shim" REC="$WORK/sudo-shim-record.log"
  local IDFILE="$HOME_DIR/.ai/runs/$RUN_ID/id.json"
  local HELPER="$WORK/helper.py" LLM_PORT

  command -v python3 >/dev/null || die "python3 not found"
  command -v git >/dev/null || die "git not found"
  command -v tmux >/dev/null || die "tmux not found"
  [ -f "$VEC" ] || die "vector oracle missing: $VEC"
  [ -x "$AI" ] || die "bin/ai missing; run make build first"

  cat > "$HELPER" <<'PY'
# 独立辅助器：fake LLM / 超时 CLI / shim 记录解析 / 密文清扫。
import json, os, signal, socket, subprocess, sys, time
from http.server import BaseHTTPRequestHandler, HTTPServer

def stop(msg):
    print('SUDO-ENV-SMOKE-FAIL: ' + str(msg), file=sys.stderr)
    sys.exit(1)

def free_port():
    s = socket.socket(); s.bind(('127.0.0.1', 0)); print(s.getsockname()[1]); s.close()

def wait_port(port, timeout):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        try:
            s = socket.create_connection(('127.0.0.1', int(port)), 0.3)
            s.close(); print('port-open:' + str(port)); return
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
            try: os.killpg(proc.pid, signal.SIGTERM)
            except ProcessLookupError: pass
            try: proc.wait(timeout=2)
            except subprocess.TimeoutExpired:
                try: os.killpg(proc.pid, signal.SIGKILL)
                except ProcessLookupError: pass
                proc.wait(timeout=2)
            code = 124
    with open(exit_path, 'w', encoding='utf-8') as out:
        out.write(str(code))
    print('cli-exit:' + str(code))

def id_file(path, key, timeout):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        try:
            with open(path, 'rb') as src:
                raw = src.read()
            text = raw.decode('utf-8').strip()
            if raw.endswith(b'\n') and text and '\n' not in text and not text.startswith('{'):
                meta = os.path.join(os.path.dirname(path), 'run.json')
                value = json.load(open(meta, encoding='utf-8'))[key]
            else:
                value = json.loads(text)[key]
            print(value); return
        except (OSError, ValueError, KeyError, TypeError, UnicodeDecodeError):
            time.sleep(0.05)
    stop('id-file timeout: ' + path)

def pick_wal(sessions_root):
    # 与 tests/daily_smoke.sh 的 pick-wal 同款定位：递归找非空行数最多的
    # messages.jsonl；找不到即 FAIL，不让 sweep 的禁入断言恒真。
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

def parse_entries(rec_path):
    raw = open(rec_path, encoding='utf-8').read()
    out = []
    for chunk in raw.split('---\n'):
        if not chunk.strip():
            continue
        argv_line = ''
        ppid_cmd = ''
        stdin = ''
        for line in chunk.split('\n'):
            if line.startswith('ARGV:'):
                argv_line = line
            elif line.startswith('PPID_CMD<<'):
                ppid_cmd = line[len('PPID_CMD<<'):]
            elif line.startswith('STDIN<<'):
                stdin = chunk.split('STDIN<<', 1)[1].split('>>', 1)[0]
        out.append((argv_line, ppid_cmd, stdin))
    return out

def check_shim(vec_path, rec_path):
    exp = json.load(open(vec_path, encoding='utf-8'))['expect']
    secret = exp['secret']
    entries = parse_entries(rec_path)
    if len(entries) != 2:
        stop('shim entries: got=%d want=2 (pw run + nopw run)' % len(entries))
    a0, ppid0, s0 = entries[0]
    a1, ppid1, s1 = entries[1]
    for tok in exp['password_rewrite_argv']:
        if ('[%s]' % tok) not in a0:
            stop('pw sudo argv missing token %r: %s' % (tok, a0))
    if 'whoami' not in a0:
        stop('pw sudo argv missing command word: %s' % a0)
    if s0 != exp['password_stdin']:
        stop('pw stdin: got=%r want=%r' % (s0, exp['password_stdin']))
    if '[-n]' not in a1 or '-S' in a1:
        stop('nopw sudo argv not sudo -n shape: %s' % a1)
    if s1 != exp['nopassword_stdin']:
        stop('nopw stdin not empty: %r' % s1)
    if secret in a0 or secret in a1:
        stop('LEAK: password appears in sudo argv')
    if secret in ppid0:
        # W9-5-fix 后的观测形态：修复后 pw turn 命令为单条简单命令，/bin/sh -c
        # 会 exec 优化（直接替换为 sudo），ppid0 是 serve 进程命令行（无密文）；
        # 一旦回归（secret 重新进 env 前缀），命令变复合命令、/bin/sh fork 出
        # sudo，ppid0 即 `/bin/sh -c export SUDO_PASSWORD='…'; …`——本检查命中。
        # W9-6-fix：原演练逃生口已删除，命中密文一律 FAIL。
        stop('LEAK: password appears in /bin/sh -c command line (env prefix): %s' % ppid0)
    print('SHIM-OK pw_argv%s pw_stdin=%d bytes nopw_argv%s nopw_stdin=0 '
          'pw_absent_in_argv=yes ppid0=%s' % (a0[5:].strip(), len(s0), a1[5:].strip(), ppid0[:120]))

def sweep(vec_path, paths):
    exp = json.load(open(vec_path, encoding='utf-8'))['expect']
    secret = exp['secret']
    hits = []
    for p in paths:
        if os.path.isfile(p):
            if secret in open(p, encoding='utf-8', errors='replace').read():
                hits.append(p)
        elif os.path.isdir(p):
            for dp, _dn, fn in os.walk(p):
                for f in fn:
                    fp = os.path.join(dp, f)
                    try:
                        data = open(fp, encoding='utf-8', errors='replace').read()
                    except OSError:
                        continue
                    if secret in data:
                        hits.append(fp)
    if hits:
        stop('LEAK: %r found in: %s' % (secret, hits))
    print('SWEEP-OK no leak of %r in %s' % (secret, ','.join(paths)))

argv = sys.argv[1:]
if not argv:
    stop('missing subcommand')
cmd = argv[0]
if cmd == 'free-port': free_port()
elif cmd == 'wait-port': wait_port(argv[1], float(argv[2]))
elif cmd == 'llm': fake_llm(argv[1], argv[2], argv[3])
elif cmd == 'runcli': run_cli(argv[1], argv[2], argv[3], argv[4:])
elif cmd == 'idfile': id_file(argv[1], argv[2], float(argv[3]))
elif cmd == 'pick-wal': pick_wal(argv[1])
elif cmd == 'check-shim': check_shim(argv[1], argv[2])
elif cmd == 'sweep': sweep(argv[1], argv[2:])
else: stop('unknown subcommand: ' + cmd)
PY

  # ---------- 1. fake sudo shim（PATH 前端）+ fake LLM ----------
  echo "STEP 1/6: fake sudo shim + 脚本化 fake LLM"
  mkdir -p "$SHIM"
  cat > "$SHIM/sudo" <<'EOS'
#!/bin/bash
# W9-5 受控 fake：记录 argv / PPID(/bin/sh) argv / stdin 后按脚本应答。
# - -n（无密码重写）→ stdout 打失败标记 + exit 1（ai6 只捕获子进程 stdout）。
# - 其余（-S 密码重写）→ stdout 打成功标记 + exit 0。
rec="${SUDO_SHIM_RECORD:?}"
{
  printf 'ARGV:'
  for a in "$@"; do printf ' [%s]' "$a"; done
  printf '\nPPID_CMD<<%s\n' "$(ps -o command= -p "$PPID" 2>/dev/null | tr '\n' ' ')"
  printf 'STDIN<<'
  cat
  printf '>>\n---\n'
} >> "$rec" 2>/dev/null
for a in "$@"; do
  if [ "$a" = "-n" ]; then
    echo "sudo: a password is required"
    exit 1
  fi
done
echo "FAKE-SUDO-ROOT"
exit 0
EOS
  chmod +x "$SHIM/sudo"
  : > "$REC"

  LLM_PORT=$(python3 "$HELPER" free-port)
  python3 - "$WORK/fake_llm.json" <<'PY'
import json, sys
cfg = {
  'delay_ms': 100,
  'responses': [
    {'calls': [{'id': 'c1', 'name': 'bash', 'arguments': {'command': 'sudo whoami'}}]},
    {'text': 'SUDO-PW-DONE'},
    {'calls': [{'id': 'c2', 'name': 'bash', 'arguments': {'command': 'sudo whoami'}}]},
    {'text': 'SUDO-NOPW-DONE'}
  ]
}
json.dump(cfg, open(sys.argv[1], 'w', encoding='utf-8'), ensure_ascii=False)
PY
  python3 "$HELPER" llm "$LLM_PORT" "$WORK/fake_llm.json" "$WORK/llm_requests.jsonl" \
    > "$WORK/llm.log" 2>&1 &
  LLM_PID=$!
  python3 "$HELPER" wait-port "$LLM_PORT" 10
  echo "  fake LLM up: pid=$LLM_PID port=$LLM_PORT"

  # ---------- 2. 独立 HOME + serve（PATH 前端挂 shim）----------
  echo "STEP 2/6: 独立 HOME/配置/git 仓库 + bin/ai serve"
  mkdir -p "$HOME_DIR/.ai/roles/coder" "$HOME_DIR/.ai/runs" "$TMUX_TMP" "$REPO"
  printf 'version: 1\nname: coder\n' > "$HOME_DIR/.ai/roles/coder/agent.yaml"
  cat > "$CFG" <<JSON
{"model":{"id":"sudo-env-fake","provider":"fake","baseUrl":"http://127.0.0.1:$LLM_PORT/v1","api":"openai-completions","contextWindow":8000,"maxTokens":100}}
JSON
  git init -q "$REPO"
  git -C "$REPO" config user.email smoke@example.invalid
  git -C "$REPO" config user.name smoke
  printf 'placeholder\n' > "$REPO/a.txt"
  git -C "$REPO" add a.txt
  git -C "$REPO" commit -q -m init
  export HOME="$HOME_DIR" AI_CONFIG_PATH="$CFG" TMUX_TMPDIR="$TMUX_TMP"
  export PATH="$SHIM:$PATH"
  export SUDO_SHIM_RECORD="$REC"
  (
    cd "$REPO"
    exec "$AI" serve --role coder --id "$RUN_ID" --id-file "$IDFILE" --name sudo-env
  ) > "$WORK/serve.log" 2>&1 &
  SERVE_PID=$!
  local SPID
  SPID=$(python3 "$HELPER" idfile "$IDFILE" pid 15)
  echo "  serve up: id=$RUN_ID pid=$SPID"

  # ---------- 3/4. 用户指定的观察方式：/env set SUDO_PASSWORD ----------
  echo 'STEP 3/6: ai send --id <id> "/env set SUDO_PASSWORD 0101001"'
  local env_code
  env_code=$(run_cli 30 "$WORK/envset.log" "$WORK/envset.exit" \
    "$AI" send --id "$RUN_ID" "/env set SUDO_PASSWORD 0101001")
  if [ "$env_code" != 0 ]; then
    echo "ENVSET output: $(cat "$WORK/envset.log")" >&2
    die "send /env set exit: got=$env_code want=0"
  fi
  echo "  env set send output: $(tr '\n' ' ' < "$WORK/envset.log" | cut -c1-300)"
    assert_not_contains "$WORK/envset.log" '0101001' 'env set 回显不含密文' 'I7'
  # 命令成功确认：serve 端 /env 日志只记名字不记值（契约 §4.3），且值确实生效由
  # STEP 5 的 sudo -S 重写端到端反证（无密码时会走 sudo -n）。
  assert_contains "$WORK/serve.log" 'env set SUDO_PASSWORD' 'serve /env 日志（只记名字）'

  # ---------- 5. prompt：有密码 sudo（-S 重写 + stdin 注入）----------
  echo "STEP 4/6: prompt 用 sudo 执行 whoami（有密码路径，watch 先订阅）"
  # 不用 --pretty：I-3 起它只吐可读文本（不带 tool 输出），本脚本要观察工具结果里的
  # sudo 失败标记/静态 hint，故走 raw 事件流；--pretty 覆盖见 daily_smoke.sh STEP 7/8。
  python3 "$HELPER" runcli 100 "$WORK/watch-pw.exit" "$WORK/watch-pw.log" \
    "$AI" watch --id-file "$IDFILE" --follow --timeout 80s \
    >/dev/null 2>&1 &
  sleep 1
  if [ -f "$WORK/watch-pw.exit" ]; then
    echo "WATCH-PW output: $(cat "$WORK/watch-pw.log")" >&2
    die "watch-pw exited before prompt: got=$(cat "$WORK/watch-pw.exit") want=alive"
  fi
  local pw_code
  pw_code=$(run_cli 60 "$WORK/send-pw.log" "$WORK/send-pw.exit" \
    "$AI" send --id "$RUN_ID" --wait \
    'Use the bash tool to run exactly: sudo whoami')
  if [ "$pw_code" != 0 ]; then
    echo "SEND-PW output: $(cat "$WORK/send-pw.log")" >&2
    die "send --wait (pw) exit: got=$pw_code want=0"
  fi
  assert_contains "$WORK/send-pw.log" 'SUDO-PW-DONE' 'pw turn 完成'
  assert_not_contains "$WORK/send-pw.log" '0101001' 'pw send --wait 输出无密文' 'send-pw.log'
  # watch --follow 在 TurnEnd 后退出（exit 0），等它收尾再断言本 turn 事件流。
  for _i in $(seq 1 200); do
    [ -f "$WORK/watch-pw.exit" ] && break
    sleep 0.3
  done
  [ -f "$WORK/watch-pw.exit" ] || die "watch-pw did not finish after TurnEnd"
  [ "$(cat "$WORK/watch-pw.exit")" = 0 ] || die "watch-pw exit: got=$(cat "$WORK/watch-pw.exit") want=0"
  assert_contains "$WORK/watch-pw.log" '"type":"ToolStart"' 'watch-pw ToolStart'
  assert_contains "$WORK/watch-pw.log" '"name":"bash"' 'watch-pw bash tool'
  assert_contains "$WORK/watch-pw.log" 'FAKE-SUDO-ROOT' 'watch-pw ToolEnd 有密码路径输出'
  assert_contains "$WORK/watch-pw.log" '"type":"TurnEnd"' 'watch-pw TurnEnd'
  assert_not_contains "$WORK/watch-pw.log" '0101001' 'watch-pw 事件流无密文' 'watch-pw.log'

  # ---------- 6. /env unset 对照：无密码走 sudo -n + 静态 hint ----------
  echo 'STEP 5/6: /env unset SUDO_PASSWORD'
  local unset_code
  unset_code=$(run_cli 30 "$WORK/envunset.log" "$WORK/envunset.exit" \
    "$AI" send --id "$RUN_ID" "/env unset SUDO_PASSWORD")
  if [ "$unset_code" != 0 ]; then
    echo "ENVUNSET output: $(cat "$WORK/envunset.log")" >&2
    die "send /env unset exit: got=$unset_code want=0"
  fi
  assert_not_contains "$WORK/envunset.log" '0101001' 'env unset 回显无密文' 'I7'
    echo 'STEP 6/6: 无密码 sudo 对照（watch 从上一 turn 结束的 seq 接续订阅）'
  # legacy ctl watch 在 TurnEnd 后退出；第二个 turn 用 --session <last_seq+1> 接续，
  # 避免重放历史时把第一个 turn 的 TurnEnd 误当成完成信号。
  local last_seq nopw_from
  last_seq=$(python3 - "$WORK/watch-pw.log" <<'PY'
import re, sys
seqs = [int(m) for m in re.findall(r'"seq":(\d+)', open(sys.argv[1], encoding='utf-8').read())]
print(max(seqs) if seqs else 0)
PY
)
  nopw_from=$((last_seq + 1))
  # W15-fix4：watch 与 send 的顺序对调。原顺序（watch 先订阅、--session 接续）
  # 依赖 legacy ctl 的 fromSeq 过滤；ACP 路由的 session/load 是全量回放，
  # pw turn 的 TurnEnd 会被 watch 立即当成完成信号（exit 0，want=alive 炸）。
  # 对调后 watch 在 nopw turn 收口后连接做 replay 断言：两种路由语义一致
  # （legacy --session 过滤保留，回放含 nopw turn 同样成立），事件流断言逐字不变。
  local nopw_code
  nopw_code=$(run_cli 60 "$WORK/send-nopw.log" "$WORK/send-nopw.exit" \
    "$AI" send --id "$RUN_ID" --wait \
    'Use the bash tool to run exactly: sudo whoami')
  if [ "$nopw_code" != 0 ]; then
    echo "SEND-NOPW output: $(cat "$WORK/send-nopw.log")" >&2
    die "send --wait (nopw) exit: got=$nopw_code want=0"
  fi
  assert_contains "$WORK/send-nopw.log" 'SUDO-NOPW-DONE' 'nopw turn 完成'
  python3 "$HELPER" runcli 100 "$WORK/watch-nopw.exit" "$WORK/watch-nopw.log" \
    "$AI" watch --id-file "$IDFILE" --follow --timeout 80s \
    --session "$nopw_from" \
    >/dev/null 2>&1 &
  for _i in $(seq 1 200); do
    [ -f "$WORK/watch-nopw.exit" ] && break
    sleep 0.3
  done
  [ -f "$WORK/watch-nopw.exit" ] || die "watch-nopw did not finish after TurnEnd"
  [ "$(cat "$WORK/watch-nopw.exit")" = 0 ] || die "watch-nopw exit: got=$(cat "$WORK/watch-nopw.exit") want=0"


  # ---------- watch 事件流断言（无密码 turn：失败标记 + 静态 hint）----------
  echo "CHECK: watch 事件流（无密码 turn）"
  assert_contains "$WORK/watch-nopw.log" 'sudo: a password is required' 'watch-nopw 失败标记'
  assert_contains "$WORK/watch-nopw.log" '💡 Tip: Ask the human operator to run `/env set SUDO_PASSWORD <password>`' 'watch-nopw 静态 hint（不含密文）'
  assert_contains "$WORK/watch-nopw.log" 'SUDO-NOPW-DONE' 'watch-nopw 最终文本'
  assert_not_contains "$WORK/watch-nopw.log" '0101001' 'watch-nopw 事件流无密文' 'watch-nopw.log'

  # oracle 把 trace 文件环 / messages WAL 列为禁入信道：sweep 对缺失路径静默
  # 跳过，故先钉死两者存在且非空，否则 SWEEP-OK 是恒真的。
  echo "CHECK: 禁入信道存在且非空（trace-*.bin / messages WAL）"
  local TRACE_DIR TRACE_PATH WAL_PATH
  TRACE_DIR="$HOME_DIR/.ai/runs/$RUN_ID"
  TRACE_PATH=$(python3 - "$TRACE_DIR" <<'PICK'
import glob, sys
files = sorted(glob.glob(sys.argv[1] + '/trace-*.bin'))
print(files[0] if files else '')
PICK
)
  WAL_PATH=$(python3 "$HELPER" pick-wal "$HOME_DIR/.ai/sessions")
  [ -n "$TRACE_PATH" ] && [ -s "$TRACE_PATH" ] || die "禁入信道断言失效: trace-*.bin 不存在或为空: $TRACE_DIR"
  [ -s "$WAL_PATH" ] || die "禁入信道断言失效: messages WAL 不存在或为空: $WAL_PATH"
  echo "  ok 禁入信道存在: trace=$TRACE_PATH wal=$WAL_PATH"

  # ---------- 密文多点清扫（shim 记录是唯一允许信道，且仅 STDIN 段）----------
  echo "CHECK: 密文多点清扫（watch/serve stderr/LLM 请求日志/整个独立 HOME）"
  python3 "$HELPER" sweep "$VEC" "$WORK/watch-pw.log" "$WORK/watch-nopw.log" \
    "$WORK/serve.log" "$WORK/llm_requests.jsonl" "$WORK/send-pw.log" \
    "$WORK/send-nopw.log" "$HOME_DIR"

  # ---------- shim 记录核验（argv 形状 / stdin / 密文不在 argv）----------
  echo "CHECK: fake sudo shim 记录（argv/stdin/PPID 命令行）"
  python3 "$HELPER" check-shim "$VEC" "$REC"

  # ---------- 收尾 ----------
  local kill_code
  kill_code=$(run_cli 20 "$WORK/kill.log" "$WORK/kill.exit" "$AI" kill --id "$RUN_ID")
  [ "$kill_code" = 0 ] || die "kill exit: got=$kill_code want=0"
  echo "sudo-env-smoke: PASS"
}

main "$@"