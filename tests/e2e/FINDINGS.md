# E2E 观察式测试 — 发现清单（G-S1 debate 场景 / 第 1 轮）

- 时间：2026-11-26 23:53 — 2026-11-27 00:xx（未结束前持续追加）
- 被测：`ai6/bin/ai`（tavm 跑 build/ai6.tabc），HOME 沙箱 `~/.ai6`
- 场景：G-S1 debate 技能（judge=`g-s1-debate-235334`，model `opencode/hy4-flash-free`，role=coder）
- 观察方式：orchestrator 本人充当测试 agent——`bin/ai serve/send/watch/kill` + 实时读 WAL / run 目录 / 进程 / registry
- 记录纪律：每条=场景/面/预期（原版锚点）/实际（命令+证据）/初判。**初判只是候选**，定夺在用户。

> 状态：**G-S1 首轮已收尾**（见文末「场景结果摘要」与「收尾核对」）。

---

## F-GS1-1 `ai serve --help` 不打印 usage，直接启动长驻 server（P0 候选）

- **面**：A1（help）/ A2（serve flags）
- **预期（原版锚点）**：`ai serve --help`（及任意子命令 `--help`）打印该子命令 usage 并退出 0；flag 解析走 flagset，`--help` 是标准旗标。锚点：`/Users/genius/project/ai/cmd`、`/Users/genius/project/ai/subcommand/*`。
- **实际**：23:54:0x judge 执行 `bin/ai serve --help 2>&1 | head -80`，**管道挂死 3+ 分钟**；复现确认它真的起了 server（`ps` 可见 `tavm ... serve --help` 长驻，pid 10876，socket 127.0.0.1:36003，registry 登记 `a1795708482379-2` running）。源码：`src/main.ta` 顶层 `route` 只处理 `cmd == "--help"`（第一位置参数），`real_serve` →`read_flags` 对子命令内的 `--help` 无任何处理，直接走启动分支。
- **证据**：进程链 `9318(judge tavm serve) → 10865(sh -c "…serve --help | head -80") → 10876(tavm serve --help)`；kill 10876 后管道才 EOF、judge 的 bash 工具立即返回（WAL seq 23→27）。
- **初判**：**bug（P0）**。子命令 `--help` 语义整体缺失（不止 serve，需逐一核对 watch/send/kill/ls/acp）。次生影响：孤儿 server 占 registry、占端口；agent 被误导进死锁。

## F-GS1-2 bash 工具在命令挂死时超时不生效（P0 候选）

- **面**：A2（bash 工具语义）/ B9（进程管理）
- **预期（原版锚点）**：`bash` 工具默认 timeout 120s，超时**硬杀进程组**并返回 ok:false + timeout 文本（ai6 既有向量 `tools/bash/timeout` 断言 `sleep 10, timeout=1` → ok:false timeout）。
- **实际**：上述 `serve --help | head -80` 挂死 **>5 分钟**（23:54:06 → 23:59+ 我人工 kill 10876 才结束），远超 120s，超时未触发、未硬杀。`ps -o pid,pgid,stat` 显示 sh/tavm/head 的 PGID 全是 9318（judge 自身进程组）——工具起子进程**未建独立进程组**（setpgid），若真按 PGID 硬杀会误杀宿主，故超时保护在此形态下实际不存在。
- **证据**：`ps -o pid,pgid,stat -p 10865,10876,10877` → PGID 均 9318，S+；judge WAL seq 23→27 的时间差 = 我 kill 的时刻，非超时时刻。
- **初判**：**bug（P0）候选**。修复方向（供参考，不锁）：bash 子进程独立进程组 + 超时 kill 该组；或读循环加 deadline 并选择性任务终止。需补一个「管道挂死」向量。

## F-GS1-3 `serve --id-file <显式路径>` 的 run 对 `--id` 系操作链整体不可见（P0 候选）

- **面**：A5（send/watch/kill 的 id 解析）/ B6（run 目录产物）/ 孙 agent 编排全流程
- **预期（原版锚点）**：原版每个 run 目录终身有 `run.json`（meta），`--id-file` 只是「就绪信号」的额外副本；任何 `ai send --id X` / `ai kill X` / `ai ls` 都能按 id 找到 run。
- **实际**：judge 按技能书用 `serve --id X --id-file /tmp/debate/X.id` spawn 后：
  - `send --id X` → `ai: bad id file: ~/.ai6/runs/X/id.json`（EXIT=2，**两次**）；`~/.ai6/runs/X/id.json` **不存在**（id 文件只写显式路径）。
  - `kill --id X`（与位置参数形式）→ **EXIT=2，零动作**（不发 shutdown、不 mark stopped）；且 `real_kill` **根本不读 `--id-file`**——kill 对该形态 run 无任何可用入口。judge 最终靠 `cp /tmp/debate/X.id → ~/.ai6/runs/X/id.json` 后 kill 才成功（退出码 0，报 `No such process` 无害）。
  - 源码：`main.ta real_serve_started` 在 `supplied_file>0` 时不再补默认 `--id-file`；`real_send/real_watch` 只按 `explicit(空)→~/.ai6/runs/<id>/id.json` 解析；`modules/ctl/kill.ta run()` 读 `runs/<id>/id.json` 解析失败直接 `return 2`。
- **证据**：judge WAL seq 85（send 两次 bad id file）、seq 125（kill 双方 EXIT=2 + `ls` 显示 stale）；judge 总结原文「将 id 文件复制到默认路径后重跑…退出码 0」。
- **初判**：**设计缺口（P0 候选）**。这是 spawn 子 agent 的标准手顺（技能书用 --id-file 做就绪握手）→ 整条 send/watch/kill 链断裂，用户唯一出路是手工 cp 文件或 tmux kill。修法待定夺：serve 始终也写 `runs/<id>/id.json`（我倾向，等价原版 run.json）；kill 增加 `--id-file` 支持；`bad id file` 文案列出尝试路径。

## F-GS1-4 `send --wait` / `watch --follow` 在 CLI 层硬编码 60s 上限且静默退出（P0 候选，证据最硬）

- **面**：A5（send --wait）/ A4（watch --follow）/ B1（TurnEnd 可观测）
- **预期（原版锚点）**：
  - `send --wait --timeout` 默认 **4m**，`0 = unlimited`；超时 stderr 明确提示 `--- timeout after %s: agent's turn is STILL IN FLIGHT, the response above is INCOMPLETE ---` 并建议 `ai watch --id X --follow --pretty --timeout …` 续接（`/Users/genius/project/ai/subcommand/send/send.go:24,101-147`）。
  - `watch --follow --timeout` 默认 **10m**（`defaultFollowWatchTimeout`），`0 = 无限制`（`/Users/genius/project/ai/subcommand/run/watch_model.go:413`）。
- **实际**：
  1. `src/main.ta` 的 `wait_send(pid, 60000)` / `wait_done(pid, 60000)` 把**两条命令的客户端等待都硬编码为 60s**，到点 exit 2、静默、不断言 turn 仍在飞。
  2. `real_send` **从不读取 `--timeout`**（flags 解析器接受该旗标 → 静默忽略）；`real_watch` 读取但只用于 arm client actor 的 tick，60s 的 wait_done 上限先到 → **`--timeout 4m` 也不生效**。
  3. 无 `--timeout` 时（原版= unlimited/10m），60s 后流中断；judge 完全失明（stderr 空）。
- **证据**：
  - 首轮 `send --wait`（23:53:38 起）→ `/tmp/g-s1.ndjson` 流止于 23:54:42（**64s**），断点 3 个并发 ToolStart，`/tmp/g-s1-send.err` 空；连接 lsof 呈 CLOSED。
  - 我方 `watch --id … --follow --pretty`（00:00:56 起）→ `/tmp/g-s1-watch.log` 止于 00:02（**~60s**），同一判官回合仍在跑（WAL 持续追加）。
  - judge 自建重试循环 `watch --id g-s1-opposer --id-file … --follow --pretty --timeout 4m`（judge WAL seq 99 `EXIT=2`；`/tmp/debate/watch-g-s1-opposer-000140.log` **4.2MB**，其中 `"seq":1..5` 各出现 **7 次** = 7 轮重放、`TurnEnd` 计数 **0**）——60s 上限吞了 `--timeout 4m`，且每次重连 fromSeq=1 全量重放，判官被迫 7 轮拿重复流。
- **初判**：**bug（P0）**，三处：① 60s 上限 vs 原版 4m/10m（且 0=unlimited 不可达）；② `send --timeout` 旗标被吞（解析器接受、handler 不读）；③ 超时静默——原版 STILL IN FLIGHT 文案必须补齐；④ 重连重放（fromSeq 默认 1）在长回合下产生 O(n²) 输出与判官困惑（可用 fromSeq=lastSeq+1，或原版语义核对）。

## F-GS1-5 registry 状态失真：进程已死仍 `running`，无终态细分（P1 候选）

- **面**：B6（run 可观测性）/ A6（kill 后状态）
- **预期（原版锚点）**：run 生命周期有终态（done/failed/killed），`ai ls` 能区分 running 与历史 run；进程消失后不会长期显示 running。
- **实际**：`~/.ai6/runs/registry.json` 值只有 `running/stopped` 两态、无 `finished_at`；孤儿 `a1795708482379-2`（serve --help 事故）与 `a1795708656945-2` 进程早已不存在，**收尾核对时仍 `running`**（无法经 kill 修复——见 F-GS1-3：无 id.json → kill exit 2）；两个辩论孙 run 在进程死亡后 registry 也保持 `running`，直到 judge 手工 cp id.json 再 kill 才变 `stopped`。另 `ai ls` 会独立算「stale」（pid 探活）并在展示层显示 `stale`——**registry 文件值（running）与 ls 展示（stale）不一致**。
- **证据**：`cat ~/.ai6/runs/registry.json`（收尾时 `a1795708482379-2/a1795708656945-2: running` 且无进程）；`ls` 输出 `g-s1-opposer-000140 stale`；judge WAL seq 125。
- **初判**：**设计缺口（P1）**，是否补终态由用户定；至少 kill 路径修好后应即时置 stopped，且 ls 的判活结果应回写 registry（或去掉 registry 的 running 冗余）。

## F-GS1-6 WAL 中 toolCall.arguments 恒为 null（P1，可观测性断链）

- **面**：B1（WAL 回放）/ B3（工具可观测）
- **预期（原版锚点）**：原版 session 持久化中含完整 tool_call 参数（parentId 树里 assistant 消息的 function.arguments 原样保留），回放能还原「模型给工具传了什么」。
- **实际**：`~/.ai6/sessions/a1795708415194-0/messages.jsonl` 中全部 assistant 消息的 `toolCalls[].arguments` 为 `null`（judge 6+ 次 find_skill/read/bash 调用参数全丢失），尽管工具执行效果正常（搜索结果、读取内容都在 tool result 中）。WAL 为扁平 `{seq,type,ts,payload}` 序列，非原版 parentId 树。
- **证据**：`python3` 遍历 WAL payload.toolCalls 字段 → 全 null（多轮抽验）。
- **初判**：**bug（P1）**。WAL 是对账/调试的唯一凭据，参数丢失使「agent 为什么这样调」不可复盘。

## F-GS1-7 技能文档与 find_skill 工具契约不一致（P2）

- **面**：A?（技能加载链路）/ C5（context 装配）
- **预期（原版锚点）**：技能书里的调用示例可在工具 schema 下直接成功。
- **实际**：debate/subagent 等 `~/.ai/skills/*/SKILL.md` 教 `find_skill(name="X", load=true)`，ai6 工具报 `query parameter is required`（WAL seq 3/7）；模型试错 2 次才换 query 形态。技能文档是跨版本共享资产（原版与 ai6 共用 `~/.ai/skills`），ai6 侧 schema 与文档脱节即误导新模型。
- **证据**：WAL seq 3/7 tool result 报错文本；SKILL.md 原文。
- **初判**：**偏离（P2）**。二选一：工具侧兼容 `name=` 参数；或更新技能文档（影响原版，需用户定夺）。

## F-GS1-8 run/session 目录产物稀薄（P2，可观测性）

- **面**：B6（run 目录）/ B1（session 目录）
- **实际**：`~/.ai6/runs/<id>/` 只有 `id.json`（createdAt/id/name/pid/role/socket）；无 run.json / events.jsonl / error.log / trace.jsonl（原版 run 目录有 run.json+events 等）。session 目录名 `a<epochms>-0`（如 `a1795708415194-0`），无 cwd slug/uuid，与 run id 无显式映射字段。
- **初判**：**设计缺口（P2）**。观察面 B6 基本无法按 run 回溯（trace 缺失见 F-GS1-13）。

## F-GS1-9 观察：spawn 的辩论 agent 探索无预算，回合不收敛（提示词设计教训，非 ai6 bug）

- **面**：C5（上下文生命周期）/ 孙 agent 任务书纪律
- **实际**：judge 给 proposer/opposer 的 R1 prompt 要求「read actual source code; ground every claim in specific functions…」，未给探索预算；两个免费模型孙 agent 各自连续 30+ 工具回合通读 ai6 源码（约 100+ WAL seq / 8 分钟）才写 R1；期间 debate 文件 0 字节，judge 只能 watch --follow 空等（其 send --wait 又 60s 截断，见 F-GS1-4）。R1 内容质量反而不错（15KB，带函数/行号锚点）。
- **初判**：**提示词/任务书设计教训**（写给后续场景与 subagent 纪律：任务书必须给探索预算/轮次上限或明确「限读 X 个文件」）。也提示能力缺口：agent 无 maxTurns 预算约束（默认 0 不限）。

## F-GS1-11 `kill` 对 `--id-file` 形态 run 无入口（P0 候选，与 F-GS1-3 同根）

- 单列理由：即使把 F-GS1-3 的 send/watch 修好，kill 仍缺 `--id-file` 读取——任务书要求「结束必须 ai kill 双方」（subagent 技能纪律），ai6 下该纪律**无法按文档执行**。judge 实际靠 tmux kill-session + cp id.json 双保险清场；普通用户没有记账 id-file 路径时只能 `tmux kill-server`（被禁）或 `kill -9 pid`。
- **证据**：judge WAL seq 125 `== kill positional g-s1-proposer-000140 == EXIT=2`；`kill.ta run()` 对不存在 id.json 直接 `return 2`；`real_kill` 无 `--id-file` 支持。
- **初判**：**bug（P0 候选）**。

## F-GS1-12 `--system-prompt` 旗标被静默吞掉（P1，judge 自报 + 源码核实）

- **面**：A2（serve flags）
- **预期（原版锚点）**：`--system-prompt <text>` 是 serve/run 的正式旗标（`cmd/ai/usage.go:28,37`、`subcommand/run/run.go:52`，注释「forwarded to agent」），必须生效。
- **实际**：`modules/ctl/flags.ta value_flags` 接受 `--system-prompt`，但 `src/main.ta` **没有任何 handler 读取它**（grep 仅命中 parser 列表）——传了等于没传，无警告。round-1 judge 读源码后主动发现并规避（其总结原文：「当前 ai6 二进制虽接受 `--system-prompt`，但源码中未实际接线…因此本次未使用该 flag」）。
- **证据**：`grep -rn "system-prompt" src/main.ta` → 仅 line 91（parser 白名单）；judge WAL seq 146 总结。
- **初判**：**bug（P1）**。同族风险：flags 白名单里其它旗标是否都有 handler 读取，需要一次系统核对（`--http`/`--max-turns` 等）。

## F-GS1-13 trace 落盘违反 08-trace.md 契约：全局单文件整写覆盖，多 run 互相毁灭（P0/P1 候选）

- **面**：B2（trace）/ B6（run 目录）
- **预期（设计文档契约，08-trace.md:52,56）**：「多 run 各自写自己的 `~/.ai6/runs/<id>/trace.jsonl`；**无共享文件**」「R8.1 每个 emit **追加**一行 JSON 到 trace.jsonl」。
- **实际**：
  1. `src/deps.ta:594-600` 把 trace_dir 定为**全局** `~/.ai6/traces/`，所有 run 共写同一对文件；
  2. `modules/trace/actor.ta flush_files` 每次 flush 用 `file.write` **整写**（`lib/file.c:86` `fopen(path,"wb")` = 截断覆写），非追加；flush 时机是 turn phase E；
  3. 实证：G-S1 三个 run（judge+2 孙）收尾后 `trace.jsonl` 仅 **413 行、全部 traceId=a1795708415194-1（judge，最后 flush 者）**；两个孙 run 的 trace **0 行**（其 00:18-00:19 的 flush 被 judge 00:21 的 flush 整写覆盖）。
- **初判**：**bug（P0/P1 候选）**，实现与自家设计文档直接矛盾。B2 可观测性面在多 run 场景下完全失效。

## F-GS1-10 正面观察（工作正常的面，供覆盖表打勾）

| 面 | 现象 |
|---|---|
| A6 kill | `bin/ai kill` 正常（4 个历史死 run 清理、id 文件/进程核对通过） |
| A4 watch | `watch --follow --pretty` **回放+实时跟随**正常：send 死亡后重新附着，回放 1350+ 事件并继续跟随（救场路径可行） |
| A2 spawn 纪律 | judge 最终用 tmux spawn 孙 agent（`tmux ls` 可见 g-s1-proposer/opposer 会话），id 文件落 `/tmp/debate/*.id` |
| B1 TurnEnd | 孙 agent 正常结束回合并输出文本（proposer「R1 已写入…」） |
| 技能加载 | `find_skill`（query 形态）→ load 全文 → subagent 技能链路可走通（试错后） |
| 思考流 | ThinkingDelta 事件正常（>200+ 事件/回合） |
| 工具并发 | 工具并发执行（ToolStart 并发 3 bash）正常 |

---

## G-S1 场景结果摘要（供覆盖表打勾）

- **时长**：23:53:34 — 00:21:41（约 28 分钟），judge 单轮 turn 内完成：技能加载 → 环境探索 → spawn 2 孙 → R1/R2 两轮辩论 → 裁判总结 → 清场。
- **产物**：`/tmp/debate/runtime-model-debate.md`（40921 字节，R1 正/反 + R2 正/反 + 裁判裁决「反方胜」）；登记文件 `/tmp/g-s1-subagents.log`（最终格式=每行 bare id）；WAL：judge 146 条 / proposer 109 条 / opposer 183 条。
- **判官总结要点**（agent 视角的自白，均已交叉核实）：find_skill 契约错误×1；send --id bad id file→全改显式 `--id-file`；send --wait 多次 exit 2（turn still in flight）；kill --id exit 2→cp id.json 后重跑成功；`--system-prompt` 未接线故未用；未伪造结果。
- **覆盖面**：A1/A2/A4/A5/A6、B1/B2/B6、C5 命中（均有证据）；A3/A7-A12、B3-B5/B7-B9、C1-C4/C6/C7 未覆盖（留后续场景）。

## 收尾核对

- `bin/ai kill --id g-s1-debate-235334` → EXIT=0；进程 9318 消失；`tmux ls` 无 g-s1-* 会话；`pgrep -f ai6.tabc` 空。
- registry 终态：`g-s1-debate-235334/g-s1-opposer/g-s1-proposer → stopped`（judge cp id.json 后 kill 生效）；**孤儿 `a1795708482379-2`/`a1795708656945-2` 仍 `running` 且无进程**（F-GS1-5，无法经 kill 修复）。
- trace 终态：413 行、单一 traceId（F-GS1-13）。
- 本轮未改动 ai6 源码/测试；全部发现待用户定夺后转向量或修实现。

## 发现排序建议（P0 候选，待用户定夺）

1. **F-GS1-1 `serve --help` 起 server**（P0，所有子命令 --help 缺口需一并核对）
2. **F-GS1-2 bash 超时不生效**（P0，管道挂死 = 永久卡死，无自救通道）
3. **F-GS1-4 send/watch CLI 60s 硬上限 + 静默 + --timeout 被吞/被抢先**（P0，长任务全断）
4. **F-GS1-3/F-GS1-11 --id-file 形态 run 的 send/watch/kill 全链失效**（P0，subagent 标准手顺不可用）
5. **F-GS1-13 trace 覆盖式落盘**（P0/P1，违反自家 08-trace.md 契约）
---

## 处置记录（修复轮次）

| 轮次 | 发现 | 处置 | 状态 |
|---|---|---|---|
| R1 | F-GS1-1 / 2 / 3+11 / 4 / 5 / 13 | 派 Generator 修（任务书 `/tmp/fix-r1-task.md`），6 项：子命令 help、bash 超时+进程组、registry 解析与 kill、send/watch 超时语义、trace 按 run 落盘、stale 收敛 | 门全绿；orchestrator 独立验证：项 1/3/4/5/6 通过，项 2 回归（→ F-R1-reg-1） |
| R2 | F-R1-reg-1 / F-GS5-2 / F-GS5-3 / F-GS5-4 | 任务书 `/tmp/fix-r2-task.md`：① `read_all_deadline` 的 `nil` 语义纠正 + 真杀进程组 + 2 个锁死向量 ② run id 全局唯一 + registry 并发安全（原子写/合并/每 run 文件）+ 并发起停场景 ③ 活着的 run 不得因 registry 丢条目而失联（自愈回写或 ls/kill 求并集）④ stale 清理 stderr 降噪 | 进行中 |
| — | F-GS1-6（WAL toolCall.arguments） | 待定：与 WAL schema 一起在 R2 处理 | 排队 |
| — | F-GS1-7（find_skill 契约）/ F-GS1-8（run 目录产物） | P2，随技能/文档修 | 排队 |
| — | F-GS1-9（探索无预算）/ F-GS1-12（--system-prompt 未接线） | 9 = 提示词教训；12 归 R1 项 1 的 flag 接线族（待确认） | 排队 |

**验证场景**：R1 修复后跑 **G-S5-lite（多 run 并发）**：并行 2 个 subagent（各自 >60s 的短任务，
其中一个用 bash 跑「管道 + 长驻子进程」探针并显式给 timeout=2），中途 watch 双流，
结束后核：① trace 按 run 隔离且 traceId 各归各 ② `send/watch/kill --id` 全链 ③ registry/ls 一致
④ 无 60s 腰斩 ⑤ `serve --help` 立即返回。该场景同时补 A4/A6/A7 + B6 覆盖面。
## R1 修复的独立验证（orchestrator 亲手实测，不采信自报）

环境：`HOME=/tmp/vfy-home`（`.ai` 软链真 `~/.ai` 提供 roles/skills），model `opencode/hy4-flash-free`，
`bin/ai` 为 R1 后构建。每项都给命令与判据。

| R1 项 | 判据 | 实测 | 结论 |
|---|---|---|---|
| 1 子命令 `--help` | 立即返回、无副作用 | `serve --help` 0.024s exit 0，registry 前后均 0 条；`send/watch/kill/ls/acp --help` 均 exit 0 | ✅ 通过 |
| 2 bash 超时 + 进程组 | `sleep 25 \| head -1` + `timeout:"2"` → 约 2s 返回、`timed_out=true` | tool 消息 **2ms** 后返回 `content:[]`，模型自述「约 2 秒超时」纯脑补；子进程成孤儿 | ❌ **回归**（F-R1-reg-1） |
| 3 `--id` 解析链 | 显式 `--id-file` 也写规范 `runs/<rid>/id.json`；前缀/歧义/互斥/force/stale 全通 | 前缀 → exit 0；歧义 → `ambiguous run id "vfy-alp": vfy-alpha, vfy-alpine` exit 1；`--id`+`--id-file` → exit 2；停止后 kill → `no running run found matching` exit 1；stale → `ls` 显示 `stale` → `kill` 「已清理 stale run」exit 0 | ✅ 通过（但并发下失效，见 F-GS5-2/3） |
| 4 `send`/`watch` 超时语义 | 默认 4m/10m，无 60s 硬上限，超时报错可辨认 | `watch --follow --timeout 3s` → exit 2 + `timeout after 3s: agent's turn is STILL IN FLIGHT（未完成）…`；无 timeout 的 `watch --follow` 连续跟 **378s** 才在 TurnEnd 退出（exit 0，74KB 事件） | ✅ 通过（60s 腰斩已消失） |
| 5 trace 按 run 隔离 | 每 run 自己目录，全局单文件不再被覆盖 | A/B 各自 `runs/<rid>/trace.jsonl`（3103B / 5578B，traceId 各自 `a1795715259281-2` / `…282-2`），`~/.ai6/traces/` 空 | ✅ 通过 |
| 6 stale 收敛 | `ls` 可辨、`kill` 可清 | 见项 3 | ✅ 通过（stderr 有 `kill: 54737: No such process` 噪声，F-GS5-4） |

**验证中顺带确认的正面面**：`watch --follow` 会完整重放历史事件（74KB，从 seq 1 起），
与「一次 watch 看全貌」的习惯一致；LLM 侧 `TurnEnd reason=error` + `Error{message:"timeout"}`
是 free 模型停流触发 chunk 超时（对齐原版 chunkIntervalTimeout 语义，非 bug）。

## F-R1-reg-1 `read_all_deadline` 把「暂无数据」当 EOF（P0，R1 引入的回归）

- 面：B2 bash 工具 / C? 工具执行；原版锚点 `pkg/tools` bash 工具在命令挂死时按 timeout 杀进程组。
- 现象：`sh -c 'sleep 25 | head -1'` + `timeout:"2"` → tool 结果 **2ms** 就返回且 `content:[]`；
  既不等待也不走超时分支，子进程留下孤儿。模型只能脑补耗时。
- 代码定位：`src/deps.ta` `read_all_deadline` 中 `nil -> result.Ok(acc)`。
  `nil` 是「非阻塞读暂无数据」的语义（旧 `read_all` 是 `nil -> sleep 2; 重试`），
  应重试并继续检查 deadline；只有 `'eof` / `-1` 才是 Ok，`'timeout`（到点）才是 Err(partial)。
- 影响面：任何「先静默执行 >timeout 秒再出输出」的命令（构建、长测试、网络探测）都会立刻空返回。
- 处置：R2 问题 1（含两个锁死向量：无输出到点 / 部分输出后挂住）。

## F-GS5-2 并发 `serve` 的 run id 同毫秒碰撞（P0，新）

- 现象：背靠背启动两个 `serve`，两者打印同一个 run id `a1795716636974-1`
  （socket 分别 36004 / 36005）。随后 `runs/a1795716636974-1/id.json` 被后者覆盖，
  `send/watch/kill --id a1795716636974` 只能命中其中一个；kill 掉一个后另一个变孤儿，
  再 kill 报 `no running run found matching "a1795716636974"`（因为 id.json/registry 已被覆盖）。
- 根因候选：run id = 毫秒时间戳 + 序号，序号在**每进程内**从 1 起，跨进程不唯一。
- 处置：R2 问题 2（id 全局唯一 + registry 并发安全）。

## F-GS5-3 registry 整文件读改写丢条目 → 活着的 run 失联（P0，新）

- 现象：A/B 相隔 1ms 启动（id 不同 `…9281-1` / `…9282-1`），终态 `registry.json` **只有 B**，
  A 条目消失。A 进程仍活着（成为孤儿，pid 常驻），但 `ai ls` 看不到、`kill --id` 找不到，
  只能按 pid 硬杀 —— 运维上等于「失明」。
- 根因：`registry.json` 走「读-改-整写」裸覆盖，并发时后写者吞掉先写者条目，无锁/无原子写/无合并。
- 处置：R2 问题 2。附带建议：`ls` 与 `kill` 的解析可对 `runs/*/id.json` 扫描与 registry 求并集，
  作为「registry 丢条目」的兜底（即使竞态未发生也提升鲁棒性）。

## 更正：「A 进程静默死亡」是误判（无缺陷）

早前记录的「subagent A 在 tool 返回后进程静默消失」**已核实为误判**：
A（pid 55034，`--name g5a`）**一直存活**，只是我 `pgrep -f a1795715259281` 匹配不到
（run id 不在命令行里，`--name` 才在）。A 的 WAL 停在 tool 结果 + trace `turn phase E`
是「该 turn 已结束、进入空闲等待下一条 prompt」的正常状态，第二轮 prompt 未再发。
真实缺陷是同轮暴露的 F-GS5-2 / F-GS5-3，以及 tmux 会话结束后 serve 继续跑（daemon 语义，符合设计）
但一旦 registry 丢条目就再也找不到它 —— 见 F-GS5-3 的兜底建议。

## F-GS5-4 stale 清理 stderr 噪声（P2）

- 清理 stale run 时 `/bin/kill` 的 `kill: 54737: No such process` 直接泄漏到 CLI stderr。
- 处置：R2 问题 4（先探测再杀，或重定向内核报错）。

## F-GS6-1 斜杠命令面几乎整体缺失，未注册的 `/xxx` 被当作普通 prompt 喂给 LLM（P0 候选）

- 面：A10 斜杠命令群 + C4 steering（`/steer` / `/follow-up` / `/abort` 全在其中）。
- 静态核实（源码对照，待 R2 后实测坐实）：
  - 原版 `pkg/app` 注册的命令面：`help / skills / quit / steer / abort / follow-up / messages /
    compact / export_html / set / model / thinking / trace-events / toggle / show / context /
    new / session / rewind / fork / resume` + 隐藏内部命令 + `/skill:<name>` 展开（`pkg/app/rpc_handlers.go:124-148`）。
  - ai6 `src/main.ta:467 acp_commands(cfg)` 只把 **skill 名**塞进 `availableCommands`，
    一个真实命令都没注册；`src/main.ta:699 run_command` 只实现 `help`，其余一律 `unknown command`。
  - ai6 `modules/acp/protocol.ta:603 slash_from_line` 的判据是「名字在 registered 列表里」，
    而 registered = skill 名集合 → `/compact`、`/context`、`/model`、`/help` 全部 **不匹配**
    → 走 `option.None` → `start_prompt` **把 `/compact` 当用户文本原样发给 LLM**。
    原版此时是「客户端执行命令并同步回文本」——不是发给 LLM（见下方**更正**）。
  - `/skill:<name>` 在 `slash_from_line` 里被**显式排除**（`starts_with(t, "/skill:") -> None`），
    即技能展开路径根本不存在，字面量 `/skill:brainstorm` 原样进模型（原版会把它**展开成技能全文**再驱动 prompt）。
- 影响：日常最常用的 `/compact`（压缩）、`/context`（用量）、`/model`（切模型）、`/session`、
  `/resume`（跨进程恢复）全部无效，且以「模型收到无意义文本」这种最难察觉的方式失效。
- 实测确认（R2 后进行）：`send --id <run> '/help'` → 查 WAL 是否出现 user 消息 `/help`
  （出现即证明进了 LLM）；同时查 ACP `availableCommands` 实际内容。

### ⚠️ F-GS6-1 的更正（2026-11-27 05:4x，实测原版 ACP 路径后推翻一条初判）

我在 R3 期间用原版做负路径实测，发现初判里「未注册的 `/xxx` 原版会明示报错」是**错的**，必须更正（否则 R3 会把
错的期望写进向量，变成「自洽但不等价」）：

- **实测**（原版 `ai serve` + `ai send --wait '/nonexistent'`）：原版把 `/nonexistent` 当**普通 prompt** 交给 LLM，
  LLM 开始回话，3s 后 send exit 2。`/MODEL` 同理（大小写不匹配 → 普通 prompt）；`/help junk` 正常执行（args 被忽略）。
- **源码原因**：`pkg/app/rpc_app.go:383-390` 的 `unknown command: /%s` 在 ACP 路径**到不了**。ACP 入口
  `pkg/protocol/acp.go:445-505 handlePrompt` 是 allow-list 拦截：只有匹配到**已注册命令**才走命令；随后
  `raw := !skill.IsSkillCommand(message)`，绝大多数 prompt 以 raw=true 进 app，`handlePrompt` 里 `if !raw && …` 跳过命令分派。
- **权威语义** `pkg/protocol/acp.go:515-547 matchACPCommand`：
  1. TrimSpace 后不以 `/` 开头 → **回退看最后一行**（host 会前置注入 context block）；最后一行以 `/` 开头才算命令，
     且整个 message 被替换为该行（args=该行剩余）。→ **多行只有最后一行能触发命令**。
  2. `/skill:<name>` → 明确不算命令，交普通 prompt 路径由 `app.handlePrompt` 展开技能全文（`rpc_app.go:362-380`；streaming 时 `ag.Steer`）。
  3. `ParseSlashCommand` 报错（message 就是 `/`、或 `/ x` 空名，`pkg/command/registry.go:103-123`）→ 不算命令，落回普通 prompt。
  4. 名字未注册 → 不算命令，落回普通 prompt。
  5. 命令 handler 执行失败 → 文本 `/<name> failed: <err>` + JSON-RPC error（`dispatchACPCommand`，acp.go ~552-566），
     客户端能看到文案，`send --wait` exit 1。

**结论修正**：
- 「未知 `/xxx` 落回 LLM」属**原版行为**，ai6 现状这点**没缺陷**，不作为发现（PLAN A10 行的判据要改）。
- 真缺陷收窄为三条：① 真实命令一条都没实现（P0）；② `availableCommands` 缺 `/skill:` 前缀（P1）；
  ③ `/skill:<name>` 不展开（P1，字面量进模型）；④ 附带：ai6 `slash_from_line` 逐行扫描 + 对 `/`、未注册名返回
  `SlashInvalid` 报错，与原版「只看最后一行 + 一律落回普通 prompt」不符。

## F-GS6-2 `availableCommands` 形态与原版不一致（P1）

- 原版：真实命令列表 + 每个技能一条 `/skill:<name>`（带前缀、带 description）。
- ai6：直接输出裸技能名（无 `/skill:` 前缀），真实命令一条都没有 → 任何客户端 UI
  拿不到可用命令清单，只能靠猜。

## R2 修复的独立验证（orchestrator 亲手复跑）

沙箱 `HOME=/tmp/vfy2-home`（全新），真模型 `opencode/hy4-flash-free`，门在 tmux 里独立跑。

| R2 项 | 判据 | 实测 | 结论 |
|---|---|---|---|
| 1 `read_all_deadline` nil 语义 | `sh -c 'sleep 25 \| head -1'` + `timeout:"2"` → 真等 ≈2s、报超时、无孤儿 | WAL seq2(assistant toolCall) ts=1795722193226 → seq3(tool) ts=1795722195230 = **2004ms**；tool 结果 `Command timed out after 2s and was terminated (timeout). Partial output (0 bytes)`；模型据实回答「2 秒后超时终止、0 字节」；`pgrep 'sleep 25'` 空（整组已杀）；serve 进程存活 | ✅ 通过 |
| 2 run id 唯一 + registry 并发 | 同毫秒并发启动 id 不撞、两条都在 | 背靠背启两次：`a1795722232876-18404-1` / `a1795722232879-18412-1`（时间戳同段、pid 不同）；`registry.json` 三条 running；`ls` 三行齐 | ✅ 通过 |
| 3 registry 丢条目后可达 | 清空 registry 仍能 `ls`/`kill` | `echo '{}' > registry.json` 后 `ai ls` 仍列出三个 run（与 `runs/*/status.json` 求并集）；`kill --id` 前缀命中不再缓存中的 run → exit 0、进程退出、终态 stopped 写回 | ✅ 通过 |
| 4 stale 清理 stderr 噪声 | 无 `kill: <pid>: No such process` | SIGKILL serve 进程制造 stale → `ai kill --id` stdout「已清理 stale run …」exit 0，stderr **0 行**，噪声计数 0 | ✅ 通过 |
| 门 | build/test/scenarios/smoke/origin-check 全绿 | `GATES_EXIT=0`；`test: PASS`、`test-scenarios: PASS`、`smoke: PASS (7/7)`、`ctl: PASS (25 vectors)`、`deps: PASS (5 vectors)`、`tools: PASS (22 vectors)`、`session: PASS (11 vectors)`、`trace: PASS (11 vectors)`、`llm: PASS (27 vectors)`、`origin-check: PASS` | ✅ 通过 |

**顺带确认**：F-GS1-6（WAL `toolCall.arguments` 恒 null）已不再是问题——实跑 WAL 里
`toolCalls[0].argumentsJson` 完整保留 `{"command": "...", "timeout": "2"}`，可据此复核工具入参。

**架构变化（值得记录）**：run 状态权威源从单一 `registry.json` 改为「每 run `runs/<id>/status.json` 权威 +
`registry.json` 索引缓存（tmp+rename 原子写 + 与扫描结果求并集）」。这条变化让 F-GS5-3 的「活着但失联」
从根上不可能发生，也让 `ls`/`kill`/`--id` 解析在缓存损坏时仍可用。

## R3 排期（斜杠命令面为主）

- F-GS6-1/F-GS6-2 斜杠命令面（P0 候选）+ F-GS1-12 `--system-prompt` 接线（P1）+ F-GS1-7 `find_skill` 契约（P2）。
- 任务书：`/tmp/fix-r3-task.md`。

## F-GS7-1 `ai ls` 输出形态与原版不一致、`--all`/`--json` 缺失（P1，静态核对）

- 面：A7（ls 表格式样 / running-idle 派生）。
- 原版锚点 `subcommand/ls/ls.go:20-140`：
  - 表头 `ID  STATUS  NAME  AGE`；ID **截断 6 字符**；NAME 30 列宽；AGE 人类可读（`formatAge`）。
  - 状态派生：run.json 说 running 但 pid 已死 → 落盘为 `failed`；显示层再派生 `dead`；
    running 且已有 agent_end → `idle`（成功）或 `error`（失败）。
  - `--all`（含已结束）、`--json`（结构含 `age` / 派生 `status` / `end`）。
- ai6 现状：`ai ls` 只输出 `<完整 id> <status>` 两列，无表头、无 NAME/AGE、不截断、无 idle/error/dead 派生、
  无 `--all` / `--json`（`modules/ctl/flags.ta:11-36` 无这两个旗标）。
- 影响：人读不友好、脚本没法 `--json` 消费；且「已起过 prompt 但空闲」与「正在跑」在原版可区分，ai6 不可区分。
- 处置建议：R4（小改：表头/列宽/截断/AGE/派生状态 + 两个旗标），向量覆盖 4 种派生状态与 `--json` 结构。

## F-GS7-2 `ai models` 子命令缺失（P2，静态核对）

- 面：A12。原版 `subcommand/models/models.go`：列 `models.json` 里可用模型（可按 key 过滤），支持 `provider/id` 语法校验。
- ai6：`src/main.ta:44` 的 usage 只有 `serve/watch/send/kill/ls/acp`，无 `models`；因此 `--model` 非法值时
  用户没有自查手段（原版报错文案就引导 `ai models`）。
- 处置建议：R4（读 `models.json` 列模型；非法 provider/id 时错误文案指向它）。

## F-GS7-3 `ai history` 子命令缺失（P1，静态核对）

- 面：A11。原版 `subcommand/history/`：四个 action（windows/list/read/search）+ `--id`/`--session`/`--json`，
  40k 截断契约，用于「压缩后找回被压掉的历史」。
- ai6：无该子命令。上下文压缩一旦生效（`modules/context/compact.ta` 已实现），被压掉的原文没有任何
  CLI 入口可回看 —— 这是「跟原版一样扎实」的实质缺口，不只是便利性。
- 处置建议：R4/R5（依赖 WAL 结构；`--id` 解析复用 ctl 已有并集解析）。

## 原版 `/slash` 命令输出金标准（2026-11-27 05:0x，原版 `ai` 实测采录）

> 锚点补强：为验证 F-GS6-1，我直接对原版 `ai serve` 打了一串斜杠命令（无 LLM 调用），
> 完整输出存 `/tmp/a10-orig-golden.txt`（188 行）。要点：

- `/help`：首行 `Commands:`，其后**只有 21 条真实命令**（`  [slash] <name> - <description>`，按名排序），
  **不含技能**。21 条命令逐字为：
  abort / compact / context / export_html / follow-up / fork / help / messages / model / new / quit /
  resume / rewind / session / set / show / skills / steer / thinking / toggle / trace-events
  —— 与 `modules/commands.ta catalog()` 完全一致（R3 静态核对通过）。
- `/skills`：首行同样是 `Commands:`，但内容是 **92 条技能行在前 + 21 条命令行在后**
  （本机 92 个技能；即 `/skills` 打的是完整 `availableCommands`，`/help` 只打命令子集）。
  技能行形如 `  [slash] /skill:<name> - <description>`（**带 `/skill:` 前缀**，description 是 SKILL.md 首段，
  可能极长）；命令行与 `/help` 那 21 条**逐字相同**。→ **`/help` 与 `/skills` 不是同一张表**，
  差别只在技能行；两者都是用同一个 `  [slash] ... - ...` 前缀渲染。
  ⚠️ 我先前记的「/help 134 行含技能」「/skills 与 /help 同表」都是**错的**（把两条命令的输出并起来数了），
  以本次实测为准。
- 三处格式细节（易被忽略，已核对）：进度条那行百分比是 `%.0f%%`（整数），而
  `System prompt/System tools/Messages/Free space` 四行是 `%.1f%%`（**一位小数**）；
  `Messages` 的 k 值 = `used - system - tools`（派生值，非独立估算）；
  `/model` 的 `provider/id` 字段**按最长者右填充对齐**（`N: ` 后左对齐到同一列再 ` - Name`）。
- `/context`：`Context Usage` 段（进度条 `⛶…`、`<model> - <used>k/<window>k tokens (<pct>%)`、
  `System prompt/System tools/Messages/Free space` 四行 + `(Breakdowns are estimates based on string length)`）
  + `Session Stats` 段（`Messages: N total (user N, assistant N)`、`Tools: N calls, N results`、`Compactions: N`）。
- `/session`：`Session:` 段，字段顺序逐行为
  `id / name / role / file / ai-pid / ai-log / ai-cwd / model / context-window / compaction-limit /
  compaction-reserve / compaction-keep-recent-tokens / thinking-level / auto-compaction / messages /
  pending / streaming / compacting`（共 18 行，每行两个空格缩进 + `key: value`）。
- `/context` 尾部还有三行（`/context` 段共 4 段）：`  Model: <provider/id>`、
  `  Context window: <k>k tokens`、`  Session total: <k>k tokens (all turns)`、`  Streaming: on|off`；
  `Session Stats` 段里除 `Messages/Tools/Compactions` 还有 `Cost: $0.0000`、`Auto-compaction: on|off`。
- `/messages`：空会话输出 `no messages`。
- `/model`：`Available Models` + 每行 `N: provider/id - Name`，当前模型行尾 ` [current]`。
- **重要 parity 事实**：`ai send --wait '/help'` 在原版**不会**以 exit 0 返回 —— 斜杠命令不产生 agent 回合，
  所以没有 `_turn_end`；send 打印完命令输出后会一直等到 timeout，然后 exit 2 + `STILL IN FLIGHT` 文案
  （原版实测：`--timeout 5s` → elapsed 5s、exit 2、stdout 有完整命令输出）。
  **故 ai6 出现同样的 exit 2 不是 bug**；验收判据是「stdout 输出形态对 + WAL 无该文本 + exit 2 属正常」。

### F-GS7-1/2/3 的处置更正（2026-11-27 05:3x，按设计文档收敛，避免追非目标）

核对 `docs/design.md` 后，三条缺口的定级要按「设计已决」收敛，而不是一律当缺陷追：

- **F-GS7-3（`ai history`）→ 设计明确 deferred，不算 parity 缺陷。**
  `docs/design.md:378`「`ai history` 类命令不在 P0」、`:513` 再次列入 deferred 清单（理由：session 新格式
  不兼容旧历史）。正确处置是**在 `tests/ORIGIN.md` 里登记这条有意偏离**（含来源行号与理由），
  并在 PLAN 的 A11 行标注 `deferred-by-design`；**不排 R4**。若日后要做，前提是先定「ai6 自有 WAL 的
  历史检索」语义（与原版旧 session 格式不复刻），属新增特性而非补齐。
- **F-GS7-2（`ai models`）→ 非 P0（design.md:79/:162 的 CLI 面是 `serve/watch/send/kill/ls`+`acp`），
  但它是「`--model` 非法值自查」的唯一入口，原版错误文案直接引导用户跑它。**
  定为 P2 可选 parity：若实现，须保持与原版同样的 `provider/id` 过滤语义；不阻塞 P0 验收。
- **F-GS7-1（`ls --all/--json`）→ 同属未在设计中声明的增强**，但成本极低且影响日常脚本可用性，
  仍按 P2 排（R4 择机），不算缺陷。

> 纪律提醒（对我自己）：`PLAN.md` 的 A 面矩阵是「原版能力面清单」，**不等于 ai6 的 P0 范围**。
> 每个面都要先问「design.md 说没说要不要」，说不要的登记偏离，不要的一律不排期。

**待办（我，R3 完成后立刻做）**：在 `tests/ORIGIN.md` 的「有意偏离原版」小节追加一条
`ai history` deferred 条目（引 `docs/design.md:378/:513`），使 A11 从「缺口」变为「已登记的有意偏离」。
（不现在写，避免与 R3 正在并发的 ORIGIN.md 追加冲突。）

## F-GS6-3 `/context` 渲染骨架对、数据全 0（P1，静态核对，R3 追加项）

- 面：A10（`/context`）。
- 观察到：`src/deps.ta:1050-1061` 的 `read_stats` 传 `commands.Stats(0, window, 0, 0, total, users,
  assistants, 0, 0, 0, …)` —— tokensUsed / systemTokens / toolsTokens / calls / results / compactions
  **全部硬编码 0**；`modules/commands.ta:260` 的 `Messages:` 行同样写死 `k_tokens(0)` 与 `0.0%`。
- 对比原版：`/context` 的 System prompt / System tools / Messages / Free space 百分比与 `Tools: N calls,
  N results`、`Compactions: N` 都是从**当前会话真实状态**估算/统计出来的；渲染骨架 ai6 已经逐行对齐。
- 影响：形状像 parity、数值是装饰品 —— 用户看 `/context` 想知道「这轮上下文还剩多少」时会得到恒 0 的假答案。
- 处置：已作为 R3 追加要求下发给 Generator（复用 modules/context 的 token 估算；Tools/Compactions 从 WAL 统计；
  补一条「有消息 + 有工具调用」的断言）。

## R3 / R3b 收尾：我的独立核验表（2026-11-27 08:0x，不采信 Generator 自报）

核验方式：自己跑四门 `{ make build && make test && make test-scenarios && make smoke && make origin-check ; }`
（tmux `orch:gates2`，日志 `/tmp/orch-gates.log`），再用两个自写探针打**真 CLI / 真 provider**。

### 门（我的运行，exit 全 0）

| 门 | 结果 |
|---|---|
| build | ok |
| test | `PASS`；ctl 26 / deps 6 / acp 21+6 / commands / context 21 / trace 11 / tools 23 / session 11 / llm 27 / agent 19 |
| test-scenarios | `PASS`（trace_labels 已含 `llm_request_json`） |
| smoke | `smoke: PASS (7/7)`（含 STEP 4 第二个 prompt 的 `SECOND-TURN-DONE`） |
| origin-check | `PASS (tests/ORIGIN.md)` |

### 斜杠命令面（`/tmp/vfy_r3.py`，18/18 PASS）

`/help` = `Commands:` + 21 条（含 `abort`，无技能行）；`/skills` = 87 技能行 + 21 命令行（**应为 92，见 F-GS8-1**）；
`/context` 段与字段齐（`%.0f` 进度条 + `%.1f` 明细、`Cost`/`Auto-compaction`/`Context window`/`Session total`/`Streaming`）；
`/session` 18 字段齐；`/messages` = `no messages`；`/model` = `Available Models` + `N: ref - Name` + `[current]` + `Usage: /model <index>`；
`/model 999` → `Model: /model failed: model index out of range` + **exit 1**；`/model 1` → `Model: <provider>/<name> (<id>)`；
`/nonexistent_xyz` 与裸 `/` **落回普通 prompt**（WAL 出现该 user 消息、LLM 回话）；
命中的 `/help` 文本**不进 WAL**；斜杠命令一律 exit 2（无 `_turn_end` → timeout，与原版 parity）。
ACP `session/new` 的 `commands` = 21 + 87（字段仅 `{name, description}`，技能名 `skill:<name>`）。

### `send --wait` 回放 bug（`/tmp/vfy_sendwait.py`，12/12 PASS）

真 provider（默认 model）：turn1 `ZZTOP-ONE` → turn2 `ZZTOP-TWO`；
**turn2 的 stdout 只含新 turn**（`min(seq of turn2) > max(seq of turn1)`，实测 41..55 vs 1..40；assistant 文本只有新 turn 内容，
不出现 turn1 文本；唯一命中 `ZZTOP-ONE` 的地方是新 turn 自己的 `ThinkingDelta` 引用，非回放）；
WAL 两轮 user 消息都在；`/help` 仍打印并 exit 2。

## F-GS8-1 技能发现未递归：92 → 87（P1，已交 R4）

- 面：A12（`/skills`）/ ACP `commands` / `find_skill` / `/skill:<name>`。
- 证据：原版真机 `/skills` 92 条 vs ai6 87 条；缺 `patent-reader`/`patent-disclosure`/`patent-search`/
  `patent-exam-policy`/`patent-oa`，它们的 SKILL.md 在 `~/.ai/skills/patent-disclosure-skill/skills/<name>/SKILL.md`（嵌套两层）。
- 根因（静态核对）：`modules/common.ta:63 child_files` 用 `after_first_slash(rest) == suffix` 只认一层；
  `modules/config.ta:257 load_skills` 只扫 `~/.ai/skills`，无项目源 `<cwd>/.agents/skills`、无真实路径去重、无顶层 `*.md`。
- 原版锚点：`pkg/skill/loader.go:165-235`（递归/跳过 `.` 与 `node_modules`/跟随符号链接/顶层 `*.md` 与嵌套 `SKILL.md`）、
  `:94-110`（来源顺序与 legacy `.ai/skills` 不再加载）、`:60-90`（真实路径去重 + 同名先到者胜 + collision 诊断）。
- 处置：**已下发 R4 任务书**（`/tmp/fix-r4-task.md`），验收含「与金标准名单逐一相同」与 6 条规则向量。

## F-GS9-1 `/model` 列表未按最长 ref 对齐（P2，已交 R4）

- 原版 `pkg/app/render.go:585-604`：`maxID` = 最长 `provider/id`，`N: %-*s - %s%s`；`name` 空则用 ID。
- ai6 `modules/commands.ta:183-190` 直接 `N: ref - name`，多模型时 `-` 不齐（金标准里 `0: ollama/qwen                      - qwen3.8 27b`）。
- 处置：R4 任务 2（含一条 fixture 向量断言空格数）。

## F-GS10-1 `send --wait` 默认输出是 NDJSON（**已登记偏离，P2 可选升级**）

- 原版 `subcommand/send/send.go:168-198` 的 `printSendEvent`：默认输出**拟人化文本**（与 `watch --follow --pretty` 同形）——
  assistant 文本原样、user 回显加 `user: ` 前缀、tool 行 `  <text>`、meta 走 stderr、kind 切换处空行。
- ai6 默认输出是每事件一行 NDJSON（与 `watch` 默认同形）。该偏离**已登记**在 `tests/ORIGIN.md` 的 `ctl/send-wait-output`
  与 `docs/modules/07-ctl-subagent.md` R7.16，属自洽约定，不是隐式发明。
- 影响：脚本消费方便，但人读体验与原版不同；我本轮所有 CLI 探针都必须先拼接 `TextDelta` 再断言（已改）。
- 处置：记 P2。若做，做法是「默认拟人化 + `--json` 出 NDJSON」，会动 smoke 与多条向量，别顺手改。

> 核验方法学自省：本轮我三次「假发现」都来自**探针自身**（id-file 是 JSON 不是裸 id、ACP 字段名是 `commands` 不是
> `availableCommands`、NDJSON 里文本 delta 被切分），product 侧全部正常。结论：**先修探针再报缺陷**；
> 任何 FAIL 先自证「期望值来自金标准，而不是我的解析 bug」。

## F-GS11-1 steering 语义：原版 `ai send` 在 busy 时是 **steer（打断）**，ai6 是 **排队**（P1，R5）

### 原版实测（金标准，我自己跑的原版 `ai`，2026-11-27 08:20-08:24，run f4983d）

剧本：spawn 原版 `ai serve --role coder`，任务书要求依次 `sleep 25` 四次再回 `PHASE-ONE-DONE`；
第一轮工具执行中途（约 t+40s）另一个客户端 `ai send --id f4983d "STEER-MARK: 停下手上的步骤，直接回复 STEER-ACK…"`。

观察（`ai watch --follow --pretty` + session `messages.jsonl`）：
1. **in-flight 工具被取消**：模型说「It got canceled」，`sleep 25` 没有跑完，后续第 2-4 步与 `PHASE-ONE-DONE` 全部没发生。
2. WAL 里出现一条**合成 toolResult**：`role=toolResult`、`toolName=bash`、`toolCallId=chatcmpl-tool-…`，
   文本逐字为 `"Command canceled.\n\nOutput:\n"`（`pkg/agent/*` 的取消路径产物），排在 steer 的 user 消息**之前**。
3. steer 的 user 消息照常以 `role=user, metadata.kind=user` 落 WAL，紧接新的 assistant turn。
4. 镜像 `events.jsonl` 只记一条 `agent_end`（turn 1 被取消的 AgentEnd 不进镜像）。
5. `ai send`（不带 `--wait`）**立即 exit 0**，打印 `message sent to run f4983d`——busy 与否不影响 fire-and-forget。

### 原版代码锚点（语义定死的地方）

- `pkg/app/rpc_app.go:350-432 handlePrompt`：`streaming` 时 `behavior = streamingBehavior || busyMode || "steer"`；
  - `steer`：`steeringMode=="one-at-a-time" && pendingSteer` → `Err("steer already pending")`；否则 `ag.Steer(msg)`，返回 `nil, nil`
  - `followUp`/`follow_up`：`followUpMode=="one-at-a-time" && pending>0` → `Err("follow-up queue already has a pending message")`；否则 `ag.FollowUp(msg)`
  - `reject`：`Err("agent is streaming; rejected by busy-mode policy")`
  - 其它：`Err("invalid streamingBehavior: %s")`
  - 非 busy：`ag.Prompt(message)`
- `pkg/agent/agent.go:481-530 Steer`：cancel 当前 ctx → 等旧 loop 退出（`a.mu`）→ 重置 `ToolCallsSinceLastTrigger`
  → 新 ctx → `a.Prompt(message)`；`Prompt` 返回 `ErrAgentBusy` 时**降级为 FollowUp**（写 slog.Error）。
- `pkg/agent/agent.go:547-555 FollowUp`：队列满 → `Err("follow-up queue full")`。
- `pkg/app/rpc_setup.go:258,264`：默认 `steeringMode="all"`、`busyMode="steer"`。
- `pkg/protocol/acp.go:502`：ACP 的 `session/prompt` **永远传 `streamingBehavior=""`** → 默认走 busyMode。
- `pkg/app/rpc_help_handlers.go:14-40 handleSteerSlash`：空参 → `Err("usage: /steer <message>")`；
  成功返回 `{"status":"steered"}`（不是自由文本）。
- `pkg/protocol/acp.go:759-790`：`_turn_end` 在 **AgentEnd** 时发（不是每个工具回合），`meta.success/error`；
  被取消的 turn 其 `session/prompt` 结果 `stopReason="cancelled"`，否则 `"end_turn"`。

### ai6 现状（静态核对 + 待真机复核）

- `modules/ctl/server.ta:139-147`：busy 时**一律**「暂存 pending，回 queued」——即 follow-up 排队，无 steer 打断、
  无 `reject`、无 `steer already pending`、不解析 `streamingBehavior`。
- `src/deps.ta:1080-1084 cmd_inject`：`/steer` 与 `/follow-up` **实现完全相同**（都只是 `enqueue`），
  返回 `"steer: <msg>"`；原版 `/steer` 是 cancel+重启、返回 `{"status":"steered"}`，且空参报 usage。
- `src/deps.ta:968-1006`：`busy-mode` / `follow-up-mode` / `steering-mode` 能被 `/set` 接受并写配置，
  但**没有消费者**（设置了也不改变行为）——这是「设置项存在但无效」的假 parity。

### 影响

- 用户在长任务中途插话，原版是「立刻打断改道」，ai6 是「等这一轮跑完再听你的」——延迟可达数分钟，
  且 in-flight 的工具副作用（写文件、跑测试）照旧执行完。这是日常使用里最容易感知的差异之一。
- 计划中 C4 的验收面（steer/followUp/reject 三模式）目前是空的。

### 处置

R5 任务书（`/tmp/fix-r5-task.md`）：按上面 6 条锚点实现三模式 + `streamingBehavior` 解析 + `/steer` `/follow-up`
语义与文案；补 L1（ctl server 状态机）+ L2（scenario 双 prompt）向量；并被我在真 CLI 上验「打断」。

### ai6 侧基线（同一个剧本，ai6 `bin/ai` @R3b 构建，run a1795740295244-88109-1）

| 命令 | 原版（金标准实测） | ai6 现状 | 判定 |
|---|---|---|---|
| 空闲时 `send "/steer"`（空参） | `/steer failed: usage: /steer <message>`，exit 1 | 打印 `steer: ` 并**真的起了一个 turn**，模型困惑「user sent empty message」，exit 0 | **P1 bug（F-GS11-3）** |
| 空闲时 `send "/follow-up hi"` | `/follow-up failed: agent is not busy`，exit 1 | 入队并起 turn 回答 `hi`，exit 0 | **P1 bug（F-GS11-3）** |
| 空闲时 `send "/abort"` | `/abort failed: agent is not streaming`，exit 1 | 打印 `aborted`，exit 2（无 turn） | **P1 bug（F-GS11-3）** |
| `/set busy-mode follow-up` | `busy-mode: follow-up` | `busy-mode: follow-up` | 一致 |
| `/show` | 13 行真实值（`model: opencode/hy4-flash-free`、`show-thinking: on`、`prefix: on`、`tools: on`、compaction 四项数字） | **12 行全部 `unknown`**，且 `/set thinking-level low` 成功后立刻 `/show` 仍是 `unknown` | **P1 bug（F-GS11-2）** |
| `/steer X`（空闲） | 打印缩进 JSON `{"status": "steered"}` + 起 turn | `steer: X` + 入队 | bug（同 F-GS11-1） |

## F-GS11-2 `/show` 全字段 `unknown`（P1）

- 面：A10（`/show`）、`/set`→`/show` 一致性。
- 根因方向：`src/deps.ta:897 cmd_state_get` 只接受 **字符串** 值，否则回默认；`cmd_show`（`:1003-1016`）
  从 state actor 读数，但 serve 启动时从未把 `cfg`/runtime 的真实设置播种进这个 dict，
  `cmd_set_value` 写的又是另一个 actor/键域——**写读不同源**。
- 影响：`/show` 在原版是「我现在到底什么配置」的唯一自查入口（含 busy-mode、thinking-level、压缩阈值），
  ai6 恒 `unknown` 等于该入口失效；用户无法确认 `/set` 是否生效。
- 处置：R5 任务 2。要求同源、值格式对齐（`on`/`off`、`provider/id`、数字与 `(context-window)` 后缀），
  `prefix` 默认 `on`（原版 `rpc_setup.go:257 showPrefix: true`）。

## F-GS11-3 `/steer` `/follow-up` `/abort` 缺少守卫，退化成普通 prompt（P1）

- 面：A10/C4。
- 原版：`/steer` 空参报 usage；`/follow-up` 非 busy 报 `agent is not busy`、模式未启用报
  `follow-up mode is '<mode>', not enabled`、队列已满报 `follow-up queue already has a pending message`；
  `/abort` 非 streaming 报 `agent is not streaming`。
- ai6：三条命令都无守卫，直接 enqueue/回固定文本，最坏情况是**空 prompt 触发一次真实 turn**（已实测）。
- 处置：R5 任务 1/3。

## F-GS12-1 压缩摘要 prompt 缺结构化模板（P1，预登记，R6 待撞）

- 面：C7（压缩 summary 结构）/ B5（压缩证据链）。
- 原版：`pkg/prompt/compact_summarize.md` 全文作为摘要请求的**唯一尾部指令**，形如
  `<agent:compact comment="DON'T ASK!...">` + `## Current Task (MOST IMPORTANT)` / `## Architecture & Plan` /
  `## Files Involved` / `## Errors Encountered` / `## Decisions Made` / `## Key Findings` / `## What's Complete` /
  `## Next Steps` / `## Skills Loaded` / `## Behavioral Constraints` / `## User Requirements` +
  `<critical>` 条（必须逐字保留最新用户请求、精确路径/错误/函数名、不得丢 What's Complete/Key Findings 等，全篇 < 800 tokens，
  明确 DISCARD 客套与废弃方案，结尾 `Do not use any tools. Respond with text only, not tool calls.`）。
  另：`pkg/compact/compact_summary.go:36-70` 明确**不对 oldMessages 再做截断**（理由：截断会破坏 prefix-cache 对齐；
  切分函数已保证落在窗口内）。
- ai6：`modules/context/compact.ta:13` 只有一句
  `"Summarize current conversation for context preservation. Output ONLY the structured summary — do NOT continue the conversation."`，
  没有 11 节模板、没有 `<critical>` 规则、也没有 `<agent:compact>` 包裹；且 `truncate_summary_input`（`:309`）会再截断输入。
- 影响：模型自由发挥摘要 → 压缩后「当前任务/关键结论」丢失概率显著上升（这正是我本人会话里压缩后仍能续跑的原因：原版有模板）。
- 处置：R6（G-S4 压缩场景）第一条；向量形式 = 断言 `SummaryRequest.prompt` 逐字含 11 节标题与 `<critical>` 块（L1，无需真 provider）。

## F-GS9-3 模型列表少 3 个（openai-codex 全丢）：OAuth 凭据不认（P1）

- 触发：R4 收尾时我顺手比对 `/model`——**同一台机器、同一份 `~/.ai/auth.json`、同一时刻**：
  原版 `/model` 列 11 个模型（含 `openai-codex/gpt-5.6-terra`、`gpt-6-luna`、`gpt-6-sol`），ai6 只列 8 个。
- 根因：`~/.ai/auth.json` 的 `openai-codex` 条目是 **OAuth 凭据** `{type, access, refresh, expires, accountId}`；
  原版 `pkg/config/auth.go:43-46` 对 codex 走 `resolveCodexAPIKey`（`pkg/config/auth_codex.go:11-16`），
  取 `pkg/auth/codex_oauth.go:393-460` 的 `entry.Access`，并在过期时**自动 refresh 后写回**。
  ai6 `modules/auth.ta:52-62 key_from_entry` 只认 `apiKey|key|token` 三个字段 → codex 条目解析为空 →
  被「有 key 才列出」的过滤器（`src/deps.ta:430`）丢弃。
- 影响：不只是列表少 3 项——如果用户的默认模型就是 codex，ai6 根本无法启动该模型（`--model` 也会被判非法）。
- 处置：R5 任务 4（P1：至少读 `access` + 过期时给原版风格错误；自动 refresh 允许记为 P2 说明）。

## F-GS9-2 模型显示名丢失（P2）

- 原版 `/model` 用 `models.json` 的 `name` 做显示名（`qwen3.8 27b`、`Hy4 flash Free`、`GLM-5.3`…）；
  ai6 用 model id（`qwen`、`hy4-flash-free`、`glm-5.3`）。
- 根因：`modules/config.ta:16-19 pub type Model` 没有 `name` 字段，解析 `models.json` 时丢弃。
  R4 只对齐了列宽（`N: %-*s - <name>`），名仍是 id。
- 处置：R5 任务 5（P2，小改动，但会牵动 `Model` 类型与若干向量构造点，须一次改干净）。

## R4 核验（我的独立执行，2026-11-27 09:14-09:28）

### 任务 1 技能发现：`/tmp/vfy_r4.py` 10/10 PASS（自建假 HOME，不采信 Generator 自报）

夹具：假 `HOME/.ai/skills` + 假 `cwd/.agents/skills` + 假 `models.json`，用 `serve --role coder` +
`send --wait "/skills"` 取文本（斜杠命令命中本地 handler，不触发 LLM）。

| 规则 | 结果 |
|---|---|
| 顶层 `<root>/flat.md` 算技能 | PASS |
| 任意深度 `<root>/a/b/c/SKILL.md` 算技能（3 层） | PASS |
| 嵌套层里的非 `SKILL.md` 的 `.md` 不算 | PASS |
| `.hidden/SKILL.md` 不算 | PASS |
| `node_modules/x/SKILL.md` 不算 | PASS |
| 目录符号链接重复 → 只出现一次 | PASS |
| 同名冲突：用户来源胜、只出现一次 | PASS |
| `<cwd>/.agents/skills/x/SKILL.md` 被发现 | PASS |
| `<cwd>/.ai/skills/...` 不加载 | PASS |
| legacy 目录给出 warning（`WARN legacy project skills directory .ai/skills is no longer loaded; move skills to .agents/skills`） | PASS |
| 技能冲突 warning（`WARN skill conflict: duplicate name <n>, skipped`） | PASS |

真机金标准比对：ai6 `/skills` = **92 技能行 + 21 命令行 = 113 行**，技能名集合与
`/tmp/a10-orig-golden.txt`（原版实测）**逐一相同**（`diff /tmp/golden-skills.txt /tmp/ai6-skills.txt` 无输出）。

### 门（我在 R4 后自己跑，tmux `orch:gates-r4`，日志 `/tmp/orch-gates-r4.log`）
`{ make build && make test && make test-scenarios && make smoke && make origin-check ; }` → `GATES_EXIT=0`
（`test: PASS`（config 13 向量 / acp 21+23+6 / agent 19 / context 21 / ctl 26 / deps 6 / llm 27 / session 11 / tools 23 / trace 11 / auth 9）、
`test-scenarios: PASS`、`smoke: PASS (7/7)`、`origin-check: PASS`）。

### 任务 2 `/model` 列对齐：PASS
```
0: ollama/qwen                      - qwen
1: opencode/hy4-flash-free          - hy4-flash-free [current]
5: opencode/minimax-m3.1-flash-free - minimax-m3.1-flash-free
```
`-` 已按最长 ref 对齐（与原版同列）；**但显示名仍是 id，且列表少 3 个 codex 模型** → 见 F-GS9-2 / F-GS9-3（已并入 R5）。

### 过程留痕（对我自己的提醒）
我在 09:21 做过一次「深度扫描只发现 depth1」的判定，随后用同构夹具复现不了（09:26 同布局 5 个深度全部命中），
说明那是**构建中间态/临时脚本**导致的假象。教训同上：**先确认夹具与二进制版本，再报缺陷**。

## R5 核验（我的独立执行，2026-11-27 13:24-13:36，不采信 Generator 自报）

### 门（我的运行，tmux `orch:gates-r5`，日志 `/tmp/orch-gates-r5.log`）
`{ make build && make test && make test-scenarios && make smoke && make origin-check ; }` → `GATES_EXIT=0`
（`test: PASS`、`ctl: PASS (32 vectors)`、`scenarios: 5 executed, 0 failed assertions`、`smoke: PASS (7/7)`、`origin-check: PASS`）。

### 斜杠守卫 / `/show` / `/model`（`python3 /tmp/vfy_steer.py --quick`，12/12 PASS）
`/steer` 空参 → `usage: /steer <message>` + exit 1；`/follow-up` 空闲 → `agent is not busy` + exit 1；
`/abort` 空闲 → `agent is not streaming`；`/show` 真实值（`model: opencode/...`、`busy-mode: steer`、`prefix: on`），
`/set thinking-level low` → `/show` 立刻 `thinking-level: low`（同源）；
`/model` **11 个**模型且显示 `qwen3.8 27b`/`Hy4 flash Free`/`GLM-5.3`（F-GS9-2/9-3 已闭）。

### 真模型 steer：一条路径通、另一条路径不通（新发现）
用真 provider + 真 `bash sleep 25` 复跑原版剧本（两个 run，同一二进制）：

| 起始 prompt 来源 | `ai send` 中途 steer 的结果 | 判定 |
|---|---|---|
| **`ai send`**（ctl 路径） | WAL：`user` → 合成 `toolResult("Command canceled.\n\nOutput:\n", toolName=bash, 原 toolCallId)` → steer `user` → `assistant STEER-ACK`；`TurnEnd(reason=cancelled)` | ✅ 与原版一致 |
| **`serve --input-file`**（自带任务书） | steer **完全不打断**：第一轮工具跑完、模型继续第二步，steer 文本最后作为**新 turn** 处理（follow-up 语义）；WAL 里没有合成 toolResult | ❌ 见 F-R5-1 |

## F-R5-1 `--input-file` 起始 prompt 不置 busy → steer 降级为排队（P1）

### 证据（我实测，2026-11-27 13:30-13:32）
剧本：`bin/ai serve --role coder --input-file /tmp/dbg-steer/task.md`（任务书：连续 3 次 `bash sleep 25`，末行 `LONG-DONE-MARK`），
t+12s 另一客户端 `bin/ai send --id <rid> "STEER-MARK-7788: …只回复 STEER-ACK-7788"`。

- trace 时间线：`turn B(…447241)` → `tool.exec(…449928)` → `tool.exec(…477336)` → `turn E(…506374)` → `turn B(…506377)`；
  steer 在 `…459xxx` 到达，仍在第一轮 `sleep 25` 期间，**没有任何 cancel 事件**，第一轮工具照常 25s 跑完。
- WAL 顺序：`seq1 user(任务书)` → `assistant(toolCall bash)` → `tool` → `assistant(toolCall bash)` → `tool`
  → `assistant("LONG-DONE-MARK")` → `user(STEER-MARK-7788)` → `assistant("STEER-ACK-7788")`
  —— steer 被当成**下一个 turn** 的输入，不是打断。

### 根因（静态定位）
- `modules/ctl/server.ta:137`：`busy == false` 时才走「直接 enqueue」分支，把 prompt 原样（source 取 `params.source`，默认 `"user"`）交给 agent；
  `busy=true` 才进 steer 分支。
- `busy` 这个局部状态**只由本 server 自己处理过的 prompt 置位**；`serve --input-file` 的起始 prompt 由 main 直接 enqueue，
  不经过 ctl server → server 一直认为 `busy=false` → 后续 `send` 走「空闲」分支 → agent 外层看到 source≠steer 且自己 running，
  按 `modules/agent/loop.ta:858-866` 的 `EnqueueAgent` 分支**追加到队列尾部**（follow-up）。
- 原版 `busy` 来自 App 的 `isStreaming`（`pkg/app/rpc_app.go:350-432`），与 prompt 从哪条路进来无关。

### 影响
`serve --input-file` 是我们自己文档/skill 里**推荐的 spawn 用法**，即「最常见路径上 steer 静默失效」：
用户中途插话不会打断长任务（可能几分钟），in-flight 的写文件/跑测试照旧跑完。

### 处置
R5b（`/tmp/fix-r5b-task.md`）：busy 状态必须与 agent 真实运行态同源（由 agent 事件/查询驱动，而非 server 局部猜测）；
`ai send` 在 `--input-file` 起的 run 上也要走 steer，且 `/show` 等能反映 busy。

## F-R5-2 steer 取消时 WAL 缺 assistant toolCall 消息（P1，paired-with F-R5-1）

### 证据
- 原版（run `f4983d`，`~/.ai/sessions/--tmp--/8a2a980b-…/messages.jsonl` 第 5、6 行）：
  `assistant{content:[thinking, toolCall(bash, chatcmpl-tool-ab2c…)], stopReason:"tool_calls"}` **先落盘**，
  然后才是 `toolResult{toolCallId:"chatcmpl-tool-ab2c…", toolName:"bash", text:"Command canceled.\n\nOutput:\n"}`。
- ai6（run `a1795757582324-28957-1`，`~/.ai6/sessions/a1795757582324-28957-0/messages.jsonl`）：
  `seq1 user` → `seq2 toolResult("Command canceled…", toolCallId=chatcmpl-tool-a9…)` → `seq3 user(steer)` → `seq4 assistant`。
  **assistant toolCall 消息整条缺失**，toolResult 成孤儿。

### 影响
B4「toolCall↔toolResult 配对」在 steer 路径上破损：resume/压缩/`messages` 渲染都可能看到无父 result；
原版能配对，因为 assistant 消息在工具执行前已持久化。这是 R6（压缩 + 配对保护）的前置条件。

### 处置
并入 R5b：steer 取消前必须先把带 toolCall 的 assistant 消息写进 WAL（顺序同原版：assistant → 合成 toolResult → steer user）。

## R5b 核验（我的独立执行，2026-11-27 14:00-14:50）

### 门（我的运行，前台单次 bash，日志 `/tmp/orch-gates-r5b.log`）
`{ make build && make test && make test-scenarios && make smoke && make origin-check ; }` → `GATES_EXIT=0`
（`ctl: PASS (33 vectors)`、`scenarios: 6 executed, 0 failed assertions`、`smoke: PASS (7/7)`、`origin-check: PASS`）。
R5b 的新向量 `ctl/r5b-busy-source`（L1）与 `ctl/r5b-steer-wal-pair`（L2）都在；既有向量未改断言。

### F-R5-1/F-R5-2 修复：真机确认（我自己的探针，不用 Generator 的脚本）
探针 `/tmp/vfy_r5b4.py`。关键技巧：**让任务自身写哨兵文件**（`bash: touch /tmp/vfy8-sentinel; sleep 25; echo STEP1`），
轮询哨兵得到「工具此刻真的在执行」的确切信号——trace 只在 turn E 才 flush、WAL 也可能滞后，两者都不能当实时信号。

结果（`serve --input-file` 起 run，哨兵出现后立刻 steer）：
- WAL 5 条，顺序 `user → assistant(toolCalls) → toolResult → user(STEER) → assistant(STEER-ACK-V8)`；
- `assistant.stopReason="tool_calls"`、`toolResult.toolCallId` 与父同 id、文本逐字 `Command canceled.\n\nOutput:\n`、无 `isError`；
- `Command canceled.` 出现在 steer 后 **8s 内**（工具没跑完），工具 `echo STEP1` 的输出未进 WAL；
- 最终回复 `STEER-ACK-V8`，任务第 2 步未执行。
→ **F-R5-1、F-R5-2 关闭**（其中 F-R5-1 的 `--input-file` 路径是 R5 之前完全失效的那条）。

### 新撞 4 个缺陷（并入 R5c 任务书 `/tmp/fix-r5c-task.md`）

#### F-R5c-1（P1）cancelled turn 缺 `turn E`，只有被取消 turn 的 run 完全没有 trace.jsonl
- `~/.ai6/runs/vfy8s-68181/trace.jsonl`：`turn B` ×2 但 `turn E` ×1。
- `~/.ai6/runs/ab3-70551/`：`/abort` 打断 bash 后 **trace.jsonl 不存在**。根因：`src/deps.ta:1661` 只在收到 `turn E` 时 flush，
  而 `modules/agent/loop.ta:938-940` 对 `reason=="cancelled"` 跳过 `emit_turn_trace(E)`。
- 违反 `docs/modules/08-trace.md` 不变量「每个 B 有且只有一个同名 E」；B2 场景在此路径上等于零观测。

#### F-R5c-2（P3）`tool.exec` 的 `dur_ms` 恒为 0
`modules/agent/loop.ta:89` 写死 0 且在工具**开始**时发 `X`。实测 `sleep 25` 的 bash → `dur_ms: 0`。违反 R8.3（`X` 是 complete 事件）。

#### F-R5c-3（P2）WAL 同语义两种形状
- 正常工具结果：`{"role":"tool","toolCallId":…,"content":[…]}`（无 `toolName`）。
- steer 取消结果：`{"role":"toolResult","toolName":"bash","toolCallId":…}`。
- assistant：正常路径无 `stopReason`；只有 R5b 补写的那条取消父消息有 `stopReason:"tool_calls"`。
- 原版一律 `toolResult`+`toolName`，assistant 恒带 `stopReason`；`modules/llm/providers.ta` 已经在同时容忍两种 role，
  说明不一致已经渗到下游。压缩（R6）要以统一形状为前提。

#### F-R5c-4（P1）非 steer 取消丢掉整个工具回合
run `ab3-70551`：bash 执行中 `/abort` → 响应 0.19s（正常）、`TurnEnd(cancelled)`（正常）、哨兵文件存在（工具真跑过），
但 **WAL 只有 1 条 `user`**：`assistant(toolCall)` 与工具结果都没写。ai6 的 assistant 消息在工具**完成后**才落盘，
R5b 只给 `source=="steer"` 补写，`/abort`（`cancel_inner`）/ SIGTERM / ACP `session/cancel` 全部丢账。
原版在 `message_end`（流结束）即落 assistant，工具被打断时补 `Command canceled.` 的 toolResult。

### 对 PLAN 的影响
F-R5c-1/2 落在 B2（trace 结构），F-R5c-3/4 落在 B4（配对）与 A6（kill 全链）——这三块原计划在压缩之后做，
现在提前撞出，故 R5c 先行、R6（压缩）紧随。
