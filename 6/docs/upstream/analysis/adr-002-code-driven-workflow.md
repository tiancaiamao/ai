# adr-002-code-driven-workflow.md 核实（原版 @ ae5b307）

> 结论先行：这份 ADR（2024-03-01，Status: Accepted）在当前仓库只留下文档，**没有任何实现证据**。核实以 HEAD 代码为准，一律按“未找到证据”处理，不把 ADR 自己的描述当作佐证。

## A. 文档声明清单

- **D1** 决策：用 Go 状态机实现 code-driven workflow engine（`002-code-driven-workflow.md:16`）。
- **D2** 工作流管线：YAML Template → Parse → Create Tasks (from phases) → Schedule Tasks (by dependencies) → Workers Claim & Execute → Update Task State → Next Task（`:44-58`）。
- **D3** 核心组件：`skills/workflow/orchestrate/runtime.go` 负责加载 YAML、从 phase 建任务、按依赖调度、管理任务状态（`:116-120`）。
- **D4** 核心组件：`orchestrate/api.go` 提供 Worker 认领/完成任务接口、人工审核接口、任务查询接口（`:122-125`）。
- **D5** 核心组件：`orchestrate/storage.go` 提供基于文件的任务状态持久化与线程安全操作（`:127-130`）。
- **D6** 任务状态机：`pending → claimed → in_progress → completed`，以及 `blocked` / `failed` 转移（`:131-137`）。
- **D7** 依赖声明用 YAML `phases[].blocked_by`（`:139-151`）。
- **D8** 缓解措施：YAML 模板、session-analyzer 离线优化、human-in-the-loop checkpoints、充分单测（`:104-110`）。
- **D9** 可测性：有 workflow state transition 单测与 task scheduling 集成测试，不依赖 LLM（`:37-40`）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 仅是计划未实现 | 未找到证据（全仓无 `skills/workflow/`，`grep -r 'WorkflowEngine\|orchestrate'` 无 Go 命中） | 没有 workflow engine 的包、类型或入口。 |
| D2 | 仅是计划未实现 | 未找到证据（`pkg/`、`subcommand/` 中无 phase/task 调度代码） | 管线纯属设计图。 |
| D3 | 仅是计划未实现 | 未找到证据（`skills/workflow/orchestrate/runtime.go` 不存在） | 无 runtime.go。 |
| D4 | 仅是计划未实现 | 未找到证据（`skills/workflow/orchestrate/api.go` 不存在） | 无 Worker/HumanReview/TaskQuery 接口。 |
| D5 | 仅是计划未实现 | 未找到证据（`skills/workflow/orchestrate/storage.go` 不存在） | 无任务状态持久化实现。 |
| D6 | 仅是计划未实现 | 未找到证据（无 `pending/claimed/in_progress/blocked/failed` 任务状态类型） | 状态图未落地。 |
| D7 | 仅是计划未实现 | 未找到证据（`blocked_by` 仅出现在该 ADR 文本中：`docs/adr/002-code-driven-workflow.md:147,150`） | 无 YAML 模板目录 `skills/workflow/templates/`。 |
| D8 | 仅是计划未实现 | 未找到证据（无 workflow 专用 checkpoint；`pkg/agent/loop.go:41` 的 checkpoint 是会话快照，不是任务检查点） | “human-in-the-loop checkpoints” 应理解为 ADR 计划，非既有行为。 |
| D9 | 仅是计划未实现 | 未找到证据（无 workflow 状态转移测试） | 与批次 E 的 test-strategy 核实一致：表格里的 workflow 测试文件不存在。 |

## C. 代码里有、文档没写的重要行为

未找到与 workflow engine 对应的实现行为。与原版实际能力对照，代码里存在的是以下**不同层**的机制，ADR 没有提到，不能当作该 ADR 的落地证据：

1. `pkg/agent/loop.go:190-200` — agent loop 只做「LLM → tool calls → LLM」，没有 state machine 驱动的 phase/task 概念。
2. `pkg/agent/loop_state.go:206` / `pkg/e2e/scenarios_test.go:427` — checkpoint 是**会话历史快照**（用于 crash recovery），不是 workflow task state；ADR 的 human checkpoint 与之不等价。
3. `pkg/app/rpc_handlers.go:109` — steering 模式 `all|immediate|one-at-a-time`，属于 turn 级控制，不是任务调度。
4. `skills/subagent/SKILL.md:78-103` — 子 agent 通过 `ai serve` + tmux 手工编排，唯一并发约束是 ≤5（`AGENTS.md` 纪律），没有依赖图调度。
5. `skills/README.md:19-23` — skills 目录实际布局按单个 skill 组织，没有 `workflow/orchestrate` 子目录；该 README 未提及 workflow。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1 | 计划中的 Go workflow state machine（未找到实现证据） | 未实现（`docs/modules/06-agent.md` 只定义 agent loop） | 一致（双方都无实现） |
| D2 | 计划中的 YAML→phase→task 管线（未找到证据） | 未实现（ai6 无 workflow 模块） | 一致 |
| D3 | `skills/workflow/orchestrate/runtime.go`（不存在） | 未实现 | 一致 |
| D4 | `skills/workflow/orchestrate/api.go`（不存在） | 未实现 | 一致 |
| D5 | `skills/workflow/orchestrate/storage.go`（不存在） | 未实现 | 一致 |
| D6 | 任务状态图（不存在） | 未实现（ai6 状态是 turn 级 queue/cancel，`docs/modules/06-agent.md:60`） | 一致 |
| D7 | `blocked_by` YAML（仅 ADR 文本） | 未实现 | 一致 |
| D8 | YAML 模板 / session-analyzer / HITL checkpoint（未找到实现证据） | 未实现（`docs/modules/05-context.md:7` 无 history 检索） | 一致 |
| D9 | workflow 单测/集成测试（未找到） | 未实现（`docs/modules/09-test-harness.md` 测的是 agent/tool/session/ctl） | 一致 |

## E. 建议

- **只作背景**：整篇 ADR。它描述的是 2024 年提出但从未落地的工作流系统，不能作为 ai6 的行为标准或验收依据。
- **丢弃**：`skills/workflow/orchestrate/{runtime,api,storage}.go`、`skills/workflow/templates/`、`blocked_by`、任务状态图——全部无实现证据，写进 ai6 设计会制造“自洽但不等价”的假契约。
- **修正后纳入**（仅若用户要 AI 驱动 workflow）：把“确定性调度”重新推导为 ai6 的 agent loop 双层不变量（内层 tool 回合、外层 TurnEnd），而不是照搬 ADR 的 phase/task 状态机。
- **纳入设计（作为有意偏离记录）**：原版和 ai6 都没有 workflow engine 这一事实本身，可写进 `tests/ORIGIN.md` 防止后续把 ADR 文本误当实现。

## F. 需要用户拍板的问题

1. 是否确认 ai6 不做 workflow engine（YAML phase / `blocked_by` / task state machine）？
2. 若未来要做 workflow，是否仍以“代码驱动、可单测”为约束，还是允许 LLM 参与调度（ADR 明确拒绝混合方案）？
3. ADR 提到的 session-analyzer 离线优化在 ai6 中是否也要排除（ai6 已明确不做 history 检索）？
4. 这份 ADR 标为 Accepted 却没有代码，是否需要在 ai6 的 `tests/ORIGIN.md` 里显式标注“文档声称 Accepted，实际未实现”，以免后续 agent 误读？