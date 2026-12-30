#!/usr/bin/env python3
# 离线 ACP 集成：中断 task_wait 不得中断已交接的真实后台命令。
import json
import os
from pathlib import Path
import shlex
import subprocess
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from task_wake_smoke import Peer, update


def run(work, mode, ai):
    home = work / 'home'
    config = home / '.ai/config.json'
    config.parent.mkdir(parents=True)
    marker, release = work / 'invocations', work / 'release'
    calls = []
    task_id = [None]

    class Model(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_POST(self):
            body = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
            calls.append(body)
            last = body['messages'][-1]
            text = last.get('content')
            if last['role'] == 'user' and text == 'launch':
                command = (f'printf x >> {shlex.quote(str(marker))}; printf started; '
                           f'while [ ! -f {shlex.quote(str(release))} ]; do sleep 0.05; done; printf finished')
                name, args, ident = 'bash', dict(command=command, timeout=600), 'launch-1'
            elif last['role'] == 'user' and text in ('wait', 'observe'):
                name = 'task_wait'
                args = dict(ids=[task_id[0]], timeout=30 if text == 'wait' else 0)
                ident = 'wait-1' if text == 'wait' else 'observe-1'
            else:
                name = None
            if name:
                delta = dict(tool_calls=[dict(index=0, id=ident, type='function', function=dict(
                    name=name, arguments=json.dumps(args)))])
                finish = 'tool_calls'
            else:
                delta, finish = dict(content='accepted'), 'stop'
            raw = ('data: ' + json.dumps(dict(choices=[dict(delta=delta, finish_reason=finish)])) +
                   '\n\ndata: [DONE]\n\n').encode()
            self.send_response(200)
            self.send_header('Content-Type', 'text/event-stream')
            self.send_header('Content-Length', str(len(raw)))
            self.end_headers()
            self.wfile.write(raw)

    with ThreadingHTTPServer(('127.0.0.1', 0), Model) as model:
        threading.Thread(target=model.serve_forever, daemon=True).start()
        config.write_text(json.dumps(dict(model=dict(id='m', provider='fake',
            baseUrl=f'http://127.0.0.1:{model.server_port}/v1', api='openai-completions',
            contextWindow=8000, maxTokens=100))))
        env = dict(os.environ, HOME=str(home), AI_CONFIG_PATH=str(config), AI6_TASK_TEST_FOREGROUND_MS='100')
        env.pop('AI_API_KEY', None)
        with (work / 'stderr').open('w+b') as err, subprocess.Popen(
                [ai, 'acp'], cwd=work, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=err) as proc:
            def send(data):
                proc.stdin.write(data)
                proc.stdin.flush()
            peer = Peer(proc.stdout.fileno(), send)
            try:
                peer.call(1, 'initialize', {'_meta': {'turn_correlation': True}})
                peer.result(1)
                peer.call(2, 'session/new', {})
                sid = peer.result(2)['sessionId']
                peer.prompt(3, sid, 'launch')
                assert peer.result(3)['stopReason'] == 'end_turn'
                assert 'NOT KILLED' in json.dumps(peer.frames), peer.frames[-10:]
                route, = (home / '.ai/sessions').glob(f'*/{sid}/tasks/*/route.json')
                task_id[0] = route.parent.name
                assert json.loads(route.read_text())['route'] == 'handed_off'
                assert marker.read_text() == 'x'
                peer.prompt(4, sid, 'wait')
                peer.until(lambda f: update(f).get('sessionUpdate') == 'tool_call' and
                           update(f).get('toolCallId') == 'wait-1')
                # 等待尚未返回的证据：长 timeout、任务仍在运行，且没有工具结束事件。
                time.sleep(0.3)
                assert not route.with_name('result.json').exists()
                assert not any(update(f).get('toolCallId') == 'wait-1' and
                               update(f).get('sessionUpdate') == 'tool_call_update' for f in peer.frames)
                if mode == 'cancel':
                    peer.call(None, 'session/cancel', {'sessionId': sid})
                else:
                    peer.call(5, 'session/prompt', {'sessionId': sid, 'streamingBehavior': 'steer',
                        'prompt': [{'type': 'text', 'text': 'replacement'}]})
                assert peer.result(4)['stopReason'] == 'cancelled'
                if mode == 'steer':
                    assert peer.result(5)['stopReason'] == 'end_turn'
                assert not route.with_name('result.json').exists()
                assert not route.with_name('cancel').exists()
                assert marker.read_text() == 'x'
                peer.prompt(6, sid, 'observe')
                assert peer.result(6)['stopReason'] == 'end_turn'
                snapshots = [str(m.get('content')) for c in calls for m in c['messages']
                             if m.get('role') == 'tool' and m.get('tool_call_id') == 'observe-1']
                assert snapshots and task_id[0] + ' running' in snapshots[-1] and 'started' in snapshots[-1], snapshots
                assert marker.read_text() == 'x'
                release.touch()
                deadline = time.monotonic() + 10
                while not route.with_name('result.json').exists() and time.monotonic() < deadline:
                    time.sleep(0.05)
                result = json.loads(route.with_name('result.json').read_text())
                assert result['status'] == 'exited' and result['exit_code'] == 0, result
                assert 'finished' in route.with_name('output.log').read_text()
                assert marker.read_text() == 'x'
                assert len(list(route.parent.parent.glob('*/route.json'))) == 1
                print(f'{mode}: active wait cancelled; task observable and exited once')
            except BaseException:
                err.seek(0)
                print(err.read().decode(errors='replace'))
                raise
            finally:
                release.touch()
                proc.stdin.close()
                try:
                    proc.wait(timeout=8)
                except subprocess.TimeoutExpired:
                    proc.terminate()
                    proc.wait(timeout=5)
                model.shutdown()


if __name__ == '__main__':
    ai = str(Path(__file__).resolve().parents[1] / 'bin/ai')
    for mode in ('cancel', 'steer'):
        with tempfile.TemporaryDirectory(prefix='ai6-wait-interrupt-', dir=os.environ.get('TMPDIR', '/tmp')) as tmp:
            run(Path(tmp), mode, ai)