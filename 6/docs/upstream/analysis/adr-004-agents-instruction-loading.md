# adr-004-agents-instruction-loading.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- **D1** system prompt 只包含平台级稳定行为；项目指令走独立通道（`004-agents-instruction-loading.md:23`）。
- **D2** `AGENTS.md` 是项目指令的唯一权威来源（`:24`）。
- **D3** 查找顺序：`.ai/AGENTS.md` 优先，其次 workspace 根目录 `AGENTS.md`（`:54-55`）。
- **D4** `BuildInstructionsMessage()` 把内容包进 `<agent:instructions>...</agent:instructions>`，作为 **user-role** 消息在每次 LLM 调用时插到用户输入前（`:25-27,56-57`）。
- **D5** `%PROJECT_CONTEXT%` 占位符及 `buildProjectContext` / `bootstrapFiles` 已删除；prompt builder 不再内联 `TOOLS.md` / `IDENTITY.md` 等工作区事实文件（`:28-31,63-65`）。
- **D6** 优先级严格为 `system > AGENTS.md > user`（`:32`）。
- **D7** 注入路径覆盖 default / role template / custom / agent-config 所有 system prompt 来源（`:58-62`）。
- **D8** 找不到 `AGENTS.md` 时静默回退为“无 instructions”（`:77-79`）。
- **D9** 唯一注入调用点是 `cmd/ai/rpc_app.go::buildAgentInstructions`（`:58-59,89-90`）。
- **D10** 单测 `TestBuildInstructionsMessage` 覆盖加载、`.ai/` shadowing、空工作区回退（`:85-88`）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 准确 | `pkg/prompt/builder.go:182-220`；`pkg/prompt/prompt.md:22` | `Build()` 不读工作区事实文件；`prompt.md` 只在渠道表里提到 `agent:instructions`。 |
| D2 | 准确 | `pkg/prompt/builder.go:203-205` | `loadAgentInstructions()` 只读 `AGENTS.md` 一个文件名。 |
| D3 | 准确 | `pkg/prompt/builder.go:182-198,201-205` | `loadBootstrapFile` 先 `<cwd>/.ai/AGENTS.md` 再 `<cwd>/AGENTS.md`，读不到返回空串。 |
| D4 | 准确 | `pkg/prompt/builder.go:214-219`；`pkg/agent/llm_stream.go:65-68,77-82` | 生成带标签字符串，作为 `Role: "user"` 的 prefix 消息由 `insertBeforeFirstUserMessage` 插入。 |
| D5 | 部分准确 | `pkg/prompt/builder.go:182-198`；`pkg/prompt/prompt.md`（无 `%PROJECT_CONTEXT%`）；`pkg/prompt/builder_test.go:241-297` | `%PROJECT_CONTEXT%`、`buildProjectContext`、`bootstrapFiles` 三个符号确实不存在；但通用 helper `loadBootstrapFile` 仍在，且现在正是用它读 `AGENTS.md`——“删除 bootstrapFiles”不等于“删除所有 bootstrap 读取”。 |
| D6 | 部分准确 | `pkg/agent/llm_stream.go:77-82`；`pkg/app/rpc_helpers.go:59-75` | 代码只保证顺序（system → prefix(user) → user），没有独立的优先级仲裁逻辑；“优先级”是从消息顺序推导出的语义。 |
| D7 | 准确 | `pkg/agent/llm_stream.go:77-82`；`pkg/app/rpc_helpers.go:59-75` | prefix 在 `AgentContextPrefix` 层统一注入，不分支于 system prompt 来源。 |
| D8 | 准确 | `pkg/prompt/builder.go:214-218`；`pkg/prompt/builder_test.go:289-297` | 空内容返回 `""`，测试明确断言空工作区得到空串。 |
| D9 | 过时 | `pkg/app/rpc_helpers.go:37-75`；`pkg/agent/llm_stream.go:77-82` | `cmd/ai/rpc_app.go::buildAgentInstructions` 已迁移到 `pkg/app/rpc_helpers.go` 的 `buildAgentContextPrefix` / `ensureAgentContextPrefix`；真正注入点是 `llm_stream.go`。 |
| D10 | 准确 | `pkg/prompt/builder_test.go:241-297` | 三个子测试分别覆盖根目录加载、`.ai/` shadowing、空目录回退。 |

## C. 代码里有、文档没写的重要行为

1. `pkg/app/rpc_helpers.go:37-56` — prefix 按 `sessionID + "\0" + cwd` 冻结；同一 session/cwd 不重建，否则会丢 provider prefix cache 且让 compaction ask 偏离正常 turn。ADR 完全未提这一性能/稳定性契约。
2. `pkg/app/rpc_helpers.go:59-75` — prefix 的组成顺序是 **skills 块在前、AGENTS.md instructions 在后**，与 ADR 只讲 instructions 不同。
3. `pkg/app/rpc_helpers.go:121-126` — `AgentContext.AgentContextPrefix` 带 `json:"-"`，恢复 session 时需由调用方显式同步，否则会用构造期旧 prefix。
4. `pkg/agent/llm_stream.go:65-76` — prefix **不持久化到 `RecentMessages`**，每次 LLM 调用重新注入；注释明确这是为了 prefix cache 命中。
5. `pkg/agent/llm_stream.go:72-76` — `runtime_state` 走另一条路：在 turn boundary 冻结成持久化 user 消息，而不是随 prefix 注入；否则会改写历史中间位置。
6. `pkg/prompt/builder.go:182-198` — `loadBootstrapFile` 是通用文件名读取器，只是当前只被 `AGENTS.md` 使用；将来复用它会重新打开 ADR 声称已关闭的“第二策略面”。
7. `pkg/prompt/prompt.md:22` — system prompt 模板里保留了一个 `agent:instructions` 渠道说明表项（不是内容内联），容易被误读为占位符残留。
8. `pkg/agent/llm_stream.go:56-60` — thinking instruction 仍可拼进 **system prompt**，因此“system prompt 只含平台稳定行为”要排除这一分支。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D2 | `AGENTS.md` 为权威项目指令源（`builder.go:203`） | 未实现（ai6 源码无 `AGENTS.md`/`agent:instructions` 读取；`docs/modules/06-agent.md:102` 只在规则里声明） | 缺失（设计已写，代码未见） |
| D3 | `.ai/AGENTS.md` → root 查找顺序（`builder.go:182-198`） | 未实现（ai6 无对应 loader） | 缺失 |
| D4 | user-role `<agent:instructions>` prefix（`llm_stream.go:77-82`） | `docs/modules/06-agent.md:102,133` 定义顺序与向量 `agent/injection-order`（ai6 源码未实现 loader） | 一致（仅设计层） |
| D6 | `system > AGENTS.md > user`（顺序语义） | `docs/modules/06-agent.md:162` 明确“AGENTS.md 高于 user、低于 system” | 一致 |
| D7 | prefix 对所有 system prompt 来源生效（`llm_stream.go:77`） | 未实现（ai6 未区分 system prompt 来源） | 缺失（ai6 无 role template 分支，属简化） |
| D8 | 无 AGENTS.md 静默空串（`builder.go:214-218`） | 未实现 | 缺失 |
| D9 | `pkg/app/rpc_helpers.go::buildAgentContextPrefix`（`rpc_helpers.go:59`） | 未实现（ai6 无 prompt builder 模块） | 缺失 |
| D10 | `TestBuildInstructionsMessage` 三子测试（`builder_test.go:241-297`） | 未实现（`tests/` 无同名测试） | 缺失 |
| C1 | prefix 按 session+cwd 冻结（`rpc_helpers.go:37-55`） | 未实现（`docs/modules/05-context.md` 无 prefix-cache 冻结规则） | 缺失 |
| C2 | skills 块先于 instructions（`rpc_helpers.go:64-73`） | `docs/modules/06-agent.md:102` 顺序为 instructions → skills | 行为不同（顺序相反） |
| C4 | prefix 不持久化、每次 LLM call 重注入（`llm_stream.go:70`） | 未实现（ai6 无 prefix 持久化概念） | 缺失 |

## E. 建议

- **纳入设计**：`<agent:instructions>` 以 user-role prefix 注入、每轮 LLM 调用重注入、找不到 AGENTS.md 时静默空串——ai6 `docs/modules/06-agent.md:102,133` 已对齐，需补实现与向量证据。
- **纳入设计**：system prompt 保持稳定、项目事实不内联（ADR 价值主张与原版 `builder.go:182-220` 一致）。
- **修正后纳入**：把 ADR 的“唯一调用点 `cmd/ai/rpc_app.go::buildAgentInstructions`”改成现行 `pkg/app/rpc_helpers.go:59-75` + `pkg/agent/llm_stream.go:77-82` 两层结构；不要照抄过时路径。
- **修正后纳入**：prefix 的 session+cwd 冻结与 prefix cache 理由（`rpc_helpers.go:37-55`）——这是原版实际有、ADR 没写的关键契约，ai6 目前缺失。
- **只作背景**：codex `contextual_user_message` 类比、token 稳定性论证（不构成可观测契约）。
- **丢弃**：“`bootstrapFiles` 已删除所以没有 bootstrap 读取”的推论——`loadBootstrapFile` 仍在且承载 AGENTS.md（`builder.go:182`）。
- **需用户决策**：ai6 `docs/modules/06-agent.md:102` 的顺序（instructions → skills）与原版（`rpc_helpers.go:64-73`，skills → instructions）相反；必须二选一或明确记为有意偏离。

## F. 需要用户拍板的问题

1. ai6 是否要实现真正的 AGENTS.md 加载器（含 `.ai/` 遮蔽与空工作区回退），还是 `docs/modules/06-agent.md:102` 只作为未来规则？
2. 注入顺序选 ai6 当前设计（instructions → skills）还是原版现行（skills → instructions）？若保留 ai6 顺序，是否写进 `tests/ORIGIN.md` 说明来源与理由？
3. 是否需要把“prefix 按 session+cwd 冻结，避免 provider prefix cache 失效”纳入 ai6 设计？
4. prefix 消息不持久化到 `RecentMessages`、每次重注入的做法是否要在 ai6 的 session 模型中支持？
5. ai6 无 role template / custom / agent-config 的 system prompt 多来源，是否接受这个有意简化？