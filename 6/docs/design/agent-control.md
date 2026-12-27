# agent-control —— 控制面与 subagent 契约（设计契约）

> **来源**：`docs/upstream/top/ai-agent-control.md`、`docs/upstream/top/plan-acp-transport.md`（原版 ai @ `ae5b307`），核实见
> `docs/upstream/analysis/ai-agent-control.md`、`docs/upstream/analysis/plan-acp-transport.md`；
> 决定依据见 `docs/upstream/DECISIONS.md`（Q1 长寿命 agent、Q2 协议收敛、Q14 `_turn_end`、Q15 `watch --since`）。
>
> 本文件定义**CLI 可观察行为**：`ls/watch/send/kill`、run meta / events 镜像、slash 控制面、subagent 生命周期。
> ACP 线上的方法/字段/错误码见 `rpc-protocol.md`，运行时分层与传输见 `architecture.md` §2/§5。
> 原版文档中「文件 poll + `__offset` + `agent_end` 作为 `--follow`」的描述**与代码冲突**，本契约按代码事实写（§3.3）。

---

## 1. 不变量（违反即为 bug）

单个工具调用失败作为工具结果返回给模型，不单独决定外层 turn 失败；
最终 turn 的取消或失败仍按自身终态报告。managed shell 的 `task_wait` /
`task_kill` 当前仅存在于 Go dogfood，ai6 尚未实现。

| # | 不变量 | 原版锚点 |
|---|---|---|
| C1 | **控制面说 ACP**：`send/watch/kill/run/acp` 是 ACP client / server，`ls` 是 ACP-aware 的 run 发现（只读 run meta，见 §2.2）；ctl JSONL 私有协议退场，不存在第二套控制语义。 | `pkg/protocol/acp.go:231-252`、`subcommand/send/send.go:71-84`、`subcommand/send/send.go:207-212`、`subcommand/ls/ls.go:26-58`（Q2） |
| C2 | **`ai acp` 也注册 run meta、events 镜像与 Unix control socket**，所以同样出现在 `ls` 里、可被 `send/watch/kill` 管理。 | `subcommand/acp/acp.go:5-8`、`subcommand/run/run.go:113-130` |
| C3 | **一个 run 的目录是自描述的**：`~/.ai/runs/<id>/{run.json,events.jsonl,control.sock}`；`ls` 扫目录读 `run.json`，**不依赖内存 registry 缓存**。 | `subcommand/run/tui/meta.go:47-67`、`subcommand/ls/ls.go:26-58` |
| C4 | **`send --wait` / `watch --follow` 的 turn 边界是 `_turn_end`**，不是 `session/prompt` response 的 `stopReason`，也不是 `agent_end` 文件行。 | `subcommand/send/send.go:91-130`、`subcommand/run/watch_model.go:627-653`、`pkg/protocol/acp.go:772-788` |
| C5 | **kill 顺序**：ACP `session/cancel` → SIGTERM → 等 5s → 仍存活才 SIGKILL；若 PID 是进程组 leader，再杀整个进程组。`--force` 跳过优雅路径。 | `subcommand/kill/kill.go:37-96` |
| C6 | **`events.jsonl` 只镜像 `_turn_end` 为一行 `agent_end`**；它不记录 `text_delta` / `tool_*`（那是上游文档的过时描述）。 | `subcommand/run/run.go:391-419`、`analysis/ai-agent-control.md` §B D7 |
| C7 | **`watch --since` 是文件旁路**：按字节 offset 一次性读 `events.jsonl`、打印 `__offset`，不连 ACP、不 poll；与 `--follow` 互斥。 | `subcommand/run/watch_model.go:408-420`、`subcommand/run/watch_model.go:503-532` |
| C8 | **`watch --follow` 是 ACP stream**：先 `session/load` 回放历史，再吃 live `session/update`，以 `_turn_end` 停止，末尾输出 `__seq`。 | `subcommand/run/watch_model.go:557-653`、`pkg/protocol/acp_client.go:434-437` |
| C9 | **slash 是统一控制面**：只有首 token 命中已注册命令才走命令路径；`/skill:<name>` 绕过拦截、走 prompt 展开；失败同时回可见 chunk 与 JSON-RPC error。 | `pkg/protocol/acp.go:464-481`、`pkg/protocol/acp.go:532-534`、`pkg/protocol/acp.go:550-575` |
| C10 | **`agent_end` 只表示当前 turn 完成，进程不退出**；进程最终状态由信号处理/致命错误写 `run.json`，清理由 `ai kill` 负责。 | `subcommand/run/run.go:383-390`、`subcommand/run/run.go:391-419` |
| C11 | **多客户端语义**：notification 广播、response 按 id 回原连接、`session/load` replay 只回请求连接；CLI 的 `watch` 与 `send` 因此能同时看同一 turn。 | `pkg/transport/hub.go:17-21`、`pkg/transport/hub.go:172-188`、`pkg/transport/hub.go:207-235`（协议细节见 `rpc-protocol.md` §6） |
| C12 | 【W12-1 已移除】~~并发 subagent ≤ 5，第 6 个在注册前拒绝~~。此约束是 ai6 自加的运维超集（原版无此代码证据），实测 ~5950 个历史 run 目录时启动路径全盘 `scan_raw` 使 `serve` 启动 ~3.6s（干净 HOME 仅 ~69ms），用户明确决定移除：任意数量的 live subagent 都允许启动，启动与历史 run 数量解耦。 | `tests/ORIGIN.md` B1/B2 与 W12-1 条目、ai6 `modules/ctl/registry.ta` |

---

## 2. run meta、registry 与 events 镜像

### 2.1 目录与状态

```
~/.ai/runs/<id>/
    run.json        权威 run meta（id / pid / cwd / status / started_at / finished_at / ...）
    events.jsonl    append-only 镜像；当前只有 agent_end 行
    control.sock    ACP over Unix socket（server 端）
```

- `status` 取值：`running` / `done` / `failed` / `killed`；`run.json` 还含 `pid_start_time`（PID 复用检测）与 `session`（当前附加的 session UUID）（`subcommand/run/tui/meta.go:19-39`）。
- `<base>` 与会话存储共用一个根：`~/.ai`（`session-and-resume.md` §2 A6），run 目录布局按本节形制。与原版共用同一根意味着原版 `ai ls` / `ai watch` 也能看到 ai6 起的 run。
- `ai acp` 走同样注册路径：stdio 是主 ACP peer，control socket 接 hub 的其余 peer；stdio peer 断开或收到终止信号时退出并写最终状态（`subcommand/acp/acp.go:5-8`、`subcommand/run/run.go:113-130`）。

### 2.2 `ls`

- 扫描 `<base>/runs/*/run.json`，按 `started_at` 倒序输出；坏 meta 跳过（`subcommand/ls/ls.go:26-58`、`subcommand/ls/ls.go:70`）。
- `status=running` 但 PID 已死或被复用 → 收敛为 `failed` 并落盘（`subcommand/ls/ls.go:52-65`）。
- 默认只列存活 run；`--all` 才含已结束的（`subcommand/ls/ls.go:62-65`）。
- `ls` 不通过 ACP 查询 agent——它读的是 run meta 文件（这是原版事实；Q2 的「变成 ACP client」指交互类命令 `send/watch/kill`，`ls` 的只读文件扫描保留）。

### 2.3 events 镜像

- 每收到一条 `_turn_end`，向 `events.jsonl` append 一行：`{"type":"agent_end","success":<bool>,"error":"...","timestamp":<unix>}`；`success` / `error` 取自 `_turn_end._meta`（`subcommand/run/run.go:391-419`）。
- 镜像不写文本/工具事件，因此 `watch --since` 的输出粒度是 turn，不是 token（`analysis/ai-agent-control.md` §B D7）。
- 进程退出不丢最后几行：文件是 append-only，进程死亡后仍可读（C6）。

### 2.4 run 生命周期（状态只在 run.json 上变化）

| 事件 | `status` 变化 | 说明 | 原版锚点 |
|---|---|---|---|
| `ai run` / `ai serve` / `ai acp` 启动完成 | → `running` | 写 `run.json`（含 PID、cwd、started_at）后才对外可见 | `subcommand/run/run.go:251-259`、`subcommand/run/tui/meta.go:27-39` |
| 一个 turn 结束（`agent_end` 镜像） | **不变**，仍 `running` | turn 完成 ≠ 进程退出；`send --wait` 返回后 run 仍可被驱动 | `subcommand/run/run.go:383-390`、`subcommand/run/run.go:391-419` |
| 收到终止信号 / 致命 agent 错误 | → `killed` / `failed` | 最终状态由进程自己或信号处理写 | `subcommand/run/run.go:383-390` |
| `ai kill` 走到 SIGKILL | → `killed`（由 kill 代写） | 进程已无法自写 | `subcommand/kill/kill.go:76-90` |
| `ai ls` 看到 `running` 但 PID 已死/复用 | → `failed`（收敛） | 避免僵尸 run 一直显示 running | `subcommand/ls/ls.go:52-65` |

> 没有「turn 结束就 done」的状态；`done` 只表示进程正常结束（`subcommand/run/tui/meta.go:19-25`）。

---

## 3. CLI 可观察语义

### 3.1 `send`

| 维度 | 契约 | 原版锚点 |
|---|---|---|
| 解析 | `--id` 缺省按 cwd 自动选择 run；消息可来自参数与 stdin（stdin 前置）；空消息 → 退出码 1 并提示 | `subcommand/send/send.go:17-49`、`subcommand/send/send.go:57-69` |
| 连接 | Unix socket dial → ACP 握手；连接失败 exit 1 | `subcommand/send/send.go:71-84`、`subcommand/send/send.go:207-212` |
| 无 `--wait` | `PromptAsync` 后立即打印 `message sent to run <id>` 并退出（fire-and-forget） | `subcommand/send/send.go:86-90` |
| `--wait` | 以 `_turn_end` 为结束边界；期间收到的 `agent_message_chunk` 可流式输出；`--summary` 只留最终文本 | `subcommand/send/send.go:91-130`、`subcommand/send/send.go:140-170` |
| 超时 | `--timeout` 默认 **4m**，`0` 表示不限；超时 exit **2**（turn 仍在飞行，未完成） | `subcommand/send/send.go:24`、`subcommand/send/send.go:91-98` |
| 退出码 | 0 = 看到 `_turn_end`；2 = 超时；1 = 流关闭无 `_turn_end` / `_request_error` / 发送失败 | `subcommand/send/send.go:91-130` |

> `send` **始终**发 prompt（含 `/steer` 这类 slash 文本），不另设私有 control 方法（`subcommand/send/send.go:78-88`）。

### 3.2 一次 `send --wait` 的帧序列

```
client → server   session/prompt {sessionId, prompt:[{type:"text",text:"..."}]}
server → all      session/update {user_message_chunk}          （回显）
server → all      session/update {agent_message_chunk ...}     （delta，可多条）
server → all      session/update {_turn_end, _meta:{success:true}}
server → client   {id, result:{stopReason:"end_turn"}}
client → exit 0
```

- `send --wait` 在 `_turn_end` 到达时就退出，并不等待 response；response 仍由同一连接消费（异步路径），但不改变退出判定（`subcommand/send/send.go:91-130`）。
- 超时只取消客户端等待，不向 server 发 cancel；turn 仍在飞行，因此退出码 2 的语义是「未完成」而非「失败」（`subcommand/send/send.go:91-98`）。
- `--summary` 只影响输出过滤，不影响 `_turn_end` 边界（`subcommand/send/send.go:154-170`）。

---

### 3.3 `watch`

| 模式 | 触发 | 行为 | 原版锚点 |
|---|---|---|---|
| TUI（默认） | 无 `--since` / `--follow` | 要求 run 存活；用 ACP client 的 live update 驱动 TUI | `subcommand/run/watch_model.go:415-419`、`subcommand/run/watch_model.go:465-482` |
| `--since <byte-offset>` | 机器可读旁路 | 打开 `events.jsonl`、seek 到 offset、逐行原样输出，最后一行 `__offset:<新偏移>`；**不 poll**、允许 run 已结束 | `subcommand/run/watch_model.go:503-532` |
| `--follow` | 机器可读流 | 要求 run 存活；先 `session/load` 回放（失败只警告、继续 live），再逐条重发 ACP `session/update` envelope；遇 `_turn_end` 停止；末尾 stderr `__seq:<n>` | `subcommand/run/watch_model.go:436-441`、`subcommand/run/watch_model.go:557-653` |
| `--follow --pretty` | 人类可读流 | 同 ACP stream，但渲染成对话文本；`--summary` 只留最终文本 | `subcommand/run/watch_model.go:659-700` |

- `--since` 与 `--follow` **不组合使用**：源码里 `--follow` 分支先返回，两者同给时 `--since` 的一次性读取不执行（代码事实是优先级，不是显式互斥报错，`subcommand/run/watch_model.go:434-457`、`subcommand/run/watch_model.go:456-461`）。契约只承诺两者分别单独使用。
- `--follow` 默认超时 **10m**（`0` 不限）；退出码 0 = 看到 `_turn_end`、2 = 超时、1 = 未结束（`subcommand/run/watch_model.go:538-555`）。
- 流关闭但进程仍活 → stderr 说明「连接断开，不是崩溃」；进程已死且无 `_turn_end` → 说明「crash/kill」（`subcommand/run/watch_model.go:627-638`）。
- `__seq` 是 ACP stream 的序号；**不是** `__offset`，也**不**每行输出一个（`analysis/ai-agent-control.md` §B D5/D9）。

### 3.4 `kill`

1. `--id` 缺省按 cwd 选 run；`--force` 直接走 SIGKILL 快路径（`subcommand/kill/kill.go:19-35`）。
2. 优雅路径：连 ACP control socket → `session/cancel` → 关连接 → SIGTERM → `waitForExit(pid, 5s)`（`subcommand/kill/kill.go:42-61`）。
3. 仍存活 → SIGKILL；若 `Getpgid(pid)==pid`（进程组 leader）再 `kill(-pid, SIGKILL)` 清理子进程（`subcommand/kill/kill.go:69-96`）。
4. SIGKILL 路径必须代进程写 `run.json` 的 `status=killed` 与 `finished_at`，因为进程已无法自写（`subcommand/kill/kill.go:76-90`）。
5. socket 不可用 → 退化为信号路径；不得因为 socket 失败就放弃 kill（`subcommand/kill/kill.go:62-65`）。
6. 只作用于目标 id；清理范围限定在该 run 目录，不扫 tmux、不误杀其他 run（C12 与 `docs/modules/07-ctl-subagent.md` R7.9）。

---

## 4. `_turn_end` 与 ctl `TurnEnd` 的统一

Q2 之后，turn 结束只有**一个**可观察边界：

```
WAL 落最终消息 → 内部 TurnEnd(reason) → ACP `_turn_end` → session/prompt response
                                  ↓
                     events.jsonl 的 agent_end 行（镜像）
                                  ↓
        send --wait 退出 / watch --follow 退出（events.jsonl 供 --since 事后读）
```

- `_turn_end` 是唯一 wire 边界，`session/prompt` response 一定在它之后（`rpc-protocol.md` P7；`pkg/protocol/acp.go:772-788`）。
- `architecture.md` §7 的内部 `TurnEnd(reason)` 是**同一事实的内部投影**，ctl JSONL 的 `TurnEnd` 事件随 ctl 协议一起退场，客户端不得同时等两套边界（见 rpc-protocol.md §7）。
- `events.jsonl` 的 `agent_end` 是给 `--since` 的**事后镜像**，不参与实时等待；`--follow` 用的是 ACP `_turn_end`（C6/C8）。
- cancel 的语义不变：`session/cancel` 让当前 turn 的 `stopReason` 变成 `cancelled`，`_turn_end._meta` 仍带 `success` / `error`（`pkg/protocol/acp.go:625-635`、`pkg/protocol/acp.go:772-788`）。
- 迁移验收：同一 turn 中，`send --wait` 与 `watch --follow` 都由 `_turn_end` 退出；`ls` 不判 turn idle，只按 run.json 的进程状态展示（§2.4），任一 CLI 提前返回即为 bug。

---

## 5. slash 控制面

- **allow-list**：首 token 命中已注册命令才同步快答；未注册的 `/...` 按普通文本 prompt 处理（C9；`pkg/protocol/acp.go:464-481`）。
- `/skill:<name>` 故意不被拦截，在 prompt handler 里展开为完整 skill block（`pkg/protocol/acp.go:532-534`、`pkg/app/rpc_app.go:364-382`）。
- `/compact` 在同步 handler 前额外回显一条 `user_message_chunk`（`pkg/protocol/acp.go:469-478`）；三态与压缩链路见 `context-management.md`，本文只约定快答边界。
- `/steer`：空消息报错；先做 skill 展开；`one-at-a-time` 且已有 pending 时报错；成功后异步注入 guidance（`pkg/app/rpc_help_handlers.go:14-41`）。
- `/follow-up`：要求 streaming；模式须为 `one-at-a-time` 或 `queue`；`one-at-a-time` 下不允许重复 pending（`pkg/app/rpc_help_handlers.go:43-68`）。
- `/abort`：要求 streaming，否则报错；调用 Abort（`pkg/app/rpc_help_handlers.go:70-83`）。
- 目录含 22 个命令（21 可见 + `/env`）；ai6 当前缺 `/env`，按 Q10 补，**secret 只回请求方、不写会话历史**（`pkg/app/rpc_env_handlers.go:16`、`analysis/ai-agent-control.md` §D D1）。
- slash 失败必须同时回可见 chunk 与 JSON-RPC error（`pkg/protocol/acp.go:550-563`）。

---

## 6. subagent 控制（`ai serve` 起的子 agent）

1. **启动**：`ai run` 在**独立进程组**里 spawn detached `ai serve` 子进程，等 id-file 出现后才返回（`subcommand/run/run.go:533-570`）。`ai serve` 自己注册 run meta + control socket，并长驻跨 turn（C10）。
2. **派活**：主 agent 用 `ai send "<text>"` 发 prompt；`/steer` / `/follow-up` / `/abort` 也是普通 prompt 文本（§5），人类与 agent 的操作路径一致（`analysis/ai-agent-control.md` §A D3）。
3. **观察**：`ai watch --since 0` 取一次性历史，`ai watch --follow` 取 live ACP stream；后者以 `_turn_end` 为完成信号（`subcommand/run/watch_model.go:503-532`、`subcommand/run/watch_model.go:627-653`）。
4. **清理**：`ai kill` 按 §3.4 顺序；每个子 agent 结束时都要 kill，只清理属于自己的 run id（AGENTS.md「Subagent 纪律」）。
5. 【W12-1 已移除】~~上限：同时运行 ≤ 5（provider 限流），第 6 个在写 id-file / 注册前拒绝~~。无并发 run 上限（原版行为）；`register_run` 增量写 registry.json 缓存，启动不做 runs 目录全盘扫描。
6. 一个 run 的 session 文件不共享给两个 `serve`；`ls` 按 cwd / id 区分（`analysis/ai-agent-control.md` §6 边界）。

---

## 7. 多客户端对 CLI 的可见后果

协议层路由定义在 `rpc-protocol.md` §6；本文件只写 CLI 观察到的结果：

- 主 agent 的 `ai send` 与 `ai watch --follow` 同时连同一 control socket：二者的 `session/update` **相同**（含 `_turn_end`），因此 watch 能看到 send 触发的完整 turn（`pkg/transport/hub.go:247-259`）。
- `session/prompt` 的 response（含 `stopReason` / slash 的 `_meta.commandResult`）**只回 send 的连接**；watch 不应期待收到它（`pkg/transport/hub.go:144-166`、`pkg/transport/hub.go:192-205`）。
- `watch --follow` 的 `session/load` replay **只缓冲给 watch 自己**；load 失败则不回放，watch 退回 live-only 并警告（`pkg/transport/hub.go:172-188`、`subcommand/run/watch_model.go:599-607`）。
- 一个连接断开不会打断另一个连接上的 turn；只有 server 进程退出才让两者同时收到流关闭（`pkg/transport/hub.go:272-282`）。

---

## 8. 兼容期：ctl JSONL 退场

Q2 已拍板，迁移契约如下（协议面见 `rpc-protocol.md` §7）：

> 当前过渡边界：`run.json` 的 `acpSocket` 非空即指定 ACP，在线 `send/watch` 不因缺 `session`、socket 不存在或握手失败切换到 TCP。未声明 ACP 的 run 和 `kill` 的故障清理仍保留既有兼容分支（见 `../modules/07-ctl-subagent.md` §11）。以下是退场目标。

1. **新 run 只注册 ACP control socket**：不再提供 ctl 的 `prompt` / `cancel` / `subscribe` / `shutdown` 方法；`ai acp` 也一样（C1/C2）。
2. **CLI 先握手**：`send/watch/kill` 连上 control.sock 后按 JSON-RPC 帧与 `initialize` 结果识别 ACP；识别成功才发 ACP 方法。`ls` 变 ACP-aware：按 run.json 区分新 ACP run 与旧 ctl run，但不通过 ctl 查询 agent。
3. **旧 run 只读兼容（默认值，待确认）**：握手失败的历史 run 只支持 `ls` 展示（标 legacy）与 `watch --since` 读 `events.jsonl`；`send/kill` 返回明确错误并提示重启 run。兼容期**不**新增 ctl 方法、不向旧协议写数据。
4. **结束条件**：所有 legacy run 退出后删除该分支，并在 `tests/ORIGIN.md` 记为「ctl JSONL 已退场」。
5. **`TurnEnd` 双边界禁止并存**：任何 CLI 代码路径不得同时等 ctl `TurnEnd` 与 `_turn_end`，否则同一次 cancel 会返回两个完成信号（§4）。

---

## 9. 可观察行为（验收向量来源）

| # | 可观察行为 | 观察方式 |
|---|---|---|
| O1 | `ai acp` 启动后出现在 `ai ls`；`send --wait` 能驱动、`kill` 能优雅停 | CLI smoke |
| O2 | `run.json` 含 id/pid/cwd/status/started_at；PID 死掉的 `running` 被 `ls` 改成 `failed` | 文件系统断言 + 手工杀进程 |
| O3 | 一个 turn 结束后 `events.jsonl` 恰多一行 `agent_end`，没有文本/工具行 | 读文件 |
| O4 | `watch --since 0` 输出历史行 + 末行 `__offset:N`，且不连接 ACP | fake socket 计数为 0 |
| O5 | `watch --follow` 先输出 replay 再输出 live update，以 `_turn_end` 收尾并打印 `__seq` | 原始输出断言 |
| O6 | `watch --follow` 超时 exit 2；正常结束 exit 0；流关闭无 `_turn_end` exit 1 | 超时场景 |
| O7 | `send --wait` 超时 exit 2 且明确「turn 仍在飞行」；正常 exit 0；无 `_turn_end` exit 1 | 超时场景 |
| O8 | 无 `--wait` 的 `send` 立即返回，不阻塞到 turn 结束 | 计时 + fake agent |
| O9 | `kill` 顺序：先看到 `session/cancel`，再 SIGTERM，5s 后仍活才 SIGKILL；进程组 leader 时整组被杀 | fake proc 调用序列 |
| O10 | `kill --force` 直接 SIGKILL，且 `run.json` 写 `killed` | fake proc + 文件 |
| O11 | 两个客户端同时 `watch`，两边收到相同 notification；只有发 prompt 的一边收到 response | 双连接集成场景 |
| O12 | `watch` 的 load replay 失败时只警告，不丢后续 live update | fake load 错误 |
| O13 | `/steer ""` 报错；已有 pending 且 one-at-a-time 时再 `/steer` 报错 | slash 集成 |
| O14 | `/follow-up` 非 streaming 时报错；`/abort` 非 streaming 时报错 | slash 集成 |
| O15 | 未注册 slash 仍作为 prompt 进入 agent；`/skill:x` 进入展开路径 | fake LLM 请求体 |
| O16 | 【W12-1 已移除】~~第 6 个并发 run 被拒且未写 id-file~~；并发上限约束已删除，任意数量 live subagent 均放行 | 上限场景 |
| O17 | 旧 ctl-only run 可被 `ls` 标 legacy、`watch --since` 读历史；`send` 明确报错 | 兼容期场景 |

---

## 10. 有意偏离（同步 `tests/ORIGIN.md`）

| # | 偏离 | 理由 |
|---|---|---|
| A1 | 控制面从 ctl JSONL 收敛到 ACP；旧 run 只读兼容 | Q2 已拍板；兼容期细则 §8 为**默认值，待确认** |
| A2 | `watch --follow` 用 ACP stream + `_turn_end` + `__seq`，不用上游文档写的 200ms 文件 poll / `__offset` / `agent_end` | 上游描述与代码冲突（analysis §B D5/D7/D9）；按代码事实写契约 |
| A3 | `events.jsonl` 只写 `agent_end` 一种行，不写 `text_delta` / `tool_*` | 原版 mirror 代码事实（C6） |
| A4 | `ls` 保留文件扫描（不通过 ACP 查询 agent） | 原版事实；「CLI 变 ACP client」只约束交互式控制命令 |
| A5 | 【W12-1 已移除】~~并发 subagent ≤ 5，第 6 个拒绝~~。曾为 ai6 运维约束（provider 限流），原版无代码证据；因启动性能（全盘 `scan_raw`）按用户决定移除，回归原版行为 | 来源与证据见 `tests/ORIGIN.md` W12-1 条目 |
| A6 | run 目录 `<base>` 为 `~/.ai`，与原版共用 | 与 `session-and-resume.md` §9 A6 一致：对外接口不变则格式差异属内部实现，共用后原版 `ai ls`/`ai watch` 可直接读到 ai6 的 run |
| A7 | 不实现 detached `ai run` 的 tmux 自动清理 / `start_subagent` / `wait_all_sessions` | ADR003 主体无原版实现证据（DECISIONS P2） |
| A8 | `/env` 补入但 secret 只回请求方、不入历史 | Q10；ai6 现把命令回复写进 replay，必须同时改掉 |

---

## 11. 当前实现缺口（2026-11-27）

| 缺口 | ai6 现状锚点 |
|---|---|
| `ls/send/watch/kill` 走 ctl TCP JSONL + `TurnEnd`，非 ACP client | `modules/ctl/protocol.ta:1-2`、`modules/ctl/server.ta:182-239`、`modules/ctl/client.ta:47`、`src/main.ta:290-293` |
| 无 `~/.ai*/runs/<id>/{run.json,events.jsonl,control.sock}`；用 `id.json` + `status.json` + loopback 地址 | `modules/ctl/paths.ta:10-12`、`modules/ctl/paths.ta:35-42`、`docs/modules/07-ctl-subagent.md:44` |
| `ls` 依赖 `registry.json` 索引（上限 5）而非扫 run.json；状态含 stopped/stale | `modules/ctl/registry.ta:1-13`、`modules/ctl/paths.ta:10-12` |
| `ai acp` 不注册 run / control socket，`ls` 看不到 | `src/main.ta:61-88`、`modules/ctl/registry.ta:107` |
| `kill` 无 ACP cancel、无 SIGTERM 补偿阶段 | `modules/ctl/kill.ta:1-2`、`modules/ctl/kill.ta:30-40` |
| `watch` 无 `--since` 文件旁路、无 `__seq` | `src/main.ta:47-49`、`src/main.ta:290-291` |
| 无 ACP Hub；ctl 用 seq/subscriber 广播，response 无按 id 路由，replay 无按连接缓冲 | `modules/ctl/server.ta:59-61`、`modules/ctl/server.ta:239-260` |
| `/steer` 无 skill 展开与 steering-mode pending 检查 | `src/deps.ta:1361-1370` |
| slash catalog 缺 `/env` | `modules/commands.ta:65-87` |
| 控制面事件是 ctl `TurnStart/TurnEnd/TextDelta/...`，非 ACP `session/update` | `modules/ctl/protocol.ta:44-85` |

> 缺口只记事实；修复顺序由实现轮次任务书决定。