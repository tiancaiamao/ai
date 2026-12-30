# ISSUE 20261224-dup-prompt-parallel-turns：同一 run 内用户消息双投递、双 agent turn 并行应答

- **日期**：2026-12-24 09:52 — 10:05（观察窗口）
- **发现途径**：用户在与 claw run 对话时发现「go 版 `ai send` 回复 ok 但不执行命令，TUI 里却正常执行」，排查会话 WAL 时暴露本问题
- **状态**：待复现 / 来源未定夺（用户双发 vs 服务端重投递，未区分）
- **严重度初判**：P0 候选（会话正确性：上下文分叉、双份工具副作用、回复互相矛盾）

## 环境

- run：`a1798077116522-58130-1`（TA 后端）
  - 进程：pid 58130 `tavm -q 6/build/ai6.tabc serve --id-file /tmp/ai6-run-556124901.id --role claw --model ollama/qwen`
  - 驱动：pid 58119 `ai run6 --role claw --model ollama/qwen`（Go TUI 前端 + TA 后端，正常形态）
  - run 目录：`~/.ai/runs/a1798077116522-58130-1/`（control.sock / run.json / events.jsonl 齐全）
- 会话 WAL：`~/.ai/sessions/--Users-genius-project-ai--/session-a1798077116522-58130-1-1798077116643/messages.jsonl`
- 干扰项排除：同期另有一个 **Go 版** `ai serve`（pid 3907，独立 run）在跑，但本 issue 所有证据都落在 TA run 自己的 WAL 内，与其无关。

## 现象

### 1. 每条用户消息都被投递两次（毫秒级间隔，两条独立 user 条目）

会话 WAL 实录（seq / UTC 时间 / 内容）：

| seq | 时间 | 内容 | 备注 |
|-----|------|------|------|
| 2 / 3 | 01:52:51.424 / .426（2ms） | "你好" × 2，完全相同 | 产生**两条不同的** assistant 回复（seq 4 "👋 版" / seq 5 "😊 版"） |
| 6 / 7 | 01:54:52.332 / .359（27ms） | "今天星期几" / "今天星期几？" | 同样两条回复（seq 12 / 13，措辞不同） |
| 50 / 51 | 02:02:27.288 / .355（67ms） | 同一问题的两个不同文本版本（简版 / 全版） | 两个 turn 都在处理，其中一个直到观察结束仍在跑 |

TUI 实例（seq 51 对应的回答者）的上下文里只收到其中一份，但**首条消息以 "你好\n你好" 合并形态到达**（两份被拼成一个 prompt），与 WAL 中两条独立 user 条目的形态不一致——投递路径与落盘路径的对应关系不明。

### 2. 两个 agent turn 在同一 WAL 里交错写入（并行而非排队）

- seq 52—68 区间存在**不属于任一可见实例**的工具调用：`ls ~/.ai/sessions`、`cat run.json`、`which ai; ai version`、以及 **seq 68 的 `ai send --id a1798077116522-58130-1 --wait "ping"`**。
- 该 send 成功（exit=0，输出 `user: ping`），并作为 seq 70 的 user 消息进入**另一个** turn 的上下文——即「另一个我」给「这个我」发了消息，两条平行调查线在同一文件里 interleaved。
- 工具结果配对正常（call/result 各自成对），说明不是日志重放，而是两个真实的并发 turn。

### 3. 用户可见症状（本 issue 的起因）

用户经 go 版 `ai send --id <id>` 发送指令时，收到的回复是 "ok" 而**没有执行命令**；同一内容在 TUI 通道的 turn 里却被正常执行。协议层已排除（见下），最可能是**两个并行 turn 上下文不同**（或落到不同 agent actor / 不同 sid），send 通道的回答者缺少 TUI turn 的上下文，或模型（ollama/qwen）在该上下文下只回了确认词。

## 已排除的方向

- **go/TA 入口不兼容**：排除。go 版 `ai send`（`/Users/genius/go/bin/ai`）对本 run 实测连通：`--wait "ping"` exit=0、消息送达并被处理；flag 与错误路径（`no running run found matching ...`）正常。两边共享 `~/.ai/runs/<id>/run.json` + control.sock + ACP wire 协议（`session/new`/`session/prompt`），TA 侧 `serve_acp_socket`（main.ta W2-4：ACP 优先、legacy 降级）与 go 客户端兼容是刻意设计。
- **多 serve 进程抢同一 run**：排除。本 run 只有一个 serve（58130）。

## 待查方向（按怀疑度排序）

1. **TA serve 内部重复投递**：同一入站 prompt 被投递给 agent 两次（两次 `enqueue`/两个 turn）。重点排查 #544 的 `wire_acp_event_fanout`（legacy ctl 事件总线 ↔ ACP live 面双写）与 D-11 per-sid agent registry：是否存在「legacy 路径 + ACP 路径各触发一次 turn」。
2. **per-sid agent 分叉**：不同连接（run6 TUI vs `ai send`）是否各自 `session/new` 落到不同 sid → 不同 agent actor → 上下文分叉，但共享同一 session store 追加写。run.json 的 `session` 字段（`session-a1798077116522-58130-1-1798077116643`）与 main.ta:1580 注释「ACP server 的 sid 取自 deps 的 sid_box，必须与 run.json / legacy ctl 同一 sid」是核对锚点。
3. **客户端双发**：用户是否在 TUI 与 `ai send` 两个通道同时操作（未与用户确认）。但 "你好"×2 仅 2ms、且两版本文本不完全相同（"今天星期几" vs "今天星期几？"），人工双发难以解释 2ms 间隔与文本漂移，倾向服务端问题。

## 建议的复现步骤（受控）

1. 干净环境起 `ai run6 --role <role> --model <fake/真实模型>`（或 `6/bin/ai serve --id testxxx` + 手工 ACP 连接）。
2. **只走一个通道**发一条消息（只 TUI，或只 `bin/ai send`），观察 WAL：user 条目应为 1 条、assistant 回复 1 份。
3. run 空闲时再并发发起第二个连接 `ai send`，观察是否出现第二条 user 条目 / 第二个并行 turn。
4. 每步记录：WAL seq、`events.jsonl`、inspect.sock 内窥（TA 专属通道）、trace。

## 影响面

- 会话正确性：同一问题两份回答、上下文分叉，用户无法分辨哪个是「真」回复。
- 安全性：两个并行 turn 各自执行工具（bash/edit），副作用双份且交错，WAL 的 parentId 链可能不再线性。
- 子 agent 编排：技能书以 `serve --id-file` + `ai send --wait` 为标准手顺，若 send 触发的 turn 与宿主 turn 并行分叉，编排语义（等待、steer、TurnEnd 判定）全部失真。

---

## 更新（2026-12-24 10:40）：trace span 取证定位根因

用 `6/vendor/tinyactor/tools/trace_decode` 解码 `trace-000001.bin`，按 prompt span
（span 前缀格式 `a<连接建立ms>-<pid>`）分组，得到决定性证据：

### 证据 1：每条重复消息是**两条独立 ACP 连接**各发一次 `session/prompt`

| 消息 | 连接1（actor pid 82） | 连接2（actor pid 88） | 间隔 |
|------|------|------|------|
| 你好 / 你好 | `a1798077171424` | `a1798077171461` | 37ms |
| 今天星期几 / 今天星期几？\n | `a1798077292332` | `a1798077292359` | 27ms |
| 那为什么…会失败呢？ / 但是为什么…不兼容呀？ | `a1798077747288` | `a1798077747355` | 67ms |
| 先去记录一个issue… / 先记录一个 issue…\n | `a1798078578299` | `a1798078578660` | 361ms |

- span 前缀 = 连接建立时间戳，每对都不同 → **两次独立请求，不是服务端复制一条**。
- 两份文本有差异（标点、空格、结尾 `\n`）→ 不是机器镜像，是同一意图在两个通道各提交一次。
- **并非每条都双**：`你看看…`、`ping`、`从trace中…` 均单份单 actor → 与发送方式相关，非系统性服务端重复。

### 证据 2：服务端 bug —— 同 run 多连接各自建 actor，不串行化

- 每条连接 `session/new` 创建**全新 agent actor + 新 sid**（pid 82 / pid 88 两个常驻 actor 并行跑 turn）。
- 违背代码自身设计意图：`main.ta:1580` 注释「ACP server 的 sid 取自 deps 的 sid_box，必须与 run.json / legacy ctl 同一 sid」；
  `acp_reuse_start_one`（D-10/D-11）的常驻 actor 复用只对**同一 sid** 生效，跨连接同 run 无收敛。
- 后果链：两个 sid → 两个 actor → 两个并行 turn → 同一 session store 交错写、
  工具副作用双份、上下文分叉（pid 88 = 本 claw 实例，只持有每对的第 2 份拷贝）、
  token 双份消耗（trace 中 in=40-49K tokens、单次 LLM 24-34s 的膨胀与此直接相关）。
- Go 版 serve 是单 agent 模型，天然免疫；TA 版缺这层约束。

### 证据 3：延迟构成（回答"命令到执行浪费在哪"）

以「今天星期几？」turn 为例，prompt→首个工具执行 = 733ms：

| 阶段 | 耗时 |
|------|------|
| prompt→turn_start（agent_start/event_loop/user 落盘） | ~1ms |
| turn_start→llm_call（上下文组装） | ~15ms |
| **LLM 推理（ollama/qwen, in=5185 out=50）** | **716ms（97.7%）** |
| llm_end→tool_start→tool_end（分发+执行） | ~9ms |

框架固定开销 ~20ms，可忽略；长会话的"浪费"在 LLM 时长随上下文膨胀（5K→49K tokens，0.7s→34s）。

### 根因定性（待用户确认双发来源后定稿）

- **触发条件**：同一 run 被两条 ACP 连接并发提交（用户双通道发送，或存在第三方发送方——待确认）。
- **服务端 bug**：TA serve 对同 run 的多连接没有单 session 约束/串行化，每连接独立建 actor 并行应答。
- **修复方向**：同 run 的所有 ACP 连接收敛到 run.json 同一 sid，复用常驻 actor；
  忙时按 ACP 语义排队（enqueue）或按 busy 策略拒绝，而非各建各的。
- 附：go `ai send` 对本 run 连通性已实测正常（exit=0），入口协议兼容无问题。
