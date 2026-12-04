# README.md（docs/upstream/top）核实（原版 @ ae5b307）

## A. 文档声明清单

- **D1** `docs/README.md` 是文档索引：Live Docs 表列出「描述当前代码、必须保持同步」的文档，变更触及对应代码区时要核对（`README.md:3-8`）。
- **D2** Live Docs 覆盖清单：根目录 README（CLI/config/tools/env）、architecture、rpc-protocol、session-format、design-history-cli、context-management、test-strategy、skill-progressive-disclosure、simplification-notes、ai-agent-control、agent-harness-evolution、evolve-directions、evolve-output-spec、planner-system-prompt、`../pkg/*/README.md`（`README.md:12-26`）。
- **D3** `session-format.md` 覆盖 JSONL entry 类型、session 布局、lazy loading（`README.md:15`）。
- **D4** `design-history-cli.md` 覆盖 `ai history` 只读查询层与输出合同（`README.md:16`）。
- **D5** `skill-progressive-disclosure.md` 覆盖 skill ranking、topN 选择、`find_skill` 发现（`README.md:19`）。
- **D6** `context-management.md` 覆盖 compaction、LLMDecide、token estimation（`README.md:17`）。
- **D7** `planner-system-prompt.md` 是 evolve planner 的 system prompt，prompt 改动时要更新文档（`README.md:25`）。
- **D8** `simplification-notes.md` 是被否决/暂缓候选的 append-only 日志（`README.md:20`）。
- **D9** ADR 表：001 Accepted、004 Accepted（`README.md:43-46`）。
- **D10** ADR 表：002 Superseded（workflow system removed）、003 Superseded（bridge-per-agent architecture）（`README.md:44-45`）。
- **D11** Design Notes 与 Archive：design notes 与实现分离以免过时；archive 不再维护、仅供背景阅读（`README.md:28-35,48-50`）。
- **D12** `../pkg/*/README.md` 覆盖包级 API、类型、关键文件（`README.md:26`）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 准确 | `docs/README.md:3-8`；`docs/simplification-notes.md:26-32` | 索引与「变更时核对」流程存在；表中 15 项文档文件全部存在（已逐个核对）。 |
| D2 | 准确 | `cmd/ai/usage.go:8-11`；`README.md:13,94,119,160`；`pkg/protocol/acp.go:232-251`；`scripts/evolve_loop.sh:538-548` | 各行覆盖区均能在代码中定位；`pkg/` 下有 22 个 `README.md`。 |
| D3 | 准确 | `pkg/session/entries.go:20-24,51-67`；`pkg/session/lazy.go:190-193` | entry 类型、snapshot 字段、lazy 解析均实（内容准确性另见 design-history-cli 分析）。 |
| D4 | 准确 | `cmd/ai/main.go:46-47`；`subcommand/history/history.go:23-34`；`pkg/session/history.go:13-28` | `ai history` 四 action 与有界常量均在代码中。 |
| D5 | 准确 | `pkg/skill/stats.go:42`；`pkg/skill/formatter.go:14-17`；`pkg/tools/find_skill.go:19-34` | 文档确实覆盖 ranking/topN/find_skill 三块；但**文档内容与代码有冲突**（topN 7 vs 10），见 skill 专项分析 D9/D13。 |
| D6 | 准确 | `pkg/compact/compact.go:37-44,59-90,145` | `LLMDecide` 配置与默认阈值存在，compaction 策略与 token 估计相关。 |
| D7 | 准确 | `scripts/evolve_loop.sh:538-542`；`scripts/planner_acp.py:18,27-28` | `docs/planner-system-prompt.md` 被当作运行时 system prompt 加载，属真实「live doc」。 |
| D8 | 部分准确 | `docs/simplification-notes.md:7-21,26-32`；`.agents/skills/reclaim-entropy/SKILL.md:115-120` | append-only 格式与 skill 规则一致；无代码消费/强制，纯流程文件。 |
| D9 | 准确 | `docs/adr/001-rpc-first-design.md:3`；`docs/adr/004-agents-instruction-loading.md:3` | 两份 ADR 自身状态均为 Accepted。 |
| D10 | 部分准确 | `docs/adr/002-code-driven-workflow.md:3`；`docs/adr/003-tmux-subagent.md:3`；`CHANGELOG.md:841-845` | README 表标 Superseded；ADR 文件本体仍写 `**Status:** Accepted`。`CHANGELOG.md:841` 记录 bridge-per-agent 架构取代 tmux，语义上支持 003 的 Superseded；但索引与 ADR 状态不一致，需人工订正。 |
| D11 | 部分准确 | `docs/archive/README.md:12`；`docs/adr/004-agents-instruction-loading.md:15,29` | archive 文件存在且含更正说明；「不维护」是流程约定，无代码证据。 |
| D12 | 准确 | `pkg/*/README.md`（22 个文件）；`pkg/session/entries.go:20-24`；`pkg/compact/compact.go:37-44` | 包级 README 覆盖 API/类型/关键文件的对应关系成立。 |

## C. 代码里有、文档没写的重要行为

1. CLI 入口极薄：`cmd/ai/main.go:38-50` 只做子命令分派，`history` 等逻辑在 `subcommand/`，RPC 装配在 `pkg/app/rpc_setup.go`（README 的 architecture 索引未指出这一层位置）。
2. `docs/planner-system-prompt.md` 不只是「文档」：它是 planner 进程的 system prompt 实参（`scripts/evolve_loop.sh:540`），改它等于改运行时行为；README 的「When to Update」措辞没有体现这一点。
3. README 声明 Live Docs 与代码同步，但至少 `skill-progressive-disclosure.md` 的 topN=7 / 冷启动上限 24 与代码 `DefaultTopN=10`（`pkg/skill/stats.go:42`；`pkg/skill/formatter.go:51`）冲突——索引只保证「文件在」，不保证「内容同步」。
4. ADR 表与 ADR 本体状态不一致（`README.md:44-45` vs `docs/adr/002-code-driven-workflow.md:3`、`docs/adr/003-tmux-subagent.md:3`）。
5. `docs/archive/README.md:12` 对 CacheMode 条目附带「已在 b28a112 移除」的更正，说明 archive 并非完全无维护提示。
6. `docs/simplification-notes.md` 没有任何代码读取者（全仓 grep 仅在 skill/文档中出现），是纯人类流程文件。
7. `cmd/ai/main.go:46-47` 的子命令注册是 `history` 存在的唯一代码锚点；文档表把它列为「Live Doc」但 ai6 侧已 deferred（`docs/design.md:378`）。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1/D2 | `docs/README.md` Live Docs 表 + ADR + Archive 三段式索引（`README.md:7-50`） | ai6 用 `docs/modules/README.md:1-40` 的模块索引（职责/边界/契约/规则/向量），无 Live Docs / ADR / Archive 结构 | 行为不同 |
| D3 | session-format 覆盖 entry 树 + snapshot（`pkg/session/entries.go:20-24`） | ai6 用 WAL/apply/snapshot（`docs/modules/README.md:26`；`modules/session.ta`），schema 不同 | 行为不同 |
| D4 | `ai history` Live Doc + CLI（`cmd/ai/main.go:46-47`） | 明确 deferred（`docs/design.md:378,513`） | 缺失 |
| D5 | skill ranking/topN/find_skill 文档（`README.md:19`） | ai6 有 `modules/tools/skills.ta:111-139`，对应模块文档 `docs/modules/03-tools.md`；无 stats/ranking 文档 | 行为不同 |
| D7 | planner prompt 是运行时输入（`scripts/evolve_loop.sh:540`） | 未实现：ai6 无 evolve/planner 文件 | 缺失 |
| D8 | append-only simplification log + entropy skill（`.agents/skills/reclaim-entropy/SKILL.md:115-120`） | 未实现 | 缺失 |
| D9/D10 | ADR 四篇（`docs/adr/001-004`） | 无 ADR 目录；偏离改记在 `tests/ORIGIN.md` | 行为不同 |

## E. 建议

- **D1/D2/D9**：纳入设计 —— ai6 的 `docs/modules/README.md` 已是等价索引层；可补一份「原版文档→ai6 模块」映射，不必复制 Live Docs 表结构。
- **D3/D5/D6/C3**：修正后纳入 —— 若引用原版文档作为锚点，必须附上本批次 D 报告的冲突项（topN、ADR 状态等），不要直接照抄。
- **D4/D7/D8**：待定 —— 分别对应已 deferred 的 `ai history`、未实现的 planner、未实现的 entropy 流程，需用户决定是否解禁。
- **D10/C4**：丢弃（以代码为准）—— ADR 状态以 ADR 文件本体为准，README 表格的 Superseded 标注需人工订正，不能作为行为依据。
- **D11/C5-C7**：纳入设计 —— archive 更正说明、无代码消费者、薄 CLI 入口等事实对 ai6 文档组织有参考价值。

## F. 需要用户拍板的问题

1. ai6 是否沿用 `docs/modules/README.md` 的模块索引，还是另建 Live Docs / ADR / Archive 结构？
2. 对已 deferred 的 `ai history`、planner、entropy 日志，是否在本批次之后解禁？
3. 引用原版文档作锚点时，是否允许保留与代码冲突的内容（如 topN=7）并在 `tests/ORIGIN.md` 标注，还是一律以代码值覆盖？
4. ADR 状态冲突是否需要交还上游修正，还是只在 ai6 分析报告中记录？
5. 是否需要把「原版文档 → ai6 模块」的映射表写成独立文档，还是并入 `tests/ORIGIN.md`？