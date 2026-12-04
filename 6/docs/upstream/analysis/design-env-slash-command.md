# design-env-slash-command.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- D1 状态：`Accepted — implemented`，描述行为而非实现细节；范围为本地单用户（`design-env-slash-command.md:3-6`）。
- D2 目标：operator 可用 slash 命令 set/get/list/unset 未来 bash 子进程的环境变量（`design-env-slash-command.md:30-31`）。
- D3 agent 进程环境永不改变，只改传给 bash tool 的视图（`design-env-slash-command.md:32,40,43-45,250-252`）。
- D4 agent 通过普通 shell 展开 `$NAME` 使用该值（`design-env-slash-command.md:33,105-107`）。
- D5 秘密值不进入 agent/model context；`/env` 是 human operator channel（`design-env-slash-command.md:34,47-63`）。
- D6 最小实现：不引入新基础设施，也不新增 model-facing tool（`design-env-slash-command.md:35`）。
- D7 不持久化：值存活于进程内存，进程退出即消失（`design-env-slash-command.md:43-44,252`）。
- D8 slash 核心契约：同步分发、不产生 agent turn、命令文本与 handler 输出只给 human client、不追加会话历史、handler 不触发 prompt/steer/follow-up、不作为模型工具（`design-env-slash-command.md:49-63`）。
- D9 命令面：`/env set NAME value`（value 可含空格）、`get`、`list`（有效 bash 子环境 `NAME=value`）、`unset`（连启动时继承的变量也隐藏）；合法变量名；未知子命令给 usage 错误（`design-env-slash-command.md:67-85`）。
- D10 sudo 变量名只认规范名 `SUDO_PASSWORD`，不用 `SUDOPASSWD` 等拼写（`design-env-slash-command.md:87-88,253`）。
- D11 运行时模型：injection table 覆盖/删除叠加在启动环境上；每次 bash 调用构建 child env；Go 侧不做 `$NAME` 展开；sudo 每次从有效视图读取；unset 是视图删除（`design-env-slash-command.md:90-103`）。
- D12 接受风险：被诱导执行 `echo $NAME` 时 shell 会展开，值可能进入工具输出或外发；设计不解决该风险（`design-env-slash-command.md:190-202`）。
- D13 验收：运行时 set 立刻对未来 bash 可见（含空格值）；get/list 明文只到 human client 且历史不含命令与输出；unset 隐藏继承变量；`SUDO_PASSWORD` 使下一次 sudo 走密码路径；非法名字/格式报错且不改环境（`design-env-slash-command.md:234-244`）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 准确 | `pkg/app/rpc_env_handlers.go:15-19`；`pkg/app/rpc_app.go:449` | `/env` 已注册且启动时挂载。 |
| D2 | 准确 | `pkg/app/rpc_env_handlers.go:24-72` | set/get/list/unset 四个 action 都在同一 handler 中实现。 |
| D3 | 准确 | `pkg/tools/envinject.go:10-13,60-95` | 注释与实现均明确不调用 `os.Setenv`；Environ() 以 `os.Environ()` 为底叠加覆盖并过滤删除。 |
| D4 | 准确 | `pkg/tools/bash.go:267-268` | `cmd.Env = t.env.Environ()`，shell 自行展开 `$NAME`。 |
| D5 | 准确 | `pkg/app/rpc_env_handlers.go:21-23,41-58`；`pkg/protocol/acp.go:550-575`；`subcommand/run/run.go:391-419` | 值和结果走 slash 响应；WAL/mirror 只写 turn/agent_end，不写 slash 文本或结果。D12 的 echo 风险是另一条路径。 |
| D6 | 准确 | `pkg/app/rpc_setup.go:386-399`；`pkg/app/rpc_env_handlers.go:16` | 注册的是 slash command；bash tool 改为带 EnvInjector 的构造，没有新增 model-facing tool。 |
| D7 | 准确 | `pkg/tools/envinject.go:13-25` | 状态只是 App 内的两个 map；未找到写盘路径。 |
| D8 | 部分准确 | `pkg/protocol/acp.go:464-481,545-575`；`subcommand/run/run.go:391-419` | 同步分发、无 agent turn、不写历史、不触发 prompt/steer/follow-up 均成立；输出经 ACP update 发给当前连接（human 或 agent 均可用该通道），且 `/compact` 仍保留命令文本回显的特例。 |
| D9 | 准确 | `pkg/app/rpc_env_handlers.go:32-71,77-91` | 四个 action、空格值、合法名校验与 usage 错误都实现；`set NAME ""` 被拒绝。 |
| D10 | 准确 | `pkg/tools/bash.go:217-218`；`pkg/tools/sudo.go:40-82` | 只查 `SUDO_PASSWORD`；未找到 `SUDOPASSWD` 别名。 |
| D11 | 准确 | `pkg/tools/envinject.go:27-95`；`pkg/tools/bash.go:267-268`；`pkg/tools/sudo.go:56-82` | 覆盖/删除叠加、每次 bash 重建 child env、sudo 每次 lookup；没有 Go 侧 `$NAME` 替换。 |
| D12 | 准确 | `pkg/tools/bash.go:291-308,354-392`；`pkg/tools/sudo.go:43-55` | 子进程 stdout/stderr 被收集为 tool output，shell 展开后的值可回流到模型；文档明确接受该风险。 |
| D13 | 准确 | `pkg/app/rpc_env_handlers.go:34-58,77-91`；`pkg/protocol/acp.go:550-575`；`pkg/tools/sudo.go:56-82` | 空格值、明文 get/list、invalid name usage、下一次 sudo 读取有效值均落地；历史不写入见 D5。 |

## C. 代码里有、文档没写的重要行为

1. `/env` 会出现在 ACP `available_commands_update` 菜单中，因为菜单直接来自命令 registry（`pkg/protocol/acp.go:599-609`；`pkg/app/rpc_env_handlers.go:16`）。
2. `set`/`unset` 的返回文本只有 `set NAME` / `unset NAME`，刻意不回显 value；`get` 才返回明文（`pkg/app/rpc_env_handlers.go:41-43,65-67`）。
3. `get` 查不到名字时返回空串且 `error=nil`，不是错误（`pkg/app/rpc_env_handlers.go:50-53`）。
4. `list` 先按名字排序再输出 `NAME=value`，且包含未覆盖的进程环境（`pkg/tools/envinject.go:74-95`）。
5. `Set` 会清除同名的旧 deletion，`Unset` 会删除同名的旧 override，两种状态不会同时残留（`pkg/tools/envinject.go:27-43`）。
6. 有 `SUDO_PASSWORD` 时 rewrite 成 `sudo -S -p ''`，密码按调用次数重复写入 stdin pipe，不进入命令参数（`pkg/tools/sudo.go:61-70`；`pkg/tools/bash.go:281-287,339-345`）。
7. 没有密码时 rewrite 成 `sudo -n`，明确避免非交互 stdin 卡住；也不会用 `sudo -k` 清掉已有 timestamp cache（`pkg/tools/sudo.go:73-82`）。
8. `set` 的参数切分是第一个空格：name 取前半，剩余整串（可含空格）作为 value，但空 value 被拒（`pkg/app/rpc_env_handlers.go:34-37`）。
9. injection table 用 `sync.RWMutex` 保护，slash 写与 bash 读可并发（`pkg/tools/envinject.go:14,29-32,45-50`）。
10. slash 失败会同时发可见 text update 和 JSON-RPC error，所以无效 `/env` 调用在客户端有明确报错（`pkg/protocol/acp.go:553-563`）。
11. slash 成功结果带 `stopReason: "end_turn"` 与 `_meta.commandResult`，不会注册 pendingPrompt（`pkg/protocol/acp.go:545-575`）。
12. `/env` handler 只被 App 用于 bash 工具：`createWorkspaceAndRegistry` 创建同一个 injector 并传给 `NewBashToolWithEnv`（`pkg/app/rpc_setup.go:389-392,242`）。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1/D2 | `/env` set/get/list/unset 已注册（`pkg/app/rpc_env_handlers.go:15-72`） | slash catalog 无 `/env`（`modules/commands.ta:65-87`） | 缺失 |
| D3 | injector 不写进程环境（`pkg/tools/envinject.go:10-13`） | 未实现 injection table；`ExecCtx` 无 env 字段（`modules/tools/types.ta:20-24`） | 缺失 |
| D4/D11 | bash 子进程使用 `env.Environ()`（`pkg/tools/bash.go:267-268`） | `ExecCtx` 只有 cwd/timeout/roleTools/roots/home/fs/skills，Proc 调用没有自定义 env（`modules/tools/types.ta:20-24`） | 缺失 |
| D5 | slash 命令与输出不写会话历史（`subcommand/run/run.go:391-419`） | 命令回复被 `command_events` 放进订阅回放 entries 并广播（`modules/ctl/server.ta:120-125,191-195`） | 行为不同 |
| D7 | 值只在 App 内存，进程退出即消失（`pkg/tools/envinject.go:13-25`） | 无内存 injection table；但 ai6 命令回复会进入 replay entries（`modules/ctl/server.ta:120-125`） | 行为不同 |
| D9 | 非法名字/格式返回 usage 且不改环境（`pkg/app/rpc_env_handlers.go:34-39,77-91`） | 无 `/env`，无对应校验 | 缺失 |
| D10 | `SUDO_PASSWORD` 每次 sudo 从有效视图读取（`pkg/tools/bash.go:217-218`） | 未找到 sudo 处理或 `SUDO_PASSWORD` 读取 | 缺失 |
| C2 | set/unset 结果不回显 value（`pkg/app/rpc_env_handlers.go:41-43,65-67`） | 无对应命令（`modules/commands.ta:65-87`） | 缺失 |
| C4/C5 | list 排序输出、Set/Unset 互斥清理（`pkg/tools/envinject.go:27-43,74-95`） | 未实现 | 缺失 |
| C6/C7 | sudo 密码走 stdin pipe、无密码用 `sudo -n`（`pkg/tools/sudo.go:56-82`） | 未实现 | 缺失 |

## E. 建议

- **纳入设计**：slash 作为 operator channel 的核心契约、进程环境不变、bash 子环境覆盖/删除模型、规范名 `SUDO_PASSWORD`、无密码时 `sudo -n` 不阻塞、非法名字 usage 错误。
- **修正后纳入**：ai6 若实现 `/env`，必须让 secret 值不进入 `command_events` 的 replay entries，也不广播给其他订阅者；这与当前 ai6 命令回复路径不同。
- **修正后纳入**：若 ai6 保留现有 `ExecCtx`，需要说明 env view 如何注入 bash 子进程，否则“bash-scoped injection”无法落地。
- **只作背景**：行业文章链接、Jenkins 示例、accepted exfiltration risk、显式延后的替代方案表。
- **丢弃**：`SecretRef`/redaction hooks/credential helper/MCP per-tool injection 等文档已明确延后的方案（除非用户改变威胁模型）。

## F. 需要用户拍板的问题

1. ai6 是否要在本轮设计里纳入 `/env`，还是先只搬“slash 是 operator channel”的契约？
2. 若纳入，是否接受原版“命令输出只回请求方、不入会话历史”，并要求 ai6 改掉当前命令回复进 replay entries/广播的行为？
3. ai6 是否愿意为 bash 子进程新增 env 注入字段（原版 `cmd.Env = t.env.Environ()`），还是把“不注入”记为有意偏离？
4. 是否保留 `SUDO_PASSWORD` + `sudo -n` 的运行时路径，还是推荐用户改用 scoped NOPASSWD sudoers？
5. 是否接受“agent 可 echo 出 secret”的已接受风险，还是需要 ai6 额外做输出脱敏？