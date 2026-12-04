# adr-003-tmux-subagent.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- **D1** 决策：选 Tmux session 做 subagent 隔离（`003-tmux-subagent.md:19`）。
- **D2** 理由：可 `tmux attach -t <session>` 调试、捕获完整终端输出（含颜色）、实时监控、可整树 kill（`:25-29`）。
- **D3** 理由：轻量、启动约 2–3 秒、单命令启动、**完成时自动清理**（`:31-35`），Positive 再次强调自动清理（`:122`）。
- **D4** 输出捕获：捕获全部 stdout/stderr、保留颜色/格式、可重定向到文件、可用 `tmux capture-pane` 快照（`:42-47`）。
- **D5** 用法：`SESSION=$(start_subagent @reviewer.md "...")` → `tmux_wait.sh $SESSION $OUTPUT_FILE 600` → `cat $OUTPUT_FILE`（`:48-60`）。
- **D6** 缺点：依赖 tmux 安装、启动开销、Windows 支持有限、需清理 session/可能泄漏（`:62-79`）。
- **D7** 关键函数：`start_subagent` 建 session 并返回 ID；`tmux_wait.sh` 轮询完成、捕获输出、超时处理；Cleanup 在超时/完成时 kill session 并清 stale session（`:141-157`）。
- **D8** session 命名：`subagent_<timestamp>_<short_hash>`（`:159-163`）。
- **D9** 输出捕获命令：`tmux capture-pane -t $SESSION -S - -E - > $OUTPUT_FILE`（`:165-170`）。
- **D10** 健康检查：定期 kill 超过 1 小时的 stale session（`:172-178`）。
- **D11** 并行用法：`wait_all_sessions $SESSION1 $SESSION2 $SESSION3`（`:204-214`）。
- **D12** 排障：`tmux list-sessions | grep subagent_` 找泄漏 session（`:216-226`）。
- **D13** 缓解措施：Windows graceful fallback 到独立进程（`:133-139`）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 部分准确 | `skills/subagent/SKILL.md:78,87,94`；`skills/tmux/bin/tmux_wait.sh:2` | tmux 确实被使用，但角色是**在 tmux 里后台跑 `ai serve`**，不是由代码创建隔离 session 的 primitive。 |
| D2 | 准确 | `skills/subagent/SKILL.md:78,199`；`skills/tmux/bin/tmux_wait.sh:73-75` | attach 调试与 pane 快照能力成立。 |
| D3 | 与代码冲突 | `skills/subagent/SKILL.md:87,235`；`skills/tmux/bin/tmux_wait.sh:69-75` | “完成时自动清理”已被实测推翻：`ai serve` 加 `--max-turns` 也不退出；“2–3 秒启动”无代码可证，未作声明收录。 |
| D4 | 部分准确 | `skills/tmux/bin/tmux_wait.sh:73-75`；`skills/subagent/SKILL.md:150` | capture-pane 存在，但只用于探测完成标记；主结果走 `--id-file`，因为 capture-pane 依赖 pane 首行格式、不稳定。 |
| D5 | 部分准确 | `skills/tmux/bin/tmux_wait.sh:5`；`skills/subagent/SKILL.md:87-113` | `tmux_wait.sh <session> <output> <timeout>` 三参数形态仍在使用；`start_subagent` 函数不存在，实际是 `tmux new-session -d` + `ai serve --id-file`。 |
| D6 | 部分准确 | `skills/subagent/SKILL.md:87,235-258` | 依赖与泄漏风险准确（实测过 ~20 session + 29 serve 进程）；“自动清理”部分与 D3 同样被推翻。 |
| D7 | 部分准确 | `skills/tmux/bin/tmux_wait.sh:5-18,69-75,84`；`skills/subagent/SKILL.md:235-258` | wait 脚本及其 kill-on-fail 参数存在；`start_subagent` 不存在；清理是**人工 recipe**（kill tmux + pkill + 验证），不是自动。 |
| D8 | 与代码冲突 | `skills/subagent/SKILL.md:94,156` | 现行命名强制 `agent-$RUN_ID-*`，并要求包含 `$RUN_ID` 避免跨 agent 冲突；无 `subagent_<timestamp>_<hash>`。 |
| D9 | 部分准确 | `skills/tmux/bin/tmux_wait.sh:73-75`；`skills/subagent/SKILL.md:150` | 实际是 `capture-pane -p -S -20` 探测标记，不是 `-S - -E -` 全量落盘；全量捕获被 `--id-file` 取代。 |
| D10 | 仅是计划未实现 | 未找到证据（无 stale-session 定时清理脚本；`tmux_wait.sh:10-12` 只有单次 timeout） | 健康检查/1 小时策略未落地。 |
| D11 | 仅是计划未实现 | 未找到证据（无 `wait_all_sessions` 函数；`skills/subagent/SKILL.md:235-243` 用逐 ID 循环） | 并行等待函数未落地。 |
| D12 | 与代码冲突 | `skills/subagent/SKILL.md:245` | 清理用 `grep "^agent-$RUN_ID-"`，不是 `grep subagent_`。 |
| D13 | 仅是计划未实现 | 未找到证据（`skills/subagent/SKILL.md` 无 Windows fallback 说明） | 未找到 Windows 独立进程回退实现或文档。 |

## C. 代码里有、文档没写的重要行为

1. `skills/subagent/SKILL.md:3,10` — 该 skill 是子 agent 操作的**唯一权威参考**，其他 skill 不得重复定义 spawn/watch/kill。
2. `skills/subagent/SKILL.md:40-43` — `RUN_ID` 从 `runtime_state` 读取，所有命名/清理都基于它。
3. `skills/subagent/SKILL.md:113,152-154` — 子 agent ID 追加到 `~/.ai/runs/$RUN_ID/subagent`；清理只按该文件记录进行，避免误杀其他 agent。
4. `skills/subagent/SKILL.md:87` — 实测结论：`--max-turns` 只限对话轮数，不限进程生命周期；`agent_end` 不等于进程退出。
5. `skills/subagent/SKILL.md:150` — `--id-file` 优于 capture-pane，因后者依赖第一行输出格式、有时不稳定。
6. `skills/tmux/bin/tmux_wait.sh:5-18` — 5 个参数、4 个退出码（0 完成 / 1 超时 / 2 参数错 / 3 意外退出），ADR 只写了三参数形态。
7. `skills/tmux/bin/tmux_wait.sh:69-75,111-117` — 双重完成检测：pane 里的结束标记 **或** `${OUTPUT_FILE}.done` 文件；完成后删除 `.done` 标记。
8. `skills/tmux/bin/tmux_wait.sh:84` — 第 5 个参数 `kill-on-fail` 可在超时/意外退出时 kill session（默认 0，即不 kill）。
9. `skills/subagent/SKILL.md:235-258` — 两步清理：先 `ai kill --id` 逐个杀，再按 `agent-$RUN_ID-` 前缀 kill tmux，最后 `pkill -f "id-file /tmp/agent-$RUN_ID-"`；**必须验证进程数归零**，仅 session 归零不算完成。
10. `skills/subagent/SKILL.md:80` — 长 prompt 要用 `--input-file`，内联 `--input` 在 tmux 里易因 quoting 导致 serve 立即退出。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1 | tmux 作为 subagent 运行载体（`SKILL.md:78`） | `docs/modules/07-ctl-subagent.md:5` 明示“不创建/杀 tmux session”，调用方自己的 tmux 属 shell 层 | 行为不同（有意） |
| D3 | ADR 声称自动清理（`adr/003:35`） | `docs/modules/07-ctl-subagent.md:65` 只有 `kill <id>` 按 PID 清理；原版实际也是人工清理（`SKILL.md:235`） | 一致（原版 ADR 描述失实） |
| D4 | ADR 声称 capture-pane 全量捕获（`adr/003:169`） | 未实现（`docs/modules/07-ctl-subagent.md:14-16` 用事件流 + id-file） | 缺失（与原版现行做法一致） |
| D5 | `tmux_wait.sh <session> <output> <timeout>`（`tmux_wait.sh:5`） | 未实现（ai6 用 `watch --follow`、`send --wait`，`docs/modules/07-ctl-subagent.md:40-41`） | 行为不同 |
| D7 | `start_subagent` 函数（不存在） | 未实现 | 一致 |
| D8 | `subagent_<timestamp>_<hash>` 命名（不存在） | `agent-$RUN_ID-*` 命名（`AGENTS.md` 纪律 + `SKILL.md:94` 原版现行约定） | 行为不同（ADR 文本失实） |
| D9 | `capture-pane -S - -E -` 全量落盘（不存在） | 未实现 | 一致 |
| D10 | stale session >1h 自动 kill（`adr/003:175`） | 未实现（ai6 无 session 泄漏面） | 缺失 |
| D11 | `wait_all_sessions`（不存在） | 未实现（`docs/modules/07-ctl-subagent.md:44-45` 只有 slot 上限） | 一致 |
| C3 | 子 agent ID 落 `~/.ai/runs/$RUN_ID/subagent` | `docs/modules/07-ctl-subagent.md:63` 用 `~/.ai6/runs/<id>/registry.json` | 行为不同（路径/结构） |
| C9 | kill 后须验证进程归零 | `docs/modules/07-ctl-subagent.md:18` 断言 kill 后 PID 不存在 | 一致（要求相同） |
| C4 | 并发 ≤5（`AGENTS.md`） | `docs/modules/07-ctl-subagent.md:58,69` acquire_slot 上限 5 | 一致 |

## E. 建议

- **纳入设计**：`ai serve` 长驻、`--max-turns` 不终止进程、清理必须显式且按 `$RUN_ID` 限定范围——`skills/subagent/SKILL.md:87,235-258`；ai6 已用 PID kill 表达（`docs/modules/07-ctl-subagent.md:65`）。
- **纳入设计**：子 agent ID 落盘以便精确清理、并发上限 5、清理后验证进程归零（`skills/subagent/SKILL.md:113`、`docs/modules/07-ctl-subagent.md:58,65`）。
- **修正后纳入**：ADR 的“tmux 隔离”应改写为“调用方在 tmux 里后台运行 serve；ctl 层只管 socket + PID，不创建/杀 tmux session”，与 `docs/modules/07-ctl-subagent.md:5,64` 对齐。
- **只作背景**：tmux 跨平台/启动耗时/Docker vs goroutine 的取舍论证；不构成 ai6 行为。
- **丢弃**：`start_subagent`、`wait_all_sessions`、`subagent_<timestamp>_<hash>`、`capture-pane` 全量捕获、stale-session 自动清理、Windows fallback——均无实现证据，且与 ai6 架构冲突。

## F. 需要用户拍板的问题

1. ai6 是否确认 ctl 层永远不创建/杀 tmux session（把 tmux 严格限定为调用方 shell 层）？
2. 子 agent 命名是否统一为 `agent-$RUN_ID-*`（原版现行约定）并写进 ai6 设计文档，而不沿用 ADR 的 `subagent_<timestamp>_<hash>`？
3. ai6 registry 用 `~/.ai6/runs/<id>/registry.json` 替代原版 `~/.ai/runs/$RUN_ID/subagent` + id-file，是否接受这个有意偏离并记录来源？
4. 原版“清理后必须验证进程归零”的要求，是否要在 ai6 的 L3 smoke（`make test-smoke`）里新增断言？
5. 是否需要把原版 `tmux_wait.sh` 的完成标记/`.done` 双检测语义映射到 ai6 的 `watch` 事件回放（避免 `send --wait` 漏事件）？