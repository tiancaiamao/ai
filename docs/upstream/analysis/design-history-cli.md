# design-history-cli.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- **D1** `ai history` 采用 skill + CLI 子命令形态；schema 沉入 `pkg/session`；skill 只做触发器 + CLI 说明书（~50 行）（`design-history-cli.md:44-48`）。
- **D2** Session 以 `messages.jsonl` 追加写、树结构 `ID/ParentID`、5 种 entry、compaction 用外部 snapshot（`design-history-cli.md:10-16`）。
- **D3** `RunMeta` 当时**没有** session 字段；`session/new`/`session/load` 可在同一 run 内切 session（`design-history-cli.md:21,25`）。
- **D4** 既有 `send/watch/kill` 的 `ResolveRunID`：显式 ID 精确/前缀匹配；省略按 cwd 找 running run，0 报错、1 选中、多命中列候选（`design-history-cli.md:22-24`）。
- **D5** 已实现状态：新增 `RunMeta.Session`，写入点在 run 创建和 `session/load`，调用时解析保证 `/resume` 后历史跟随（`design-history-cli.md:95-99`）。
- **D6** `ai history` 所有 action 必须显式 `--id`（或 `--session` 逃生门），无 cwd fallback、无 `--latest`，`--id` 命中 done/failed（`design-history-cli.md:82,182`）。
- **D7** 四个 action `windows/list/read/search` 及其 flag 集合；`list --entry` 返回该 entry 与祖先链，省略 `--window` 走当前 leaf→root（`design-history-cli.md:76-87`）。
- **D8** 有界协议：list/search `--limit` 默认 20/上限 100，item 默认 400/上限 2000，read 默认 20000/上限 50000，match 400，全局输出 40000 + 截断标记（`design-history-cli.md:84-89`）。
- **D9** 文本模式首行列头 `WINDOW_ID`/`ENTRY_ID` + `TIMESTAMP(UTC)`，`--json` 不输出；误把 window_id 喂给 `read --entry` 报错时只提示 action + flag，不整条命令（`design-history-cli.md:91,155`）。
- **D10** 查询层 `pkg/session/history.go` 暴露 `ListWindows/ListItems/ReadItem/Search`；查询前强制全量加载；持锁一致视图；snapshot 缺失/损坏 warn+跳；当前 branch 外不支持（`design-history-cli.md:107-111`）。
- **D11** run ID 通过 runtime meta 通道注入一行 `run id: 00028a`（`design-history-cli.md:103`）。
- **D12** search 为字面子串，默认大小写不敏感，`--case-sensitive` 显式开启，范围 = message entry + snapshot（`design-history-cli.md:61-62,87,178`）。
- **D13** skill 位于 `skills/session-history/SKILL.md`，名称确定为 `session-history`（`design-history-cli.md:115,181`）。
- **D14** 边界：`read --entry` offset 超界 → 空 content + exit 0；entry_id 不存在 → 非零退出；flag 解析失败只列本 action flag；search 无命中 → `total_count: 0` + exit 0（`design-history-cli.md:154-157`）。
- **D15** `--window` 不存在 → 明确错误；空 session → 单 window；非 message entry 默认不入 list/search（`design-history-cli.md:161-163`）。
- **D16** 已拍板：大小写开关、--session 逃生门、输出上限、skill 名、寻址收敛为 run id（`design-history-cli.md:178-182`）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 部分准确 | `cmd/ai/main.go:46-47`；`subcommand/history/history.go:23-34`；`skills/session-history/SKILL.md:1-3` | skill + CLI 形态、schema 在 `pkg/session` 均实；skill 实为 144 行 / 10539 字节，远超「~50 行」，内容已扩充为完整 CLI 手册。 |
| D2 | 准确 | `pkg/session/session.go:552,574`；`pkg/session/entries.go:20-24,51-67`；`pkg/session/lazy.go:190-193` | `O_APPEND` 追加、5 种 entry、snapshot 字段与 lazy 解析一致；compaction 语义未改。 |
| D3 | 准确（历史事实） | `subcommand/run/tui/meta.go:37`；`pkg/app/rpc_session_handlers.go:59-61` | 改之前确实无字段；现 `RunMeta` 已有 `Session string`，`session/load` 时刷新——文档 §1.2 与 §4.2 描述的是不同时点，二者均正确。 |
| D4 | 部分准确 | `subcommand/helpers/helpers.go:40-85,89-119` | 原有 `ResolveRunID` 语义保持；history 另用专用解析器，接受 done/failed 且**不**做 cwd fallback（见 D6）。 |
| D5 | 准确 | `subcommand/run/tui/meta.go:37`；`pkg/app/rpc_session_handlers.go:59-61`；`pkg/session/resolve.go:74-100` | `Session` 字段、写入点、调用时按 `run.json` 解析并就位查找 session dir 均实现。 |
| D6 | 准确 | `subcommand/history/history.go:41-98`；`subcommand/history/resolve.go:25-44`；`subcommand/helpers/helpers.go:91-119` | 所有 action 注册 `--id`/`--session`；专用 resolver 不查 cwd；仓库无 `--latest` flag；接受 `done`/`failed`。 |
| D7 | 准确 | `subcommand/history/actions.go:24-126,147-205,211-298`；`pkg/session/history.go:325-353` | 四 action 与 flag、`--entry` 祖先链、省略 `--window` 走 `pathToLeaf` 均实。 |
| D8 | 准确 | `pkg/session/history.go:13-28`；`subcommand/history/output.go:14-19`；`subcommand/history/output.go:120-134` | 全部常量与截断标记字面一致。 |
| D9 | 准确 | `subcommand/history/output.go:20-40`；`pkg/session/history.go:302-308` | 列头与 `--json` 抑制一致；window id 误用提示只给 `list --window <id>`，附 `--id`/`--session` 复用提示，不给完整命令——符合设计意图。 |
| D10 | 准确 | `pkg/session/history.go:100,115,145,174,216,354,417-425` | 四个导出方法、查询前锁与全量加载、snapshot warn+skip、当前 branch 限定均实（注释 `:295` 明说非当前 branch 不可达）。 |
| D11 | 部分准确 | `pkg/agent/llm_stream.go:498-515`；`pkg/agent/runtime_meta.go:83-103` | 注入确实存在且每 turn 在 boundary 冻结；但文本是 `<agent:runtime_state/>` 内的 `run_id: 00028a`，不是文档写的 `run id:`。 |
| D12 | 准确 | `pkg/session/history.go:174-215,354-415`；`subcommand/history/actions.go:250-280` | 子串匹配、默认大小写不敏感、`--case-sensitive`、snapshot 范围均实。 |
| D13 | 准确 | `skills/session-history/SKILL.md:1-144`；`cmd/ai/main.go:46-47` | 路径与名称一致（内容规模见 D1）。 |
| D14 | 准确 | `pkg/session/history.go:145-170`；`subcommand/history/actions.go:147-205`；`subcommand/history/history.go:70-88` | offset 超界返回空 content + exit 0；不存在 id 报 `history entry %q not found` 非零退出；flag 解析失败由 `parseActionFlags` 列本 action flag；无命中 `total_count: 0` + exit 0。 |
| D15 | 准确 | `pkg/session/history.go:100-114,302-323,354-415` | `--window` 不存在报错；空 session 返回 header 单 window；非 message entry 默认过滤。 |
| D16 | 准确 | `subcommand/history/actions.go:250-262`；`subcommand/history/history.go:70-98`；`subcommand/history/resolve.go:25-44`；`subcommand/helpers/helpers.go:91-119` | 五项决策与实现一致。 |

## C. 代码里有、文档没写的重要行为

1. `--session <path>` 是解析顺序的第一优先项，之后才是 `--id`（`subcommand/history/resolve.go:25-44`）；文档只称其为「逃生门」。
2. `ResolveRunIDForHistory` 缺 `--id` 时的错误文案显式提示「pass the run_id from `<agent:runtime_state/>`」，把 run-id 注入与寻址串成闭环（`subcommand/helpers/helpers.go:98-101`）；文档只说「必须显式寻址」。
3. `list` 的总数是**下界估计**：探测页满时 summary 显示 `100+` 而非精确值，代码注释明确提醒（`subcommand/history/actions.go:108-122`；`subcommand/history/output.go:122-134`）。
4. JSON 模式触发全局输出上限时会追加一行 `{"history_truncated":true,...}` 记录（`subcommand/history/output.go:61-63`）。
5. `read --json` 输出**单个 JSON 对象**而非 JSONL 流（`subcommand/history/actions.go:185-192`），与文档「所有 --json 为 JSONL」的泛述略有差别。
6. snapshot 读取失败只打 `slog.Warn("[session] Failed to read history snapshot", ...)` 并跳过（`pkg/session/history.go:417-425`）。
7. run ID 文本在每轮 turn boundary 被冻结进消息前缀，而不是每轮重新生成（`pkg/agent/runtime_meta.go:83-103`；`pkg/agent/llm_stream.go:498-515`）。
8. `sessionDirForRun` 在 `Session` 为绝对路径时直接用、否则按 session 根目录下的 basename 定位（`subcommand/history/resolve.go:74-100`），文档只说「UUID 或目录路径」。
9. `search` 的每条结果都带 `total_count`（`pkg/session/history.go:77-86`），供模型判断是否需翻页。
10. skill 全文含 `windows/list/read/search` 的 JSONL 示例、两跳 `search → read` 范式和排错清单（`skills/session-history/SKILL.md:1-144`），实际是操作手册而非单纯触发器。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1/D6/D7 | `ai history` 四 action + 有界输出（`cmd/ai/main.go:46-47`；`pkg/session/history.go:100-174`） | 明确 deferred：`docs/design.md:378,513` 写「不做 `ai history`」，CLI 无 history 子命令 | 缺失 |
| D2 | append-only JSONL + snapshot（`pkg/session/session.go:552,574`） | 有 WAL/会话：`modules/session.ta`、`modules/ctl/types.ta:46`；无等价 entry 树/snapshot 查询层 | 行为不同 |
| D9/D12 | `entry_id` 自寻址 + 两跳引用（`pkg/session/history.go:302-308`；`skills/session-history/SKILL.md`） | compact 提示文本提及 `session-history` skill（`modules/context/compact.ta:15`），但没有可调用的 skill/CLI | 行为不同 |
| D11 | `run_id:` 随 runtime state 注入（`pkg/agent/llm_stream.go:498-515`） | ai6 会话持有 `session_id`（`modules/ctl/types.ta:46,155-166`）；未找到等价 run-id 文本注入 | 缺失 |
| D3/D5 | `RunMeta.Session` 跟随 `/resume`（`subcommand/run/tui/meta.go:37`；`subcommand/history/resolve.go:74-100`） | 未实现（ai6 无 run.json 的 Session 字段写入链） | 缺失 |
| D13 | skill 入仓随项目分发（`skills/session-history/SKILL.md`） | 未实现：`find_skill`/`skills` 属发现机制（`modules/tools/skills.ta`），无 session-history skill | 缺失 |

## E. 建议

- **D2/D8/D9/D10/D14/D15**：纳入设计 —— 有界导航协议、错误语义、snapshot 容错与 JSONL schema 是可直接迁移的行为合同。
- **D5/D6/D7/D1**：修正后纳入 —— 若要做，按当前代码（`RunMeta.Session`、专用 resolver、四 action）写，不照抄文档「cwd fallback / ~50 行 skill」等过时描述。
- **D11**：修正后纳入 —— 采用 `<agent:runtime_state/>` / `run_id:` 的真实格式；ai6 若另选文本需显式登记偏离。
- **C2-C10**：纳入设计 —— 探测分页下界 `100+`、truncated 记录、window id 误用提示等细节值得进验收向量。
- **D1/D3 的过时部分**：丢弃（以代码为准）——「skill ~50 行」与「RunMeta 无 session」均为改前状态。
- **D13 + 整条 CLI 路径**：待定 —— ai6 `docs/design.md:378,513` 已明确 deferred，是否解禁需用户决定。

## F. 需要用户拍板的问题

1. ai6 保持 `ai history` deferred，还是在后续批次解禁并实现 L2 场景？
2. 若实现，寻址是否严格只用 `--id`/`--session`（原版当前行为），还是恢复 cwd 自动选择？
3. ai6 是否要照搬 snapshot + entry 树 schema，还是用现有 WAL 另设查询层（会偏离原版 schema）？
4. run ID 注入文本采用原版 `<agent:runtime_state/>` / `run_id:`，还是 ai6 自定义？
5. 是否要把 `session-history` 作为入仓 skill 随 ai6 分发（原版 144 行手册），还是只做 CLI 文档？