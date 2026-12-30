# adr-001-rpc-first-design.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- **D1** 决策：选 RPC over stdin/stdout，使用 JSON-RPC 协议。（`001-rpc-first-design.md:16-18`）
- **D2** Agent core 专注逻辑、不负责通信；client 代码独立；两者有清晰契约。（`:30-34`）
- **D3** 可在测试中 mock RPC，避免子进程复杂度。（`:36-39`）
- **D4** 缺点：需要独立 client binary 供直接使用。（`:46-48`）
- **D5** 缺点：RPC 响应与 debug 输出共享 stdout/stderr，需谨慎处理。（`:50-52`）
- **D6** 缓解措施：提供简单 CLI wrapper 供直接使用。（`:88-93`）
- **D7** 缓解措施：维持向后兼容的 RPC 协议、文档化接口。（`:91-92`）
- **D8** 拒绝 HTTP API：本地工具不需要端口管理/网络开销。（`:64-70`）
- **D9** 拒绝 CLI-based interface 作为 agent↔client 主接口。（`:56-62`）

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 准确 | `pkg/protocol/acp.go:3-6`；`pkg/transport/stdio.go:10-11,25`；`subcommand/acp/acp.go:32-33` | framing 是 newline-delimited JSON-RPC 2.0，stdio 是正式 transport，`ai acp` 是入口。 |
| D2 | 准确 | `pkg/agent/loop.go:190-200`；`pkg/protocol/acp.go:5-6`；`pkg/app/rpc_app.go:96-101` | 同一 `protocol.Handler` 复用在 stdio 与 Unix-socket transport；agent loop 不感知 RPC。 |
| D3 | 部分准确 | `pkg/protocol/acp_test.go:22,100-107`；`pkg/e2e/e2e_test.go:208-235` | 单测确实用内存 Conn mock JSON-RPC；但仓库也有大量真实子进程 E2E，“无子进程复杂度”只在单测层成立。 |
| D4 | 准确 | `pkg/protocol/acp_client.go:61-82`；`subcommand/send/send.go:208` | 有独立 `ACPClient`；`ai send` 作为独立 client 走 Unix socket。 |
| D5 | 部分准确 | `subcommand/acp/acp.go:32-33`；`pkg/transport/stdio.go:10-11`；`pkg/app/rpc_app.go:8,332` | stdout 是协议信道这一点被明确保护（启动错误写 stderr）；但代码还有独立 pprof HTTP 端点，日志/调试并非全部与 RPC 共用 stdout/stderr。 |
| D6 | 准确 | `cmd/ai/main.go:27-48`；`subcommand/acp/acp.go` | `cmd/ai` 提供 `acp`/`run`/`serve`/`watch`/`send`/`kill` 等 wrapper。 |
| D7 | 准确 | `pkg/protocol/acp.go:9,22-26,246-259` | `protocolVersion: 1` 固定，多个 set-config 别名并存，属于兼容措施。 |
| D8 | 部分准确 | `pkg/app/rpc_app.go:332`；`pkg/llm/client.go:10` | 没有面向 agent 控制的 HTTP API（准确），但存在 pprof 的 `http.ListenAndServe` 调试端点；HTTP 只用于出站 LLM 调用。 |
| D9 | 部分准确 | `cmd/ai/main.go:34-48`；`subcommand/run/run.go` | CLI 子命令确实存在且承担直接使用场景；但它们是 `ai serve`/`send` 控制面，不是被拒绝的“每次 spawn agent 的 CLI 接口”。 |

## C. 代码里有、文档没写的重要行为

1. `pkg/protocol/acp.go:5-6` — **同一 handler 同时服务 stdio 与 Unix-socket**；ADR 只写了 stdin/stdout，漏了本地 socket 这条主路径。
2. `subcommand/acp/acp.go:32` — 启动错误必须写 stderr，因为 stdout 是 ACP 信道；这是 ADR “mixed output” 风险的实际化解方式。
3. `pkg/transport/stdio.go:28-29` — stdio framing 缓冲初始 4MB、上限 16MB；超出会失败，属于协议硬约束。
4. `pkg/transport/stdio.go:13-15` — `Close()` 会取消内部 reader，使阻塞中的 `ReadMessage` 以 EOF 退出；生命周期语义 ADR 未提。
5. `pkg/protocol/acp.go:9-26` — 实际实现的方法是 ACP 子集（6 个方法 + 通知），不是泛化 JSON-RPC 服务；迁移时应按方法清单而非“任意 RPC”。
6. `pkg/protocol/acp.go:13-18` — `session/prompt` 中首个 token 命中已注册命令会同步执行并立即返回 `end_turn`，`/skill:<name>` 走 skill 展开。
7. `pkg/protocol/acp.go:28-30` — 模型目录以 config option category `"model"` 在 `session/new`/`session/load` 结果里广播；这是编辑器集成的关键契约。
8. `pkg/app/rpc_app.go:332` — 调试 pprof HTTP 服务受 `debugAddr` 控制，虽有 HTTP 监听但与控制协议无关。
9. `cmd/ai/main.go:30-48` — `-h/--help`、`models`、`acp`、`run`、`serve`、`watch`、`ls`、`send`、`kill`、`history`、`login-codex` 的完整入口清单。
10. `pkg/e2e/acp_lifecycle_test.go:40-41` — Unix-socket 生命周期用 `ai serve` 测，与 ACP stdio 测试分离，形成两条黑盒入口。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1 | JSON-RPC 2.0 over stdio（`acp.go:5`） | `docs/modules/10-acp.md:3-5`；`src/acp_io.ta` | 一致 |
| D2 | 同一 handler 跨 stdio + Unix socket（`acp.go:5-6`） | `docs/modules/10-acp.md:5-7` 明确不实现 serve 的 Unix-socket ACP；ctl socket 是兄弟前端 | 行为不同（有意拆分） |
| D3 | 内存 Conn mock 单测（`acp_test.go:22`） | `tests/acp_io_test.ta`、`tests/acp_server_test.ta` fake Conn | 一致 |
| D4 | 独立 ACPClient（`acp_client.go:61`） | `docs/modules/10-acp.md:11` 明确不实现 ACPClient | 缺失（有意偏离） |
| D5 | stdout 只承载协议帧（`subcommand/acp/acp.go:32`） | `docs/modules/10-acp.md:22-25` 同约束 | 一致 |
| D6 | CLI wrapper（`cmd/ai/main.go:27-48`） | `src/main.ta`、`docs/modules/07-ctl-subagent.md:3` | 一致 |
| D7 | `protocolVersion: 1` + set-config 别名（`acp.go:9,246`） | `modules/acp/protocol.ta:244-246,258` 实现同一组别名 | 一致 |
| C1 | 同 handler 双 transport | `docs/modules/10-acp.md:5-7` 拆成 ACP stdio + ctl JSONL 两套 | 行为不同 |
| C5 | ACP 方法子集 6 个 | `docs/modules/10-acp.md:5-11` 明确 6 方法 + 排除项 | 一致 |
| C6 | `/skill:<name>` 展开走 prompt（`acp.go:17-18`） | `modules/acp/protocol.ta:620-622` 明确 `/skill:` 非命令，`src/main.ta:438-441` 走普通 prompt 展开 | 一致 |
| C10 | serve socket 生命周期 E2E（`acp_lifecycle_test.go:40`） | `tests/acp_smoke.sh`、`docs/modules/07-ctl-subagent.md:3` | 一致 |

## E. 建议

- **纳入设计**：JSON-RPC 2.0 / NDJSON framing、stdout 为协议信道且日志只走 stderr、stdin EOF 优雅退出——`pkg/protocol/acp.go:3-6`、`subcommand/acp/acp.go:32`。
- **纳入设计**：原版实际实现的 6 方法清单与 `protocolVersion: 1`，而非泛化“任意 RPC”（`pkg/protocol/acp.go:8-26`）。
- **修正后纳入**：ADR 的“单一 RPC 接口”应改成“ACP stdio 前端 + ctl JSONL 控制面双前端”，因为 HEAD 与 ai6 都已分成两条路径。
- **只作背景**：ADR 中关于编辑器外交、LSP 类比、被拒方案的成本论证（不属于可观测契约）。
- **丢弃**：“不要独立 client”的表述——HEAD 有 `ACPClient`，ai6 有意不做；作为 ai6 的显式偏离记录即可。

## F. 需要用户拍板的问题

1. ai6 保持“ACP stdio + ctl JSONL 双前端”拆分，还是要在未来统一成一个 handler（原版是统一的）？
2. ai6 明确不实现 `ACPClient`（原版有），是否接受这个有意偏离并写进 `tests/ORIGIN.md`？
3. 原版 `session/prompt` 的首 token 命令同步执行 + `/skill:` 展开语义（`acp.go:13-18`）是否属于要迁移的 ACP 契约？
4. 是否需要在 ai6 设计中固定 `protocolVersion: 1` 与 set-config 别名，以兼容原版客户端？