# env-and-slash —— 斜杠命令与 `/env` 环境作用域（设计契约）

> **来源**：`docs/upstream/top/design-env-slash-command.md`（原版 ai @ `ae5b307`），核实见
> `docs/upstream/analysis/design-env-slash-command.md`、`docs/upstream/analysis/ai-agent-control.md`；
> 决定见 `docs/upstream/DECISIONS.md`（Q2 ACP 单协议、Q10 `/env`、Q14 `_turn_end` 统一 turn 边界）。
>
> 本文件是**契约**：只写可观察行为与不变量，不写实现（实现见 `docs/modules/*`）。
> 单协议 / Hub / `_turn_end` 的运行时语义见 `docs/design/architecture.md`；会话历史的磁盘格式见
> `docs/design/session-and-resume.md`。有意偏离集中在 §7，并同步登记 `tests/ORIGIN.md`。

---

## 1. 不变量（违反即为 bug）

| # | 不变量 | 原版锚点 |
|---|---|---|
| I1 | **斜杠拦截是 allow-list**：只有第一个 token 命中 registry 中已注册名字的文本才是命令；未注册的 `/...`、裸 `/`、空名字都落回普通 prompt 文本，交给 LLM，**不产生命令错误**。 | `pkg/protocol/acp.go:464-469,510-542`、`pkg/command/registry.go:103-115` |
| I2 | **命令同步分发，不产生 agent turn**：不注册 pendingPrompt、不跑内层工具回合、不发 `_turn_end`；原 `session/prompt` 请求被立即应答。 | `pkg/protocol/acp.go:545-575` |
| I3 | **命令文本与输出不进会话历史**，因此不会被回放进后续 LLM 请求；`events.jsonl` 镜像只写 `_turn_end` 对应的 `agent_end`。 | `subcommand/run/run.go:391-419`、`pkg/protocol/acp.go:545-575` |
| I4 | **`/env` 是 operator channel**：set/get/list/unset 四个 action 都在同步命令回复里完成，不新增 model-facing tool，handler 不触发 prompt / steer / follow-up。 | `pkg/app/rpc_env_handlers.go:16-71`、`pkg/app/rpc_setup.go:386-399` |
| I5 | **agent 进程环境永不改变**：没有 `os.Setenv`；有效视图 = 启动时继承的环境 + 覆盖表 − 删除表。 | `pkg/tools/envinject.go:10-13,60-62` |
| I6 | **作用域是「未来 bash 子进程」**：每次 bash 调用从有效视图重建 child env，`$NAME` 由 shell 展开，Go 侧不解析/替换 `$NAME`。 | `pkg/tools/envinject.go:60-95`、`pkg/tools/bash.go:267-268` |
| I7 | **secret 值不回显**：set/unset 只回 `set NAME` / `unset NAME`；get/list 的明文只出现在命令回复通道，不进历史。 | `pkg/app/rpc_env_handlers.go:41-43,65-67`、`pkg/protocol/acp.go:565-575` |
| I8 | **命令回复只回请求方**，且不进 replay entries / 广播给其他订阅者（Q10 收紧；原版 ACP 的 `agent_message_chunk` 走 session/update 通道）。 | `pkg/protocol/acp.go:571-575`、`docs/upstream/DECISIONS.md` Q10 |
| I9 | **无持久化**：覆盖/删除表只存活于进程内存，进程退出即消失；不写磁盘、不写 session。 | `pkg/tools/envinject.go:13-25` |
| I10 | **sudo 永不阻塞**：规范名只有 `SUDO_PASSWORD`；有密码 → `sudo -S -p ''` 且密码走 stdin pipe（不进命令行参数），无密码 → `sudo -n` 快速失败；不清 timestamp cache。 | `pkg/tools/bash.go:213-218,281-288`、`pkg/tools/sudo.go:35-82` |
| I11 | **非法名字 / 格式只报错不改状态**：变量名必须符合 shell 标识符形式；`set NAME ""` 被拒；未知子命令给 usage 错误。 | `pkg/app/rpc_env_handlers.go:32-39,45-49,60-71` |
| I12 | **菜单来自 registry**：`available_commands_update` 列出所有可见命令（隐藏命令除外）+ 每条已安装 skill 一条 `skill:<name>`；`/env` 因注册而自动出现。 | `pkg/protocol/acp.go:599-625`、`pkg/command/registry.go:82-97` |
| I13 | **并发安全**：覆盖/删除表用读写锁保护，slash 写与 bash 读可交错，不出现半更新视图。 | `pkg/tools/envinject.go:14,29-43,45-58` |

## 2. 命令面（allow-list，逐个列，以 `ae5b307` 代码为准）

以下 22 个名字是 registry 中的**公开**命令；名字不含 `/`。表中「行为」是 handler 的可观察效果，不是实现。

| 命令 | 行为 | 原版锚点 |
|---|---|---|
| `/set` | 配置 agent 设置（子键由 `/set` 分派） | `pkg/app/rpc_config_handlers.go:549` |
| `/model` | 列模型或设置当前模型 | `pkg/app/rpc_config_handlers.go:557` |
| `/thinking` | 设置 thinking level | `pkg/app/rpc_config_handlers.go:561` |
| `/trace-events` | 配置 trace 事件 | `pkg/app/rpc_config_handlers.go:569` |
| `/toggle` | 切换显示项（thinking / prefix / tools） | `pkg/app/rpc_config_handlers.go:577` |
| `/show` | 显示设置或 pipeline 信息 | `pkg/app/rpc_config_handlers.go:581` |
| `/context` | 显示状态、会话统计与可用模型 | `pkg/app/rpc_config_handlers.go:585` |
| `/env` | set/get/list/unset bash 子环境（§4） | `pkg/app/rpc_env_handlers.go:16` |
| `/help` | 列出可用斜杠命令 | `pkg/app/rpc_help_handlers.go:88` |
| `/skills` | 列出已加载 skills | `pkg/app/rpc_help_handlers.go:95` |
| `/quit` | 退出应用 | `pkg/app/rpc_help_handlers.go:102` |
| `/steer` | busy 时注入中途指导 | `pkg/app/rpc_help_handlers.go:110` |
| `/abort` | 中止当前执行 | `pkg/app/rpc_help_handlers.go:115` |
| `/follow-up` | busy 时追加 follow-up | `pkg/app/rpc_help_handlers.go:120` |
| `/messages` | 当前会话的消息摘要（index→entryId 解析依赖它） | `pkg/app/rpc_message_handlers.go:158` |
| `/compact` | 压缩历史（三态语义见 `docs/design/context-management.md`） | `pkg/app/rpc_message_handlers.go:162` |
| `/export_html` | 导出当前会话为 HTML | `pkg/app/rpc_message_handlers.go:166` |
| `/new` | 新建并切换会话 | `pkg/app/rpc_session_handlers.go:441` |
| `/session` | 当前 agent 状态（model / session / streaming） | `pkg/app/rpc_session_handlers.go:445` |
| `/rewind` | 在指定分支上重新生成（ai6 显式不支持，见 §6） | `pkg/app/rpc_session_handlers.go:449` |
| `/fork` | 从指定 entry 分叉（ai6 显式不支持，见 §6） | `pkg/app/rpc_session_handlers.go:453` |
| `/resume` | 列出会话或按 ID/名字恢复（**必须完整支持**，见 session-and-resume） | `pkg/app/rpc_session_handlers.go:457` |

另有 9 个**隐藏**命令可调用但不进菜单：`set_model`、`get_session_stats`、`set_auto_compaction`、
`set_thinking_level`、`set_trace_events`、`get_trace_events`、`get_last_assistant_text`、
`get_fork_messages`、`get_tree`（`pkg/command/registry.go:64-71`、各 `*Handlers.go` 的 `RegisterHidden` 调用）。

**不在 allow-list 的名字**：`/clear` 与 `/role` 在原版代码中都没有注册（全仓 `Register` 调用无二者），
`/clear` 不是「清空历史」命令，`/role` 不是「切角色」命令；它们按 I1 落回普通 prompt 文本。
`/skill:<name>` 也不是 registry 命令，显式排除拦截后走 prompt 路径的技能展开
（`pkg/protocol/acp.go:532-534`、`pkg/protocol/acp.go:499-504`）。

### 2.1 菜单通告与帮助

`available_commands_update` 是 `session/update` 通知，紧跟 `session/new` 发出，允许稍后重发刷新。
每条菜单项只有两个字段：`name`（不带 `/`；skills 用 `skill:<name>`）与 `description`；
隐藏命令不进菜单但仍可调用（`pkg/protocol/acp.go:599-625`、`pkg/command/registry.go:82-97`）。
`/help` 的展示文本来自同一 registry（`pkg/app/rpc_help_handlers.go:88`）；`/env` 的描述原文是
"Set or inspect environment variables injected into bash"（`pkg/app/rpc_env_handlers.go:16`）。
菜单是**发现机制**而非拦截白名单：未注册名字按 I1 仍当普通文本处理，前端不应因不在菜单里而阻止发送。

## 3. 解析时机与 `session/prompt` 关系

斜杠命令**不是独立 ACP 方法**：它装在 `session/prompt` 的 `text` 里，在 ACP dispatch 入口解析。

1. 读 `session/prompt` 的 prompt blocks → 得到一条 `message`；空消息报 `-32600`（`pkg/protocol/acp.go:458-462`）。
2. `TrimSpace` 后若以 `/` 开头，按第一个空格/制表符切成 `name` + `args`；否则（兼容宿主注入的 context block）
   **只看最后一行**，末行以 `/` 开头才尝试匹配（`pkg/protocol/acp.go:515-531`）。
3. `/skill:*`、解析失败、未注册名字 → 不拦截；按普通 prompt 处理并回显为 `user_message_chunk`，
   此时文本**进入** LLM 上下文（`pkg/protocol/acp.go:481-503`）。
4. 命中注册名 → 同步执行 handler 并立即回 `session/prompt`，**不注册 pendingPrompt**，无 `_turn_end`、
   无工具事件、无 WAL（I2/I3）。`/compact` 是唯一在 handler 之前额外回显命令文本 `user_message_chunk` 的例外
   （`pkg/protocol/acp.go:470-478`）；其余命令不回显命令文本。
5. 成功回复形状（`pkg/protocol/acp.go:565-575`）：

```json
{"jsonrpc":"2.0","id":<原请求 id>,
 "result":{"stopReason":"end_turn","_meta":{"commandResult":<handler 返回值>}}}
```

   handler 有可见文本时，先发一条 `session/update` 的 `agent_message_chunk`；返回空串则不发文本 chunk
   但仍带 `_meta.commandResult`（如 `/env get` 未命中，§4.1）。
6. 失败路径：先发一条 `agent_message_chunk` 文本 `/<name> failed: <err>`，再回 JSON-RPC error
   （`acpErrInvalidParams`）；客户端据此即时显示并退出非零，而不是等 turn 结束
   （`pkg/protocol/acp.go:553-563`）。命令回复**不进 replay entries、不广播**（I8）。

命令回复默认**不进 LLM 上下文**：无 agent turn、不写 `RecentMessages`（I3）。唯一进入模型上下文的
情形是 I1 的「未识别命令落回纯文本」——这是刻意保留的语义（Go 注释也可能以 `/` 开头）。

### 3.1 帧序列（契约形状，非实现）

成功（`/env set K v`）：

```jsonc
// 1) session/update（命令文本本身不回显，见 I3）
{"jsonrpc":"2.0","method":"session/update","params":{
  "sessionId":"...","update":{"sessionUpdate":"agent_message_chunk",
    "content":{"type":"text","text":"set K"}}}}
// 2) session/prompt 的响应
{"jsonrpc":"2.0","id":7,"result":{"stopReason":"end_turn",
  "_meta":{"commandResult":"set K"}}}
```

失败（`/env set K ""`）：

```jsonc
{"jsonrpc":"2.0","method":"session/update","params":{
  "sessionId":"...","update":{"sessionUpdate":"agent_message_chunk",
    "content":{"type":"text","text":"/env failed: usage: /env set NAME value"}}}}
{"jsonrpc":"2.0","id":8,"error":{"code":-32602,"message":"usage: /env set NAME value"}}
```

未注册文本（`/foo`）走普通 turn：`user_message_chunk` 回显 + agent turn，该 turn 正常产生 `_turn_end`。
空 `session/prompt` 在解析前就被拒（`-32600`），不产生上述帧序列（`pkg/protocol/acp.go:458-462`）。
`stopReason` 固定 `end_turn`；命令不产生 `cancelled` / `refusal` / 工具事件帧（`pkg/protocol/acp.go:565-575`）。

### 3.2 与其他契约的边界

- turn / `_turn_end` 与 Hub 广播语义见 `docs/design/architecture.md`；本契约只规定命令不触发 turn。
- 命令文本不落盘；WAL / 快照格式见 `docs/design/session-and-resume.md`。
- `/compact` 的三态与 canary 见 `docs/design/context-management.md`；本契约只规定它多一次命令文本回显。

## 4. `/env` 契约

### 4.1 命令面与输出形状

解析规则：按第一个空格切成 action 与 rest；`set` 在 rest 里再按第一个空格切 name/value，
value 可含空格但不可为空；`get`/`unset` 对 rest 做 TrimSpace（`pkg/app/rpc_env_handlers.go:28-71`）。

| 输入 | 回复文本 | 错误 / 边界 | 原版锚点 |
|---|---|---|---|
| `/env set NAME value…` | `set NAME`（不回显 value） | 空 value / 非法名字 → usage / invalid name，不改表 | `pkg/app/rpc_env_handlers.go:31-43` |
| `/env get NAME` | bash 将看到的明文值 | 未命中 → 空串且 `error=nil`（无文本 chunk） | `pkg/app/rpc_env_handlers.go:45-58` |
| `/env list` | 有效 bash 子环境逐行 `NAME=value`，按名字排序，含启动继承变量 | 被 unset 的名字**不出现**（它不是「降级回继承值」） | `pkg/app/rpc_env_handlers.go:57-58`、`pkg/tools/envinject.go:60-95` |
| `/env unset NAME` | `unset NAME` | 连启动时继承的同名变量也隐藏；非法名字 → usage | `pkg/app/rpc_env_handlers.go:60-67`、`pkg/tools/envinject.go:36-43` |
| `/env <未知>` | — | `usage: /env set NAME value \| get NAME \| list \| unset NAME` | `pkg/app/rpc_env_handlers.go:8,69-71` |

`set` 会清掉同名旧 deletion，`unset` 会删掉同名旧 override；两种状态不会同时残留
（`pkg/tools/envinject.go:27-43`）。`list` 忽略多余参数；名字合法性采用 shell 标识符形式
`[A-Za-z_][A-Za-z0-9_]*`（`pkg/app/rpc_env_handlers.go:77-88`）。

### 4.2 作用域：进程 / turn / bash 子会话

- **进程环境**：只读来源，从不写入。启动环境是有效视图的底；`get`/`list` 报告的是 bash 将看到的视图，
  不是 agent 进程的 `os.Getenv`（`pkg/tools/envinject.go:10-13,60-62`）。
- **turn**：无 turn 作用域。表在进程内跨 turn 持续有效；一次 set 对**下一次** bash 调用立即生效，
  但对已经启动的 bash 子进程无效；进程退出后全部丢失（`pkg/tools/envinject.go:13-25`）。
- **bash 子会话**：每次 bash 调用重建 child env（`cmd.Env = t.env.Environ()`），无跨命令 shell 状态；
  `unset` 只影响 bash 与其他读取该视图的工具，非 bash 子进程与父 shell 不受影响
  （`pkg/tools/bash.go:267-268`、`pkg/tools/envinject.go:36-43`）。
- **模型侧约定**：agent 在 bash 里写 `$NAME`，不把值放进 tool 参数；这是 prompt 级约定而非强制机制
  （`docs/upstream/top/design-env-slash-command.md:5`、`pkg/tools/bash.go:267-268`）。

### 4.3 secret 与历史

set/unset 不放值；get/list 的明文只作为命令回复给请求方（I7/I8）。任何路径都不得把命令文本、
handler 输出、值写进 WAL、`events.jsonl`、replay entries 或 history 归档
（`subcommand/run/run.go:398-400`、`docs/upstream/DECISIONS.md` Q10）。
**已接受风险**：若 agent 被诱导执行 `echo $NAME`，shell 展开后的值可能进入工具输出并回流到模型；
本契约不做输出脱敏、egress 控制或 `SecretRef`（`docs/upstream/top/design-env-slash-command.md:8`）。
原版日志只记变量**名字**不记值（`pkg/app/rpc_env_handlers.go:42,54,66`）；ai6 必须保持这一点。

### 4.4 sudo 路径

`SUDO_PASSWORD` 每次从有效视图读取，运行时 set/unset 对下一条 sudo 立即生效
（`pkg/tools/bash.go:213-218`）。有密码时把 `sudo` 改写成 `sudo -S -p ''`，密码按调用次数重复写入 stdin，
不进入命令参数（`pkg/tools/sudo.go:61-70`、`pkg/tools/bash.go:281-288`）；无密码时改写为 `sudo -n`，
靠 NOPASSWD 规则或仍有效的 timestamp cache 成功，否则快速失败，绝不挂在非交互 stdin
（`pkg/tools/sudo.go:73-82`）。不使用 `SUDOPASSWD` 等别名，不清已有 cache。

### 4.5 有效视图的合成规则（契约层）

同一名字的状态机：

| 启动时进程环境 | 运行时 override | 运行时 deletion | bash child 可见 |
|---|---|---|---|
| 有 | 无 | 无 | 继承值 |
| 有/无 | 有 | 无 | override 值 |
| 有 | 无 | 有 | 不可见（不是继承值） |
| 无 | 无 | 有 | 不可见 |

原版没有 `os.Setenv`，也没有把 deletion 表示成 `NAME=<unset>` 的显示层
（`pkg/tools/envinject.go:10-13,27-43,60-95`）；ai6 沿用这一有效视图语义。

### 4.6 原版非目标 / 仅属计划的内容（不得写成契约）

分析报告或上游设想里出现、但 `ae5b307` 代码中不存在的能力：通用 secret 管理抽象
（`SecretRef` / redaction / credential helper）、按工具分别注入 env、加密持久化 env store、
跨进程共享注入值、`/env export` 或写 shell profile 的变体。原版把 `echo $NAME` 的泄露风险
明确留给操作者（`docs/upstream/top/design-env-slash-command.md:8`）；ai6 不把它升级成
「必须脱敏」的承诺。

## 5. 可观察行为（验收向量来源）

| # | 可观察行为 | 观察方式 |
|---|---|---|
| O1 | 22 个公开命令都在 `available_commands_update` 菜单里；`/clear`、`/role` 不在 | ACP 客户端抓菜单帧断言 |
| O2 | 发 `/not-a-command` 原样进入 LLM 请求（caption 为 `user_message_chunk`），没有命令 result | fake LLM 记录请求体 + 帧断言 |
| O3 | 发 `/env set K hello world` 后，下一 bash 调用里 `$K` 展开为 `hello world`，而 agent 进程环境无 `K` | fake 进程记录 child env |
| O4 | `/env get K` 明文只出现在请求方 result；`/env list` 按名字排序且含启动继承变量，被 unset 名字缺席 | 双连接 Hub 场景 + result 断言 |
| O5 | `/env get MISSING` 不报错：无文本 chunk，result 的 `_meta.commandResult` 为空串 | 原始帧断言 |
| O6 | `/env set K ""`、非法名字、`/env bogus` 都返回 usage/invalid 且不改变 bash 视图 | 命令错误帧 + 后续 `$K` 断言 |
| O7 | `/env set K v` 再 `/env unset K`：即便启动时环境里有 `K`，后续 bash 也看不到它；进程环境不变 | fake 进程记录 child env |
| O8 | 命令文本与输出不在 `messages.jsonl`、`events.jsonl`、订阅 replay entries 中 | 读文件 + 订阅回放断言 |
| O9 | 命令 turn 无 `_turn_end`、无工具事件，只有一条 `agent_message_chunk` + 一条 result | ACP 帧顺序断言 |
| O10 | `/compact` 额外先回显命令文本 `user_message_chunk`，其他命令不回显 | 两命令帧对比 |
| O11 | 命令失败同时有可见文本和 JSON-RPC error，客户端不必等 turn 边界 | 错误帧断言 |
| O12 | 设置 `SUDO_PASSWORD` 后下一次 `sudo` 走 `sudo -S -p ''` 且密码只在 stdin；未设置时为 `sudo -n` | fake 进程记录 argv/stdin |
| O13 | 进程重启后 `/env list` 不保留上一次运行注入的值（启动环境仍在） | 重启 + `/env list` |
| O14 | 并发 `/env set` 与 bash 调用下，child env 不出现半更新值 | 并发 fake 场景 |
| O15 | 菜单项只有 `name` / `description`，隐藏命令不在菜单；`/help` 展示与菜单一致 | 抓菜单帧 + `/help` 输出对比 |
| O16 | 空 `session/prompt` 回 `-32600`，没有任何命令文本 / result 帧 | 空文本请求断言 |
| O17 | 命令失败时没有 `stopReason`，error 里含 usage 文本，且文本帧带 `/env failed:` | 失败帧断言 |
| O18 | `/env set SECRET_TOKEN v` 的日志只含 `SECRET_TOKEN`，不含 `v` | 捕获 slog 输出断言 |
| O19 | `/env list extra` 与 `/env list` 输出相同 | 两次命令回复对比 |

## 6. 有意偏离（同步 `tests/ORIGIN.md`）

| # | 偏离 | 理由 |
|---|---|---|
| A1 | **命令回复只回请求连接、不入 replay、不广播**（原版经 `session/update` 通知通道，Hub 下可能送达其他 peer）；这是 Q10 的收紧。 | secret 明文不得旁落到别的订阅者；用户已拍板。 |
| A2 | **不实现 `fork` / `rewind` 的语义**，但两命令仍在 allow-list 里（`/fork` 返回明确 unsupported）。 | 用户决定：实际几乎不用；保留名字避免前端菜单断裂（architecture A1）。 |
| A3 | **不实现被原版列为非目标的能力**：`SecretRef`、redaction hooks、credential helper、MCP 按工具注入、持久化加密 env store、输出脱敏。 | 单用户本地场景；`echo $NAME` 风险是原版明确接受的风险。 |
| A4 | **不把命令回复写进 replay entries**：原版本来不写，ai6 现状写；这是修复既有偏差而非新偏离（见 §7 缺口表）。 | 与 I3/I8 对齐；若保留会把 secret 落历史。 |

## 7. 当前实现缺口（2026-11-27）

| 缺口 | 现状锚点 |
|---|---|
| slash catalog 无 `/env` | `modules/commands.ta:65-87` |
| 无 injection table；`ExecCtx` 无 env 字段 | `modules/tools/types.ta:20-24` |
| bash 不传自定义 env（`ProcCall` 只有 argv/stdin/cwd/timeout） | `modules/tools/exec.ta:188-193` |
| 命令回复被 `command_events` 写进订阅回放 entries 并广播 | `modules/ctl/server.ta:120-125,191-195,204` |
| ctl 命令回复 shape 是 `{"queued":true}` / `command_failed`，不是 `stopReason:end_turn` + `_meta.commandResult` | `modules/ctl/server.ta:112-125,191-201` |
| ACP `slash_messages` 成功帧无 `_meta.commandResult`；无 `/compact` 命令文本回显 | `modules/acp/protocol.ta:651-662`、`modules/acp/server.ta:245-248` |
| 无 `SUDO_PASSWORD` 读取、无 sudo rewrite、无 `sudo -n` | 未实现（`modules/` 与 `src/` 无匹配） |
| ctl 路径用私有 JSONL 而非 ACP（单协议收敛后此路径应退场） | `src/transport.ta:1-3`、`docs/design/architecture.md` §8 A2 |
| 未注册命令在 ctl 路径只按首字符 `/` 判 slash（无 allow-list 校验后回退到 prompt 的等价语义待核） | `modules/ctl/server.ta:128-131,183-185` |

> 缺口只记事实，修复顺序与拆分由实现轮次任务书决定；本表不声称与已实现等价。