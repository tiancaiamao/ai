# history-cli —— 历史检索命令与 session-history skill（设计契约，P1 延后）

> **来源**：`docs/upstream/top/design-history-cli.md`、`docs/upstream/top/session-history-skill-review.md`（原版 ai @ `ae5b307`），核实见
> `docs/upstream/analysis/design-history-cli.md`、`docs/upstream/analysis/session-history-skill-review.md`；
> 决定依据见 `docs/upstream/DECISIONS.md`（Q4 线性 WAL + 原版兼容外壳、Q5 目录/CWD、Q6 archived 分页、Q11 延后；
> 附加 `/resume` 必做）。
>
> 本文件是**契约**：写命令面、输出形状、寻址协议与错误路径，不写实现。
> **P1 可以延后实现**（Q11），但归档/快照必须按 `docs/design/session-and-resume.md` §6 落盘，否则将来补命令时无数据可读。
> 会话目录与 entry 格式只引用 `session-and-resume.md §2–§7`，不在此重复；运行时协议见 `architecture.md §4`。
> 有意偏离集中在 §7，并同步登记 `tests/ORIGIN.md`。

---

## 1. 不变量（违反即为 bug）

| # | 不变量 | 原版锚点 |
|---|---|---|
| H1 | **`ai history` 是只读导航层**：查询只读 session 链、快照与归档，不触发 compaction、不改 WAL、不切换 session、不产生 agent turn。 | `pkg/session/history.go:100,115,145,174,216`；`design-history-cli.md:63-72`（D3/D5） |
| H2 | **所有 action 必须显式寻址**：`--id <run-id|prefix>` 或 `--session <path>`；没有 cwd 自动选择、没有 `--latest`。`--id` 命中 `running` / `done` / `failed` run；显式 ID 精确匹配优先、再前缀匹配，歧义报错并列候选。 | `subcommand/history/history.go:41-98`；`subcommand/history/resolve.go:25-44`；`subcommand/helpers/helpers.go:91-119` |
| H3 | **run → session 在调用时解析**：`run.json` 的 `Session` 字段指向 session UUID 或目录；`/resume` 切换时刷新该字段，因此历史视图自动跟随当前 session。 | `subcommand/run/tui/meta.go:37`；`pkg/app/rpc_session_handlers.go:59-61`；`subcommand/history/resolve.go:74-100` |
| H4 | **输出有界且自描述**：`list/search --limit` 默认 20 / 上限 100，`list --max-chars` 默认 400 / 上限 2000，`read --max-chars` 默认 20000 / 上限 50000，`search` 摘录 ≤400，单次调用总量 40000 字符 + 截断标记。超出必须给总数与标记，不能静默截断。 | `pkg/session/history.go:13-28`；`subcommand/history/output.go:14-19,120-134`；`subcommand/history/actions.go:108-122` |
| H5 | **window id 与 entry id 是两种 id**：首个 window 的 id 是 session header id，其后是 compaction entry id；两者都不是可 `read` 的 message。误把 window id 交给 `read --entry` 必须报错并指出正确 flag，而不是只说 not found。 | `subcommand/history/output.go:20-40,74-82`；`pkg/session/history.go:302-308` |
| H6 | **`search` 是字面子串匹配**：默认大小写不敏感，`--case-sensitive` 显式开启；无正则、无多词 AND。query 长度 1..1000 rune；0 命中是合法结果（`total_count: 0` + exit 0），每条结果自带 `total_count` 供判断是否需要翻页。 | `pkg/session/history.go:174-215,354-415`；`subcommand/history/actions.go:256-258,279-297`；`session-history-skill-review.md:39-63` |
| H7 | **检索范围覆盖被压缩内容**：message entry + 每个 compaction snapshot + `compactions/archived_NNNNN.jsonl` 归档页；查询前确保全量加载（处理 lazy），非当前 leaf→root 路径不可达。 | `pkg/session/history.go:100,182-196,295,354-415`；`pkg/compact/compact.go:593-627`；`design-history-cli.md:61-62` |
| H8 | **单次查询是一致视图**：持 session 锁遍历；snapshot 缺失/损坏只 `warn` + 跳过该 snapshot，其余结果照常返回，不把整个查询变成错误。 | `pkg/session/history.go:115,145,216,417-425` |
| H9 | **JSON 形状稳定**：`windows` / `list` / `search` 的 `--json` 是一行一个 JSON 对象（JSONL），`read --json` 是**单个 JSON 对象**；表头/摘要只出现在文本模式；诊断与警告走 stderr；触发全局上限时 JSONL 追加 `{"history_truncated":true,...}`。 | `subcommand/history/actions.go:185-192`；`subcommand/history/output.go:20-40,61-63`；`design-history-cli.md:91` |
| H10 | **run ID 由 runtime state 提供并冻结**：模型可见文本是 `<agent:runtime_state/>` 内的 `run_id: <6-hex>`；该快照在 turn boundary 作为持久化 user 消息冻结，内容只依赖环境身份，不在每轮重生成（否则前缀缓存失效）。 | `pkg/agent/llm_stream.go:498-515`；`pkg/agent/runtime_meta.go:83-103`；`pkg/agent/loop.go:155-166` |
| H11 | **skill 是触发器 + CLI 手册，不承载存储 schema**：`session-history` skill 说明何时用、怎么两跳定位、边界与排错；快照格式/树结构知识封装在 CLI 后面。 | `skills/session-history/SKILL.md:1-144`；`design-history-cli.md:44-48,115,181` |

## 2. 命令面（方法面与参数）

上游四个 action 与 flag 集合逐字对齐（`design-history-cli.md:76-87`；`subcommand/history/actions.go:24-126,147-205,211-298`）：

```
ai history windows --id <run-id|prefix> [--limit N] [--oldest-first] [--json]
ai history list   --id <run-id|prefix> [--window <window-id>] [--role user|assistant|tool|system|developer]
                  [--no-tool] [--entry <entry-id>] [--limit N] [--max-chars N] [--oldest-first] [--json]
ai history read   --entry <entry-id> [--offset-chars N] [--max-chars N] --id <run-id|prefix> [--json]
ai history search <query> --id <run-id|prefix> [--window <window-id>] [--role ...] [--limit N]
                  [--no-tool] [--case-sensitive] [--json]
```

| action | 语义 | 字段（JSON 模式） | 有界参数 |
|---|---|---|---|
| `windows` | 列 compaction 代际；默认新→旧，空 session 返回 header 单 window | `window_id`、`created_at`、`tokens_before`、`item_count`、`summary_preview`（≤200 chars） | `--limit` 20/100 |
| `list` | 列某 window 内 items；`--entry` 返回该 entry 与祖先链；省略 `--window` 走当前 leaf→root | `entry_id`、`role`、`window_id`、`timestamp`、`content`、`total_chars`、`tool_name?` | `--limit` 20/100；`--max-chars` 400/2000 |
| `read` | 按 `entry_id` 读全量，字符级分页 | `entry_id`、`role`、`window_id`、`timestamp`、`content`、`total_chars` | `--max-chars` 20000/50000；offset 超界返回空 content |
| `search` | 字面子串检索 message + snapshot + 归档；两跳定位用 | `entry_id`、`role`、`window_id`、`timestamp`、`match`（≤400 chars 摘录）、`total_count` | query 1..1000；`--limit` 20/100 |

`--json` 的形状示例（字段名逐字，示例值仅示意；`design-history-cli.md:61-62`、`subcommand/history/output.go:74-82`）：

```json
{"window_id":"<session-header-id>","created_at":"<UTC>","tokens_before":0,
 "item_count":42,"summary_preview":"..."}
{"entry_id":"<short-hex>","role":"user","window_id":"<header-id>",
 "timestamp":"<UTC>","match":"... before auth bug ...","total_count":37}
{"entry_id":"<short-hex>","role":"assistant","window_id":"<header-id>",
 "timestamp":"<UTC>","content":"...","total_chars":1234}
```

`read --json` 输出**一个对象**，不是上述 JSONL 流（`subcommand/history/actions.go:185-192`）：

```json
{"entry_id":"<short-hex>","role":"user","window_id":"<header-id>",
 "timestamp":"<UTC>","content":"...","total_chars":1234}
```

flag 支持矩阵（`subcommand/history/actions.go:24-126,147-205,211-298`；`session-history-skill-review.md:118-135`）：

| flag | windows | list | read | search |
|---|---|---|---|---|
| `--id` / `--session` | ✓ | ✓ | ✓ | ✓ |
| `--json` | ✓ | ✓ | ✓ | ✓ |
| `--limit` / `--oldest-first` | ✓ | ✓ | — | ✓（无 `--oldest-first`） |
| `--window` | — | ✓ | — | ✓ |
| `--role` / `--no-tool` | — | ✓ | — | ✓ |
| `--entry` | — | ✓ | ✓（必填） | — |
| `--max-chars` | — | ✓ | ✓ | — |
| `--offset-chars` | — | — | ✓ | — |
| `--case-sensitive` | — | — | — | ✓ |

补充事实（不是可忽略的细节）：

- `--session <path>` 优先级**高于** `--id`；逃生门直接指向 session 目录，越过 run 解析（`subcommand/history/resolve.go:25-44`）。
- `--max-chars` 仅 `list` / `read` 接受；`windows` / `search` 传了该 flag 必须报「本 action 可用 flag」清单，而不是 dump 全局 usage（`subcommand/history/history.go:64-91`）。
- 文本模式首行是列头：`WINDOW_ID` / `ENTRY_ID` 与 `TIMESTAMP(UTC)`；`--json` 不输出列头（`subcommand/history/output.go:74-82`）。
- `list` 的总数是**下界估计**：探测页满时 summary 显示 `100+`，不是精确值（`subcommand/history/actions.go:108-122`）。
- 未加引号的多词 query 由 `strings.Join(positional, " ")` 合成，仍按整串字面匹配（`subcommand/history/actions.go:256-258`）。
- 非 message entry（compaction / session_info / `branch_summary`）默认不进 `list` / `search`；compaction summary 的 `--role system` 观察是原版可选实现，非既有契约（`design-history-cli.md:161-163`）。

## 3. 与归档文件的关系（存储侧硬前提）

- 原版压缩把旧消息写入 `compactions/archived_NNNNN.jsonl`（5 位递增序号，分页大小见 `pkg/compact/compact.go:593-627`），
  compaction entry 另有 `compaction_<entryID>.jsonl` 快照保存压缩后消息（`pkg/session/session.go:206-223`）。
- 检索的「考古能力」前提是压缩前消息**确实落盘**：`pkg/session/history.go:182-196` 会确保旧窗口从 `compactions/*.jsonl` 加载，
  否则 `search` 只能看见当前窗口。
- ai6 的对应文件由 `docs/design/session-and-resume.md` §2/§6 定义：快照文件名带 entry ID、归档分页 `archived_NNNNN.jsonl`、
  两者都随 `messages.jsonl` 的 append-only entry 引用。**命令可延后，落盘不可延后**（Q6/Q11）。
- ai6 是有意线性链：无 entry 树、无 `leafID`、无 `branch_summary`（DECISIONS 附加约束）。因此原版「非当前 branch 不支持」
  （`pkg/session/history.go:295`）在 ai6 退化为「只有线性前缀可达」；不要为本命令重新引入树语义。
- session 目录按 git 根 sanitize、`meta.json.currentWorkdir` 在 `/resume` 时恢复（`session-and-resume.md §2/§4`），
  检索只消费结果，不负责恢复 CWD——那是 `session/load` 的职责（`architecture.md I5`）。

一次典型的读取链路（只描述可观察数据流，不规定实现）：

1. compaction 前：旧消息按 `messages.jsonl` 顺序追加，带 entry ID / 时间戳（`session-and-resume.md §3`）。
2. compaction：主链只追加一条 compaction entry（含 summary + snapshotRef），
   被压缩消息写入 `archived_<NNNNN>.jsonl`，压缩后消息写入 `compaction_<entryID>.jsonl`
   （`pkg/session/session.go:206-223`；`pkg/compact/compact.go:593-627`）。
3. 查询：`--id` 解析到 run 的 `Session` → 定位目录 → 强制全量加载 → 从线性前缀收集 message 与代际 →
   读 snapshot/归档补回旧消息 → 过滤（`--role` / `--no-tool`）→ 子串匹配 → 摘录与分页（`pkg/session/history.go:100-215,354-415`）。
4. 输出：文本模式带列头与完整性摘要；JSON 模式每行一对象，诊断走 stderr
   （`subcommand/history/output.go:20-40,61-63,74-82,120-134`）。

因此「压缩后不可召回」不是可接受退化：若 ai6 不写归档，skill 的任何考古流程都无数据可读。
`docs/modules/05-context.md` 现有「history 不可召回」描述与新契约冲突，应以 Q6/Q11 + `session-and-resume.md §6` 为准，
并在实现轮次同步修正模块文档（本批次不改 `docs/modules/**`）。

## 4. 与 session-history skill 的配合契约

skill 在 `skills/session-history/SKILL.md:1-144`；上游设计稿写的「~50 行」是改前计划，**不是现行事实**（analysis D1）。

| skill 说什么 | CLI 提供什么 |
|---|---|
| 什么时候用：用户说「之前/我们说过」而 live window 没有；compact 后要恢复细节；核实实际发生而非依赖摘要 | 四个 action 稳定可用；只读，不污染会话 |
| 从 `<agent:runtime_state/>` 读 `run_id`，必须显式 `--id`；无 cwd fallback；done/failed 也能查 | `--id` 精确/前缀解析、歧义候选列表；`--session` 逃生门 |
| 标准流程 `windows → list --window → read --entry`；找短语直接 `search → read` 两跳 | entry/window id 分列、`--entry` 祖先链、字符级分页 |
| `search` 是字面子串；0 命中应改短单词、加 `--role`，而不是加长 query | 大小写开关、role/no-tool 过滤、`total_count`、0 命中 exit 0 |
| window id 不是 entry id；时间列是 UTC；输出有界，末尾有完整性标记 | 列头消歧、误用提示、全局 40000 上限与 `history_truncated` 记录 |
| `--json` 可配 jq 批量处理 | JSONL（read 例外为单对象）、stdout 只有数据、stderr 只有诊断 |

skill **不**描述 `messages.jsonl` / snapshot / ParentID 树等 schema；schema 变化不得迫使 skill 改文本（`design-history-cli.md:44-48`）。

标准两跳（`skills/session-history/SKILL.md:65-84`，示例命令仅示意）：

```
ai history search "auth bug" --id cbbcf4 --limit 20   # 拿 entry_id / total_count / window_id
ai history read --id cbbcf4 --entry <entry_id>         # 按字符分页读全文
```

结构浏览（`skills/session-history/SKILL.md:65-84`；`subcommand/history/actions.go:29-31,71-80`）：

```
ai history windows --id cbbcf4                         # WINDOW_ID + UTC + item_count
ai history list --id cbbcf4 --window <W> --oldest-first --no-tool
ai history read --id cbbcf4 --entry <E> --offset-chars 20000 --max-chars 20000
```

skill 的两条纪律必须能被 CLI 支撑：**0 命中不要加长 query**（因为匹配是字面子串，`skills/session-history/SKILL.md:44-57`）；
**不要盲目加大 `--limit`**（上限与 `total_count` 已给出是否需要翻页，`design-history-cli.md:84-89`）。

## 5. 错误与边界路径

| 场景 | 契约行为 | 锚点 |
|---|---|---|
| `read --entry` offset 超界 | 空 `content` + `total_chars`，exit 0（「到头了」合法） | `pkg/session/history.go:145-170`；`subcommand/history/actions.go:147-205` |
| `entry_id` 不存在 | 明确错误 + 非零退出，不静默空返回 | `subcommand/history/history.go:70-88` |
| 把 `window_id` 喂给 `read --entry` | 错误指出该用 `list --window`，并提示保留原 `--id`/`--session`；不给缺寻址 flag 的整条命令 | `pkg/session/history.go:302-308`；`subcommand/history/output.go:74-82` |
| flag 拼写错或不属于该 action | 只列该 action 注册的 flag（从 FlagSet 读回）+ 指向 `ai history help` | `subcommand/history/history.go:64-91` |
| `search` 0 命中 | 空结果 + `total_count: 0` + exit 0 | `subcommand/history/actions.go:279-297` |
| `--window` 不存在 | 明确错误 | `pkg/session/history.go:100-114` |
| snapshot 缺失/损坏 | stderr warn + 跳过该 snapshot，不影响其他命中 | `pkg/session/history.go:417-425` |
| 查询期间并发 compaction | 持锁，单次调用一致视图 | `pkg/session/history.go:115,145,216` |
| run.json 缺 `Session`（旧 run） | 明确错误并提示用 `--session <path>` | `design-history-cli.md:163`；`subcommand/history/resolve.go:74-100` |
| run ID 歧义 / 不存在 | 非零退出 + bounded 候选列表或明确错误 | `subcommand/helpers/helpers.go:91-119` |

退出码契约（`subcommand/history/history.go:70-98`；`subcommand/history/actions.go:279-297`）：

| 退出码 | 含义 |
|---|---|
| 0 | 正常完成；包括 0 命中、`read` offset 超界、单条截断（有标记） |
| 1 | 参数/寻址/entry 不存在/window 不存在/query 越界等调用方错误 |
| 非零（具体值由 CLI 统一） | 目标 session 或 snapshot 无法解析到可查询状态 |

截断标记与完整性信号（`subcommand/history/output.go:14-19,61-63,120-134`）：

- 单条内容：`…[truncated, N chars total]`，N 为原始字符数，不是输出长度。
- 全局：`…[output truncated at 40000 chars, refine your query]`；JSON 模式改为追加
  `{"history_truncated":true,...}`，保证 stdout 仍是合法 JSONL。
- 摘要 `showing x of y` 区分「已展示」与「命中总数」；`list` 的 `100+` 是下界估计，不是精确计数。
- 这些标记是调用方判断「是否还要翻页」的唯一依据；管道到 `head` / `grep` 会丢掉它们，属于调用方责任（`session-history-skill-review.md:365-372`）。

上游验收场景（`design-history-cli.md:130-157`，作为契约的输入，不作为实现方案）：

- **跨 compact 边界**：(1) compact 前的短语可被 `search` 命中，字段来自 snapshot；
  (2) `read` 的 `total_chars` 与分页拼接一致；(3) `windows` 至少两个代际，
  `tokens_before` / `item_count` / `summary_preview` 与内容吻合。
- **run-id 寻址与跟随**：(4) 同 cwd 两个 run 各看各的 session，省略 `--id` 报错；
  (5) `/resume` 后查询跟随切换后的 session；(6) 不存在/歧义 ID 非零退出，`done` run 仍可查。
- **有界输出**：(7) 100+ 命中默认回 20 条，`--limit 200` 钳制到 100；
  (8) 超长消息按 `--max-chars` 截断并带标记；(9) `--json` 下 stdout 可被 `jq` 解析，诊断只在 stderr。

这些场景与 §6 的 O1–O20 是同一批行为的不同粒度表述；向量拆分与来源登记按 `test-strategy.md §5` 执行。

## 6. 可观察行为（验收向量来源）

| # | 可观察行为 | 观察方式 |
|---|---|---|
| O1 | 跨 compact 后 `search "compact 前短语" --id R` 返回的 `entry_id`/`role`/摘录属于归档内容 | 构造含归档页的 session + CLI 输出 |
| O2 | `read --entry <O1 的 id>` 返回全文，`total_chars` 与实际一致；`--offset-chars`/`--max-chars` 翻页拼接等于全文 | 两次分页输出拼接断言 |
| O3 | `windows` 列出 ≥2 代际，默认新→旧；`--oldest-first` 反转；空 session 只有 1 个 window | CLI 输出 |
| O4 | 同 cwd 两个 run A/B：`--id A` 与 `--id B` 看到不同 session；省略 `--id` 报错 | 并发 run + CLI |
| O5 | run A 内 `/resume` 切 session 后，`--id A` 立即看到切换后的代际 | `/resume` 后查询 |
| O6 | `--id` 命中 done/failed run；不存在 ID / 歧义前缀非零退出 | CLI exit code + stderr |
| O7 | `search` 100+ 命中默认只回 20 条，`total_count` 为全量，`--limit 200` 被钳制到 100 | CLI JSON 输出 |
| O8 | 长消息 `list` 截断带 `…[truncated, N chars total]`；全局超 40000 时有截断标记/记录 | 文本与 `--json` 两种模式 |
| O9 | 把 `WINDOW_ID` 喂给 `read --entry`：错误含 `list --window`，不是裸 not found | CLI stderr |
| O10 | `windows`/`search` 传 `--max-chars` 报错且只列本 action flag | CLI stderr |
| O11 | `search "a.b"` 把 `.` 当月字面量；`--case-sensitive` 改变命中数 | 两个 query 对比 |
| O12 | `read --json` 是单个 JSON 对象；其他 action 的 `--json` 每行一个对象，列头缺席 | stdout 逐行 JSON 解析 |
| O13 | 归档 snapshot 被人为损坏时仍返回其他命中，stderr 有 warn | 删/改一个 snapshot 后查询 |
| O14 | skill 文本只含 action/flag/流程，不含 `messages.jsonl` schema 说明 | skill 文本断言 |
| O15 | `--id` 为唯一前缀时能解析，歧义前缀列出候选并不猜测 | CLI stderr + exit code |
| O16 | `--session` 与 `--id` 同时给出时以 `--session` 为准 | 两个不同 session 对照查询 |
| O17 | `search` 多词未加引号时按整串字面匹配（不是 AND），`--case-sensitive` 改变命中 | query 对比 |
| O18 | `list --entry <E>` 返回该 entry 与祖先链，`--no-tool` 只移除 tool result | JSON 字段序列断言 |
| O19 | 查询期间并发 compaction 时单次调用结果自洽（不出现半截代际） | 并发触发 compaction + 查询 |
| O20 | 归档页缺失时 `search` 只返回当前窗口内容且 stderr 有 warn，非零退出不是唯一合法结果 | 删除归档页后查询 |

上述向量是后续测试向量的来源；每条入库时必须写明来源类型与原版锚点（见 `test-strategy.md §5`、`tests/ORIGIN.md`）。

## 7. 有意偏离（同步 `tests/ORIGIN.md`）

| # | 偏离 | 理由 |
|---|---|---|
| A1 | **P1 延后**：ai6 当前不提供 `ai history` 与 `session-history` skill，只保留本契约与归档落盘义务 | Q11 默认延后；`docs/design.md:378,513` 已记 deferred，不能把「不做」写成「等价」 |
| A2 | **线性 WAL 取代 entry 树**：无 `parentId` 树遍历、`leafID`、`branch_summary`、`ForkSessionFrom`；`windows` 语义改为线性代际 | 用户决定不做 fork/rewind（DECISIONS 附加约束）；存储细节见 `session-and-resume.md §9 A1` |
| A3 | run ID 文本采用代码事实 `<agent:runtime_state/>` / `run_id:`，**不**采用上游设计稿的 `run id:` | 上游文档已过时（`design-history-cli.md:103` vs `pkg/agent/llm_stream.go:498-515`）；照抄会破坏注入闭环 |
| A4 | 不实现 `--local` 时间戳列、`origin` 字段、inline `[id:]` 注入 | 均为评审建议或原版未实现（`session-history-skill-review.md:328-363,312-322`；`design-history-cli.md:147-151`），且 inline id 触及前缀缓存硬指标 |
| A5 | 归档文件落 `~/.ai` 会话根目录（与原版共用） | `session-and-resume.md §9 A6`：共用 base 后原版 `ai history` 可直接检索 ai6 会话的 `archived_*.jsonl` |
| A6 | skill 若在 ai6 落地，以「触发器 + CLI 手册」为目标，不照搬 144 行全文 | schema 变化不应迫使 skill 改文本；内容规模以可用性为准（上游 D1 的 ~50 行是过时计划） |

## 8. 当前实现缺口（2026-11-27，供实现轮次排期）

| 缺口 | ai6 现状锚点 |
|---|---|
| CLI 无 `history` 子命令，usage 只列 `serve/watch/send/kill/ls/acp` | `src/main.ta:44-45` |
| 无 run → session 映射（无 `RunMeta.Session` 等价字段） | `modules/ctl/types.ta:46,155-166` |
| 压缩提示文案引用 `session-history` skill / `ai history`，但无可调用对象 | `modules/context/compact.ta:15` |
| 无 `archived_NNNNN.jsonl` 分页（H7 的数据前提缺失） | 未实现；见 `docs/design/session-and-resume.md §10` |
| 快照命名 `snapshot-<seq>.json`，非 `compaction_<entryID>.jsonl` | `modules/session/actor.ta:180-208` |
| 无 `run_id:` 注入，也无 runtime state 冻结消息 | `modules/agent/loop.ta`（无对应符号）；`docs/modules/06-agent.md` 无运行时状态条目 |
| 无 skill 入仓（`find_skill` 只是发现机制） | `modules/tools/skills.ta`；`docs/modules/03-tools.md §5` |
| 无有界输出/列头/truncated 记录这类 CLI 输出契约 | `src/main.ta` 的 CLI 输出路径；`tests/` 无 history 向量 |

> 缺口只记事实；是否解禁 Q11 与实现顺序由实现轮次任务书决定。
> 归档落盘属 Q6 范围（见 `session-and-resume.md §10`），不随本命令一起延后。
>
> 解禁时必须同时具备三件事，缺一不可：`archived_*.jsonl` / 快照落盘（H7）、
> run → session 映射与 `run_id:` 注入（H2/H3/H10）、skill 入仓（H11）。
> 只实现 CLI 而不实现前两者，会得到「命令可用但永远搜不到压缩前内容」的自洽假象——
> 这正是 `test-strategy.md` 所禁止的「自洽但不等价」。