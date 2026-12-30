# 06 — agent loop（核心状态机）

## 1. 职责 / 非职责

**职责**：把一次 prompt 变成确定性的回合。分两层：内层「工具回合循环」反复调用 LLM 并执行 tool_call 直到拿到最终响应；外层「完整 turn 循环」管理 prompt 队列与取消，并在内层结束时写最终 WAL、发出唯一一个 `TurnEnd`。

**非职责**：不实现 SSE / 工具 / 压缩算法（全部通过 `Deps` 注入）；不持有文件句柄或 socket；不做 CLI 解析；不决定 trace 格式（只发事件给 trace actor）。

## 2. 可观测边界（黑盒视角）

| 观测点 | 形式 | 例子 |
|---|---|---|
| 输入 | `Prompt` 消息 + `Deps` 注入函数 + sink Pid | `{text:"读 a.txt", maxTurns:2}` |
| 输出 1 | 发给 sink 的 `TurnEvent` 序列 | `TurnStart, TextDelta("ok"), TurnEnd(reason=done)` |
| 输出 2 | 调用 `deps.llm_stream` 产生的请求（fake LLM 记录） | 第 2 轮请求含 tool message |
| 输出 3 | 调用 `deps.tool_execute` 的记录（fake tools 记录） | 3 个并发调用 |
| 输出 4 | 调用 `deps.wal_append` 的记录（fake session 记录） | user / assistant / tool / compact entry |
| 输出 5 | 调用 `deps.trace_emit` 的记录 | span 边界事件 |
| 错误输出 | `Error(msg, stack)` 事件 + `TurnEnd(reason=error)` | 不抛异常、不挂起 |
| 不依赖 | 具体 llm / tools / context / session / trace 实现 | 只依赖窄接口 |

**关键**：agent 的正确性完全由这 5 类记录判定。测试里所有 deps 都是 fake，因此不需要真 LLM / 真子进程 / 真文件。

## 3. 契约

```ta
type Prompt = {
  sessionId: String, text: String, role: String,
  maxTurns: Int,               // 内层工具回合上限；0=不限（与原版一致），不是外层 turn 数
  source: String               // "user" | "subagent" | "send"
}
type TurnEvent {
  TurnStart; TextDelta(s: String); ThinkingDelta(s: String);
  ToolStart(id: String, name: String, args: String); ToolEnd(result: ToolResult);
  CompactionAsk; CompactionStart(info); CompactionEnd(info);
    // #518：info 为 CompactionInfo 形状 JSON（原版 pkg/agent/event.go:77-92，
    // 全字段 omitempty；失败带 error，成功带 type/after/summary/tokens_*）。
    // watch TUI 文案对齐 subcommand/run/tui/event_parser.go:639-664。
  TokenUsage(in: Int, out: Int);
  Error(msg: String, stack: String);
  TurnEnd(reason: String)              // done | cancelled | max_turns | error
}
type Deps = {
  // W5-D6：按代码现状同步（旧文档/审计称 17 字段；字段逐项见 modules/agent/types.ta）。
  // ctx_build 传顶层 system 与消息列表；返回的新列表由 deps 构造，agent 只读结果。
  llm_stream: fn(LLMRequest, Pid) -> Pid,
    tool_execute: fn(session_id, call_id, name, args_json, ExecCtx) -> ToolResult,
  ctx_build: fn(String, List(LLMMessage)) -> List(LLMMessage),
  ctx_compact: fn(List(LLMMessage), ContextDeps) -> CompactResult,
  ctx_decide: fn(Int, Int, BudgetCfg) -> CompactDecision,
  wal_append: fn(WalEntry) -> Unit,
  trace_emit: fn(TraceEvent) -> Unit,
  now: fn() -> String, new_id: fn() -> String,
  model: config.Model, system: String, toolNames: List(String),
  execCtx: tools.ExecCtx, budget: context.BudgetCfg,
  ctx_tokens, ctx_compact_ctx, ctx_ask, events_mirror, // 注入函数/值
  toolSpecs: List(llm.ToolSpec)
}
// 双层入口：外层只发一次 TurnEnd；内层只跑工具回合，绝不发 TurnEnd。
// LoopResult = { reason: String, finalMessage: Message, cancelled: Bool }
fn run_turn(req: Prompt, deps: Deps, sink: Pid) -> Pid
fn run_tool_call_loop(req: Prompt, deps: Deps, sink: Pid) -> LoopResult
fn cancel(agent: Pid) -> Unit
fn enqueue(agent: Pid, p: Prompt) -> Unit
```

**不变量**：
- **双层边界**：`run_tool_call_loop` 不发 `TurnEnd`；`run_turn` 在它返回后恰好发一个 `TurnEnd(reason)`。
- 每个 turn 的事件流**以 `TurnStart` 开始，以恰好一个 `TurnEnd` 结束**；中间可以有任意多个其他事件（来自多个内层工具回合）。
- `maxTurns` 只计内层工具回合：每次 LLM `Done` 后递增；仅当 `maxTurns>0` 且达到上限时才退出内层，由外层发 `TurnEnd(reason=max_turns)`。
- `ToolStart` 的数量 = 被执行的工具调用数；`ToolEnd` 一一对应且**所有 ToolStart 先于所有 ToolEnd**（同一次 LLM 响应内）。
- 发给 LLM 的第 n+1 轮请求中，工具结果的顺序与第 n 轮 tool_call 的顺序一致（与完成顺序无关）。
- cancel 后不再产生 `TextDelta`/`ToolStart`/`wal_append`。
- `run_turn` 永不抛异常。

## 4. 状态归属与并发

- **外层 agent actor** 独占：`messages`（当前上下文）、`queue: List(Prompt)`、`cancelled` 标志、当前内层的 Pid、`autoCompactionEnabled`、idle timer 与 `idleEpoch`。`TurnStart`/`TurnEnd` 由它发；它决定下一个 prompt 何时启动。
- **内层工具回合状态**由 `run_tool_call_loop` 持有：`stepIndex`（已完成的 LLM 响应数，用于 `maxTurns`）、`pendingToolCalls`、`awaitingTools`。它只发 `TextDelta`/`ToolStart`/`ToolEnd`/`TokenUsage`/`Compaction*`，**不发 TurnEnd**。
- LLM streaming actor 与工具执行 actor 由 deps 创建；外层持有它们的 Pid 以便 cancel，内层只发消息。
- `TurnEnd` 后由外层按 `R5.11–R5.15` 安排 idle compaction；新 prompt 会提升 `idleEpoch` 取消 stale timer，正在运行的 idle compaction 会阻塞入队直到结束。
- `enqueue` 在 turn 运行中只入队；外层收到 `TurnEnd` 后立即按顺序启动下一个 prompt（保证 `send --wait` 不打断当前 turn）。
- 同一 session 只有一个 agent actor；多 session 由 ctl 层启动多个进程。

## 5. 状态机与行为规则

```
外层（每个 prompt 一次）：
  Idle → Building → [内层工具回合循环] → Finishing → Done
                         ↓                    ↓
                     Cancelled            Error → Done

内层（可重复多次，不发 TurnEnd）：
  AwaitingLLM → Streaming → ToolExec → (Compacting → Streaming) → Final
                    ↓           ↓
                 Error      Cancelled
```

- **R6.1** `Building`：写 user message 到 WAL，构造 system+messages+tools，发 `TurnStart`。
- **R6.2** LLM `ToolCallDelta` 按 id 聚合；收到 `Done` 时把每个 call 的 `args_delta` 拼成完整 JSON 再解析。解析失败 → 发 `Error("invalid tool args", ...)`，并把一条 `ok:false` 的 tool_result 回喂 LLM，不崩溃。
- **R6.3** 同一次响应的 tool_call 全部执行：先为每个发出 `ToolStart`，然后并发调用 `deps.tool_execute`；全部完成后按**原顺序**发 `ToolEnd` 并写 tool message 到 WAL；内层回到 `AwaitingLLM`，**不发 TurnEnd**。
- **R6.4** 未知工具名直接产生 `ok:false` 的 tool_result（不调用 deps.tool_execute），继续下一轮。
- **R6.5** `maxTurns` 默认 **0 = 不限**（与原版 `LoopConfig.MaxTurns` 一致）：每次 LLM `Done` 后内层 `stepIndex+1`；**仅当 `maxTurns>0` 且达到上限且仍有 tool_call** 时才退出内层并返回 `LoopResult{reason=max_turns}`，由外层写截断说明并发 `TurnEnd(reason=max_turns)`。默认路径不会因轮数截断；仍可被 cancel / LLM error 结束。
- **R6.6** 每次新的 LLM 请求前调用 `ctx_decide`；若 `Ask` 发 `CompactionAsk`，若 `Force`/问LLM同意则 `CompactionStart → ctx_compact → CompactionEnd → wal_append(compact entry)`。
- **R6.7** `LLMEvent.Error`：除 `context_length`（按 R6.14 恢复）外不再内部重试（重试由 llm 层负责），发 `Error(msg, stack)` + `TurnEnd(reason=error)`；WAL 中不留 assistant message。**`stack` 由 llm 层在源头抓取（见 02-llm.md），agent 原样透传进 `types.Error(msg, stack)`，不重抓**——跨 actor 栈不同，消费点重抓会指错位置。`msg` 取 `llm.Error.message`（原 `kind` 诊断仅少数路径仍借第二槽承载，见 `tests/ORIGIN.md`）。
- **R6.8** `TextDelta`/`ThinkingDelta` 直接转发到 sink；`Done` 时发 `TokenUsage` 并把完整 assistant message（含 toolCalls 或文本）写 WAL。整个工具调用批次按原顺序作为一条消息追加；收到 WAL 确认后，才启动 worker 或生成守卫软反馈。追加失败发 `Error` 与唯一的 `TurnEnd(error)`，不把被拒绝的调用写入上下文，不发 `ToolStart`，不请求下一轮模型。内层不把 `Done` 变成 `TurnEnd`。
- **R6.9** cancel：外层向 LLM actor 与所有在途工具发 cancel；等待内层返回后由外层发 `TurnEnd(reason=cancelled)`；不写 assistant/tool message，user message 保留。
- **R6.10** `send --wait` 入队的 prompt 在**外层**当前 TurnEnd 后启动新 turn，使用同一 session 的上下文（因此能看到上一轮结果）。
- **R6.11** trace：`turn` 为 B/E span，`turn_start`/`turn_end` 为 I 镜像；工具调用为 `tool_execution` B/E + `tool_start`/`tool_end` I（#469 对齐原版）；`CompactionStart/End` 为 I 镜像；`TextDelta` 为 C 事件（见 08-trace.md）。
- **R6.12** 双层边界：一次 prompt 内无论内层跑几个工具回合，外层只发一次 `TurnStart` 与一次 `TurnEnd`；`TurnEnd.reason` 取自内层 `LoopResult`（`done`/`max_turns`/`cancelled`/`error`）。
- **R6.13** 每次 LLM 请求前由注入的 `ctx_build` 在 `messages[0]` 放**一条** `role=user` 消息：`<agent:skills>` 在前、`<agent:instructions>` 在后，以 `\n\n` 拼接；空块省略，两块皆空则整段省略，请求从真实 user 输入开始。system 保持顶层字段且不含 skills / instructions / cwd。旧文案的 instructions→skills 两条消息顺序错误，**非等价行为**，已撤销。
- **R6.14** `Error(kind=context_length)`：每个 session 最多一次自动恢复——调用注入的 `ctx_compact` 写 compact entry 后以相同请求重试；再次 `context_length` 则发 `Error` + `TurnEnd(reason=error)`，不再恢复。
- **R6.15** 同一 session 内每个 LLM 请求的顶层 `tools` 数组集合与顺序固定：`Deps.tool_specs` 在装配期算定并逐请求复用，agent 不重排、不去重；wire 形状按 `llm_request_json` `json` 中的 `tools` 数组逐字比较（顺序变化会改变 tools hash，属缓存前缀破坏）。
- **R6.23**（#469 对齐原版 agent.go/prompt.go）一次 prompt 的外层边界发 `prompt B/E`（args.message）、`agent_start/agent_end I`、`event_loop B/E`（turn_count）；user/assistant 消息发 `message_start/message_end I`（role/stop_reason）。三层 spanId 各由 `new_id` 分配，`parentSpanId` 串成 `prompt→agent_start→event_loop`；三层 E 在本 turn 的 `turn E` 之后、prompt 收尾时发出（对齐原版 `defer span.End()`）。jsonl 逐条落盘不丢尾部事件；perfetto 只在 `turn E` flush，故末 prompt 的尾部事件要等下一次 flush（文件切分另案）。
- **R6.24**（#472 遗留，局部偏离 R5.9）压缩失败（`compact-llm-failed`/`failed`）且重新 decide 仍为 Force（context ≥ 硬阈值）→ 发 `Error("compact-llm-failed")` 后以 `TurnEnd(reason=error)` 终止 turn，不再循环重压；低于硬阈值保持 R5.9 no-op 继续。session WAL 完好，人工 `/compact` 或 LLM 恢复后可继续。诱因 run a1796710384673：压缩失败后带着 100k+ tokens 继续循环直至 heap 触顶。
- **R6.25**（P0-2，对齐原版 `pkg/agent/tool_guard.go`）LLM `Done` 带回 `toolCalls` 时**先过 tool loop guard 再决定执行**。两种 loop 形状都拦：连续同签名（归一化工具名 + 参数签名）超过 6 次；周期 2 / 3 的短重复模式观测超过 4 次（相邻签名不同，单靠连续计数永不触发）。命中先**软反馈**（每 turn 最多 2 次）：被拦下的每个 call 各回一条 `role=toolResult` 的 `[Loop guard] Repeated identical tool call detected: <reason>` 自纠建议（`toolName` 用归一化名），不执行工具、不发 `tool_start`/`tool_end`，assistant 消息照 R6.8 落盘后重新请求 LLM。反馈用满且工具输出自上次拦截起**没有变化** → **硬中断**：assistant 消息去掉全部 `toolCalls`、追加 `\n\n[Loop guard] Stopped repeated tool execution to prevent an infinite loop.\nReason: <reason>`、`stopReason=aborted`，再给模型一次收尾轮（每 turn 一次），收尾轮仍命中即 `TurnEnd(done)`。工具输出还在变化（合法轮询）时只发软反馈不硬中断，reason 追加 ` (output is changing - likely polling, not stuck)`。两个分支都发一条 `tool_loop_guard_triggered` trace（`reason`/`call_count`/`hard_abort`/`feedback_attempt`）。阈值固定 6 / 2（TA 暂无 `LoopConfig` 承载，见 `tests/ORIGIN.md` 偏离登记）。 The production selector catalog registers this event by default (issue #617): it reaches the real trace path and is suppressible via `trace-events disable tool_loop_guard_triggered`. The Go anchor emits it at `pkg/agent/loop_state.go:256` but never registered it in `pkg/traceevent/config.go`, so production there filtered it — TA registering it is an intentional deviation recorded in `tests/ORIGIN.md`.
- **R6.26**（P0-1）assistant 一步里同时有 `text` / `thinking` / `toolCalls` 时三者**都留在上下文与 WAL**：`ThinkingDelta` 累积进内层 `thinking`，`Done` 时 assistant `content` 按 `thinking` → `text` 顺序落 block（thinking 在前，某段为空则省该 block），`toolCalls` 仍走顶层字段（R6.8 / R4.12 形制不变）；下一轮 LLM 请求的 assistant 消息同时带 `content` 与 `reasoning`，不再丢成「只有 toolCalls」。换步（工具执行 / 守卫拦截 / 收尾）后清空。

## 6. 错误与边界

- LLM 返回空响应（只有 Start+Done，无内容、无 tool_call）→ 视为一轮结束，发 `TurnEnd(reason=done)`，WAL 写空 assistant message 并记 `empty_response` meta。
- 同一 id 的 tool_call delta 交错出现 → 按 id 聚合，顺序以第一次出现为准。
- 工具执行超时 → `ToolResult{ok:false}` 正常回喂，不是 turn 级 error。
- WAL 追加失败 → 发 `Error("wal-write", ...)` + `TurnEnd(reason=error)`，不继续下一轮。
- 两次 `cancel` 到达：第二次忽略。
- 内层 `error`/`cancelled` 以 `LoopResult.reason` 返回外层；由外层决定 `TurnEnd.reason` 并收尾，内层不自己发 `TurnEnd`。

## 7. 验证

| 向量 ID | 输入（fake LLM 脚本） | 期望可观察结果 |
|---|---|---|
| `agent/text-only` | Start, TextDelta("hi"), Done | `TurnStart,TextDelta,TokenUsage,TurnEnd(done)`；WAL=user+assistant |
| `agent/tool-loop` | 第 1 轮 tool_call(read a.txt)，第 2 轮文本 | 事件序：TurnStart,ToolStart,ToolEnd,TextDelta,TurnEnd；第 2 轮 LLM 请求含 tool result |
| `agent/single-turn-end` | 连续 3 轮工具调用后文本回答 | 恰好 1 个 TurnStart 与 1 个 TurnEnd(done)；中间有 3 组 ToolStart/ToolEnd；第 3 轮请求含前两轮 tool result |
| `agent/tool-concurrent` | 一次 3 个 tool_call | 第一条 `tool_execute` 观察到包含完整 call 顺序的已确认批次；WAL tool message 顺序 = call 顺序 |
| `agent/tool-batch-wal-failure` | 一次 2 个 tool_call；WAL 拒绝 assistant 批次 | `Error`、唯一 `TurnEnd(error)`；无 `ToolStart` 或 worker 执行；无第二轮模型请求 |
| `agent/max-turns` | 每轮都返回 tool_call，显式 maxTurns=2 | 第 2 轮后 `TurnEnd(max_turns)`；WAL 有截断说明 |
| `agent/max-turns-unlimited` | 默认 maxTurns=0，连续 30 轮工具调用后返回文本 | 无 `TurnEnd(max_turns)`；恰好 1 个 `TurnEnd(done)`；30 组 ToolStart/ToolEnd 全部配对 |
| `agent/cancel-stream` | 无限 delta 流，中途 cancel | 无 WAL assistant message；`TurnEnd(cancelled)`；LLM actor 收到 cancel |
| `agent/cancel-tool` | 工具执行中 cancel | 工具收到 cancel；无 ToolEnd；`TurnEnd(cancelled)` |
| `agent/malformed-tool-args` | arguments=`{"path":` | `Error("invalid tool args")`；仍有 ToolEnd(ok:false)；loop 继续并结束 |
| `agent/unknown-tool` | name=`nope` | ToolEnd(ok:false) 含 `unknown tool:`；未调用 tool_execute；loop 结束 |
| `agent/compaction` | 第 1 轮后 ctx_decide=Force | 事件含 CompactionAsk?（Force 时无）,CompactionStart,CompactionEnd；WAL 有 compact entry；下一轮请求不含旧消息 |
| `agent/llm-error` | Error(rate_limit) | `Error,TurnEnd(error)`；无 assistant message；无内部重试 |
| `agent/empty-response` | Start, Done | `TurnEnd(done)`；WAL assistant content 为空 + meta |
| `agent/queue` | turn 运行中 enqueue 第二条 | 第一条 TurnEnd 后才出现第二个 TurnStart；上下文含第一条结果 |
| `agent/trace-order` | text + 1 tool | trace 记录中 TurnStart X(B) 早于 Tool X(B)，Tool X(E) 早于 TurnEnd X(E) |
| `agent/injection-order` | 首轮 + 一次工具回合后的第二轮请求 | 每轮 `messages[0]` 是同一条 user prefix：`<agent:skills>` 在前、`<agent:instructions>` 在后，`\n\n` 相连，随后才是 user 输入 / tool 结果；两轮 system 内容相等且不含 `<agent:` 标签。空块省略由 `prompt/prefix-blocks` 独立覆盖 |
| `agent/context-limit-recovery` | 第一次 context_length，压缩后第二次成功；另一路第二次仍 context_length | 成功路：WAL 有 compact entry，第二次请求含 summary，恰好 1 个 TurnEnd(done)；失败路：TurnEnd(error)，无第二次恢复 |
| `agent/compaction-fail-hard` | 第 2 轮 Force 压缩恒失败，且 tokens 仍 ≥ 硬阈值 | `Error(compact-llm-failed)`；唯一 `TurnEnd(error)`；恰好 1 次 llm 请求；WAL 无 compact entry |
| `agent/assistant-text-thinking` | 第 1 轮 `thinking_delta`+`text_delta`+tool_call(read)，第 2 轮文本 | WAL assistant 的 content = `thinking` + `text` 两块（thinking 在前）；第 2 轮请求的 assistant 消息同时带 `content` 与 `reasoning`（R6.26） |
| `agent/tool-loop-guard-consecutive` | 连续 9 轮同一个 tool_call（同 name 同 args，输出恒定），末轮文本 | 第 7/8 次各一条软反馈 toolResult（`Feedback attempt 1/2 of 2`，无 ToolStart/ToolEnd），第 9 次硬中断（补充 abort 说明、无 toolCalls、`stopReason=aborted`），收尾轮收尾 → 唯一 `TurnEnd(done)`；3 条 `tool_loop_guard_triggered` |
| `agent/tool-loop-guard-polling` | 同样连续 8 轮同调用，但工具输出每轮不同 | 只软反馈 2 次、不硬中断（reason 带 `output is changing`），第 9 轮文本正常结束 |
| `agent/tool-loop-guard-pattern2` | `A,B` 交替 8 轮 | 第 6/7 次软反馈、第 8 次硬中断（reason `... pattern with period 2`） |
| `agent/tool-loop-guard-pattern3` | `A,B,C` 循环 3 遍 | 第 7/8 次软反馈、第 9 次硬中断（reason `... pattern with period 3`） |

运行：`make test-module M=agent`（L1）+ `make test-scenarios`（L2，组合 fake llm/tools/session）。

### 规则 → 向量覆盖

| 规则 | 向量 |
|---|---|
| R6.1 | `agent/text-only` |
| R6.2 | `agent/malformed-tool-args` |
| R6.3 | `agent/tool-concurrent`, `agent/tool-loop` |
| R6.4 | `agent/unknown-tool` |
| R6.5 | `agent/max-turns`, `agent/max-turns-unlimited` |
| R6.6 | `agent/compaction` |
| R6.7 | `agent/llm-error`, `agent/context-limit-recovery` |
| R6.8 | `agent/text-only`, `agent/empty-response`, `agent/tool-concurrent`, `agent/tool-batch-wal-failure` |
| R6.9 | `agent/cancel-stream`, `agent/cancel-tool` |
| R6.10 | `agent/queue` |
| R6.11 | `agent/trace-order` |
| R6.12 | `agent/single-turn-end`, `agent/tool-loop`, `agent/max-turns` |
| R6.13 | `agent/injection-order` |
| R6.14 | `agent/context-limit-recovery` |
| R6.24 | `agent/compaction-fail-hard` |
| R6.25 | `agent/tool-loop-guard-consecutive`, `agent/tool-loop-guard-polling`, `agent/tool-loop-guard-pattern2`, `agent/tool-loop-guard-pattern3` |
| R6.26 | `agent/assistant-text-thinking` |

## 8. 与原版的锚点

- `pkg/agent/loop.go` / `pkg/agent/executor.go`：turn 循环、工具执行、并发与取消。
- `pkg/agent/events.go`：`AgentEvent` / `TurnEvent` 的事件种类（本实现去掉 ACP 专属字段）。
- `pkg/agent/llm_retry.go`：重试在 LLM 层而不是 agent 层（本实现明确分层）。
- [Prompt injection](../design/prompt-injection.md) and `docs/adr/004-agents-instruction-loading.md`：per-turn user-role 注入顺序与优先级（AGENTS.md 高于 user、低于 system）。
- `pkg/agent/loop.go`：context-length 恢复每 session 仅一次。
- `pkg/compact/compact.go`：压缩触发点位于下一轮 LLM 请求之前。
- `docs/architecture.md` 的 Agent Loop 状态流。

## 9. W4-1：历史水合解码器（纯旁路，尚未接入 `session/load`）

### 9.1 同一段历史的四套表示

| # | 方向 | 入口 | 用途与限制 |
|---|---|---|---|
| 1 | 写侧 `llm.Message` → canonical WAL entry | `modules/session/format.ta#encode_message` | 磁盘格式的唯一写入侧，本棒不改格式 |
| 2 | canonical entry → `protocol.HistoryMessage` | `src/main.ta:622-655#acp_history_from_messages` | ACP replay；按 D2 故意跳过 compaction summary，本棒不改 |
| 3 | canonical entry → `context.Message` → `llm.Message` | `modules/context/*#from_ctx_message` | 压缩路径只处理 `ctxmsg.*` 抽象，不处理 WAL JSON 的 `toolCalls` / `toolName` / `stopReason`（audit `:260-261,312`），本棒不改 |
| 4 | canonical entry / `replay(store)` 快照+近期窗口 → `llm.Message` | `modules/agent/hydrate.ta#decode_entry` / `#decode_history` | 唯一水合解码器；**尚未接入 `session/load`**（D7：先旁路，后切换） |

流向：`llm.Message --format.encode--> WAL entry --hydrate--> llm.Message`；ACP 与压缩是各自独立的旁路投影，不承担水合。第 4 条只增加解码能力，不改变任何现有调用路径。

### 9.2 契约

- **输入**：单条 WAL message entry（`{"type":"message","id":…,"message":{…}}`）或 canonical message 本体；`decode_history` 接受 `replay(store)` 的 `{"messages":[…], "lastCompaction":{…}}` 状态。
- **输出**：`Result<Hydrated, format.DecodeError>`。`Hydrated.message` 是主投影 `llm.Message`（只有 role / content / toolCallId / toolCalls / reasoning 五个字段）；`Hydrated` 额外携带 `canonical`、`stopReason`、`toolName`、`isError` / `hasIsError`、`kind`、`summary`、`unknown`、`entryId`——这些字段 `llm.Message` 放不下，故不扩展 `llm.Message`，由水合调用方按需取用与回写。
- **可逆性**：已解出的块用 `format.decode_message` 的规范化结果，canonical 与写侧逐字一致；`toolCallId`、`toolName`、`stopReason`、`isError`、摘要文本均保留。顶层 `toolCalls`（`argumentsJson` 语义 payload）合成为 canonical `toolCall` 块并进入 `llm.ToolCall`，已存在的 id 不重复；`argumentsJson` 非法 JSON 返回 `bad-entry`。
- **孤立工具调用**：`tool_call` 无 `tool_result`（或反之）一律原样返回，不补结果、不修复配对。原版 `GetMessages`（`pkg/session/entries.go:183-248`）也是原样返回；配对清洗发生在下游 `ConvertMessagesToLLM`（`pkg/context/conversion.go:135-213`），不是解码器职责。
- **摘要**：`compaction` / `branch_summary` entry 转成 user 摘要消息，识别原版 `COMPACT_PREFIX` / branch 前缀（`entries.go:28-31`）与 ai6 lazy 前缀 `[Previous conversation summary]\n\n`（`modules/session/actor.ta:631-655`）；摘要为空时与原版 `compactionSummaryMessage` 一致返回零消息（`role` 为空；`decode_history` 与下游 `GetMessages` 一样跳过）；`decode_history` 仅在窗口中没有摘要时前置 `lastCompaction`，顺序与原版 `buildSessionContext` 一致；与 ACP replay 跳过摘要是两件事。
- **未知块**：`format.decode_block` 对未知块返回 `JNull`（`format.ta:247-249`）；解码器按原始 content 顺序保留原 JSON 块并计入 `unknown`，不静默丢弃，也不把它塞进 content 文本。
- **错误与纯净**：非对象输入、不支持的 entry type、非法 role/content 显式 `bad-entry`（沿用 `format.error_kind`）；纯函数，无文件、网络、actor、`Deps` 副作用。

### 9.3 规则 → 向量覆盖

| 规则 | 向量 |
|---|---|
| R6.15（唯一水合入口，旁路未接入） | `hydrate/text-roundtrip`, `hydrate/real-sample` |
| R6.16（可逆性：canonical + 元数据 + 顶层 toolCalls + 未知块） | `hydrate/text-roundtrip`, `hydrate/tool-pair`, `hydrate/top-level-toolcalls`, `hydrate/unknown-block`, `hydrate/reasoning` |
| R6.17（孤立调用原样保留） | `hydrate/multi-call-interleave`, `hydrate/tool-pair` |
| R6.18（摘要保留与顺序） | `hydrate/summaries`, `hydrate/history-summary` |
| R6.19（显式错误、纯函数、10k 量级） | `hydrate/bad-entry`, `hydrate/stop-reason-legacy`, `hydrate/real-sample` |

运行：`make test-module M=hydrate`；真实整段语料用 `AI6_HYDRATE_CORPUS=/tmp/<copy>.jsonl` 可选检查（只读复制，不写回 `~/.ai`）。

## 10. W4-2：外层 actor `Hydrate` 入口（先加不删）与 trace `actor_pid`

### 10.1 入口契约

- **消息形状**：只新增 `types.HydrateAgent(messages : List(llm.Message), seq : Int)`；`CancelAgent` / `EnqueueAgent(prompt)` / `SteerAgent(prompt)` 与 `run_turn` / `start_prompt` 签名完全不变。
- **公开 API**：`loop.spawn_idle(deps, sink)` 造一个没有首 prompt 的外层 actor；`loop.hydrate(agent, messages, seq)` 只发消息，不等待、不返回结果。当前生产装配尚未调用它（D7 先旁路，`session/load` 切换留给 W4-5）。
- **可调时机与幂等性**：只有「未 running、队列为空、尚未水合」的外层 actor 接受；重复 hydrate 有动态负对照（`.pge/eval-W4-2.md` 的 repeat-bad 会红）。**忙时分支未动态验证**：`busy-bad` 负对照未红，因为运行中被接受的 hydrate 会被 `os_idle(result_messages(...))` 覆盖；只能按代码路径说「不会改变最终请求体」，不能宣称已观测到守卫生效。
- **副作用边界**：接受后仅更新 `OuterState.messages/seq` 与 `hydrated` 标志；**不写 WAL、不发 TurnStart、不发 TurnEnd**。真正的 user 行和 turn 边界仍由后续首个 `EnqueueAgent` → `outer_start` 产生，因此一个完整 turn 仍恰好一个 TurnEnd。
- **可观测向量**：`agent/hydrate-entry`（sentinel 进首个 `llm_request_json.json`、WAL 仅两行、一个 TurnEnd、无额外 Turn 事件）；`agent/outer-state-accessors`（一次跑完 14 个字段的最终值，不保证每个 setter 路径）；`agent/outer-state-setters`（逐 setter 构造 base，任一 setter 漏透传必红）。

### 10.2 `OuterState` 字段变更与访问器保险

- `OuterState` 从 13 字段扩到 **14**：末尾新增 `hydrated : Bool`。`os_deps` / `os_sink` / `os_queue` / `os_cancelled` / `os_running` / `os_inner` / `os_streams` / `os_tools` / `os_messages` / `os_seq` / `os_trace_id` / `os_turn_span` / `os_recovered` / `os_hydrated` 全部为位置式 `match`，同步加了第 14 个通配位；`os_update` 增加 `hydrated` 参数并由 `os_set_queue` / `os_set_cancelled` / `os_set_streams` / `os_set_tools` / `os_set_recovered` / `os_idle` / `outer_start` 原样透传。TinyActor 无 record update（ux-log #2），漏改任一处会静默错位。
- `loop.outer_state_probe(deps, sink)` 一次跑完所有 14 个字段的最终 getter 值，返回固定顺序字符串，由 `agent/outer-state-accessors` 断言；它**不保证每个 setter 路径都正确**（`.pge/eval-W4-2.md` Risk 2：`os_set_queue` 漏传 `os_seq` 仍绿）。
- W4-4 补 `loop.outer_state_setters_probe(deps, sink)` / `agent/outer-state-setters`：每个 setter 单独基于同一个 base 做一次变更并快照全部字段。在 `/tmp/W44-mut` 副本把 `os_set_queue` 的 `os_seq(st)` 改成 `0` 后该向量变红（`seq=0`，`agent: FAIL`），原仓库恢复绿（`/tmp/W44-agent-module2.log`）。

### 10.3 `actor_pid` 观测点

- 只加在 `fields`，**不加任何 ACP/wire 字段**（D1）。turn B（`outer_start`）与 turn E（`InnerDone`）经 `emit_turn_trace` 写入 `actor_pid = pid_text(self())`；`llm_request_json` 写入 `actor_pid = pid_text(owner)`，其中 `owner` 是驱动该内层循环的 `OuterState` 的 pid。独立调用 `run_tool_call_loop` 时没有外层 actor，`owner` 仍是当前 actor 的自 pid。
- TinyActor 没有 pid→String 原语；`pid_text` 用 `str.from_int(car(cons(pid, nil)))` 取 Pid 载荷（同 `tinyactor/lib/bootstrap/form.ta:320-321`），属于已知语言摩擦，本模块只在 trace 边界做这一层转换，不缓存伪 pid。
- 既有 trace-label 断言用 `dict.remove(fields, "actor_pid")` 归一化，避免把 pid 当金标准；`scenarios/actor-pid` 单独断言：同 session 两次 prompt 的 llm/turn pid 非空且一致、不同 session 的 pid 不同。

### 10.4 水合元数据的消费状态（不掩盖丢字段）

`hydrate.decode_history` 输出的 `Hydrated` 比 `llm.Message` 多 `canonical` / `toolCallId` / `toolName` / `stopReason` / `isError` / `kind` / `summary` / `unknown` / `entryId`。本棒的 `HydrateAgent` 只收 `List(llm.Message)`，**调用方把 `Hydrated` 投影成 `llm.Message` 时就已把这些额外字段丢在 agent 入口之外**；外层 actor 既不消费也不回写它们。下一棒 W4-5 接 `session/load` 时需要把 `toolName` / `stopReason` / `isError` / 摘要 / `unknown` 与 WAL/ACP replay 的对应字段重新对账，不能声称当前入口已保留这些语义。

### 10.5 规则 → 向量覆盖

| 规则 | 向量 |
|---|---|
| R6.20（`Hydrate` 旁路入口、空闲才接受、无 WAL/Turn 副作用） | `agent/hydrate-entry` |
| R6.21（`OuterState` 14 字段访问器无漏改） | `agent/outer-state-accessors` |
| R6.22（turn/LLM trace 带 `actor_pid`，wire 不变） | `agent/hydrate-entry`, `scenarios/actor-pid` |

## 11. 模块 done 判据


17 个向量 PASS；每个 turn 的事件流满足首尾不变量（任意多个内层工具回合仍只有一个 TurnEnd）；cancel 路径零残留 WAL；agent 源码中不出现 `tcp.connect` / `os.read_file` / `process.run` 等直接副作用调用（grep 检查）。
## 11. W4-3：空闲复用探测 `TryPromptAgent`（只加不删，语义由 W4-4 收紧）

- **消息形状**：`types.TryPromptAgent(prompt, reply, token)` 是附加入口，与 `CancelAgent` / `EnqueueAgent` / `SteerAgent` / `HydrateAgent` 并行；外层 actor 只在 `running=false` 且队列为空时接受（回 `TimedPromptAccepted(token, true)` 并执行一次 `outer_start`），否则回 `TimedPromptAccepted(token, false)` 且状态不变。旧两字段消息不再由外层处理；probe 对它的回复判为 `ProbeStale`。
- **公开 API**：`loop.try_prompt_if_idle(agent, prompt)` 阻塞等待 probe 结果，忙/超时/异型一律 `false`；生产 broker 改用 `try_prompt_if_idle_timed` 拿到四种结果（`ProbeAccepted` / `ProbeBusy` / `ProbeTimeout` / `ProbeStale`），忙时排到同一 actor 的队列。W4-6 已删除旧回落入口 `main.acp_real_start_turn_reuse`；布尔 API 只供 L1 向量使用。
- **与 queue / cancel / steer 的关系**：`EnqueueAgent` 与 `SteerAgent` 的既有路径未改；探测消息不触发 WAL 或 TurnEvent 之外的副作用，复用成功后仍恰好一个 `TurnEnd`（`agent/single-turn-end`）。
- **向量**：`acp/sid-actor-reuse`、`acp/sid-actor-isolation`、`acp/try-prompt-busy`；W4-4 新增 `acp/probe-outcomes`（忙/超时/陈旧全部显式拒绝）。

## 12. W4-4：探测结果状态机与同 actor 收口

- `try_prompt_if_idle_timed` 派生一个短命 probe actor，发 `TryPromptAgent(prompt, probe, token)`，用 `recv_after(1000)` 等**一次**回复。只有 `TimedPromptAccepted(token, _)` 才有效；token 不匹配 = 陈旧，其它消息 = 异型，`nil` = 超时。返回 `ProbeOutcome` 四值，不再把任意消息当 `PromptAccepted(true)`。
- 1000ms 是**单次回复**上限而非重试次数：正常路径是 actor 内直接回复，1s 足够覆盖调度抖动；超时说明目标可能卡在同步 `recv()` 窗口或已退出，重试不会更准确。调用方只记一次 stderr 并排队到同一 actor，不新建 actor。
- 忙时 `enqueue(pid, prompt)` 进同一外层 actor 的 FIFO；cancel 在当前回合结束后把队列首项交给 `outer_start`，steer 则取消当前回合并把新 prompt 放到队列前部。三种路径始终只写同一个 `OuterState.messages`。
- `stop` 发 `types.StopAgent`，外层 actor 正常退出（`Down(Normal)`）；`acp_agent_reap_all` 逐个 stop 并清空 registry，幂等。
- **向量**：`acp/probe-outcomes`、`acp/queued-actor-continuity`、`acp/cancel-same-actor`、`acp/steer-sid-isolation`、`acp/actor-reap`；生命周期表见 `docs/modules/10-acp.md` §11。

## 13. W4-5：完整水合入口与元数据消费

- **新消息与 API**：`types.HydrateFullAgent(hydrated, seq)` + `loop.hydrate_full(agent,
  hydrated, seq)`。外层 actor 空闲（无 running、无排队）才接受，允许覆盖已有水合；
  `OuterState` 增加第 15 字段 `meta : List(hydrate.Hydrated)`，全部位置式 getter / setter
  / `os_update` / `os_idle` / `outer_start` 同步透传，并由 `agent/outer-state-setters`
  逐 setter 快照保险（W4-2 流程）。
- **元数据决策（推荐项落地）**：不再只投影 `llm.Message`。`Hydrated` 的完整字段
  （`canonical` / `toolName` / `stopReason` / `isError` / `kind` / `summary` /
  `unknown` / `entryId`）保留在 actor 的 `meta` 中；`hydrate_meta_snapshot(agent)` 用
  `hydrate.signature` 输出可观测快照。当前 LLM 编码仍只发 `llm.Message` 投影，
  `meta` 不回写 WAL、不产生额外 TurnEvent——这是**当前实现边界**，不是字段等价。
- **seq 水位**：real 装配用 `replay(store).lastSeq + 1` 作为新的 `os_seq`，保证水合后
  第一条真实 prompt 的 WAL seq 不倒退。
- **向量**：`agent/hydrate-metadata`、`agent/outer-state-setters`（新增 meta 字段后的
  全字段快照）、`acp/session-load-hydrate`（real actor + fake LLM 的端到端证据）。

## 14. W4-6：`run_turn` 的当前定位

`loop.run_turn(req, deps, sink)` 的签名保持不变（D7）：它仍是一次性创建外层 actor 的
内部入口，供 `tests/agent_test.ta` / `tests/scenarios_test.ta` 与 ACP 的
`acp_real_start_turn`（**新建** sid actor 时）使用。它不再承担「忙时回落新建 actor」
语义——生产 prompt 统一由 `acp_real_start_turn_reuse_broker` 收口到该 sid 的常驻 actor，
忙时走 `enqueue`。因此 `run_turn` 是测试/内部包装，不是生产 prompt 的正常入口。
