# 10 — ACP stdio 前端（JSON-RPC 2.0 / NDJSON）

## 1. 职责 / 非职责

**职责**：让 ACP agent 被外部客户端（AionUi 等）以 stdio 管道或 run 目录 `control.sock` UDS 驱动（两条 transport 共用同一 framing + `Conn` + Hub）：读 NDJSON 请求，按 JSON-RPC 2.0 路由原版 ai 已实现的 6 个方法，把 agent 事件翻成 `session/update` 推给客户端；stdio 在 stdin EOF 时优雅退出。协议层只持有注入的 `Conn` / `Runtime`。

**非职责**：

- `ai acp` 保留 stdio 入口；新 run 的 `send/watch/kill` 默认走 run 目录 `control.sock` 的 UDS ACP（§16/§17，W2-3/W2-4），stdio 与 UDS 是同一协议层下的两条 transport；未声明 ACP 的 run 和 `kill` 的故障清理仍保留 legacy loopback TCP JSONL 兼容分支，已声明 ACP 的 `send/watch` 不降级，不是并列前端；不实现 `ai run` TUI。
- 不实现原版 `ACPClient` 及其客户端内部标记 `_session_load_end` / `_request_error`；ai6 自身只使用 W2-4 的窄客户端 seam（§17），AionUi 仍是外部客户端。
- 不实现 `ping`、`authenticate`、`fs/*`、`terminal/*`、MCP transport、image/audio，也不实现 schema 声明但原版代码未 emit 的 `plan`、`config_option_update`、`current_mode_update`、`session_info_update`。
- 不做完整 JSON Schema validator；不用 `tcp.connect` / `os.read_file` / `process.run` / 裸 stdout 写日志。

## 2. 可观测边界（黑盒视角）

| 观测点 | 形式 | 例子 |
|---|---|---|
| 输入 | stdin 的 NDJSON 行（经 fake `Conn` 注入即可测 L1） | `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` |
| 输出 1 | stdout 的 NDJSON 响应/通知；一行一条，JSON-RPC 信封 | `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,...}}` |
| 输出 2 | stderr 的日志/启动诊断（不属于协议流） | `acp: listening on stdio` |
| 输出 3 | 注入 `Runtime` 收到的能力调用 | `enqueue_prompt` / `cancel` / `load_session` / `set_model` |
| 退出码 | stdin EOF 后进程退出状态 | 0（正常关闭）；无残留 pending 响应 |
| 不依赖 | 真实 fd、socket、文件系统、LLM 实现 | L1/L2 全用 fake |

**关键**：stdout 是协议信道，任何日志写入 stdout 都会破坏帧；L1/L2 不打开真实 fd，L3 才跑真实 `ai acp`。

## 3. 契约（TA 语法示意）

```ta
// 协议层只认窄 Conn；fd 0/1 的适配只在 src/transport_stdio.ta，
// src/acp_io.ta 仅为旧调用点保留薄适配。
type AcpConn {
  id: String,                       // 连接身份；协议层不解释其格式
  read_line: fn(target: Pid),       // 异步投递 Line(line) 或 'eof
  write_line: fn(String) -> Int,    // 0 成功 / -1 失败；一次一条完整 JSON 行
  close: fn()                       // EOF 时释放连接；不产生 wire 帧
}
type AcpRuntime {
  session_id: fn() -> String,
  enqueue_prompt: fn(Json) -> Unit, // agent TurnEvent 回流由 deps 注入
  cancel: fn() -> Unit,
  load_session: fn(String) -> Json,
  set_model: fn(String, String) -> Json,
  commands: fn() -> Json,
}

fn handle_line(conn: AcpConn, rt: AcpRuntime, line: String) -> Unit
```

不变量：每个带 `id` 的 request 至多一个响应；notification（无 `id`）永不产生响应；所有写出必须经 `write_line`，不拼接裸 stdout。

模型 catalog 的选项和当前值均使用 `provider/id`，包含实际活动模型；旧客户端裸 ID 仅在唯一匹配时接受，歧义时拒绝。切换响应返回规范全名，三种 catalog 拼写一致。见 `acp/model-qualified-catalog`。

## 4. 状态归属与并发

- stdio 与 Unix socket 各有 ACP server actor；每个 actor 独占当前 `sessionId`、活动 prompt 的 request ID 与延迟 follow-up 队列。Unix Hub 按连接路由响应。
- 生产入口在启动 prompt 的同一状态转换内绑定 turn ID 与响应槽。排队 prompt 保留独立 sink；只有匹配 ID 的用户终态可结束该槽。忙时 `session/load` 仅允许只读回放当前 session，不水合；其他 session 仍拒绝；`steer` 取消活动回合并优先启动替代回合，不占原请求的响应槽。
- stdio、Unix socket 与 legacy 控制共用长寿命 wrapper 和外层 agent；ACP prompt 按回合携带独立 sink。`session/load` 先激活目标会话并回放；下一轮由共享 agent 在 turn 锁内读取压缩后的可见历史并水合。
- `initialize.params._meta.turn_correlation: true` 仅为该连接启用 `_task_wake_end`。唤醒终态使用准入时的 sid，不结束用户 prompt，也不广播给未协商连接。
- Unix Hub 提供可信连接编号，排队 prompt 保留原编号。连接的普通 steer 和 `/abort` 可请求取消活动回合；ACP `session/cancel` 仍限活动请求的连接。steer 入队并等待取消收尾后优先启动；follow-up 不取消。取消 `task_wait` 只停止等待，不停止后台任务。
- 所有 stdout 写入经单一 `write_line` 串行；事件从 agent 回流到 `session/update` 的映射由注入的 emitter 调用 actor，不跨 actor 直接改状态。
- stdin EOF 由最外层 IO adapter 转成 actor 消息：清 pending、通知 Runtime 关闭、退出。

## 14. W2-1：Conn 契约与 framing 单一实现（可观察边界）

- **职责边界**：`modules/transport/conn.ta` 只定义连接身份、异步读一行、写一行返回值与关闭；`modules/transport/framing.ta` 是 ai6 唯一一份「字节流 → 行」「行 → 字节流」实现。stdio 与后续 socket 共用这两者；协议层不接触 fd、不做 poll、不假设单客户端。
- **不变量**：完整帧以 `\n` 结束且恰好一个尾换行；无换行余量在 EOF 前不成帧，EOF 时交给上层判定（半帧产生 `-32600`，不产生合法 result）；`write_line` 的 `-1` 必须原样上抛，不得静默改成成功。连接身份可区分；EOF 后协议层调用 `close`，但 `close` 不写任何 wire 帧。
- **W2-1 当时范围（后续 W2-3/W2-4 已开 Unix socket、Hub 与 CLI 切换）**：本棒只统一 Conn/framing；`src/acp_io.ta` 仅保留旧入口的薄委托（先加后删），不得再含第二份分帧逻辑。

| 规则 | 内容 | 向量 |
|---|---|---|
| R10.11 | 分片到达的同一帧在两份 Conn 上聚合为同一条 NDJSON 输出，字节相等 | `transport/framing-split-fake-conn` |
| R10.12 | 尾部无换行半帧在 EOF 时只产生 `-32600`，不产生合法 result | `transport/framing-tail-eof` |
| R10.13 | `write_line` 写失败返回 `-1`，不可静默成功 | `transport/conn-write-failure` |
| R10.14 | 连接身份可区分；EOF 后 server 调 shutdown 与 close，wire 不变 | `transport/conn-identity-close` |

## 15. W2-2：Hub 多连接汇聚（可观察边界）

`modules/transport/hub.ta` 对上实现一条 `Conn`，对下汇聚任意条 fake/真实 `Conn`。所有状态在 Hub actor 内；写操作派给临时 actor 后以 `WriteDone` 回执收口，避免 `Conn.write_line` 内部的 `recv()` 抢走 Hub 邮箱。原版锚点是 `/Users/genius/project/ai/pkg/transport/hub_test.go` 的六个测试；wire 帧形状与错误码未动。

| 规则 | 内容 | 向量 |
|---|---|---|
| R10.15 | 带 id 的请求在 Hub 内改写为唯一 uid；response 按 uid 精确回原连接，并恢复客户端原 id；同 id 不串话 | `transport/hub-response-routing` |
| R10.16 | 无 id 的 `session/update` 通知广播给所有存活连接，逐字节一致 | `transport/hub-notification-broadcast` |
| R10.17 | `session/load` 期间 update 先缓冲；成功时按原顺序只回放给发起连接，随后回恢复 id 的 response，其他连接收不到 | `transport/hub-load-routing` |
| R10.18 | load 以 error response 结束时，缓冲的 update 广播给所有连接；error 只回发起连接并恢复原 id | `transport/hub-load-failure-broadcast` |
| R10.19 | 发起 load 的连接 EOF/写失败时，activeLoad 标记 aborted、缓冲丢弃；`hub.removed` 可观察到该连接 id | `transport/hub-load-disconnect-drops` |
| R10.20 | `close` 让阻塞中的读取收到 `'eof`（对应原版 `io.EOF`），idempotent | `transport/hub-close-unblocks-read` |
| R10.21 | 单连接写失败只移除该连接（`code=-1`），不影响其他连接的广播/response；失败原因以 `hub.removed` 暴露 | `transport/hub-write-failure-isolation` |
| R10.26 | 健壮性补强（偏离登记 hangfix）：对端卡死（不读 socket，VM 重放 `net.write` 永久挂起）时，写在 `WRITE_STALL_MS`（默认 10s）内返回 -1，不永久阻塞上游 ACP server；卡死 slot 被 fail_slot 移除，健康连接不受影响，后续请求仍正常路由 | `transport/hub-write-stall-bounded` |
| R10.27 | 健壮性补强（偏离登记 hangfix）：hub 与 transport 所有同步往返带唯一 tag + timer 兜底；hub/ctl actor 死亡或无响应时调用方在有限时间得 -1（read/write/close/add_conn/removed/send_line/connect/reserve/listen/stop 等），永不永久阻塞 | `transport/hub-write-stall-bounded`（timer 兜底路径同型） |

## 16. W2-3：run 目录 `control.sock`（可观察边界）

`serve` 与 `ai acp` 都在 `<run_dir>/control.sock`（D11 命名以 `control.sock` 为准）再开一条 ACP 入口；协议层仍是同一套 framing + Conn + W2-2 Hub，wire 帧形状不变。从 W2-4 起，新 run 的 `send/watch/kill` 默认走这条 ACP 入口，legacy loopback `socket` 的 ctl JSONL 兼容边界见 R10.26。

| 规则 | 内容 | 向量 |
|---|---|---|
| R10.22 | socket 文件权限 0600；路径按 run 目录计算；活 socket 不抢占（`in_use`），stale socket 下次 listen 自动清理重建 | `transport/unix-control-path`, `transport/unix-mode-0600`, `transport/unix-live-in-use`, `transport/unix-stale-rebind` |
| R10.23 | accept 到立即 EOF（stale 探测副作用）只关闭该连接，后续客户端仍能收发 | `transport/unix-accept-eof-harmless` |
| R10.24 | 正常退出移除 socket 文件；kill -9 留下的 stale 文件由下次启动清理 | `transport/unix-close-removes-socket`, `transport/unix-stale-rebind` |
| R10.25 | `ai acp` 同时注册 run.json（含 `acpSocket`）并开 socket，`ai ls` 可见；stdio 入口不变 | e2e（隔离 HOME）；`transport/unix-control-path` |

## 17. W2-4：ACP client seam（CLI → ACP，legacy 降级）

`modules/acp/client.ta` 是 CLI 侧新增的窄 seam：UDS `initialize` → `session/new`（send 绑定 server 的 session state）/ `session/load`（watch 回放）/ `session/prompt` / `session/cancel`（kill notification），并把 ACP `session/update` 映射为现有 ctl 事件行。`session/prompt` 正文按 ACP `prompt` block 发送（服务端 `prompt_text` 只读 `params.prompt`）。wire 帧与错误码不变；`modules/acp/protocol.ta` 的服务端构造语义未改。

| 规则 | 内容 | 向量 |
|---|---|---|
| R10.26 | 非空 `acpSocket` 指定 ACP：在线 `send/watch` 缺 `session`、pid 已死、socket 文件不存在或 `initialize` 失败均报错，不改走 TCP。未声明 ACP 时可用 legacy `socket`；`kill` 保留原有清理分支（见 07 §11） | `acp/client-route` |
| R10.27 | 帧顺序固定 `initialize` → `session/new` / `session/load` / `session/prompt`；`session/cancel` 为无 id 的 notification；响应按 request id 关联；每收到一帧必须续读 | `acp/client-frames`, `acp/client-bounded-wait` |
| R10.28 | 兼容映射覆盖现有消费者依赖的 `TurnStart/TextDelta/ThinkingDelta/ToolStart/ToolEnd/TurnEnd`；D19/W3-4b 起 `usage_update` 单独落成 `ContextUsage(used, size)` 字面行，不再借用 `TokenUsage(input, output)`；回放中的 `user_message_chunk` 不输出，live prompt echo 合成 `TurnStart`；`--since`/`__seq`/完整词表留 W3 | `acp/client-compat-map`, `acp/client-usage-update` |
| R10.29 | 连接、握手、请求等待均有上限，超时返回可读错误并关闭连接，不静默挂起 | `acp/client-bounded-wait` |
| R10.30 | `run.json` 增补 `session`（D15），`serve` 写 `session-<id>-<createdAt>`，`ai acp` 写注册时的活动 sid；其余 G3.1 字段差异见 `tests/ORIGIN.md` | `ctl/run-json-session-field` |
| R10.31 | 客户端写帧失败（`0/-1`）不得当成成功：`send` 的 `session/new` / `session/prompt` 非零退出、原版文案 `error sending message: write <stage> failed` 且不打印成功 ack；`watch` 的 `session/load` 与 `kill` 的 `session/cancel` 同样返回非零并给出可读错误 | `acp/send-write-failure`, `ctl/kill-acp-write-failure` |
| R10.32 | 非 `--wait` 的 slash 文本（trim 后首字符 `/`）不得 fire-and-forget：开 2s 短窗读回 server 必回的那一帧——result → ack `message sent to run <id>` 一次 + exit 0；error（`CommandFail`）→ 不打印 ack、`error.message` 逐字进 stderr、exit 1；短窗无帧才回落 fire-and-forget（ack 一次 + exit 0）。非 slash 非 `--wait` 仍写完帧即收口；`--wait` 不因 result 帧收敛（见 `acp/send-wait-turn-end`） | `acp/send-slash-reply`, `acp/send-nonwait-fire-and-forget` |

## 5. 行为规则

| 规则 | 内容 | 向量 |
|---|---|---|
| R10.1 | NDJSON 帧：stdin 一行一条 JSON-RPC 2.0 消息，stdout 一行一条响应/通知；帧以换行结束 | `acp/ndjson-frame` |
| R10.2 | stdout 仅 JSON-RPC；启动诊断与错误日志走 stderr | `acp/stdout-only-jsonrpc` |
| R10.3 | 信封校验：`jsonrpc=="2.0"`、request 必须回显 `id`；notification（无 `id`）无响应 | `acp/envelope-notification` |
| R10.4 | dispatch 恰好 6 个方法：`initialize` / `session/new` / `session/load` / `session/prompt` / `session/cancel` / `session/set_config_option`；其余 `-32601` | `acp/dispatch-six` |
| R10.5 | `initialize` 忽略客户端版本，固定回整数 `protocolVersion:1` + `loadSession:true` + `promptCapabilities.embeddedContext:true` | `acp/initialize` |
| R10.6 | `session/new` 回非空 `sessionId` + model catalog 三拼写（`configOptions` / `config_options` / `_meta.config_options`），随后推 `available_commands_update`；prompt 在途时 request 幂等回当前 sid + 同一 catalog/commands（不重入 history/hydrate/new_session），notification 静默 | `acp/session-new`, `acp/new-busy` |
| R10.7 | `session/load` 校验非空 `sessionId`（`-32602`）并在 prompt 在途时只允许回放当前 session（不水合），其他 session 拒绝（`-32600`） | `acp/session-load-validate` |
| R10.8 | `session/load` 回放历史为固定顺序 update，末尾推 `available_commands_update`，响应 `stopReason:"end_turn"` | `acp/session-load-replay` |
| R10.9 | `session/prompt` 校验 `sessionId` 与非空文本（`-32602`），正常路径先回显 `user_message_chunk` | `acp/session-prompt-validate` |
| R10.10 | `session/prompt` 响应延迟到 `agent_end`，`stopReason` 仅 `end_turn` / `cancelled` | `acp/prompt-deferred` |
| R10.11 | `session/cancel` 是 notification：不回响应，置 cancel 标志并 abort；在途 prompt 仍由 `agent_end` 回复 | `acp/cancel` |
| R10.12 | `session/set_config_option` 及 3 个别名接受扁平/嵌套参数，`model` 选择后回 catalog；未知 id/value 为 `-32602` | `acp/set-config-option` |
| R10.13 | 错误码只用 `-32600` / `-32601` / `-32602`；格式错误和坏 `jsonrpc` 归 `-32600`，不使用 `-32700` | `acp/error-codes` |
| R10.14 | 7 种标准 `session/update`：`user_message_chunk` / `agent_message_chunk` / `agent_thought_chunk` / `tool_call` / `tool_call_update` / `available_commands_update` / `usage_update` | `acp/update-standard` |
| R10.15 | 6 种 `_` 扩展 `session/update`：`_compaction` / `_error` / `_llm_retry` / `_loop_guard` / `_tool_call_recovery` / `_turn_end`，数据在 `_meta`。`_llm_retry` 的生产者自 issue #514 起在 TA 接通（`agent.types.LlmRetry` → `adapt_event` 透传 `_meta`，只在 `outcome="scheduled"` 时发；TUI 消费端早就存在），`_meta` 键名沿用原版 `LLMRetryInfo`（`attempt`/`maxRetries`/`delay` 纳秒/`errorType`/`error`）。TA live `_turn_end._meta` 带 `reason`（`cancelled` / `error` / `end_turn`），Go 不带 `reason`（只有 `success` + 失败时 `error`），WAL 回放沿用 `done` / `error` | `acp/update-extensions`, `acp/llm-retry-update` |
| R10.16 | 事件→update 映射：`text_delta` / `thinking_delta` / usage / tool start/end / `agent_end` 分别翻成对应变体，内部 bookkeeping 事件不外发 | `acp/event-mapping` |
| R10.17 | 发送顺序：user text 先；同一批 tool_call 全在 tool_call_update 之前；`_turn_end` 先于 prompt 响应 | `acp/update-order` |
| R10.18 | slash command 在协议层快速应答：有可见文本时一条 `agent_message_chunk`（真实 sessionId）+ result `{"stopReason":"end_turn"}`（handler result 非 nil 时带 `_meta.commandResult`）；失败时 `/<name> failed:` 可见 chunk 与 JSON-RPC error 都发；帧只写请求方 conn，不进 replay/WAL（S4/I8） | `acp/slash-command`, `acp/slash-reply-path` |
| R10.19 | stdin EOF → 优雅 shutdown：清 pending、通知 Runtime、进程退出且无额外 stdout 帧 | `acp/eof-shutdown` |
| R10.20 | 协议层只依赖注入的 `Conn` / `Runtime`；源码无 `tcp.connect` / `os.read_file` / `process.run` / 文件句柄操作 | `acp/injected-io` |
| R10.21 | conformance 用结构化断言（信封、字段、类型、枚举、错误码）；`_` 扩展豁免；schema 声明但原版未 emit 的变体不得出现 | `acp/structured-conformance` |

## 6. 错误与边界

- 格式错误行 / `jsonrpc != "2.0"` → `-32600`（无 `id`）；未知方法 → `-32601`；参数不合法 → `-32602`。不使用 `-32700`。
- `session/load` 在途 prompt 时当前 session 只读回放，其他 session → `-32600`；原版对并发第二个 prompt 没有协议层保护，不新增「busy」错误。
- `session/load` 只加载 ai6 自有 WAL；旧 `~/.ai/sessions/**` 格式不在范围内（设计文档 P0 Feature 6）。
- `_` 扩展有意不符合官方 v1 schema，结构化断言必须显式豁免；不能因为「schema 通过」就把未 emit 的变体当成已实现。
- 原版 `session/load` 响应里的 `stopReason` 与 catalog 三拼写都是本地约定，ai6 逐项保留并在 ORIGIN 标注。

## 7. 验证

向量文件：`tests/acp_test.ta`（ACP-1 创建）。运行：`make test-module M=acp`（L1）；`make test-scenarios`（L2）；真实 stdio 会话的 L3 smoke 在 ACP-4 补。

| 向量 ID | 输入 | 期望可观察结果 | 归一化 |
|---|---|---|---|
| `acp/ndjson-frame` | 连续 2 条合法 request 行 + 换行 | stdout 恰 2 行，逐行可解析，均以 `\n` 结尾，无空行 | `trim:trailing` |
| `acp/stdout-only-jsonrpc` | 触发一条启动诊断 + 一次 `initialize` | stderr 含诊断文本；stdout 只有 `jsonrpc=="2.0"` 的 JSON 行 | `sort:fields`, `trim:trailing` |
| `acp/envelope-notification` | 无 `id` 的 `session/cancel` + 带 `id:7` 的 `initialize` | cancel 无输出；initialize 响应 `id==7` | `sort:fields` |
| `acp/dispatch-six` | 6 方法各 1 条合法请求，加 `fs/read_text_file` | Runtime 记录到 6 次对应能力调用；`fs/*` 回 `-32601` | `sort:fields`, `replace:sessionId` |
| `acp/initialize` | `{"protocolVersion":99}`（客户端版本不同） | 唯一响应 `result.protocolVersion==1`，两项 capabilities 为 `true`，无额外字段 | `sort:fields` |
| `acp/session-new` | `{"cwd":"/tmp","mcpServers":[]}` + fake 两模型 catalog | `sessionId` 非空；三拼写 catalog 字节一致；下一条是 `available_commands_update` 且 `commands` 非空 | `sort:fields`, `replace:sessionId` |
| `acp/session-load-validate` | `sessionId:"bogus"`、`{}`、以及 prompt 在途时 load | 前两条 `-32602` 且回显 id；第三条 `-32600` | `sort:fields` |
| `acp/session-load-replay` | fake WAL：user / thinking / text / tool_call / tool result | 6 条 update 顺序为 user / thought / agent / tool_call / tool_call_update / available_commands；末条响应 `stopReason=="end_turn"` | `sort:fields`, `replace:sessionId` |
| `acp/session-prompt-validate` | 未知 sessionId；空/全空白文本 | 两条 `-32602`；无 update 推送 | `sort:fields` |
| `acp/prompt-deferred` | 一条 prompt；随后 fake `agent_end` 成功 / cancelled 各一次 | prompt 当时无响应；两次 `agent_end` 各回一条 `stopReason`，分别为 `end_turn` / `cancelled` | `sort:fields` |
| `acp/cancel` | prompt 在途时发 notification `session/cancel` | 无 cancel 响应；Runtime 收到 cancel；随后 `agent_end` 回 `cancelled` | `sort:fields` |
| `acp/set-config-option` | 4 个方法别名 + 扁平/嵌套/`model_id` 参数；再发坏 id、坏 value | 每次成功回 catalog 且 `current_value`/`currentValue` 更新；坏参数回 `-32602` | `sort:fields` |
| `acp/error-codes` | `this is not json`、`jsonrpc:"1.0"`、未知方法、坏 params | 依次 `-32600`、`-32600`、`-32601`、`-32602`；断言从不出现 `-32700` | `sort:fields` |
| `acp/update-standard` | fake 事件触发 7 个变体 | 每条 `method=="session/update"`；逐变体字段/类型/枚举符合原版 payload | `sort:fields`, `replace:sessionId` |
| `acp/update-extensions` | fake compaction/error/retry/loop_guard/recovery/agent_end 事件 | 6 条 `_` 前缀 `sessionUpdate`，`_meta` 含对应字段；不被标准 conformance 校验 | `sort:fields` |
| `acp/llm-retry-update`（inline） | `TurnEvent` 序列 `LlmRetry(_meta)` + chunk + `TurnEnd("end_turn")` 走真 server actor | 帧序 user echo → `_llm_retry` → `agent_message_chunk` → `_turn_end`；`_meta` 与输入逐字节相同（TUI 键 `attempt`/`maxRetries`/`delay` 纳秒/`errorType`/`error` + `provider`/`model`/`api`/`url`/`phase`/`emitted`）；重试是非终态刷新，prompt 仍回 `end_turn` | `sort:fields`, `replace:sessionId` |
| `acp/event-mapping` | text_delta、thinking_delta、usage、tool start/end、agent_end 事件序列 | 依次 `agent_message_chunk`、`agent_thought_chunk`、`usage_update`、`tool_call`、`tool_call_update`、`_turn_end` | `sort:fields` |
| `acp/update-order` | prompt 含 2 个工具调用；再跑 `/compact` 阻塞场景 | user echo 在最前；2 个 tool_call 都先于任一 tool_call_update；`_turn_end` 在响应前；`/compact` 的 echo + `_compaction(start)` 早于 handler 完成 | `sort:fields` |
| `acp/slash-command` | `/help`；再发 `/set not-a-setting 1` | 前者 chunk notification（sessionId 非空）+ `end_turn` 且无 LLM 调用；后者 chunk 文本为 `/set failed: …` + JSON-RPC error | `sort:fields` |
| `acp/slash-reply-path` | `/env set SECRET_TOKEN abc123`（fake handler）；随后 `session/load` | 回复帧（含 `_meta.commandResult` 明文）只写请求方 conn；`start_turn` 零调用；回放不含命令文本/输出 | `sort:fields`, `replace:sessionId` |
| `acp/eof-shutdown` | fake `Conn.read_line()` 返回 EOF | actor 结束、Runtime 收到 shutdown；stdout 无额外帧 | `trim:trailing` |
| `acp/injected-io` | 只用 fake `Conn` / `Runtime` 跑完整 initialize→prompt 流程 | 不需要真实 fd/socket/文件；模块源码 grep 无 `tcp.connect`/`os.read_file`/`process.run` | — |
| `acp/structured-conformance` | 标准响应/通知若干 + 1 条 `_` 扩展 + 1 条 `plan` 声明变体 | 标准消息字段/枚举断言通过；`_` 扩展豁免；`plan` 未被 emit | `sort:fields` |
| `acp/client-usage-update` | ACP `session/update` 的 `usage_update{used:123,size:456}` | `send/watch` stdout 恰一行 `{"method":"update","params":{"event":{"size":456,"type":"ContextUsage","used":123},"seq":1}}`；旧 `TokenUsage(input,output)` 不再由该帧产生 | 无 |

### 规则 → 向量覆盖

| 规则 | 向量 |
|---|---|
| R10.1 | `acp/ndjson-frame` |
| R10.2 | `acp/stdout-only-jsonrpc` |
| R10.3 | `acp/envelope-notification` |
| R10.4 | `acp/dispatch-six` |
| R10.5 | `acp/initialize` |
| R10.6 | `acp/session-new` |
| R10.7 | `acp/session-load-validate` |
| R10.8 | `acp/session-load-replay` |
| R10.9 | `acp/session-prompt-validate` |
| R10.10 | `acp/prompt-deferred` |
| R10.11 | `acp/cancel` |
| R10.12 | `acp/set-config-option` |
| R10.13 | `acp/error-codes` |
| R10.14 | `acp/update-standard` |
| R10.15 | `acp/update-extensions`, `acp/llm-retry-update` |
| R10.16 | `acp/event-mapping` |
| R10.17 | `acp/update-order` |
| R10.18 | `acp/slash-command`, `acp/slash-reply-path` |
| R10.19 | `acp/eof-shutdown` |
| R10.20 | `acp/injected-io` |
| R10.21 | `acp/structured-conformance` |
| R10.28 | `acp/client-compat-map`, `acp/client-usage-update` |

## 8. 与原版的锚点

- 事实源（只读）：`.pge/explore/acp-core.md`、`acp-tests.md`、`acp-lifecycle.md`、`acp-ai6-integration.md`；规格总纲 `.pge/spec-acp.md`。
- 原版实现：`pkg/protocol/acp.go:54-68`（版本/错误码/stopReason 常量）、`:206-253`（读循环与 dispatch）、`:255-348`（initialize/new/load）、`:350-443`（replay）、`:445-638`（prompt/cancel/slash）、`:648-824`（emit 与写帧）；`pkg/protocol/acp_config.go:12-128`（catalog 与 set-config）。
- 原版测试：`pkg/protocol/acp_test.go:23-29,98-227,234-437,493-690`、`acp_config_test.go:57-195`、`acp_schema_internal_test.go:47-76`、`acp_extension_test.go:77-180`、`acp_compact_echo_test.go:33-100`；枚举见 `explore/acp-tests.md`。
- 参考文档：`/Users/genius/project/ai/docs/rpc-protocol.md`（NDJSON、方法表、unsupported methods）；`explore/acp-lifecycle.md`（stdio frontend / EOF / stdout 约束）。
- stdio 决策依据：`.pge/explore/aionui-acp-transport.md`、`aionui-providers.md`（AionUi 以 piped stdio spawn ACP agent）；有意偏离记在 `tests/ORIGIN.md`。

## 9. 模块 done 判据

21 条 L1 向量 PASS；L2 里 ACP 事件序列与 agent `TurnEnd` 对齐；L3 用真实 `ai acp` 完成 initialize→new→prompt→updates→end_turn、cancel 与 EOF 退出；`tests/ORIGIN.md` 中每条向量有来源锚点且偏离声明齐全。不以实现 `plan` / `config_option_update` / 原版 `ACPClient` 内部语义为 done 条件（Unix-socket ACP 已落地，事件语义收口留 W3）。
## 10. W4-3 → W4-6：`sid → actor` 映射与旧回落清理

- **位置**：映射不进 ACP wire，`Runtime` 字段数与 §12 相同（W4-5 后为 13）。real 装配创建独占 registry actor（`sid → Pid`）与 broker；`start_turn` 回调只走 `acp_real_start_turn_reuse_broker`（§11）。`acp_real_start_turn` 保留为**新建常驻 actor** 的窄入口；`rt_start_turn` / `agent_loop.run_turn` 保留为内部/L1 测试包装，不是忙时回落。
- **W4-6 清理**：旧 `acp_real_start_turn_reuse`（忙时新建第二个 actor、registry 不迁移）整体删除；全仓 `.ta` grep 零引用。忙时一律 `enqueue` 到同一 pid（§11）；W4-3 的 `try_prompt_if_idle` 布尔 API 仅保留给 L1 向量，生产只看四值 `try_prompt_if_idle_timed`。
- **可观测边界**：`llm_request_json.fields.actor_pid` 与 turn B/E 的 `actor_pid` 同 sid 一致、不同 sid 不同；ACP 输出帧零新增字段。向量：`acp/sid-actor-reuse`、`acp/sid-actor-isolation`、`acp/try-prompt-busy`、`acp/actor-reap`（10 次 prompt 一个 pid）、`acp/session-load-hydrate`。

## 11. W4-4：prompt → actor 生命周期（确定语义）

`Runtime` 字段与 ACP wire 仍一个字段未加（D1）；`sid → Pid` registry 由 `src/main.ta` 的复用 broker 独占。生产路径 `start_prompt` 与 `handle_turn_end`（出队续 turn）都经 `acp_real_start_turn_reuse_broker`。

| 场景 | 触发 | actor / registry 行为 | 可观测证据 |
|---|---|---|---|
| 新建 | registry 无该 sid | `agent_loop.run_turn` 建常驻 actor，`AcpPutAgent(sid, pid)` 登记 | 首条 `llm_request_json.fields.actor_pid` 非空 |
| 空闲复用 | `ProbeAccepted` | 同一 actor 收到 prompt，内存 `messages` 延续 | 第二条 body 含第一轮 user+assistant |
| 忙时排队 | `ProbeBusy`（`running=true` 或队列非空） | `agent_loop.enqueue(pid, prompt)`，**不新建 actor、不迁移 registry**；按 FIFO 在同一 actor 上依次跑 | 第三次 body 含第二次 user+assistant；三个 pid 全同 |
| 探测超时 | `ProbeTimeout` | stderr `acp reuse probe timeout: <sid>`，然后排队到同一 actor（降级，不重试、不新建） | `acp/probe-outcomes` 断言 `ProbeTimeout` 是拒绝 |
| 异型/陈旧回复 | `ProbeStale` | stderr `acp reuse probe stale reply: <sid>`，然后排队到同一 actor；陈旧 `PromptAccepted(true)` 不会被当成接受 | `acp/probe-outcomes` 断言 `ProbeStale` 且布尔入口为 `false` |
| cancel | `session/cancel` | `agent_loop.cancel`：取消在途 LLM/工具，合成 toolResult 与 assistant(toolCalls) 都留在同一 actor；TurnEnd(cancelled) 后下一条 prompt 仍同一 pid | `acp/cancel-same-actor`：两次请求、两个 TurnEnd、调用/结果各一条 |
| steer | 默认 `streamingBehavior=steer` | cancel 当前回合，把新 prompt 放到同一 actor 队列最前；不跨 sid | `acp/steer-sid-isolation` |
| reap | `acp_agent_reap_all`（EOF/shutdown） | `agent_loop.stop` 逐个停 actor，清空 registry | `acp/actor-reap`：10 次 prompt 只一个 pid；monitor 看到 Down(Normal)；第二次 reap 返回 0 |
| sid 隔离 | 两个 sid 交替 | registry 分隔 pid，A 的 actor 不交给 B | `acp/sid-actor-isolation` |

**为什么是排队而不是回落新建**：忙时新建 actor 后 registry 不迁移，同一 sid 的下一条 prompt 会命中旧 actor 并拿到缺失忙时那一轮的陈旧上下文，旧 actor 还会泄漏。排队到同一常驻 actor 使「一个 sid 一个 actor」成为不变量，直接消除这两类缺陷。

**1000ms 的由来**：probe actor 只等目标 agent 对**一次** `TryPromptAgent` 的回复。agent 空闲时 `outer_loop` 直接回 `TimedPromptAccepted(token, ok)`，正常耗时是消息往返（测试里几乎瞬时）；1s 比正常路径高一个数量级，足以覆盖调度抖动。超时说明目标可能卡在内部同步 `recv()` 窗口或已退出，再等也不会更准确。超时后不再 probe（不是隐藏重试），而是显式记 stderr 并按忙时语义排队到同一 actor；若目标确实已死，后续不会出现该 turn 的 `TurnEnd`，可由上层等待超时暴露，不会被静默当成接受。回复还带 probe 自带 token：旧 `PromptAccepted` / 异型消息 / token 不匹配都归为 `ProbeStale`，同样按拒绝处理。


## 12. W4-5：`session/load` = 水合（agent 面）→ replay（UI 面）

`handle_load` 在原 `-32602`（未知 sid / 空 id）、`-32600`（prompt 在途）校验之后，
先调用 `rt_hydrate(rt, sid, self())`，成功才继续 `rt_history(sid)` 与
`protocol.replay`；失败只回 `-32602`，不回 replay/result。顺序不可反：水合失败时
UI 不能展示一份「已加载」却没进 agent 的历史（D7）。

- **数据源（D2）**：real 装配的 `hydrate_session` 从 `deps.session_store_of(rd)` 调
  `session_actor.replay(store)`（lazy 快照 + 近期窗口），交给 `acp_load_hydrate` →
  `hydrate.decode_history`；**不**调 `ensure_fully_loaded`。UI replay 仍走原
  `acp_history_from_messages(read_messages())`，摘要跳过规则未改（D8）。两套解码器
  互不复用：水合把 compaction summary 放在最前，ACP replay 跳过它。
- **目标 actor（D5）**：`acp_load_hydrate` 用 `acp_agent_registry_pid(reg, sid)`；命中
  即向**同一个 pid** 发 `HydrateFullAgent`（可覆盖旧水合），未命中才 `spawn_idle`
  并登记。绝不跨 sid 借用。忙时由 `handle_load` 跳过水合，并拒绝切换 session，actor 侧
  `running=true` / 队列非空也忽略该消息，保持不变量。
- **重复 load = 覆盖**：第二次 `session/load` 用新的 `replay(store)` 结果覆盖
  `OuterState.meta/messages`，后续首个 LLM 请求带新摘要、不再带旧 sentinel；pid
  不变。旧 `HydrateAgent` 仍幂等忽略，供 W4-2 向量使用。
- **real 装配的 sid 切换**：`deps.RealDeps` 的第 9 字段由固定 sid 字符串改为
  `sid_box : Pid`（与 session actor / `commands.Read` 共享的 same cell）；
  `deps.set_session_id(rd, sid)` 投递 `CmdSidSet`，并调用新增的
  `session_actor.switch_session(store, sid)` 让**同一个** session actor 用
  `load_lazy` 重读目标 sid 的 WAL（actor 在 `Init` 时已绑定 id，只切 box 不够）。
  `handle_load` 的 hydrate 与 history 回调在读取前都先切它，否则重启后的新进程
  会用启动时生成的 `acp_sid` 读到空会话（`session/load` 误报 `unknown sessionId`
  或水合空历史）。`session_id(rd)` 也从该 box 读值，因此 `session/new` 与
  WAL/快照口径仍一致。

- **Seam 变更**：`acp_server.Runtime` 从 12 字段增至 13 字段，新增第 6 位 `hydrate`

  回调（其余字段位置不变，所有 `rt_*` 位置式 `match` 同步）。fake 构造共 4 处：
  `tests/acp_server_test.ta#fixture_with` 记录 `hydrate:` 调用；
  `tests/acp_wiring_test.ta` 的 `fixture` / `fixture_reuse_with` 用恒 `true` 的哑回调，
  `fixture_hydrate_with` 接真实 `main.acp_load_hydrate`。旧断言（含
  `acp/session-load-replay` 的 6 帧顺序、未知 sid、忙时切换拒绝）仍保留。
- **向量**：`acp/session-load-hydrate`（首个请求角色序列含摘要/toolCall、同 pid、
  重复 load 覆盖、UI replay 3 帧 + result）；`agent/hydrate-metadata`（元数据进入 actor）。

## 13. W4-6：真模型向量与取证约定

- **入口**：`python3 tests/e2e/run_cases.py tests/e2e/cases/w4-g4-{2,3,5,6}-*-real.json`（可一次传四个 case）；case 的 `kind` 决定 oracle：`double_loop` / `max_turns` / `cancel` / `ordering`。
- **判定口径**：协议与事件/WAL/trace 是硬断言（`_turn_end` 恰好 1、`llm_request_json` 次数、`stopReason`、`tool.cancel`、WAL 文本、帧时序）；模型是否正好报出每个文件的内容只作 `WARN`（`soft_answer_contains`），不放宽硬断言。
- **多进程 trace**：每个 `ai acp` 进程写 `~/.ai/traces/trace-*.bin` 文件环。跑器在每个 case 前后用 `tools/trace_decode` 解码出 `trace.before.jsonl` / `trace.after.jsonl`，按新行 + prompt 哨兵 + 业务 payload `ts` 时间窗提取 `trace.case.jsonl`；严禁把多个进程的 trace 混算。
- **交付门禁**：四条 case 分别 exit 0；`make build / test / test-scenarios / smoke / origin-check`、`HOME=/Users/genius make test-corpus`、`HOME=/Users/genius make smoke-real`。

## 14. W3-4c：`session/load` replay 的终态判定（D24）

UI replay 从消息尾部倒着找第一个可见业务消息；`stop` / `end_turn` / `length`
视为该 turn 已收尾（**第八轮修正**），`tool_calls` / `toolUse` 一律**不**收尾——WAL 里
`assistant(tool_calls)` 后接 `toolResult` 正是下一个 LLM 调用还没发生的在飞快照，
旧裁定（无悬挂即收尾）会让 `watch --follow` 在 turn 仍在跑时收到合成 `_turn_end`、
打印 `ai: turn complete` 并 exit 0；遇到 `user` 仍判未收尾。收尾时在历史末尾追加一条合成
`HistoryTurnEnd("done")` → `_turn_end`（形状沿用 live 事件，`_meta.success=true`）。
**非等价、ai6 推导**：原版 `replayHistory` 不合成 `_turn_end`
（`/Users/genius/project/ai/pkg/protocol/acp.go:350-410`），此帧只为 ai6
`watch --follow` 在已完成 turn 上收敛而存在；来源登记见 `tests/ORIGIN.md`
`acp/replay-stop-reason-set`，向量 `tests/vectors/acp/replay-stop-reason-set.json`。
