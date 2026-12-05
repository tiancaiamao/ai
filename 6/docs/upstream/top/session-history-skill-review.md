# Session Analysis — `session-history` 技能专项 Review

> **来源**：session-analyzer 技能，Code Review 视角
> **日期**：2026-09-30
> **分析对象**：`skills/session-history/SKILL.md` + `subcommand/history/` + `pkg/session/history.go`
> **数据范围**：`~/.ai/sessions/*/*/messages.jsonl`，mtime 5 天内，478 个文件
> **命中 session**：11 个加载了技能，9 个真正调用了 `ai history`（共 110 次）

## 摘要

技能被正确发现、正确触发 —— 加载后使用率 9/11，触发时机（compact 后恢复上下文、跨 session 考古）全部合理。这一点是健康的。

问题集中在**文档与实现之间的落差**，以及**输出格式导致的歧义**：

- 发现 **4 个 Critical/Medium 缺陷** + **4 个 Suggestion**
- 全部 4 个 Critical/Medium 都能追溯到具体代码行或 SKILL.md 具体段落
- 最高杠杆的单点改动：`read --entry <8位hex>` 报错时识别 window id 并输出对应 `list --window` 命令（见 [R3](#r3)），一行判断消除 6 次工具调用

## 调用统计

| 子命令 | 次数 | 占比 |
|---|---|---|
| `search` | 56 | 51% |
| `read` | 22 | 20% |
| `list` | 13 | 12% |
| `windows` | 8 | 7% |

**重度用户**：`f40d99f8-9fba-43af-aba9-e7136dc59f8b`（tinyactor，3892 工具调用，33 次 compaction，44 次 `ai history`）—— 所有缺陷的集中暴露面，本报告的主要证据来源。

**失败统计**：
- 7 次 `ai history` 调用返回 error
- 53 次 `search` 中 **11 次 0 命中**（21%）
- 13 次查询包含 regex 元字符或空格多词，**全部落空或返回噪声**

---

## 🔴 Critical Issues

### R1: `search` 是字面量匹配，但 SKILL.md 没有把它写成"反直觉警告"

**代码位置**：`pkg/session/history.go:174-211`（`Search`）、`historyMatch()` at `:491`

实现确认是纯字面量子串：

```go
// pkg/session/history.go:194
if !strings.Contains(strings.ToLower(item.Content), strings.ToLower(query)) {
    continue
}
```

**证据**（agent 却按 grep 的心智模型写了正则/多词查询）：

```
search "spawn.*Generator"                    → 0 match(s)
search "M6-T1 |"                            → 0 match(s)
search "[2e2e2e]"                           → 0 match(s)
search "Pi model reasoning effort models.json" → 0 match(s)   # 多词 AND
search "make test-integration > /tmp/...log"    → 0 match(s)   # 整行命令当查询
search "goto *"                             → 命中一堆无关内容（* 被当字面量）
search "M6-T1 implementation"               → 0 match(s)    # 含空格
```

统计：13 次含 regex 元字符或空格的查询，全部落空或返回噪声。

**最坏的一点**：`search` 返回 0 结果时 **exit code 是 0**，只输出 `0 match(s)`。agent 没有任何错误信号，只是拿到空结果，于是继续换查询盲试。

实测盲试链（`d5ab9a2b` L889 → L893，4 次调用 0 收获）：

```
search "Same Generator"      → 空
search "spawn.*Generator"    → 0 match(s)
search "M6-T1 implementation" → 0 match(s)
search "M6-T1 |"             → 0 match(s)
```

**根因**：`SKILL.md:71` 只在 flag 表格行里写了 `Literal substring search`，夹在 `--case-sensitive` 说明中间。这是"实现细节的顺带描述"，不是"你会踩的坑"。

**改进建议**：

**A. SKILL.md**（低成本，立刻可做）—— 在 "Command Reference" 表格**之前**插入独立小节：

```markdown
## ⚠️ search 是字面量匹配，不是 grep

不支持正则、不支持多词 AND、不支持跨字段拼接。

❌ search "spawn.*Generator"        # * 是字面量，不是量词
❌ search "M6-T1 implementation"     # 整串（含空格）必须逐字连续出现
❌ search "[2e2e2e]"                 # [ ] 不是字符类
❌ search "make test > /tmp/x.log"   # 不能贴整条命令

✅ search "spawn" --limit 20         # 先用单个 token 粗筛，再对 entry_id 收敛
✅ search "M6-T1" --role user        # 用 --role 收窄到最可能含信息的角色

命中 0 结果时不要改写成"更长更具体"的查询 —— 那是错的方向。
先降级到更短的单个 token，或改用 `list --role` 浏览结构，再挑 entry 读。
```

**B. 代码侧**（更彻底，二选一）：

1. 给 `search` 加 `--regex`（Go RE2），skill 文档同步说明
2. 保持 literal，但在 `Search()` 入口加检测：query 含 `.*|()[]^$\` 时向 stderr 输出提示

```go
// pkg/session/history.go, Search() 入口，query 校验之后
if looksLikeRegex(query) {
    fmt.Fprintf(os.Stderr,
        "提示: search 为字面量子串匹配，检测到可能的正则语法 %q。\n"+
        "      命中 0 结果时请改用更短的单个 token，或改用 list 浏览。\n", query)
}
```

注意：stderr 提示不污染 stdout，`--json` 模式仍可安全用于脚本。

---

### R2: `--max-chars` 文档与实现直接矛盾（SKILL.md 用了"always"）

**代码位置**：`subcommand/history/history.go:100-135`（flag 注册）、`pkg/session/history.go:130-138`

**SKILL.md 原文**（`skills/session-history/SKILL.md`，"Command Reference" 段末）：

> Truncation is always `--max-chars` (all actions); `read` adds `--offset-chars` for paging.

**这句话是错的**。实测：

| action | `--max-chars` | 代码依据 |
|---|---|---|
| `windows` | ❌ 不支持 | flag 仅在 list/read 分支注册 |
| `search` | ❌ 不支持 | 同上 |
| `list` | ✅ max 2000 | `HistoryMaxItemChars` |
| `read` | ✅ max 50000 | `HistoryMaxReadChars` |

**证据**（2 次真实失败）：

```
$ ai history search 'M6-T1' --id ba800e --limit 10 --max-chars 4000
error: flag provided but not defined: -max-chars
（cli 接着 dump 了 30 行 usage；agent 从中也没能直接学到"search 无此 flag"）
```

同样的错误出现在 `ai history windows --id <run> --max-chars 100`。

失败后的 cli 只 dump 整个 usage（30+ 行），agent 需要自己从 `Flags for 'search':` 段落里推断"这一节没有 `--max-chars`"—— 不必要的认知负担。

**改进建议**：

1. **SKILL.md 立即修正**（必须）：

```markdown
`--max-chars` 仅 `list`（默认 400，上限 2000）和 `read`（默认 20000，
上限 50000）支持。`search` / `windows` 没有此 flag —— 它们的输出量由
`--limit` 和全局 40000 字符上限控制。
```

2. **代码侧（推荐）**：让 `search` / `windows` 也接受 `--max-chars`（对匹配摘录做截断）。理由：`search --limit 100` 实测单次可吐 9.4KB，是最不可控输出的 action，给个截断旋钮是合理的。

3. **若短期不改 cli**：错误信息应区分"拼写错误"和"此 action 不支持"：

```
error: --max-chars is not valid for 'search'
       (valid for 'search': --limit, --window, --role, --no-tool, --case-sensitive)
       (note: --max-chars is available on 'list' and 'read')
```

现在的 `flag provided but not defined: -max-chars` 读起来像用户拼错了 flag，不像"这个 action 不支持"。

---

### R3: `windows` 输出的 window_id 被直接喂给 `read --entry`（3 次 not found + 连锁猜测）

**代码位置**：
- 错误抛出点：`pkg/session/history.go:157`、`:274`
- `windows` 输出格式：`subcommand/history/output.go:69`（`formatWindow`）
- `search` 输出格式：`subcommand/history/output.go:97`（`formatSearchResult`）

**输出格式对比** —— 这是歧义的根源：

```go
// output.go:74  formatWindow —— 第一个 token 是 WINDOW id
fmt.Sprintf("%s\tcreated=%s\ttokens_before=%d\titems=%d\n    summary: %s\n", ...)

// output.go:97  formatSearchResult —— 第一个 token 是 ENTRY id
fmt.Sprintf("%s\t%s\twindow=%s\t%s\n    ...", result.EntryID, result.Role, result.WindowID, ...)
```

两者都是 **8 位十六进制、tab 分隔、开头就是 id**，视觉上完全无法区分。`windows` 那行还用了 `key=value` 串接，看起来像"某个字段的值"，而不是"这是一个需要展开的 id"。

**证据**（完整失败链，4 次调用换一条本该写进文档的规则）：

```
# L4146: ai history windows --id 79cf77 | tail -30
1af16d41	created=2026-09-28T09:01:12.424415Z	tokens_before=0	items=335
    summary: ## Current Task (MOST IMPORTANT) ...

# L4147: agent 直接把 1af16d41 当 entry 读
$ ai history read --entry 1af16d41 --id 79cf77
error: history entry "1af16d41" not found

# L4149: agent 猜 entry id 应该是全 UUID 形式
$ ai history read --entry 1af16d41-0000-0000-0000-000000000000 --id 79cf77
error: history entry "1af16d41-0000-0000-0000-000000000000" not found
=== 试 --help
$ ai history read --help    # 到这一步才读到文档
```

同样模式在 `920e9bfb` L187→L188：`windows` 输出的 `374da738` 被当成 entry 传给 `read --entry`。

**统计**：3 次 `not found`，直接导致 6 次工具调用（2 次 not found + UUID 猜测 + `--help` 试探），全部用于获取一条本该在 SKILL.md 的规则。

**根因**：`windows` 输出缺列标签；SKILL.md 缺 workflow 说明（它把 `windows` 和 `search` 在表格里并列，但从未说"windows 给的是 window id，要用 `list --window` 展开，不能直接 `read`"）。

**改进建议**：

**A. `windows` 输出加表头**（最高性价比，`output.go:69` 一行改动）：

```go
// 当前
"%s\tcreated=%s\ttokens_before=%d\titems=%d\n    summary: %s\n"
// 建议
"WINDOW    CREATED                     TOKENS_BEFORE  ITEMS  SUMMARY\n"
```
在 `windows` action 渲染时先打一次表头。实测 `f40d99f8` 正是因为输出无边界才不得不用 `| head -40` / `| tail -30` 试探。

**B. `read --entry` 错误信息带路**（最高杠杆，消除全部连锁失败）：

`ReadItem` 已经持有 `s`，可以调 `ListWindows` 判定该 id 是否是 window id：

```go
// pkg/session/history.go:157
item, ok := s.findHistoryItemLocked(entryID)
if !ok {
    if win, found := s.findHistoryWindowLocked(entryID); found {
        return HistoryItem{}, fmt.Errorf(
            "history entry %q not found.\n"+
            "  提示: 该 id 是一个 window id（压缩代次，%d items）。展开它请用:\n"+
            "    ai history list --id <run> --window %s --oldest-first\n",
            entryID, win.ItemCount, entryID)
    }
    return HistoryItem{}, fmt.Errorf("history entry %q not found", entryID)
}
```

判定条件很确定：8 位 hex + 能在 `historyWindowsLocked()` 里查到。纯 win，零风险。

**C. SKILL.md 增加标准 workflow 段**（放在 "Command Reference" 之后）：

```markdown
## 标准流程：windows → list → read

`windows` 返回的是 **window_id**（压缩代次），不是 entry_id，不能直接喂给 `read`。
只有 `search` 和 `list` 返回的才是 entry_id。

  ai history windows --id X                     # 1. 找相关代次，记下 WINDOW 列
  ai history list --id X --window <W> --oldest-first   # 2. 展开，拿到 entry_id
  ai history read --id X --entry <E>            # 3. 读全文

只想找某段话时跳过 windows，直接 search（search 返回的才是 entry_id）。
```

---

## 🟡 Medium Issues

### R4: 自匹配噪声严重，`--no-tool` 56 次 search 只用了 1 次

**代码位置**：`pkg/session/history.go:320`（`searchItemsLocked`）、`:420`（`filterHistoryItems`）

**证据**（`f40d99f8` L431→L432）：

```
$ ai history search "Successfully wrote" --id d26b12 --window 332c2ef5 --role tool --limit 20
332c2ef5:18	tool	2026-09-28T07:22:18.36Z
    Successfully wrote 536 bytes to .../collatz.ta

a5cb4540	tool	window=332c2ef5	2026-09-28T07:31:28.838Z      ← ⚠️ 自匹配
    …切换到一个新分支 'perf/vm-dispatch-demo'
    7ac776a8	tool	...
    Successfully wrote 3489 bytes to .../vm_demo.c               ← ⚠️ 自匹配
```

`a5cb4540` 是 agent **自己 3 分钟前那次 `search "demo"` 的输出**被记成了 tool 消息，于是被这次搜索命中 —— agent 检索自己的检索结果，排名被污染。

`SKILL.md` 其实提到了这件事，但只是表格 `search` 行下面的一句脚注：

> Note that search scans tool results too — an agent's own earlier search output gets recorded as tool messages and self-matches; pass `--no-tool` to suppress that noise.

**实测 56 次 search 只有 1 次用了 `--no-tool`。**

**为什么没用**：agent 的意图是考古"当时到底运行了什么命令、产出了什么输出"，这正是 SKILL.md 自己强调的"tool messages are the goldmine"。加 `--no-tool` 与 agent 的意图**直接冲突** —— 它有充分理由不加。

**所以问题不在 agent，在默认值。**

**改进建议**：

**A. SKILL.md**（把脚注提升为独立小节，并给出可操作方案）：

```markdown
## 抑制自匹配噪声

每次 `search` 的输出本身会作为 tool 消息落盘，下一次 search 会命中它。
连搜 3 次以上时，前一次的结果会污染后一次的排序。

- 找**结论/决策**（assistant 说了什么）
  → `search ... --no-tool`，通常再配 `--role assistant`
- 找**当时发生了什么**（跑了什么命令、报了什么错）
  → 保留 tool，但务必用 `--role tool` 收窄，并优先用
    `windows` / `list --window` 定位到具体代次，
    避免全库搜索被旧 search 输出淹没
```

**B. 代码侧（根治，让两个诉求同时满足）**：给 history item 打来源标记，与 role 正交：

```go
type HistoryItem struct {
    ...
    Origin string `json:"origin,omitempty"`  // "agent" | "bash"
}
```

`search` 默认排除 `origin=agent` 的 tool 消息。这样"找结论"和"找工具痕迹"不再需要二选一，agent 也不必为 `--no-tool` 做取舍判断。

> 注：这需要能区分"agent 自己的 bash 调用记录"和"真实的历史工具输出"。若 `messages.jsonl` 现有字段无法区分，退一步方案是只按 `toolName` 做粗分类（`grep`/`bash` 这类本身就是 agent 发起的，优先排除）。

---

### R5: UTC 时区警告位置太靠后，agent 仍然踩坑

**代码位置**：`pkg/session/history.go:534`（`timestampFromMillis`）、`output.go:73/86`（两处时间戳渲染）

**SKILL.md 已有警告**，但在文档第 6 节：

> ## Timestamps are UTC
> ...Mind the offset (e.g. UTC+8) when correlating the two — an 8-hour gap is a timezone artifact, not a missing record.

**证据**（`f40d99f8` L491，唯一一次真正失败的 grep）：

```bash
$ ai history list --id d26b12 --window 332c2ef5 --limit 100 --oldest-first --max-chars 1000 \
    | grep -E '08:3[0-9]|08:4[0-9]|08:5[0-9]'
Command exited with error (exit code 1)     # grep 无匹配
```

agent 在找本地时间 08:30–08:59 的记录，但输出是 UTC —— 全部落空。**文档已经警告了，agent 仍然踩了**，因为这条警告在命令发生的地方根本看不见。

**改进建议**：

1. **SKILL.md**：把「Timestamps are UTC」从第 6 节提到 "Command Reference" 正下方，或更好 —— **加到输出示例旁边**：

```markdown
  ai history list --id X --limit 50
  332c2ef5:1	tool	2026-09-28T07:20:54.564Z	chars=26
                                    ↑ 这是 UTC。本地 UTC+8 = 15:20
```

2. **代码侧（根治）**：加 `--local` 标志，或在文本输出里附本地时间列：

```
  332c2ef5:1	tool	2026-09-28T07:20:54.564Z	(2026-09-28 15:20:54 +08)	chars=26
```

归档考古几乎总是要跟本地日志 / CI 时间对齐，让用户自己做 +8 心算没有道理。`--json` 保持 UTC（机器可解析），仅文本模式附本地时间。

3. **关于管道给 `head`/`grep`**：24/56 次 search 被管道裁剪。`search` / `list` 结尾的 `N match(s)`（`output.go:108` `formatSummary`）和 `...[output truncated at 40000 chars]`（`output.go:18`）是判断结果完整性的**唯一信号**，管道给 `head` 就丢了。SKILL.md 补一条：

```markdown
`search` / `list` 结尾的 `N match(s)` 与 `...[output truncated at 40000 chars]`
标记是判断结果完整性的唯一依据。管道给 `head` / `grep` 会丢掉它们 ——
需要收窄时请用 `--limit` / `--role` / `--window`，而不是砍输出。
```

---

## 🟢 Suggestions

### S1: `windows --oldest-first` 在考古场景的价值没被文档点明

`f40d99f8` 为了找最早的路线，做了两次试探：

```bash
ai history windows --id 79cf77 | head -40    # 太长，看不到底
ai history windows --id 79cf77 | tail -30    # 才看到最老的
```

该 session L4145 的 assistant 文本说得很清楚：

> 有了。让我读最早那一页,那里才有最初的路线。

`--oldest-first` 在 SKILL.md 的 flag 表格里有，但从未说什么时候用。**建议**在 "Cross-Session Archaeology" 段加一行：

```markdown
找"最初的决定 / 起点"时用 `windows --oldest-first --limit 100`；
找"最近进展"用默认（newest-first）。
```

（加了 [R3-A](#r3) 的表头后，这条的必要性会降低，但 `--oldest-first` 仍值得点明。）

### S2: 多查询塞进一条 bash 破坏了可归因性

27 次调用把多个 `ai history` 塞进一条 bash。例（`d5ab9a2b` L885）：

```bash
ai history search "known initial dirty set" --id e8e166; ai history search "git status --short" --id e8e166
```

结果：当第一个查询 0 命中时，**无法从 tool result 判断是哪个查询失败的**（本次分析就必须逐条 parse 才定位到 `0 match(s)` 属于哪一个），也无法单独重试。

这与 Claw 自身系统提示的 "Each bash call should do one thing" 冲突，也与 SKILL.md 给的 jq 组合示例（每个 action 独立调用）风格不一致。

**建议** SKILL.md 补一段：

```markdown
不要把多个 `ai history` 查询塞进一条 bash（`search A; search B`）。
多个查询的结果会混在一个 tool result 里，无法归因哪个查询返回 0 命中，
也无法单独重试。批量处理请用 `--json` + jq 循环（见下方示例）——
每个 action 一次调用，输出可寻址。
```

### S3: 2 个 session 加载了技能但从未使用

| session | 规模 | 现象 |
|---|---|---|
| `76dbc137` (tinyactor coverage) | 694 工具调用，4 次 compaction | L977、L1119 两次 `find_skill("session-history", load=true)`，thinking 写 "Reviewing session history"，但**从未调用 `ai history`**，两次都是 load 后立刻转向读文件 |
| `c9e65a60` | 32 工具调用 | L71 加载后只 `ls ~/.ai/` |

`76dbc137` 值得注意：该 session L187 用户说 **"你是 merge main 了么？感觉之前说的测试规则冗余问题又回来了？"** —— 典型的"我们之前说过"。

agent 却用 `git log` / `gh pr view` 去查（见该 session L188–L198），没查自己的历史。

**但要公平地说**：这句也可以靠 `git log` 回答 —— 用户指的是"测试规则冗余"这个**代码状态**，而非对话内容。所以这更像**边界模糊**，不是明确失误。

**建议** SKILL.md 的 "When to Use This Skill" 补判据：

```markdown
判断该查什么：
- 用户在回溯**代码/仓库的当前状态**（"是不是 merge 了""之前那个改动还在吗"）
  → 查 git（`git log` / `gh pr view`），不要查 history
- 用户在回溯**当时的讨论、理由、决定**（"我们之前为什么选 X""你当时说过什么"）
  → 查 history
- 两者都有 → 先 git 确认状态，再用 history 确认"为什么"
```

### S4: `--json` 几乎没用（1/56），但它是唯一可靠的批量路径

`SKILL.md` 给了 jq 组合示例，实际执行里 `--json` 只出现 1 次。而这 1 次恰好是文档没覆盖的场景（`e5c973d5` L341，跨 run 的多 session 考古）。

在 `f40d99f8` 那种连续 44 次调用的重度场景里，`--json` + jq 应该是明显选择：可做 `total_count` 统计、entry 批量 read。**纯文本模式在这个规模下很难受** —— 无法脚本化、无法判断截断、无法批量。

**建议** SKILL.md 的 "Discipline" 段加量化指引：

```markdown
预计要调用 3 次以上 `ai history` 时，改用 `--json` + jq：

  # 批量读
  ai history search "<token>" --id X --json | jq -r '.entry_id' \
    | while read -r e; do ai history read --entry "$e" --id X --json; done

  # 一次看清命中分布在哪些压缩代次
  ai history search "<token>" --id X --json \
    | jq -s 'group_by(.window_id)[] | {window: .[0].window_id, n: length}'

纯文本模式只适合 1–2 次的一次性查询。
```

---

## 总结

### 优先修复

| # | 问题 | 成本 | 收益 | 类型 |
|---|---|---|---|---|
| R3 | `windows` 的 window_id 误当 entry_id | cli 加表头 + 错误信息带路 | **6 次工具调用 → 0** | Code + Doc |
| R1 | `search` 字面量陷阱未警告 | SKILL.md 加 3 段 | 消除一类静默失败 | Doc |
| R2 | `--max-chars` 文档与实现矛盾 | 改 SKILL.md 一句话 | 消除矛盾 | Doc |
| R4 | 自匹配噪声（默认值不合理） | 加 `origin` 标记 | 提升考古信噪比 | Code |
| R5 | UTC 时区警告位置太靠后 | SKILL.md 移位 + `--local` | 根治时区误用 | Doc + Code |

**最高杠杆的单点改动**：`pkg/session/history.go:157` —— `read --entry <8位hex>` 报错时检查该 id 是否是 window id，若是则输出对应的 `list --window` 命令；同时给 `windows` 输出（`output.go:69`）加 `WINDOW` 列标签。这两处合计消除 R3 的全部连锁失败（3 次 not found + UUID 猜测 + `--help` 试探 ≈ 6 次调用），且不改动任何 agent 侧行为。

**其次**：R1 的 SKILL.md 改动应与 R2 一起做 —— 两者都在 "Command Reference" 表格附近，可以一次性重写该段并把 "search 是字面量匹配" 和 "`--max-chars` 仅 list/read 支持" 两条都提到台面上。

### 可选优化

- `search --regex`（根治 R1 的代码侧方案）
- `search` / `windows` 支持 `--max-chars`（R2 的代码侧解法）
- SKILL.md 增加「代码状态 vs 对话内容」判据（S3 的边界）
- 多查询不要塞一条 bash（S2）
- `--local` 时间戳标志（根治 R5）
- `history item` 加 `origin` 字段，区分 agent 调用与历史输出（R4 的根治方案）

### 样本与方法说明

- **扫描范围**：`~/.ai/sessions/*/*/messages.jsonl`，mtime 5 天内，478 个文件
- **命中判定**：assistant 消息中 `toolCall.arguments` 含 `ai history`，或 `find_skill(load=true, name=session-history)`
- **结果配对**：按 `toolCallId` 关联 `toolResult`，逐条检查 exit code 与错误前缀
- **代码核实**：`pkg/session/history.go`（553 行）、`subcommand/history/history.go`（158 行）、`output.go`、`skills/session-history/SKILL.md`（99 行）；R2 的 flag 支持矩阵是实际执行 `ai history <action> --help` 逐个确认的，不是从文档推断
- **局限**：结论基于**文本输出**，未核对 `~/.ai/traces/*.perfetto.json`。若要把 R4（自匹配）的定量影响算准（到底挤掉了多少条真结果），需要做一次 search 排序偏移量的对照实验
- **未覆盖**：本次只分析了 `session-history`。`--id` 解析失败（`run X does not record a session`）在样本中只出现 1 次且是分析者自己触发，未纳入报告