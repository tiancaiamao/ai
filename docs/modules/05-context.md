# 05 — context（消息 / 预算 / 压缩）

## 1. 职责 / 非职责

**职责**：维护当前可见消息列表；用确定性估算判断是否压缩；在软阈值 reached 时询问 LLM，在硬阈值时强制压缩；在 turn 结束后按 provider TTL 安排空闲压缩（idle compaction）；产出 summary 并修复 tool_call/tool_result 配对；把压缩结果交给 session 写日志。

**非职责**：不直接读写文件或 socket（通过注入的 `session_append` / `llm_stream`）；不决定工具是否执行；不实现 history 检索命令（W8 已在 CLI/session 查询层交付，本模块不负责）。压缩后的 LLM 请求体不再含旧消息（`context/compact/history-not-recalled` 向量），但旧消息由 session 落盘到归档页，agent 后续可通过 `ai history` CLI 召回（契约 I7 要求；原版 CLI 不读归档页）。

## 2. 可观测边界（黑盒视角）

| 观测点 | 形式 | 例子 |
|---|---|---|
| 输入 | 消息列表、token 估算函数、注入的 LLM 摘要调用、配置阈值 | fake LLM 回答 `yes/no` |
| 输出 1 | **发给 LLM 的消息列表**（由 fake LLM 记录请求体观察） | 压缩后不含旧消息 |
| 输出 2 | 事件：`CompactionAsk`, `CompactionStart`, `CompactionEnd(summary, before, after)` | 发到 sink |
| 输出 3 | 给 session 的 `Append(compact entry)` 与快照内容 | 由 fake session 记录 |
| 错误输出 | `Error("compact-llm-failed")` 等；内存 no-op：下一次请求仍是压缩前全文，turn 继续（I5/A9、W6-D2） | — |
| 不依赖 | tools / ctl / trace / config（只读传入配置值） | — |

**关键**：验证只断言「发给 LLM 的消息」「发给 session 的 entry」「事件序列」三者，不读 context 内部列表。

## 3. 契约

```ta
type Message = {role: Role, content: List(Content), ts: String, visible: Bool}
type BudgetCfg = {
  softThreshold: Int, hardLimit: Int,
  tierMedium: Int, tierHigh: Int,
  intervalLow: Int, intervalMedium: Int, intervalHigh: Int,
  keepRecent: Int                    // 默认 5
}
type CompactDecision { None; Ask; Force }
type CompactResult = {
  summary: String, tokensBefore: Int, tokensAfter: Int,
  messagesBefore: Int, messagesAfter: Int,
  kind: String, executedTools: List(ToolCallRecord)
}

fn estimate_tokens(messages: List(Message), system: String) -> Int   // 确定性：floor(bytes/4)
fn decide(tokens: Int, toolCallsSinceCheck: Int, cfg: BudgetCfg) -> CompactDecision
fn build_llm_messages(ctxMessages: List(Message), system: String) -> List(LLMMessage)
fn compact(messages: List(Message), deps: ContextDeps) -> result.Result(CompactResult, String)
```

**不变量**：
- `estimate_tokens` 对同样输入返回同样整数（不依赖模型或时间）。
- `decide` 无副作用，输入相同则决策相同。
- `compact` 成功后返回的 `messages` 中，**被压缩的原始消息一条都不在**：这只约束「压缩后的 LLM 请求体不含旧消息」，**不表示 agent 不能再召回历史**；被切掉的旧消息作为 `archived` 语义字段交给 session owner 写 `compactions/archived_NNNNN.jsonl`（不改变 LLM 请求形状），agent 可通过 `ai history` CLI 召回（契约 I7，命令面已由 W8 交付）。
- compact 后 tool_call 与 tool_result 的配对完整：不允许出现没有 result 的 call，也不允许孤立的 result。

## 4. 状态归属与并发

- context 是 agent loop 的一个字段，由 loop actor 独占；不存在跨 actor 并发写。
- `compact` 期间会调用注入的 LLM 摘要（可能多次）；所有副作用由 deps 记录，context 本身保持可重入测试的纯接口。
- 快照写入由 deps 的 `session_append` 完成，context 只产出内容。
- idle compaction 的定时器与 epoch 由 agent actor 的外层持有（不是 context 内部状态）；context 只提供 `idle_delay_ms` / `should_idle_compact`，仍保持纯函数。

## 5. 行为规则（阈值与 token 估算与原版对齐）

- **R5.1** `estimate_tokens(system, tools, messages)` = `floor((len(system) + EstimateToolsTokens(tools)*4 + Σ estimateMessageChars(msg)) / 4)`，与原版 `EstimateTokens` 一致。`EstimateToolsTokens` 把每个工具序列化为 `{type:"function",function:{name,description,parameters}}` 的 JSON 后取 `len/4`；`estimateMessageChars` 对可见消息计入 text / thinking / tool_call(name + JSON args) / image(=4800 chars)，不可见消息计 0。
- **R5.2** 默认阈值（`DefaultLLMDecideConfig`，与原版数值一致）：`contextWindow >= 800000` → soft=80000、hard=200000、tierMedium=100000、tierHigh=120000；`0 < contextWindow < 800000` → soft=25%、hard=75%、tierMedium=35%、tierHigh=50%；`contextWindow <= 0` → soft=50000、hard=150000、tierMedium=70000、tierHigh=100000。三档 interval 均为 15/10/7。
- **R5.3** `decide`:
  - tokens < soft → `None`
  - tokens ≥ hard → `Force`
  - soft ≤ tokens < hard → 按 tier 选 interval；`toolCallsSinceCheck >= interval` → `Ask`，否则 `None`
- **R5.4** `Ask` 时向注入 LLM 发一个廉价 yes/no 请求（cache-friendly 的固定 prompt）；回答 yes → 压缩；no → 重置计数器；请求失败 → 按原版策略**直接压缩**（fallback）。canary 首行校验失败按契约 I4（W6-D1）视为确认压缩（`confirmed=true`），强制压缩一次，不重试 ask、不二次压缩。
- **R5.5** 压缩选取消息：保留最近 `keepRecent`（默认 5）条不参与；更早的消息按 token 预算切分，摘要交给 LLM。
- **R5.6** 压缩产出的 summary 作为一条 `user` 角色消息放回可见列表（与原版 `compactionSummaryMessage` 语义一致）。清理旧 canary 时仅匹配完整的内部 user 标记（12 位小写十六进制值），普通消息中的示例及工具结果必须保留。
- **R5.7** 配对修复：如果切分点落在 tool_call 与 tool_result 之间，把两者一起保留或一起摘要；工具结果过大时只保留前 N 字符 + 截断说明。
- **R5.8** 压缩产生一条 session compact entry（含 summary、snapshot 引用、tokensBefore/After），并触发 `CompactionStart`/`CompactionEnd` 事件（与 06-agent.md 同名）。
- **R5.9** 压缩失败（LLM 摘要调用失败且无 fallback 结果）→ 发 `Error("compact-llm-failed")`；内存上下文 no-op：原消息完整保留、下一次请求仍是压缩前全文，turn 继续；不发 `CompactionEnd`、不写 compact entry、不置前缀 reset（对齐契约 I5/A9 与 W6-D2）。
- **R5.10** 可见性：`visible:false` 的消息不进入 `build_llm_messages`，但仍在 session 日志中。
- **R5.11** `idle_delay_ms(provider)`：`anthropic` / `openai` / `zai` = 295000（5 分钟 TTL − 5s），其余 provider（含 gateway、deepseek）= 0（禁用）。provider 取 config 中模型所属 provider 名，不是 `api` 字符串。
- **R5.12** 外层 `TurnEnd` 后若 `idle_delay_ms > 0`，用注入的 timer 安排一次 idle compaction；触发条件全部满足才执行：epoch 未变（期间无新用户输入）、agent 空闲（不在 streaming/compacting）、`autoCompactionEnabled=true`、`estimate_tokens >= idle_soft_threshold`。压缩事件带 `source=idle`。
- **R5.13** 新 prompt 到达：epoch+1 取消未触发的 timer；若 idle compaction 正在运行则同步等待其结束后再入队，避免与 `AgentContext` 竞态；stale timer 的回调直接丢弃。
- **R5.14** `set_config(auto_compaction=false)` 关闭触发（与 `/set auto_compaction false` 对齐）；重新设为 true 后，下一次 `TurnEnd` 才重新安排。
- **R5.15** idle compaction 失败：内存状态不变（不写 WAL compact entry），不重试；trace span 与 `CompactionEnd` 事件携带错误。

## 6. 错误与边界

- tokens 恰好等于 soft/hard：按 R5.3 的 `>=` 处理（等于 soft 进入询问，等于 hard 强制）。
- 空消息列表 → tokens 只算 system；不压缩。
- summary 本身超过 window → 二次摘要（最多 2 次），仍失败按 R5.9 处理。
- 压缩过程中收到 cancel → 停止摘要调用，保留原消息并标记 `cancelled`。
- 注入 LLM 返回非 yes/no → 视为 no（保守），不把错误文本塞进 prompt。

## 7. 验证

| 向量 ID | 输入 | 期望可观察结果 |
|---|---|---|
| `context/tokens/deterministic` | 固定 system + 5 条消息 | estimate=向量值；重复 100 次相同 |
| `context/tokens/tools-and-image` | 固定 system + tools schema + 1 张图片消息 | estimate = `floor((len(system)+tools_json_chars+4800)/4)`；与 `EstimateTokens` 公式逐项一致 |
| `context/decide/below-soft` | tokens=79999 | `None`；无 LLM 请求 |
| `context/decide/soft-boundary` | tokens=80000, callsSince=0 | `None`；callsSince=15 → `Ask` |
| `context/decide/hard-force` | tokens=200000 | `Force`；无 yes/no 请求 |
| `context/decide/tiers` | 1M 窗口 tokens=110000 / 130000, calls=12 | 前者 tierMedium（100000，interval=10）→ `Ask`；后者 tierHigh（120000，interval=7）→ `Ask` |
| `context/thresholds/small-window` | contextWindow=32000 | soft=8000, hard=24000；tokens=24000 → `Force` |
| `context/ask/no` | 软阈值 + 回答 no | 不压缩；计数器重置（下一条 Ask 需再满 interval） |
| `context/ask/yes` | 回答 yes | `CompactionStart, CompactionEnd`；session 收到 compact entry |
| `context/ask/failed` | yes/no 请求报错 | 按 R5.4 fallback 压缩 |
| `context/compact/history-not-recalled` | 20 条消息 + 压缩 | fake LLM 记录的下一次请求中不含任意旧消息文本，含 summary 与保留的 recent；这只约束 LLM 请求体，归档页召回（`ai history` CLI）已由 W8 交付，见契约 I7 与 `agent/compaction` 的 `compact_archived*` 断言 |
| `context/compact/pairing` | 切分点落在 call/result 之间 | 下一次请求中 call 与 result 同时存在 |
| `context/compact/large-tool-result` | 单条 tool result 10 万字符 | 摘要输入中该结果被截断并带说明 |
| `context/compact/failure` | 摘要 LLM 始终失败 | `Error("compact-llm-failed")`；`Error:summary-retry:1:2000`/`:2:4000`；无 End/entry，`finalExcludes=[]`、`finalIncludes=OLD-*`+`RECENT-*`（原样保留）；loop 可继续 |
| `context/visibility` | 1 条 visible:false | 日志中有该条，LLM 请求中没有 |
| `context/summary-twice` | 第一次摘要仍超窗口 | 最多两次摘要调用；第三次不调用 |
| `context/idle/warm-cache` | provider=anthropic，TurnEnd 后 fake clock +295s，tokens≥soft | 一次 `CompactionStart/End(source=idle)`；WAL 有 compact entry；下一次请求不含旧消息 |
| `context/idle/prompt-cancels` | TurnEnd 后 100s 新 prompt，timer 尚未触发 | epoch+1；stale timer 回调被丢弃；无 compact entry；prompt 正常入队 |
| `context/idle/opt-out` | `set_config(auto_compaction=false)` 后 timer 触发 | 不压缩；重新 true 后下一次 TurnEnd 才安排 |
| `context/idle/provider-ttl` | provider=deepseek 与未知 gateway | `idle_delay_ms=0`；无 timer、无 compact entry |
| `context/idle/failure` | idle 摘要 LLM 始终失败 | 无 WAL entry、无重试；trace span 与 CompactionEnd 带错误；原消息保留 |

运行：`make test-module M=context`。断言：`assert_llm_requests`, `assert_events`, `assert_session_entries`。

### 规则 → 向量覆盖

| 规则 | 向量 |
|---|---|
| R5.1 | `context/tokens/deterministic`, `context/tokens/tools-and-image` |
| R5.2 | `context/thresholds/small-window`, `context/decide/hard-force` |
| R5.3 | `context/decide/below-soft`, `context/decide/soft-boundary`, `context/decide/hard-force`, `context/decide/tiers` |
| R5.4 | `context/ask/yes`, `context/ask/no`, `context/ask/failed` |
| R5.5–R5.6 | `context/compact/history-not-recalled` |
| R5.7 | `context/compact/pairing`, `context/compact/large-tool-result` |
| R5.8 | `context/ask/yes` |
| R5.9 | `context/compact/failure`, `context/summary-twice` |
| R5.10 | `context/visibility` |
| R5.11 | `context/idle/provider-ttl`, `context/idle/warm-cache` |
| R5.12 | `context/idle/warm-cache` |
| R5.13 | `context/idle/prompt-cancels` |
| R5.14 | `context/idle/opt-out` |
| R5.15 | `context/idle/failure` |

## 8. 与原版的锚点

- `pkg/context/message.go`：`AgentMessage`、`IsAgentVisible`、`WithVisibility`、`ExtractToolCalls`。
- `pkg/context/context.go`：`RecentMessages`（不是完整历史）、`AgentState`。
- `pkg/context/constants.go`：`RecentMessagesKeep = 5`。
- `pkg/context/token_estimation.go`：`EstimateTokens`。
- `pkg/compact/compact.go`：`LLMDecideConfig`（soft/hard/tier/interval 数值）、`ShouldCompact`、ask-LLM 决策与 fallback。
- `pkg/session/entries.go`：`CompactionSummaryPrefix/Suffix`（summary 作为 user 消息注入）。
- `pkg/app/idle_compact.go` / `pkg/compact/idle.go`：TTL−5s、epoch 防竞态、opt-out、TTL 表（anthropic/openai/zai 5 分钟，其余禁用）。
- `docs/archive/context-management.md` 第 7 节：idle compaction 调度与失败语义（ai6 采用同语义，timer 放在 agent actor 外层）。
- [historical Go architecture](https://github.com/tiancaiamao/ai/blob/2868ba89ac56a6b334c1285406a5d20c914c814c/docs/architecture.md), Context Management Flow.

## 9. 模块 done 判据

21 个向量 PASS；`decide` 是纯函数；压缩后旧消息在 fake LLM 的下一次请求体中零出现；没有直接文件 IO。A6 边界：本模块不实现 history CLI（命令面已由 W8 在 CLI/session 查询层交付，见 `docs/modules/04-session.md` §3 与 W8-3/W8-4 向量）。W6-F1 已在本模块实现 summary 前的 `ai history` 指引（`archiveNote`）、尾部 `compaction_hint`（agent-visible/user-hidden）与 tool_call/tool_result 配对修复；向量见 `context/W6-F1`（`w6_hint` / `w6_full_flow` / `w6_template`）、`context/compact/pairing` 与 `tests/session_test.ta#archive/f2-shape`（落盘形状保真）。原版 `ai history` 不索引归档页，实测记录见 `docs/modules/04-session.md` §3。