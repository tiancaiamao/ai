#!/usr/bin/env python3
# #558：同一进程的 stdio / Unix ACP 使用真实 worker 与离线模型。
import json
import os
from pathlib import Path
import select
import shlex
import socket
import subprocess
import sys
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Peer:
    def __init__(self, fd, send):
        self.fd, self.send = fd, send
        self.buf = b""
        self.frames = []

    def call(self, rid, method, params):
        self.send((json.dumps(dict(jsonrpc="2.0", id=rid, method=method, params=params)) + "\n").encode())

    def prompt(self, rid, sid, text):
        self.call(rid, "session/prompt", dict(sessionId=sid, prompt=[dict(type="text", text=text)]))

    def until(self, accept, seconds=12):
        deadline = time.monotonic() + seconds
        while True:
            while b"\n" not in self.buf:
                if not select.select([self.fd], [], [], max(0, deadline - time.monotonic()))[0]:
                    raise AssertionError(f"missing frame; received {self.frames[-12:]}")
                chunk = os.read(self.fd, 65536)
                assert chunk, self.frames
                self.buf += chunk
            line, self.buf = self.buf.split(b"\n", 1)
            frame = json.loads(line)
            self.frames.append(frame)
            if accept(frame):
                return frame
            assert time.monotonic() < deadline, self.frames[-12:]

    def result(self, rid):
        return self.until(lambda f: f.get("id") == rid)["result"]


def update(frame):
    return frame.get("params", {}).get("update", {})


def wake(frame):
    return update(frame).get("sessionUpdate") == "_task_wake_end"


def run(work, ai, fail_wake=False):
    calls = []
    release_response = threading.Event()
    wake_started = threading.Event()
    follow_started = threading.Event()
    release_follow = threading.Event()
    pending = "launch detached task"
    follow = "prompt during wake"
    deadline = "run with a hard deadline"
    marker = work / "invocations"
    release = work / "release"

    class Model(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_POST(self):
            body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            calls.append(body)
            last = body["messages"][-1]
            text = str(last.get("content"))
            if last["role"] == "user" and text == pending:
                source = f"printf x >> {shlex.quote(str(marker))}; while [ ! -f {shlex.quote(str(release))} ]; do sleep 0.05; done; printf resolved"
                delta = dict(tool_calls=[dict(index=0, id="shell-1", type="function", function=dict(
                    name="bash", arguments=json.dumps(dict(command=source, timeout=600))))])
                finish = "tool_calls"
            elif last["role"] == "user" and text == deadline:
                delta = dict(tool_calls=[dict(index=0, id="deadline-1", type="function", function=dict(
                    name="bash", arguments=json.dumps(dict(command="printf before-deadline; exec sleep 20", timeout=2))))])
                finish = "tool_calls"
            elif last["role"] == "tool":
                delta, finish = dict(content="tool result accepted"), "stop"
            elif last["role"] == "user" and any(m.get("content") == follow for m in body["messages"]):
                follow_started.set()
                release_follow.wait(10)
                delta, finish = dict(content="follow-up answered"), "stop"
            else:
                wake_started.set()
                release_response.wait(10)
                if fail_wake:
                    response = b'{"error":{"message":"injected wake failure"}}'
                    self.send_response(403)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(response)))
                    self.end_headers()
                    self.wfile.write(response)
                    return
                delta, finish = dict(content="completion accepted"), "stop"
            response = ('data: ' + json.dumps(dict(choices=[dict(delta=delta, finish_reason=finish)]))
                        + '\n\ndata: [DONE]\n\n').encode()
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.send_header("Content-Length", str(len(response)))
            self.end_headers()
            self.wfile.write(response)

    with ThreadingHTTPServer(("127.0.0.1", 0), Model) as model:
        threading.Thread(target=model.serve_forever, daemon=True).start()
        try:
            exercise(work, ai, model.server_port, calls, release_response,
                     wake_started, follow_started, release_follow, pending, follow, deadline, marker, release,
                     fail_wake)
        finally:
            release_response.set()
            model.shutdown()


def exercise(work, ai, port, calls, release_response, wake_started, follow_started, release_follow, pending, follow, deadline, marker, release, fail_wake):
    home = work / "home"
    config = home / ".ai" / "config.json"
    config.parent.mkdir(parents=True)
    config.write_text(json.dumps(dict(model=dict(id="m", provider="fake", baseUrl=f"http://127.0.0.1:{port}/v1",
                                                api="openai-completions", contextWindow=8000, maxTokens=100))))
    env = dict(os.environ, HOME=str(home), AI_CONFIG_PATH=str(config), AI6_TASK_TEST_FOREGROUND_MS="100")
    env.pop("AI_API_KEY", None)
    negotiated = {"_meta": {"turn_correlation": True}}
    with (work / "stderr").open("w+b") as err, subprocess.Popen(
            [ai, "acp"], cwd=work, env=env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=err) as proc:
        def send_stdio(data):
            proc.stdin.write(data)
            proc.stdin.flush()

        stdio = Peer(proc.stdout.fileno(), send_stdio)
        try:
            stdio.call(1, "initialize", negotiated)
            stdio.result(1)
            stdio.call(2, "session/new", {})
            sid = stdio.result(2)["sessionId"]
            info, = (home / ".ai" / "runs").glob("*/run.json")
            addr = json.loads(info.read_text())["acpSocket"]
            with socket.socket(socket.AF_UNIX) as sock, socket.socket(socket.AF_UNIX) as legacy:
                sock.connect(addr)
                legacy.connect(addr)
                unix = Peer(sock.fileno(), sock.sendall)
                plain = Peer(legacy.fileno(), legacy.sendall)
                unix.call(1, "initialize", negotiated)
                unix.result(1)
                plain.call(1, "initialize", {})
                plain.result(1)
                stdio.prompt(3, sid, pending)
                assert stdio.result(3)["stopReason"] == "end_turn"
                assert "NOT KILLED" in json.dumps(stdio.frames), stdio.frames[-12:]
                bash = next(spec["function"] for spec in calls[0]["tools"] if spec["function"]["name"] == "bash")
                schema = bash["parameters"]["properties"]["timeout"]["description"]
                assert "default and maximum 14400" in schema, schema
                assert marker.read_text() == "x"
                task, = (home / ".ai" / "sessions").glob(f"*/{sid}/tasks/*/route.json")
                unix.call(8, "session/load", dict(sessionId=sid, cwd=str(work)))
                unix.result(8)
                release.touch()
                assert wake_started.wait(8), "no idle model turn after detached completion"
                receipt = task.with_name("receipt.json")
                if not fail_wake:
                    unix.prompt(2, sid, follow)
                    unix.until(lambda f: update(f).get("sessionUpdate") == "user_message_chunk")
                    stdio.call(None, "session/cancel", {"sessionId": sid})
                assert len(calls) == 3, "overlapping model requests"
                release_response.set()
                a = stdio.until(wake)
                b = unix.until(wake)
                assert a == b and a["params"]["sessionId"] == sid, (a, b)
                meta = update(a)["_meta"]
                assert meta["origin"] == "task_wake" and meta["turn_id"], meta
                assert meta["success"] == (not fail_wake), meta
                assert receipt.exists() == (not fail_wake), receipt
                if fail_wake:
                    time.sleep(1)  # Several inbox polls must not start another model turn.
                    assert len(calls) == 3 and not receipt.exists(), calls
                    unix.prompt(2, sid, follow)
                assert follow_started.wait(8), "no follow-up model request"
                completions = [m["content"] for m in calls[-1]["messages"]
                               if "<agent:task_completions/>" in str(m.get("content"))]
                if fail_wake:
                    assert len(completions) == 1, completions
                    assert task.parent.name + ":terminal: exited (exit 0)" in completions[0], completions
                else:
                    assert not completions, completions
                plain.call(None, "session/cancel", {"sessionId": sid})
                plain.call(9, "initialize", {})
                plain.result(9)  # Same-connection barrier: the cancel reached the server.
                release_follow.set()
                assert unix.result(2)["stopReason"] == "end_turn"
                assert "follow-up answered" in json.dumps(unix.frames), unix.frames[-12:]
                plain.call(7, "initialize", {})
                plain.result(7)
                assert not any(wake(f) for f in plain.frames), plain.frames
                assert marker.read_text() == "x" and len(calls) == 4, calls
                assert json.loads(receipt.read_text())["event_id"] == task.parent.name + ":terminal"
                print("task wake smoke:", "failed wake retried by user prompt" if fail_wake else
                      "stdio/Unix shared owner and legacy filtering", "— one execution and one receipt")
                if not fail_wake:
                    unix.prompt(3, sid, deadline)
                    assert unix.result(3)["stopReason"] == "end_turn"
                    tool_result = str(calls[-1]["messages"][-1]["content"])
                    assert "timed_out" in tool_result and "NOT KILLED" not in tool_result, tool_result
                    expired, = (p for p in task.parent.parent.iterdir() if p.is_dir() and p != task.parent)
                    assert json.loads((expired / "route.json").read_text())["route"] == "foreground"
                    assert json.loads((expired / "result.json").read_text())["status"] == "timed_out"
                    print("task wake smoke: explicit short deadline ended in the foreground")
        except BaseException:
            err.seek(0)
            print(err.read().decode(errors="replace"), file=sys.stderr)
            raise
        finally:
            release.touch()
            release_response.set()
            release_follow.set()
            proc.stdin.close()
            try:
                proc.wait(timeout=8)
            except subprocess.TimeoutExpired:
                proc.terminate()
                proc.wait(timeout=5)


if __name__ == "__main__":
    for fail_wake in (False, True):
        with tempfile.TemporaryDirectory(prefix="ai6-wake-", dir="/tmp") as tmp:
            run(Path(tmp), *sys.argv[1:], fail_wake=fail_wake)