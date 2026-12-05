# docs/design/ —— 主题设计契约索引

本目录是 ai6 的**主题设计文档**：一篇对应原版 ai 的一篇（或一组）设计文档，写**可观察行为与不变量**。
它和另外两个层次的文档分工如下：

| 层次 | 文件 | 职责 |
|---|---|---|
| 总体 | `docs/design.md` | 目标、取舍、总体结构、P0 验收场景、验证体系、迁移与门禁 |
| 主题设计 | `docs/design/*.md`（本目录） | 按**原版文档的切分角度**写契约：不变量 + 协议/格式 + 可观察行为 + 偏离 + 缺口 |
| 模块设计 | `docs/modules/*.md` | 按**实现角度**拆解：模块边界、依赖、内部契约、验证向量 |

溯源链：`docs/upstream/`（原版逐字拷贝） → `docs/upstream/analysis/`（逐篇核实报告） →
`docs/upstream/DECISIONS.md`（取舍与拍板） → 本目录（契约） → `docs/modules/`（实现拆解）。

---

## 状态表

| # | 设计文档 | 来源（原版） | 状态 |
|---|---|---|---|
| 1 | [architecture.md](architecture.md) | `architecture.md` + `plan-acp-transport.md` | 已确认（2026-11-27） |
| 2 | [session-and-resume.md](session-and-resume.md) | `session-format.md` | 已确认（2026-11-27） |
| 3 | [context-management.md](context-management.md) | `context-management.md` + `archive/cache-friendly-message-architecture.md` | 已确认（2026-11-27） |
| 4 | [prompt-injection.md](prompt-injection.md) | `skill-progressive-disclosure.md` + `adr-004` + `archive/cache-friendly-message-architecture.md` | 已确认（2026-11-27） |
| 5 | [rpc-protocol.md](rpc-protocol.md) | `rpc-protocol.md` + `plan-acp-transport.md` | 已确认（2026-11-27） |
| 6 | [agent-control.md](agent-control.md) | `ai-agent-control.md` | 已确认（2026-11-27） |
| 7 | [env-and-slash.md](env-and-slash.md) | `design-env-slash-command.md` | 已确认（2026-11-27） |
| 8 | [role-and-instructions.md](role-and-instructions.md) | `role-design.md` | 已确认（2026-11-27） |
| 9 | [history-cli.md](history-cli.md) | `design-history-cli.md` + `session-history-skill-review.md` | 已确认（2026-11-27） |
| 10 | [test-strategy.md](test-strategy.md) | `test-strategy.md` | 已确认（2026-11-27） |
| 11 | [security-and-simplification.md](security-and-simplification.md) | `simplification-notes.md` | 已确认（2026-11-27） |

状态说明：11 篇全部经用户逐条确认（笔误项的答复见 `docs/upstream/DECISIONS.md`「第二轮问答」）。
后续若要改契约，走「改契约 → 改 DECISIONS 记录 → 同步 ORIGIN 候选 → 改实现」的顺序，不允许只改代码。

**未纳入**（明确不做，理由见 `docs/upstream/DECISIONS.md`）：

- `agent-harness-evolution.md`、`agent-harness-evolve-step-by-step.md`、`agent-harness-evolve-v1.md`、`evolve-directions.md`、`evolve-output-spec.md` —— planner/evolve 方向，用户明确跳过。
- `adr-002-code-driven-workflow.md` —— 全是计划，无实现。
- `adr-003-tmux-subagent.md` —— 主体机制在代码里已回退（tmux 自动清理），不采纳。
- `review-async-behavior-steer-events-autobg.md` —— review-async 主体机制已回退；仍成立的行为事实并入 `agent-control.md` 与 `test-strategy.md`。

---

## 施工单

- [GAPS.md](GAPS.md) — 「设计契约 vs 现有实现」缺口总表：W1–W9 九个工作流、82 条施工项、
  依赖序、验收向量、明确不做清单。实现轮次以它排期，每轮按 §13 退出条件收尾。

## 阅读顺序建议

1. `architecture.md` — 进程/协议/传输的不变量（其他文档都引用它）。
2. `session-and-resume.md` — 磁盘格式与 `/resume` 四步水合。
3. `context-management.md` + `prompt-injection.md` — 上下文与前缀缓存，两者必须一起看（压缩请求形状 = 正常 turn 的请求形状）。
4. `rpc-protocol.md` + `agent-control.md` — 外部可见的协议与控制面。
5. 其余按需。

## 约定

- 每篇都有 §不变量表、§可观察行为表、§有意偏离表、§当前缺口表；**可观察行为表就是后续测试向量的候选来源**。
- 偏离必须同步登记 `tests/ORIGIN.md`；本目录的偏离表是它的上游。
- 与代码实现无关的措辞（「应该」「大概」）不允许出现在不变量里。