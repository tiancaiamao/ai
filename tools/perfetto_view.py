#!/usr/bin/env python3
"""perfetto_view.py —— 把 trace 里的 `llm_request_json` 展开成人能读的 perfetto args。

背景（契约见 docs/modules/08-trace.md R8.13 / R8.13c；历史决策 D-18 / D-19 见
  048082910b859c8d12e042c1f7e0cf208f27261d:6/docs/upstream/DECISIONS.md）：
  tinyactor 的 trace 记录有硬预算（每 worker 64 KiB 环、单条 payload ≤ 32752 B、
  整个 trace 4 × 1 MiB 轮转），请求体的**全文**永远不可能塞进事件。所以事件里只放
  指针：`body_sha256` + `json_blob`（内容寻址的旁路文件），外加形状摘要
  （`model`/`message_count`/`tool_count`/`tools`）、前缀关系（`prefix_*`/`prev_messages`/
  `dropped_messages`/`delta_messages`）与截断的 `delta`。旧版的 `transcript`/`messages`
  窗口已在第七轮（D-19）从事件里删掉。想把全文看清楚，就在**读侧**展开——本脚本干这件事。

用法：
  trace_decode --perfetto <run>/trace-000001.bin > raw.perfetto.json
  tools/perfetto_view.py --run <run> raw.perfetto.json view.perfetto.json

  --run DIR             run 目录（含 blobs/），用来解析事件里的 json_blob 相对路径
  --request N[,N...]    只展开第 N 个 llm_request_json（0 起），其它事件原样保留
  --from-ns NS / --to-ns NS  按时间戳（nanosecond）切一段
  展开后的 args：
  msg[000] system      该条消息的可读全文（content / tool_calls / reasoning）
  msg[i] 的键名带序号与 role，perfetto 的 args 表里按顺序一条一行。
  `new_args.update(args)` 把事件原有的 arg 放在后面（先读全文，再看机器字段）——
  第七轮之后这些 arg 是 `digest`/`body_sha256`/`model`/`message_count`/`tool_count`/
  `tools`/`prefix_*`/`delta`，不再是 `transcript`/`messages`。
"""
import argparse
import json
import os
import sys


def content_text(msg):
    """OpenAI 形态（content 是字符串）与 Anthropic 形态（content 是块数组）都取文字。"""
    c = msg.get("content")
    if isinstance(c, str):
        return c
    if isinstance(c, list):
        parts = []
        for p in c:
            if isinstance(p, str):
                parts.append(p)
            elif isinstance(p, dict):
                t = p.get("text")
                if isinstance(t, str) and t:
                    parts.append(t)
                elif p.get("type") == "tool_use":
                    parts.append("tool_use:%s" % (p.get("name") or "?"))
                elif p.get("type"):
                    parts.append("[%s]" % p["type"])
        return "\n".join(x for x in parts if x)
    return ""


def calls_text(msg):
    out = []
    for c in msg.get("tool_calls") or []:
        f = c.get("function") if isinstance(c.get("function"), dict) else c
        nm = f.get("name") or "?"
        args = f.get("arguments")
        if args is None:
            args = f.get("input")
        if not isinstance(args, str):
            args = json.dumps(args, ensure_ascii=False)
        out.append("->%s(%s)" % (nm, args))
    return "\n".join(out)


def message_text(msg):
    """一条消息最值得看的文字，按 content → tool_calls → reasoning 的优先级拼。"""
    parts = []
    reasoning = msg.get("reasoning_content") or msg.get("reasoning")
    if isinstance(reasoning, str) and reasoning:
        parts.append("[thinking] " + reasoning)
    text = content_text(msg)
    if text:
        parts.append(text)
    calls = calls_text(msg)
    if calls:
        parts.append(calls)
    return "\n".join(parts)


def resolve_blob(run_dir, event_args):
    """事件里指到正文的两条路：json_blob（旁路文件）或 json（小请求体逐字在内）。"""
    rel = event_args.get("json_blob")
    if isinstance(rel, str) and rel and run_dir:
        path = os.path.join(run_dir, rel)
        if os.path.isfile(path):
            with open(path, "r", encoding="utf-8") as f:
                return json.load(f)
        sys.stderr.write("warn: blob missing: %s\n" % path)
        return None
    body = event_args.get("json")
    if isinstance(body, str) and body:
        try:
            return json.loads(body)
        except ValueError:
            return None
    return None


def expand_event(event, run_dir, ordinal):
    """把一条 llm_request_json 的事件 args 扩成 msg[i] 一条一个 arg。"""
    args = event.get("args") or {}
    body = resolve_blob(run_dir, args)
    if not isinstance(body, dict):
        return event, 0
    msgs = body.get("messages")
    if not isinstance(msgs, list):
        return event, 0
    new_args = {}
    for i, msg in enumerate(msgs):
        if not isinstance(msg, dict):
            continue
        role = msg.get("role") or "?"
        new_args["msg[%03d] %s" % (i, role)] = message_text(msg)
    new_args.update(args)  # 事件自带的摘要放到后面，先读全文再看机器字段
    event["args"] = new_args
    return event, len(new_args) - len(args)


def main(argv):
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("input", help="trace_decode --perfetto 的输出")
    ap.add_argument("output", help="写到哪里（perfetto 事件流）")
    ap.add_argument("--run", default=None, help="run 目录（含 blobs/），解析 json_blob")
    ap.add_argument("--request", default=None, help="只展开第 N 个 llm_request_json（0 起，可逗号分隔）")
    ap.add_argument("--from-ns", type=int, default=None, help="起始时间戳")
    ap.add_argument("--to-ns", type=int, default=None, help="结束时间戳")
    a = ap.parse_args(argv)

    only = None
    if a.request is not None:
        only = set(int(x) for x in a.request.split(",") if x.strip() != "")

    with open(a.input, "r", encoding="utf-8") as f:
        doc = json.load(f)
    events = doc.get("traceEvents") or []

    out, ordinal, expanded = [], 0, 0
    for ev in events:
        ts = ev.get("ts") or 0
        if a.from_ns is not None and ts < a.from_ns:
            continue
        if a.to_ns is not None and ts > a.to_ns:
            continue
        is_req = ev.get("name") == "llm_request_json"
        if is_req:
            here = ordinal
            ordinal += 1
            if only is None or here in only:
                ev, n = expand_event(ev, a.run, here)
                expanded += n
        out.append(ev)

    doc["traceEvents"] = out
    with open(a.output, "w", encoding="utf-8") as f:
        json.dump(doc, f, ensure_ascii=False, separators=(",", ":"))
    sys.stderr.write("perfetto_view: %d events, %d llm_request_json, +%d args -> %s\n"
                     % (len(out), ordinal, expanded, a.output))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))