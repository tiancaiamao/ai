# ai-agent-control.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- D1 状态为“✅ Implemented”：所有 slash 命令已注册，`ai watch --follow` 可用（`ai-agent-control.md:3`）。
- D2 `ai` 有 RPC 协议（prompt、steer、abort、follow-up）和 CLI 子命令（serve、send、watch、kill、ls）（`ai-agent-control.md:7`）。
- D3 所有能力通过 slash 命令暴露；`ai send` 始终发 prompt；`/steer`、`/abort`、`/follow-up` 注册为 slash，无额外抽象层（`ai-agent-control.md:12-15`）。
- D4 `/steer` 在 `cmd/ai/rpc_help_handlers.go` 用 `app.server.RegisterSlash` 注册；逻辑含空消息报错、skill 展开、one-at-a-time/pending 检查、`ag.Steer`；并建议抽出共享 `steerAgent`（`ai-agent-control.md:19-64`）。
- D5 `ai watch --follow` 在 `cmd/ai/watch.go` 新增；实现为从 offset 读 events 文件、200ms poll、读 `run.json` status 判断退出、每事件后输出 `__offset:NNN`；理由是不用 socket stream（`ai-agent-control.md:66-94`）。
- D6 agent 控制命令速查：`ai serve --input/--system-prompt/--session`、`ai send`、`/steer`、`/follow-up`、`/abort`、`/model`、`/compact`、`ai watch --follow`、`ai watch --since 0`、`ai kill`、`ai ls`（`ai-agent-control.md:100-133`）。
- D7 events 文件逐行是 `text_delta/tool_execution_start/tool_execution_end/agent_end`；`--follow` 直接输出原始 JSONL，agent 用 `agent_end` 判断完成（`ai-agent-control.md:135-146`）。
- D8 P0 `/steer`：启动后 send 可 steer；非 streaming 时自动 compact 后再执行；空消息报错；与 `handleSteerSlash` 行为一致（`ai-agent-control.md:150-156`）。
- D9 P0 `watch --follow`：持续输出事件；完成后输出 `agent_end` 并退出；`--since` 与 `--follow` 可组合；Ctrl+C 不丢 `__offset`；kill 后检测进程退出并输出剩余事件后退出（`ai-agent-control.md:158-165`）。
- D10 边界：`ai send` 有 30s socket 超时；忙时 prompt/slash 排队；steer/follow-up 不受超时限制（异步）；多个 send 因 socket 串行而无并发问题（`ai-agent-control.md:174-178`）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 准确 | `pkg/app/rpc_help_handlers.go:85-123`；`subcommand/run/watch_model.go:412` | slash 注册表存在且包含 steer/abort/follow-up；`--follow` flag 存在。 |
| D2 | 准确 | `cmd/ai/main.go:32-44`；`pkg/app/rpc_help_handlers.go:109-122`；`pkg/protocol/acp.go:459-481` | CLI 子命令与 ACP prompt/slash 分发都在。 |
| D3 | 准确 | `subcommand/send/send.go:78-88`；`pkg/app/rpc_help_handlers.go:109-122` | send 走 prompt 路径；控制能力走 slash registry。 |
| D4 | 部分准确 | `pkg/app/rpc_help_handlers.go:14-41,109-122` | 空消息、skill 展开、pending 检查、Steer 调用与 `handleSteerSlash` 一致；但文件是 `pkg/app/...`、API 是 `app.commands.Register`，仓库无 `server.RegisterSlash`；未找到 `steerAgent` helper。 |
| D5 | 与代码冲突 | `subcommand/run/watch_model.go:412-414,436-441,557-567,627-653` | `--follow` 连 ACP socket 流并在 `_turn_end` 停止；不是 200ms 文件 poll，`--since` 被传成 `fromSeq=0`，输出 `__seq` 而非每事件 `__offset`。 |
| D6 | 部分准确 | `subcommand/run/run.go:51-56,428-436`；`pkg/app/rpc_config_handlers.go:557`；`pkg/app/rpc_message_handlers.go:162` | 列出的命令/flag 基本存在；但 `--output json` 没有，实际有 `--pretty/--summary/--timeout`，且 `--since` 与 `--follow` 互斥。 |
| D7 | 与代码冲突 | `subcommand/run/run.go:391-419`；`subcommand/run/watch_model.go:627-638` | `events.jsonl` 只由 mirror 写 `agent_end`，没有 `text_delta/tool_*` 行；`--follow` 输出的是 ACP `session/update` JSON-RPC envelope。 |
| D8 | 部分准确 | `pkg/app/rpc_help_handlers.go:14-41`；`subcommand/run/watch_model.go:614-653` | 场景 1/3/4 成立；场景 2“非 streaming 自动 compact”在 steer  handler 中没有实现。 |
| D9 | 与代码冲突 | `subcommand/run/watch_model.go:436-441,540-555,627-653` | 场景 1 成立；2 看 `_turn_end` 而非 `agent_end`；3 不成立；4 输出 `__seq` 不是 `__offset`；5 按 stream close + `tui.IsRunning` 判定并打印提示。 |
| D10 | 部分准确 | `subcommand/send/send.go:24,91-98`；`pkg/transport/dial.go:11`；`pkg/app/rpc_help_handlers.go:36-39,66-67` | 忙时排队/异步 `ag.Steer` 成立；默认 wait 超时是 4m，dial 是 5s，不是 30s；slash handler 同步执行，只有 agent 侧调用是异步。 |

## C. 代码里有、文档没写的重要行为

1. slash 拦截是 allow-list：只有首 token 命中已注册命令才走命令路径，未注册的 `/...` 仍作为普通 prompt（`pkg/protocol/acp.go:464-481,515-543`）。
2. `/skill:<name>` 故意不走 slash 拦截，而是在 prompt handler 里展开成完整 skill block（`pkg/protocol/acp.go:532-534`；`pkg/app/rpc_app.go:364-382`）。
3. `/compact` 会在同步 handler 前额外发一条 `user_message_chunk` 回显命令文本；其他命令不回显（`pkg/protocol/acp.go:469-478`）。
4. slash 失败同时回一条可见 text update 和 JSON-RPC error，避免只发 error 时客户端看不到输出（`pkg/protocol/acp.go:550-563`）。
5. slash 成功结果作为 `agent_message_chunk` + `stopReason: end_turn` + `_meta.commandResult` 返回，不进入 agent turn（`pkg/protocol/acp.go:565-575`）。
6. `/follow-up` 要求 streaming、模式为 `one-at-a-time`/`queue`，且 one-at-a-time 下不允许重复 pending；`/abort` 要求 streaming（`pkg/app/rpc_help_handlers.go:43-83`）。
7. `send --wait` 默认 4m，退出码 0=完成、2=超时（turn 仍在飞行）、1=错误（`subcommand/send/send.go:24,91-98`）。
8. `watch --follow` 默认 10m，退出码 0=看到 `_turn_end`、2=超时、1=未结束（`subcommand/run/watch_model.go:413,540-555`）。
9. follow 先 `LoadSession` 回放历史，再读 live updates；连接关闭但未 `_turn_end` 时会区分“连接断开但进程活着”和“crash/kill”（`subcommand/run/watch_model.go:599-607,645-652`）。
10. `watch --since` 是独立的一次性文件读，按字节 offset seek 并打印 `__offset`；它不 poll（`subcommand/run/watch_model.go:503-532`）。
11. `events.jsonl` 的状态语义：`agent_end` 只表示当前 turn 完成，serve 进程仍存活，清理需要 `ai kill`；最终 status 由信号处理/致命错误写（`subcommand/run/run.go:383-390`）。
12. run 会 spawn 独立进程组的 `ai serve` 子进程并等待 id-file 出现（`subcommand/run/run.go:533-570`）。
13. `ai kill` 默认先 ACP cancel 再 SIGTERM、等 5s、仍存活才 SIGKILL；若 PID 是进程组 leader 再杀整组（`subcommand/kill/kill.go:37-96`）。
14. `ai ls` 会把 `running` 但 PID 已死的残留收敛为 `failed`，默认只列存活 run（`subcommand/ls/ls.go:52-65`）。
15. run 目录布局为 `~/.ai/runs/<id>/{run.json,events.jsonl,control.sock}`；状态值为 `running/done/failed/killed`（`subcommand/run/tui/meta.go:19-25,47-67`）。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1 | 21 个可见 slash + `/env` 共 22 个（`pkg/app/rpc_env_handlers.go:16`；`pkg/app/rpc_help_handlers.go:85-123`） | catalog 有 21 个，无 `/env`（`modules/commands.ta:65-87`） | 缺失 |
| D3 | `ai send` 发 prompt，控制走 slash（`subcommand/send/send.go:78-88`） | send 走 prompt/subscribe，`TurnEnd` 结束等待（`modules/ctl/send.ta:1-16,30-51`） | 一致 |
| D4 | steer 做 skill 展开与 steering-mode pending 检查（`pkg/app/rpc_help_handlers.go:14-41`） | `cmd_steer` 只 trim 空值并 `agent_loop.steer`，无 skill 展开/模式检查（`src/deps.ta:1361-1370`） | 行为不同 |
| D6 | follow-up/abort 要求 streaming（`pkg/app/rpc_help_handlers.go:54-56,70-82`） | 分别要求 `busy()` 与 `busy()==false` 报错（`src/deps.ta:1372-1400`） | 一致 |
| D5 | follow 用 ACP socket 流、`_turn_end`、`__seq`、10m（`subcommand/run/watch_model.go:557-653`） | loopback TCP 订阅 + `TurnEnd` 事件（`modules/ctl/paths.ta:40-42`；`modules/ctl/protocol.ta:44-51`；`modules/ctl/client.ta:169-177`） | 行为不同 |
| D7 | `--since` 按文件 byte offset + `__offset`（`subcommand/run/watch_model.go:503-532`） | 未实现 `--since`/`__offset`（`src/main.ta:41-52` 仅列 `--follow/--timeout/--pretty`） | 缺失 |
| D9 | 事件格式为 `text_delta/tool_*/agent_end`（`subcommand/run/run.go:391-419`） | 事件类型为 `TurnStart/TurnEnd/TextDelta/ToolStart/...`（`modules/ctl/protocol.ta:44-85`） | 行为不同 |
| C11 | detached `ai serve` 子进程与 run.json 状态机（`subcommand/run/run.go:533-570`） | serve 在进程内起 actor 与 listener（`modules/ctl/serve.ta:35-62`） | 行为不同 |
| C13 | cancel → SIGTERM → 5s → SIGKILL → 进程组（`subcommand/kill/kill.go:37-96`） | shutdown → wait_exit(5s) → kill_pid → release/stopped（`modules/ctl/kill.ta:1-2,30-40`） | 行为不同 |
| C14 | 扫描 `run.json`，无 registry 缓存；状态 running/done/failed/killed（`subcommand/ls/ls.go:26-58`） | `registry.json` 索引 + 每 run `status.json`，上限 5，状态含 stopped/stale（`modules/ctl/paths.ta:10-12,35-38`；`modules/ctl/registry.ta:1-13`） | 行为不同 |
| C7 | `send --wait` 默认 4m，超时 exit 2（`subcommand/send/send.go:24,94-98`） | 同样默认 240000ms 并有超时提示（`modules/ctl/flags.ta:158-183`） | 一致 |
| C1 | slash allow-list + 已注册命令（`pkg/protocol/acp.go:464-481,515-543`） | catalog + 路由分发（`modules/commands.ta:65-87,340-359`；`modules/ctl/server.ta:128,185-195`） | 一致 |

## E. 建议

- **纳入设计**：slash 作为统一控制面、`send` 只发 prompt、follow-up/abort 的 streaming 与模式守卫、send/watch 超时与退出码、run 生命周期状态。
- **修正后纳入**：把“文件 poll + `__offset` + `agent_end`”改为代码事实“ACP stream + `_turn_end` + `__seq`”；把 `/steer` 的 skill 展开和 steering-mode 检查纳入 ai6 规则。
- **修正后纳入**：若 ai6 继续用 loopback TCP 与 `registry.json`，要明确写成有意偏离原版 Unix socket/`run.json` 扫描，而不是沿用本文档的旧实现描述。
- **只作背景**：200ms poll 的理由、30s send 超时、P1 agent 间协作验收场景（原版未写成可执行测试）。
- **丢弃**：`app.server.RegisterSlash` API、`cmd/ai/watch.go` 路径、`steerAgent` 重构建议、`--output json` 与 follow 中的 `__offset`。

## F. 需要用户拍板的问题

1. ai6 是否补齐 `/env`，使 slash catalog 与原版 22 个命令对齐？
2. `watch --follow` 是否要支持 `--since` 组合与原版 `__seq` 输出约定，还是保持 ai6 自己的事件协议？
3. 是否照搬原版 `/steer` 的 skill 展开与 `steering-mode` pending 检查？
4. 控制面传输是否保持 ai6 的 loopback TCP + `registry.json`/`status.json`，还是改回原版 Unix socket + 扫描 `run.json`？
5. ai6 是否保留自己的 `acp` 单进程入口，或者补一个与原版 `run` 等价的 detached 子进程启动流程？