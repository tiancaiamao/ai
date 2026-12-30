#!/usr/bin/env python3
# tests/e2e/acp_driver.py — 真模型 ACP stdio 驱动（W4-6 真向量）。
#
# 只做进程/协议 I/O：spawn `bin/ai acp` → JSON-RPC 帧 → 带接收时间戳的帧列表。
# 进程级注入只通过环境变量（AI6_MAX_TURNS / AI_CONFIG_PATH / TA_ACTOR_HEAP），不碰 ACP wire。

import json
import os
import pathlib
import select
import shlex
import subprocess
import tempfile
import threading
import time

REPO = pathlib.Path(__file__).resolve().parents[2]
BIN = os.environ.get("E2E_AI_BIN") or str(REPO / "bin" / "ai")
HOME = pathlib.Path.home()


class AcpProc:
    def __init__(self, model, max_turns=None, heap="134217728"):
        # ai acp 没有 --model：用临时 config.json 指定模型，auth/models 仍读真实 HOME。
        src = HOME / ".ai" / "config.json"
        cfg = json.loads(src.read_text(encoding="utf-8")) if src.exists() else {}
        provider, _, model_id = str(model).partition("/")
        if not model_id:
            provider, model_id = "opencode", str(model)
        cfg["model"] = {"id": model_id, "provider": provider}
        fd, config_path = tempfile.mkstemp(prefix="ai6-w4-acp-config-", suffix=".json")
        os.close(fd)
        pathlib.Path(config_path).write_text(json.dumps(cfg, ensure_ascii=False), encoding="utf-8")
        self.config_path = config_path

        env = os.environ.copy()
        env["HOME"] = str(HOME)
        env["AI_CONFIG_PATH"] = config_path
        env["TA_ACTOR_HEAP"] = heap
        if max_turns is not None:
            env["AI6_MAX_TURNS"] = str(max_turns)
        self.env_for_report = {k: env.get(k, "") for k in
                               ("HOME", "AI_CONFIG_PATH", "AI6_MAX_TURNS", "TA_ACTOR_HEAP")}
        self.cmd = [BIN, "acp"]

        # bufsize=0 + 二进制流：select(fd) 与 readline 共用同一 fd 时，
        # 缓冲 I/O 会把多行先读进用户态缓冲，导致 select 漏掉后续帧（W4-6 G4.5 实测）。
        self.p = subprocess.Popen(self.cmd, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                  stderr=subprocess.PIPE, text=False, bufsize=0, env=env,
                                  cwd=str(REPO))
        self.frames = []       # {t, obj, raw}
        self.parse_errors = []
        self.stderr_lines = []
        self.next_id = 1
        self._stderr_thread = threading.Thread(target=self._drain_stderr, daemon=True)
        self._stderr_thread.start()

    def _drain_stderr(self):
        for line in self.p.stderr:
            self.stderr_lines.append(line.decode("utf-8", "replace").rstrip("\n"))

    def _write(self, msg):
        self.p.stdin.write((json.dumps(msg, separators=(",", ":")) + "\n").encode("utf-8"))
        self.p.stdin.flush()

    def notify(self, method, params=None):
        msg = {"jsonrpc": "2.0", "method": method, "params": params or {}}
        self._write(msg)
        return msg

    def request(self, method, params=None, timeout=30, on_frame=None):
        rid = self.next_id
        self.next_id += 1
        self._write({"jsonrpc": "2.0", "id": rid, "method": method, "params": params or {}})
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            frame = self._read_frame(deadline)
            if frame is None:
                continue
            if on_frame is not None:
                on_frame(frame)
            obj = frame["obj"]
            if obj.get("id") == rid and ("result" in obj or "error" in obj):
                return frame
        raise TimeoutError(f"ACP {method} 等待响应超过 {timeout}s")

    def _read_frame(self, deadline):
        left = deadline - time.monotonic()
        if left <= 0:
            return None
        ready, _, _ = select.select([self.p.stdout], [], [], left)
        if not ready:
            return None
        raw_bytes = self.p.stdout.readline()
        if raw_bytes == b"":
            return None
        raw = raw_bytes.decode("utf-8", "replace")
        t = time.time()
        try:
            obj = json.loads(raw)
        except Exception as exc:
            self.parse_errors.append(f"{exc}: {raw[:100]}")
            return None
        frame = {"t": t, "obj": obj, "raw": raw.rstrip("\n")}
        self.frames.append(frame)
        return frame

    def close(self):
        try:
            self.p.stdin.close()
        except OSError:
            pass
        try:
            self.p.wait(timeout=10)
        except subprocess.TimeoutExpired:
            self.p.terminate()
            try:
                self.p.wait(timeout=5)
            except subprocess.TimeoutExpired:
                self.p.kill()
                self.p.wait(timeout=5)
        self._stderr_thread.join(timeout=2)
        pathlib.Path(self.config_path).unlink(missing_ok=True)
        return self.p.returncode


def update_kind(frame):
    obj = frame["obj"]
    if obj.get("method") != "session/update":
        return ""
    params = obj.get("params") or {}
    update = params.get("update") or {}
    return str(update.get("sessionUpdate", ""))


def update_data(frame):
    return ((frame["obj"].get("params") or {}).get("update") or {})


def is_response(frame, rid=None):
    obj = frame["obj"]
    if "id" not in obj or not ("result" in obj or "error" in obj):
        return False
    return rid is None or obj.get("id") == rid