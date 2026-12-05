# review-async-behavior-steer-events-autobg.md 核实（原版 @ ae5b307）

> 背景：该评审针对二进制 `9e25ca6`（工作树日期 2026-11-05）。当前 HEAD 已由 `4d4b3ef`（回退 steer-queue loop）与 `5876633`（回退 bash auto-backgrounding）撤销其主要机制，因此凡描述已删除机制的条目判「过时」。

## A. 文档声明清单

- **D1** 人（steer）路径：注入发生在每个 model-call 边界（0.28–2.07s），不打断 in-flight tool、不破坏 tool_call↔tool_result 配对。（`review-async-behavior-steer-events-autobg.md:24,59-61`）
- **D2** 机器事件唤醒路径：run 结束后 3–6ms 内由 `agent.go:297` 弹出并起新 run，每个事件恰好投递一次。（`:25,37,49`）
- **D3** 机器事件排队无上界：busy 期间只能等整 run 结束；op-7 实测 161.4s / 22 个 model turn。（`:26,35-68,73-79`）
- **D4** 并发正确性：trace 内 25 次 `llm_call` / 25 次 `tool_execution` 零重叠、零 span 泄漏。（`:27`）
- **D5** 可观测性：新异步链在 perfetto 里不可见——无 `background_op` span、无 `event_injected`/`steer_injected`/`event_enqueued` 事件。（`:28,98-115`）
- **D6** `turn_start` 每个 run 只打一次，而 `turn_end` 有 25 次；`NewTurnStartEvent()` 在 `for` 循环外、`NewTurnEndEvent()` 在循环内。（`:121-125`）
- **D7** `cat:event` instant marker 带 `event_at`，但 Perfetto `ts` 用写入时刻；25 次工具中 4 次 start 落到 end 之后。（`:29,134-152`）
- **D8** loop 顺序为 `drainSteer → performCompaction → hooks → llm`；compaction 期间到达的 steer 要多等一次完整 LLM call。（`:157-169`）
- **D9** `maxConcurrentTools=5`（`pkg/app/rpc_handlers.go:111`）已配置，样本未触发工具并行。（`:173-175`）
- **D10** `eventQueue` 无深度上限、`steerQueue` 有 64（`agent.go:589`）；长 run 会无界积压。（`:176-177`）
- **D11** detach 文案“output will arrive as a follow-up message when done / end your turn or work on something else”与真实语义（等整个 run 结束）不符。（`:43,178`）
- **D12** 配对/顺序正确：detach 的 tool_call 有对应 toolResult；事件消息总在完整 turn 之后注入，op-7 先于 op-8 投递（FIFO）。（`:180-181`）
- **D13** 修复清单：`LoopConfig.DrainEvent`、修正 detach 文案、`TestEventInjectedWhileBusy_BoundedToOneTurn`、trace 新增 4 类事件、`event_at` 归一化、eventQueue 上限。（`:185-193`）

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 与代码冲突 | `pkg/agent/agent.go:481-524`；`pkg/agent/loop.go:207-221` | HEAD 的 steer 是 `cancel()` → 等 `a.mu` → 新 context → `Prompt()`，**不是** model 边界 drain；会取消 in-flight 工作，与“不打断”相反。 |
| D2 | 过时 | `pkg/agent/agent.go:193-211`；`pkg/agent/agent.go:83` | 无 `popEvent`；“follow-up”由 `followUpQueue chan string` 在 `processPrompt` 返回后消费。机制整体已被 `4d4b3ef` 回退。 |
| D3 | 过时 | `pkg/agent/agent.go:196-211`；`pkg/agent/loop.go:203-207` | 无 `eventQueue`/`DrainEvent`；current run 结束后才处理 follow-up 的语义仍存在，但“机器事件由 auto-bg op 注入”的实现已被 `5876633` 删除，161s 样本不可复现。 |
| D4 | 过时 | `pkg/agent/loop.go:126-128`；`pkg/tools/bash.go:517-520` | 现有工具执行路径与 trace 事件名仍在，但该 trace 属于已回退二进制；HEAD 无对应 25/25 样本可证。 |
| D5 | 准确 | `pkg/traceevent/config.go:183-238` | `eventNameToBit` 中确无 `background_op` / `event_injected` / `steer_injected` / `event_enqueued`；评审的“看不见”在 HEAD 仍成立（且 auto-bg 已被移除）。 |
| D6 | 准确 | `pkg/agent/loop.go:176`；`pkg/agent/loop.go:239,266,277` | `NewTurnStartEvent()` 确在 `for` 外，`NewTurnEndEvent` 在循环内多个分支；注意实际行号已从 186 变为 176。 |
| D7 | 过时 | `pkg/traceevent/perfetto.go:84-91`；`pkg/traceevent/trace.go:29-34` | HEAD 无 `cat:event`/`event_at` 符号；instant 事件 `ts` 由 `TraceEvent.Timestamp` 决定，`Log()` 里就是 `time.Now()`——评审描述的旧 bridge 已不存在。 |
| D8 | 部分准确 | `pkg/agent/loop.go:207-221` | 顺序“compaction → hooks → llm”仍成立（`210` → `214-219` → `221`）；但 `drainSteer` 这一步在 HEAD 不存在，故“steer 多等一次 LLM call”的推论不成立。 |
| D9 | 过时 | `pkg/app/rpc_handlers.go:99`；`pkg/config/config.go:59` | HEAD 只从配置读 `MaxConcurrentTools` 并打日志，没有硬编码 `=5`；评审给出的行号 111 已漂移。 |
| D10 | 过时 | `pkg/agent/agent.go:83,137`；`pkg/agent/loop.go:88-91` | 无 `eventQueue`/`steerQueue`/64 上限；唯一的消息队列是 `followUpQueue`，容量 100。 |
| D11 | 过时 | `pkg/tools/bash.go:503-520` | 当前 bash 工具只有普通完成/取消路径，无 detach 文案、无 op 注册；该文案随 `5876633` 被删除。 |
| D12 | 过时 | `pkg/agent/agent.go:198-211`；`pkg/agent/agent.go:547-551` | follow-up 的确在完整 `processPrompt` 之后按 FIFO 消费，但“detach 的 toolResult 配对 / op-7 先于 op-8”依赖已删除的 bg op 机制，不能作为 HEAD 契约。 |
| D13 | 仅是计划未实现 | `pkg/agent/loop.go:88-91`（`LoopConfig` 无 `DrainEvent`）；`pkg/agent/loop.go:207-221`；全仓无 `TestEventInjectedWhileBusy_BoundedToOneTurn` | 未找到证据：没有 `DrainEvent` 字段、没有该测试、没有 `background_op` 事件名、没有 eventQueue 上限；只有“把 `turn_start` 移进循环/改名”这一条也未落实（`loop.go:176`）。 |

## C. 代码里有、文档没写的重要行为

1. `pkg/agent/agent.go:481-496` — 当前 steer 语义是取消 + 重建 context + 新 prompt；`a.mu <- struct{}{}` 等待旧 loop 退出后才能动 `AgentState`，这是配对安全的新依据。
2. `pkg/agent/agent.go:500-502` — steer 把 `ToolCallsSinceLastTrigger` 归零，避免继承旧 loop 的 compaction 节奏；评审完全没有这条。
3. `pkg/agent/agent.go:200-207` — 若 follow-up 排队期间发生 cancel，消息会**放回队列**（队列满则丢弃）并在下一次 run 用新 ctx 处理；这是“无丢失”的现行实现。
4. `pkg/agent/agent.go:137` — `followUpQueue` 容量 100（不是评审说的 64），满时 `FollowUp()` 返回错误（`agent.go:547-551`）。
5. `pkg/app/rpc_app.go:398-433` — busy 时三种行为 `steer` / `followUp` / `reject` 由 `busy-mode` 决定；这是当前事实上的“人优先”策略。
6. `pkg/app/rpc_handlers.go:109-116` — `steering-mode` 与 `follow-up-mode` 都接受 `all|immediate|one-at-a-time`；`rpc_setup.go:253-254` 默认分别是 `all` 与 `one-at-a-time`。
7. `pkg/app/rpc_app.go:414-416`、`pkg/app/rpc_help_handlers.go:32-34` — `one-at-a-time` 用 `pendingSteer` 拒绝重复 steer；代码中没有对 `immediate` 的分支判断（只校验合法性）。
8. `pkg/agent/loop.go:155-166` — runtime_state 在 turn 边界冻结成**持久化 user 消息**而非每请求临时注入，理由是保持 append-only 与 prefix cache；评审的队列语义不涉及这点。
9. `pkg/agent/llm_stream.go:77-81` — skills + AGENTS.md 前缀在**每次 LLM 调用前**插入首个 user 消息之前，审计异步行为时不能忽略这段固定前缀。
10. `pkg/traceevent/perfetto.go:112-114` — instant 事件统一用 `s:"t"` thread-scoped，不再有评审所说的 `event_at` 字段。
11. `pkg/agent/agent.go:229,411` — trace 每个 prompt 会 `rotateTraceForPrompt`，跨 turn 观察必须合并多个文件；评审的实践建议仍适用，但具体分片机制已变。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1 | steer 在 model 边界 drain（评审时）；HEAD 为 cancel + 新 prompt（`agent.go:481-524`） | `modules/agent/loop.ta:971-972`、`docs/modules/06-agent.md:36` cancel 当前回合并置于队列最前 | 一致（按 HEAD） |
| D2 | follow-up 在 prompt 结束后消费（`agent.go:196-211`） | `docs/modules/06-agent.md:64-69` 外层 actor 独占 queue，turn 结束后启动下一个 prompt | 一致 |
| D5 | 无 bg-op / inject 类 trace 事件（`config.go:183-238`） | `docs/modules/08-trace.md:31-42` TraceEvent name 自由字段，未定义这些事件 | 一致 |
| D6 | 每 run 一次 `turn_start`、多次 `turn_end`（`loop.go:176` vs `:239`） | `docs/modules/06-agent.md:101,120` 外层每 turn 恰好一对 `TurnStart`/`TurnEnd` | 行为不同（ai6 与评审的“问题”一致，但按外层 turn 计） |
| D8 | compaction 在 hooks/LLM 之前（`loop.go:210-221`） | `modules/agent/loop.ta:806-810`；`docs/modules/06-agent.md:61` | 一致 |
| C5 | busy-mode 三行为 steer/followUp/reject（`rpc_app.go:414-433`） | `modules/ctl/server.ta:92-100,141-166` 同样三行为 | 一致 |
| C6 | steering/follow-up-mode 三模式 + 默认值（`rpc_setup.go:253-254`） | `modules/ctl/server.ta:142,157` 只读 `one-at-a-time`，默认 `all`；无 `immediate` 分支 | 行为不同 |
| C8 | runtime_state 冻结为持久化 user 消息（`loop.go:155-166`） | 未实现（ai6 无 runtime_state 冻结消息；`modules/agent/loop.ta` 无对应符号） | 缺失 |
| C9 | AGENTS+skills 前缀每 LLM 调用注入（`llm_stream.go:77-81`） | `docs/modules/06-agent.md:102,162` R6.13 固定顺序 | 一致 |
| C11 | trace 按 prompt 轮转（`agent.go:229,411`） | `docs/modules/08-trace.md:52` 只定义每 run 一个 `trace.jsonl`，无轮转 | 缺失 |

## E. 建议

- **纳入设计**：当前 HEAD 的 steer = cancel + 等待旧 loop 退出 + 新 prompt（`agent.go:481-524`），以及 busy 三行为（steer/followUp/reject）——这才是事实上的行为标准。
- **纳入设计**：`one-at-a-time` 对 steer / follow-up 的拒重逻辑（`rpc_app.go:414-416`、`rpc_help_handlers.go:43-45`）与默认模式值。
- **修正后纳入**：评审关于“机器事件无上界饥饿”的结论——把证据改成 HEAD 仍存在的 follow-up 队列语义，而不是已删除的 auto-bg op。
- **修正后纳入**：`turn_start` 的粒度——评审建议每内层回合一次；ai6 已明确按外层 turn 一次，需在设计里标注为有意偏离。
- **只作背景**：161s 实测时间线、trace 分片编号、具体 op 编号（都是已回退二进制的证据）。
- **丢弃**：`DrainEvent` / `eventQueue` 上限 / `background_op` 事件 / `event_at` 归一化等修复清单（HEAD 无对应机制）。

## F. 需要用户拍板的问题

1. ai6 是否明确采用 HEAD 的 steer = cancel + 新 prompt 语义，而不是评审建议的 “model 边界 drain，不打断 in-flight tool”？
2. ai6 的 `TurnStart` 是否坚持“每个外层 turn 恰好一次”（与原版 HEAD 一致、与评审的修复建议相反）？
3. `steering-mode` / `follow-up-mode` 三模式是否全量纳入，还是只保留 ai6 当前已实现的 `one-at-a-time` 拒重？
4. follow-up 队列是否需要固定容量与满时行为（原版为 100、满则报错；评审建议给机器事件队列上限）？