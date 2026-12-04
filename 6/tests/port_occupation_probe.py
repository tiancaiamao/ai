#!/usr/bin/env python3
"""E1 真端口占用探针：占满 reserve_port 区间，断言 serve 失败诊断只走 fd 2。

用法：HOME=/Users/genius python3 tests/port_occupation_probe.py
只占用端口，不创建/删除 run 或 session；异常时 finally 释放所有 socket。
"""
import os
import socket
import subprocess
import sys
import tempfile
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
AI = ROOT / "bin" / "ai"
MODEL = os.environ.get("AI6_REAL_MODEL", "opencode/hy4-flash-free")
PORT_START, PORT_END = 36000, 46000  # src/transport.ta:46-47
EXPECTED = PORT_END - PORT_START


def main():
    if not AI.is_file():
        raise SystemExit("PORT-PROBE-FAIL: bin/ai missing; run make build first")
    held = {}
    try:
        # 有限重试： probes 自身的 bind 可能输给临时空位/外部进程，必须占满才有判定资格。
        for attempt in range(3):
            for port in range(PORT_START, PORT_END):
                if port in held:
                    continue
                sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
                try:
                    sock.bind(("127.0.0.1", port))
                    sock.listen(1)
                except OSError:
                    sock.close()
                else:
                    held[port] = sock
            if len(held) == EXPECTED:
                break
            time.sleep(0.2)

        # 占满断言：失败时明确是探针抢跑/外部占用，不是产品行为。
        if len(held) != EXPECTED:
            missing = [p for p in range(PORT_START, PORT_END) if p not in held]
            raise SystemExit(
                "PORT-PROBE-INCONCLUSIVE: 探针抢跑或外部进程占用，占满 %d/%d，缺口前 5 个=%s；"
                "不能据此判定产品是否拒绝" % (len(held), EXPECTED, missing[:5]))

        with tempfile.TemporaryDirectory(prefix="ai6-port-probe.") as work:
            id_file = Path(work) / "run.id"
            proc = subprocess.run(
                [str(AI), "serve", "--model", MODEL,
                 "--id", "b1-port-%d" % int(time.time()), "--id-file", str(id_file)],
                stdin=subprocess.DEVNULL, capture_output=True, text=True,
                timeout=120, env=os.environ.copy())
        bad = []
        if proc.returncode != 2:
            bad.append("exit=%d want 2" % proc.returncode)
        if proc.stdout.strip():
            bad.append("stdout=%r want empty" % proc.stdout[:200])
        if "listen failed:" not in proc.stderr:
            bad.append("stderr=%r want 'listen failed:'" % proc.stderr[:300])
        if id_file.exists():
            bad.append("id-file written on listen failure")
        if bad:
            raise SystemExit("PORT-PROBE-FAIL: 产品真没拒绝（探针已占满 %d 个端口）: %s"
                             % (EXPECTED, "; ".join(bad)))
        # 只打印 stderr 尾部，避免 legacy hint 淹没关键文案。
        detail = proc.stderr.strip()[-160:]
        print("PORT-PROBE PASS: exit=2 stdout empty stderr-tail=" + repr(detail) + " id-file absent")
    finally:
        for sock in held.values():
            sock.close()


if __name__ == "__main__":
    main()