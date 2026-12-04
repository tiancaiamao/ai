# ACP 失忆事故分析 → 架构偏差修复交接

> 面向接手修复的 agent：本文只做事实交接与方向建议，**没有修改实现**。
> 用户已明确优先级：**先修复设计分层偏差，再修具体失忆行为**。
> 相关会话：`/Users/genius/.ai6/sessions/a1795745982455-39291-0/messages.jsonl`
> 分析时另一个 agent 正在 `/Users/genius/project/ai6` 活跃，动手前先确认不会互相覆盖。

---

## 1. 用户报告的症状

AionUi 中，agent 还在运行时点击「存到草稿箱 → 立即发送」，随后 agent 失忆：

- 界面历史仍在；
- agent 回答「我们刚进入对话，我还没有收到具体的任务或上下文」。

先读 `AGENTS.md`、`docs/design.md`、`docs/modules/README.md`、`docs/modules/06-agent.md`、`docs/modules/10-acp.md`、`docs/modules/07-ctl-subagent.md`，再看本文。

---

## 2. 证据链（只读调查结论）

### 2.1 WAL 边界

文件：`~/.ai6/sessions/a1795745982455-39291-0/messages.jsonl`，69 条，**全部 `type: msg`，没有 compact 条目**，所以不是上下文压缩导致。

| seq | ts | role | 内容摘要 |
|---|---|---|---|
| 64 | 1795750702295 | user | `你在查找什么路径？需要的话我告诉你` |
| 65 | 1795750705003 | assistant | `我这边其实没有正在查找的路径——我们刚进入对话，我还没有收到具体的任务或上下文…` |
| 66 | 1795750743277 | user | `你不记得我们聊了什么了么？刚才是不是经历过上下文压缩？` |

更早就有同样症状：seq 11 用户说「我说的怪物软件是你描述的这一套…」，seq 12 助手答「我们这段对话里还没有提到它的名字」。**失忆不是草稿箱操作造成的，是从第一轮起就没有跨 turn 上下文**；草稿箱操作只是让它在引用在途工具调用时暴露出来。

### 2.2 trace 里的决定性证据

文件：`~/.ai6/traces/trace.jsonl`。每条 `llm_request_json` 的 body 显示：**每个 turn 的首轮请求只有 2 条 messages**——`system` + 当前这条 user，没有任何历史消息。seq64 那一轮（span `a1795750702295-39291-39`）的 body 就是这个形状。

turn 边界：

- `turn E @ 1795750702180`
- `turn B @ 1795750702295`（间隔 115ms）

全程 traceId `a1795745982455-39291-1`、PID 39291 不变 → **没有进程重启、没有 `session/new`**。被取消那一轮的最后工具执行在 `1795750623463/466`，两个 tool_call id 没有写进 WAL，说明取消发生在写 WAL 之前。

### 2.3 触发链

- AionUi 配置库 `~/.aionui/aionui-backend.db`：`agent_metadata` 中 `agent_id=9aa342af`，`agent_type=acp`，`command=/Users/genius/project/ai6/bin/ai`，`args=["acp"]`。**AionUi 走的是 `ai acp`，不是 `ai serve`。**
- `AionUi/packages/desktop/src/renderer/pages/conversation/platforms/acp/AcpSendBox.tsx:743-777`：非 midturn 分支先 `await effectiveHandleStop()`，再 `prioritize(item.id)` 由队列 drain 发送；`:823` 在 busy 时禁用直接发送。
- `aioncore/crates/aionui-session/src/backend/acp_conn.rs:2303-2320`：`Command::Cancel` 写出 `{"method":"session/cancel"}` notification。

### 2.4 ai6 代码侧原因

- `src/main.ta:424-425` `acp_real_start_turn` → `agent_loop.run_turn(...)`：**每条 prompt 新建 agent actor，messages 为空**。
- `modules/acp/server.ta:352-388` `handle_turn_end` 无 pending 时把 `agent` 置 `option.None`；下一 prompt 经 `:202` `handle_prompt` → `start_prompt` → `rt_start_turn` 再建新 actor。busy 时确实有 enqueue 到在途 actor 的路径，但「先 stop 再发送」走不到它。
- `modules/acp/server.ta:151-175` `handle_load` 只把 WAL 转成 ACP replay update 推给**前端显示**，不注入 agent。
- `src/deps.ta:820` `cmd_wal_messages` 只服务于 `/context` 统计。
- 测试盲点：`tests/acp_wiring_test.ta` 的 AC4a-2 用 `acp_real_enqueue(agent, ...)` 投给同一个 actor，只断言事件顺序/sessionId/WAL，**没有断言第二条 prompt 的 LLM 请求包含第一条历史**。

---

## 3. 原版（`~/project/ai`）的正确分层

用户的心智模型与原版一致，**这是修复目标**。

### 3.1 一个内核

`subcommand/run/run.go:232` `startServeApp(cfg)` 是 `ai serve` / `ai run` / `ai acp` 共用的启动函数（`ServeConfig` 注释见 `:23`）：

1. 创建 run meta / run dir / id-file；
2. `transport.NewUnixSocket(sockPath)` + `transport.NewHub()`，accept 的连接全部 `hub.AddConn`；
3. `app.RunACPWithContext(ctx, hub, ...)` → `pkg/app/protocol.go` 的 `runACP`：`NewApp` → `SetupAgent` → `protocol.Run(ctx, conn, runtime)`。

**一个进程一个 `App`、一个 `Agent`，所有客户端共享。**

### 3.2 连接层可替换，协议层只有一个

`pkg/transport/` 提供 `NewStdio` / `NewUnixSocket` / `NewNetConn` / `Hub`；`pkg/protocol` 只认 `Conn`。

| 命令 | 实际行为 | 源码 |
|---|---|---|
| `ai serve` | Unix socket 监听 → hub | `run.go:49` |
| `ai acp` | `run.StdioServe(cfg)` → **同样调用 `startServeApp(cfg)`**，额外 `hub.AddConn(newEOFConn(transport.NewStdio(stdin, stdout)))` | `subcommand/acp/acp.go`、`run.go:122` |
| `ai run` | spawn `ai serve` 子进程 → `connectACP(socket)` → 把 Bubble Tea TUI 作为 ACP 客户端挂上 | `run.go:426`、`:470` 附近 |
| `ai send` / `watch` | `connectACP` 到同一个 socket，走同一套 `session/prompt` / `session/update` | `send.go:207`、`watch_model.go` |

`StdioServe` 的源码注释明确说明：即便主客户端走 stdio，`ai send`/`ai watch`/`ai history` 仍可通过 control socket attach。**`ai acp` 不是另一套内核，只是换了一个 Conn。**

### 3.3 会话层驱动 LLM 上下文

这是原版与 ai6 最关键的区别：

- `pkg/app/rpc_helpers.go:137-139`：`createBaseContext()` 中 `ctx.RecentMessages = app.sess.GetMessages()` —— 模型跨 turn 的记忆来自 session，不来自「一次 prompt 的 actor」。
- `pkg/protocol/acp.go:305-345` `handleSessionLoad`：先 `s.app.LoadSession(sessionId)`（注释：swapped into the app / agent context / compactor），**之后**才 `replayHistory` 给客户端。
- `pkg/app/rpc_setup.go:33-48` + `pkg/app/rpc_session_handlers.go:25-45`：`LoadSession` → `setSession` → 重建 base context 与 compactor。

所以原版 cancel 一个 turn 不会丢记忆；`session/load` 是真的把 WAL 装回 agent，UI 回放只是副产品。

---

## 4. ai6 的偏差清单（修复对象）

| # | 偏差 | 证据 | 严重度 |
|---|---|---|---|
| D1 | 内核没有共用：`real_serve` 建 ctl JSONL server，`real_acp` 另建 ACP stdio server，各自一套 agent 生命周期 | `src/main.ta:174`、`:679` | 高 |
| D2 | 协议层多了一套：原版只有 ACP；ai6 本地 CLI 用 ctl JSONL（`{"id","method":"prompt"}`），且 `docs/modules/07-ctl-subagent.md:8` 写「不实现 ACP（明确 deferred）」 | `modules/ctl/protocol.ta:118-125`、`modules/acp/protocol.ta:207,227` | 高 |
| D3 | 会话层没接进 agent：`session/load` 只回放 UI，没有 `RecentMessages = sess.GetMessages()` 等价逻辑 | `modules/acp/server.ta:151-175`、`src/main.ta` 的 `acp_history_from_wal` | 高（直接致失忆） |
| D4 | ACP 每个 turn 换 actor；serve/ctl 路径用 `wrapper_loop` 复用 actor（`src/deps.ta:733,741,763`） | `modules/acp/server.ta:352-388`、`src/main.ta:424-425` | 高（直接致失忆） |
| D5 | `ai acp` 没有 control socket，AionUi 无法用 `ai send/watch` attach；原版有 | `src/main.ta:679` 无 hub/control socket | 中 |
| D6 | 文档自相矛盾：`design.md:40` 说 serve 是 ACP over Unix socket；`:219,509` 说 ctl 保留 loopback JSONL、不实现 Unix socket ACP；`07` 模块仍写 Unix socket 而 ORIGIN 登记的是 `127.0.0.1:<port>` | `docs/design.md`、`docs/modules/07-ctl-subagent.md:5,8`、`tests/ORIGIN.md` 的 `ctl/socket-long-path` | 中（认知混乱源） |

`design.md:219,509` 与 `docs/modules/10-acp.md` 的非职责把这些写成「有意偏离」，但用户已明确要求**收回这些偏离，对齐原版**。

---

## 5. 建议的修复顺序（先结构，后症状）

### 阶段 A：统一内核与协议（优先级最高）

1. 在 ai6 里做一个与原版 `startServeApp` 等价的共享运行时：一次装配 `App`-like runtime（agent actor + session + compactor + tools），协议层只认注入的 `Conn`。
2. `ai acp` 与 `ai serve` 都走这个运行时；差别只在挂什么 `Conn`：stdio vs loopback/UDS。
3. `ai serve` 改为说 ACP；`ai send`/`ai watch` 改为 ACP 客户端。ctl JSONL 若保留，必须降级为内部兼容层且不再算「协议分叉」。
4. `ai run` 变成「挂 TUI 的 serve」，与用户描述一致。
5. 把 `docs/design.md`、`docs/modules/07-ctl-subagent.md`、`docs/modules/10-acp.md` 中与新方向冲突的段落改掉，并在 `tests/ORIGIN.md` 登记仍存在的偏离（例如 TA 无 Unix domain socket 只能用 loopback TCP）。

### 阶段 B：会话层接回 agent

1. 提供 WAL → agent `messages` 的水合路径，等价于原版 `ctx.RecentMessages = sess.GetMessages()`。
2. `session/load` / `session/new` 之后，agent 的上下文必须来自目标 session；UI 回放与 agent 水合是两件事，都要做。
3. ACP server 不再每 turn 丢弃 agent；或者即使换 actor，也必须从 session 水合（前者更贴合原版「一个 App 一个 Agent」）。

### 阶段 C：测试向量（AGENTS.md 的三层门）

先写向量再写代码，断言必须来自原版行为或明确设计推导：

- `acp/session-load-hydrates-agent`：load 后下一轮 LLM 请求的 messages 包含历史，不只是 system + 当前 user。**现有 `acp/session-load-replay` 只断言 UI 回放，不够。**
- `acp/cross-turn-context`：同一 ACP 进程连续两条 prompt，第二条请求带第一条历史。
- `acp/cancel-keeps-context`：cancel 后新 turn 仍有历史（覆盖本次事故）。
- `frontend/shared-kernel`：stdio 与 socket 两种 Conn 驱动同一 runtime，行为一致。
- 修掉现有 `tests/acp_wiring_test.ta` AC4a-2 的盲点：补「第二条 LLM 请求含历史」断言。
- 验证：`make test-module M=<name>`、`make test-scenarios`，以及 L3 `serve/watch/send/kill` smoke；AionUi 复现场景（运行中点草稿箱 → 立即发送）应能保持上下文。

---

## 6. 注意事项

- 不要为了「变绿」改断言；测试失败要报告真实命令、退出码、关键输出。
- 用户明确要求忠于原版分层；任何有意偏离写进 `tests/ORIGIN.md`，注明来源与理由，不能作为「等价」糊过去。
- 另一个 agent 正在 ai6 目录活跃，动手前确认文件不被同时编辑。
- 本文是分析交接，接手者需要自己复核行号与最新代码状态。