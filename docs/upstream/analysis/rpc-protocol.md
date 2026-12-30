# rpc-protocol.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- D1 ACP 是唯一 public programmatic protocol，JSON-RPC 2.0 + NDJSON（`rpc-protocol.md:3`）。
- D2 同一 ACP 有两种 transport：`ai acp` stdio；`ai serve` 监听 `~/.ai/runs/<id>/control.sock`，`ai run/watch/send` 作为 client 连接；framing 一行一条（`rpc-protocol.md:5-14`）。
- D3 已实现方法是最小集合：`initialize`、`session/new`、`session/load`、`session/prompt`、`session/cancel`、`session/set_config_option`（含 alias）、server→client `session/update`；`fs/*`、`terminal/*`、MCP 返回 method-not-found；`mcpServers` 接受但忽略（`rpc-protocol.md:17-31`）。
- D4 `session/prompt` 请求体是 text content block；响应 `stopReason` 只取 `end_turn` / `cancelled`（`rpc-protocol.md:33-53`）。
- D5 `session/update` envelope 与标准 update 值：`user_message_chunk`、`agent_message_chunk`、`agent_thought_chunk`、`tool_call`、`tool_call_update`、`available_commands_update`、`config_option_update`、`usage_update`（`rpc-protocol.md:55-81`）。
- D6 `_` 扩展 `_compaction` / `_error` / `_llm_retry` / `_loop_guard` / `_tool_call_recovery` / `_turn_end`，数据在 `_meta`；`_compaction` 带 `status`；`_turn_end` 承载 turn 元数据（`rpc-protocol.md:83-93`）。
- D7 `session/load` 用 ACP `sessionId` 找持久化 session，恢复它并在响应前回放历史；支持 attach 与重启恢复，无单独 attach 协议（`rpc-protocol.md:95-97`）。
- D8 slash command 作为文本经 `session/prompt`；成功回一个 `agent_message_chunk` + `stopReason:end_turn` 且不跑 agent turn；失败同时回 JSON-RPC error 与同文本 chunk（`rpc-protocol.md:99-107`）。
- D9 streaming failure / diagnostic 通过 `_error` update 暴露（`rpc-protocol.md:109-111`）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 准确 | `pkg/protocol/acp.go:169,231-252`; `cmd/ai/main.go:26-49` | ACP dispatch 集中，未找到 `ai rpc` 或第二套公开 request/update 协议。 |
| D2 | 准确 | `pkg/transport/transport.go:5-10`; `pkg/transport/stdio.go:25,33-40`; `pkg/transport/unixsocket.go:26-41`; `subcommand/run/tui/meta.go:49-67`; `subcommand/send/send.go:207-212` | 同一 `Conn` 抽象下 stdio/Unix 都是 NDJSON，路径与 dialing 成立。 |
| D3 | 准确 | `pkg/protocol/acp.go:231-252,272-283`; `pkg/protocol/acp_config.go:68-88` | 6 方法 + alias、default `-32601`、`mcpServers` 仅 log；未找到 `fs/*`/`terminal/*` handler。 |
| D4 | 准确 | `pkg/protocol/acp.go:66-67,760-788` | stop reason 常量只有 `end_turn` / `cancelled`，prompt 响应在 `AgentEnd` 时发出。 |
| D5 | 与代码冲突 | `pkg/protocol/acp.go:559,622,668,682,689,703`; `pkg/protocol/acp_config.go:59-65` | 其余 update 有 emit 代码；全仓库未找到 emit `config_option_update`，model catalog 实际放在 `session/new/load/set_config` 的 result 里。 |
| D6 | 准确 | `pkg/protocol/acp.go:723-780` | 6 个 `_` update 均在 event→update 映射中，`_compaction` 带 `status`，`_turn_end` 带 meta 且先于 response。 |
| D7 | 准确 | `pkg/protocol/acp.go:305-348`; `pkg/app/rpc_setup.go:32-49`; `pkg/app/rpc_session_handlers.go:25-49`; `pkg/app/rpc_helpers.go:99-140` | `LoadSession` 真换入 session/agent context 与 compactor，然后回放 history，再返 result。 |
| D8 | 准确 | `pkg/protocol/acp.go:545-575` | slash 同步 dispatch，成功一个 chunk + `end_turn`，失败 chunk + error；不注册 `pendingPrompt`。 |
| D9 | 准确 | `pkg/protocol/acp.go:733-740` | `EventError` 映射为 `_error`，`_meta` 含 `error` / `errorStack`。 |

## C. 代码里有、文档没写的重要行为

- C1 `session/set_config_option` 另接受 `session/set_config_options`、`session/set_model`、`config/set_option` 三个 alias（文档只说「aliases also accepted」）。`pkg/protocol/acp.go:243-248`。
- C2 catalog 的三拼写 `configOptions` / `config_options` / `_meta.config_options` 同时出现在多个 result 中，是 host 兼容事实标准。`pkg/protocol/acp_config.go:59-65`；`pkg/protocol/acp.go:291-300,345-347`。
- C3 `session/load` 在 prompt 在途时返回 `-32600`，不是无条件 load。`pkg/protocol/acp.go:325-333`。
- C4 `session/new` 的 `cwd` 与进程 cwd 不一致时只记日志，不切换 workspace；客户端不能靠它换目录。`pkg/protocol/acp.go:272-289`。
- C5 `initialize` 忽略客户端 `protocolVersion`，固定回本地版本与两项 capabilities/embeddedContext。`pkg/protocol/acp.go:255-267`。
- C6 `Hub` 对 `session/load` 的 replay 做 per-connection 缓冲，对其他 notification 广播，response 按 request id 路由。`pkg/transport/hub.go:126-180`。
- C7 ACPClient 的 `_session_load_end` / `_request_error` 是客户端内部标记，不是 server 发出的 wire update。`pkg/protocol/acp_client.go:44-46,182,431`。
- C8 `ai send --wait` 用 `_turn_end` 结束等待，而不是解析 `session/prompt` response 的 `stopReason`。`subcommand/send/send.go:91-130`。
- C9 `watch --since` 直接 seek `events.jsonl`，不走 ACP；TUI / `--follow` 才走。`subcommand/run/watch_model.go:458-462,503-506,557-607`。
- C10 `ai kill` 优雅路径在 `Cancel` 后还要 SIGTERM，防止 ACP read loop 留活。`subcommand/kill/kill.go:42-65`。
- C11 `session/prompt` 的 response 延迟到 `EventAgentEnd`，`_turn_end` 先发；`pendingPrompt` 此时才清空。`pkg/protocol/acp.go:760-788`。
- C12 `session/load` 会重建 compactor 与 trace session id，而不只是给 UI 回放。`pkg/app/rpc_session_handlers.go:36-55`。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1 | ACP 唯一 public protocol（`pkg/protocol/acp.go:231-252`） | ACP 是公开前端，但 ctl JSONL 也是事实上的本地控制协议（`modules/ctl/protocol.ta:1-2`; `modules/ctl/server.ta:182-239`） | 行为不同 |
| D2 | stdio + Unix socket 同一 ACP（`pkg/transport/stdio.go:25`; `pkg/transport/unixsocket.go:26`） | ACP 只 stdio（`src/acp_io.ta:1-4`）；serve/watch/send/kill 用 TCP loopback（`src/transport.ta:1-3`; `modules/ctl/paths.ta:41-42`） | 行为不同 |
| D3 | 6 方法 + alias，unknown `-32601`（`pkg/protocol/acp.go:231-252`） | `initialize/new/load/prompt/cancel/set_config` + 同 4 别名（`modules/acp/protocol.ta:238-248`） | 一致 |
| D4 | `stopReason` 两值，response 延迟到 `AgentEnd`（`pkg/protocol/acp.go:66-67,760-788`） | ACP 同样只回 `end_turn`/cancelled，延迟到 agent turn event（`modules/acp/protocol.ta:311`; `modules/acp/server.ta:399-434`） | 一致 |
| D5 | 标准 update 列表含 `config_option_update`（`rpc-protocol.md:80`，代码无 emit） | ai6 明确不实现 `config_option_update`，catalog 三拼写仍在 result（`docs/modules/10-acp.md:11`; `modules/acp/protocol.ta:300-314`）；按代码对齐 | 一致 |
| D6 | 6 个 `_` update，`_meta` 承载（`pkg/protocol/acp.go:723-780`） | ai6 声明并实现同样 6 个（`docs/modules/10-acp.md:74`; `modules/acp/protocol.ta`） | 一致 |
| D7 | `session/load` 水合 agent context/compactor + 回放（`pkg/app/rpc_session_handlers.go:25-49`; `pkg/app/rpc_helpers.go:99-140`） | ai6 `history` 只读 WAL 并回放，`Runtime` 无 water-mark/hydrate 能力（`src/main.ta:706-716`; `modules/acp/server.ta:20-24,159-179`） | 缺失 |
| D8 | slash command 同步 chunk + `end_turn`（`pkg/protocol/acp.go:545-575`） | ACP 层快速应答，Runtime 注入 `run_command`（`modules/acp/server.ta:186-187,247`; `src/main.ta:745-757`） | 一致 |
| D9 | `_error` update（`pkg/protocol/acp.go:733-740`） | ai6 R10.15 声明 `_error`（`docs/modules/10-acp.md:74`） | 一致 |
| C2 | catalog 三拼写（`pkg/protocol/acp_config.go:59-65`） | 同样三拼写（`modules/acp/protocol.ta:300-303`） | 一致 |
| C3 | load 忙时 `-32600`（`pkg/protocol/acp.go:325-333`） | `validate_load(params, busy)` 拒绝（`modules/acp/server.ta:164-168`; `modules/acp/protocol.ta:343`） | 一致 |
| C4 | 请求 cwd 被接受但忽略（`pkg/protocol/acp.go:272-289`） | 未找到证据：ACP 请求解析/装载路径不存在 `cwd` 字段处理（`modules/acp/protocol.ta:238-248`; `modules/acp/server.ta:159-179`） | 行为不同 |
| C8 | `send --wait` 以 `_turn_end` 结束（`subcommand/send/send.go:91-130`） | ctl 用 `TurnEnd` + subscribe/wait（`modules/ctl/server.ta:182-217,310-333`; `modules/ctl/client.ta:47`） | 行为不同 |
| C10 | kill = `Cancel` + SIGTERM（`subcommand/kill/kill.go:42-65`） | ctl `shutdown` → wait → SIGKILL，无 ACP cancel（`modules/ctl/kill.ta:1-2,33,61`） | 行为不同 |

## E. 建议

- **纳入设计**：D1/D3/D4/D6 — 方法集、错误码、update envelope、`_` 扩展是有实现证据的协议标准。
- **纳入设计**：C1/C2/C6 — alias、catalog 三拼写、Hub per-conn routing 是 host 兼容与多 client 语义的关键细节。
- **修正后纳入**：D5 — 标准 update 表删掉 `config_option_update`，把 model catalog 明确写进 `session/new/load/set_config` 的 result。
- **修正后纳入**：D7 — 把 `session/load` 写成「水合 agent context/compactor + 回放 history」，不要只写 UI replay。
- **修正后纳入**：C8/C9/C10 — `send --wait` 的 `_turn_end`、`watch --since` 文件旁路、kill 的 SIGTERM 补偿都应入设计，避免被简化掉。
- **只作背景**：D2「同协议两 transport」在原版成立；ai6 若要对齐需另行拍板，不应直接照抄。
- **丢弃**：把 `config_option_update` 当作已 emit 行为的描述。

## F. 需要用户拍板的问题

1. ai6 是否继续只把 6 个 ACP 方法 + 4 个别名作为公开面，不扩 `fs/*` / `terminal/*` / MCP？
2. `ai send --wait` 是否继续以 `_turn_end` 为准，还是改成读 `session/prompt` response 的 `stopReason`？
3. 是否确认「model catalog 放 result、不 emit `config_option_update`」为 ai6 正式契约？
4. `session/load` 是否要在 P0 实现完整的 agent context / compactor 水合？
5. 是否接受 ai6 保留 ctl JSONL 作为 ACP 之外的本地控制协议？