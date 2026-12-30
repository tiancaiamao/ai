#!/usr/bin/env python3
"""W3-3 真机小测：--force 对忽略 TERM 的 pgid leader 发 SIGKILL，并只杀目标组。

用法：HOME=/tmp/... TINYACTOR_HOME=/Users/genius/project/tinyactor-ai6-baseline \
  python3 tests/real_kill_probe.py
"""
import json
import os
import signal
import subprocess
import sys
import tempfile
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
AI = ROOT / "bin" / "ai"
TA_HOME = os.environ.get("TINYACTOR_HOME", "/Users/genius/project/tinyactor-ai6-baseline")

TARGET = """import os, signal, time
signal.signal(signal.SIGTERM, signal.SIG_IGN)
os.setsid()
child = os.fork()
if child == 0:
    open({child_file!r}, 'w').write(str(os.getpid()))
    while True: time.sleep(0.1)
open({pid_file!r}, 'w').write(str(os.getpid()))
while True: time.sleep(0.1)
"""
BYSTANDER = """import os, time
os.setsid()
open({pid_file!r}, 'w').write(str(os.getpid()))
while True: time.sleep(0.1)
"""


def wait_file(path, timeout=3.0):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if path.exists() and path.read_text().strip():
            return int(path.read_text().strip())
        time.sleep(0.02)
    raise RuntimeError(f"timeout waiting for {path}")


def alive(pid):
    # macOS 上 SIGKILL 后的直系子进程会短暂以 Z 状态留存；Z 视为已退出。
    try:
        out = subprocess.run(["ps", "-o", "stat=", "-p", str(pid)],
                             capture_output=True, text=True, timeout=1)
    except subprocess.TimeoutExpired:
        return True
    state = out.stdout.strip()
    if not state:
        return False
    return not state.startswith("Z")


def wait_gone(pids, timeout=1.0):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if not any(alive(pid) for pid in pids):
            return True
        time.sleep(0.02)
    return False


def main():
    with tempfile.TemporaryDirectory(prefix="ai6-w33-kill-") as tmp:
        home = Path(tmp)
        run_id = "run-force"
        run_dir = home / ".ai" / "runs" / run_id
        run_dir.mkdir(parents=True)
        target_pid_file = home / "target.pid"
        child_pid_file = home / "child.pid"
        bystander_pid_file = home / "bystander.pid"

        target = subprocess.Popen(
            [sys.executable, "-c", TARGET.format(pid_file=str(target_pid_file),
                                                 child_file=str(child_pid_file))],
            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        bystander = subprocess.Popen(
            [sys.executable, "-c", BYSTANDER.format(pid_file=str(bystander_pid_file))],
            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        try:
            target_pid = wait_file(target_pid_file)
            child_pid = wait_file(child_pid_file)
            bystander_pid = wait_file(bystander_pid_file)
            assert os.getpgid(target_pid) == target_pid, "target must be its pgid leader"
            assert os.getpgid(child_pid) == target_pid, "child must share target pgid"
            assert os.getpgid(bystander_pid) != target_pid, "bystander must be outside target pgid"

            (run_dir / "run.json").write_text(json.dumps({
                "id": run_id, "pid": target_pid, "socket": "127.0.0.1:1",
                "acpSocket": str(run_dir / "control.sock"), "session": "s",
                "role": "coder", "name": run_id, "createdAt": "t0",
                "status": "running", "finished_at": 0,
            }))
            (run_dir.parent / "registry.json").write_text(json.dumps({run_id: "running"}))

            env = dict(os.environ, HOME=str(home), TINYACTOR_HOME=TA_HOME)
            started = time.monotonic()
            proc = subprocess.run([str(AI), "kill", "--id", run_id, "--force"],
                                  env=env, capture_output=True, text=True, timeout=10)
            elapsed = time.monotonic() - started
            gone = wait_gone([target_pid, child_pid], timeout=1.0)
            bystander_alive = alive(bystander_pid)
            status = json.loads((run_dir / "run.json").read_text()).get("status")

            print(f"exit={proc.returncode} elapsed={elapsed:.3f}s")
            print(f"stdout={proc.stdout.strip()!r} stderr={proc.stderr.strip()!r}")
            print(f"target={target_pid} child={child_pid} gone={gone}")
            print(f"bystander={bystander_pid} alive={bystander_alive} status={status}")
            ok = (proc.returncode == 0 and gone and bystander_alive and
                  status == "killed" and elapsed <= 1.0)
            print("RESULT: PASS" if ok else "RESULT: FAIL")
            return 0 if ok else 1
        finally:
            for pid in (target_pid if "target_pid" in locals() else target.pid,
                        bystander_pid if "bystander_pid" in locals() else bystander.pid):
                try:
                    os.kill(pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
            for proc in (target, bystander):
                try:
                    proc.wait(timeout=1)
                except subprocess.TimeoutExpired:
                    pass


if __name__ == "__main__":
    sys.exit(main())