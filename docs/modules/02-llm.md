# 02 — llm（provider 协议 + SSE 流 + 错误分类）

## 1. 职责 / 非职责

**职责**：把一个 `LLMRequest` 编码成目标 provider 的 HTTP 请求，把响应字节流解码成统一的 `LLMEvent` 序列，并对可重试错误做退避重试。

**非职责**：不构造 system prompt（agent 负责）；不理解工具语义（只搬运 tool spec）；不改上下文（context 负责）；不写日志/文件。

## 2. 可观测边界（黑盒视角）

| 观测点 | 形式 | 例子 |
|---|---|---|
| 输入 | `LLMRequest` 值 + 可注入的 `now/new_id/sleep/connect` | fake LLM 地址、脚本化 SSE |
| 输出 | 发给 caller actor 的消息序列 | `Start, TextDelta("hel"), Done(usage)` |
| 外部副作用 | 发给 provider 的 HTTP 请求（由 fake server 记录成 JSONL） | request body 中 `messages/tools/thinking` |
| 错误输出 | `Error(kind, message, stack)` 事件；kind ∈ `rate_limit/context_length/reasoning_required/api/transport`；`stack` 是本地失败处用 `vm.backtrace()` 抓的源码栈 | — |
| 重试观测 | `Retry(RetryInfo)` 事件 → agent 层翻成 `llm_retry` trace instant + ACP `_llm_retry` | `outcome=scheduled attempt=1 maxRetries=1 backoffMs=1000 phase=connect` |
| 时间行为 | 只在退避时调用注入的 `sleep`；测试里 sleep=0 | 不依赖真实时间 |
| 不依赖 | agent / context / tools / session / ctl | — |

**关键**：LLM 模块的可观测输出是**事件序列 + 发出的请求体**，不是「最终文本」。测试必须断言两者。

## 3. 契约

```ta
type Model = {id, baseUrl, api, contextWindow, maxTokens, reasoning, apiKeyRef}
type ToolSpec = {name: String, description: String, schema: Json}
type LLMRequest = {
  model: Model, system: String, messages: List(Message),
  tools: List(ToolSpec), thinking: String, sessionId: String
}
type LLMEvent {
  Start;                              // 原版 event type: "start"
  TextDelta(s: String);               // "text_delta"
  ThinkingDelta(s: String);           // "thinking_delta"
  ToolCallDelta(id: String, name: String, argsDelta: String);  // "tool_call_delta"
  Retry(info: RetryInfo);             // issue #514：重试决策点（原版无此 LLMEvent）
  Done(usage: Usage);                 // 原版 event type: "done"
  Error(kind: String, message: String, stack: String)
}
// RetryInfo = {attempt, maxRetries, backoffMs, emitted, outcome, errorType,
//              errorMessage, phase, provider, model, api, url}
// outcome ∈ scheduled（会再试一次）| exhausted（预算耗尽，随后 Error）
type Usage = {inputTokens: Int, outputTokens: Int, ...}

// 纯函数层（L1 单测直接调用）
fn sse_decode(chunk: String, st: SseState) -> (List(SseFrame), SseState)
fn frame_to_events(frame: SseFrame) -> List(LLMEvent)
fn encode_request(api: String, req: LLMRequest) -> String        // JSON 文本
fn classify_error(status: Int, body: String) -> String           // kind

// actor 层
fn stream(req: LLMRequest, caller: Pid, deps: LLMDeps) -> Pid
// LLMDeps = {connect, read(n, timeout_ms), write, close, sleep, now_ms,
//            api_key, base_delay_ms, chunk_timeout_ms, total_timeout_ms}
```

**不变量**：
- 每个 `stream` 调用最终**恰好**发出一个 `Start` 和一个终止事件（`Done` 或 `Error`）；取消除外（发 `Error("cancelled",...)`）。
- `ToolCallDelta` 的 `argsDelta` 是片段，拼接后必须是合法 JSON；解析只由 agent 层做。
- **`Error` 的 `stack` 槽**：本地失败（连接/读/超时/取消、重试耗尽、HTTP 状态体等由 client 自己判定的终态）在 **send 点**用 `vm.backtrace()` 抓当前 actor 的 TA 源码栈（`mkerr` 辅助函数统一封装）；provider 在 SSE 里直接下发的 error 帧（`frame_to_events` 解出）视为远端报错，`stack=""`。stack 只在源头抓一次，消费方（agent）原样透传，不重抓——跨 actor 栈不同，重抓会指错位置。对齐 Go `error` 接口「错误可选带栈、栈在被 `Errorf`/`Wrap` 处产生」的语义。
- `sse_decode` 是增量纯函数：同样的字节流按任意分片喂入，输出帧序列相同。

## 4. 状态归属与并发

- 一次请求 = 一个 actor（由 `stream` spawn）；它独占 socket、SSE 缓冲、重试计数和序号。
- caller 只接收消息，不读 socket；`cancel` 消息到达时 actor 关闭连接并发 `Error("cancelled")` 后退出。
- 并发多请求由多个 actor 承担，无共享可变状态；api key 从 `Config` 值传入，不全局保存。

## 5. 行为规则

- **R2.1** 根据 `model.api` 选择序列化器：`openai-completions`（含多数网关）与 `anthropic`；兼容现有 `models.json` 的别名：`anthropic-messages` → `anthropic`，`openai-responses` / `openai-codex-responses` → `openai-completions`（序列化差异记入 `ORIGIN.md`）。未知 api 按 `openai-completions` 处理并输出一次 `WARN` 到调用方事件流之前（不写文件）。
- **R2.2** 请求体包含 `model`、`messages`、`tools`、`stream:true`；`thinking` 非 off 时按 provider 要求放到正确字段（OpenAI 兼容：`thinking` 相关字段；Anthropic：`thinking` 对象）。
- **R2.3** SSE 解码：按 `\n\n` 分帧；忽略以 `:` 开头的注释行；`data:` 行去掉前缀并拼接（多行 data 用 `\n` 连接，与 WHATWG 一致）；无 `data:` 的帧丢弃。Responses `error` / `response.failed` 是终态错误，保留服务端消息，不当作 EOF 重试。
- Codex Responses 编码时，损坏历史中没有按顺序配对的工具调用或结果转成带明确标签的普通 user 文本，保留原始内容；已配对项按原序保留，持久化历史不变。
- **R2.4** `data: [DONE]` → 发 `Done(usage)`（usage 若此前已收到则带上）并结束；不再读后续字节。
- **R2.5** 一个 SSE frame 的 JSON 解析失败：不发 `Error`，跳过该帧并继续（原版对畸形帧容错）；连续 3 帧解析失败则发 `Error("transport","malformed sse")` 并结束。
- **R2.6** 事件映射：OpenAI 兼容流 `choices[0].delta.content` → `TextDelta`；`reasoning_content` → `ThinkingDelta`；`tool_calls[].function.{name,arguments}` 片段 → `ToolCallDelta`；Anthropic 流对应 `content_block_delta` 的 `text_delta`/`thinking_delta`/`input_json_delta`。
- **R2.7** 错误分类（来自 `pkg/llm/errors.go`）：429 或 body 含 rate limit 关键词 → `rate_limit`；context length → `context_length`；reasoning content required → `reasoning_required`（可重试）；500/502/503/504 → `api` 且可重试；其余 → `api` 不可重试。
- **R2.8** 可重试错误按 `base_delay_ms * 2^n` 退避（测试注入 sleep=0，因此只观察重试次数）；上限按错误类别：通用 1 次、`rate_limit` 8 次、`reasoning_required` 2 次（对齐 `pkg/agent/llm_retry.go`）。超过上限后发 `Error(kind, message)`。**生产装配的 `baseDelayMs` 自 issue #514 起为 1000ms**（`src/deps.ta` 的 `LLMDeps` 接线，此前传 0 等于退避不存在），对齐原版 `defaultRetryBaseDelay=1s`（`pkg/agent/llm_retry.go:21`）；`rate_limit` 的原版 3s 基值、30s 上限与 jitter 仍不实现（既有偏离，见 `tests/ORIGIN.md`）。**重试决策点可见**：`retry()` 两条分支各发一个 `Retry(RetryInfo)`（`outcome="scheduled"` 先于 sleep、`outcome="exhausted"` 先于终态 `Error`；不可重试的错误不发），agent 层翻成 `llm_retry` trace instant（category=llm，复用本次 `llm_call` span，fields 含 attempt/max_retries/backoff_ms/emitted/outcome/error_*/phase/provider/model/api/url）与 ACP `_llm_retry`（只发 `scheduled`，`_meta.delay` 单位纳秒，键名沿用原版 `LLMRetryInfo`）；重试次数、退避数值与零 delta 政策（R2.9b）不变。
- **R2.9** 连接中途 EOF / TLS 错误 → `Error("transport", ...)`；不向 caller 发送 `Done`。
- **R2.9b**（connect-retry，运行事故 run a1796471943638 驱动）`connect` 失败发生在任何 delta 发射之前，按可重试错误整流重试（同 R2.8 退避与上限，默认重试 1 次），重试耗尽后发 `Error("transport", <原因>)`；对齐原版 agent 层 auto-retry（`pkg/agent/agent.go` SetAutoRetry / `pkg/agent/llm_retry.go`）对瞬态连接故障的容错 —— 单次 connect 抖动不再杀死整个 turn。**头阶段读错误（响应头到达前的 EOF/连接重置等非超时读失败，run a1797074491309-66686-1 驱动）与 body 阶段零 delta 读错误（响应头已写、SSE 帧未开始的 EOF/连接重置，run a1797162935861-51365-1 驱动）同样发生在任何 delta 发射之前，走同一整流重试路径**。读/写中途的 transport 错误曾不走本规则（已有 delta，不可整流，按 R2.9 终态）；**run 2d9bd5 起（发现 2）同 R2.11 的流中恢复**：emitted 分支改走 `retry_stream`（Retry emitted=true + StreamReset + 新 attempt 从零重发，恰一次、预算共享），恢复预算耗尽后仍按 R2.9 终态。错误文案带具体原因：`deps` 适配层（`src/deps.ta connect_reason` / `read_reason`）把 `tcp.NetErr` 映射为 `dns lookup failed: <host>` / `connection refused: <host>:<port>` / `timeout after <ms>ms: <host>:<port>` / `errno <n>: <SYMBOL>`，对齐原版 `pkg/llm/client.go:197-201` 的可诊断文案。**issue #514 起 errno 带符号名**：`errno_symbol` 表覆盖 `ECONNRESET`（macOS 54 / Linux 104）、`EPIPE` 32、`ETIMEDOUT`（60 / 110）、`ECONNREFUSED`（61 / 111），未登记的数值保持裸 `(errno <n>)` 不臆造符号（TA 侧无法探测宿主 OS，两套编号同表登记，见 `tests/ORIGIN.md`）。
- **R2.10** 取消：`cancel` 到达后停止写 socket、终止 actor，发 `Error("cancelled","...")`；已在途的 delta 不再发送。
- **R2.11** 一次 LLM 请求的时限契约（锚点：原版 `pkg/agent/loop.go:24-25` ChunkTimeout=120s / TotalTimeout=600s，`pkg/llm/client.go:181-195` 的 `client.Timeout = remaining`；Go stdlib `net/http/client.go:90-94` 说明该 Timeout 覆盖连接、请求体写出与响应体读取）：
  - `LLMDeps` 注入 `now`（毫秒时钟）、`chunkTimeoutMs`（单次读 chunk 间隔上限）、`totalTimeoutMs`（整流总时限）；两者为 0 表示该层禁用。生产装配的 `now` 用休眠停走的 `time.uptime_ms()`（macOS `CLOCK_UPTIME_RAW`，Linux `CLOCK_MONOTONIC`），对齐 Go 定时器基于单调时钟、休眠不扣预算的语义（run `a1797165800406-5932-1` 驱动，来源见 `tests/ORIGIN.md` `llm/transport/sleep-clock-source`）；测试仍注入确定性假时钟。
  - **总时限在 `stream` 入口锚定一次，跨重试共享同一预算（有意偏离，不是“对齐原版”）**：ai6 把整个 LLM 请求（含所有 attempt）压在单一 600s 预算里；这样单次超时不会被 N 次重试无限续命，`ai send --wait` 的 4min 与 10min 总限关系也可预测。**与原版的差异后果**：Go 每次调用 `streamAssistantResponse` 都新建 context（`pkg/agent/llm_stream.go:26-32`），每次 retry 也用新的 `attemptCtx`（`pkg/agent/llm_retry.go:292-296`），`client.Timeout` 取该次剩余（`pkg/llm/client.go:181-195`）；ai6 若首个 attempt 吃掉大部分预算，重试可能只剩 ~0ms，直接 `Error("timeout","total timeout")` 而不再开第二条连接（见 R2.11-D 判定表）。
  - **连接**：本次连接预算 = min(总剩余, 3s)；3s 是既有连接上限，不被重试放宽。
  - **写**：整个请求体（含大 system prompt）写出必须在总剩余内完成；delegated 给注入的 `write(conn,text,timeout_ms)`，超时 → `Err("timeout")`。
  - **读**：单次读 deadline = min(chunk 剩余, 总剩余)；总限耗尽 → `Error("timeout", "total timeout")`。
  - 头阶段（响应头到达前）超时：尚无 delta 发射，按可重试错误整流重试一次（换新连接），上限耗尽后 `Error("timeout", ...)`。写出超时同理（尚未发射 delta）。
  - 流中（终端帧前）超时：**已有 delta 发射**时曾直接 `Error("timeout", ...)` 不重试（重复发射问题）；**run 2d9bd5 起（发现 2）改为一次性「重置式」恢复**：`retry_stream` 发 `Retry(outcome="scheduled", emitted=true)` + `StreamReset`（agent 层丢弃本步已发射的部分 text/thinking/toolCalls，不外发该事件），再开新 attempt 从零重发整段——重复发射被 reset 消除，恢复预算不延长（`start` 锚点共享，R2.11-D；timeout/transport 上限 1 → 恰一次恢复）。恢复后再次流中失败且预算耗尽 → 终态 `Error`（不发 exhausted Retry，emitted 路径形态）。零 delta 的 body 阶段（响应头已写、SSE 帧未开始）读超时同 R2.9b 整流重试（向量 `llm/transport/body-silent-timeout-retry`、`llm/transport/mid-stream-reset-retry`、`llm/transport/mid-stream-reset-exhausted`、场景 `scenarios/mid-stream-reset-retry`）。
  - 可观测形态：任何一层超时都只发一个 `Error("timeout", ...)` 终止事件（agent 层把它变成 `turn/E reason:"error"`），随后进程继续服务后续 prompt；**不会静默停在 `TurnStart`**。
  - 与 CLI 的关系：`ai send --wait` 的 4min 超时只是客户端等待上限；它先于 10min 总时限触发，因此真实长请求仍可能看到 `send` exit 2，但 turn 会以 `Error("timeout")` 收尾而不是永久在飞。



### R2.11-D 设计决策：整流总预算跨重试共享（有意偏离）

| 项 | 内容 |
| --- | --- |
| 决策 | `stream` 入口锚定 `start`；`request_budget` 在每次 `attempt_request` 用 `start + total - now()` 计算，所有 attempt 共享，重试不重置。生产默认 `chunk=120000ms, total=600000ms` 不变。 |
| 为什么 | 防止头阶段/写超时被 N 次重试无限续命；让 `ai send --wait` 的 4min 客户端等待与 10min 整流上限的关系可预测。 |
| 与原版差异 | Go 每次 `streamAssistantResponse`（`llm_stream.go:26-32`）与每次 retry（`llm_retry.go:292-296`）新建 context，`client.Timeout` 取该次 deadline 剩余（`client.go:181-195`），因此重试接近重新获得满额预算；ai6 不会。 |
| 后果 | 首个 attempt 吃掉大部分预算后，ai6 的下一次尝试可能只剩 0ms，直接以 `Error("timeout","total timeout")` 终态结束，不再发起连接。 |
| 注册 | `tests/ORIGIN.md` 的 `llm/transport/write-no-read-timeout` 与 `llm/transport/head-timeout-shared-budget` 条目已登记为「设计决策」；本表为可执行判定表，第二行已有确定性直接数值向量（注入假时钟，不依赖墙钟）。 |
| 流中恢复（run 2d9bd5 发现 2） | emitted（已有 delta）失败分支的恢复同走共享预算：`retry_stream` 以同一 `start` 锚开新 attempt，预算不延长——总预算耗尽时恢复 attempt 在连接前直接终态（budget==0 门，R2.11 第一行）；timeout/transport 上限 1 → 流中恰一次恢复。向量：`llm/transport/mid-stream-reset-retry`（恢复成功整段重发）、`llm/transport/mid-stream-reset-exhausted`（恢复后再次失败 → exhausted 形态）、场景 `scenarios/mid-stream-reset-retry`（agent 层只留新 attempt 文本）。原 `total-timeout` 向量（budget≈0 的恢复形状）因 ms 取整竞态（0 与 1ms 两种终态形态实测都出现）不可确定性断言，已由 `mid-stream-reset-exhausted` 的 chunk-deadline 构造取代。 |

可执行判定表（注入 clock / `chunkTimeoutMs` / `totalTimeoutMs`，fake server 可控）：

| 条件 | ai6 期望（可观测） | Go 原版对照 | 观测入口 |
| --- | --- | --- | --- |
| `totalTimeoutMs=400`，首个 attempt 写 4MiB 给 no-read 对端，直到写出超时 | 只调用一次 `retry`（attempt=1）；因预算=0，`attempt_request` 直接发 `Error("timeout","total timeout")`，**不开第二条连接**；事件恰为 `start, error:timeout` | 每次 retry 用新 `attemptCtx`，第二次会重新连接并拿到接近满额的写时限 | `tests/vectors/llm/transport/write-no-read-timeout.json` + fake server 连接计数 |
| 头阶段超时后总预算仍有剩余（如 `chunkTimeoutMs=5000,totalTimeoutMs=9000`） | 允许 1 次整流重试并换连接；第二次预算 = `start + total - now()`（注入假时钟下精确 4000ms），不是重新 9000ms（也不会重新拿到 chunk 上限5000ms） | 第二次 attempt 重新以约满额 deadline 发起，注入 read 的 ms 会回到 chunk 上限5000ms | `tests/vectors/llm/transport/head-timeout-shared-budget.json`：注入 fake clock（前三次 now=0、此后 5000）+ 立即超时的 `read_fn`，记录两次 `read_fn(ms)`，断言 `[5000, 3000..4800]` 与 `requests=2` |
| 流中（已有 delta）失败/超时 | `retry_stream` 恰一次恢复：`StreamReset` 丢弃部分输出，新 attempt 整段重发；恢复失败且预算耗尽 → `Retry(exhausted)` + 终态 `Error("timeout")`，不延长预算 | Go auto-retry 同样不复用部分输出（重复发射缺陷由 StreamReset 消除） | `tests/vectors/llm/transport/mid-stream-reset-retry.json`、`mid-stream-reset-exhausted.json` |


## 6. 错误与边界

- SSE 分片跨 TCP 包、CRLF、尾部无换行、超大单帧（>1MB）→ 解码器必须有上限保护，超限按 R2.5 处理。
- `arguments` 分片可能跨多帧，只有 agent 层才允许解析完整 JSON；本层不假设顺序。
- 401/403 不重试，直接 `Error("api", ...)`。
- **终态错误文本（issue #514）**：`client.terminal_error` 是唯一拼装点，socket 面（`transport` / `timeout`）的终态 `Error` 在原始原因后追加 `[phase=<phase> attempt=<已用>/<上限> type=<kind> provider=<provider> model=<model> api=<api> url=<scheme://host:port/path>]`；`phase` 取值 `request`（总时限在 attempt 开始前耗尽）| `connect` | `write` | `head` | `body` | `stream`。agent 层把同一条 message 分发给 `llm_call` E span 的 `error`、ACP `_error`/`_turn_end` 与 WAL assistant 文本，因此四处一起变富，不需要各自的补丁。**取消、`context_length` 与非 2xx 分类出的 API 错误保持原文**（各有自己的上报语义）；SSE 解码失败（`malformed sse`）不是 socket 失败，同样不加这层上下文。
- provider 返回非 SSE（Content-Type 不是 `text/event-stream`）但 body 是完整 JSON：按一次性 Done 处理（兼容部分网关），记录到 `ORIGIN.md` 的例外条目。

## 7. 验证

**fake server 输入**：`tests/vectors/llm/responses/*.sse`，每个脚本按调用序号返回；server 把请求体写到 `tests/tmp/fake_llm_requests.jsonl`。

issue #514 起，`llm/error/*` 与 `llm/transport/*` 的重试向量额外断言 `retry_events`（紧凑文本 `retry:<outcome>/<attempt>/<maxRetries>/<errorType>/<phase>/<emitted>/<backoffMs>`），主事件序列断言前先滤掉 `Retry`（重试不结束本次 stream）；字段齐全性由 `tests/llm_test.ta#run_retry_info_fields` 逐字钉住。

| 向量 ID | 脚本输入 | 期望事件序列 / 请求断言 |
|---|---|---|
| `llm/sse/simple-delta` | 3 个 text delta 帧 + `[DONE]` | `Start, TextDelta("h"),TextDelta("e"),TextDelta("l"),Done` |
| `llm/sse/multi-line-data` | `data: {"a":` + `data: "b"}` 两行同帧 | 拼成 `{"a":"b"}` 后解析，无 Error |
| `llm/sse/comment-and-blank` | `: ping`, 空行, 正常帧 | 只发正常帧事件 |
| `llm/sse/tool-delta` | name 片段 + arguments 两片段 + done | `ToolCallDelta` 三条，拼接 `{"path":"a"}` 合法 |
| `llm/sse/thinking` | reasoning_content 帧 | `ThinkingDelta` 顺序正确 |
| `llm/sse/malformed-3` | 3 个坏 JSON 帧 | `Error("transport","malformed sse")`，无 Done |
| `llm/error/rate-limit` | 429 + 成功脚本 | 第一次请求后重试，第二次成功；请求体相同 |
| `llm/error/rate-limit-exhaust` | 始终 429 | 重试 8 次后 `Error("rate_limit",...)` |
| `llm/error/context-length` | 400 + context length body | `Error("context_length",...)`，无重试 |
| `llm/error/reasoning-required` | 400 + reasoning required body | 重试一次后成功 |
| `llm/error/mid-stream-eof` | 发一半 delta 后关 socket | `Start, TextDelta(...), Error("transport",...)` |
| `llm/request/openai` | 固定 LLMRequest | request body 与向量 JSON 完全相等（归一化 `sessionId`） |
| `llm/request/anthropic` | 同上，api=anthropic | thinking/tools 字段位置正确 |
| `llm/request/anthropic-messages` | 同上，api=anthropic-messages | 走 anthropic 序列化器，无 WARN；请求体与 `llm/request/anthropic` 等价 |
| `llm/request/codex-responses` | 同上，api=openai-codex-responses | 走 openai-completions 序列化器，无 WARN |
| `llm/cancel` | 无限流 + 中途 cancel | `Start..., Error("cancelled",...)`，socket 关闭 |
| `llm/transport/head-chunk-timeout` | silent 服务器（不写任何字节）+ chunkTimeoutMs | 头阶段超时重试 1 次（2 条请求）后 `Error("timeout",...)` |
| `llm/transport/head-timeout-shared-budget` | 两次 silent + chunk=5000ms / total=9000ms；注入确定性 fake clock 与立即超时 `read_fn`，记录 `read_fn(ms)` | 第一次 read 预算=5000，第二次=3000..4800（剩余精确 4000，非重新计满的5000）；2 条请求，事件 `start,error:timeout` |
| `llm/transport/mid-stream-reset-exhausted` | 头+一帧后沉默（modes `mid-eof`/`silent`，chunk 200ms / total 100s） | attempt 1 发 h/e 后失败 → `retry:scheduled` + `stream_reset`；attempt 2 silent chunk 超时且恢复预算耗尽 → `retry:exhausted` + `error:timeout`；requests=2、connects=2、starts=1（取代原 `total-timeout`：budget≈0 形状因 ms 取整竞态不可确定性断言） |
| `llm/transport/write-no-read-timeout` | 对端 accept 后永不读 + 4MiB 请求体 + totalTimeoutMs | `Start, Error("timeout",...)`，0 条请求记录（对端不读），collect 未超时（不悬挂） |

运行：`make test-module M=llm`。断言函数：`assert_events(got, want)` 逐项比较事件类型与载荷；`assert_requests(recorded, want)` 比较请求体 JSON（归一化后）。

### 规则 → 向量覆盖

| 规则 | 向量 |
|---|---|
| R2.1–R2.2 | `llm/request/openai`, `llm/request/anthropic`, `llm/request/anthropic-messages`, `llm/request/codex-responses` |
| R2.3–R2.5 | `llm/sse/multi-line-data`, `llm/sse/comment-and-blank`, `llm/sse/malformed-3` |
| R2.6 | `llm/sse/simple-delta`, `llm/sse/tool-delta`, `llm/sse/thinking` |
| R2.7–R2.8 | `llm/error/rate-limit`, `llm/error/rate-limit-exhaust`, `llm/error/context-length`, `llm/error/reasoning-required`；重试事件字段 `tests/llm_test.ta#run_retry_info_fields`、ACP 投影 `tests/acp_test.ta#run_llm_retry_update` |
| R2.9 | `llm/error/mid-stream-eof` |
| R2.9b | `llm/transport/connect-retry`, `llm/transport/head-reset-retry`, `llm/transport/body-eof-retry`, `llm/transport/body-eof-retry-exhausted` |
| R2.10 | `llm/cancel` |
| R2.11 | `llm/transport/head-chunk-timeout`, `llm/transport/head-timeout-shared-budget`, `llm/transport/write-no-read-timeout`, `llm/transport/body-silent-timeout-retry`, `llm/transport/mid-stream-reset-retry`, `llm/transport/mid-stream-reset-exhausted`；场景 `scenarios/mid-stream-reset-retry` |

## 8. 与原版的锚点

- `pkg/llm/types.go`：`LLMEvent` 的 6 种类型名与字段（start / text_delta / thinking_delta / tool_call_delta / done / error）。
- `pkg/llm/eventstream.go`、`pkg/llm/responses_stream.go`、`pkg/llm/anthropic.go`：SSE 帧解析与 provider 差异。
- `pkg/llm/errors.go`：`ClassifyAPIErrorWithRetryAfter`, `IsRetryableError`, 429/500/502/503/504。
- `pkg/agent/llm_retry.go`：退避上限、可重试判定与 base delay（1s / rate limit 3s）。
- `pkg/agent/loop.go:24-25`：ChunkTimeout=120s / TotalTimeout=600s（R2.11 超时默认值）。

## 9. 模块 done 判据

16 个向量 PASS；每个 `stream` 调用的事件序列以 Start 开始、以 Done/Error 结束；`sse_decode` 在随机分片下输出与原分片一致（加一条属性测试：把同一 SSE 文本按 1/3/7 字节切分，帧序列相等）。