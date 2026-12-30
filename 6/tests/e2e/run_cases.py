#!/usr/bin/env python3
# tests/e2e/run_cases.py — L3 真模型端到端 case 跑器。
#
# 每个 case 独立 serve（tmux 后台）→ send --wait 逐 prompt → 收集 NDJSON 事件流
# → oracle 判定 → 报告。oracle 分两层：
#   1. case 级断言（answer.must_contain / must_not_contain / verify_files /
#      tool_error_allowlist / max_tool_calls）——从「任务结果正确性」出发；
#   2. 跨 case 通用不变量（对所有 case 强制）：
#      - 事件流可解析、每 prompt 恰一个 TurnEnd(reason=done)
#      - 工具错误（ok:false）必须被 case 显式预期——防内部错误字符串静默裸露
#      - 运行窗口内新建的 session 目录必须有非空、UTF-8 可解码的 messages.jsonl
#        ——防「空 session 目录」类回归
#      - 结束后 registry 无本 run 的 running 残留
# 用法：python3 tests/e2e/run_cases.py [--model m] <case.json>...
# 退出码：0=全部通过，非 0=有失败（报告在 tests/e2e/reports/<ts>/）。

import json
import os
import pathlib
import re
import shlex
import shutil
import subprocess
import sys
import time
import urllib.request

from acp_driver import AcpProc, is_response, update_data, update_kind

REPO = pathlib.Path(__file__).resolve().parents[2]
HOME = pathlib.Path.home()
AI6 = HOME / ".ai"
def e2e_binary(env):
    return env.get('E2E_AI_BIN') or str(REPO / 'bin' / 'ai')


BIN = e2e_binary(os.environ)


def sh(cmd, timeout=60):
    # 只跑一条命令；tmux/serve/kill 全部经显式名字，禁止 kill-server 类操作
    return subprocess.run(cmd, shell=True, capture_output=True, text=True,
                          cwd=str(REPO), timeout=timeout)


# W9-2 G9.2：E2E_BASE_URL / E2E_MODEL / E2E_ALLOW_UNREACHABLE 预检契约。
# 取值口径：真值 = 1/true/yes/on（大小写不敏感）；未设/空/其他一律为假。
def env_flag(name):
    return os.environ.get(name, "").strip().lower() in ("1", "true", "yes", "on")


def endpoint_reachable(url, timeout_s=3.0):
    # 原版 pkg/e2e/scenarios_test.go reachable()：HTTP GET 短超时，任何异常=不可达。
    try:
        with urllib.request.urlopen(url, timeout=timeout_s) as resp:
            resp.read(1)
        return True
    except Exception:
        return False


class CaseResult:
    def __init__(self, case_id):
        self.id = case_id
        self.checks = []  # (name, ok, detail)

    def add(self, name, ok, detail=""):
        self.checks.append((name, bool(ok), str(detail)))
        return 0 if ok else 1

    def warn(self, name, detail=""):
        self.checks.append((name, True, f"WARN {detail}"))
        return 0

    @property
    def failures(self):
        return sum(0 if ok else 1 for _, ok, _ in self.checks)

    @property
    def passed(self):
        return self.failures == 0


def wait_for(path, timeout_s, what):
    left = time.monotonic() + timeout_s
    while time.monotonic() < left:
        if path.exists():
            return True
        time.sleep(0.3)
    return False


def sess_dirs_snapshot():
    root = AI6 / "sessions"
    return {p.relative_to(root) for p in root.glob('--*--/*') if p.is_dir()} if root.exists() else set()


def parse_events(lines):
    """解析 send --wait 的 NDJSON 行。返回 (events, parse_errors)。"""
    events, errors = [], []
    for ln in lines:
        ln = ln.strip()
        if not ln:
            continue
        try:
            events.append(json.loads(ln))
        except Exception as e:
            errors.append(f"{e}: {ln[:80]}")
    return events, errors


def usage_events(events):
    """D19/W3-4b：usage_update 的 stdout 行只认 ContextUsage{used,size}。"""
    found = []
    for ev in events:
        e = ev.get("params", {}).get("event", {})
        if e.get("type") in ("TokenUsage", "ContextUsage"):
            found.append(e)
    return found


# 参数误用类错误：按「工具名 + 结构模式」识别，漂移一次不会永假命中。
# 锚点：原版 find_skill.go:117-120 / read.go:104 / grep.go:76 / bash.go:117-119 / edit.go:61-74。
PARAM_MISUSE_RULES = {
    "find_skill": [
        r"^(?:query|name)(?:\s+or\s+(?:query|name))?\s+parameter\s+is\s+required$",
    ],
    "read": [r"^invalid path argument$", r"^path must be a string$"],
    "grep": [r"^invalid pattern argument$"],
    "bash": [r"^invalid command argument$"],
    "write": [r"^invalid arguments$"],
    "edit": [r"^invalid arguments$", r"^(?:oldText|newText|path) must be a string$"],
}
PARAM_MISUSE_ANY = [
    r"^invalid (?:path|pattern|command) argument$",
    r"^invalid arguments$",
    r"^(?:oldText|newText|path) must be a string$",
    r"^missing string parameter(?:\s+\w+)?$",
]


def is_param_misuse(tool, err_text):
    text = str(err_text).strip()
    patterns = PARAM_MISUSE_ANY + PARAM_MISUSE_RULES.get(tool, [])
    return any(re.search(p, text, re.IGNORECASE) for p in patterns)


def run_stopped(meta):
    return meta.get('status') == 'killed'


def completed_turns(reasons, count):
    return reasons == ['end_turn'] * count


def extract(events):
    """从事件流抽取判定材料；tool_errors 保留工具名用于结构化分类。"""
    answer, thinking, tool_starts, tool_errors, turn_ends = "", "", 0, [], []
    tool_names = {}
    for ev in events:
        e = ev.get("params", {}).get("event", {})
        t = e.get("type")
        if t == "TextDelta":
            answer += e.get("text", "")
        elif t == "ThinkingDelta":
            thinking += e.get("text", "")
        elif t == "ToolStart":
            tool_starts += 1
            tool_names[str(e.get("id", ""))] = str(e.get("name", "?"))
        elif t == "ToolEnd":
            if e.get("ok") is False:
                tool_errors.append((tool_names.get(str(e.get("id", "")), "?"),
                                    str(e.get("output", ""))[:200]))
        elif t == "TurnEnd":
            turn_ends.append(e.get("reason", "?"))
    return answer, thinking, tool_starts, tool_errors, turn_ends


def sanitized_session_root():
    git = subprocess.run(['git', '-C', str(REPO), 'rev-parse', '--show-toplevel'], capture_output=True, text=True)
    cwd = git.stdout.strip() if git.returncode == 0 else str(REPO)
    root = cwd.lstrip("/").replace("/", "-").replace("\\", "-").replace(":", "-")
    return AI6 / "sessions" / ("--" + root + "--")


def run_session_dir(rid):
    meta = json.loads((AI6 / 'runs' / rid / 'run.json').read_text())
    sid = meta['session']
    if not sid or pathlib.Path(sid).name != sid:
        raise ValueError('invalid session id')
    return sanitized_session_root() / sid


def acp_wal_path(sid):
    return sanitized_session_root() / sid / "messages.jsonl"


def acp_read_jsonl(path):
    rows = []
    if not path.exists():
        return rows
    for ln in path.read_text(encoding="utf-8", errors="replace").splitlines():
        ln = ln.strip()
        if not ln:
            continue
        try:
            rows.append(json.loads(ln))
        except Exception:
            pass
    return rows


def acp_wal_text(sid):
    p = acp_wal_path(sid)
    if not p.exists():
        return ""
    try:
        return p.read_text(encoding="utf-8", errors="replace")
    except OSError:
        return ""


DECODER = REPO / "vendor" / "tinyactor" / "tools" / "trace_decode"
TRACE_DIR = AI6 / "traces"


def acp_trace_files():
    return sorted(str(p) for p in TRACE_DIR.glob("trace-*.bin"))


def acp_decode_trace(files=None):
    """Decode the tinyactor binary ring; normalize business payload for old assertions."""
    files = acp_trace_files() if files is None else list(files)
    if not files:
        return []
    proc = subprocess.run([str(DECODER)] + files, capture_output=True, text=True)
    if proc.returncode != 0:
        return []
    rows = []
    for line in proc.stdout.splitlines():
        line = line.strip()
        if not line:
            continue
        try:
            row = json.loads(line)
        except Exception:
            continue
        if not isinstance(row, dict):
            continue
        payload = row.get("payload")
        if row.get("kind") == "business" and isinstance(payload, dict):
            for key in ("name", "phase", "cat", "fields", "traceId", "spanId",
                        "parentSpanId", "ts"):
                if key in payload:
                    row[key] = payload[key]
            try:
                row["ts"] = int(row.get("ts") or "0")
            except (TypeError, ValueError):
                row["ts"] = 0
        rows.append(row)
    return rows


def decoded_jsonl(rows):
    return "".join(json.dumps(row, ensure_ascii=False) + "\n" for row in rows)


def acp_row_key(row):
    payload = row.get("payload")
    if not isinstance(payload, (str, int, float, bool, type(None))):
        payload = json.dumps(payload, sort_keys=True, ensure_ascii=False)
    return (row.get("ts_ns"), row.get("kind"), payload)


def acp_new_rows(before, after):
    seen = {acp_row_key(row) for row in before}
    return [row for row in after if acp_row_key(row) not in seen]


def acp_resolve_trace_id(sentinels, start_ms, end_ms, rows=None):
    """sid 与 traceId 的序号可不同；按 decode 后的业务 payload 内容+时间窗对账。"""
    rows = acp_decode_trace() if rows is None else rows
    hits = {}
    for row in rows:
        ts = int(row.get("ts") or 0)
        if not (start_ms - 1000 <= ts <= end_ms + 1000):
            continue
        if row.get("name") != "llm_request_json":
            continue
        body = str((row.get("fields") or {}).get("body", ""))
        if not any(token in body for token in sentinels):
            continue
        tid = str(row.get("traceId") or "")
        if tid:
            hits[tid] = hits.get(tid, 0) + 1
    if hits:
        return max(hits, key=hits.get), rows
    starts = {str(r.get("traceId") or "") for r in rows
              if r.get("name") == "turn" and r.get("phase") == "B"
              and start_ms - 1000 <= int(r.get("ts") or 0) <= end_ms + 1000}
    starts.discard("")
    if len(starts) == 1:
        return starts.pop(), rows
    return "", rows


def acp_trace_rows(rows, trace_id):
    return [x for x in rows if x.get("traceId") == trace_id]


def run_acp_case(case_path, model, report_dir):
    """W4-6 真模型 ACP stdio 向量；与服务版 case 共用 CaseResult / 报告格式。"""
    case = json.loads(pathlib.Path(case_path).read_text(encoding="utf-8"))
    cid = case["id"]
    r = CaseResult(cid)
    evidence = report_dir / cid
    evidence.mkdir(parents=True, exist_ok=True)
    # 进程级 trace 文件环：acp 非 serve 装配落到 ~/.ai/traces/trace-*.bin；
    # case 前保存解码快照，结束后用 trace_decode 解码并按新行隔离本 case。
    trace_files = acp_trace_files()
    trace_before_rows = acp_decode_trace(trace_files)
    (evidence / "trace.before.jsonl").write_text(
        decoded_jsonl(trace_before_rows), encoding="utf-8")
    for src in trace_files:
        shutil.copy2(src, evidence / (pathlib.Path(src).name + ".before"))
    for p, content in case.get("fixture", {}).items():
        pathlib.Path(p).parent.mkdir(parents=True, exist_ok=True)
        pathlib.Path(p).write_text(content, encoding="utf-8")

    driver = None
    sid = ""
    states = []
    run_start_ms = int(time.time() * 1000)
    try:
        driver = AcpProc(model, case.get("max_turns"))
        init = driver.request("initialize", {
            "protocolVersion": "2025-06-18",
            "clientInfo": {"name": "ai6-w4-e2e", "version": "1"},
            "capabilities": {},
        }, timeout=30)
        r.add("acp initialize result", "result" in init["obj"], str(init["obj"])[:160])
        new = driver.request("session/new", {"cwd": str(REPO), "mcpServers": []}, timeout=30)
        sid = str(((new["obj"].get("result") or {}).get("sessionId")) or "")
        r.add("acp session/new sid", bool(sid), sid)

        if sid:
            for prompt in case["prompts"]:
                answer = []
                state = {"answer": "", "cancel_sent": False, "tool_call_t": 0.0,
                         "cancel_t": 0.0, "turn_end_t": [], "response_t": [],
                         "wal_at_end": [], "answer_at_end": [], "response": {}}

                def on_frame(frame, answer=answer, state=state):
                    kind = update_kind(frame)
                    if kind == "agent_message_chunk":
                        content = update_data(frame).get("content") or {}
                        answer.append(str(content.get("text", "")))
                    if kind == "tool_call" and case.get("cancel_on_tool_call") and not state["cancel_sent"]:
                        state["tool_call_t"] = frame["t"]
                        driver.notify("session/cancel", {"sessionId": sid})
                        state["cancel_t"] = time.time()
                        state["cancel_sent"] = True
                    if kind == "_turn_end":
                        state["turn_end_t"].append(frame["t"])
                        state["wal_at_end"].append(acp_wal_text(sid))
                        state["answer_at_end"].append("".join(answer))
                    if is_response(frame) and "stopReason" in (frame["obj"].get("result") or {}):
                        state["response_t"].append(frame["t"])
                        state["response"] = frame["obj"]["result"]

                try:
                    response = driver.request("session/prompt", {
                        "sessionId": sid,
                        "prompt": [{"type": "text", "text": prompt}],
                    }, timeout=case.get("timeout_sec", 240), on_frame=on_frame)
                    r.add(f"prompt result {len(states)}", "result" in response["obj"],
                          str(response["obj"])[:180])
                finally:
                    # 超时也要保留帧回调记录的证据（cancel 到达时间、_turn_end 时 WAL 等）。
                    state["answer"] = "".join(answer)
                    states.append(state)
    except Exception as exc:
        r.add("acp driver exception", False, repr(exc))

    rc = 0
    frames = []
    stderr = []
    env_report = {}
    if driver is not None:
        frames = driver.frames
        stderr = driver.stderr_lines
        env_report = driver.env_for_report
        rc = driver.close()
    run_end_ms = int(time.time() * 1000)
    r.add("acp process exit 0", rc == 0, f"exit={rc}")
    trace_files_after = acp_trace_files()
    trace_after_rows = acp_decode_trace(trace_files_after)
    (evidence / "trace.after.jsonl").write_text(
        decoded_jsonl(trace_after_rows), encoding="utf-8")
    for src in trace_files_after:
        shutil.copy2(src, evidence / (pathlib.Path(src).name + ".after"))
    r.add("trace ring decoded", bool(trace_files_after),
          f"files={len(trace_files_after)} rows={len(trace_after_rows)}")

    (evidence / "frames.ndjson").write_text(
        "".join(f["raw"] + "\n" for f in frames), encoding="utf-8")
    (evidence / "stderr.log").write_text("\n".join(stderr), encoding="utf-8")
    (evidence / "env.json").write_text(json.dumps(env_report, ensure_ascii=False, indent=2),
                                       encoding="utf-8")

    frames = driver.frames if driver is not None else []
    r.add("ACP frames parse", not driver.parse_errors,
          "; ".join(driver.parse_errors[:3]) or f"{len(frames)} frames")
    ends = [f for f in frames if update_kind(f) == "_turn_end"]
    tool_calls = [f for f in frames if update_kind(f) == "tool_call"]
    tool_updates = [f for f in frames if update_kind(f) == "tool_call_update"]
    read_calls = [f for f in tool_calls if update_data(f).get("kind") == "read"]
    answer = "".join(
        str((update_data(f).get("content") or {}).get("text", ""))
        for f in frames if update_kind(f) == "agent_message_chunk")
    stop_reasons = [str((f["obj"].get("result") or {}).get("stopReason"))
                    for f in frames if is_response(f) and
                    "stopReason" in (f["obj"].get("result") or {})]

    expect = case.get("expect", {})
    r.add("_turn_end count", len(ends) == expect.get("turn_end", len(case["prompts"])),
          f"got={len(ends)} want={expect.get('turn_end', len(case['prompts']))}")
    sentinels = case.get("trace_sentinels") or [case["prompts"][0][:24]]
    case_rows = acp_new_rows(trace_before_rows, trace_after_rows)
    trace_id, all_trace_rows = acp_resolve_trace_id(
        sentinels, run_start_ms, run_end_ms, case_rows)
    r.add("trace turn B correlated", bool(trace_id), trace_id or "no traceId in window")
    trace = [x for x in acp_trace_rows(all_trace_rows, trace_id)
              if x.get("kind") == "business"]
    (evidence / "trace.case.jsonl").write_text(
        "".join(json.dumps(x, ensure_ascii=False) + "\n" for x in trace),
        encoding="utf-8")
    llm_requests = [x for x in trace if x.get("name") == "llm_request_json"]
    turn_ends = [x for x in trace if x.get("name") == "turn" and x.get("phase") == "E"]
    cancels = [x for x in trace if x.get("name") == "tool.cancel"]
    wal = acp_read_jsonl(acp_wal_path(sid)) if sid else []

    kind = case.get("kind", "")
    if kind == "double_loop":
        r.add("llm_request_json == 4", len(llm_requests) == 4, f"got={len(llm_requests)}")
        r.add("read tool_call == 3", len(read_calls) == 3, f"got={len(read_calls)}")
        r.add("tool_call_update == 3", len(tool_updates) == 3, f"got={len(tool_updates)}")
        r.add("trace turn|E == 1", len(turn_ends) == 1, f"got={len(turn_ends)}")
        # ai6 不写 events.jsonl（docs/design/rpc-protocol.md §?：事件只在 trace/NDJSON）；
        # agent_end 的严格等价物是 _turn_end 帧 + trace turn|E，上面两条已硬断言。
        r.warn("events.jsonl agent_end", "ai6 不落 events.jsonl；硬等价断言 _turn_end=1 + trace turn|E=1")
        for needle in case.get("soft_answer_contains", []):
            r.warn(f"answer contains {needle!r}",
                   f"{'OK' if needle in answer else 'MISS'} answer={answer[:200]!r}")
    elif kind == "max_turns":
        r.add("llm_request_json == 2", len(llm_requests) == 2, f"got={len(llm_requests)}")
        r.add("no third llm request", len(llm_requests) < 3, f"got={len(llm_requests)}")
        reasons = [str((x.get("fields") or {}).get("reason", "")) for x in turn_ends]
        r.add("TurnEnd(max_turns) == 1", reasons.count("max_turns") == 1, str(reasons))
        r.add("WAL has 'max turns reached'",
              any("max turns reached" in json.dumps(x, ensure_ascii=False) for x in wal),
              f"wal_lines={len(wal)}")
    elif kind == "cancel":
        s = states[0] if states else {}
        r.add("cancel sent after tool_call", bool(s.get("cancel_sent")) and
              s.get("cancel_t", 0) >= s.get("tool_call_t", 1) > 0,
              f"tool_call_t={s.get('tool_call_t')} cancel_t={s.get('cancel_t')}")
        r.add("stopReason=cancelled", stop_reasons == ["cancelled"], str(stop_reasons))
        r.add("trace tool.cancel == 1", len(cancels) == 1, f"got={len(cancels)}")
        assistant_calls = [x for x in wal if
                           ((x.get("message") or {}).get("role") == "assistant" and
                            (x.get("message") or {}).get("stopReason") == "tool_calls")]
        results = [x for x in wal if (x.get("message") or {}).get("role") == "toolResult"]
        canceled = [x for x in results if "Command canceled." in
                    json.dumps(x.get("message") or {}, ensure_ascii=False)]
        r.add("WAL assistant stopReason=tool_calls", len(assistant_calls) >= 1,
              f"got={len(assistant_calls)}")
        r.add("WAL synthetic Command canceled. toolResult", len(canceled) >= 1,
              f"got={len(canceled)}")
    elif kind == "ordering":
        wal_ok = []
        response_ok = []
        for s in states:
            needle = s["answer"].strip()
            wal_ok.append(bool(needle) and s["wal_at_end"] and
                          needle in s["wal_at_end"][0])
            response_ok.append(bool(s["turn_end_t"]) and bool(s["response_t"]) and
                               s["response_t"][0] >= s["turn_end_t"][0])
        r.add("3 ordering repetitions", len(states) == 3, f"got={len(states)}")
        r.add("WAL final text present at _turn_end (3/3)", len(wal_ok) == 3 and all(wal_ok),
              str(wal_ok))
        r.add("response frame >= _turn_end (3/3)", len(response_ok) == 3 and all(response_ok),
              str(response_ok))

    for needle in case.get("answer", {}).get("must_contain", []):
        r.add(f"answer contains {needle!r}", needle in answer, answer[:200])
    for bad in case.get("answer", {}).get("must_not_contain", []):
        r.add(f"answer must NOT contain {bad!r}", bad not in answer, answer[:200])

    for f in case.get("cleanup_files", []):
        pathlib.Path(f).unlink(missing_ok=True)

    (evidence / "report.json").write_text(json.dumps({
        "id": cid, "model": model, "sid": sid, "trace_id": trace_id,
        "run_dir": str(evidence),
        "session_dir": str(sanitized_session_root() / sid) if sid else "",
        "trace": str(TRACE_DIR / "trace-*.bin"),
        "trace_rows": len(trace), "llm_requests": len(llm_requests),
        "turn_end_frames": len(ends), "tool_calls": len(tool_calls),
        "tool_updates": len(tool_updates), "turn_trace_ends": len(turn_ends),
        "tool_cancel": len(cancels), "stop_reasons": stop_reasons,
        "wal_lines": len(wal), "answer": answer[:3000],
        "checks": [{"name": n, "ok": ok, "detail": d} for n, ok, d in r.checks],
    }, ensure_ascii=False, indent=2), encoding="utf-8")
    (evidence / "report.md").write_text(
        f"# ACP vector: {cid}\n\n- model: {model}\n- sid: {sid}\n"
        f"- trace_id: {trace_id}\n"
        f"- run_dir: {evidence}\n- session_dir: {sanitized_session_root() / sid}\n"
        f"- llm_requests: {len(llm_requests)}\n- _turn_end: {len(ends)}\n\n"
        "## 检查\n\n" + "\n".join(
            f"- {'OK' if ok else 'FAIL'} {n}" + (f" — {d}" if d else "")
            for n, ok, d in r.checks) + "\n", encoding="utf-8")
    return r, sid


def run_case(case_path, model, report_dir):
    case = json.loads(pathlib.Path(case_path).read_text(encoding="utf-8"))
    cid = case["id"]
    rid = f"e2e-{cid[:24]}-{int(time.time()) % 100000}"
    r = CaseResult(cid)

    before_session_dirs = sess_dirs_snapshot()

    # ---- fixture ----
    for p, content in case.get("fixture", {}).items():
        pathlib.Path(p).parent.mkdir(parents=True, exist_ok=True)
        pathlib.Path(p).write_text(content, encoding="utf-8")


    # ---- serve（tmux 后台，显式 session 名）----
    sh(f"tmux kill-session -t {rid}")  # 防重名残留（允许失败）
    sh(f'tmux new-session -d -e HOME={shlex.quote(str(HOME))} -s {rid} '
       f'"{BIN} serve --model {model} --id {rid} --role {case.get("role", "coder")}"')
    id_json = AI6 / "runs" / rid / "id.json"
    if not wait_for(id_json, 20, "serve id.json"):
        r.add("serve started", False, "20s 内未见 id.json")
        sh(f"{BIN} kill {rid}")
        return r, None
    r.add("serve started", True, id_json.read_text()[:120])

    # ---- send 逐 prompt ----
    timeout_s = case.get("timeout_sec", 240)
    all_events, exit_codes, send_stderr, send_stdout = [], [], [], []
    for prompt in case["prompts"]:
        try:
            p = subprocess.run([BIN, "send", "--id", rid, "--wait", prompt],
                               capture_output=True, text=True, encoding="utf-8", errors="replace", cwd=str(REPO),
                               timeout=timeout_s)
            exit_codes.append(p.returncode)
            send_stdout.append(p.stdout)
            send_stderr.append(p.stderr)
            (report_dir / f"{cid}.ndjson").open("a").write(p.stdout)
            evs, perr = parse_events(p.stdout.splitlines())
            all_events += evs
            if perr:
                r.add("NDJSON parse", False, "; ".join(perr[:3]))
            else:
                r.add("NDJSON parse", True, f"{len(evs)} events")
        except subprocess.TimeoutExpired:
            exit_codes.append(-1)
            r.add("send timeout", False, prompt[:60])
    r.add("send exit codes 0", all(c == 0 for c in exit_codes), str(exit_codes))
    polluted = [ln[:80] for txt in send_stdout for ln in txt.splitlines()
                if "ai6: legacy base" in ln or ln.startswith("ai: ")]
    r.add("stdout NDJSON only (no diagnostics)", not polluted, "; ".join(polluted[:3]))
    legacy = HOME / ".ai6" / "sessions"
    if legacy.is_dir():
        r.add("legacy hint on stderr", any("legacy base" in txt for txt in send_stderr),
              "legacy base exists: " + str(legacy))

    # ---- kill ----
    k = sh(f"{BIN} kill {rid}")
    r.add("kill exit 0", k.returncode == 0, (k.stdout + k.stderr)[:120])
    sh(f"tmux kill-session -t {rid}")  # 兜底（session 通常已随进程退出）

    # ---- 记录本 case 新建的 session 目录（报告写完后清理）----
    created_sessions = [d for d in sess_dirs_snapshot()
                        if d not in before_session_dirs]

    # ---- 材料抽取 ----
    answer, thinking, tool_starts, tool_errors, turn_ends = extract(all_events)
    usage = usage_events(all_events)
    bad_usage = [e for e in usage
                 if e.get("type") != "ContextUsage"
                 or not isinstance(e.get("used"), int)
                 or not isinstance(e.get("size"), int)]
    r.add("usage_update stdout uses ContextUsage",
          bool(usage) and not bad_usage,
          f"ContextUsage={sum(e.get('type') == 'ContextUsage' for e in usage)} "
          f"TokenUsage={sum(e.get('type') == 'TokenUsage' for e in usage)}")

    # ---- oracle 1: case 级断言（任务结果正确性优先）----
    a = case.get("answer", {})
    for needle in a.get("must_contain", []):
        r.add(f"answer contains {needle!r}", needle in answer, answer[:200])
    for bad in a.get("must_not_contain", []):
        r.add(f"answer must NOT contain {bad!r}", bad not in answer, answer[:200])

    allow = case.get("tool_error_allowlist", [])
    unexpected, misused = [], []
    for tool, err in tool_errors:
        if any(x in err for x in allow):
            continue
        if is_param_misuse(tool, err):
            misused.append(f"{tool}: {err}")  # 模型误用、原版同款拒绝、自恢复 → WARN 不 FAIL
        else:
            unexpected.append(f"{tool}: {err}")
    r.add("no unexpected tool errors", not unexpected,
          "; ".join(unexpected[:3]) or f"({len(tool_errors)} errors, "
          f"{len(misused)} param-misuse WARN)")
    if misused:
        r.warn("param-misuse (model sent wrong args, tool correctly rejected)",
               "; ".join(misused[:3]))

    r.add("tool calls within budget",
          tool_starts <= case.get("max_tool_calls", 12),
          f"{tool_starts} starts")

    # ---- oracle 2: 通用不变量 ----
    want_turns = len(case["prompts"])
    r.add("one TurnEnd(end_turn) per prompt",
          completed_turns(turn_ends, want_turns), str(turn_ends))

    # 运行窗口内新建的 session 目录：必须非空且 UTF-8 可解码。
    # ~/.ai/sessions 第一层是 --<git-root>-- 容器，真正 session 目录在下一层。
    # 只检查并清理 run.json 指定的 session，避免触及并发运行。
    session_dir = run_session_dir(rid)
    new_dirs = [session_dir] if session_dir.relative_to(AI6 / 'sessions') in created_sessions else []

    wal_ok, wal_detail = bool(new_dirs), []
    for d in new_dirs:
        wal = d / "messages.jsonl"
        if not wal.exists():
            wal_ok, _ = False, wal_detail.append(f"{d.name}: no messages.jsonl")
            continue
        try:
            wal.read_text(encoding="utf-8")
        except UnicodeDecodeError as e:
            wal_ok = False
            wal_detail.append(f"{d.name}: invalid utf-8 ({e})")
        if wal.stat().st_size == 0:
            wal_ok = False
            wal_detail.append(f"{d.name}: empty WAL")
    r.add("new session dirs have valid non-empty WAL", wal_ok,
          "; ".join(wal_detail) or f"({len(new_dirs)} dir(s))")

    # 每个 run 的元数据位于自身目录，kill 后状态不能仍为 running。
    try:
        reg = json.loads((AI6 / "runs" / rid / "run.json").read_text())
        r.add("run stopped", run_stopped(reg), str(reg.get("status")))
    except Exception as e:
        r.add("run metadata readable", False, str(e))

    # verify_files（fixture/写入产物字节级校验）
    for p, want in case.get("verify_files", {}).items():
        fp = pathlib.Path(p)
        if not fp.exists():
            r.add(f"file exists {p}", False, "<missing>")
            continue
        raw = fp.read_bytes()
        if want.get("utf8"):
            try:
                raw.decode("utf-8")
                r.add(f"file utf8 {p}", True, "")
            except UnicodeDecodeError as e:
                r.add(f"file utf8 {p}", False, str(e))
        text = raw.decode("utf-8", "replace")
        if "exact" in want:
            r.add(f"file exact {p}", text == want["exact"], text[:80])
        for needle in want.get("contains", []):
            r.add(f"file contains {needle!r}", needle in text, text[:80])

    # 清理 fixture/写入产物（在 verify 之后，防止误删未校验的产物）
    for f in case.get("cleanup_files", []):
        pathlib.Path(f).unlink(missing_ok=True)

    # 清理本 case 的 run 目录与它新建的 session 目录（e2e 是临时运行，不留在用户数据里）
    shutil.rmtree(AI6 / "runs" / rid, ignore_errors=True)
    for session in new_dirs:
        shutil.rmtree(session, ignore_errors=True)

    # ---- 报告 ----
    rep = report_dir / f"{cid}.md"
    rep.write_text(
        f"# E2E case: {cid}\n\n- origin: {case.get('origin', '')}\n"
        f"- run_id: {rid}\n- model: {model}\n"
        f"- tool starts: {tool_starts}, tool errors: {len(tool_errors)}\n\n"
        f"## 最终回答\n\n```\n{answer[:3000]}\n```\n\n"
        f"## 检查\n\n" + "\n".join(
            f"- {'✅' if ok else '❌'} {name}"
            + (f" — {detail}" if (not ok or detail.startswith("WARN")) else "")
            for name, ok, detail in r.checks) + "\n",
        encoding="utf-8")
    return r, rid


def self_test_classifier():
    """参数误用分类的正/反例；防止「放宽成永远通过」。"""
    examples = [
        ("find_skill", "query or name parameter is required", True),
        ("find_skill", "name parameter is required", True),
        ("find_skill", "query parameter is required", True),
        ("read", "invalid path argument", True),
        ("edit", "newText must be a string", True),
        ("bash", "permission denied: /etc/passwd", False),
        ("find_skill", "query or name parameter is required; sandbox denied", False),
        ("bash", "unknown tool", False),
        ("grep", "context lines must be <= 100", False),
    ]
    failed = 0
    for tool, text, want in examples:
        got = is_param_misuse(tool, text)
        ok = got == want
        failed += 0 if ok else 1
        print(f"{'ok' if ok else 'FAIL'} param-misuse {tool}: {text!r} -> {got} (want {want})")
    print(f"param-misuse self-test: {'PASS' if failed == 0 else 'FAIL'} "
          f"({len(examples) - failed}/{len(examples)})")
    return 1 if failed else 0


def main():
    args = sys.argv[1:]
    if args and args[0] == "--self-test":
        sys.exit(self_test_classifier())
    model = "opencode/hy4-flash-free"
    if args and args[0] == "--model":
        model, args = args[1], args[2:]
    cases = args or sorted(str(p) for p in
                           (REPO / "tests" / "e2e" / "cases").glob("*.json"))
    # W9-2 G9.2：E2E_BASE_URL 指定端点做可达性预检（原版 requireEndpoint 的 skip 契约）。
    # 未设 E2E_BASE_URL 时走既有 E2E_MODEL 路径，不做任何 skip（不破坏 9 case 真模型流程）。
    # 不可达 + E2E_ALLOW_UNREACHABLE 真值 → SKIP（exit 0，skip 不 fail）；
    # 不可达 + 未设/假值 → 不静默跳过，按既有行为继续跑（skip 必须 opt-in，不可达不掩盖）。
    base_url = os.environ.get("E2E_BASE_URL", "").strip()
    if base_url and not endpoint_reachable(base_url):
        if env_flag("E2E_ALLOW_UNREACHABLE"):
            print(f"model: {model}")
            print(f"E2E_BASE_URL: {base_url} (unreachable)")
            print("E2E_ALLOW_UNREACHABLE=1 -> SKIP (skip instead of fail)")
            for cp in cases:
                print(f"== {pathlib.Path(cp).stem} ...\n   SKIP — "
                      f"endpoint {base_url} unreachable (E2E_ALLOW_UNREACHABLE)")
            print(f"\ne2e: SKIP ({len(cases)} cases skipped: endpoint unreachable)")
            sys.exit(0)
        print(f"NOTE E2E_BASE_URL {base_url} unreachable and E2E_ALLOW_UNREACHABLE not set: "
              f"running cases anyway (skip is opt-in; failures stay real)")
    ts = time.strftime("%Y%m%d-%H%M%S")
    report_dir = REPO / "tests" / "e2e" / "reports" / ts
    report_dir.mkdir(parents=True, exist_ok=True)

    print(f"model: {model}\ncases: {len(cases)}\nreports: {report_dir}\n")
    total_fail = 0
    for cp in cases:
        print(f"== {pathlib.Path(cp).stem} ...", flush=True)
        try:
            mode = json.loads(pathlib.Path(cp).read_text(encoding="utf-8")).get("mode", "serve")
            if mode == "acp":
                r, _ = run_acp_case(cp, model, report_dir)
            else:
                r, _ = run_case(cp, model, report_dir)
        except Exception as e:
            import traceback
            print(f"   runner exception: {e}")
            traceback.print_exc()
            r = CaseResult(pathlib.Path(cp).stem)
            r.add("runner exception", False, str(e))
        total_fail += r.failures
        status = "PASS" if r.passed else f"FAIL ({r.failures})"
        print(f"   {status}")
        for name, ok, detail in r.checks:
            if not ok:
                print(f"   ❌ {name} — {detail[:200]}")
    print()
    print(f"e2e: {'PASS' if total_fail == 0 else 'FAIL'}"
          f" ({len(cases)} cases, {total_fail} failed assertions)")
    sys.exit(0 if total_fail == 0 else 1)


if __name__ == "__main__":
    main()