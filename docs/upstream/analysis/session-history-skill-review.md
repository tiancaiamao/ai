# session-history-skill-review.md 核实（原版 @ ae5b307）

> 说明：该评审（2026-09-30）指出的多处缺陷随后在原版被修复；核实以 HEAD 代码为准，区分“评审描述的事实仍成立”和“缺陷已修复”。

## A. 文档声明清单

- **D1** `search` 是纯字面量子串匹配（`strings.Contains` 小写化），不支持正则/多词 AND；`historyMatch()` 生成摘录。（`session-history-skill-review.md:39-63`）
- **D2** `search` 0 命中时 exit code 为 0，只输出 `0 match(s)`，agent 无错误信号。（`:66`）
- **D3** 当时 `SKILL.md` 只在 flag 表格里顺带写 “Literal substring search”，没有独立反直觉警告。（`:77`）
- **D4** `--max-chars` 只有 `list`（max 2000）与 `read`（max 50000）支持，`windows`/`search` 无此 flag；SKILL.md 写 “always” 与之矛盾。（`:118-135`）
- **D5** 无效 flag 的错误信息是裸 `flag provided but not defined: -max-chars` + 30 行 usage，无法区分“拼错”和“本 action 不支持”。（`:137-167`）
- **D6** `windows` 输出与 `search` 输出都以 8 位 hex id 打头，无法区分 window_id 与 entry_id；当时没有表头，`read --entry <window_id>` 只报 `not found`。建议加 `WINDOW` 列标签并在错误里带路。（`:171-262`）
- **D7** 标准流程是 `windows → list --window → read`；只有 `search`/`list` 返回 entry_id。（`:250-260`）
- **D8** `search` 会扫描 tool messages，导致 agent 自己的历史 search 输出自匹配；`--no-tool` 可抑制，但 56 次 search 只用了 1 次。（`:266-295`）
- **D9** 建议给 `HistoryItem` 加 `origin` 字段（`"agent" | "bash"`），让 `search` 默认排除 `origin=agent` 的 tool 消息。（`:312-322`）
- **D10** 时间戳由 `timestampFromMillis` 格式化，文本输出为 UTC；SKILL.md 的 UTC 警告位于第 6 节太靠后，建议加 `--local`/本地列。（`:328-363`）
- **D11** 输出完整性信号只有结尾 `N match(s)` 与 40000 字符截断标记，管道给 `head`/`grep` 会丢掉它们；建议改用 `--limit`/`--role`/`--window` 收窄。（`:365-372`）
- **D12** `windows --oldest-first` 用于找最早的压缩代次，默认 newest-first。（`:377-397`）
- **D13** 所有 action 支持 `--json`（JSONL），可配合 jq 做批量；纯文本只适合 1–2 次查询。（`:444-465`）

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 部分准确 | `pkg/session/history.go:174-212,525`；`skills/session-history/SKILL.md:44-57` | 代码事实仍准确（小写化 `strings.Contains`、无正则）；但“SKILL.md 没警告”已过时——现在有独立 `## search Matches Literal Substrings, Not Patterns` 小节与 ❌/✅ 示例。评审给出的 `historyMatch` 行号 491 已漂到 525。 |
| D2 | 准确 | `subcommand/history/actions.go:279-297`；`subcommand/history/output.go:126-134` | 0 命中走正常路径并 `return 0`，尾部输出 `0 match(s)`。 |
| D3 | 过时 | `skills/session-history/SKILL.md:44-57` | 独立警告段已存在，评审指出的文档缺口已修。 |
| D4 | 部分准确 | `subcommand/history/actions.go:78,151`；`subcommand/history/history.go:135-144`；`skills/session-history/SKILL.md:36-42` | flag 支持矩阵准确；但 SKILL.md 已改为 “`--max-chars` is accepted by `list` and `read` only”，矛盾已消除。评审给的 flag 注册行号 100-135 已漂到 actions.go。 |
| D5 | 过时 | `subcommand/history/history.go:76-91` | 错误现在会追加 `valid for '<action>': --...` 列表，不再是裸 flag 错误 + 全量 usage。 |
| D6 | 部分准确 | `pkg/session/history.go:302-308`；`subcommand/history/actions.go:56-60`；`subcommand/history/output.go:74-82` | “window_id 与 entry_id 是两种 id”仍成立；但两处缺陷已修：`windows` 先打 `WINDOW_ID` 表头，`read --entry` 命中 window id 时返回指明 `list --window` 的错误。评审给的 `history.go:157/:274` 行号已漂到 302。 |
| D7 | 准确 | `subcommand/history/actions.go:29-31,71-80,244-249`；`skills/session-history/SKILL.md:65-84` | 三个 action 的参数与 SKILL.md 的标准流程一致。 |
| D8 | 准确 | `pkg/session/history.go:354-383,454`；`subcommand/history/actions.go:248` | `searchItemsLocked` 扫所有 item（含 tool），`--no-tool` 映射为 `ExcludeTool`；自匹配机制成立。使用频率是会话统计，代码不可证，未作为声明收录。 |
| D9 | 仅是计划未实现 | `pkg/session/history.go:41-49`（`HistoryItem` 无 `Origin`）；全仓无 `origin,omitempty` | 未找到证据：没有 `origin` 字段、没有按来源默认排除。 |
| D10 | 部分准确 | `pkg/session/history.go:568-574`；`subcommand/history/output.go:77,79,81`；`skills/session-history/SKILL.md:137-139` | UTC 格式化与旧警告位置的说法准确；但 SKILL.md 现已在 Command Reference 附近给出 `(UTC)` 列标注，`--local`/本地时间列仍未实现。 |
| D11 | 准确 | `subcommand/history/output.go:16-18,126-134` | 40000 字符截断标记与 `N match(s)`/`showing x of y` 摘要都由这两个函数生成。 |
| D12 | 准确 | `subcommand/history/actions.go:31,50`；`skills/session-history/SKILL.md:35` | `--oldest-first` 映射到 `ListWindows` 的 `OldestFirst`，默认 false。 |
| D13 | 准确 | `subcommand/history/actions.go:32,80,152,249`；`subcommand/history/output.go:74-82` | 四个 action 均注册 `--json`，文本模式才打表头/摘要。 |

## C. 代码里有、文档没写的重要行为

1. `subcommand/history/history.go:64-91` — 每个 action 用**独立** `FlagSet`，错误附 `valid for '<action>'`；评审把 usage dump 当成缺陷，实际是共享 usage 的旧形态。
2. `subcommand/history/actions.go:256-258` — 未加引号的多词 query 会 `strings.Join(positional, " ")`，仍按整串字面匹配；这对“agent 心智模型”很关键。
3. `pkg/session/history.go:178-180` — query 上限 1000 rune，超过直接报错（exit 1），评审未提。
4. `pkg/session/history.go:191-207,283-288` — `TotalCount` 统计全部命中，但 `Results` 受 `boundedLimit(Limit)` 截断；摘要区分 `showing x of y`。
5. `subcommand/history/output.go:74-82` — 表头同时承担“列标签”和“UTC 标注”两个消歧职责（`WINDOW_ID` / `ENTRY_ID` / `TIMESTAMP(UTC)`）。
6. `pkg/session/history.go:182-196` — `prepareHistory()` 会确保旧窗口从 `compactions/*.jsonl` 加载，否则 search 只能看到当前窗口；这是考古能力的前提。
7. `subcommand/history/resolve.go:105` — `loadTarget` 提供 `--id` / `--session` 双入口解析（评审只在“未覆盖”里一笔带过）。
8. `skills/session-history/SKILL.md:127` — 推荐用 `grep -l '"session": ...' ~/.ai/runs/*/run.json` 绑 run↔session，这是文档新增的代码侧判据。
9. `subcommand/history/actions.go:211` — `searchValueFlags` 白名单决定哪些 flag 后面可以跟值，影响多词 query 的切分。
10. `pkg/session/history.go:454-545` — `filterHistoryItems` 与 `historyMatch` 分离：role / no-tool 过滤先做，再算摘录；顺序影响 self-match 的可见性。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1 | 字面量子串 search（`history.go:194`） | 未实现（无 `ai history`，`docs/modules/04-session.md:7` 明示“不读旧 `~/.ai/sessions/**`”） | 缺失 |
| D2 | 0 命中 exit 0（`actions.go:297`） | 未实现 | 缺失 |
| D4 | `--max-chars` 仅 list/read（`actions.go:78,151`） | 未实现 | 缺失 |
| D6 | window_id/entry_id 消歧表头与错误提示（`output.go:74`、`history.go:302`） | 未实现 | 缺失 |
| D7 | windows → list → read 流程（`actions.go:29-80`） | 未实现 | 缺失 |
| D8 | tool messages 自匹配 + `--no-tool`（`actions.go:248`） | 未实现 | 缺失 |
| D10 | 时间戳 UTC（`history.go:568-574`） | 未实现 | 缺失 |
| D11 | 40000 字符上限与完整性摘要（`output.go:16-18,126`） | 未实现（ai6 的向量输出无对应全局截断门） | 缺失 |
| D12 | `windows --oldest-first`（`actions.go:31`） | 未实现 | 缺失 |
| D13 | `--json` JSONL + jq（`actions.go:32,80,152,249`） | 未实现 | 缺失 |
| C7 | 压缩后从 `compactions/*.jsonl` 召回旧消息（`history.go:182-196`） | `docs/modules/05-context.md:48` 明确“被压缩的原始消息一条都不在（history 不可召回）” | 行为不同（有意偏离） |

## E. 建议

- **只作背景**：整篇评审——ai6 已明确把 history 检索排除在 session/context 职责之外（`docs/modules/04-session.md:7`、`docs/modules/05-context.md:7`），上述 CLI 细节不构成 ai6 行为标准。
- **修正后纳入**（仅若未来加 history 前端）：把“输出有界 + 结尾完整性标记 + 列标签消歧 + UTC 标注”作为通用 CLI 约束，取自 `output.go:16-18,74-82,126-134`，而不是照抄已修复的缺陷列表。
- **修正后纳入**（仅若未来加 history 前端）：字面量 search 语义与非零/零命中的退出码约定，取自 `history.go:194` 与 `actions.go:279-297`。
- **丢弃**：`origin` 字段、`--local` 时间戳列（原版均未实现）；R1/R2/R3/R5 的“缺陷”描述（原版已修）。
- **纳入设计（作为有意偏离记录）**：压缩后 history 不可召回（`docs/modules/05-context.md:48`）与原版 `compactions/*.jsonl` 可召回的差异，需写进 `tests/ORIGIN.md`。

## F. 需要用户拍板的问题

1. ai6 是否确认永久不做 `ai history` / session-history skill（即“compact 后不可召回”是最终行为而非阶段性缺口）？
2. 如果保留不可召回，是否需要在用户提示里说明“压缩后细节不可检索”，避免 agent 沿用原版考古工作流？
3. 若未来引入 history 前端，是否要求先满足原版已修的四项（表头消歧、window-id 错误带路、flag 错误列出合法项、UTC 标注）？
4. 原版已修但 ai6 未实现的有界输出（40000 字符上限）是否应该成为 ai6 所有 CLI 输出的通用规则？