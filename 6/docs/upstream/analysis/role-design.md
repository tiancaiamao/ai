# role-design.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- D1 `ai run --role` 只是快捷方式，把 `--role` 传给 `ai acp`，由 ACP 层加载角色配置（`role-design.md:5-13,202-206`）。
- D2 三个 role 的 prompt 模板最初通过 `//go:embed` 编译进二进制，orchestrator/validator 已迁到 `roles/` 目录（`role-design.md:15-19`）。
- D3 当前 skill-stats 是全局单一文件 `~/.ai/skill-stats.json`，所有角色共享排序（`role-design.md:21-23`）。
- D4 `--agent-config` 存在但实际未被使用；它支持自定义 system prompt、tools、middlewares（`role-design.md:25-27,42`）。
- D4b `messages.jsonl` header 与 `meta.json` 都不记录 role（`role-design.md:29-32`）。
- D5 Role = `~/.ai/roles/<name>/` 配置目录，新 role 无需改 Go 代码或重编译（`role-design.md:46-56`）。
- D6 技能库全局共享，使用统计按角色隔离（`role-design.md:58-68`）。
- D7 Resume 规则：显式 `--role` 优先（不一致时警告）；未指定则恢复 session 记录的 role；旧 session 无 role 时不特殊处理（`role-design.md:70-80,226-230`）。
- D8 `~/.ai/roles/` 目录本身不是 symlink，单个文件（如 `system_prompt.md`）可以是 symlink（`role-design.md:82-88`）。
- D9 有 `--role` 时 run 透传、`rpc.go` 解析、`newRPCApp()` 从 `~/.ai/roles/<role>/agent.yaml` 加载；不存在则报错退出；加载 role 的 skill-stats 与默认 model（`role-design.md:111-125,208-213`）。
- D10 无 `--role` 时 `agentConfig=nil`、全局 skill-stats、内建 prompt、session 不记 role；`/resume` 时按 meta.Role 加载角色配置（`role-design.md:129-140`）。
- D11 文件级改动：`run.go` 去掉 `--role` 定义与 `TemplateForRole` 调用，`acp.go` 新增 `--role`，`builder.go` 删除 `TemplateForRole` 但保留 `prompt.md` embed（`role-design.md:143-159`）。
- D12 `SessionMeta` 新增 `Role string json:"role,omitempty"`，且不写 `messages.jsonl`（`role-design.md:161-169`）。
- D13 Resume 在 `createBaseContext()` 中按 `meta.Role` 重新加载配置、重建 system prompt，并对不一致打 warning（`role-design.md:178-198`）。
- D14 System prompt 优先级：`--system-prompt` > role 配置 > embedded prompt；middlewares/tools 仍取角色配置（`role-design.md:215-218`）。
- D15 agent.yaml 存在但引用的 `system_prompt.md` 缺失时，`Load()/ResolveSystemPrompt()` 返回错误，`newRPCApp` 报错退出（`role-design.md:232-235`）。
- D16 `system_prompt` 路径支持 `~/` 前缀；模型优先级为 `--model` > agent.yaml `model` > 全局 config.json（`role-design.md:238-239`）。
- D17 agent.yaml 字段表：`version` 必填且为 1，`system_prompt` 必填，`memory/tools/middlewares/model` 可选（`role-design.md:241-250`）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 与代码冲突 | `subcommand/run/run.go:59,435,553-557`；`subcommand/acp/acp.go:28,40` | run 解析 `--role` 并转发给 `ai serve`，不是 acp；acp 自己也声明 `--role`。 |
| D2 | 部分准确 | `pkg/prompt/builder.go:14`；`roles/orchestrator/agent.yaml:2`；`roles/validator/agent.yaml:2` | 默认 prompt 仍 `//go:embed`；两个系统角色 prompt 已在 roles 目录。“最初”这一历史描述无法由当前代码证实。 |
| D3 | 过时 | `pkg/app/rpc_setup.go:202-216` | 有 role 时 stats 路径为 `roles/<role>/skill-stats.json`，无 role 才用全局文件。 |
| D4 | 过时 | `subcommand/acp/acp.go:26,39`；`pkg/app/rpc_setup.go:117-126`；`pkg/agentconfig/config.go:21-30`；`pkg/app/rpc_handlers.go:20-25,86-89` | `--agent-config` 已注册并被使用，三类配置都生效；且它优先于 `--role`。 |
| D4b | 部分准确 | `pkg/session/manager.go:27-29`；`pkg/app/rpc_setup.go:173-178` | header 不记 role 属实；`meta.json` 已有 `Role` 字段并在启动时写入。 |
| D5 | 准确 | `pkg/app/rpc_setup.go:127-139`；`subcommand/acp/acp.go:28` | 角色由目录中的 `agent.yaml` 定义，无需改 Go 代码。 |
| D6 | 准确 | `pkg/app/rpc_setup.go:202-218`；`pkg/skill/stats.go:53` | skills 全局加载，stats 路径按 role 切换并支持自动创建。 |
| D7 | 部分准确 | `pkg/app/rpc_setup.go:97-115`；`pkg/app/rpc_session_handlers.go:129-188` | 显式优先与不一致警告在**进程启动**时成立；`/resume` 只切换 session，不重新加载 role。 |
| D8 | 准确 | `pkg/agentconfig/config.go:66,101-105` | `os.ReadFile` 会追随 symlink；代码不禁止文件级 symlink。git 管理属流程约定，不是代码行为。 |
| D9 | 与代码冲突 | `subcommand/run/run.go:533-557`；`subcommand/run/run.go:245-250`；`pkg/app/rpc_setup.go:127-145,202-216` | run 实际转发给 `serve` 并在 spawn 前校验 role 目录；加载/model/stats 逻辑本身成立。 |
| D10 | 部分准确 | `pkg/app/rpc_setup.go:202-218`；`pkg/app/rpc_helpers.go:13-35`；`pkg/app/rpc_setup.go:173-178` | nil config、全局 stats、内建 prompt、无 role 不落 meta 均成立；“`/resume` 加载角色配置”不成立。 |
| D11 | 过时 | `subcommand/run/run.go:59`；`subcommand/acp/acp.go:28`；`pkg/prompt/builder.go:14` | run 仍定义 `--role`，acp 也已有该 flag；仓库未找到 `TemplateForRole` 定义/调用；embed 保留。 |
| D12 | 准确 | `pkg/session/manager.go:16-30`；`pkg/app/rpc_setup.go:173-178` | `SessionMeta.Role` 已存在并由 `SetSessionRole` 写入；messages 条目不含该字段。 |
| D13 | 与代码冲突 | `pkg/app/rpc_setup.go:97-115`；`pkg/app/rpc_session_handlers.go:25-49,129-188` | 恢复与告警发生在 `newRPCApp` 启动时；`createBaseContext`/`/resume` 没有 `loadRoleConfig` 或重建 system prompt。 |
| D14 | 准确 | `pkg/app/rpc_helpers.go:13-35`；`pkg/app/rpc_handlers.go:20-25,86-89` | 自定义 prompt 最高；role prompt 次之；失败回退内建；tools/hooks 仍由 role 配置提供。 |
| D15 | 与代码冲突 | `pkg/app/rpc_helpers.go:20-29` | `ResolveSystemPrompt()` 返回错误后只 `slog.Error` 并回退默认 prompt，进程不退出。 |
| D16 | 准确 | `pkg/agentconfig/config.go:121-134`；`pkg/app/rpc_setup.go:141-157` | `~/` 展开成立；CLI model 最后覆盖，role model 在全局 config 之后应用。 |
| D17 | 部分准确 | `pkg/agentconfig/config.go:21-33,63-95,100-116`；`pkg/agentconfig/hooks.go:9-37` | version≠1 会报错；但 `system_prompt` 空值不报错（解析时才失败），memory 缺失静默跳过；代码另有未列入文档的 `thinking_level`。 |

## C. 代码里有、文档没写的重要行为

1. `--agent-config` 与 `--role` 同时出现时前者完全接管，role 目录不会被读取（`pkg/app/rpc_setup.go:117-139`）——迁移时必须明确优先级，否则配置来源不唯一。
2. agent.yaml 的 `thinking_level` 会覆盖全局配置，取值限定为 `off/minimal/low/medium/high/xhigh`（`pkg/app/rpc_setup.go:148-152`；`pkg/agentconfig/config.go:35-39,80-86`）。
3. 有 role 但没有 `skill-stats.json` 时会自动创建空文件（`pkg/app/rpc_setup.go:204-213`），不是只在已有文件上累加。
4. role 恢复与 mismatch 告警发生在**启动**（有 `--session` 时），失败只告警；role 还写入 `LoopConfig.Role` 供 trace 使用（`pkg/app/rpc_setup.go:97-115,173-178`；`pkg/app/rpc_handlers.go:70`）。
5. `AGENTS.md`/skills 不是拼进 system prompt，而是作为一个 user message 插到第一条用户消息之前；查找顺序为 `.ai/AGENTS.md` → 工作区根 `AGENTS.md`，且每个 session 冻结一次（`pkg/app/rpc_helpers.go:46-81`；`pkg/prompt/builder.go:182-220`；`pkg/agent/llm_stream.go:65-83`）。
6. tools 白名单在 skills 注册之后应用，因此像 `find_skill` 这类由 skill 加载器注册的工具也可以出现在 role 白名单中（`pkg/app/rpc_setup.go:456`；`pkg/app/rpc_handlers.go:20-26`；`roles/orchestrator/agent.yaml:5-18`）。
7. middleware 名字未知或构建失败时静默降级为无 hooks，不会让 role 加载失败（`pkg/agentconfig/hooks.go:9-37`）。
8. 实际 orchestrator YAML 的 tools 含 `write/edit/bash`，并非痛点表里的“只读 + delegation”（`roles/orchestrator/agent.yaml:5-18`）。
9. `memory` 文件存在时以 `\n` 追加到 system prompt 末尾，缺失时静默忽略（`pkg/agentconfig/config.go:108-116`）。
10. `ai serve` 在创建 run 目录前校验 role 目录存在，错误路径是 `role not found`（`subcommand/run/run.go:245-250`）。
11. `TemplateForRole` 在当前仓库不存在；默认 prompt 的唯一 embed 仍是 `pkg/prompt/prompt.md`（`pkg/prompt/builder.go:14`）。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1 | run 解析 `--role` 并转发给 serve（`subcommand/run/run.go:59,553-557`） | 只有 `serve --role`（默认 `coder`），无 `run` 子命令（`modules/ctl/serve.ta:72-74`；`src/main.ta:41-52`） | 行为不同 |
| D5/D9 | role 目录加载 agent.yaml；不存在即报错（`pkg/app/rpc_setup.go:127-139`） | `load_role` 检查 `agent.yaml`，缺失报 `role not found`（`modules/config.ta:465-473`） | 一致 |
| D15 | system_prompt 文件缺失只告警并回退内嵌 prompt.md，进程继续（`pkg/app/rpc_helpers.go:21-25` + `pkg/prompt/builder.go:14 //go:embed`） | 同样告警并回退内嵌 prompt.md（`modules/config.ta load_role`，`EMBEDDED_PROMPT` 与原版 `pkg/prompt/prompt.md` 逐字 9029 字节；W11-2 前此处误标「一致」，当时回退的是占位符 `You are a helpful assistant.`） | 一致 |
| D3/D6 | 按 role 隔离 skill-stats（`pkg/app/rpc_setup.go:202-216`） | 未实现；仓库无 skill-stats 读写（`docs/modules/01-config.md:67` 仅为规则） | 缺失 |
| D4 | `--agent-config` 可覆盖 role（`pkg/app/rpc_setup.go:117-139`） | serve 无 `--agent-config`；配置来自 `AI_CONFIG_PATH`/home config（`modules/ctl/flags.ta:15-18`；`src/deps.ta:1542-1546`） | 缺失 |
| D4b/D12 | session meta.json 有 `Role`（`pkg/session/manager.go:27-29`） | role 写入 run 的 `id.json`；`SessionState.meta` 无显式 Role 字段（`modules/ctl/serve.ta:20-28`；`modules/session/types.ta:14-17`） | 行为不同 |
| D7 | 启动时从 session meta 恢复 role 并告警（`pkg/app/rpc_setup.go:97-115`） | role 只来自 `--role` 或 `AI_ROLE`（`src/deps.ta:1544-1546`） | 缺失 |
| D10 | `/resume` 不重加载 role（`pkg/app/rpc_session_handlers.go:129-188`） | `/resume` 只切 session id（`src/deps.ta:1406-1421`） | 一致 |
| D14 | 自定义 prompt > role prompt > embedded（`pkg/app/rpc_helpers.go:13-35`） | `--system-prompt` 覆盖 role prompt，空则取 role prompt（`modules/ctl/flags.ta:134-140`；`src/deps.ta:1555-1558`） | 一致 |
| C5 | AGENTS.md 作为 user prefix 注入（`pkg/prompt/builder.go:182-220`） | `src/`、`modules/` 未找到 AGENTS.md 加载；仅 `docs/modules/06-agent.md:102` 写了规则 | 缺失 |
| C6 | tools 白名单生效（`pkg/app/rpc_handlers.go:20-26`） | role tools 解析后由 `role_allows` 过滤规格（`modules/config.ta:476-497`；`modules/tools/registry.ta:89-100`） | 一致 |
| C7 | middlewares 构建 hooks（`pkg/app/rpc_handlers.go:86-89`） | YAML 解析 middlewares，但未找到应用点（`modules/config.ta:416-418`） | 缺失 |
| C2 | role 的 `thinking_level` 覆盖全局（`pkg/app/rpc_setup.go:148-152`） | role YAML 未解析 thinking_level；只有全局 `thinkingLevel`（`modules/config.ta:141,455-461`） | 缺失 |
| C8 | 仓库内有 orchestrator/validator 系统角色（`roles/orchestrator/agent.yaml:2`） | ai6 无 `roles/` 目录；默认 role 为 `coder`（`modules/ctl/serve.ta:72-74`） | 缺失 |

## E. 建议

- **纳入设计**：role = 配置目录、`agent.yaml` 加载与缺失报错、system prompt 三层优先级、`SessionMeta.Role`、tools 白名单、启动时的 role 恢复与 mismatch 告警。
- **修正后纳入**：把文档里的“run 传给 acp”改成代码事实“run 解析后传给 serve”；把“缺 prompt 即退出”改成“告警并回退默认”；把“`/resume` 重加载 role”改成“启动时恢复”。
- **修正后纳入**：若 ai6 要保留原版行为，需要把 `--agent-config` 的优先级、role `thinking_level`、middlewares hooks 与 AGENTS.md prefix 一并纳入规则，而不是只搬字段表。
- **只作背景**：symlink/git 管理、skill-stats 隔离的理由、痛点表；这些是动机或流程，不是可观测契约。
- **丢弃**：`TemplateForRole` 删除项（代码里已不存在）、`run.go` 去掉 `--role`  flag 的计划。

## F. 需要用户拍板的问题

1. ai6 是否保持“`serve --role` 由 run/CLI 显式传入”，还是改回文档里的“run 不解析、透传给 acp”？
2. 若同时给出 `--agent-config` 与 `--role`，ai6 是否照原版让前者优先？
3. 是否保留原版“role 恢复发生在启动（按 `--session`）而不是 `/resume`”的行为？
4. 是否补齐 per-role skill-stats、AGENTS.md prefix、middlewares hooks 与 `thinking_level`，还是明确记为有意偏离？
5. ai6 是否需要随实现提供 orchestrator/validator 系统角色目录，还是只支持用户自定义 role？