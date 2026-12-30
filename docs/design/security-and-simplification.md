# security-and-simplification —— 安全边界与有意简化（设计契约）

> **来源**：`docs/upstream/top/design-env-slash-command.md`、`docs/upstream/top/simplification-notes.md`（原版 ai @ `ae5b307`），核实见
> `docs/upstream/analysis/design-env-slash-command.md`、`docs/upstream/analysis/simplification-notes.md`；
> 决定依据见 `docs/upstream/DECISIONS.md` §Q9（middlewares/hooks 不做）、§Q10（`/env` 补且 secret 不入历史）、
> §Q12（Codex refresh + 代理不做）、§P2「建议明确不做」。
> ai6 现状锚点：`modules/commands.ta`、`modules/tools/types.ta`、`modules/tools/fs.ta`、`modules/auth.ta`、
> `modules/ctl/server.ta`、`tests/ORIGIN.md`。
>
> 本文件是**契约**：写 operator channel、secret 流、工具副作用边界与简化条目的记录规则，不写实现。
> 原版文档里的行业文章、`Jenkins` 例子只作背景，不构成行为合同。有意偏离集中在 §6，并同步登记 `tests/ORIGIN.md`。

---

## 1. 不变量（违反即为 bug）

| # | 不变量 | 原版锚点 |
|---|---|---|
| S1 | **slash 是 human operator channel**：同步分发、不产生 agent turn、不触发 prompt/steer/follow-up、不作为 model-facing tool；命令文本与输出只回请求方。 | `design-env-slash-command.md:47-63`；`pkg/app/rpc_app.go:449`；`pkg/protocol/acp.go:545-575`；`subcommand/run/run.go:391-419` |
| S2 | **`/env` 只改 bash 子进程视图**：底层是 `os.Environ()` 叠加 override / deletion；**不调用 `os.Setenv`**，agent 进程环境永不改变；每次 bash 调用重建 child env。 | `pkg/tools/envinject.go:10-13,60-95`；`pkg/tools/bash.go:267-268`；`design-env-slash-command.md:32,40,43-45` |
| S3 | **命令面固定为 set/get/list/unset**：按第一个空格切 name/value（value 可含空格），空 value 与非法名字返回 usage 且不改状态；`set`/`unset` 不回显 value，`get` 查不到返回空串不是错误，`list` 按名字排序输出 `NAME=value`。 | `pkg/app/rpc_env_handlers.go:24-72,77-91`；`pkg/tools/envinject.go:27-43,74-95` |
| S4 | **secret 不入会话历史 / WAL / mirror / history**：命令文本与响应不写 turn entries，不广播给其他订阅者；只有请求方 client 能看到明文。ai6 当前把命令回复放进 `command_events` 的 replay entries 并广播，**实现时必须同时改掉**。 | `pkg/protocol/acp.go:550-575`；`subcommand/run/run.go:391-419`；DECISIONS §Q10；ai6 `modules/ctl/server.ta:120-125,191-195` |
| S5 | **sudo 密码只走 stdin，不进 argv**：规范名是 `SUDO_PASSWORD`（不认拼写变体）；有密码 rewrite 为 `sudo -S -p ''`，按调用次数重复写入 pipe；无密码 rewrite 为 `sudo -n`，不阻塞等输入。 | `pkg/tools/bash.go:217-218,281-287`；`pkg/tools/sudo.go:40-82`；`design-env-slash-command.md:87-88,253` |
| S6 | **agent 可诱导外泄是已接受风险**：shell 展开 `$NAME` 后值可进入 stdout/stderr，被回喂模型或经 curl 外发；原版明确不做输出脱敏/egress 控制，真实缓解靠短时效凭证与 scoped sudoers。 | `pkg/tools/bash.go:291-308,354-392`；`design-env-slash-command.md:190-221` |
| S7 | **`destructive_guard` 是 AfterTool 提示，不是阻断**：只检查 `bash` 结果的 text block；命中 7 个默认 regex（rm -rf / rm -r / kill -9 / mkfs / dd if= / fork bomb 等）后**追加** warning text block，原内容完整保留、退出码与 `ok` 不变；`protected_patterns` 可覆盖默认列表。 | `pkg/middlewares/destructive_guard.go:14-22,47-89,114-120`；`pkg/middlewares/README.md:19` |
| S8 | **路径语义按原版事实**：原版 `read`/`write`/`edit` 直接接受绝对路径，`change_workspace` 也接受绝对路径；session 根目录按 git 根 sanitize 后在 `~/.ai/sessions/--<path>--/<uuid>/`。ai6 的 `allowedRoots` 是**有意收紧**，不是等价实现。 | `pkg/tools/read.go:114-116`；`pkg/tools/write.go:65-67`；`pkg/tools/edit.go:143`；`pkg/tools/change_workspace.go:58`；`pkg/session/session.go:816-824`；ai6 `modules/tools/fs.ta:55-69` |
| S9 | **截断的完整工具输出落盘且文件名不可注入**：超限 tool output 写 `<session-dir>/toolout/<call-id>.txt`；call id 只允许 `[A-Za-z0-9_-]`，否则用内容 hash 前 8 字节 hex；同名不同内容追加 hash 后缀；>16MB 不落盘；无 session dir 时回退 `/tmp/ai-toolout-…`。 | `pkg/agent/tool_output.go:17-31,54-59,140-186,188-201` |
| S10 | **API key 解析默认 auth-first**：`AI_API_KEY_SOURCE=env` 才让 env 优先；Codex OAuth 过期报错，原版主生产路径用 `LoadCodexCredentialsWithProxy`；ai6 只取 access、不 refresh。 | `pkg/config/auth.go:48-66`；`pkg/auth/codex_oauth.go:199-206,387-393,441`；ai6 `modules/auth.ta:19,28` |
| S11 | **简化笔记是 append-only 流程日志**：条目只增不删；实施后改 `done` 并带 PR；`deferred` 仅在记录的 `Revisit when` 条件满足时重看；五字段 `Status` / `Date` / `Surface` / `Evidence` / `Revisit when`。 | `simplification-notes.md:7-21`；`.agents/skills/reclaim-entropy/SKILL.md:115-120` |
| S12 | **deadcode 证据不能写成裸的 "zero consumers"**：实际是 `LoadCodexCredentials()` 有一个直接调用者 `ResolveCodexAPIKey()`，但后者在非测试代码里没有调用点；`RefreshCodexToken()` 无调用者；公开 API 仍可能有仓库外兼容义务，因此条目是 `deferred` 而非 `rejected`。 | `pkg/auth/codex_oauth.go:463-472`；`pkg/config/auth_codex.go:9-16`；`simplification-notes.md:24-32` |
| S13 | **`/env` 不引入新基础设施**：注册的是 slash command，bash tool 构造时注入同一个 EnvInjector；没有新 tool schema、没有系统提示注入、不写盘、进程退出即消失。 | `pkg/app/rpc_setup.go:386-399`；`pkg/tools/envinject.go:13-25`；`design-env-slash-command.md:35,43-44` |
| S14 | **不做企业级 secret 基础设施**：`SecretRef`、redaction hooks、credential helper、MCP per-tool injection、持久化加密 env store 均属明确延后；改变威胁模型才重评。 | `design-env-slash-command.md:223-233`；DECISIONS §Q9 / §P2 |
| S15 | **`tmux kill-server` 是工具内执行前硬阻断，不是 middleware**：`bash` 在构造 `ProcCall` 之前按 `\btmux\s+kill-server\b` 匹配原始 command，命中返回 `ok:true` + 原版逐字提示文本、不启动子进程；`tmux kill-session -t <name>` 与仅提及 `kill-server` 的文本不命中。与 S7 的 AfterTool 输出警告是两条独立路径（S7 仍然只追加警告、不阻断）。 | `pkg/tools/bash.go:136-149,704-707`；`pkg/tools/bash_timeout_test.go:167-187`；ai6 `docs/modules/03-tools.md` R3.14 |

## 2. `/env` 契约与 operator channel

目标形态（DECISIONS §Q10 已定为「补」）：

```
/env set NAME value   → 回 "set NAME"，不回显 value
/env get NAME         → 回明文值；不存在则空串（不是错误）
/env list             → 按名字排序的 NAME=value（含继承环境）
/env unset NAME       → 回 "unset NAME"；连启动环境里的同名变量也隐藏
```

状态模型：两个 map（override / deletion）+ `sync.RWMutex`；`Set` 清同名 deletion，
`Unset` 清同名 override，互斥不残留（`pkg/tools/envinject.go:14,27-43,74-95`）。
`Environ()` 从 `os.Environ()` 出发，叠加 override、过滤 deletion；Go 侧**不做** `$NAME` 展开，
由 shell 在子进程里展开（`pkg/tools/bash.go:267-268`；`design-env-slash-command.md:90-103`）。

分发契约：slash 在 ACP `available_commands_update` 菜单里可见（`pkg/protocol/acp.go:599-609`），
但执行不进入 agent loop；成功结果带 `stopReason: "end_turn"` 与 `_meta.commandResult`
（`pkg/protocol/acp.go:545-575`）。失败同时发可见 text update 与 JSON-RPC error。

**secret 路径硬约束**（与原版的一致性关键）：

1. `set NAME value` 的参数文本不进 WAL、不进 mirror、不进 `command_events` replay entries。
2. `get` / `list` 的明文响应只发请求方连接，不广播给其他订阅者。
3. 上述两点在原版由「slash 命令与输出不写会话历史」保证（`subcommand/run/run.go:391-419`）；
   ai6 当前 `command_events` 路径不满足（S4），实现 `/env` 之前必须先改这条公共路径。
4. 因此 `/history`（即使 Q11 解禁）也不应该能检索到 `/env` 的命令或输出。

原版验收（`design-env-slash-command.md:234-244`）逐条转成契约：

| 验收 | 判据（可观察） |
|---|---|
| 运行时 set 立刻对未来 bash 可见 | 含空格的 value 在 `$NAME` 展开后完整保留，agent 进程环境仍无该变量 |
| get/list 只到 human client | 明文响应不出现在 WAL / mirror / 其他订阅者连接 |
| unset 隐藏启动变量 | 启动环境已有同名变量时，unset 后 bash 看不到，但 `os.Environ()` 未变 |
| `SUDO_PASSWORD` 生效 | 下一次 sudo 走密码路径（fake proc 看到 stdin 写入） |
| 错误输入不改状态 | 非法名字 / 空 value / 未知子命令返回短错误与 usage |

失败语义：slash 失败同时发可见 text update 与 JSON-RPC error，客户端不会静默失败
（`pkg/protocol/acp.go:553-563`）。这与 S1 的「不产生 agent turn」并不冲突：
错误是命令响应，不是模型回合。

## 3. 安全副作用边界

### 3.1 工具路径

原版工具把绝对路径视为合法输入（`pkg/tools/read.go:114-116`、`pkg/tools/write.go:65-67`、`pkg/tools/edit.go:143`），
工作目录切换同样接受绝对路径（`pkg/tools/change_workspace.go:58`）。session 目录名由 git 根 sanitize
（`pkg/session/session.go:816-824`），跨 worktree 共享同一目录；这不是权限边界。

ai6 的 `resolve`（`modules/tools/fs.ta:55-69`）做 `~` 展开 + 相对 cwd + 归一 + `allowedRoots` 检查，
越界返回 `nil` 并由调用方报错 `path outside allowed root`（`modules/tools/fs.ta:121-126`）。
这比原版更严格，属于**行为偏离**而非 bug 修复；必须登记 ORIGIN，不能写成「与原版一致」。
git 根 sanitize / CWD 恢复由 DECISIONS Q5 决定，见 `session-and-resume.md`。

| 面 | 原版 | ai6 现状 | 契约判定 |
|---|---|---|---|
| 绝对路径 `read` / `write` / `edit` | 接受（`pkg/tools/read.go:114-116` 等） | `resolve` 检查 `allowedRoots`（`modules/tools/fs.ta:55-69`） | 有意收紧，登记 ORIGIN（A1）；**用户 2026-11-27 确认保留收紧** |
| `~` 展开 | 由 shell/工具按需处理 | `resolve` 显式展开 `homeDir`（`modules/tools/fs.ta:60-61`） | 需与原版对照验证，不能自称等价 |
| session 目录 | git 根 sanitize，跨 worktree 共享（`pkg/session/session.go:816-824`） | UUID 目录，无路径 sanitize（`docs/modules/04-session.md:72`） | Q5 决定 git 根 sanitize + CWD 恢复 |
| 越界报错 | 无 allowedRoots 概念 | `path outside allowed root: <requested>`（`modules/tools/fs.ta:126`） | ai6 新增行为，必须登记 |

注意：git 根 sanitize 是**寻址约定**，不是安全沙箱；原版并未用它限制文件工具。
把它当权限边界会擅自扩大原版语义。

### 3.2 destructive guard

检测对象是 bash 的**输出文本**，不是命令参数；因此它不能阻止命令执行，只是给模型一次
复核提示。默认 pattern 表（`pkg/middlewares/destructive_guard.go:14-22`）是有界集合；
命中时仅 `append` 一个 text block（`:47-79`）。ai6 的 DECISIONS §Q9 决定不做 middleware/hooks，
因此本条只作为原版行为事实登记，**不承诺 ai6 实现 guard**。如果未来要补，必须保持
「追加 warning、不阻断、不改退出码」的语义，否则就不是等价行为。

默认 pattern 表（`pkg/middlewares/destructive_guard.go:14-22`，仅作原版事实登记）：

| 模式 | 意图 |
|---|---|
| `rm\s+-[a-zA-Z]*r[a-zA-Z]*f[a-zA-Z]*` | `rm -rf` / `rm -Rf` 等 |
| `rm\s+-[a-zA-Z]*f[a-zA-Z]*r[a-zA-Z]*` | `rm -fr` 变体 |
| `rm\s+-r\s` | 递归删除 |
| `kill\s+-9` | 强制杀进程 |
| `mkfs` | 格式化文件系统 |
| `dd\s+if=` | 块设备写入源 |
| `\:\(\)\{\s*\:\|\:\&\s*\}` | fork bomb |

匹配只对 `TextContent` 进行；命中时 `ensureContentSlice` 后追加一个 text block（`:56-79`）。
非 bash 工具直接返回原结果（`:52-54`）。这些细节决定了未来若补 guard 是否等价。

### 3.3 工具输出落盘

截断发生在 toolResult 生成时（`pkg/agent/tool_output.go:54-59`），之后历史不再变；
marker 指向可 `read` 的完整输出路径。文件名清洗（`:188-201`）防止不可信 tool call id
带路径分隔符写穿目录；同名不同内容用 hash 消歧（`:175-181`）；16MB 上限（`:30`）防止
把超大输出写进 session。ai6 目前只做字符截断（`modules/context/compact.ta:141-172`），
属实现缺口（§7），但 Q6 已决定严格按原版落盘，见 `session-and-resume.md §6`。
`/env` 的命令面细节见 `docs/design/env-and-slash.md §4`，本节只写安全边界。

落盘契约的关键分支（`pkg/agent/tool_output.go:144-186`）：

| 条件 | 行为 |
|---|---|
| `len(text) > 16MB` | 不落盘，返回空路径 |
| call id 合法 | `<session-dir>/toolout/<call-id>.txt` |
| call id 非法或为空 | 用 `sha256(text)` 前 8 字节 hex 作名 |
| 同名同内容 | 不重写，直接返回既有绝对路径 |
| 同名不同内容 | 追加 `-<hash8>` 后缀，不覆盖原文件 |
| 无 session dir、有 runID | `/tmp/ai-toolout-<runID>-<name>.txt` |
| 两者都无 | `/tmp/ai-toolout-<name>.txt` |

`os.WriteFile(path, ..., 0o644)` / `MkdirAll(..., 0o755)`（`:164,182`）是原版事实，
不把它写成「持久 secret 存储」：落盘的是工具输出，可能含 secret，因此 S6 的风险同样适用。

### 3.4 API key / OAuth

原版默认 auth-first，`AI_API_KEY_SOURCE=env` 时才让 env 优先（`pkg/config/auth.go:48-66`）；
Codex 生产路径 `resolveCodexAPIKey(proxyURL)` 调 `LoadCodexCredentialsWithProxy`
（`pkg/config/auth_codex.go:9-16`；`pkg/auth/codex_oauth.go:441`）。ai6 保持 auth-first 语义，
但过期只报错（`modules/auth.ta:19,28`）。refresh / proxy 按 DECISIONS §Q12 明确不做，
在 §6 登记为有意简化。

## 4. 简化候选的记录规则（做 / 不做 / 延后）

日志模板（`simplification-notes.md:11-21`）：

```markdown
## <candidate name> — <status>

- **Status**: rejected | deferred | done (PR #NNN)
- **Date**: yyyy-mm-dd
- **Surface**: files / symbols / config keys
- **Evidence**: why it was rejected or deferred (consumers found, ADR backing,
  dynamic reachability, compatibility obligation)
- **Revisit when**: what new evidence would make this worth re-examining
```

只增不删；实施后写 `done (PR #NNN)`。`deferred` 的复查条件必须可判定，不能写「以后再说」。

| 类别 | 条目 | 契约 / 理由 |
|---|---|---|
| 做 | 原版 `/env` 的 operator-channel 契约 | DECISIONS §Q10 已定；但必须先修 ai6 replay entries 广播路径（S4） |
| 做 | auth-first key 解析 + `SUDO_PASSWORD` 规范名 | `pkg/config/auth.go:48-66`；`pkg/tools/bash.go:217-218` |
| 做 | append-only 简化日志的五字段格式 | `simplification-notes.md:11-21`；它是流程约束，不是代码门 |
| 不做 | middleware / hooks（含 `destructive_guard` 的 ai6 版本） | DECISIONS §Q9；与 `Deps` 注入模型重叠，收益低。**用户 2026-11-27 已确认可以不做 hooks** |
| 不做 | Codex OAuth refresh + `parseProxyURL` / 环境代理 | DECISIONS §Q12 / §P2；记为有意简化，不能称等价 |
| 不做 | planner / evolve、workflow engine、tmux 自动清理、`.ag/` 存储 | DECISIONS §P2；原版无实现证据或用户已定不做 |
| 延后 | `SecretRef` / redaction hooks / credential helper / MCP per-tool injection | `design-env-slash-command.md:223-233`；威胁模型变化才重评 |
| 延后 | 把 llm 包 test-only `parseProxyURL` 移到 `_test.go` | `simplification-notes.md:30-32`；ai6 无对应物，无触发条件 |

对原版唯一条目的正确转述（`simplification-notes.md:24-32` + analysis §B/D）：

> `auth no-proxy wrappers + llm parseProxyURL — deferred`。
> `LoadCodexCredentials()` 有直接调用者 `ResolveCodexAPIKey()`，
> 但后者在非测试代码里没有调用点；`RefreshCodexToken()` 无调用者。
> `pkg/auth/netutil.go:28,52-57,66-74` 的 `parseProxyURL` 是 live 路径（被 `NewHTTPClient` 使用）；
> llm 版只被同包测试表驱动调用（`pkg/llm/openai_responses_test.go:28-33`）。
> 代理涉及 auth 信任边界，且公开 API 可能有仓库外消费者，因此是 deferred 而非 rejected。

复查条件表（只在条件成立时重开条目，`simplification-notes.md:32`）：

| 条目 | Revisit when | ai6 对应触发条件 |
|---|---|---|
| no-proxy wrappers / llm `parseProxyURL` | 下一次 `pkg/auth` / `pkg/llm` entropy pass，或 proxy 测试被重写 | ai6 无对应物；只有引入 Codex proxy 支持才有意义 |
| `/env` 的 output redaction / egress 控制 | 威胁模型从「本地单用户」变为多租户或不信任 agent | 用户明确改变威胁模型 |
| `SUDO_PASSWORD` 替代方案（scoped NOPASSWD sudoers） | 运维策略要求取消长期 sudo 密码 | 用户运维配置变更，不是 ai6 代码变更 |
| middleware / hooks | `Deps` 注入模型无法表达所需扩展点 | DECISIONS §Q9 被用户撤回 |

这些条件不是「实现顺序建议」，而是**禁止无证据重分析**的门（`simplification-notes.md:3-5`）。

## 5. 可观察行为（验收向量来源）

| # | 可观察行为 | 观察方式 |
|---|---|---|
| O1 | `/env set NAME v1 v2` 后 bash 里 `$NAME` 展开为 `v1 v2`，agent 进程环境仍无 `NAME` | slash + bash 对照 |
| O2 | `/env get` / `list` 明文只到请求方，其他订阅者看不到 | 双连接订阅测试 |
| O3 | `/env` 命令文本与输出不在 WAL / mirror / history / replay entries 中 | 检索所有持久化文件 |
| O4 | `/env unset` 能隐藏进程启动环境里已有的同名变量，而进程环境不变 | 启动时注入变量 + unset |
| O5 | 非法名字、空 value、缺子命令返回 usage 且不改有效视图 | 三种错误输入 |
| O6 | `set`/`unset` 响应不含 value，`get` 不存在时为空串且无错误 | 响应断言 |
| O7 | 有 `SUDO_PASSWORD` 时 sudo 走 stdin 而非 argv；无密码时 `sudo -n` 立即返回不阻塞 | fake proc 记录 argv/stdin |
| O8 | bash 输出命中 `rm -rf` 样式时在原内容后追加 warning，原内容与退出码不变 | 工具结果断言 |
| O9 | 非 bash 工具即使输出含 `rm -rf` 也不追加 warning | 对照工具结果 |
| O10 | 绝对路径读取在原版可用；ai6 越界路径报 `path outside allowed root` | 两边分别跑（偏离验证） |
| O11 | 超长输出落 `toolout/<call-id>.txt`，文件名含路径分隔符时改用 hash | 检查落盘文件名 |
| O12 | >16MB 输出不落盘，marker 仍给出截断信息 | 大输出 fake |
| O13 | `AI_API_KEY_SOURCE=env` 改变优先级；默认 auth.json 优先 | 两种 env 组合 |
| O14 | Codex OAuth 过期返回错误，不自动 refresh | 固定过期时间 |
| O15 | 简化日志条目只增；`done` 带 PR 号；`deferred` 未满足条件时不重开 | 文件 diff 检查 |
| O16 | 每次 slash 分发不产生 `TurnEnd`，不进入 agent 队列 | trace 事件断言 |
| O17 | ACP 菜单包含 `/env`，但 model-facing tool 列表不含它 | `available_commands_update` 与 tool catalog 对照 |
| O18 | slash 失败同时产生可见 text 与 JSON-RPC error，且不改 env 状态 | 错误输入 + 响应断言 |

这些向量入库时必须写明来源类型与原版锚点（见 `test-strategy.md §5`、`tests/ORIGIN.md`）。

## 6. 有意偏离（同步 `tests/ORIGIN.md`）

| # | 偏离 | 理由 |
|---|---|---|
| A1 | ai6 `allowedRoots` 拒绝根目录外路径；原版接受绝对路径 | 原版 `pkg/tools/read.go:114-116` 等直接接受绝对路径；ai6 更严格是安全收紧，**不等价**，必须登记 |
| A2 | 暂不做 middleware / hooks，因此不实现原版 `destructive_guard` 的自动检测 | DECISIONS §Q9；若用户改主意，必须保持「追加 warning、不阻断」语义 |
| A3 | Codex OAuth 过期只报错，不做 refresh；不实现 `parseProxyURL` / 环境代理 | DECISIONS §Q12 / §P2；原版生产路径有代理支持（`pkg/config/auth_codex.go:9-16`） |
| A4 | 原版 `/env` 状态在 App 内存，进程退出即消失；ai6 尚未实现，当前命令回复反而进 replay entries 并广播 | DECISIONS §Q10 要求实现时同时改掉；这是待修 bug，不是等价行为 |
| A5 | 不实现 `SecretRef` / 输出脱敏 / credential helper / egress 控制；接受 `echo $NAME` 外泄风险 | `design-env-slash-command.md:190-233` 原版明确接受；ai6 不扩大也不缩小威胁模型 |
| A6 | 简化笔记只是流程约定，没有代码/测试强制；ai6 是否入仓由实现轮次决定 | `.agents/skills/reclaim-entropy/SKILL.md:115-120` 是 skill 规则，不是可执行门禁 |
| A7 | 原版条目措辞修正为「有直接调用者但该调用者无生产调用点」 | analysis §B/D6；照抄 "zero consumers" 会掩盖公开 API 兼容义务 |

## 7. 当前实现缺口（2026-11-27）

| 缺口 | ai6 现状锚点 |
|---|---|
| slash catalog 无 `/env`（A4） | `modules/commands.ta:65-87` |
| `ExecCtx` 无 env-injection 字段，Proc 调用无自定义 env | `modules/tools/types.ta:20-24` |
| 命令回复进 `command_events` replay entries 并广播（违反 S4） | `modules/ctl/server.ta:120-125,191-195` |
| 无 `SUDO_PASSWORD` / `sudo -n` 路径 | `modules/tools/exec.ta`（无对应符号） |
| 无 middleware / guard（A2） | `modules/tools/registry.ta`；DECISIONS §Q9 |
| 无 toolout 落盘与文件名清洗 | `modules/context/compact.ta:141-172`（仅字符截断） |
| Codex OAuth 无 refresh / proxy（A3） | `modules/auth.ta:19,28` |
| 无 append-only 简化日志与 entropy audit skill（A6） | `docs/` 无对应文件 |

> 缺口只记事实。实现 `/env` 前必须先修 S4 的公共回复路径，否则 secret 会落入历史；
> 这是 DECISIONS §Q10 的硬要求，不是可选优化。

## Codex 运行时兼容（本次修复）

用户要求现有 Codex 配置实际可用：LLM 请求按 Go 的 provider proxy 与 Codex Responses 协议发送；OAuth refresh 尚未纳入本次契约，过期仍明确报错。代理须支持 provider 配置的 SOCKS5h，其他代理能力按实现和测试记录。
