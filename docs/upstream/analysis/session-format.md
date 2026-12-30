# session-format.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- D1 `messages.jsonl` 追加写、已有行不原地修改（session-format.md:7）。
- D2 entry 用 `parentId` 组成树，当前分支尖端是 `leafID`（session-format.md:8，247-257）。
- D3 crash-safe；`AgentState` 在 compaction 后持久化以便快速恢复（session-format.md:9）。
- D4 大 session 可从 compaction snapshot 恢复，或只加载近期消息（session-format.md:10）。
- D5 目录 `~/.ai/sessions/--<sanitized-path>--/<uuid>/{messages.jsonl,compactions/compaction_<id>.jsonl,meta.json}`（session-format.md:12-27）。
- D6 session 顶层目录名由创建时工作目录生成；`/`、反斜杠、冒号替换为 `-`（session-format.md:29-36）。
- D7 每行公共字段 `type`/`id`/`parentId`/`timestamp`，timestamp 为 RFC3339Nano（session-format.md:40-49）。
- D8 entry 类型常量恰为 `session`/`message`/`compaction`/`branch_summary`/`session_info`（session-format.md:51-60）。
- D9 首行是唯一 `session` header，字段含 `version=1`、`id`、`cwd`、`gitCommit`、`gitVersion`（session-format.md:61-85）。
- D10 fork 时 header 的 `parentSession` 是父 session UUID（session-format.md:77-80，263-264）。
- D11 header 的 `lastCompactionId` 是最近一次 compaction 的 entry ID（session-format.md:80，331-332）。
- D12 message 形如 `{role:"user"|"assistant"|"tool", content:[{type:"text"}], toolCalls:[{id,type,function:{name,arguments}}], toolCallId}`（session-format.md:87-149）。
- D13 compaction entry 带 `snapshotRef`/`summary`/`firstKeptEntryId`/`tokensBefore`，压缩后消息存外部 snapshot（session-format.md:151-173）。
- D14 `snapshotRef` 为空的旧 session 用 `summary` + `firstKeptEntryId` 重建（session-format.md:173）。
- D15 summary 在回放时转成 synthetic user message，放在回放消息集开头（session-format.md:175-183）。
- D16 `branch_summary` 回放为带固定前缀的 synthetic user message（session-format.md:185-207）。
- D17 `session_info` entry 存 name/title（session-format.md:209-222）。
- D18 `SessionEntry` 结构体字段为 `Type/ID/ParentID/Timestamp/Message/SnapshotRef/Summary/FirstKeptEntryID/TokensBefore/FromID/Name/Title`（session-format.md:224-245）。
- D19 fork：新 UUID 目录、复制 root→fork point 的 entry、写 `parentSession`、追加 `session_info`、新消息写自己的 JSONL、原 session 不改（session-format.md:261-269）。
- D20 加载：读全部 entry → 从 `leafID` 回溯 → 找最近 compaction → 用 snapshot 或 legacy 重建 → 追加后续 entry（session-format.md:273-282）。
- D21 `LoadSession` 自动 lazy load，失败回退 full load；从文件尾向前扫找最近 compaction，只读其后的 entry（session-format.md:284-294）。
- D22 lazy 的 pre-compaction 消息以新生成 ID 的 synthetic entry 存在；`get_tree`/`get_fork_messages`/`rewind`/`fork` 先调 `EnsureFullyLoaded()`，且只发生一次（session-format.md:296-305）。
- D23 `leafID=nil` 表示第一条 entry 之前，`pathToLeaf`/`getBranchLocked` 返回空路径（session-format.md:306-308）。
- D24 `AgentState` 只在内存；token/turn 数每回合从消息重算；唯一不可推导的 CWD 存 `meta.json`（session-format.md:310-314）。
- D25 崩溃恢复：`GetMessages()` + `meta.json` 的 `CurrentWorkdir` 后继续（session-format.md:318-324）。
- D26 compaction 持久化三步：保存 snapshot → 追加 compaction entry → 更新 header `lastCompactionId`（session-format.md:326-334）。
- D27 `meta.json` 字段为 id/name/title/createdAt/updatedAt/messageCount/workspace/currentWorkdir（session-format.md:336-352）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 部分准确 | `pkg/session/session.go:574` | 常规写入是 `O_APPEND`+`fsync`；但首次 flush、legacy 迁移与 fork 会整文件 tmp rename 重写（`session.go:182,588-634`）。 |
| D2 | 准确 | `pkg/session/entries.go:123-149` | `ParentID` 链回溯到 root，`leafID` 指向当前尖端；`session.go:309-324` 可改/清空。 |
| D3 | 与代码冲突 | `pkg/session/lazy.go:255-269`, `pkg/agent/runtime_meta.go:18-30` | crash-safe 部分成立；`AgentState` 没有持久化，token/turn/CWD 在内存中重算/注入。 |
| D4 | 准确 | `pkg/session/session.go:83-90`, `pkg/session/lazy.go:19-70` | `LoadSession` 先 lazy，失败回退 full。 |
| D5 | 部分准确 | `pkg/session/session.go:785-797`, `pkg/session/session.go:206-223` | UUID 目录、`messages.jsonl`、`meta.json`、snapshot 目录均存在；snapshot 实际名为 `compaction_<entry-id>.jsonl`，另有 `.lock`/`toolout`/`archived_*`。 |
| D6 | 部分准确 | `pkg/session/session.go:815-824`, `pkg/session/session.go:800-813` | 分隔符替换规则一致；输入是 git 仓库根而不是“创建时 cwd”，以跨 worktree 共享 session。 |
| D7 | 准确 | `pkg/session/entries.go:52-55`, `pkg/session/session.go:114` | 字段与 `RFC3339Nano` 格式一致；`parentId` 可为 null。 |
| D8 | 准确 | `pkg/session/entries.go:17-24` | 五个常量逐字一致。 |
| D9 | 准确 | `pkg/session/entries.go:33-47,253-263`, `pkg/session/session.go:599-617`, `pkg/session/session.go:814-824` | 首行 header、版本 1、cwd/git 信息均实现。 |
| D10 | 与代码冲突 | `pkg/session/manager.go:141` | `newSess.header.ParentSession = source.GetPath()`，存的是源 `messages.jsonl` 路径而非 UUID。 |
| D11 | 仅是计划未实现 | `pkg/session/entries.go:43` | 仅结构体字段；全仓生产代码无写入（只在测试构造）。 |
| D12 | 与代码冲突 | `pkg/context/message.go:33-40,79-96,132-143` | role 实际为 `user`/`assistant`/`toolResult`；tool call 是 content block `{id,type,name,arguments:map}`，`arguments` 不是 JSON 字符串，也没有 `toolCalls` 顶层字段。 |
| D13 | 部分准确 | `pkg/session/session.go:206-241`, `pkg/session/entries.go:156-160` | snapshot 路径与 entry/snapshotRef 机制一致；`tokensBefore` 在结构体中但生产代码从不写入，`firstKeptEntryId` 只有读取路径。 |
| D14 | 准确 | `pkg/session/entries.go:217-231` | legacy 分支确实按 summary + `firstKeptEntryId` 重建。 |
| D15 | 部分准确 | `pkg/session/entries.go:88-106,163-225`, `pkg/context/message.go:145-153` | legacy/无 snapshot 分支会插 synthetic summary；`snapshotRef` 分支直接读快照，summary 已是带 `[Previous conversation summary]` 前缀的 user 消息，不再套 `<summary>`。 |
| D16 | 部分准确 | `pkg/session/entries.go:98-106,190-194` | 回放逻辑存在；生产代码无写入 `branch_summary` 的路径（全仓只有常量/回放/测试）。 |
| D17 | 准确 | `pkg/session/session.go:379-394`, `pkg/session/manager.go:84-105` | 创建与 fork 都会追加含 name/title 的 `session_info`。 |
| D18 | 准确 | `pkg/session/entries.go:49-68` | 字段与 json tag 逐字一致。 |
| D19 | 部分准确 | `pkg/session/manager.go:126-177`, `pkg/app/rpc_session_handlers.go:298-340` | 新 UUID 目录/复制分支/新 `session_info`/原 session 不变均成立；但用 `rewriteFile` 一次性写、parentSession 是路径，且 `/fork` 只接受 user message 并复制到目标消息的 parent。 |
| D20 | 准确 | `pkg/session/entries.go:163-225` | 六个步骤与 `buildSessionContext` 一致。 |
| D21 | 准确 | `pkg/session/session.go:83-90`, `pkg/session/lazy.go:102-273` | 从尾向前扫、逐步加倍窗口、找不到 compaction 时全量加载。 |
| D22 | 准确 | `pkg/session/lazy.go:190-214`, `pkg/session/session.go:327-357`, `pkg/app/rpc_session_handlers.go:214,298,410,431` | synthetic ID、一次性 `fullyLoaded` 与四类 handler 的 `EnsureFullyLoaded` 均实现。 |
| D23 | 准确 | `pkg/session/entries.go:123-136`, `pkg/session/session.go:320-324`, `pkg/session/history.go:220-221` | nil leaf 返回空路径，`/rewind root` 即清空 leaf。 |
| D24 | 准确 | `pkg/agent/runtime_meta.go:18-30,64-70`, `pkg/session/manager.go:349-365` | AgentState 不落盘，token/turn 每回合重算；CWD 单独存 meta.json。 |
| D25 | 准确 | `pkg/app/rpc_helpers.go:100-135`, `pkg/session/session.go:189-192` | `createBaseContext` 先恢复 CWD 再取 `sess.GetMessages()` 重建 context。 |
| D26 | 部分准确 | `pkg/session/session.go:206-241` | snapshot 保存 + entry append 成立；header `lastCompactionId` 未更新（对照 D11）。 |
| D27 | 部分准确 | `pkg/session/manager.go:14-29` | 所列字段都存在；另有 `role`，`workspace` 是启动绑定的 git 根，`workspace` 与 `currentWorkdir` 可不同。 |

## C. 代码里有、文档没写的重要行为

1. `pkg/session/session.go:785-813`：session 顶层目录基于 git 仓库根（回退 cwd），不是进程 cwd；决定了 worktree 间是否共享历史。
2. `pkg/context/message.go:79-96,132-143`：持久化消息真实字段（`toolResult`、`toolCallId`、`toolName`、`isError`、`usage`、`metadata.kind`、`entryId`），文档示例会误导迁移。
3. `pkg/session/entries.go:186`：回放时把 entry ID 注入 `AgentMessage.EntryID`，`/messages` 的 index→entryId 解析依赖它（`pkg/app/rpc_session_handlers.go:253-291`）。
4. `pkg/session/session.go:552-635`：写入用 `messages.jsonl.lock` + 临时文件 rename + `fsync`；并发与崩溃语义不能只理解为“追加”。
5. `pkg/session/session.go:157-182`：旧版纯 `AgentMessage` JSONL 会在加载时一次性迁移重写，这是文档未提的兼容路径。
6. `pkg/session/session.go:206-223`：snapshot 文件名用生成的 entry ID；磁盘已有同名会加纳秒后缀，避免 lazy resume 后覆盖旧快照。
7. `pkg/compact/compact.go:490-527`：压缩后在消息末尾追加 `compaction_hint` user 消息；summary 前还会插入 `ai history` 恢复指引（`:566-588`）。
8. `pkg/compact/compact.go:593-627`：旧消息另存 `compactions/archived_NNNNN.jsonl` 分页文件，配合 `ai history windows/read/search` 使用，不是只有 snapshot。
9. `pkg/session/lazy.go:190-243`：lazy 加载会把 snapshot 消息重构成 synthetic entry，并改写 compaction entry 的 `parentId` 与首条近期消息的 parent，才能连通树。
10. `pkg/app/rpc_session_handlers.go:200-245`：`/rewind` 支持 `root`/index/entryId，先检查 streaming，再 `EnsureFullyLoaded`，最后重建 base context。
11. `pkg/app/rpc_session_handlers.go:298-340`：`/fork` 只允许 user message；index 冲突时精确 entry ID 优先，复制点是目标消息的 `parentId`，并切换 current session。
12. `pkg/session/manager.go:84-105`：普通 `CreateSession` 也会写 `session_info`；该 entry 不只是 fork 用。
13. `pkg/session/entries.go:66-67,192` 与 `pkg/session/history.go:261`：`firstKeptEntryId`/`tokensBefore` 只在读取与展示中出现；生产写入路径缺失。
14. `pkg/session/manager.go:14-29,391-405`：`meta.json` 由 manager 单独维护，`ListSessions` 缺失时可从 session 目录反推 meta。
15. `pkg/agent/tool_output.go:130-170`：截断的完整工具输出写到 session 目录 `toolout/<call-id>.txt`（无 session dir 回退 `/tmp`）；也属于 session 目录布局的一部分。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1 | 追加写为主（`session.go:574`） | actor 每次把整段 `log_text` 重新写入（`modules/session/actor.ta:170-177`） | 行为不同 |
| D2 | parentId 树 + leafID（`entries.go:123-149`） | WAL entry 只有 `seq/type/ts/payload`（`modules/session/types.ta:7-14`） | 缺失 |
| D3 | 追加 crash-safe；AgentState 内存态（`session.go:574`, `runtime_meta.go:18`） | seq 严格递增 + snapshot 回退（`modules/session/state.ta:96-137`）；无 AgentState 持久化 | 行为不同 |
| D4 | lazy 从尾部扫描（`lazy.go:102-273`） | `Init` 全量读 messages.jsonl（`modules/session/actor.ta:142-150`） | 缺失 |
| D5/C1 | `~/.ai/sessions/--<git-root>--/<uuid>/compactions/compaction_<id>.jsonl` | `~/.ai6/sessions/<uuid>/messages.jsonl` + `snapshot-<seq>.json`（`modules/session/actor.ta:44-58`, `docs/design.md:135-139`） | 行为不同 |
| D6 | 目录名由 git 根 sanitize（`session.go:815-824`） | 目录名是 UUID，无路径 sanitize（`docs/modules/04-session.md:72`） | 缺失 |
| D7/D18 | `type/id/parentId/timestamp` | `seq/type/ts/payload`（`modules/session/wal.ta:56-68`） | 行为不同 |
| D8 | 五种 entry 类型（`entries.go:17-24`） | `msg/compact/meta` 三种（`modules/session/types.ta:7`, `modules/session/wal.ta:37-45`） | 行为不同 |
| D9 | 首行 session header（`entries.go:33-47`） | 无 header，文件只包含 WAL 行（`modules/session/wal.ta:52-68`） | 缺失 |
| D10 | parentSession = 源路径（`manager.go:141`） | 无 parentSession 字段 | 缺失 |
| D11 | lastCompactionId 写入（文档声称，代码未实现） | `lastCompaction` 作为 reducer 状态存在（`modules/session/types.ta:11-14`） | 多出 |
| D12/C2 | role `toolResult`、tool call 为 content block（`message.go:79-96`） | WAL payload 内 `role`/`content`，LLM 层另有 `toolResult` 规范化（`modules/agent/loop.ta:755-769`）；无 toolCallId/toolName/isError 持久化形状 | 行为不同 |
| D13 | compaction entry 带 snapshotRef/summary/tokensBefore（`session.go:206-241`） | compact payload 带 `summary`/`snapshot`/`messages`/`tokensBefore`/`tokensAfter`，无 snapshotRef/id（`modules/session/actor.ta:127-133`） | 行为不同 |
| D14/C13 | legacy firstKeptEntryId 回放（`entries.go:217-231`） | 只有严格 seq replay 与 snapshot 回退（`modules/session/state.ta:96-137`） | 缺失 |
| D15 | summary 回放前缀/后缀（`entries.go:26-31`） | 同文本前缀/后缀（`modules/session/state.ta:15-16,37-50`） | 一致 |
| D16 | branch_summary 回放（`entries.go:98-106`） | 无 branch_summary | 缺失 |
| D17 | session_info name/title（`session.go:379-394`） | Meta entry 是通用 KV 合并（`modules/session/state.ta:52-64`），无专用 name/title entry | 行为不同 |
| D19/C11 | fork 复制分支并切换 session（`manager.go:126-177`） | `/fork` 返回不支持（`src/deps.ta:1504`） | 缺失 |
| D20/D21 | 树回溯 + lazy（`entries.go:163-225`, `lazy.go:102-273`） | 线性 fold + 严格 seq（`modules/session/state.ta:96-121`） | 行为不同 |
| D22 | EnsureFullyLoaded 四类 handler（`rpc_session_handlers.go:214,298,410,431`） | 无 synthetic entry 与 EnsureFullyLoaded | 缺失 |
| D23 | nil leaf 表示 root 之前（`entries.go:132-136`） | 无 leaf | 缺失 |
| D24 | AgentState 不持久化、每回合重算（`runtime_meta.go:18-30`） | 无 AgentState 持久化（`modules/session/types.ta:9-14`） | 一致 |
| D25/C1 | 从 meta.json 恢复 CWD（`rpc_helpers.go:100-116`） | `/resume` 只切换 id 与 server session（`src/deps.ta:1406-1419`）；无 meta.json、无 CWD 恢复 | 缺失 |
| D26 | snapshot + entry + header 更新（`session.go:206-241`） | WAL compact entry + snapshot 原子落盘，无 header（`modules/session/actor.ta:180-208`） | 行为不同 |
| D27 | meta.json 字段（`manager.go:14-29`） | Meta entry 存 payload KV，无独立 meta.json（`modules/session/state.ta:60-64`） | 行为不同 |
| C7 | compaction_hint + history 指引（`compact.go:490-527,566-588`） | 压缩只产出 `summary_message + recent`（`modules/context/compact.ta:327-348`） | 缺失 |
| C8 | archived_NNNNN.jsonl 分页（`compact.go:593-627`） | 未实现 | 缺失 |
| C14 | 完整工具输出落 `toolout/`（`tool_output.go:130-170`） | 摘要输入只做字符截断（`modules/context/compact.ta:141-172`） | 缺失 |

## E. 建议

1. **纳入设计**：entry 公共字段、`parentId/leafID` 树、`session_info`/`branch_summary` 类型——这是 resume/fork/rewind 的地基，规格明确。
2. **修正后纳入**：文件布局应按代码写“git 根 sanitize + snapshot 用 entry ID + meta.json 含 role/workspace”，不要照抄文档示例。
3. **修正后纳入**：真实消息形状应写 `toolResult`/content block/`arguments: map`/`entryId`，替换文档里的 `toolCalls` 示例。
4. **修正后纳入**：fork 流程需补“只接受 user message、复制点为其 parent、parentSession 存路径”三项事实后纳入。
5. **只作背景**：`lastCompactionId`、`branch_summary`、`firstKeptEntryId`、`tokensBefore` 的写入——原版代码本身没有生产写入者，别把它们当已实现契约。
6. **纳入设计**：append-only 的例外（首次 flush、迁移、fork 的整文件 rename）与 `.lock`/`fsync`，这是 crash-safe 的真实语义。
7. **纳入设计**：lazy 的 synthetic entry + `EnsureFullyLoaded` 边界；当前 ai6 若走线性 replay 可标为有意简化，但不要声称等价。
8. **修正后纳入**：压缩落盘要补 archived 分页、compaction_hint、history 指引；这些是当前摘要可恢复性的关键。
9. **只作背景**：`AgentState` 不持久化与 CWD 存 meta.json——ai6 现状一致但 session 新格式不兼容，保留为行为说明即可。
10. **修正后纳入**：ai6 的 `seq` 严格递增与 snapshot 回退若作为有意偏离，需写进 `tests/ORIGIN.md` 并明确不提供 tree/branch 查询。

## F. 需要用户拍板的问题

1. ai6 是否最终要支持 `parentId` 树、`branch_summary`、`rewind`/`fork`，还是 P0 永久保持线性 WAL？
2. session 根目录是否接受“按 git 根 sanitize（跨 worktree 共享）”这一原版行为，还是坚持 `~/.ai6/sessions/<uuid>` 隔离？
3. 是否要求恢复 session 时还原工作目录 CWD（`meta.json.currentWorkdir`），还是由用户当前 shell 的 cwd 决定？
4. 压缩后的完整历史是否必须提供 `ai history` 分页查询与 `toolout` 输出回放，还是只保留 summary + snapshot？
5. `lastCompactionId`/`branch_summary`/`firstKeptEntryId` 这些原版“只读未写”的字段，是否要原样保留为兼容字段还是彻底丢弃？