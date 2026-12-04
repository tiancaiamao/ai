# plan-acp-transport.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- D1 Status 为 IMPLEMENTED，Phase 1–4 完成于 `refactor/protocol-transport-separation`（`plan-acp-transport.md:3-4`）。只判断可由代码证伪的「4 阶段迁移已完成」部分；branch 名不可由代码证实。
- D2 目标：一个 agent kernel code path，ACP 是唯一 public protocol，protocol 与 transport（stdio / Unix socket）分离；旧 protocol / socket-command path 已退役（`plan-acp-transport.md:7-11`）。
- D3 要求：built-in TUI 与 external UI 都用 ACP；`ai send` 用 `session/prompt` 驱动子 agent；`ai watch` attach 运行中 agent 并拿 history + live updates（`plan-acp-transport.md:15-17`）。
- D4 resulting architecture：`agent event emitter → pkg/app → pkg/protocol → pkg/transport → stdio/Unix`；protocol layer 只依赖 `Runtime` / `Conn`（`plan-acp-transport.md:24-52`）。
- D5 ACP event mapping：text/thinking/tool/user/commands 对标准 update；`model switch → config_option_update`；compaction/error/LLM retry/loop guard/tool-call recovery/completed turn 对 `_` update；agent start / turn start / message construction 不外露（`plan-acp-transport.md:54-80`）。
- D6 session/transport behavior：`ai acp` stdio，`ai serve` 同 server over Unix socket，`ai run` TUI 用 ACP client，`ai watch` 先 `session/load` 回放再吃 live update，`ai send` 用 `session/prompt` 并等 response `stopReason`，abort 用 `session/cancel`，recovery 用标准 `session/load`（`plan-acp-transport.md:84-92`）。
- D7 completed phases：5 个诊断 `_` update + extension tests；`Conn` + stdio + transport-independent + concurrent Unix socket；`send/watch/run TUI/abort` 迁到 ACP；移除 flat NDJSON translator、legacy handlers、`ai rpc`、`pkg/rpc`、custom socket command protocol（`plan-acp-transport.md:98-124`）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 准确 | `cmd/ai/main.go:26-49`; `pkg/protocol/acp.go:231-252`; `subcommand/run/run.go:281-319` | 可证伪部分成立：无 `ai rpc`、无 `pkg/rpc`，control socket 走 ACP；branch 名未找到证据。 |
| D2 | 准确 | `pkg/app/protocol.go:26-45`; `pkg/protocol/runtime.go:19-40`; `pkg/transport/transport.go:5-10` | 一个 `App` + 一个 `Agent` 经 ACP server 暴露；protocol 只认 `Runtime`/`Conn`。 |
| D3 | 部分准确 | `subcommand/run/run.go:471-490`; `subcommand/send/send.go:71-84`; `subcommand/run/watch_model.go:465-482` | TUI / 默认 watch / send 成立；`watch --since` 直接读 `events.jsonl`（`subcommand/run/watch_model.go:458-462,505-506`），`history/ls` 也不是 ACP。 |
| D4 | 准确 | `pkg/app/protocol.go:26-45`; `pkg/protocol/runtime.go:19-40`; `pkg/transport/stdio.go:25`; `pkg/transport/unixsocket.go:26` | 分层与两种 transport 均实现；protocol 源码不含 socket/文件句柄。 |
| D5 | 与代码冲突 | `pkg/protocol/acp.go:559,668,689,703,728-756`; `pkg/protocol/acp_config.go:59-65` | 除 `model switch → config_option_update` 外映射成立；全仓库未找到 emit `config_option_update`，model catalog 在 result 的 `configOptions`/`config_options`/`_meta.config_options`。 |
| D6 | 部分准确 | `subcommand/acp/acp.go:33-42`; `subcommand/run/run.go:281-319,383-390`; `subcommand/send/send.go:91-130`; `subcommand/kill/kill.go:42-65` | 主要路径成立；`ai acp` 还注册 run/control socket；`send --wait` 实际等 `_turn_end` 而非 response `stopReason`；kill 还要 SIGTERM。 |
| D7 | 准确 | `pkg/protocol/acp_extension_test.go:77-83,128`; `pkg/transport/transport_test.go:14,44,91`; `pkg/protocol/acp_client_test.go:35`; `pkg/protocol/acp.go:760-788` | extension tests、stdio/Unix round-trip+并发、client load/prompt 迁移、legacy 移除均有代码或测试证据。README 更新为流程性声明，未单独核对。 |

## C. 代码里有、文档没写的重要行为

- C1 `ai acp` 并非裸 stdio server：同时注册 run meta、events 镜像与 Unix control socket，因此 `ai ls/send/watch` 能看见它。`subcommand/acp/acp.go:5-8`；`subcommand/run/run.go:113-130`。把 `acp` 简化为纯管道会丢可管理性。
- C2 `session/load` 忙时返回 `-32600`，避免与在途 prompt 交错；文档未提拒绝条件。`pkg/protocol/acp.go:325-333`。
- C3 model catalog 的三拼写随 `session/new/load/set_config` result 返回，是 host 兼容面。`pkg/protocol/acp_config.go:59-65`；`pkg/protocol/acp.go:291-300,345-347`。
- C4 `Hub` 对 load replay 按请求连接缓冲，对普通 notification 广播，对 response 按 id 回原连接。`pkg/transport/hub.go:126-180`；`pkg/transport/hub_test.go:143`。并发 client 语义依赖它。
- C5 `_turn_end` 先于 `session/prompt` response 发出。`pkg/protocol/acp.go:772-788`。这是 `send --wait` / `--follow` / `ls` idle 的共同边界。
- C6 `send --wait` 用 `_turn_end` 结束等待，不解析 response `stopReason`。`subcommand/send/send.go:91-130`。
- C7 `watch --since` 直接 seek `events.jsonl`，TUI 与 `--follow` 才走 ACP。`subcommand/run/watch_model.go:458-462,503-506,557-607`。
- C8 `kill` 优雅路径先 `Cancel`，再 SIGTERM，未退出才 SIGKILL。`subcommand/kill/kill.go:42-65`。
- C9 `session/new` 接受 `cwd` 但忽略，workspace 在进程启动时绑定。`pkg/protocol/acp.go:272-289`。
- C10 `session/set_config_option` 还有 `session/set_config_options` / `session/set_model` / `config/set_option` 三个 alias。`pkg/protocol/acp.go:243-248`。
- C11 ACPClient 的 `_session_load_end` / `_request_error` 是内部标记，不是 wire update。`pkg/protocol/acp_client.go:44-46,182,431`。
- C12 `serve` 进程跨 turn 常驻，`agent_end` 不退出，靠 `_turn_end` 回到 idle。`subcommand/run/run.go:383-390`。
- C13 `session/load` 会重建 base context 与 compactor，并把历史灌入 `RecentMessages`。`pkg/app/rpc_session_handlers.go:25-49`；`pkg/app/rpc_helpers.go:99-140`。
- C14 `set_config_option` 的 model catalog 也写入 `_meta.config_options`，不是只发 update。`pkg/protocol/acp.go:343-347`。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D2 | 单 kernel + ACP 唯一 public protocol（`pkg/app/protocol.go:26-45`; `pkg/protocol/acp.go:231-252`） | ACP 是公开前端，但 ctl JSONL 也是事实上的本地控制协议（`modules/ctl/protocol.ta:1-2`; `modules/ctl/server.ta:182-239`） | 行为不同 |
| D3 | built-in TUI / watch / send 都走 ACP（`subcommand/run/run.go:471-490`; `subcommand/send/send.go:71-84`; `subcommand/run/watch_model.go:465-482`） | ACP 只 stdio（`src/acp_io.ta:1-4`; `docs/modules/10-acp.md:9`）；watch/send 走 ctl TCP loopback（`src/main.ta:290-291`; `src/transport.ta:1-3`） | 行为不同 |
| D4 | app/protocol/transport 三层，`Runtime`/`Conn` 窄接口（`pkg/protocol/runtime.go:19-40`; `pkg/transport/transport.go:5-10`） | `modules/acp/server.ta:1-4,16-24` 只依赖窄 `Conn`/`Runtime`；`src/transport.ta:1-3` 隔离 tcp | 一致 |
| D5 | 除 model switch 外全部 event 映射成立，无 `config_option_update` emit（`pkg/protocol/acp.go:728-756`; `pkg/protocol/acp_config.go:59-65`） | 6 个 `_` update 与标准 update 同名，明确不实现 `config_option_update`（`docs/modules/10-acp.md:11,74`）；按代码对齐 | 一致 |
| D6 | `ai acp` stdio + 同 server Unix；`serve` 长驻；recovery 用 `session/load` 水合（`subcommand/acp/acp.go:5-8`; `subcommand/run/run.go:383-390`; `pkg/app/rpc_session_handlers.go:25-49`） | ACP 无 Unix transport；`session/load` 只读 WAL 回放（`src/main.ta:706-716`; `modules/acp/server.ta:159-184`）；Runtime 无 hydrate op（`modules/acp/server.ta:20-24`） | 行为不同 |
| D7 | 移除 `ai rpc` / `pkg/rpc` / custom socket command，迁移到 ACP（`cmd/ai/main.go:26-49`; `subcommand/run/run.go:281-319`） | ai6 无 `ai rpc` / `pkg/rpc`（`src/main.ta:61-88`）；ctl 是自有 JSONL 控制协议（非旧 flat event translator） | 一致 |
| C1 | `ai acp` 注册 run + Unix control socket（`subcommand/acp/acp.go:5-8`; `subcommand/run/run.go:113-130`） | ACP 入口只接 stdio（`src/acp_io.ta:1-4`），run 注册在 ctl 侧（`modules/ctl/registry.ta:107`; `modules/ctl/paths.ta:26-27`） | 行为不同 |
| C2 | load 忙时 `-32600`（`pkg/protocol/acp.go:325-333`） | `validate_load(params, busy)` 拒绝忙 session（`modules/acp/server.ta:164-168`; `modules/acp/protocol.ta:343`） | 一致 |
| C4 | Hub 按 id 路由 response、按连接缓冲 replay（`pkg/transport/hub.go:126-180`） | ctl server 用 seq/subscriber 广播（`modules/ctl/server.ta:182-239,310-333`），无 ACP Hub | 行为不同 |
| C5 | `_turn_end` 先于 prompt response（`pkg/protocol/acp.go:772-788`） | ACP `TurnEnd` 事件先于完成（`modules/acp/server.ta:399-434`）；ctl 也有 `TurnEnd`（`modules/ctl/protocol.ta:1-2`） | 一致 |
| C6 | `send --wait` 等 `_turn_end`（`subcommand/send/send.go:91-130`） | ctl `prompt` + `wait=true` 等下一条 `TurnEnd`（`modules/ctl/server.ta:182-217`; `modules/ctl/client.ta:47`） | 行为不同 |
| C7 | `watch --since` 文件旁路（`subcommand/run/watch_model.go:458-462,505-506`） | 未找到证据：ai6 watch 走 ctl subscribe（`src/main.ta:290-291`），无等价文件旁路读取 | 缺失 |
| C8 | kill = `Cancel` + SIGTERM（`subcommand/kill/kill.go:42-65`） | ctl `shutdown` → wait → SIGKILL，无 ACP cancel（`modules/ctl/kill.ta:1-2,33,61`） | 行为不同 |
| C10 | `set_config_option` 四拼写（`pkg/protocol/acp.go:243-248`） | 同样四拼写（`modules/acp/protocol.ta:238-248`） | 一致 |
| C13 | `session/load` 水合 base context / compactor + history（`pkg/app/rpc_session_handlers.go:25-49`; `pkg/app/rpc_helpers.go:99-140`） | 只回放 WAL，无 Runtime hydrate op（`src/main.ta:706-716`; `modules/acp/server.ta:20-24,159-184`） | 缺失 |

## E. 建议

- **纳入设计**：D2/D4/D7 — 单 kernel、ACP + 窄 `Conn`/`Runtime`、legacy RPC 移除都有实现证据，适合作为 ai6 内核边界。
- **修正后纳入**：D3 — 写「TUI/send/默认 watch 走 ACP，`watch --since` 是 events.jsonl 旁路」，不要写「所有 CLI 都走 ACP」。
- **修正后纳入**：D6 — 把 `send --wait` 的边界改成 `_turn_end`，并把 kill 的 SIGTERM 补偿、`ai acp` 注册 run/control socket 写进去。
- **修正后纳入**：D5 — 从 event mapping 删除 `model switch → config_option_update`，改写成 catalog 随 result 返回。
- **纳入设计**：C2/C4/C5/C13 — load 忙拒绝、Hub replay 路由、`_turn_end` 先于 response、load 水合是迁移最容易漏的运行时语义。
- **只作背景**：D1 的 branch / checklist / Phase 清单与 D7 的 README 更新；它们是流程记录，不是可观测契约。
- **丢弃**：把 `config_option_update` 当作已实现映射，以及「`session/prompt` response 的 `stopReason` 是 CLI 等待边界」的说法。

## F. 需要用户拍板的问题

1. ai6 是否接受 ctl JSONL 作为 `serve/watch/send/kill` 的第二前端，还是要求全部收敛到 ACP？
2. 是否要把 ACP 扩展到 Unix socket（对齐原版 `ai serve`），还是保留 stdio-only ACP + TCP loopback ctl？
3. `session/load` 是否要在 P0 实现原版式 agent context / compactor 水合，而不是只回放 WAL？
4. `ai acp` 是否保持同时注册 run meta / control socket，还是简化成纯 stdio server？
5. 是否把 `_turn_end` 定为 ai6 的统一 turn 边界，即使它属于 ACP 的 `_` 扩展？