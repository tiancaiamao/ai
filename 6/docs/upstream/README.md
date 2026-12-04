# upstream/ —— 原版 ai 设计文档（逐字拷贝 + 核实）

**来源**：`/Users/genius/project/ai/docs/`，原版仓库 commit `ae5b307`（2026-11-27，`fix(app): scope /env injection to bash children`）。
**拷贝规则**：一个字节不改，逐字保留；**任何译文/批注/修正都写在 `analysis/` 或本文，不改 `top/`、`adr/`、`archive/` 下的原文。**

## 用户定的流程（2026-11-27）

1. 原版文档**逐个过一遍**，先对着**原版代码**核实文档是否可信（文档可能不准）。
2. **代码与文档冲突时以代码为准**：若文档描述的正是代码的真实行为，那它就是「事实上的行为正确性标准」，可以落成我们的设计文档。
3. 确认后迁移成 ai6 的设计（`docs/design.md`、`docs/modules/*.md`）。
4. 再拿设计比对 ai6 实现，产出缺口清单。
5. **ai6 的设计不必与原版完全一致**；但**任何有意偏离原版的地方，必须先与用户讨论后再落文档**。
6. `evolve-*` 系列（agent 自进化）是已归档的过时内容，**本轮不处理**。

## 目录

| 目录 | 内容 | 处理状态 |
|---|---|---|
| `top/` | 21 篇原版顶层设计文档 | 除 `evolve-*`（5 篇，按用户指示跳过）外全部处理 |
| `adr/` | 4 篇架构决策记录 | 处理（作为设计决策依据） |
| `archive/` | 4 篇已归档文档 | 最后处理，仅作背景 |
| `analysis/` | 我们产出的逐篇核实报告（subagent 写，我裁决） | 进行中 |

## 逐篇处理状态

（状态：待核实 / 核实中 / 已核实 / 待用户拍板 / 已迁入 ai6 设计）

| 文档 | 原版行数 | 状态 | 核实报告 |
|---|---|---|---|
| `top/architecture.md` | 311 | 已核实（A） | — |
| `top/rpc-protocol.md` | 110 | 已核实（A） | — |
| `top/plan-acp-transport.md` | 151 | 已核实（A） | — |
| `top/session-format.md` | 359 | 已核实（B） | — |
| `top/context-management.md` | 326 | 已核实（B） | — |
| `top/role-design.md` | 249 | 已核实（C） | — |
| `top/ai-agent-control.md` | 178 | 已核实（C） | — |
| `top/design-env-slash-command.md` | 254 | 已核实（C） | — |
| `top/skill-progressive-disclosure.md` | 354 | 已核实（D） | — |
| `top/design-history-cli.md` | 182 | 已核实（D） | — |
| `top/planner-system-prompt.md` | 166 | 已核实（D） | — |
| `top/simplification-notes.md` | 31 | 已核实（D） | — |
| `top/README.md` | 50 | 已核实（D） | — |
| `top/test-strategy.md` | 282 | 已核实（E） | — |
| `top/review-async-behavior-steer-events-autobg.md` | 192 | 已核实（E） | — |
| `top/session-history-skill-review.md` | 499 | 已核实（E） | — |
| `adr/001-rpc-first-design.md` | ~70 | 已核实（E） | — |
| `adr/002-code-driven-workflow.md` | ~95 | 已核实（E） | — |
| `adr/003-tmux-subagent.md` | ~150 | 已核实（E） | — |
| `adr/004-agents-instruction-loading.md` | ~100 | 已核实（E） | — |
| `top/agent-harness-evolution.md` 等 5 篇 evolve | — | **跳过**（用户：已归档、过时） | — |
| `archive/*.md`（4 篇） | — | 待定（仅背景） | — |

## 单篇核实报告的 6 节结构

`analysis/<doc>.md` 统一结构：**A 声明清单 / B 逐条判定（准确·部分准确·过时·与代码冲突·仅是计划未实现，附 `file:line`）/ C 代码有而文档没写的行为 / D 与 ai6 现状差异 / E 建议（纳入·修正后纳入·只作背景·丢弃）/ F 需用户拍板的问题**。