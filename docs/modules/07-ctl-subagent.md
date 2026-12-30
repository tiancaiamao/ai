# 07 — CLI / 控制协议 / subagent 生命周期

## 1. 职责 / 非职责

**职责**：提供 `serve/watch/send/kill/ls` 五个命令；新 run 通过 ACP UDS 注入 prompt / 收 update / cancel，未声明 ACP 的 run 和 `kill` 的故障清理仍可使用 legacy loopback 上的 JSONL 控制协议；管理 run registry 与 id-file。生命周期只靠控制面 + PID，不创建/杀 tmux session。

**非职责**：不实现完整 ACP 语义：stdio 前端见模块 10；CLI 只做 transport/握手切换与受限事件兼容映射（`--since`/`__seq`、SIGTERM fallback、状态词收敛留 W3）；不实现 TUI（`--pretty` 渲染为原版同款对话文本，非 TUI 样式）；不做历史检索；不解释事件语义。

## 2. 可观测边界（黑盒视角）

| 观测点 | 形式 | 例子 |
|---|---|---|
| 输入 | `os.args` + stdin + 环境变量 | `ai serve --role coder --input-file /tmp/t.md --name n --id-file /tmp/n.id` |
| 输出 1 | stdout / stderr 文本（watch 打印事件） | `{"type":"TurnStart",...}` |
| 输出 2 | id-file 内容 + run registry 目录文件 | `/tmp/n.id` → JSON |
| 输出 3 | Unix socket 上的 JSONL 消息（由 fake client 记录） | `{"id":7,"method":"prompt","params":{...}}` |
| 输出 3b | UDS 上的 ACP JSON-RPC 帧（由 fake Conn 记录） | `{"jsonrpc":"2.0","method":"session/prompt",...}` |
| 输出 3c | run 目录 `inspect.sock`（TA 专属，原版无）：运行时内窥服务 | `tinyactor attach <dir>/inspect.sock ps` |
| 输出 4 | 子进程调用（由 fake `proc` 记录） | serve 不发子进程调用；kill 只按 PID 操作 |
| 退出码 | 进程退出状态 | kill 后 PID 不存在；watch 在 TurnEnd 后 0 |
| 不依赖 | llm / tools 的具体实现（通过 agent 注入） | — |

**关键**：L1/L2 测试全部用 fake proc + 临时 HOME + 临时 socket 路径；L3 smoke 才起真进程。

## 3. 契约

```ta
type RunId = {id: String, pid: Int, socket: String, role: String, name: String, createdAt: String}
type CtlMsg {
  id: Int,                          // 请求 id；成功/错误响应必须回传
  set_config: {key: String, value: Json},  // auto_compaction 等运行时开关
  prompt: {text: String, source: String},
  cancel: {},
  subscribe: {fromSeq: Int},
  status: {},
  shutdown: {},
  update: {event: TurnEvent, seq: Int}     // server → client
}

fn cli_main(args: List(String), deps: CliDeps) -> Int
fn serve(opts: ServeOpts, deps: CliDeps) -> Int      // 不返回，直到 shutdown
fn watch(id: String, follow: Bool, pretty: Bool, timeout: String, deps: CliDeps) -> Int
fn send(id: String, text: String, wait: Bool, deps: CliDeps) -> Int
fn kill(id: String, deps: CliDeps) -> Int
fn ls(deps: CliDeps) -> Int
fn register_run(id: String) -> Unit              // 只登记本 run，无准入判定
fn release_slot(reg: Registry, id: String) -> Unit
```

**id-file 格式**（单行 JSON）：

```json
{"id":"run-xxx","pid":1234,"socket":"/Users/.../.ai/runs/run-xxx/ctl.sock","role":"coder","name":"n","createdAt":"..."}
```

**不变量**：
- id-file 一旦写入，在整个 run 生命周期内不变；kill 后文件保留（用于审计），registry 状态置为 `killed`（D21 四态词表）。
- 一个 run 只接受一个 socket 连接集合；`prompt` 消息按收到的顺序入 agent 队列。
- `watch` 从 `fromSeq` 开始回放已缓存的事件，再接收实时事件；不丢事件、不重复事件。
- **【W12-1 已移除】~~并发 live subagent ≤ 5，第 6 个在写 id-file / 注册前拒绝~~（C12/O16/A5）**：此约束是 ai6 自加的运维超集（原版无此代码证据），因启动性能问题（~5950 历史 run 目录时全盘 `scan_raw` 使 `serve` 启动 ~3.6s vs 干净 HOME ~69ms）按用户明确决定移除：任意数量的 live subagent 都允许启动。`registry.json` 是可丢弃的索引缓存，缺失/截断都视为空缓存，不作为准入计数来源；`registry.load()` 只读地把 PID 可确认死亡的 running 视图标为 stale，不写回缓存。PID 复用未做 start-time 校验，沿用 `ctl.CtlOps.alive`。


## 4. 状态归属与并发

- `ctl.server` actor 拥有：事件环形缓存（`seq → TurnEvent`）、订阅者列表、agent actor Pid、shutdown 标志。
- run registry 是 `~/.ai/runs/<id>/` 目录 + 一个 `registry.json`（由 serve 启动时原子写）。测试用临时 HOME。
  **注（A2/A9）**：base 已是 `~/.ai`；本模块的目录形制（`run.json` + `events.jsonl` + `control.sock`）仍待 W3/G3.1 对齐原版。
  registry.json 只是缓存：读路径只做只读 stale 过滤，不启动后台 GC，也不改写历史条目。
- `serve` 进程常驻（与原版一致：`ai serve` 不会自己退出）；不创建 detached tmux session，调用方在自己的 tmux 里运行 serve 属 shell 层工作流。
- 只有 `kill <id>` 能杀掉对应 PID；清理范围严格限定在该 run 的子目录。

## 5. 行为规则

- **R7.1** `serve` 顺序：解析 flag → 读取 input-file → **live+subagent 准入** → 监听 socket → 写 id-file → 登记本 run；超过 5 个或 `reserve_port` 返回非正端口时在 listen / id-file / run.json / registry 写盘前 exit 2（`deps` 装配会先建本 run 的 trace 目录，该目录不是登记）。


- **R7.2** 必填 flag：`--id-file`；`--role` 默认 `coder`；`--input-file` 缺失时从 stdin 读 prompt；`--name` 默认取 id 前 8 位。
- **R7.3** `--pretty`、`--timeout` 等现有 flag 必须被解析且不报错；`--pretty` 把流渲染成原版同款对话文本（渲染器 `modules/ctl/render.ta` 的 `pretty_of_line`/`render_step`：`user:`/`assistant:`/`thinking:`/`tool: <name> start|done|error`/`ctl: ai: turn complete`，样式对齐 `subcommand/run/watch_model.go:414,561-589`；#596 起 legacy ctl 面与 ACP 面共用同一渲染器，ctl 客户端先把 update 事件 reshape 成 session/update 形），`--summary` 只留最终文本；**I-3** 起不再忽略。
- **R7.4** 控制协议每条消息是一行 JSON：请求 `{"id":n,"method":...,"params":...}`，成功 `{"id":n,"result":...}`，错误 `{"id":n,"error":{"code":"unknown_method","message":"..."}}`，推送 `{"method":"update","params":{"event":<TurnEvent>,"seq":n}}`。未知 method 回错误但**不关闭连接**。
- **R7.5** `prompt` → `enqueue(agent, p)`；`wait=true` 的 `send` 等到下一条 `TurnEnd(reason=done|error|max_turns)` 才返回，期间收到的事件不影响等待。
- **R7.6** `cancel` → `cancel(agent)`；不改变已缓存事件。
- **R7.7** `subscribe{fromSeq}`：先回放缓存中 seq ≥ fromSeq 的事件，再进入实时推送；缓存缺段时返回 `error{gap}`。
- **R7.8** `watch --follow`：收到 `TurnEnd` 后打印剩余事件并退出，退出码由 `TurnEnd.reason` 决定——对齐原版 `followWatchExitCode`（`subcommand/run/watch_model.go:577-589`）：`error`（TA 归一成 `error: <msg>`）/ 超时 2 / 流断开 1 / 其余（含 `cancelled`）0；原版把 error turn 判为 3，TA 旧实现一律 0 会把失败的 turn 报成成功（向量 `acp/watch-exit-code`）。`session/load` 失败（busy run 的 `cannot load session while a prompt is in flight`）**不是**退出码 2：stderr 打一行 `warning: session replay failed (session/load failed: <message>); showing live updates only`（逐字对齐原版 `:626-633`）后继续只收 live 更新。**非 `--follow` 与 `--follow` 同生命周期（#544）**：回放（或 warn 跳过回放）后持续收 live update 直到 `TurnEnd` 收口，退出码同 followWatchExitCode——对齐原版 TUI attach 分支「回放后持续刷新」语义；ta 无交互面，「用户退出」不可达，取 turn 收口即退（旧「回放完即退」偏差已解除）。live update 的数据源由两条汇入线保证：legacy turn 事件经 `holder_loop.forward_acp` 同步转发 acp_server（`deps.wire_acp_event_fanout` 在 serve/ai acp 启动 ACP socket 后装配，见 `src/deps.ta` #544 注释），ACP 自身发起的 turn 经 W15-fix4 mirror 直投——两条线在 holder 处天然互斥，无双份。`--timeout` 是与现有 CLI 一致的 duration 字符串（如 `2m`、`1s`）到达仍未结束则以非零码退出并打印已收到事件。
- **R7.9** `kill`：从 run.json 读 pid → 新 run 经 ACP `session/cancel`（legacy 发 `shutdown`）→ 等待收敛（5s）→ 仍存活则 SIGTERM → 有界等待（1s）→ 仍存活才 SIGKILL → release_slot → 标记 `killed`；`--force` 跳过 cancel/wait/TERM 直接 SIGKILL。SIGKILL 前仅在目标 PID 等于其 pgid 时补组杀，不调用 `pkill`。**只作用于该 id**；旧 id-file 残留的 `tmux` 字段被忽略，不调用 tmux、不产生 tmux 相关 stderr。
- **R7.10** 进程意外死亡后 registry 残留：`registry.load()` 在只读视图里显示 `stale`，不写回缓存；`kill` 对 stale run 只做清理（release_slot + 标记 `killed`），不报错。
- **R7.11** 【W12-1 已移除】~~并发 live subagent 上限 5（原版无此上限，ai6 运维超集非等价）~~：无并发 run 上限（原版行为）。`register_run` 增量写缓存——只读既有 registry.json 并 merge 本条 (id → running)，`serve` 启动路径不做 runs 目录全盘 `scan_raw`，启动耗时与历史 run 数量解耦；`scan_raw` 仍服务 `ls`/`resolve`/`--since`/`kill` 的列全与对账。
- **R7.12** 所有 socket 路径都在 `~/.ai/runs/` 下；长度超 Unix socket 限制时用短 hash 目录名 + id-file 存真实 id。
- **R7.13** `set_config{key,value}`：server 校验 key/value 后转发给 agent；`auto_compaction=false` 关闭 idle compaction 触发，重新设 true 后下一次 TurnEnd 才重新安排；未知 key 回 `error{code="unknown_config_key"}`，不关闭连接。
- **R7.14** 每个 run 由 `serve` 生成一个非空 sessionId，初始 prompt 与 server 收到的所有 `prompt` 都携带它；不同 run 的 sessionId 不同（原版每 run 一个稳定 `GetSessionID`，opencode provider 靠它发 `x-opencode-session`）。
- **R7.15** `serve --model provider/id`：在首个 prompt 入队前切换活跃模型。解析语义与原版 `ResolveModelOption` 一致：`provider/id` 精确匹配，纯 `id` 遍历 models；未知值报 `unknown model: <value>` 并以非零码退出（不启动 serve），空值跳过（沿用 config 默认模型）。应用语义与 ACP `set_config_option` 切模型同构：wrapper `SetAgentModel` 与斜杠命令侧活动模型（`deps.command_set_model` → `Effects.set_model`）都要同步，否则 `/context` `/stats` 仍显示 config 默认模型与窗口。
- **R7.16** `send --wait` 输出：默认模式逐条 emit 订阅到的 update 行（NDJSON，与 watch 默认输出同形，含 TurnEnd 行）；`--summary` 抑制事件流，只累计 assistant TextDelta，TurnEnd 后打印 trim 后的最终文本。退出码语义不变（0=done，1=disconnect，2=timeout）。锚点：原版 `subcommand/send/send.go:99-165`。
  - **R7.16a** busy steer 的 `TurnEnd(cancelled)`（被取消的旧 turn 收尾）不是本次 prompt 的完成信号：`send --wait` 丢弃旧 turn 尾部混入的 delta，继续等 steered turn 的 `TurnEnd`（`--timeout` 兜底）。busy steer 的 prompt 回执 result 带 `steered: true`；非 wait 模式提示 `(steered: interrupted the in-flight turn)`。见 #556。
- **R7.17** `shutdown`（`ai kill` 的优雅停止）若 agent 正在 turn 中，必须先向 agent 发 `CancelAgent`，等 `TurnEnd(cancelled)` 后再关闭连接并停止 serve；空闲时立即停止。这样 kill/SIGTERM 等价路径与 `/abort` 共用同一取消收尾，WAL 配对不丢。锚点：原版 `subcommand/run/run.go:366-378` 的 SIGTERM handler 先 `cancel()` 再退出。
- **R7.18** `send --wait` 完成判定的时序契约：**ACP 新 run 只认 ACP `_turn_end` update；`session/prompt` 的 JSON-RPC result（即使带 `stopReason`）不算完成**（向量 `acp/send-wait-turn-end`）。legacy run 沿用下列 ctl `TurnEnd` 契约（D18 过渡期有意偏离，非等价）：同一条 TCP 连接先发 `subscribe(liveOnly=true)` 再发 `prompt`；server 串行处理行，订阅先注册、prompt 后入队，因此本次 turn 的 `TurnEnd` 不会早于订阅。客户端以收到的 prompt result 行 seq 作为 `from_seq` 并置 `armed`；只认 `seq > from_seq` 的 `TurnEnd`，更早的（上一个 turn 或订阅前回放）一律忽略。完成 = 收到这样的 `TurnEnd(reason)`（退出码按 reason 映射），或连接断开（退出 1）；没有收到就不返回（**成功判定不靠超时**）；连接断开则退出 1。CLI 默认 `--timeout 4m` 只是兜底：到期以退出码 2 失败退出，不是完成信号；`--timeout 0` 关闭该兜底，此后 `is_done` 的裸 `recv` 可能无限阻塞，因此生产调用方仍需自己设看门狗。原版锚点：`pkg/protocol/acp.go:772-788` 先 `_turn_end` 后 result，`subcommand/send/send.go:99-165`。以下窗口由设计排除而非靠缓冲兜底：订阅注册前的事件不在 Hub replay 内（G2.3）；慢订阅者的 socket 背压必须在按连接 writer actor 内消化，不得阻塞 server 广播或其他订阅者（B2 红→绿向量 `cli/backpressure*`）。B3 补充：writer 停/死后 `transport.send_line` 必须返回负值并累加 `write_failures`，不能排队后假装成功；`connect` 先等 writer 登记完成，避免首条请求撞上未登记窗口。writer mailbox 仍无界，见 `docs/modules/09-test-harness.md` 的已知限制。

- **R7.19** 广播投递失败必须可观测且不得阻断其他订阅者：`server.send_line` 必须把 `deps_send_line` 的返回值向上传播；任一订阅者写失败（负值）时，server 累加累计失败数并经注入的 `ops.warn` 向 **stderr（fd 2）** 打一条 warn，内容含 run/session 标识与本次失败订阅者数。**严禁写 stdout**：`send --wait` 的 stdout 必须保持逐行可解析 NDJSON。失败订阅者不得被记为「已送达」，但广播必须继续把该行发给其余订阅者，包括 `TurnEnd`（B2 的存活性不回退）；**写失败后该 socket 必须从订阅集合摘除**，后续事件不再对它重试、不再重复计数或 WARN（TA 特有行为，Go hub 不在广播写失败路径摘除）。向量：`cli/delivery-failure-observable`。
- **R7.22** `ls` 表格 ID 列完整展示 run ID，不做截断：ai6 的 `make_run_id` 形如 `a<毫秒>-<pid>-<n>`，同批 run 共享时间戳前缀；原版按前 6 字符显示会把不同 run 显示成同一个 ID。列宽 24 足以容纳当前 ID 形制；长于列宽的 ID 不被截断（Go `%-24s`、TA `str.pad_end` 均保持整串），`--json` 仍输出完整 ID。向量：`ctl/ls-output-parity`（三条长 ID 行 + 两条短 ID 行）。

- **R7.20** legacy ctl 上的斜杠命令回复遵守 S4/I8（Q10 收紧）：`Reply`/`Fail`/`Quit` 的回复**只写发起请求的那条连接**（`Reply`→result（handler 返回 JSON object 则透传，否则 `{"queued":true}`）、`Fail`→`error{code="command_failed"}`），不 append 进 `ServerState.entries` ring、不 `broadcast` 给其他订阅者；secret 明文因此不出现在可 fetch 缓存或旁落订阅者。未注册 `/xxx` 仍按普通 prompt 排队（allow-list 回退语义不变，G7.6）。向量：`tests/ctl_commands_test.ta`（entries ring 计数不变、watcher 无命令帧、失败文本只在请求方 conn）。
- **R7.21** 健壮性补强（偏离登记 hangfix）：`modules/ctl/watchdog.ta` monitor serve 装配的关键 actor（hub / acp-server / unix-acceptor / ctl-server / agent），任何 DOWN（含 normal 退出）追加一行到 `<run_dir>/crash.log`（毫秒时间戳前缀）并写 stderr；副作用经注入 `log_line`，模块自身零 IO。向量：`ctl/watchdog-crash-log`。


## 6. 错误与边界

- id-file 不存在 / JSON 坏：`watch/send/kill` 打印 `bad id file: <path>` 并以非零码退出。
- socket 不可达：打印 `no running agent for <id>`；不等待超时。
- 两个 `watch --follow` 同时连接：各自独立收到全量事件（server 广播），互不影响。
- id-file 含旧 `tmux` 字段（历史 run）：kill 只读 pid/socket，忽略该字段；socket 不可达时仍按 PID 清理本 run。
- `send --wait` 期间 agent 崩溃：等到 socket 断开后返回非零码，不永久挂起。

## 7. 验证

| 向量 ID | 输入 | 期望可观察结果 |
|---|---|---|
| `ctl/flags` | 全套 flag + 未知 flag `--pretty --timeout 3s` | 解析成功；未知 flag 报错 |
| `ctl/serve-idfile` | `serve --id-file /tmp/x.id` | id-file 单行 JSON 字段齐全且不含 tmux；socket 被监听，无 tmux 子进程调用 |
| `ctl/serve-input-file` | input-file 含 `hello` | agent 收到 Prompt.text=`hello` |
| `ctl/protocol-prompt` | fake client 发 `prompt` | agent 队列收到一条 Prompt，source 正确 |
| `ctl/protocol-unknown` | `{"method":"nope"}` | 返回 `error` 消息；连接保持 |
| `ctl/protocol-cancel` | 运行中发 `cancel` | agent actor 收到 cancel；事件流保持完整、不丢缓存 |
| `ctl/watch-replay` | 缓存已有事件 seq 1..5，subscribe fromSeq=3 | 只收到 3,4,5，顺序正确 |
| `ctl/watch-follow-exit` | 实时收到 TurnEnd | watch 打印全部事件后退出码 0 |
| `ctl/watch-timeout` | 无 TurnEnd，timeout="1s" | 非零退出码，打印已收到事件 |
| `ctl/send-wait` | turn 运行中发第二条 prompt | 第一条 TurnEnd 后第二条才入队；send 在该 TurnEnd 后返回 |
| `ctl/kill-target` | 两个 run id A/B，kill A | 只有 A 的 pid/socket 被操作，无 tmux 调用；B 仍存活 |
| `ctl/kill-stale` | registry 中 pid 已死 | 清理成功，状态 stopped，无错误 |
| `ctl/serve-stale-view` | 连续起多个 serve，registry 有 PID 已死的 running 历史条目 | 全部启动成功；读视图为 stale；历史 status.json/registry.json 零写入 |
| `ctl/serve-unknown-pid-view` | registry 有缺 run.json/pid 的历史条目 | 视图保持 running，不误标 stale；新 run 正常启动 |
| `ctl/no-run-limit` | 连续起 7 个 serve，registry 有 running 历史条目 | 7 个全部成功、全写 id-file；stderr 无限流提示；历史缓存状态不被改写 |
| `ctl/registry-isolation` | 旧 base 目录（迁移前的 `~/.ai6`）有数据 | 新实现只读 `~/.ai/runs`；旧目录零访问 |
| `ctl/no-tmux-dependency` | serve id=`run-legacy`；kill 的 id-file 残留旧 `tmux` 字段 | id-file 恰好含 id/pid/socket/role/name/createdAt；serve/kill 全程无 tmux 调用；kill 仍 shutdown→wait(5s)→kill_pid→registry stopped |
| `ctl/socket-long-path` | id 长度超过 Unix socket 路径上限 | socket 使用短 hash 目录；id-file 中 `id` 仍为原始长 id |
| `ctl/set-config-auto-compaction` | 发送 `set_config{auto_compaction:false}` 后 TurnEnd + timer 到期 | agent 收到关闭状态；无 compact entry；未知 key 回 error 且连接保留 |
| `ctl/session-id` | 两个 fake run 各自：初始 input-file prompt + server 收到 `prompt` 请求 | 每个 run 两条 Prompt 的 sessionId 非空且相等；两个 run 之间不相等 |
| `ctl/r5c-shutdown-cancel` | 忙时收到 shutdown，随后 `TurnEnd(cancelled)` | 先向 agent 发 `CancelAgent`，TurnEnd 后才 close；agent_calls=`cancel,turn`，close_calls=1 |

运行：`make test-module M=ctl`（L1，fake proc/socket）+ `make smoke`（L3，真进程）。

### 规则 → 向量覆盖

| 规则 | 向量 |
|---|---|
| R7.1 | `ctl/serve-idfile`, `ctl/serve-port-exhausted`, `ctl/no-tmux-dependency`, `ctl/no-run-limit` |

| R7.2 | `ctl/serve-input-file` |
| R7.3 | `ctl/flags`, `acp/client-render`（`tests/acp_client_test.ta#case_render_pretty`/`case_render_summary`/`case_render_turn_error`）, `ctl/client-render`（`tests/cli_test.ta#test_legacy_watch_pretty_renders`，#596：legacy 面真渲染） |
| R7.4 | `ctl/protocol-unknown` |
| R7.5 | `ctl/send-wait` |
| R7.6 | `ctl/protocol-cancel` |
| R7.7 | `ctl/watch-replay` |
| R7.8 | `ctl/watch-follow-exit`, `ctl/watch-timeout`, `acp/watch-exit-code` |
| R7.9 | `ctl/kill-target`, `ctl/no-tmux-dependency`, `ctl/kill-layers`, `ctl/kill-cancel-converged`, `ctl/kill-force`, `deps/kill-signals` |
| R7.10 | `ctl/kill-stale`, `ctl/serve-stale-view`, `ctl/serve-unknown-pid-view` |
| R7.11 | `ctl/limit-6`, `ctl/limit-6-live-subagent`, `ctl/limit-6-live-no-subagent`, `ctl/limit-6-stale-plus-live`, `ctl/limit-6-cache-rebuild-missing`, `ctl/limit-6-cache-rebuild-truncated`, `ctl/limit-6-after-release` |
| R7.12 | `ctl/registry-isolation`, `ctl/socket-long-path` |
| R7.13 | `ctl/set-config-auto-compaction` |
| R7.14 | `ctl/session-id` |
| R7.15 | `ctl/serve-model` |
| R7.16 | `ctl/send-wait-output` |
| R7.17 | `ctl/r5c-shutdown-cancel` |
| R7.18 | `cli/backpressure-other-subscriber-still-served`, `cli/backpressure-broadcaster-not-blocked`, `cli/three-subscriber-backpressure`, `cli/writer-stop-visible`, `acp/send-wait-turn-end` |
| R7.19 | `cli/delivery-failure-observable`（写失败后摘除死订阅者） |
| R7.20 | `tests/ctl_commands_test.ta`（S4：entries ring 不变、watcher 无命令帧、失败文本只在请求方 conn） |
| R7.21 | `ctl/watchdog-crash-log` |


## 8. 与原版的锚点

- `docs/archive/rpc-protocol.md` 与 `pkg/protocol/acp.go`：原版 ACP 的 `initialize/session/*/session/update`（本实现只借 `update` 的**形状**，不实现 ACP 握手）。
- `pkg/app/run.go` / `serve.go`：`serve` 常驻语义、`run = serve + TUI`。
- `pkg/app/watch.go` / `send.go` / `kill.go`：现有 CLI flag 与 `send --wait` 语义。
- 原版现行架构（取代旧 ADR-003）：`docs/architecture.md` Decision 4 = 每 agent 独立 detached bridge process + Unix socket 控制面，**not tmux / No tmux dependency**；`CHANGELOG.md` 2026-04 bridge-per-agent 同结论；旧 `docs/adr/003-tmux-subagent.md` 已 Superseded。
- 用户日常工作流（实测）：在自己的 tmux 中运行 `serve/watch/send/kill`（调用方 shell 工作流，不是 ai 内部行为）。subagent 技能的「≤5 并发」**不再是产品规则**：W12-1 按用户明确决定移除了 `serve` 侧的并发闸门（R7.11 旧语义），任意数量的 live subagent 均放行；来源与理由见 `tests/ORIGIN.md` B1/B2 与 W12-1 条目。

## 9. 模块 done 判据

相关向量 PASS + L3 smoke 通过；kill 不影响其他 run；TUI 不实现。ACP 控制 socket（`control.sock`）见 §10。

## 10. W2-3：run 目录 `control.sock` 与 legacy 共存

- `serve` / `ai acp` 除 legacy loopback 控制面外，还在 `<run_dir>/control.sock` 开 ACP socket（D11）；同一套 framing + `Conn` + W2-2 Hub，wire 帧和错误码不变。
- 磁盘形制：`run.json`（含 `acpSocket`）/`status.json`/`events.jsonl`/`error.log` + `control.sock(0600)`。`ai acp` 的 `socket` 字段为空（不监听 legacy TCP），但同样登记 run，`ai ls` 可见；`serve` 保留 legacy 地址供 `send/watch/kill` 使用（W2-4 才切换客户端）。
- 生命周期：活 socket 报 `in_use` 不抢占；stale socket（如 kill -9 残留）下次 listen 清理重建；正常退出（`shutdown` → `wait_stop` → close）移除 socket 文件。stop actor 现在把 shutdown 回传 `wait_stop`，否则该清理路径永远等不到消息（旧实现靠 killctl 的 SIGKILL 兜底）。
- `send/watch/kill/ls` 的连接方式与 stale 语义本棒未改；W2-4 在其上增加 ACP 选路（见 §11）。

## 11. W2-4：ACP 优先与 legacy 降级

`src/main.ta` 解析 run.json 后调用 `acpclient.route_of` 选路。下表适用于在线 `send/watch`；非 follow 的 `watch --since` 直接读事件文件。`kill` 保留原有清理路径：缺 `session`、文件缺失或握手失败时仍可用已登记的 legacy 地址；ACP 路径通过注入的 cancel 回调发 `session/cancel`。

| `acpSocket` | `socket` | pid | `control.sock` / 握手 | 判定 |
| --- | --- | --- | --- | --- |
| 非空 + `session` | 任意 | alive | 存在且 `initialize` 成功 | ACP |
| 非空 + `session` | 任意 | alive | 文件缺失或握手失败 | Unusable（报告 ACP 错误） |
| 非空但缺 `session` | 任意 | 任意 | 不握手 | Unusable |
| 缺 / 空 | 非空 | 任意 | — | Legacy |
| 缺 / 空 | 空 | 任意 | — | Unusable（`bad id file`） |
| 非空 + `session` | 任意 | dead | 不握手 | Unusable（stale 文件不当 live） |

- `send --wait` / `watch --follow` 的 stdout 仍为既有 `{"type":"TurnStart|TextDelta|ToolStart|ToolEnd|TurnEnd",...}` JSONL；ACP `session/update` 在客户端映射成这些行，回放中的 user chunk 不输出，live prompt echo 合成 `TurnStart`。完整事件收敛和 `send --wait` 最终等待语义留 W3。
- `kill` 在 ACP 路径只发 `session/cancel`（notification），保留 wait/kill/release/`stopped` 收尾；输出仍是 `"<id> stopped"`。SIGTERM fallback 留 W3 G3.5。
- `ls` 在存在 `status.json` 的真实 run 上仅追加 `" acp"` / `" legacy"` 标记，原 `<id> <status>` 两列不变；registry cache 与状态词不改。
- `run.json` 只增补 `session` 字段（D15）：`serve` 写 `session-<id>-<createdAt>`，`ai acp` 写活动 sid；字段差异完整清单见 `tests/ORIGIN.md`。

## 12. W2-5：两条控制路径现状（新 run ACP / 旧 run ctl）

- **新 run 主路径**：`run.json` 有非空 `acpSocket` + `session`、pid 存活、`control.sock` 存在且 `initialize` 成功 → `send/watch/kill` 全走 ACP UDS（`session/new|load|prompt|cancel` + `session/update`）；新 run 活动链 0 条 ctl 请求帧。
- **兼容分支**：未声明 ACP 且有 legacy `socket` 时，仍可使用 loopback TCP JSONL ctl。已声明 ACP 时只有 `kill` 保留 §11 的清理例外。