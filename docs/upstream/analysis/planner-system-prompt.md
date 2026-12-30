# planner-system-prompt.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- **D1** 本文作为 evolve planner 的 system prompt，输入来自 benchmark 失败分析（`planner-system-prompt.md:1-9`）。
- **D2** 输入含 Current Iteration Overview / Failure Analysis / AI Debugger Analysis / Cross-Iteration Changes / Strategy History / Task Stability / Current Harness（`planner-system-prompt.md:9-19`）。
- **D3** 必须以 `## Change Plan` 结尾；缺失或格式错误终止 evolve loop；若检测到 edits 但无 Change Plan，则以 `PROTOCOL_VIOLATION` 停下（`planner-system-prompt.md:23-30`）。
- **D4** 先输出 Change Plan，再调 edit/write 工具；不改也要发 `Target: none`（`planner-system-prompt.md:27-30,67-80`）。
- **D5** 规范格式 5 字段：`Target`（四选一且恰好一个）、`Predicted fixes`（仅 task ID / `None expected`）、`Predicted risks`（同）、`Rationale`、`Change description`（`planner-system-prompt.md:32-65`）。
- **D6** 两种改法：A 直接编辑 `system_prompt.md` / `memory.md`；B 为 `agent.yaml` 输出 YAML 块，二者不并用（`planner-system-prompt.md:84-101`）。
- **D7** 可调旋钮含 `thinking_level` 六档 off/minimal/low/medium/high/xhigh、`middlewares`、`tools`（`planner-system-prompt.md:103-111`）。
- **D8** 硬约束：one target per iteration（`planner-system-prompt.md:115-118`）。
- **D9** 硬约束：system_prompt.md + memory.md 合计 ≤ 8KB(8192 bytes)，结束前用 `wc -c` 自检，超限必须裁剪（`planner-system-prompt.md:120-130`）。
- **D10** 不许重复 `REJECTED` / `HARMFUL` / `INEFFECTIVE` 的策略，须查 Strategy History（`planner-system-prompt.md:133-138`）。
- **D11** 必须保护 `stable_pass`：Predicted risks 列出可能打破的稳定通过任务（`planner-system-prompt.md:140-144`）。
- **D12** What NOT to Do：多目标、先改后写计划、跳计划、字段写散文、重复策略、超 8KB、无理由禁用核心工具、发明 middleware/tool 名（`planner-system-prompt.md:158-167`）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 准确 | `scripts/evolve_loop.sh:538-542`；`scripts/planner_acp.py:18-28` | 明确 `--system-prompt @docs/planner-system-prompt.md`，prompt 文件是 planner 的 system prompt。 |
| D2 | 部分准确 | `agent/benchmarks/evolve-planner-input-template.md:5-47,76-82` | 所列章节都存在，但标题略异（`Task Classification`、`Cross-Iteration Task Results`、`Previous Change Attribution/Verdict`、`Current Harness Files`），且 Current Harness 只给路径让 planner 自己 `read`，**不是内嵌全文**，与文档第 18-19 行说法不同。 |
| D3 | 部分准确 | `scripts/planner_acp_filter.py:308-330,464-473`；`scripts/evolve_loop.sh:594-601` | 只有「既无 Change Plan 又无 tool edits」时才 fail-loud；有 tool edits 会合成 plan + `extraction_warning`。常量实际为 **`PLANNER_PROTOCOL_VIOLATION`**（带 `PLANNER_`），文档写 `PROTOCOL_VIOLATION`。 |
| D4 | 与代码冲突 | `scripts/planner_acp_filter.py:308-330,464-473` | 解析器在 planner 结束后从 assistant 文本**事后抽取**，还专门支持 "post-hoc summary blocks planner may write after tool edits"（`:314-316`）；没有先发计划再调用 edit 的顺序校验。 |
| D5 | 部分准确 | `scripts/planner_acp_filter.py:312-330,459-473`；`scripts/evolve_loop.sh:296-306` | 5 字段是规范形式且优先解析；但解析器有 5 种兜底（含无 bold 的 `Target:`、prose summary、从 tool edits 推断），不会因格式不规范而终止；`Target: none` 需以代码 `None` 检查为准。 |
| D6 | 准确 | `scripts/evolve_loop.sh:296-306,620-623`；`agent/agent.yaml:4,19` | tool edits 与 `config.yaml`（来自 planner 的 `yaml_config`）两条路径并存；复制 config.yaml 前检查首行有效性。 |
| D7 | 部分准确 | `pkg/agentconfig/config.go:24-29,80-86`；`agent/agent.yaml:4,19` | `ThinkingLevel` 字段及六档校验、`Middlewares`/`Tools` 字段都存在；但当前 `agent/agent.yaml` 只有 `tools`/`middlewares`，**没有 thinking_level**，文档把它写成现有旋钮略超前于仓库配置。 |
| D8 | 与代码冲突 | `scripts/evolve_loop.sh:632-667` | 多目标只打印 `WARN: Planner edited N targets`，显式 `sys.exit(0)`，注释说明刻意不 fail（`set -euo pipefail` 下非零会中断后续 `accept_or_reject`）。约束只是 prompt 指令，不是强制。 |
| D9 | 仅是计划未实现 | `agent/benchmarks/evolve-planner-input-template.md:49-53`；`scripts/evolve_loop.sh` / `scripts/planner_acp_filter.py` 全文无 `8192`/`wc -c` | 输入模板把 8KB 预算和 `PROMPT_LENGTH_REPORT` 交给 planner（prompt 层约束），但代码里没有字节校验/截断；当前 `agent/system_prompt.md` + `memory.md` = 7601 + 0 bytes，尚在预算内。 |
| D10 | 准确（prompt 层） | `agent/benchmarks/evolve-planner-input-template.md:37-47`；`scripts/evolve_loop.sh:682-692` | Strategy History / Previous Change Verdict 随输入提供，attribution 结果写回历史；「不重复」是给 planner 的判断规则，无独立自动拦截。 |
| D11 | 准确（prompt 层） | `agent/benchmarks/evolve-planner-input-template.md:33-43`；`scripts/planner_acp_filter.py:455-473` | Task Stability / Attribution 输入齐备；Predicted risks 字段被解析并进入 attribution；是否「诚实」无法由代码保证。 |
| D12 | 部分准确 | `scripts/evolve_loop.sh:632-667`；`pkg/agentconfig/config.go:80-86`；`scripts/planner_acp_filter.py:459-473` | 字段散文、重复策略、8KB、核心工具禁用等只在 prompt 层要求；多目标与格式错误有代码侧兜底/仅告警，并非全部「硬禁止」。 |

## C. 代码里有、文档没写的重要行为

1. `extract_change_plan` 按 5 级策略抽取，并在结果中留下 `extraction_method`（如 `strategy_3_prose_summary`），便于区分是否规范（`scripts/planner_acp_filter.py:308-330,455-473`）。
2. 兜底合成的 plan 会填 `target='multiple'`（多于一个 tool edit）和 `extraction_warning='planner did not output formal Change Plan; predictions unavailable'`（`scripts/planner_acp_filter.py:464-473`），attribution 因此能继续跑。
3. `_with_expanded_ids(..., known_task_ids)` 会把任务 ID 扩展/规范化后写入 plan（`scripts/planner_acp_filter.py:330,462,466`）；文档只说「task ID 列表」。
4. 多目标检查还识别 `context_management.md`，但 prompt 给的 Target 枚举里没有它（`scripts/evolve_loop.sh:651-654`）。
5. `accept_or_reject` 只在 `config.yaml` 首行合法时覆盖 `agent/agent.yaml`，否则 WARN 保留现有配置（`scripts/evolve_loop.sh:296-306`）。
6. planner 结果由 `yaml_config` 转成 `artifacts/config.yaml`（`scripts/evolve_loop.sh:620-623`），对应文档 Option B 的实际落盘路径。
7. 输入模板额外提供 Historical Trends、Benchmark Evaluation Mechanics、Previous Change Verdict 等章节（`agent/benchmarks/evolve-planner-input-template.md:29-55`），文档的输入清单不完整。
8. `thinking_level` 在配置加载时做小写化 + 白名单校验，非法值直接报错（`pkg/agentconfig/config.go:80-86`）。
9. 上一轮策略的 attribution 评估在 evolve loop 中落盘（`scripts/evolve_loop.sh:682-692`），是 Strategy History 的数据源。
10. planner 进程通过 ACP JSON-RPC 调用，stdout 经 `planner_acp_filter.py` 过滤（`scripts/evolve_loop.sh:538-548`）；文档未描述承载通道。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1/D3/D4 | planner 作为 system prompt 驱动，Change Plan 抽取 + fail-loud（`scripts/evolve_loop.sh:538-548,594-601`） | 未实现：ai6 无 evolve 循环、无 planner prompt、无 `scripts/` 对应物 | 缺失 |
| D5 | 5 字段 Change Plan + 5 级兜底（`scripts/planner_acp_filter.py:308-330,464-473`） | 未实现 | 缺失 |
| D7 | `thinking_level` 六档白名单 + `middlewares`/`tools`（`pkg/agentconfig/config.go:24-29,80-86`） | config 有 `thinking: String`（JSON key `thinkingLevel`，默认 `high`），无 `thinking_level` 字段/校验（`modules/config.ta:54,141`；`docs/modules/01-config.md:24`） | 行为不同 |
| D7 | `middlewares` 与 `tools` 列表（`agent/agent.yaml:4,19`） | 有 `visible_tools`/并发配置，无 middleware 概念（`modules/config.ta:54,141`） | 行为不同 |
| D9 | 8KB prompt 预算作为 planner 指令（`planner-system-prompt.md:120-130`） | 未实现：ai6 无该预算约束或检查 | 缺失 |
| D10/D11 | Strategy History / Task Stability 输入供归因（`agent/benchmarks/evolve-planner-input-template.md:33-47`） | 未实现 | 缺失 |

## E. 建议

- **D1/D2**：纳入设计 —— 若 ai6 要做 evolve，prompt 作为 system prompt 的输入清单可复用（按模板真实章节名写）。
- **D3/D5/C1-C5**：修正后纳入 —— 用实际 `PLANNER_PROTOCOL_VIOLATION` 名称、5 级兜底和 `extraction_warning` 描述，不照抄「缺块即终止 / 先计划后编辑」。
- **D6/C6**：纳入设计 —— 两种编辑机制与 config.yaml 首行校验是可观察行为。
- **D7**：修正后纳入 —— ai6 当前用 `thinking` / `thinkingLevel`，与原版 `thinking_level` 不同；迁移前需决定命名（属有意偏离须写 `tests/ORIGIN.md`）。
- **D8**：丢弃（以代码为准）——「one target」在代码里只有 WARN，不是硬约束。
- **D9**：待定 —— prompt 层指令可保留，但不要写成「代码强制 8192」；若要强制需新设计。
- **D10/D11/D12/C7-C10**：纳入设计 —— 输入章节与 attribution 回流可复用；「不重复失败策略」等保持为 planner 指令层规则。

## F. 需要用户拍板的问题

1. ai6 是否需要 planner/evolve 能力？本主题当前全部缺失。
2. 若实现，Change Plan 是照原版做「5 级容错兜底」，还是严格拒绝非规范输出？
3. 多目标是 WARN（原版当前行为）还是 fail-loud（文档意图）？
4. 8KB prompt 预算是只写进 prompt，还是要代码强制？
5. `thinking_level` 命名沿用原版 YAML key，还是保留 ai6 的 `thinking` / `thinkingLevel` 并登记为偏离？