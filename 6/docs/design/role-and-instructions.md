# role-and-instructions —— role 装配、AGENTS.md 与 `Deps` 注入边界（设计契约）

> **来源**：`docs/upstream/top/role-design.md`、`docs/upstream/top/adr/004-agents-instruction-loading.md`、
> `docs/upstream/top/simplification-notes.md`（原版 ai @ `ae5b307`）；核实见
> `docs/upstream/analysis/role-design.md`、`docs/upstream/analysis/adr-004-agents-instruction-loading.md`、
> `docs/upstream/analysis/simplification-notes.md`；决定见 `docs/upstream/DECISIONS.md`（Q7 前缀冻结与顺序、
> Q9 role 装配 / hooks 不做、附加硬约束 #3 前缀缓存友好性）。
>
> 本文件是**契约**：只写可观察行为与不变量，不写实现（实现见 `docs/modules/*`）。
> skills 的发现 / topN / 渐进披露见 `docs/design/prompt-injection.md`；运行时分层、`Conn`、A5「不做 hooks」
> 见 `docs/design/architecture.md`；会话存储与 `/resume` 水合见 `docs/design/session-and-resume.md`。
> 有意偏离集中在 §7，并同步登记 `tests/ORIGIN.md`。

---

## 1. 不变量（违反即为 bug）

| # | 不变量 | 原版锚点 |
|---|---|---|
| I1 | **role 是配置目录**：`$HOME/.ai/roles/<name>/agent.yaml`，不读代码、不改二进制；目录不存在是硬错误 `role not found`，绝不回退默认 role。 | `pkg/app/rpc_setup.go:127-139`、`subcommand/run/run.go:245-250` |
| I2 | **无 role 时是内嵌默认 coder**：不建 role 配置、session `meta.role` 留空、skill-stats 用全局文件。 | `pkg/prompt/builder.go:14`、`pkg/app/rpc_setup.go:214-215`、`pkg/session/manager.go:27-29` |
| I3 | **system prompt 三层优先级**：`--system-prompt` > role 的 `agent.yaml` > 内嵌 prompt；role 文件读取失败只告警并回退，不是启动失败。 | `pkg/app/rpc_helpers.go:13-35` |
| I4 | **配置来源唯一**：`--agent-config` 与 `--role` 同时出现时前者完全接管，role 目录不会被读取。 | `pkg/app/rpc_setup.go:117-139` |
| I5 | **model 覆盖优先级**：`--model` > role `agent.yaml.model` > 全局 config；`thinking_level` 由 role 覆盖全局，合法值仅 `off/minimal/low/medium/high/xhigh`。 | `pkg/app/rpc_setup.go:141-157`、`pkg/agentconfig/config.go:35-39,80-86` |
| I6 | **role 恢复与不一致只发生在启动**：带 `--session` 且未显式给 `--role` 时按 `meta.role` 恢复；显式 role 与 meta 不同只写 warning；`/resume` **不重新加载** role。 | `pkg/app/rpc_setup.go:97-115,173-178`、`pkg/app/rpc_session_handlers.go:129-188` |
| I7 | **tools 白名单在 skills 注册之后应用**，因此 `find_skill` 这类由 skill 加载器注册的工具也能被 role 列入白名单。 | `pkg/app/rpc_setup.go:448-457`、`pkg/app/rpc_handlers.go:20-26` |
| I8 | **skill-stats 路径随 role 切换**：有 role 时用 role 目录里的 `skill-stats.json`，缺失时自动创建空文件；无 role 时用全局文件。 | `pkg/app/rpc_setup.go:202-218` |
| I9 | **prefix 按 `sessionID + "\0" + cwd` 冻结**：同一 key 只构建一次；重建会推进 skills 轮换并丢掉 provider prefix cache。 | `pkg/app/rpc_helpers.go:37-57` |
| I10 | **prefix 顺序固定 skills → instructions**，两块以 `\n\n` 拼成**一条 user 消息**，插在第一条用户消息之前；空块省略，两块皆空则无前缀。 | `pkg/app/rpc_helpers.go:59-81`、`pkg/agent/llm_stream.go:65-83` |
| I11 | **AGENTS.md 只查两处**：`<cwd>/.ai/AGENTS.md` 优先，其次 `<cwd>/AGENTS.md`；**不向上递归**；首个可读文件即命中（即使为空，也会遮蔽根目录文件）。 | `pkg/prompt/builder.go:182-205` |
| I12 | **AGENTS.md 逐字包裹**为 `<agent:instructions>\n<内容>\n</agent:instructions>`；空内容整体省略；**不截断、不加路径头、不做转义**。 | `pkg/prompt/builder.go:207-220`、`pkg/prompt/builder_test.go:241-297` |
| I13 | **prefix 不持久化**：每次 LLM 调用重新注入，不写 `RecentMessages`；`runtime_state` 走另一条路，在 turn boundary 冻结成持久化消息。 | `pkg/agent/llm_stream.go:65-76` |
| I14 | **64KB 截断只属于 CLI 的 `--system-prompt @file`**，不属于 AGENTS.md，也不属于 role 的 `system_prompt` 文件。 | `subcommand/helpers/helpers.go:12-35`、`pkg/agentconfig/config.go:97-118` |
| I15 | **副作用经 `Deps` 注入**：agent 侧只持有窄接口；网络、文件、进程、session/WAL、trace、clock/id 都在 deps 构造期决定。 | `pkg/protocol/runtime.go:19-40`、`pkg/transport/transport.go:5-10` |
| I16 | **ai6 不做 middleware / hooks**：YAML 里出现该字段不接任何中间件；原版对未知/构建失败的中间件也只是静默降级为无 hooks。 | `pkg/agentconfig/hooks.go:9-37`、`docs/upstream/DECISIONS.md` Q9 |

## 2. role 定义

### 2.1 目录与命名

role 名就是目录名，唯一查找根是 `$HOME/.ai/roles/<name>/`；没有向上查找、没有别名、没有内建名到目录的隐式映射
（`pkg/app/rpc_setup.go:127-139`）。`agent.yaml` 里的 `system_prompt` / `memory` 若是相对路径，按 role 目录解析；
`~/` 开头的路径展开到用户目录（`pkg/agentconfig/config.go:97-134`）。`role not found` 的检查发生在创建 run 目录之前，
因此错误路径没有半成品目录（`subcommand/run/run.go:245-252`）。

`version` 必须是 `1`；其他值直接报错（`pkg/agentconfig/config.go:63-78`）。`system_prompt` 文件必须存在；
`memory` 文件可选，缺失时静默跳过，存在时以 `\n` 追加到 system prompt 末尾
（`pkg/agentconfig/config.go:97-118`）。

### 2.2 随附 role 目录（安装现状）

role **全部来自 `$HOME/.ai/roles/<name>/`**，其中部分条目是指向项目内 `roles/` 的符号链接。用户当前环境（`~/.ai/roles/`）：

| role | 形态 | 内容 |
|---|---|---|
| `claw` / `coder` / `reviewer` | 实目录 | 日常使用与 subagent 角色，含 `agent.yaml`、`system_prompt.md`、`skill-stats.json` |
| `example` / `orchestrator` / `validator` | 符号链接 → 项目 `roles/*` | 随原版仓库提供的样例角色 |
| `coder`（默认回退） | **不是目录也成立**：无 role 时使用内嵌 prompt，不写 `meta.role`（`pkg/prompt/builder.go:14`、`pkg/app/rpc_helpers.go:30-34`） | — |

契约口径：

- ai6 **不内建 role 到二进制**，也不在仓库里新造一份 role；直接读 `$HOME/.ai/roles/`（含符号链接）。角色集合由用户的 `~/.ai/roles/` 决定。
- role 目录**不是**可选项：显式 `--role <name>` 且目录不存在时是硬错误 `role not found`，绝不静默回退默认（I1）。
- 符号链接必须透明工作：解析后的路径与实目录同等对待，`skill-stats.json` 写在 `<role>/` 下。

### 2.3 `agent.yaml` 字段（契约面）

| 字段 | 必填 | 语义 | 原版锚点 |
|---|---|---|---|
| `version` | 是 | 必须为 `1` | `pkg/agentconfig/config.go:23,76-78` |
| `system_prompt` | 是 | 文件路径；相对 role 目录；`~/` 展开 | `pkg/agentconfig/config.go:24,97-106` |
| `memory` | 否 | 追加到 system prompt 末尾，缺失静默忽略 | `pkg/agentconfig/config.go:25,108-116` |
| `model` | 否 | role 默认 model，被 `--model` 覆盖 | `pkg/agentconfig/config.go:26`、`pkg/app/rpc_setup.go:141-145` |
| `thinking_level` | 否 | 覆盖全局；六个合法值 | `pkg/agentconfig/config.go:27,35-39,80-86` |
| `tools` | 否 | 白名单，`enabled:false` 项不生效；未配置即全开 | `pkg/agentconfig/config.go:29,41-58` |
| `middlewares` | 否 | 原版可静默降级；ai6 不接 hooks（I16） | `pkg/agentconfig/config.go:28`、`pkg/agentconfig/hooks.go:9-37` |

role 还被写进 trace 的 `LoopConfig.Role`，用于区分同一 session 内的角色来源
（`pkg/app/rpc_handlers.go:70`）。`meta.json` 的 `role` 字段语义（空串=无显式 role）见
`docs/design/session-and-resume.md`，此处不重复其存储格式。

## 3. 装配顺序（启动）

### 3.1 `serve --role` 的可观察步骤

| 步 | 行为 | 原版锚点 |
|---|---|---|
| 1 | CLI 解析 `--role`；原版由 `run` 校验目录后转发给 `serve`，ai6 直接在 `serve` 接收（§7 A2） | `subcommand/run/run.go:59,533-557` |
| 2 | 建 run 目录**之前**校验 `<agentDir>/roles/<name>/agent.yaml` 存在，否则 `role not found` | `subcommand/run/run.go:245-250` |
| 3 | 加载 / 创建 session（role 恢复以 session 存在为前提） | `pkg/app/rpc_setup.go:92-95` |
| 4 | 未显式给 `--role` 且 session 有 `meta.role` → 恢复为启动 role | `pkg/app/rpc_setup.go:97-105` |
| 5 | 显式 role 与 `meta.role` 不一致 → 只告警，继续用显式 role | `pkg/app/rpc_setup.go:107-115` |
| 6 | 选定配置来源：`--agent-config` 优先；否则 role；两者皆无则 `agentConfig=nil` | `pkg/app/rpc_setup.go:117-146` |
| 7 | 无 `--model` 时应用配置来源的 `model`；有 `--model` 时跳过 | `pkg/app/rpc_setup.go:124-126,141-145` |
| 8 | 配置的 `thinking_level` 覆盖全局（与来源无关） | `pkg/app/rpc_setup.go:148-152` |
| 9 | CLI `--model` 最后覆盖，优先级最高 | `pkg/app/rpc_setup.go:154-157` |
| 10 | 有 role 且有 session → 把 role 写入 `meta.json`；写入失败只告警 | `pkg/app/rpc_setup.go:173-178` |
| 11 | 选 skill-stats 路径（role 专属 / 全局），role 缺失时创建空文件（失败只告警） | `pkg/app/rpc_setup.go:202-216` |
| 12 | 加载 skills → 注册 `find_skill` → 应用 role tools 白名单 → decay 统计 | `pkg/app/rpc_setup.go:218,448-457`、`pkg/app/rpc_handlers.go:20-26` |
| 13 | 构建 system prompt（§4.1），再按 `sessionID+cwd` 构建 prefix（§4.3） | `pkg/app/rpc_helpers.go:13-35,37-81` |

`/resume` 只做会话水合，**不执行第 4～6 步**：它不会读取 `meta.role` 来切换 role
（`pkg/app/rpc_session_handlers.go:129-188`）。这与「`/resume` 必须完整支持」不冲突：恢复的是会话与 CWD，
不是配置来源。

### 3.2 CLI 覆盖优先级（一览）

| 维度 | 最高 | 次之 | 最低 | 原版锚点 |
|---|---|---|---|---|
| system prompt | `--system-prompt`（纯文本或 `@file`） | role `system_prompt` + memory | 内嵌 coder prompt | `pkg/app/rpc_helpers.go:13-35` |
| model | `--model` | role / agent-config 的 `model` | 全局 config | `pkg/app/rpc_setup.go:124-157` |
| thinking level | role / agent-config 的 `thinking_level` | 全局 config | — | `pkg/app/rpc_setup.go:148-152` |
| 配置来源 | `--agent-config` | `--role` | 无（内嵌默认） | `pkg/app/rpc_setup.go:117-146` |
| tools | role `tools` 白名单（在 skills 注册后应用） | 全量已注册工具 | — | `pkg/app/rpc_handlers.go:20-26` |
| skill-stats 文件 | role 目录下的 `skill-stats.json` | 全局 `~/.ai/skill-stats.json` | — | `pkg/app/rpc_setup.go:202-216` |

`--system-prompt` 的 `@file` 超过 64KB 会截断并 warning；这条规则**只作用于 CLI flag**
（`subcommand/helpers/helpers.go:19-32`），不能推广到 AGENTS.md 或 role 的 prompt 文件。

### 3.3 错误路径

| 情形 | 可观察结果 | 原版锚点 |
|---|---|---|
| role 目录 / `agent.yaml` 不存在 | 启动失败，`role not found: <name>`，无 run 目录 | `subcommand/run/run.go:245-250`、`pkg/app/rpc_setup.go:131-137` |
| `agent.yaml` 语法错或 `version != 1` | 启动失败，报 `failed to load role config` / `unsupported agent config version` | `pkg/agentconfig/config.go:63-78`、`pkg/app/rpc_setup.go:131-137` |
| role `system_prompt` 文件缺失 / 读取失败 | 只写 error 日志，回退内嵌 prompt，进程继续 | `pkg/app/rpc_helpers.go:20-34` |
| `memory` 文件缺失 | 静默忽略，system prompt 不含 memory | `pkg/agentconfig/config.go:108-116` |
| `--system-prompt @` 后为空路径 / 文件不可读 | 启动失败，明确错误 | `subcommand/helpers/helpers.go:19-27` |
| `--system-prompt @file` > 64KB | 截到 64KB 并 warning，进程继续 | `subcommand/helpers/helpers.go:28-31` |
| role mismatch / meta 写入失败 / skill-stats 初始化失败 | 只写 warning，进程继续 | `pkg/app/rpc_setup.go:107-115,173-178,206-213` |
| 中间件未知或构建失败（原版） | 静默降级为无 hooks；ai6 本来就不接 hooks | `pkg/agentconfig/hooks.go:9-37` |

## 4. system prompt、AGENTS.md 与 prefix

### 4.1 system prompt 的来源与形状

system prompt 是**一条稳定的 system 消息**，由三层中的一层胜出（I3），不是每轮拼装：
`--system-prompt` 直接文本 → role 文件（含 `\n` + memory）→ 内嵌 prompt
（`pkg/app/rpc_helpers.go:13-35`、`pkg/agentconfig/config.go:97-118`）。
唯一例外：模型不支持 reasoning 且 thinking level 非空时，thinking instruction 会追加到 system prompt
末尾；这是 API 参数替代路径，不是 role 配置注入（`pkg/agent/llm_stream.go:54-63`）。

AGENTS.md 与 skills **不进 system prompt**（ADR004 D1/D4；`pkg/prompt/builder.go:207-220`、
`pkg/agent/llm_stream.go:65-83`）。「system > AGENTS.md > user」是消息顺序推导出的语义，不是独立的仲裁器
（`docs/upstream/analysis/adr-004-agents-instruction-loading.md` §B D6）。

### 4.2 AGENTS.md 加载细节

1. 只查当前工作区两处：`<cwd>/.ai/AGENTS.md`，再 `<cwd>/AGENTS.md`（I11）。
2. **不向上递归**：父目录、git 根、home 目录的 `AGENTS.md` 一律不读（`pkg/prompt/builder.go:182-198`）。
3. 第一处 `os.ReadFile` 成功即命中；若该文件是空的，返回空串并**遮蔽**根目录那份
   （`pkg/prompt/builder.go:185-195`）。
4. 有内容时包裹成 `<agent:instructions>\n<原内容>\n</agent:instructions>`；逐字保留，无截断、无路径头
   （I12）。
5. 无文件 / 空内容 → 整个 block 不出现，不报错（`pkg/prompt/builder.go:214-218`、
   `pkg/prompt/builder_test.go:289-297`）。
6. `/resume` 恢复 CWD 后 key 改变，prefix 会按新 CWD 重建，因此 AGENTS.md 随工作区切换
   （I9、`pkg/app/rpc_helpers.go:46-56`）。

「向上查找 AGENTS.md」与「对 AGENTS.md 做长度截断」在原版代码中都不存在；它们不能写成现行契约。
若用户希望 ai6 增加，属于有意超集，需另行登记 `tests/ORIGIN.md`。

### 4.3 prefix 的组成、顺序与冻结（Q7 / 附加硬约束 #3）

- 组成：`<agent:skills>` block（详见 `docs/design/prompt-injection.md`）在前，`<agent:instructions>` block 在后，
  以 `\n\n` 连接；空块跳过（`pkg/app/rpc_helpers.go:59-81`）。
- 冻结：key 为 `sessionID + "\0" + cwd`；构建会推进 skills 轮换并落盘统计，因此同一 session 内**不得重建**
  （`pkg/app/rpc_helpers.go:37-57`）。
- 注入：作为**一条 `Role: "user"` 消息**插在第一条用户消息之前；不写 `RecentMessages`，每次 LLM 调用重新注入
  （`pkg/agent/llm_stream.go:65-83`）。
- 稳定性：压缩 ask 的请求前缀与正常 turn 逐字相同；不在 turn 中途重排 system / prefix 内容；请求只追加
  （`docs/upstream/DECISIONS.md` 附加 #3）。`runtime_state` 在 turn boundary 冻结为持久化消息，不走 prefix，
  否则会改写历史中间位置并破坏缓存（`pkg/agent/llm_stream.go:72-76`）。
- 失败兜底：prefix 为空时不插入消息，不改变后续消息顺序（`pkg/agent/llm_stream.go:77`）。

### 4.4 请求消息形态（契约层）

```
messages[0]  system    = 三层之一（+ 可选 thinking instruction）
messages[1]  user      = <agent:skills>...\n\n<agent:instructions>...   ← prefix，不持久化
messages[2]  user      = 第一条真实用户输入
messages[3..]          = 按 turn 追加的 user / assistant / toolResult
```

prefix 是「第 0 条 user 消息」，不是 system 消息，也不进 WAL；因此 compaction 之后仍由注入层重新加上，
而不是从历史里恢复（`pkg/agent/llm_stream.go:65-83`）。

### 4.5 与 `prompt-injection.md` 的分工

本文件只规定 instructions 块与 prefix 的**位置、顺序、冻结与空值行为**；skills 的发现路径、
frontmatter 解析、topN、relevance rank、usage 衰减与 `<agent:skills>` 内容细节都在
`docs/design/prompt-injection.md`，不在此重复。两者的唯一交汇点是 I10 的拼接顺序。

## 5. `Deps` 注入边界

### 5.1 必须注入的能力

| 能力 | 契约要求 | 原版锚点 |
|---|---|---|
| LLM 调用（connect / stream / read / close） | agent 只拿到可替换的窄接口，不自行建连 | `pkg/protocol/runtime.go:19-40` |
| 工具执行 | 工具注册与执行由 deps 构造期决定，agent 只接收结果与事件 | `pkg/protocol/runtime.go:22-39`、`pkg/app/rpc_setup.go:448-457` |
| session / WAL | 读写由注入的会话接口承担，agent 不持有文件句柄 | `pkg/protocol/runtime.go:34-35`、`pkg/session/manager.go:15-30` |
| trace | 事件发到注入的 sink，agent 不直接写文件 / 网络 | `pkg/protocol/runtime.go:32` |
| clock / id / 环境视图 | 时间与 id 由 deps 注入；bash env 视图由 env 注入器提供 | `pkg/tools/envinject.go:10-25` |
| 文件与进程 | 只在 deps 边界发生；agent 不直接 `os.ReadFile` / `process.run` | `pkg/transport/transport.go:5-10` |
| prefix 构建（skills + instructions） | 由注入的上下文构建能力在启动期产出，agent 只消费结果 | `pkg/app/rpc_helpers.go:46-81`、`docs/upstream/DECISIONS.md` Q7 |

### 5.2 agent 源码禁止出现

- `tcp.connect` / 直接 HTTP 请求 / provider 鉴权拼接；
- `os.read_file` / 文件句柄操作，包括直接读 `AGENTS.md`、`SKILL.md`、`agent.yaml`、`messages.jsonl`；
- `process.run` / 直接起子进程，包括直接拼 sudo 命令行；
- 直接修改 role、system prompt、prefix 或 skill-stats 内容。

这些不是风格偏好，而是可 grep 的结构约束；分层理由见 `docs/design/architecture.md` §2，
原版的窄接口边界见 `pkg/protocol/runtime.go:19-40`、`pkg/transport/transport.go:5-10`。

## 6. 可观察行为（验收向量来源）

| # | 可观察行为 | 观察方式 |
|---|---|---|
| O1 | `serve --role missing` 在 run 目录创建前失败并打印 `role not found` | 临时 HOME + 空 roles 目录 |
| O2 | 无 `--role` 时 session `meta.role` 为空，system prompt 为内嵌 coder 文本 | 读 meta + 捕获 LLM 请求 |
| O3 | 三个随仓库提供的 role 目录（`example`/`orchestrator`/`validator`，经 `~/.ai/roles/` 的符号链接可见）存在时按目录内容加载；`orchestrator` 的 `find_skill` 在白名单内 | 放目录 + 捕获工具列表 |
| O4 | `--model` 与 role `model` 同时给出时生效的是 `--model` | 捕获 LLM 请求 |
| O5 | role `thinking_level: xhigh` 覆盖全局；非法值导致启动失败 | 两种 YAML 分别启动 |
| O6 | role 的 `memory.md` 内容以 `\n` 追加到 system prompt 末尾；文件缺失时无追加 | 捕获 system 消息 |
| O7 | `--system-prompt @file` 覆盖 role prompt；>64KB 时截断并 warning | 大文件 + 日志断言 |
| O8 | role `system_prompt` 文件缺失时仅 warning，仍启动并用内嵌 prompt | 删除文件后启动 |
| O9 | 带 `--session` 且无 `--role` 时从 meta 恢复 role；显式不同 role 只告警 | 两次启动对比日志 |
| O10 | `/resume` 后 role 不随 meta 改变 | 恢复后捕获 system 消息 |
| O11 | 有 role 时生成 role 目录下空 `skill-stats.json`；无 role 时用全局文件 | 临时 HOME 目录树断言 |
| O12 | 同一 session 内多次 turn 的 prefix 逐字相同；换 CWD 后按新工作区重建 | 捕获多轮 LLM 请求 |
| O13 | 捕获请求的 user 消息序列为 skills 块在前、instructions 块在后，且是同一条消息 | 请求体断言 |
| O14 | `.ai/AGENTS.md` 遮蔽根目录 `AGENTS.md`；空 `.ai/AGENTS.md` 也遮蔽 | 双文件场景 |
| O15 | 无 AGENTS.md 或空文件时请求里没有 `<agent:instructions>` | 请求体断言 |
| O16 | 父目录有 `AGENTS.md` 而 cwd 没有时不注入；超长 AGENTS.md 不截断 | 目录树 + 请求体断言 |
| O17 | prefix 不出现在 WAL / `RecentMessages`；compaction ask 的 prefix 与正常 turn 相同 | 读 WAL + 捕获 ask 请求 |
| O18 | agent 源码 grep 不到 `tcp.connect` / `os.read_file` / `process.run` / 直接文件句柄 | 源码扫描 |
| O19 | 同一 session 的 system 消息在各 turn 间完全不变（除 reasoning 不可用时的 thinking instruction） | 多轮请求对比 |

## 7. 有意偏离（同步 `tests/ORIGIN.md`）

| # | 偏离 | 理由 |
|---|---|---|
| A1 | **middleware / hooks 不做**：即使 role YAML 带 `middlewares` 也不接任何钩子；原版对未知/构建失败也只静默降级。 | Q9 已拍板；与 ai6 `Deps` 注入模型重叠、收益低（architecture A5）。 |
| A2 | **装配入口是 `serve --role`**，不做原版 `run` 解析 `--role` 再转发 `serve` 的 CLI 形态；`acp` 也不另设 `--role`。 | 本批次指定的 CLI 面；语义（role → system prompt / meta）保持原版。 |
| A3 | **不把「向上查找 AGENTS.md」「AGENTS.md 截断」写成契约**；它们只出现在用户设想里，原版代码没有。 | 宁可对齐原版；若要做需另立有意超集并登记。 |
| A4 | **system > AGENTS.md > user 只按消息顺序表达**，不做独立的优先级仲裁逻辑。 | 与原版一致；额外仲裁器会改变 prefix 的字节稳定性。 |

## 8. 当前实现缺口（2026-11-27）

| 缺口 | 现状锚点 |
|---|---|
| 无 AGENTS.md loader / `<agent:instructions>` block | `docs/modules/06-agent.md:102`（仅规则，无实现） |
| prefix 顺序写反（instructions 在 skills 之前） | `docs/modules/06-agent.md:102` vs Q7 |
| `ctx_build` 是恒等函数，真实 deps 不产出 prefix | `src/deps.ta:1655` |
| role 只来自 `--role` / `AI_ROLE`，无 `meta.role` 恢复与 mismatch warning | `src/deps.ta:1542-1546` |
| session 状态 / meta 无 `Role` 字段 | `modules/session/types.ta:14-17` |
| 无 per-role skill-stats（只有全局配置口径） | `docs/modules/01-config.md:67` |
| 无 `roles/` 目录；默认 role 固定为 `coder` | `modules/ctl/serve.ta:72-74` |
| 无 `--agent-config`（是否已引入待确认） | `modules/ctl/flags.ta:15-18` |
| role `thinking_level` 未参与配置解析与应用 | `modules/config.ta:455-461`、`modules/config.ta:141` |
| `middlewares` 仅在 YAML 解析中保留，按 A1 不接 hooks | `modules/config.ta:416-418,461` |
| `--system-prompt`（含 `@file` 64KB 截断）已实现，无需修复 | `modules/ctl/flags.ta:134-155` |

> 缺口只记事实，修复顺序由实现轮次任务书决定；本表不声称与已实现等价。