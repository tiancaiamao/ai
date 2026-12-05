# Review：steer / machine-event / bash auto-backgrounding 的异步行为

**结论先行**：新二进制的异步实现**本身是对的**（无丢失、无重复、无 deadlock、无并发重叠、无 span 泄漏），
**问题在策略**——"机器事件只在 run 边界注入"把「人优先」实现成了「机器事件无上界饥饿」，
而 bash auto-backgrounding 恰好是产生这类事件的机制，两者叠加的最坏路径已在实测中发生（161s / 22 个 model turn）。

- 分析日期：2026-11-05
- 二进制：`9e25ca6`（`feat(agent): steer in-flight, human-priority events, bash auto-backgrounding`）之后的工作树
- Session：`dc5facdf-7931-4b29-ae45-30011da8c7d0`（cwd `~/project/ai`，pid 46681，`ai serve`）
  - `~/.ai/sessions/--Users-genius-project-ai--/dc5facdf-7931-4b29-ae45-30011da8c7d0/messages.jsonl`
- Trace：`~/.ai/traces/pid46681-sessdc5facdf-7931-4b29-ae45-30011da8c7d0.{0..16}[.part-N].perfetto.json`
  - 主要分析 `.11-part-1`（04:38:57–04:42:01 UTC，414 events），并用 `.9` / `.10-part-1` / `.11-part-2` / `.12` / `.13` 做交叉验证

> 说明：trace 分片不是孤立的。`.11` → `.11-part-1` → `.11-part-2` 是**同一个 prompt run** 的轮转分片，
> 而该 run 的 prompt 就是 `Background operation op-6 completed.`
> ——即"由后台事件唤醒的 run，内部又排入了一个后台事件"，是检验新异步语义的最佳样本。

---

## 1. 摘要

| 维度 | 结论 |
|---|---|
| 人（steer）路径 | ✅ 正确：注入发生在每个 model-call 边界，0.28 / 1.74 / 1.80 / 2.07s；不打断 in-flight tool，不破坏 tool_call↔tool_result 配对 |
| 机器事件唤醒路径 | ✅ 正确：run 结束后 3–6ms 内 `agent.go:297` 弹出 → 新 run；每个事件恰好投递一次（op-1..op-9 各 1 条 user 消息） |
| 机器事件**排队时延** | 🔴 **无上界**：busy 期间只能等整个 run 结束。实测 op-7 完成 04:39:54.48 → 投递 04:42:35.87 = **161.4s / 22 个 model turn** |
| 并发正确性 | ✅ trace 内 25 次 `llm_call`、25 次 `tool_execution` 零重叠、零 span 泄漏（除跨分片边界） |
| 可观测性 | 🔴 新异步链条在 perfetto 里几乎不可见（无 op 生命周期、无 steer/event 队列事件）；`turn_start` 每个 run 只打 1 次 |
| trace 保真度 | 🟡 `cat:event` 的 instant marker 用写入时刻做 `ts`，25 次工具中 4 次 start 落到了 end 之后 |

关键指标（`.11-part-1`）：414 events / 25 `llm_call` / 25 `tool_execution` / 25 `turn_end` / 1 `turn_start` / 1 `agent_start` / 1 `agent_end`。

---

## 2. 🔴 Critical 1：机器事件饥饿——后台结果被压 161 秒

**位置**：`pkg/agent/agent.go:292`（唯一的 `popEvent` 调用点） vs `pkg/agent/loop.go:224`（steer 的 drain 点）

**证据链**（messages.jsonl + slog→trace 时间线对齐）：

```
04:39:49.58  assistant 发 bash（go test ./pkg/app ./pkg/agent，timeout=600）
04:39:49.58  toolResult: "⏳ detached as background operation op-7 ...
                          its output will arrive as a follow-up message when done.
                          You can end your turn or work on something else meanwhile"
04:39:54.48  bash.go:540  [Bash] Command completed          ← op-7 实际完成
   ...中间 22 个 model turn / 22 次工具调用（read / grep / edit / write / git）...
04:42:35.869 agent.go:490 [Agent] Prompt completed          ← 模型这轮没调工具，run 才结束
04:42:35.875 agent.go:297 Background operation op-7 completed.   ← 迟到的注入
```

op-7 的内容正是 agent 当时**需要**的验证结果（`exit=0`，`pkg/app 1.2s`、`pkg/agent 9.5s`），
它却继续做了 2 分 41 秒无关工作。更糟的是 agent 的 thinking（msg 275）写的是：

> "careful: if I stay busy, the event waits until **my turn** ends"

——它对语义的理解是错的，真实规则是"等整个 run 结束"。

**根因**：`runInnerLoop` 每个 model-call 边界调 `config.DrainSteer`（`loop.go:224`），
run 末尾还用 `HasPendingSteer`（`loop.go:344`）续命；但**没有任何 `DrainEvent` / `HasPendingEvent` 等价物**。
机器事件只在 `Agent.runMessage` 中 `processPrompt` 返回之后才被 pop（`agent.go:292`）。于是：

```
steer  等待 = 到下一个 model 边界       → 有界，实测 0.28–2.07s
event  等待 = 当前 run 剩余时长         → 无界，取决于模型何时停止调工具
```

由于 auto-bg 阈值是 5s、`go test` 常 10–20s，**detach 是主路径而不是边角**：
越是用后台化，积压越多，最后在 run 结束时集中爆发。

**实测分布**（同一二进制、同一 session）：

| op | 完成 | 注入 | 等待 | 场景 |
|---|---|---|---|---|
| op-6 | 04:37:54.73 | 04:37:55.63 | **0.9s** | run 恰好结束 |
| op-9 | 04:44:21.34 | 04:44:24.29 | 3s | run 短 |
| op-8 | 04:43:55.10 | 04:44:11.12 | 16s | run 中等 |
| op-1 | 04:19:01.55 | 04:19:38.64 | 37s | run 长 |
| op-7 | 04:39:54.48 | 04:42:35.88 | **161s** | 22 turn |

对照：人路径 steer 的排队时延（`agent.go:589 Steer queued` → `loop.go:231 Steering message injected`）：
0.282s / 1.798s / 2.074s / 1.737s。

**修复建议**（保留"人优先"，同时给机器事件上界）：

给 `LoopConfig` 增加 `DrainEvent func() string`，在 `loop.go:224` 的 steer drain **之后**、
当本边界没拿到 steer 时再取一个 event。优先级语义不变（每个边界人先机器后），
事件时延上界收敛到 1 个 turn。

配套回归测试：`TestEventInjectedWhileBusy_BoundedToOneTurn`
——busy run 中途完成一个 bg op，断言下一次 LLM request 的 messages 里已包含该事件。

修脱敏文案：detach 消息改成
"delivered when the current run ends (right after your next response without tool calls)"。

---

## 3. 🔴 Critical 2：后台事件生命周期在 trace 中完全不可见

`pkg/traceevent/config.go:181` 的 `eventNameToBit` 里，新功能没有对应的事件名：

- 没有 `background_op` span（detach → 完成）；trace 里关于 op-7 的全部线索只有一行
  `bash.go:540 [Bash] Command completed`。
- 没有 `event_enqueued` / `event_injected`（带 `op_id`、`waited_ms`），也没有 `steer_enqueued` / `steer_injected`。
- 叠加 `rotateTraceForPrompt`，op-7 的 161s 等待被切到 `.11` / `.11-part-1` / `.11-part-2` 三个文件里，
  **单看一个 perfetto 文件根本看不出来**——必须同时对齐 messages.jsonl 与 slog 才能重建。

建议新增：

| event | 类型 | args |
|---|---|---|
| `background_op` | B/E span | `op_id`, `cmd`, `exit` |
| `event_injected` | instant | `op_id`, `waited_ms`, `turn` |
| `steer_injected` | instant | `waited_ms`, `turn` |
| `event_enqueued` / `steer_enqueued` | instant | `queue_depth` |

这样"饥饿"会直接显示成：`background_op` span 已结束 161s 后才出现 `event_injected`。

---

## 4. 🟡 Medium 1：`turn_start` 每个 run 只打一次（25 : 1）

证据：`.11-part-1` 有 25 个 `turn_end`，`turn_start` 0 个；整个 run 范围内只有 **1** 个 `turn_start`。
代码：`loop.go:186` 的 `stream.Push(NewTurnStartEvent())` 在 `for` 循环**外**，
而 `NewTurnEndEvent(...)` 在循环内（`loop.go:265` / `292` / `303`）。

后果：perfetto 里无法用 turn 边界度量"事件排队跨了多少轮""单轮耗时"，只能靠 `message_end` 反推。

修复：把 `NewTurnStartEvent` 移到 `runInnerLoop` 循环顶部（`state.advanceTurn()` 之后），
或把现有的一次性事件改名为 `run_start`。

---

## 5. 🟡 Medium 2：event marker 用"写入时刻"作 ts，出现 start 晚于 end

`cat:event` 的 instant 事件带 `event_at`（真实时刻），但 Perfetto 的 `ts` 用的是写入时刻。
实测 25 次工具中 **4 次倒序**（read/write 只需 0.1–0.6ms，而 marker 延迟 1.3–3.9ms）：

```
10426.6  read   dur=1.16ms   start_marker_lag=1.61ms   <<< tool_execution_start 落在 tool span 结束之后
49577.8  read   dur=0.14ms   start_marker_lag=2.87ms   <<<
96898.1  read   dur=0.19ms   start_marker_lag=3.04ms   <<<
138448.3 write  dur=0.61ms   start_marker_lag=3.62ms   <<<
```

另：detached 那次 bash 出现 `tool_end` 比 `tool_execution` span 结束晚 **5.3ms**
（detach 结果的后处理 / 注册 op 发生在 span 之外）。

建议：instant 事件的 `ts` 直接用 `event_at` 归一化（一行改动）；
`tool_start` / `tool_end` 与 `tool_execution` span 走同一写入路径。

`cat:event` 各类 marker 的 lag 实测（median）：`message_start/end`、`turn_end` ≈ 0.01–0.03ms，
`tool_execution_end` ≈ 0.02ms，而 `tool_execution_start` ≈ **2.9ms**（max 3.86ms）——只有它系统性偏慢。

---

## 6. 🟡 Medium 3：compaction 期间到达的 steer 会多等一整个 LLM call

`/Users/genius/project/ai/pkg/agent/loop.go` 的顺序是
`drainSteer → performCompaction → hooks → llm`。

本 trace 的 auto compaction（`source: pre_llm_threshold`，262 → 60 条）阻塞 **17.0s**
（`GenerateSummary` 17002ms，跑在 loop goroutine tid=3 上）。
若 steer 在这 17s 内到达，它要等到**下一轮循环顶部**才被注入，即
`剩余 compaction + 一次完整 LLM call`（本 session LLM call 3.4–9.4s，最坏 ~26s）。

最低成本修复：`performCompaction` 之后、`streamAssistantResponseWithRetry` 之前再 drain 一次。

---

## 7. 🟢 其它观察

- **并发能力未被验证**：`maxConcurrentTools=5`（`pkg/app/rpc_handlers.go:111`）已配置，
  但样本内模型每轮只发 1 个 tool call，`tool_execution` 零重叠
  ——工具层并行是"没测到"，不是"错了"。要覆盖需要模型发多 tool call 的样本。
- **eventQueue 无深度上限**，steerQueue 有 64（`agent.go:589`）。
  长 run + 多个 bg op 会无界增长并集中注入。
- **detach 文案与真实语义不符**：见 Critical 1；模型会据此做错误的调度决策（本 session 就是活例）。
- **边界上连续两条 user 消息**（`<agent:runtime_state/>` + 事件正文，msg 322/323）：无害但语义略乱。
- **配对/顺序正确性 ✅**：detach 的 tool_call 有对应 toolResult；事件消息总在完整 turn 之后注入
  （不会插在 tool_call 与 tool_result 之间）；op-7（完成于 04:39:54）先于 op-8（完成于 04:43:55）投递，FIFO 未乱序。

---

## 8. 修复清单（按优先级）

1. [Critical] `LoopConfig.DrainEvent`：model 边界人先机器后，机器事件时延上界 = 1 turn；
   修正 detach 文案；补 `TestEventInjectedWhileBusy_BoundedToOneTurn`。
2. [Critical] trace 补 `background_op` / `event_injected` / `steer_injected`（含 `waited_ms`）。
3. [Medium] `turn_start` 归位到循环内（或改名 `run_start`）。
4. [Medium] `cat:event` instant 事件的 `ts` 采用 `event_at`。
5. [Medium] `performCompaction` 之后补一次 drain。
6. [Suggestion] eventQueue 加上限（与 steer 的 64 对齐）。