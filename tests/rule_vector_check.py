#!/usr/bin/env python3
"""W9-1 (G9.1 + G9.6)：规则↔向量双向机器门 + 来源纪律。

用法: python3 tests/rule_vector_check.py [repo_root]
  repo_root 默认为本脚本所在目录的上一级；测试/变异演练可传 /tmp 副本根目录。
退出码: 0 = 通过；1 = 违规（任何一项检查失败）。无第三方依赖。

检查内容（对应 .pge/tasks/task-W9-1.md 验收 1/2）：
  A. 正向（原有 origin-check 语义，独立运行时自包含）：
     每个向量有 id/module/source/normalize 字段，且 ORIGIN_MD 有同 ID 条目。
  B. G9.6 来源纪律：source 非空、非占位符（TODO/tbd/待定/n/a 等），
     且命中约定来源类别之一（原源码/原版锚点、实测、规格推导/设计推导、
     用户验收场景、.pge 任务推导）。
  C. 反向规则门：tests/rule-manifest.json 清单里的每条规则（形如
     `06-agent:R6.15`），都能在 tests/vectors/** 至少一个向量的 source
     里找到该规则编号引用；删向量或删引用都会让本门变红。
  D. 幽灵引用门：向量 source 里声明的每个规则编号必须存在于清单，
     且清单里的每条规则必须真实存在于对应 docs/modules/<NN>.md。

规则编号解析规则（显式、可审计）：
  在向量 source 字段里匹配 `R<m>.<n>`（前面不是字母/数字），
  按 R 家族唯一映射到模块文档：R1→01-config, R2→02-llm, R3→03-tools,
  R4→04-session, R5→05-context, R6→06-agent, R7→07-ctl-subagent,
  R8→08-trace, R10→10-acp（docs/modules 下每个 R 家族恰好归属一个文档，
  09-test-harness.md 无 R 规则）。该约定记录在 tests/ORIGIN.md。
"""

import json
import os
import re
import sys

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))

# R 家族 → docs/modules 文档前缀（含 R 家族唯一归属，见模块字符串）。
RULE_FAMILY_DOC = {
    "1": "01-config",
    "2": "02-llm",
    "3": "03-tools",
    "4": "04-session",
    "5": "05-context",
    "6": "06-agent",
    "7": "07-ctl-subagent",
    "8": "08-trace",
    "10": "10-acp",
}

RULE_RE = re.compile(r"(?<![A-Za-z0-9])R(\d+)\.(\d+)")

# G9.6 来源类别关键词：source 必须命中至少一类。
SOURCE_CATEGORIES = {
    # 原仓库路径锚点（/Users/genius/project/ai/...）本身就属于原源码来源。
    "原源码/原版锚点": re.compile(r"原源码|原版|原项目|逐字锚点|/Users/genius/project/ai/"),
    "实测": re.compile(r"实测|实跑"),
    "规格推导/设计推导": re.compile(
        r"规格推导|设计推导|设计契约|设计[:：]|契约|裁定|审计|评测反馈|回归|GAPS|AC\d|T-U"),
    "用户验收场景": re.compile(r"用户"),
    ".pge 任务推导": re.compile(r"\.pge|task-|任务书"),
}

PLACEHOLDER_SOURCES = {"", "todo", "tbd", "待定", "placeholder", "n/a", "na", "none"}


def fail(msgs, msg):
    msgs.append(msg)


def find_vectors(root):
    vdir = os.path.join(root, "tests", "vectors")
    out = []
    for dirpath, _, filenames in os.walk(vdir):
        for name in sorted(filenames):
            if name.endswith(".json"):
                out.append(os.path.join(dirpath, name))
    return sorted(out)


def main():
    root = sys.argv[1] if len(sys.argv) > 1 else os.path.dirname(SCRIPT_DIR)
    origin_md = os.environ.get("ORIGIN_MD") or os.path.join(root, "tests", "ORIGIN.md")
    manifest_path = os.path.join(root, "tests", "rule-manifest.json")

    msgs = []
    with open(manifest_path, encoding="utf-8") as f:
        manifest = json.load(f)
    manifest_rules = manifest["rules"]

    with open(origin_md, encoding="utf-8") as f:
        origin_text = f.read()

    vectors = find_vectors(root)
    if not vectors:
        fail(msgs, "未找到任何向量文件: %s" % os.path.join(root, "tests/vectors"))

    declared = {}  # rule_id -> [vector ids]
    seen_ids = set()

    for path in vectors:
        rel = os.path.relpath(path, root)
        try:
            with open(path, encoding="utf-8") as f:
                vec = json.load(f)
        except Exception as e:  # noqa: BLE001
            fail(msgs, "向量 JSON 解析失败: %s (%s)" % (rel, e))
            continue
        vid = vec.get("id")
        for key in ("id", "module", "source", "normalize"):
            if key not in vec:
                fail(msgs, "向量缺字段 %s: %s" % (key, rel))
        if vid is None:
            continue
        if vid in seen_ids:
            fail(msgs, "向量 ID 重复: %s (%s)" % (vid, rel))
        seen_ids.add(vid)
        if vid not in origin_text:
            fail(msgs, "ORIGIN 缺失条目: %s (%s)" % (vid, rel))

        source = vec.get("source") or ""
        stripped = source.strip()
        if stripped.lower() in PLACEHOLDER_SOURCES or len(stripped) < 8:
            fail(msgs, "G9.6 来源为空/占位符: %s (%s)" % (vid, rel))
            continue
        cats = [c for c, pat in SOURCE_CATEGORIES.items() if pat.search(source)]
        if not cats:
            fail(msgs, "G9.6 来源不属于约定类别 %s: %s (%s)"
                 % (sorted(SOURCE_CATEGORIES), vid, rel))

        for m in RULE_RE.finditer(source):
            fam = m.group(1)
            doc = RULE_FAMILY_DOC.get(fam)
            if doc is None:
                fail(msgs, "规则家族 R%s 无归属文档（清单映射缺失）: %s (%s)"
                     % (fam, m.group(0), vid))
                continue
            rule = "%s:R%s.%s" % (doc, fam, m.group(2))
            declared.setdefault(rule, []).append(vid)

    # C. 反向：清单里每条规则必须至少被一个现存向量引用。
    for rule in manifest_rules:
        cover = declared.get(rule, [])
        if not cover:
            fail(msgs, "清单规则无向量覆盖（被删向量/删引用？）: %s" % rule)

    # D. 幽灵引用：向量声明的规则必须在清单里。
    for rule in sorted(declared):
        if rule not in manifest_rules:
            fail(msgs, "幽灵规则引用（不在清单）: %s <- %s"
                 % (rule, ", ".join(sorted(declared[rule])[:3])))

    # D. 清单规则必须真实存在于对应 docs/modules 文档。
    docs_cache = {}
    for rule in manifest_rules:
        doc, rid = rule.split(":", 1)
        doc_path = os.path.join(root, "docs", "modules", doc + ".md")
        if doc_path not in docs_cache:
            try:
                with open(doc_path, encoding="utf-8") as f:
                    docs_cache[doc_path] = f.read()
            except OSError as e:
                docs_cache[doc_path] = None
                fail(msgs, "清单规则文档打不开: %s (%s)" % (rule, e))
                continue
        text = docs_cache[doc_path]
        if text is not None and not re.search(r"(?<![A-Za-z0-9])" + rid + r"(?![0-9])", text):
            fail(msgs, "清单规则不存在于文档: %s (%s)" % (rule, doc_path))

    if msgs:
        for m in msgs:
            print("rule-vector-check FAIL: %s" % m, file=sys.stderr)
        print("rule-vector-check: FAIL (%d 条违规)" % len(msgs), file=sys.stderr)
        return 1

    print("rule-vector-check: PASS (%d vectors, %d manifest rules, %d covered)"
          % (len(vectors), len(manifest_rules), len(declared)))
    return 0


if __name__ == "__main__":
    sys.exit(main())