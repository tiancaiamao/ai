# architecture.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- D1 `ai` 是 ACP-first 架构，ACP 是唯一 public protocol，带 stdio / Unix socket transport（`architecture.md:5,187-197,306-311`）。
- D2 CLI 用子命令 `acp/run/serve/ls/watch/send/kill/history`，而非 `--mode`（`architecture.md:199-209`）。
- D3 分层为 `pkg/app`（lifecycle、agent/session setup、persistence）→ `pkg/protocol`（ACP + event 翻译）→ `pkg/transport`（framing、stdio、Unix、dialing）（`architecture.md:37-42,127-132`）。
- D4 `ai acp` 走 stdio；`ai serve` 是同 server 的 Unix socket；`ai run/watch/send` 是该 socket 的本地 ACP client（`architecture.md:23-25,130-132`）。
- D5 Agent Core = `Agent`（lifecycle/event/stream/config）+ `Loop`（turn/tool routing/retry/telemetry）+ Executor Pool（并发、timeout guard）+ Context Management（`pkg/compact`）（`architecture.md:48-72`）。
- D6 典型 turn：`session/prompt` → `Agent.Prompt` → append user → `RunLoop`；每轮工具后从「构建 system prompt / prefix」重复；turn 后 auto-compact、session append、snapshot（`architecture.md:135-152`）。
- D7 compaction：soft/hard 之间按 interval 问 LLM，error fallback 压缩；到 hard limit 直接压缩；summary 写 `compactions/` 与 `messages.jsonl`（`architecture.md:154-166`）。
- D8 session 持久化：`messages.jsonl` append-only，含 `session/message/truncate/compact` entry；恢复时读 JSONL、从 `meta.json` 恢复 CWD、重建内存状态（`architecture.md:170-183`）。
- D9 agent 编排：skills 定义 `ai serve/send/watch` spawn/kill 子 agent，经 ACP 控制，bridge-per-agent，`.ag/` CWD-scoped，后端可插拔（`architecture.md:106-120`）。
- D10 package structure 包含 `pkg/rpc`（ACP server/client）与 `pkg/run`（`architecture.md:288,101`）。
- D11 安全：tool output truncation、execution timeout、resource limits、session 按 git root 隔离、path protection、API key env/file（`architecture.md:258-266`）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 准确 | `pkg/protocol/acp.go:169,231-252`; `pkg/transport/transport.go:5-10`; `pkg/transport/stdio.go:25`; `pkg/transport/unixsocket.go:26` | ACP dispatch 集中；`cmd/ai/main.go:26-49` 无 `rpc` 子命令，未找到 `pkg/rpc` 目录。 |
| D2 | 准确 | `cmd/ai/main.go:26-49` | 8 个子命令逐字对应，另多 `models` / `login-codex`；无 `--mode`。 |
| D3 | 准确 | `pkg/app/protocol.go:26-45`; `pkg/protocol/runtime.go:19-40`; `pkg/transport/transport.go:5-10` | 一次 `RunACP` 建一个 `App` 与一个 `Agent`；protocol 仅依赖 `Conn`/`Runtime`。 |
| D4 | 部分准确 | `subcommand/acp/acp.go:33-42`; `subcommand/run/run.go:281-319,471-490`; `subcommand/send/send.go:71-84`; `subcommand/run/watch_model.go:465-482` | `acp/run/send/watch` 主路径成立；但 `watch --since` 直接读 `events.jsonl`（`subcommand/run/watch_model.go:458-462,505-506`），不是 ACP。 |
| D5 | 部分准确 | `pkg/agent/agent.go:177-194`; `pkg/agent/loop.go:203-228`; `pkg/agent/executor.go:30-53`; `pkg/agent/tool_guard.go:77-93` | Agent/Loop/guard 与并发成立；Executor 只有 queue timeout，注释明确「tool 自己负责 timeout」，不是每工具 timeout guard。 |
| D6 | 部分准确 | `pkg/agent/loop.go:155-183,209-228`; `pkg/app/rpc_helpers.go:99-140`; `pkg/session/session.go:362-376` | prompt/事件流/session append 成立；system prompt 与 prefix 在 `createBaseContext` 建一次，工具后不重建；compaction 在每次 LLM 前也检查，不只 turn 结束。 |
| D7 | 准确 | `pkg/compact/compact.go:638-710`; `pkg/session/session.go:202-229` | hard limit、interval ask、ask 失败 fallback、snapshot + compact entry 均实现。 |
| D8 | 部分准确 | `pkg/session/entries.go:19-25`; `pkg/session/session.go:202-229,362-376`; `pkg/app/rpc_helpers.go:99-112` | append-only、compact snapshot、CWD 恢复成立；entry type 实际是 `session/message/compaction/branch_summary/session_info`，未找到 `truncate` entry type。 |
| D9 | 部分准确 | `skills/pge/SKILL.md:99,110,246-247`; `subcommand/run/run.go:281-319`; `pkg/tools/bash.go:199-200` | skill 确实通过 `ai serve/send/watch` 编排；未找到通用 pluggable backend registry，`.ag/` 存储仅文档声明，未找到实现证据。 |
| D10 | 与代码冲突 | `pkg/protocol/acp.go:169`; `subcommand/run/run.go:281-319` | 实际是 `pkg/protocol` + `subcommand/run`；未找到 `pkg/rpc`、`pkg/run`、`ai rpc` 实现。 |
| D11 | 部分准确 | `pkg/agent/tool_output.go:54-122`; `pkg/agent/tool_guard.go:77-93`; `pkg/config/auth.go:48-60`; `pkg/tools/workspace.go:120-127` | truncation、limits、env/file key 成立；`ResolvePath` 对绝对路径直接返回，不是「所有路径限制在 workspace 内」；per-tool timeout 由工具自己实现，见 D5。 |

## C. 代码里有、文档没写的重要行为

- C1 `ai acp` 并非裸 stdio server：它同时注册 run meta、events 镜像与 Unix control socket，故可被 `ai ls/send/watch` 看见。`subcommand/acp/acp.go:5-8`；`subcommand/run/run.go:113-130`。迁移时不能把 `acp` 简化成纯管道入口。
- C2 `serve` per process 只有一个 `App` 与一个长寿命 `Agent`；多 client 经 `Hub` 接到同一 ACP server，turn 结束进程不退出。`pkg/app/protocol.go:26-45`；`pkg/transport/hub.go:61-72`；`subcommand/run/run.go:383-390`。
- C3 `session/load` 真正换入 agent context：先恢复 CWD，再重建 system prompt/prefix、把历史灌进 `RecentMessages`，再按新 session 目录重建 compactor。`pkg/app/rpc_session_handlers.go:25-49`；`pkg/app/rpc_helpers.go:99-140`。只回放 UI 会丢 resume 语义。
- C4 `Hub` 对 `session/load` 的 replay updates 只缓冲/发给请求连接，其他 notification 广播，response 按 id 回原连接。`pkg/transport/hub.go:126-180`。多 client 行为依赖它。
- C5 模型 catalog 不靠 `config_option_update`，而在 `session/new`、`session/load`、`session/set_config_option` 的 result 中以 `configOptions` / `config_options` / `_meta.config_options` 三种拼写返回。`pkg/protocol/acp_config.go:59-65`；`pkg/protocol/acp.go:291-300,345-347`。
- C6 `session/load` 在 prompt 在途时返回 `-32600`，避免与运行中的 loop 交错。`pkg/protocol/acp.go:325-333`。
- C7 `_turn_end` 先于 `session/prompt` response 发出，是 `send --wait`、`watch --follow`、`ai ls` idle 的共同边界。`pkg/protocol/acp.go:772-788`；`subcommand/send/send.go:91-130`；`subcommand/run/run.go:383-390`。
- C8 `ai kill` 优雅路径先发 ACP `Cancel`，再发 SIGTERM，未退出才 SIGKILL。`subcommand/kill/kill.go:42-65`。ABI 不是「只靠 ACP cancel」。
- C9 ACPClient 有不上线的内部事件标记 `_session_load_end` / `_request_error`，本地 client 依赖它们区分回放结束与请求失败。`pkg/protocol/acp_client.go:44-46,182,431`。
- C10 除 pre-LLM 检查外，context-limit 错误触发 compaction recovery 后直接 continue。`pkg/agent/loop.go:209-228`。
- C11 原版还有 turn 后 idle compaction：按 provider cache TTL−5s 调度，epoch 防新 prompt 竞态。`pkg/compact/idle.go:8-45`；`pkg/app/idle_compact.go:29-83`。architecture.md 未写。
- C12 session 支持真 fork：entry 有 `parentId`，`SessionManager.ForkSessionFrom` 从历史分支建新 session。`pkg/session/types.go:13-22`；`pkg/session/manager.go:124-162`。
- C13 `session/new` 接受但忽略客户端 `cwd`：workspace 在进程启动时绑定。`pkg/protocol/acp.go:272-289`。
- C14 `session/set_config_option` 还有 `session/set_config_options` / `session/set_model` / `config/set_option` 三个 alias。`pkg/protocol/acp.go:243-248`。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1 | 唯一 public protocol 为 ACP，stdio + Unix（`pkg/protocol/acp.go:231-252`; `pkg/transport/unixsocket.go:26`） | ACP 仅 stdio（`src/acp_io.ta:1-4`; `docs/modules/10-acp.md:9`）；serve/watch/send/kill 走 TCP loopback JSONL ctl（`src/transport.ta:1-3`; `modules/ctl/protocol.ta:1-2`） | 行为不同 |
| D2 | 8 个子命令 + `models`/`login-codex`（`cmd/ai/main.go:26-49`） | 只路由 `serve/watch/send/kill/ls/acp`（`src/main.ta:61-88`） | 行为不同 |
| D3 | app/protocol/transport 三层（`pkg/app/protocol.go:26-45`; `pkg/protocol/runtime.go:19-40`） | `modules/acp/server.ta:1-4,16-24` 只依赖窄 `Conn`/`Runtime`；`src/transport.ta:1-3` 隔离 tcp | 一致 |
| D4 | `run/watch/send` 是 Unix-socket ACP client（`subcommand/run/run.go:471-490`; `subcommand/send/send.go:71-84`） | ACP 无 Unix socket；ctl 自有的 `prompt/cancel/subscribe/shutdown`（`modules/ctl/server.ta:182-239`） | 行为不同 |
| D5 | 进程级 `Agent` + Loop + queue + cancel（`pkg/agent/agent.go:177-194,526-536`） | serve 用 wrapper actor，每 turn `agent_loop.run_turn` 新建 actor（`src/deps.ta:733-755`; `modules/agent/loop.ta:959-963`）；ACP `start_turn` 亦如此（`src/main.ta:718-722`） | 行为不同 |
| D6 | base context 建一次、工具后复用；compaction 可在 LLM 前触发（`pkg/agent/loop.go:155-183,209-228`） | deps 装配时构造 compact/estimate（`src/deps.ta:1654-1669`）；ai6 自己的 compaction 规则见 `docs/modules/05-context.md:60-77`、`modules/context/compact.ta:218-238` | 行为不同 |
| D7 | LLMDecide + hard limit + fallback + snapshot（`pkg/compact/compact.go:638-710`; `pkg/session/session.go:202-229`） | 同语义含 idle compaction（`docs/modules/05-context.md:60-77`；原版 idle 见 `pkg/compact/idle.go:8-45`） | 一致 |
| D8 | append-only entry tree + fork + CWD 恢复（`pkg/session/entries.go:19-25`; `pkg/app/rpc_helpers.go:99-112`） | WAL 类型仅 `msg/compact/meta`（`modules/session/types.ta:8`; `modules/session/wal.ta:54-56,107-112`）；fork 返回 unsupported（`src/deps.ta:1504`） | 行为不同 |
| D9 | skills 经 ACP 控制 detached subagent（`skills/pge/SKILL.md:99,110`; `subcommand/run/run.go:281-319`） | ctl JSONL + PID（`docs/modules/07-ctl-subagent.md:5,7`; `modules/ctl/kill.ta:1-2`） | 行为不同 |
| D10 | `pkg/protocol` + `subcommand/run`，无 `pkg/rpc/pkg/run`（`pkg/protocol/acp.go:169`; `subcommand/run/run.go:281-319`） | TinyActor 模块：`modules/acp`、`modules/ctl`、`src/main.ta`（`src/main.ta:61-88`） | 一致 |
| D11 | truncation/limits/path/key 机制（`pkg/agent/tool_output.go:54-122`; `pkg/config/auth.go:48-60`） | 类似 queue/exec timeout 与绝对路径处理（`modules/tools/concurrency.ta:81-101`; `modules/tools/exec.ta:115-190`; `modules/tools/fs.ta:66-67`）；git-root session 隔离未确认 | 行为不同 |

## E. 建议

- **纳入设计**：D1/D3/D7 — ACP 作为 protocol、窄 `Conn`/`Runtime`、`App` 生命周期与 LLMDecide compaction 是有代码向量的事实标准。
- **修正后纳入**：D4 — 把 `watch --since` 的 events.jsonl 旁路写进「ACP 前端例外」，不要写「所有 CLI 都走 ACP」。
- **修正后纳入**：D6 — 典型 turn 改为「base context 建一次；工具后复用；compaction 可发生于 LLM 前」。
- **修正后纳入**：D8 — session entry 写真实的 `session/message/compaction/branch_summary/session_info` 与 `parentId`，删掉不存在的 `truncate` entry。
- **纳入设计**：C1/C3/C7 — `ai acp` 注册 run、`session/load` 水合 agent、`_turn_end` 作为 turn 边界，都是迁移最容易漏的语义。
- **只作背景**：D9 的 `.ag/` / pluggable backend 与 performance 表；未找到实现证据，不能当契约。
- **丢弃**：D10 的 `pkg/rpc`/`pkg/run` 目录结构与 D5 中「ExecutorPool 自带 per-tool timeout」的描述。

## F. 需要用户拍板的问题

1. ai6 是否保留 ctl TCP JSONL 作为 `serve/watch/send/kill` 的第二前端，还是要求全部改成 ACP over socket？
2. ai6 的 `session/load` 是否要实现原版式的 agent context / compactor 水合，还是只做 WAL 回放？
3. ai6 是否要把每 turn 新建的 agent actor 改成进程级长寿命 actor（原版 `Agent` 语义）？
4. `models` / `history` / `login-codex` 是否要补进 ai6，以对齐「一条命令一个入口」？
5. fork / rewind（原版有 `parentId` 与 `ForkSessionFrom`）是否进入 ai6 的 P0？