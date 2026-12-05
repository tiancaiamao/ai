# architecture —— 运行时架构（设计契约）

> **来源**：`docs/upstream/top/architecture.md`、`docs/upstream/top/plan-acp-transport.md`（原版 ai @ `ae5b307`），核实见
> `docs/upstream/analysis/architecture.md`、`docs/upstream/analysis/plan-acp-transport.md`；
> 决定依据见 `docs/upstream/DECISIONS.md`（Q1 单内核长寿命、Q2 协议收敛、Q3 水合）。
>
> 本文件是**契约**：只写可观察行为与不变量，不写实现（实现见 `docs/modules/*`）。
> 与原版的有意偏离集中在 §8，并同步登记 `tests/ORIGIN.md`。

---

## 1. 不变量（违反即为 bug）

| # | 不变量 | 原版锚点 |
|---|---|---|
| I1 | **一个进程 = 一个 `App` + 一个长寿命 `Agent`**。turn 只是该 agent 上的一次消息处理，**不创建、不销毁 agent**；跨 turn 的 messages / queue / cancel 状态同源。 | `pkg/app/protocol.go:26-45`、`subcommand/run/run.go:383-390` |
| I2 | **ACP 是唯一协议**。`ai acp` / `ai serve` / `ai run` / `ai watch` / `ai send` / `ai kill` / `ai ls` 全部说 ACP；不存在第二套私有控制协议。 | `pkg/protocol/acp.go:231-252`、`subcommand/send/send.go:71-84` |
| I3 | **protocol 层只依赖 `Runtime` 与 `Conn` 两个窄接口**；分层源码里不出现 socket / 文件句柄 / 进程操作。 | `pkg/protocol/runtime.go:19-40`、`pkg/transport/transport.go:5-10` |
| I4 | **turn 边界唯一为 `_turn_end`**，且在 `session/prompt` 的 response **之前**发出。工具回合（内层）不产生 `_turn_end`。 | `pkg/protocol/acp.go:772-788` |
| I5 | **`session/load` 是「真水合」**：恢复 CWD → 重建 system prompt / agent-context prefix → 历史灌入 `RecentMessages` → 按新 session 目录重建 compactor，最后才向前端回放历史。忙时直接拒绝（`-32600`），不与在途 prompt 交错。 | `pkg/app/rpc_session_handlers.go:25-49`、`rpc_helpers.go:99-140`、`pkg/protocol/acp.go:325-333` |
| I6 | **`ai acp` 不是裸管道**：它同样注册 run meta、events 镜像与 Unix control socket，因此可被 `ai ls/send/watch/kill` 管理与观察。 | `subcommand/acp/acp.go:5-8`、`subcommand/run/run.go:113-130` |
| I7 | **进程常驻**：一个 turn 结束（`agent_end`）不退出进程；`serve`/`acp` 回到 idle，等待下一条 `session/prompt`。 | `subcommand/run/run.go:383-390` |
| I8 | **优雅退出顺序**：先 `Cancel` → 等 `_turn_end` → 再 SIGTERM → 仍未退出才 SIGKILL。取消语义见 `04-session.md` R4.12 与 `07-ctl-subagent.md` R7.17。 | `subcommand/kill/kill.go:42-65` |

## 2. 分层

```
CLI 子命令（cmd/ai）        ← 参数解析、run 注册、进程起停
      ↓
transport（framing / stdio / unix socket / hub / dial）   ← 字节与连接
      ↓
protocol（ACP dispatch + event 翻译）                    ← 只认 Runtime + Conn
      ↓
app（lifecycle / agent 与 session 装配 / 持久化编排）
      ↓
agent core（loop / 工具路由 / 重试 / 遥测）+ context management + session 存储
```

- **依赖单向**，不允许反向引用；`protocol` 不认识 `session` 的存储格式，只认识事件与 payload。
- 副作用（文件、进程、时钟、网络）全部经注入接口；`agent core` 源码里禁止直接 `tcp.connect` / `os.read_file` / `process.run`。

## 3. 进程与生命周期

1. **启动**：子命令 → 建 `App`（workspace、config、skill、session manager）→ 建 `Agent`（持有 messages / queue / cancel）→ 按传输模式接 `Conn`：
   - `ai acp`：`Conn` = stdio；
   - `ai serve`：`Conn` = Unix socket listener（+ Hub 接多客户端）。
2. **workspace 在进程启动时绑定**：`session/new` 接受 `cwd` 参数但**忽略**它（原版事实，`pkg/protocol/acp.go:272-289`）。要换目录必须起新进程。
3. **turn 执行**：`session/prompt` → 消息入队 → 内层工具回合循环 → 外层结束 → 恰一个 `_turn_end` → response。**同一 agent 上的并发 prompt 通过队列与 cancel 串行化**。
4. **idle**：`_turn_end` 之后进入 idle，可接收下一条 prompt 或 `Cancel`；idle compaction 的 epoch 机制见 `context-management.md`。
5. **退出**：见 I8；`SIGKILL` 是唯一允许丢失未落盘数据的路径。

## 4. 协议（ACP）

- **方法面**：`initialize`、`session/new`、`session/load`、`session/prompt`、`session/cancel`、`session/set_config_option`（+ 三个 alias：`session/set_config_options`、`session/set_model`、`config/set_option`）、`session/close`。
- **通知面**：`session/update` 的各类 `agent_message_chunk` / 工具事件 / `_turn_end` / `_session_load_end` / `_request_error`。
- **不 emit `config_option_update`**；模型 catalog 随 `session/new` / `session/load` / `set_config_option` 的 **result** 返回，三种拼写都要给：`configOptions`、`config_options`、`_meta.config_options`（宿主兼容面）。
- **内部标记**（`_session_load_end`、`_request_error`）不是 wire update，不得出现在 `session/update` 流里。
- `session/load` 与在途 prompt 冲突时返回 `-32600`。

## 5. 传输（`Conn` 可替换）

| 传输 | 用途 | 约束 |
|---|---|---|
| stdio | `ai acp`（编辑器/宿主直连） | 单连接；`Conn` 之上不允许多路复用假设 |
| Unix socket | `ai serve` + 本地 client | 允许多连接；`load replay` 按请求连接缓冲 |
| hub | 多客户端汇聚到同一 `App`/`Agent` | notification **广播**；response **按 id 回原连接**；replay **只回请求连接** |

- framing 与连接生命周期在 transport 层；protocol 只读「一行一条 JSON-RPC」的语义单元。

## 6. 可观察行为（验收向量来源）

| # | 可观察行为 | 观察方式 |
|---|---|---|
| O1 | 同一进程连续 3 个 turn：WAL 连续、trace 连续、`agent` 状态（如 model/session）保持 | `serve` + 三次 `send`，看 WAL/trace |
| O2 | `session/load` 后第一条 prompt 能引用被加载的历史（LLM 请求里带旧消息） | fake LLM 记录请求体 |
| O3 | `session/load` 忙时返回 `-32600`，不打断在途 turn | 并发 load + prompt |
| O4 | `_turn_end` 严格先于 `session/prompt` response，且每个 turn 恰一次 | ACP 客户端帧顺序断言 |
| O5 | 两个客户端同时连 `serve`：notification 都收到，response 只回请求方 | 双连接 Hub 场景 |
| O6 | `ai acp` 起的进程出现在 `ai ls` 里，`send` 能驱动、`kill` 能优雅停 | CLI smoke |
| O7 | `ai kill` 时若 turn 在跑：先 cancel、补 `Command canceled.`、`_turn_end` 后才退出 | 见 RESUME §7 手法（哨兵文件） |
| O8 | 模型 catalog 在 `session/new` result 里三拼写齐全，且**没有** `config_option_update` 通知 | 原始帧断言 |

## 7. 与 session / context 的接口（只列契约，细节见其他设计文档）

- `session/load` 触发的四步水合（I5）由 app 层编排；agent 只接收「已装载的 messages + 新的 compactor」，不感知存储格式。
- turn 边界的 `_turn_end` 与 WAL 落盘、`TurnEnd(reason)` 内部事件三者是**同一事实的三种投影**：先落 WAL → 发内部 `TurnEnd` → 发 `_turn_end` → 回 response。

## 8. 有意偏离（需与 `tests/ORIGIN.md` 保持一致）

| # | 偏离 | 理由 |
|---|---|---|
| A1 | **不实现 fork / rewind**；不实现 entry 树（`parentId` 链路、`branch_summary`、`leafID`）；`/fork` 返回明确 unsupported | 用户决定：实际使用中几乎不用，收益不抵复杂度 |
| A2 | **删除 ctl JSONL 私有协议**，控制面收敛到 ACP | 双协议导致「前端和 CLI 看到的世界不一样」；单协议才可能单内核 |
| A3 | `session/new` 的 `cwd` 仍接受但忽略（与原版一致，非偏离，列出以防误改） | — |
| A4 | `watch --since` 允许直接读 `events.jsonl`（原版事实的文件旁路），不进 ACP | 原版即如此；`--follow` 与 TUI 走 ACP |
| A5 | 不实现 `middleware` / hooks 扩展点 | 与 `Deps` 注入模型重叠 |

## 9. 当前实现缺口（写于 2026-11-27，供实现轮次排期）

| 缺口 | 现状锚点 | 对应不变量 |
|---|---|---|
| 每 turn 新建 agent actor | `src/deps.ta:733-755`、`modules/agent/loop.ta:959-963`、`src/main.ta:718-722` | I1 |
| ACP 只有 stdio，无 Unix socket | `src/acp_io.ta:1-4`、`docs/modules/10-acp.md:9` | I2/I6 |
| ctl 私有 TCP JSONL 协议 | `src/transport.ta:1-3`、`modules/ctl/protocol.ta:1-2`、`modules/ctl/server.ta:182-239` | I2 |
| `session/load` 只回放 WAL，无水合 | `modules/acp/server.ta:151-184`、`src/main.ta:706-716` | I5 |
| 无 Hub：ctl 用 seq/subscriber 广播 | `modules/ctl/server.ta:182-239,310-333` | I3/I2 |
| `ai acp` 不注册 run / 无 control socket | `modules/ctl/registry.ta:107`、`modules/ctl/paths.ta:26-27`（注册只在 ctl 侧） | I6 |
| `send --wait` 等 ctl `TurnEnd` 而非 ACP `_turn_end` | `modules/ctl/server.ta:182-217`、`modules/ctl/client.ta:47` | I2/I4 |
| 无 `watch --since` 文件旁路 | ai6 watch 走 ctl subscribe（`src/main.ta:290-291`） | A4 |
| 子命令缺 `models` / `login-codex` | `src/main.ta:61-88` | — |

> 缺口只记事实，修复方案与顺序由实现轮次的任务书决定（见 `docs/upstream/DECISIONS.md` P0 顺序）。