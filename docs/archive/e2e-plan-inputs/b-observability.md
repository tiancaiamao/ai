STATUS: SUCCESS

# 测试面发散 —— 可观测性（trace / WAL / llm 请求）

调研范围：原版 `/Users/genius/project/ai`（只读）+ `/Users/genius/project/ai6` 现状对照。
所有「实跑样例」均来自本机 `~/.ai/traces`、`~/.ai/sessions`、`~/.ai/runs` 的真实数据
（已逐个解析确认字段，非推测）。未修改任何代码。

---

## 0. 全景：原版的可观测面有哪几层

| 层 | 位置 | 形态 |
|---|---|---|
| run 元数据 | `~/.ai/runs/<id>/run.json` | 单个 JSON 对象 |
| run 事件镜像 | `~/.ai/runs/<id>/events.jsonl` | JSONL，agent_end 行（`ai ls` 的空闲判据） |
| run 错误出口 | `~/.ai/runs/<id>/error.log` | 纯文本 |
| run 控制口 | `~/.ai/runs/<id>/control.sock` | unix socket（不出现在测试断言里） |
| trace | `~/.ai/traces/pid{PID}-sess{SESSION}.{N}.perfetto.json` | Chrome Trace Event JSON（**注意在 traces/ 不在 runs/ 下**） |
| session WAL | `~/.ai/sessions/<cwd-slug>/<uuid>/messages.jsonl` | JSONL，首行 session header |
| compaction 快照 | 同目录 `compactions/compaction_<entryId>.jsonl` 与 `archived_NNNNN.jsonl` | JSONL（AgentMessage 流） |
| session 元数据 | 同目录 `meta.json` | 单个 JSON 对象 |
| history CLI | `ai history windows/list/read/search` | 从 WAL 检索，输出有界 |

ai6 的设计差异（见 docs/modules/08-trace.md、04-session.md）：trace 落在
`~/.ai6/runs/<id>/trace.jsonl` + `trace.perfetto.json`（每 run 独立，不共享 traces/ 目录）；
run 状态在 `~/.ai6/runs/registry.json`；session 根是 `~/.ai6/sessions/`（R4.8 与旧目录隔离）。
E2E 断言要按 ai6 的路径写，字段断言可参照原版行为。

---

## 1. run.json（run 元数据）

- **观察入口**：`~/.ai/runs/<id>/run.json`；ai6 对应 `~/.ai6/runs/registry.json` + 每	run 目录（若实现 per-run 文件）。
- **内容格式**（实测样例 `00028a`）：
  ```json
  {"id":"00028a","pid":24881,"cwd":"/Users/genius","status":"done",
   "started_at":1784587753,"finished_at":1784587865,"name":"",
   "parent_run":"","pid_start_time":1784616553}
  ```
  字段定义锚点：`subcommand/run/tui/meta.go` `RunMeta`。
  status ∈ {running, done, failed, killed}；`pid_start_time` 用于 PID 重用检测；
  `parent_run` 只在 `.worktrees/sshworld` 的 meta.go 里出现（`ParentRun string json:"parent_run"`），
  **main 树没有该字段**——这是版本漂移点，写 ORIGIN.md 时要注明来源是 worktree。
  写入是 tmp+rename 原子替换（`SaveRunMeta`）。
- **断言建议**：
  - 合法 JSON；`id` 与目录名一致（原版 findByFilter 明确：不一致视为 corrupt 跳过）。
  - E2E 结束后 status ≠ running（ai6 runner 已有等价检查：registry 不含 running）。
  - `started_at <= finished_at`；终态 run 必有非零 `finished_at`。
  - 子 agent run 的 `parent_run` == 父 run id（若 ai6 实现该字段）。
- **case 设计**：任意 E2E case 收尾统一加「run 元数据终态」检查；subagent case 额外断言 parent_run。
- **原版锚点**：`subcommand/run/tui/meta_test.go`、`pkg/app/run_session_test.go`（run.json 同步 active session）、`pkg/e2e/acp_run_registration_test.go`。
- **优先级**：P0（E2E 已部分覆盖，补终态字段级断言）。

## 2. events.jsonl（run 事件镜像）

- **观察入口**：`~/.ai/runs/<id>/events.jsonl`。
- **内容格式**：JSONL，serve 把 ACP 更新镜像进来，关键是 **agent_end 行**；
  `ai ls` 用 `FindLastAgentEnd`（从文件尾扫描）判空闲。实测样例多为空文件（run 模式不写）。
- **断言建议**：serve 模式跑完后文件存在、每行可解析、末尾含 agent_end 事件；
  ai6 若不实现镜像（用 send --wait NDJSON 替代），则此条降级为「NDJSON 事件流每行可解析、
  每 prompt 恰一个 TurnEnd(done)」——runner 已有，属已覆盖面。
- **case 设计**：serve 型 case 收尾检查 events.jsonl 尾部 agent_end。
- **原版锚点**：`subcommand/run/tui/agent_end.go`、`agent_end_test.go`、`integration_test.go`。
- **优先级**：P2（ai6 架构已用 NDJSON 等价物，防漏检价值低）。

## 3. trace 文件（Perfetto JSON）

- **观察入口**：原版 `~/.ai/traces/pid{PID}-sess{SESSION}.{N}.perfetto.json`
  （`pkg/app/helpers.go:initTraceFileHandler`；`FileHandler.traceBaseName`：`pid%d-sess%s.%d`，
  N 是 prompt 计数，每个新 prompt 一个新文件；>4MB 自动切 `-part-k` 后缀分片）。
  ai6 设计：`~/.ai6/runs/<id>/trace.jsonl` + `trace.perfetto.json`（08-trace.md R8.5/R8.6）。
- **内容格式**（实测解析 12 个真实 trace 文件）：
  ```json
  {"displayTimeUnit":"ms","traceEvents":[
    {"name":"process_name","ph":"M","pid":<fnv(traceId)>,"tid":0,"args":{"name":"ai-agent"}},
    {"name":"llm_call","cat":"llm","ph":"B","ts":<unixMicro>,"pid":…,"tid":1,"args":{…}}, …]}
  ```
  - `cat` ∈ {llm, tool, event, log, metrics}；`ph` ∈ {B,E,I,C,M}（实测分布：I 944、B/E 各 274、M 12）。
  - tid 约定：0=log/metrics、1=llm、2=tool（同 tool_call_id 的 B/E 用 fnv hash 映到同一
    tid∈[2000,2000+1e9)，保证 Perfetto 轨道成对）、3=event、4=metrics（perfetto.go 常量）。
  - X 事件带 `dur`（微秒）；C 事件 args 只有 `{value}`；I 事件带 `"s":"t"`。
  - 实测事件名频次：llm_call 178、tool_execution 166、message_start/end 94、
    turn_end 89、tool_start/end 83、llm_request_json 89、prompt/event_loop 8、
    agent_start/end 4、compact_llm_decide_ask/check、llm_prefix_cache_check、tool_output_truncated。
- **断言建议**：
  - 整文件 `json.load` 成功；`traceEvents` 是数组且非空；首事件是 `process_name`(ph=M)。
  - 每个 `cat`/`ph` 在合法枚举内；`ts` 是整数微秒且**非严格递减不减**（同 ts 允许并列，
    断言 `ts[i] <= ts[i+1]`；跨文件不比）。
  - B/E 配对：同名事件 B 与 E 数量相等（实测 llm_call/tool_execution 均成对）；E 事件 args 含 `duration_ms`。
  - 同一 tool_call_id 的 B/E tid 一致（Perfetto 轨道可配对，原版有专测）。
  - UTF-8 可解码；ai6 的 trace.jsonl 另断言「每行一个 JSON 对象、字段序固定 ts,name,phase,…」(R8.1)。
- **case 设计**：
  - case A（单轮带工具）：跑一个「读文件并回答」任务 → 断言 trace 中恰好 ≥1 个
    `llm_call` span（B+E）、≥1 个 `tool_execution` span、恰好 1 个 `turn_end`、
    恰好 1 个 `agent_end`、`agent_start` 在所有 llm_call 之前、`agent_end` 在最后。
  - case B（多轮）：同 serve 两次 send → 断言 prompt 计数递增产生两个 trace 段
    （原版是两个文件；ai6 是 trace.jsonl 中两个 prompt span）。
  - case C（高基数事件关闭）：默认启用集不含 text_delta（config.go defaultEnabledEvents
    注释掉 message_update/assistant_text/text_delta），断言 trace 中无 text_delta/thinking_delta。
- **原版锚点**：`pkg/traceevent/trace_test.go`（TestWritePerfettoFileJSON、
  TestFileHandlerHandleChunkProducesValidPerfettoJSON、TestFileHandlerSplitsLargeTraceIntoParts、
  TestBuildTraceEventJSONToolCallTidStableForSpanPair、TestSetSessionID_UpdatesTraceFilePath）、
  `pkg/app/traceevent_handler_test.go`（TestTraceEventOnHandler，端到端事件→trace）。
- **优先级**：P0。

## 4. llm_request_json / llm_response_json（发给 LLM 的完整请求）

- **观察入口**：trace 文件中 `name=="llm_request_json"` 的事件，`args` 字段。
- **内容格式**（实测 hy4-flash-free/openai-completions 一例）：
  - args keys：`{model, provider, api, bytes, json}`；`json` 是**完整请求体的字符串**。
  - 解析后 keys：`{max_tokens, messages, model, reasoning_effort, stream, stream_options, tool_choice, tools}`。
  - `messages[0].role == "system"`（system prompt 在这里可见）；`tools` 非空时每项是
    `{type:"function", function:{...}}`（openai-completions 形态；anthropic.go / openai_responses.go
    各有独立打点，形态随 API 而异）。
  - 打点位置：`pkg/llm/client.go:157`（completions）、`anthropic.go:67`、`openai_responses.go:365`；
    `llm_response_json` 仅在 HTTP 非 200 时打（client.go:209/270、anthropic.go:120/179），
    带 `{status_code, http_error:true, json}`。
  - 另有 `llm_request_snapshot`（默认启用）——前缀缓存/请求快照类事件，区别于全量 json。
- **断言建议**（这是本维度**信息量最大**的断言面）：
  - args.bytes == len(args.json)（字段一致性）。
  - `json.loads(args.json)` 成功；`messages` 非空且 `messages[0]["role"]=="system"`、
    system 内容含项目关键锚点（如 ai6 的系统提示词特征串——选一个稳定的）。
  - 用户 prompt 文本作为最后一条 message 出现（E2E case 的 prompts 逐字出现在 messages 里）。
  - `tools` 数组包含本次任务会用的工具名（如 read/write 等 schema 的 function.name）。
  - 每条 message 有 role；toolResult 回喂以对应 role+内容出现（形态随 provider）。
  - llm_request_json 事件次数 == llm_call span 的 B 事件次数（每回合恰好一份请求）。
  - HTTP 错误注入类 case（ai6 L2 fake 可做）：出现 `llm_response_json` 且 `http_error==true`。
- **case 设计**：任意 E2E case 后解析 trace，抽最后一个 llm_request_json，断言
  system+tools+用户消息三要素齐全；工具 case 额外断言请求里 tools 覆盖该 case 用到的工具。
- **原版锚点**：`pkg/traceevent/trace_test.go`（TestLogHelpers 结构）、
  `pkg/llm/*_test.go` 中对 request body 的构造断言；事件名注册在
  `pkg/traceevent/config.go`（llm_request_json=34、llm_response_json=35、llm_request_snapshot=33）。
  ⚠️ ai6 的 08-trace.md 契约**没有 llm_request_json 这一事件**——这是设计覆盖缺口，
  建议先补设计再补实现，不要绕过 DRAFT 门直接写代码。
- **优先级**：P0（对「模型到底看到了什么」的回归防护最强）。

## 5. 事件分类与 trace-events 开关

- **观察入口**：`pkg/traceevent/config.go`（eventNameToBit ~40 个事件名、
  defaultEnabledEvents、ExpandEventSelectors 的组选择器 all/none/llm/tool/event/log/metrics）；
  运行时经 RPC `set trace-events` / `trace-events enable/disable`（`pkg/app/rpc_config_handlers.go:304+`，
  `render.go:renderTraceEventsText`）。
- **内容格式**：内存态位标志，外部只能通过「哪些事件出现在 trace 文件里」观察。
  默认关闭：message_update、assistant_text、text_delta、thinking_delta、tool_call_delta、llm_response_json。
  动态事件名：`log:` 前缀（log:info/warn/error 默认开）。
- **断言建议**：enable 一个默认关闭的事件（如 text_delta）后，长回答的 trace 中出现
  text_delta；disable llm 组后新 trace 段无 llm_call。未知 selector 返回报错且不改变现有集合
  （ExpandEventSelectors 返回 unknown 列表）。
- **case 设计**：L2 fake 场景即可（不需要真模型）：fake LLM 吐 N 个 delta，
  开/关 text_delta 各跑一次，比对 trace 事件集合。
- **原版锚点**：`config_selectors_test.go`（TestExpandEventSelectorsGroups/Unknown/None）、
  `trace_test.go`（TestEventEnablement、TestEventFiltering、TestDefaultEnabledEvents、
  TestResetToDefaultEvents）、`slog_bridge_test.go`。
- **优先级**：P1（开关逻辑属于 L1/L2 面；E2E 只需验证默认集）。

## 6. slog bridge（log 事件）

- **观察入口**：trace 文件中 `cat=="log"` 的事件，name=`log:info|log:warn|log:error`（debug
  级别转成 `log:<slug>` 细粒度名，默认关）。tid=0。
- **内容格式**（实测）：log:info 是 trace 中数量最多的事件（样例 228 条 vs llm_call 178），
  args 为 slog 的 key/value 对。
- **断言建议**：trace 中 log:warn/log:error 数量为 0（E2E 健康路径）——这是「内部错误
  静默裸露」的又一道网，与 runner 的 tool_error_allowlist 互补；至少断言无 log:error。
  log:info 允许存在但不断言内容（太易碎）。
- **case 设计**：并入任意 E2E case 的收尾检查。
- **原版锚点**：`slog_bridge.go` + `slog_bridge_test.go`（TestSlogBridgeMapsToLogEvents、
  TestSlogBridgeDebugDisabledByDefault、TestSlogBridgeDisabledEvents、
  TestSlogBridgeDefaultEnabledLogs）。
- **优先级**：P1。

## 7. session WAL（messages.jsonl）

- **观察入口**：原版 `~/.ai/sessions/<cwd-slug>/<uuid>/messages.jsonl`；
  ai6 `~/.ai6/sessions/<id>/messages.jsonl`（runner 已检查存在/非空/UTF-8）。
- **内容格式**（实测 eval-md session 与 entries.go）：
  - **首行** session header：`{type:"session",version:1,id,timestamp,cwd,gitCommit,gitVersion,
    parentSession?,lastCompactionId?}`。
  - 之后每行一个 entry：`{type:"message"|"compaction"|"branch_summary"|"session_info",
    id,parentId,timestamp, message?|snapshotRef?|summary?|firstKeptEntryId?|tokensBefore?|fromId?}`。
    entry id 是 8 hex；`parentId` 串成树（支持 rewind/fork）。
  - message 行：`message:{role, content:[...]}`，role 实测分布 user / assistant / **toolResult**
    （⚠️ 不是 "tool"，原版 role 字面量是 `toolResult`；用户任务书里的 `_compact` 在 messages.jsonl
    中并不存在——compaction 是独立 entry type `compaction`，不是 role）。
    assistant 行还有：`id/content/id?/timestamp/metadata.kind/api/provider/model/usage/stopReason`，
    usage 实测形如 `{input,output,cacheRead,cacheWrite,totalTokens,cost:{...}}`，
    stopReason ∈ tool_calls / 等。
  - content block 类型实测：text / thinking / toolCall（assistant）。
- **断言建议**：
  - 每行 `json.loads` 成功；首行 type=="session"；其余行 parentId 链无环、指向已存在的 id。
  - timestamp 单调不减；assistant 行必有 usage 且 totalTokens == input+output（样例 4410=4357+53 ✓）；
    stopReason 存在。
  - user 行数 == send 次数；每个 prompt 后至少一条 assistant 行。
  - toolResult 行的内容非空、且紧跟在含对应 toolCall id 的 assistant 行之后（toolCall.id 配对）。
  - 全文件 UTF-8 合法（runner 已有）；无半行（末行 json.loads 失败才算坏——原版 R4.2 允许截断行被忽略，
    ai6 设计一致，E2E 正常退出不应出现）。
- **case 设计**：multi-turn case 断言 user 行数与 prompts 等长、assistant 行数 ≥ prompts 数；
  工具 case 断言 toolCall.id ↔ toolResult 配对完整。
- **原版锚点**：`pkg/session/entries.go`（EntryType 常量、SessionHeader/SessionEntry 字段）、
  `entries_test.go`、`session_test.go`；`pkg/agent` 侧 usage 传递见 `pkg/llm` ChunkDone→Usage。
- **优先级**：P0（P0 部分 runner 已覆盖，补逐行 JSON/usage/配对断言）。

## 8. compaction 在 trace/WAL 里的形态（重点）

- **观察入口**（三处，全部实测到真实样例）：
  1. **WAL entry**：`{type:"compaction", id, parentId, timestamp, snapshotRef:"compactions/compaction_<id>.jsonl",
     summary:"## Current Task\n…", firstKeptEntryId?(legacy), tokensBefore?(新)}`。
     summary 不是塞进 message 流，而是引用外部快照（Proposal B，messages.jsonl 保持 append-only）。
  2. **快照文件**：`compactions/compaction_<entryId>.jsonl` 是 JSONL 的 AgentMessage 流，
     首行是一条 role=user 的「[Previous conversation summary]…<critical>…archived at …」摘要消息；
     `archived_NNNNN.jsonl` 存被裁剪前的完整原始消息（`pkg/compact/compact.go:593-613`）。
  3. **trace**：`compaction` span（`pkg/agent/loop_state.go:109` StartSpan CategoryEvent）；
     `compact_llm_decide_check`（compact.go:657/721，CategoryEvent，判「要不要压缩」）、
     `compact_llm_decide_ask`（compact.go:816，CategoryLLM 的 span，真问模型）；实测 trace 中两者均出现。
- **断言建议**：
  - WAL 中 compaction entry 的 snapshotRef 指向的文件存在、可解析、非空；
    快照首行 role=user 且文本含摘要前缀（原版常量 `CompactionSummaryPrefix`：
    "The conversation history before this point was compacted into the following summary:"）。
  - compaction entry 之后的消息数 < 压缩前消息数（上下文被压的直接证据）；更硬的证据：
    压缩点后的 llm_request_json 里 `messages` 长度骤减、且首条 message 是摘要而非原始 user 消息。
  - trace 中 compaction 事件存在时（B/E），WAL 中必有同时间窗的 compaction entry（两面对得上）。
  - header 的 `lastCompactionId`（若写）指向最后一个 compaction entry id。
  - 多次压缩：`compactions/` 下快照按 entryId 唯一命名，重入后不覆盖旧快照
    （原版专测 TestCompactionSnapshot_NoOverwriteAfterLazyResume）。
- **case 设计**：真模型做 compaction 的 E2E 成本高（要灌满阈值）。建议两层：
  - L2（fake LLM）：把 compaction 阈值调到极小，跑多回合，断言上面全部文件级证据。
  - L3（真模型，P1）：超长 prompt 单 case，只断言「WAL 出现 compaction entry + 快照文件可解析 +
    后续 llm_request_json.messages[0] 是摘要」三件事，不断言摘要内容质量。
- **原版锚点**：`pkg/session/compaction_snapshot_test.go`（PreservesHistoryAndReconstructs /
  MultipleCompactions / NoOverwriteAfterLazyResume）、`pkg/compact/compact_test.go` 系列、
  `compact_llm_test.go`（decide_check/ask）、`pkg/session/session.go:AppendCompaction`。
- **优先级**：P0（L2 证据链）/ P1（L3 真压缩 case）。

## 9. meta.json（session 元数据）

- **观察入口**：`<sessionDir>/meta.json`；另有 `messages.jsonl.lock`（空锁文件）。
- **内容格式**（实测）：`{id, name, title, createdAt, updatedAt, messageCount, currentWorkdir, role}`。
- **断言建议**：messageCount == WAL 中 message 行数（含 compaction 行与否需对齐原版语义——
  原版 GetMeta 由 app 层维护，锚点 `pkg/app/rpc_helpers.go:101` 注释「persisted on agent_end」）；
  currentWorkdir 与 send 时 cwd 一致；role 与 serve 时注入一致。
- **case 设计**：任意 E2E 收尾抽查 messageCount 数量级正确（≥ prompt 数）。
- **原版锚点**：`pkg/session/manager_meta_test.go`、`pkg/app/rpc_session_handlers_test.go`。
- **优先级**：P2（字段易漂移，只做弱断言）。

## 10. history CLI（windows / search / read）

- **观察入口**：`ai history windows|list|read|search --id <run> [--json]`；
  ai6 对应能力目前未在模块清单中（docs 无 11-history；04-session.md 明确「不做 history 查询」），
  若 ai6 不做，此项转为「WAL 文件可被外部脚本检索」的等价断言。
- **内容格式**：
  - 解析链：`--id` → run 前缀消歧（`helpers.ResolveRunIDForHistory`，歧义时列出候选，
    上限 10 个）→ run.json 的 `Session` 字段 → session 目录；`--session <path>` 是显式逃逸口；
    **无 cwd 回退**（设计 §4.2：cwd 会变，不可靠）。
  - **windows**：把当前分支路径按 compaction entry 切成「代」：header window（首个 compaction 之前）
    + 每个 compaction 一个 window（windowID=compaction entry id，items=快照 items+其后 entry），
    支持 `--limit`（默认 20 上限 100）、`--oldest-first`、`--json`。
  - **search**：字面子串、默认大小写不敏感、跨所有 window、`--role` 过滤、`--no-tool`
    （避免搜到早先搜索结果自身）、结果含 `{entry_id, role, window_id, timestamp, match,
    total_count}`；query 1..1000 rune。
  - **read**：按 entry 全文分页（`--offset-chars/--max-chars`，默认读上限、文本上限 50000、
    list 上限 2000、list/search 输出 40000 字符封顶）；文本头 `entry_id:/role:/timestamp:/total_chars:/tool_name?`。
- **断言建议**（若 ai6 实现）：压缩后 `windows` 恰好多一个 window 且 windowID==compaction entry id；
  压缩前的内容只能在前代 window 里 search 到；`read --entry <compaction id>` 能读出 summary；
  输出上限真的封顶（40k）；歧义前缀报错含候选列表而非猜测。
- **case 设计**：L2 就够（构造 WAL fixture 调 CLI）；L3 可在 compaction case 后顺手
  `windows --json` 断言代数。
- **原版锚点**：`subcommand/history/history_test.go`（23 个 Test：WindowsJSON、ReadPaging、
  SearchCaseSensitivity、OutputCap、SessionDirForRun、ResolveSessionDirAmbiguousPrefix…）、
  `pkg/session/history_test.go`（ListWindows_TokensBefore / Search_MatchWindowBounded /
  SnapshotReachability / BranchNotExpanded 等）。
- **优先级**：P1（依赖 ai6 是否做 history；不做则只保 L2 WAL 可检索性）。

## 11. subagent 的 run/trace 关联（重点）

- **观察入口**（原版现状，注意版本漂移）：
  - 子 agent 是**独立进程** → 有自己的 run 目录（`~/.ai/runs/<childId>/`）、自己的 trace 文件、
    自己的 session 目录。没有「父 trace 里嵌子 trace」的物理合并。
  - 关联链条：
    1. `run.json.parent_run` = 父 run id（**仅 `.worktrees/sshworld` 有**，main 未合）；
    2. session header 的 `parentSession`（`SessionHeader.ParentSession`，entries.go，main 已有）；
    3. 子 agent 的 system prompt 里注入的 `<agent:runtime_state/>` 块含 `run_id:`（main 已有，
       `pkg/agent/llm_stream.go:buildRuntimeStateSnapshot`——「run_id 行仅在 ai serve 派生的
       subagent 场景存在」），因此在子 agent 自己的 WAL / llm_request_json 的 system 消息里
       能看到自己的 run_id；
    4. trace 文件名 `sess<uuid>` 天然把 trace 与 session 绑定（pid+session+prompt 计数）。
- **断言建议**：
  - spawn 后：`~/.ai6/runs/` 出现新 run 项，父 run 的 run.json/registry 与子 run 可互查
    （ai6 用 registry；若实现 parent_run 则断言等值）。
  - 子 agent 的 WAL 首行 header 若有 parentSession 则等于父 session id；
  - 子 agent 的 llm_request_json system 消息含 `run_id: <child id>`（自证）；
  - kill 后只清理 `agent-<runId>-*`，父 run 目录仍为终态且子 run 目录为终态（不是消失）。
- **case 设计**：L3 subagent case（父 run 让模型 spawn 一个子 agent 做读文件回答）：
  收尾断言「两个 run 项均终态 + 子 WAL 存在 + 子 system prompt 含自身 run_id +
  父 trace 完整（未被子进程污染）」。
- **原版锚点**：`pkg/e2e/acp_run_registration_test.go`（run 注册）、
  `.worktrees/sshworld/subcommand/run/tui/meta.go`（ParentRun）、
  `pkg/agent/runtime_meta_test.go`（runtime_state 快照内容）、
  `pkg/agent/llm_stream.go:500`（run_id 行只在 serve spawn 场景）。
- **优先级**：P0（父/子终态与目录隔离）/ P1（parent_run、parentSession 字段级——取决于 ai6 采纳哪条关联链）。

---

## 12. 汇总表

| # | 可观测面 | 优先级 | E2E 可直接加的断言（无需新实现） |
|---|---|---|---|
| 1 | run.json / registry 终态 | P0 | status 非 running、时间序、id==目录名 |
| 3 | trace 文件结构 | P0 | 可解析、B/E 配对、ts 单调、agent/turn 事件计数 |
| 4 | llm_request_json | P0 | system 首条、tools 覆盖、用户 prompt 原样在 messages |
| 7 | WAL 逐行 | P0 | 每行可解析、usage==input+output、toolCall↔toolResult 配对 |
| 8 | compaction 证据链 | P0(L2)/P1(L3) | entry→snapshotRef→文件存在→后续请求 messages 骤减 |
| 11 | subagent 关联 | P0/P1 | 父子 run 均终态、子 system 含 run_id |
| 6 | log:error 为零 | P1 | 健康 case 无 log:error 事件 |
| 5 | trace-events 开关 | P1 | L2 fake 场景 |
| 10 | history windows/search/read | P1 | 依赖 ai6 是否实现 |
| 2 | events.jsonl 镜像 | P2 | ai6 已用 NDJSON 等价覆盖 |
| 9 | meta.json | P2 | messageCount 弱断言 |

## 13. 两个必须写进 ORIGIN.md 的版本漂移点

1. `parent_run` 字段：main 树 `RunMeta` 没有，仅在 `.worktrees/sshworld`；引用行为时须注明
   来源是 worktree（或等原版合并后再锚定）。
2. compaction 快照命名：main 树 `session.go` 用 `compaction_<entryId>.jsonl`（entryId 命名，
   防懒加载恢复后序号覆盖）；实测旧数据里还有 `compaction_00001.jsonl` / `archived_NNNNN.jsonl`
   并存的过渡形态（`pkg/compact/compact.go` 的 archived 归档是 main 现状）。ai6 的
   04-session.md 用 `snapshot-<seq>.json`（seq 命名），与原版 entryId 命名**不同**——这是
   有意设计（seq 简单）还是偏离需在 ORIGIN.md 记录；注意原版弃用 seq 命名的理由
   （lazy resume 后内存条数 < 磁盘条数导致序号碰撞覆盖）在 ai6 同样成立，值得复核。

## 14. 与 ai6 设计文档的缺口（只报告，不擅自改）

- `docs/modules/08-trace.md` 契约缺 `llm_request_json` / `llm_response_json` /
  `llm_request_snapshot` 事件——而这是第 4 节全部断言的前提；建议进设计修订。
- `docs/modules/04-session.md` 的 WAL 格式（seq/type/payload）与原版（type/id/parentId 树 +
  外部快照引用）差异已知是有意简化，但「parentId 树缺失 ⇒ rewind/branch 不可观测」这层
  影响未在文档中标注。
- trace 文件位置：设计是 per-run（`runs/<id>/trace.jsonl`），原版是全局 traces/ 目录按
  pid-sess.N 命名。E2E case 按 ai6 设计路径写即可，但「子 agent trace 关联」一节的
  断言方式（文件名含 session id）在 ai6 需换成 run-id 寻址。