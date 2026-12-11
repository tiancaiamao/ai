# 08 — traceevent（观测日志）

> ⚠️ **本文件描述现实现。目标设计已定：ai6 业务事件改用 tinyactor 统一
> trace 事件流（文件环 sink），本模块收缩为无状态纯函数封装，落盘/导出/
> 解码全部移交 runtime 与 `tools/trace_decode`。目标设计见
> [design/observability.md](../design/observability.md)，随实现落地时本
> 文件按其 §7 重写（R8.24/R8.26/R8.27 相关规则与向量届时删除）。**

## 1. 职责 / 非职责

**职责**：接收其他模块发来的 `TraceEvent`，按时间顺序落成 `trace.jsonl`，并导出 Perfetto 兼容的分段文件（`trace.perfetto.json` 为第 0 段，后续为 `trace.perfetto.part-<n>.json`，游标在 `trace.perfetto.state`）；维护 span 父子关系与字段归一化。

**非职责**：不做指标聚合/统计面板（用户已把 metrics 划掉）；不采样；不修改事件；不被其他模块调用（只接收消息）。

## 2. 可观测边界（黑盒视角）

| 观测点 | 形式 | 例子 |
|---|---|---|
| 输入 | 发给 trace actor 的 `TraceEvent` 消息 | `{Name:"tool_execution", Phase:"B", Category:"tool"}`（#469 改回 B/E span，原为 X） |
| 输出 1 | `trace.jsonl` 的字节行 | 每行一个 JSON 对象 |
| 输出 2 | `trace.perfetto.json`（第 0 段）、`trace.perfetto.part-<n>.json`（后续段）的字节内容 | `{"traceEvents":[...]}` |
| 输出 3 | `trace.perfetto.state` 的字节内容 | `<段起点字节> <段号>` |
| 输出 4 | stderr 警告（flush 失败时） | `WARN trace flush failed: ...` |
| 副作用 | 只写本 run 目录下的 trace 文件 | 不写 stdout、不改事件源 |
| 不依赖 | llm / tools / agent / context / session / ctl | 纯 sinks |

**关键**：测试断言输出文件的内容（时间戳归一化后）和 span 关系；trace actor 不向任何业务模块回消息。

## 3. 契约

```ta
type Phase { B; E; X; I; C }
type Category { llm; tool; event; log }      // metrics 已划掉，不实现
type TraceEvent = {
  ts: String,          // ISO8601，测试注入 now()
  name: String, phase: Phase,
  traceId: String, spanId: String, parentSpanId: String,
  category: Category, fields: Dict(String, Json)
}

fn start(dir: String, deps: TraceDeps) -> Pid             // spawn trace actor
fn emit(actor: Pid, e: TraceEvent) -> Unit
fn span_begin(actor: Pid, name: String, cat: Category, parent: String) -> String
fn span_end(actor: Pid, spanId: String, fields: Dict(String,Json)) -> Unit
fn flush(actor: Pid) -> Unit
fn to_perfetto(events: List(TraceEvent)) -> String        // 纯函数
```

**不变量**：
- 写出的事件顺序 = 收到的消息顺序（单 actor 串行）。
- 每个 `B` 有且只有一个同名 `E`；`X` 自带 dur；`I` 无 dur；`C` 带 counter 值。
- `spanId` 全局唯一（`new_id()` 注入）；`parentSpanId` 不存在时视为根。
- `to_perfetto` 是纯函数：对同一事件列表返回同一文本。

## 4. 状态归属与并发

- 一个 trace actor 独占文件句柄与事件列表；所有 emit 都是异步消息，**不阻塞业务模块**。
- `flush` 由 agent 在 TurnEnd 后（R8.27 起为 fire-and-forget，不等待导出）、ctl 在 shutdown 时同步调用；shutdown 返回后文件确定完整可读（L2/L3 依赖此保证；R8.27 前者不保证——见 R8.27 事故记录）。
- 多 run 各自写自己的 `~/.ai/runs/<id>/trace.jsonl`；无共享文件。

## 5. 行为规则

- **R8.1** 每个 `emit` 追加一行 JSON 到 `trace.jsonl`；字段顺序固定为 `ts,name,phase,traceId,spanId,parentSpanId,category,fields`，便于逐字节比较。
- **R8.2** `span_begin` 生成 spanId、发 `B`；`span_end` 发 `E` 并带上传入 fields；父子通过 `parentSpanId` 关联。
- **R8.3** `span_begin/end` 用于 turn、compaction、prompt/agent/event_loop 与单次工具调用；工具 span 的 `duration_ms` 由 E 事件补（#469 由 X 改回 B/E）。
- **R8.4**（修订）delta 事件为 `I`（instant）、category=`llm`：`text_delta`/`thinking_delta` fields `chars`（本片段长度）+ `delta`（本片段逐字原文，W11-3b E3 改名并补字段，锚 pkg/agent/llm_stream.go:149/167）；`tool_call_delta` fields `content_index`/`tool_call_id`/`tool_name`（锚 :186）。相位依据原版：原版这些事件经 `traceevent.Log` 发出，恒为 `PhaseInstant`（pkg/traceevent/trace.go:27）。曾用 `C`（counter）是 ai6 偏离——Chrome trace 的 counter 事件要求 args 全为数字，带字符串 `delta` 的 C 事件在 ui.perfetto.dev 全量报 `json_parser_failure`（实证 run a1796829333808：2274 条 delta C 事件 → 2240 个 trace errors）。
- **R8.5**（修订，R8.5-D）每条事件（emit/`B`/`E`）处理时即逐条 append 到 `trace.jsonl`（append 失败输出 WARN、事件丢弃，尽力而为）；`flush` 由 `trace.jsonl` 全量重建 `trace.perfetto.json`（R8.24，流式分块，内存峰值有界）后返回。修订原因：旧「turn 边界整体覆盖写 jsonl」下，进程在 turn 中途崩溃会丢掉整个 turn 的 trace（运行事故 run a1796471943638：末 turn 24 次 llm_call span 随崩溃丢失），且每次 flush 全量重写随 run 时长 O(n²) 增长。
- **R8.6** Perfetto 产物为 **`{"traceEvents":[...]}` 包装的合法 Chrome trace JSON**（R8.24 修正：trace_processor 只认数组/包装形态，NDJSON 会被静默吞成 0 事件——UI 表现为加载成功但 Empty workspace，此前文档声称「逐行 JSON 原生兼容」是错的，实证见 tests/ORIGIN.md R8.24）：事件对象含 `"name"/"cat"/"ph"/"ts"/"pid":1/"tid":1/"traceId"/"spanId"/"parentSpanId"/"category"/"fields"`；`displayTimeUnit` 不输出；`ts` 为注入时间换算的微秒整数；每事件含 `cat`（category 字符串）；X 事件含 `dur`（毫秒字段 ×1000 微秒；读 `duration_ms`，回退 ai6 自有的 `dur_ms`）；I 事件含 `"s":"t"`（原版 perfetto.go:66-108）。
- **R8.7** 文件写失败：输出一条 stderr WARN，业务事件流不受影响；trace actor 继续接收事件（尽力而为）。R8.5 修订后 jsonl 的失败点在逐条 append：失败的那一行丢弃（无 buffer 重试语义，trace 本身尽力而为），后续 append 不受影响。
- **R8.8** 不实现 `metrics` category；若收到该 category，降级为 `log` 并输出 WARN（避免旧调用方崩溃）。
- **R8.9** 每个 turn（无论 `done` / `cancelled` / `max_turns` / 错误退出）必须恰好发一个 `turn E`；`E` 的 `fields.reason` 记录收尾原因。被取消的 turn 同样发 `E`，保证 flush 不被后续 turn 的存在与否决定。
- **R8.10**（#469 对齐原版 `pkg/agent/tool_exec.go:62/88-115`）工具 dispatch 前发 `tool_start I`（category=tool，fields 为完整参数 `args`/`tool`/`tool_call_id`）并开 `tool_execution B`（fields `raw_name`/`tool`/`tool_call_id`）；结束时发 `tool_end I` 与 `tool_execution E`（B fields + `duration_ms`/`error`，失败另加 `error_message`）。`duration_ms` 取注入时钟差值。取消路径在 `tool.cancel X` 后补 `tool_execution E`（`error:true`、`error_message:cancelled`），保持 B/E 配平。
- **R8.17**（W11-3b E1，锚 pkg/agent/agent.go:277）事件镜像：sink 事件发生处发同名镜像事件，phase=`I`、category=`event`、fields 为事件自有字段（`turn_start`{}`turn_end`{reason}、`tool_execution_start`{tool_call_id,tool_name}、`tool_execution_end`{tool_call_id}、`error`{error_message,error_stack}、`compaction_start`{}、`compaction_end`{}）；spanId 为新分配子 span、parentSpanId=turnSpan；`turn_end` 镜像在内层结束后独立发，与唯一 `turn E` 一一对应。W11-3b-fix 补 flush 时序契约：`turn_end` 镜像必须先于本 turn 的 `turn E`（全仓唯一 flush 触发点，R8.9/R8.5）发出——否则滞后行会在下一 turn 的 flush 点泄出（`/set trace-events off` 后破「零增长」契约），且末 turn 无后续 flush 时永不落盘（单 turn 会话 trace.jsonl 缺 `turn_end`）。
- **R8.18**（W11-3b E4，锚 pkg/agent/tool_exec.go:76/97）工具诊断事件：dispatch 失败发 `tool_call_invalid_args`（fields `tool`/`tool_call_id`/`raw_args`/`error`）与 `tool_call_unresolved`（fields `raw_name`/`args`/`available_tools`），phase=`I`、category=`tool`、spanId=call_id、parentSpanId=turnSpan；失败 dispatch 仍收 `tool_execution B/E` 与 `tool_end I`（`error:true`）。
- **R8.11** 事件开关真实生效：`/set trace-events <on|off|all|default|enable <selectors>|disable <selectors>>`；selector 组 `llm/tool/event/log`（成员按 ai6 事件集裁剪，见 R8.16）；unknown selector 报错 `unknown trace events/selectors: <names>`；`enable/disable` 缺 selector 报错；空值显示当前启用集（CSV）；生产 emit 闭包每条事件 emit 前按事件名过滤（默认除 `tool_call_delta` 外全启用，语义锚点原版 config.go:33-117 + rpc_config_handlers.go:304-370）。
- **R8.12** log 桥：warn sink 同步镜像 `log:warn` 进 trace（category=log，fields `level/source/message`）；`log_event` 纯函数支持 info/warn/error；目录内任意 `log:*` 动态名可单独 enable/disable（原版 slog_bridge.go + config.go isDynamicEventName）。
- **R8.13** `llm_request_json` 是 `I`（instant 请求快照，非计数器）、category=`llm`、fields 含逐字请求体 `json` 与字节数 `bytes`（原版 client.go:157-163，逐字全存、无截断）；`actor_pid` 为 ai6 扩展。截断口径回退到 §6：仅当单条事件（fields 序列化字节）>1MB 时统一截断到 10000 并加 `truncated:true`（types.ta `max_event_bytes`）。#469 的「任一 String >10000 即截断」口径已回退——它把 22KB 的 `llm_request_json` 请求体截掉了，与 §6 和原版逐字全存都不符（实证 run a1796829333808：22KB 请求体被截到 9934 字符）。
- **R8.14** phase 只允许大写 `B/E/X/I/C`；compaction 的第三路即时事件（idle skip、compact 错误/ask、manual no-op）用 `I`。
- **R8.16** ai6 事件目录（31 名；`tool_call_delta` 保留但默认关闭，与原版 config.go:252-255 对齐）：`prompt、agent_start、agent_end、message_start、message_end、event_loop、turn、turn_start、turn_end、tool_execution、tool_start、tool_end、tool_execution_start、tool_execution_end、tool.cancel、tool_call_invalid_args、tool_call_unresolved、error、compaction、compaction_start、compaction_end、llm_call、llm_prefix_cache_check、text_delta、thinking_delta、tool_call_delta、llm_request_json、llm_response_json、log:info、log:warn、log:error`；组成员：event={prompt,agent_start,agent_end,message_start,message_end,event_loop,turn,turn_start,turn_end,tool_execution_start,tool_execution_end,error,compaction,compaction_start,compaction_end}、tool={tool_execution,tool_start,tool_end,tool.cancel,tool_call_invalid_args,tool_call_unresolved}、llm={llm_call,llm_request_json,llm_prefix_cache_check,llm_response_json,text_delta,thinking_delta,tool_call_delta}、log 不变。
- **R8.19**（W11-3b E2，锚 pkg/llm/client.go:209-213）LLM 非 200 响应：consume Error 分支（kind ∈ {api,rate_limit,reasoning_required,context_length}）发 `llm_response_json`，phase=`I`、category=`llm`，fields `error_type`（kind）+`http_error:true`+`json`（逐字响应体）；位于 recover/错误处理之前。
- **R8.20**（W11-3b E6，锚 pkg/agent/llm_stream.go:98-108/200-233）`llm_call` span fields：B 含 `model`/`provider`/`api`；E 含 `input_tokens`/`output_tokens`/`total_tokens`/`duration_ms`（及既有 prefix cache 字段）。
- **R8.22**（#469 问题 3 的 flush 边界）`prompt E`/`agent_end`/`event_loop E` 在本 turn 的 `turn E` 之后发出（对齐原版 `defer span.End()`）；R8.5 的 jsonl 是逐条 append，所以尾部事件不会丢，perfetto 仍只在 `turn E` flush，末 prompt 的尾部事件要等下一次 flush。R8.26 已把文件级切分/轮转加入范围（分段导出，见下）。
- **R8.21**（#469 问题 4，只核对不改 emit）原版 `llm_call E` 另有 `stop_reason`/`prompt_processed_tokens`/`prompt_ms`/`prompt_tokens_per_second`/`input_tokens_per_sec`/`output_tokens_per_sec`/`total_tokens_per_sec`/`first_token_ms` 与重试 `attempt`；ai6 当前未发这些字段，登记为独立字段缺口。`llm_prefix_cache_check` 仅 miss 发、命中留在 `llm_call` fields，与原版 `pkg/agent/llm_prefix_cache.go:27-33` 一致。
- **R8.23**（#472 根治，trace actor 有界化）jsonl 是唯一事实来源（SSOT）：事件落盘后不进任何内存列表，actor 状态只剩 `spans`（未闭合集合，End 即 `dict.remove` prune），内存占用 = 未闭合 span 数，与 session 事件总量无关。`flush` 由 jsonl 全量重建 perfetto 产物（流式分块转换，格式见 R8.6/R8.24）；double-end 重复 End 走丢弃分支；prune 后晚到子 span 的 parent 校验降级挂根（`parentSpanId` 空）。语义向量 `trace/span-prune`。
- **R8.24**（perfetto 产物格式修正）`trace.perfetto.json` 必须是 `{"traceEvents":[...]}` 包装的合法 Chrome trace JSON：trace_processor 不认 NDJSON（一行一事件），会静默吞成 0 事件。每次 `flush` 由 jsonl 全量重建（write 截断写头 → 分块流式转换 append → 补 `]}`），任意 flush 点产物均合法、可直接拖入 ui.perfetto.dev；空 jsonl 得到空数组。向量 `trace/perfetto-shape`（字节级钉死包装格式）、`trace/flush-order`（重建写序）。
- **R8.27**（导出与 sink 分离 + 封段即 checkpoint；两次真机 100% CPU 卡死事故的根治）R8.26 的导出仍在 trace sink 内同步执行，且 `trace.perfetto.state` 只在 flush 收尾落盘。实测后果（run a1796899266887-69686-1：旧构建无轮转，每次 turn E 从 0 重导 31MB；run a1796967564624-30506-1：新构建单次 flush 跨 170MB 积压、中途零 checkpoint）：导出耗时分钟级时 sink 被占死，所有对 sink 的同步调用（`span_begin`、flush 等待、事件镜像）全部饿死，业务表现为整体无响应、CPU 单核烧满（栈指纹 `str_index_of_ctrl`+`str_concat`）。修复：(1) 导出迁入独立 exporter actor，独占游标状态，sink 只转发 Flush 消息（保持 EmitMsg→flush 顺序），慢导出只排队不阻塞 sink；(2) 生产事件路径 `prod_emit_step_async` 对 turn E 只请求导出不等完成（`flush_fire`），同步 `flush` 保留给测试与关停——ctl `close_line` 关停前同步 flush 一次，保证末 turn 产物不随 SIGTERM 丢失（L3 check-trace 依赖）；(3) 每次**封段立即 checkpoint state**（先落 part 再写 state，崩溃后游标指向的范围一定已完整导出），巨积压导出中途被杀也不再从头重放；flush 收尾不再重复写 state。语义向量 `trace/segment-rotation`（写序含封段 checkpoint）、`trace/segment-restart`。
- **R8.26**（perfetto 分段导出，取代 R8.24 的全量重建写放大）`trace.jsonl` 仍是唯一事实来源；perfetto 改为按字节阈值切段：第 0 段沿用 `trace.perfetto.json`，第 n 段为 `trace.perfetto.part-<n>.json`，每段都是独立合法的 `{"traceEvents":[...]}`。`trace.perfetto.state` 记录 `<段起点字节> <段号>`，仅在切段时落盘；flush 只从段起点流式读到 EOF、整体重写当前段，单次读/写量 ≤ 段阈值 + 一行，不随 run 历史增长。崩溃后按 state 重放当前段即幂等恢复，历史段不再改动。段大小由 `TraceDeps` 注入（生产 4MB，L1 用小阈值），非 serve 启动截断 jsonl 时同步清空 state。向量 `trace/segment-rotation`、`trace/segment-restart`。

## 6. 错误与边界

- 目录不存在 → `start` 前由 ctl 创建；trace 模块自身只 mkdir 一次。
- 事件字段含不可 JSON 序列化值 → 转为字符串后写入，不丢事件。
- 时间戳乱序（测试注入）→ 按接收顺序写，不排序；顺序即因果。
- 单条事件 >1MB → 截断 `fields` 中字符串值到 10000 字符并加 `truncated:true`。

## 7. 验证

| 向量 ID | 输入事件序列 | 期望可观察结果 |
|---|---|---|
| `trace/round-trip` | 5 个事件，固定 now | `trace.jsonl` 与向量逐字节相等 |
| `trace/span-parent` | turn B → tool X → compaction B/E → turn E | parentSpanId 关系正确；B/E 配对 |
| `trace/phase-x` | 工具 X 带 dur_ms=12 | Perfetto 中 ph=`X`，args.dur_ms=12 |
| `trace/counter` | 3 个 TextDelta I | Perfetto 中 3 条 ph=`I`（含 `s:"t"`），chars 为片段长度 |
| `trace/span-prune` | outer B → inner B → inner E → inner E 重复 → late B(parent=inner) → late E → outer E | double-end 不多出 E 行；late 的 parentSpanId 降级为空（挂根） |
| `trace/perfetto-shape` | 任意 2 事件 | 每行可被 `json.parse`；无外层包裹；每事件含 cat、X 含 dur |
| `trace/perfetto-fields` | B/X/I/log 四类事件 | cat 按 category；X 的 dur=12000µs（dur_ms=12）；I 的 s="t" |
| `trace/events-toggle` | on/off/enable/disable/all/动态 log:*/unknown selector 序列 | 每步后 is_enabled 结果与启用集 CSV；unknown 报错 |
| `trace/log-bridge` | warn/error log_event | JSONL 字节：name=log:warn/log:error、phase=I、category=log、fields level/source/message |
| `trace/flush-order` | emit 若干后 flush | jsonl 先完整，perfetto 后 append 增量；文件均可读 |
| `trace/write-fail` | 注入只读目录 | stderr 含 WARN；emit 不抛异常；其他模块不受影响 |
| `trace/metrics-degraded` | category=metrics | 写为 log；stderr WARN |
| `trace/cancel-turn-pair` | turn B → tool.cancel X → turn E(reason=cancelled) → flush | B/E 配平，E 带 reason，jsonl 存在且可解析 |
| `trace/oversize-field` | 单事件 fields 序列化 >1MB（1100000 字符） | 值被截断到 10000 + `truncated:true` |
| `trace/field-verbatim` | 22000 字符字符串、事件 <1MB | 字段逐字保留、无 `truncated` 标记 |
| `trace/deterministic` | 同一事件列表调用 `to_perfetto` 100 次 | 输出哈希相同 |

运行：`make test-module M=trace`。断言：`assert_file_bytes`, `assert_json_parse`, `assert_parent_graph`。

### 规则 → 向量覆盖

| 规则 | 向量 |
|---|---|
| R8.1 | `trace/round-trip` |
| R8.2 | `trace/span-parent` |
| R8.3 | `trace/phase-x`, `trace/span-parent` |
| R8.4 | `trace/counter` |
| R8.5 | `trace/flush-order`, `trace/per-run-isolation` |
| R8.6 | `trace/perfetto-shape`, `trace/perfetto-fields` |
| R8.7 | `trace/write-fail` |
| R8.8 | `trace/metrics-degraded` |
| R8.9 | `trace/cancel-turn-pair` |
| R8.10 | `agent/trace-event-catalog`, `agent/r5c-tool-shape`, `trace/cancel-turn-pair` |
| R8.11 | `trace/events-toggle`, `deps/trace-events-settings` |
| R8.12 | `trace/log-bridge` |
| R8.13 | `agent/llm-request-trace` |
| R8.14 | `agent/llm-request-trace`（I 大写）、`tests/deps_test.ta#W6G A4`（compaction 即时错误 I） |
| R8.16 | `trace/events-toggle` |
| 边界条件（§6） | `trace/oversize-field`, `trace/deterministic` |
| R8.23 | `trace/span-prune`, `trace/write-fail`, `trace/flush-order`, `trace/per-run-isolation` |
| R8.24 | `trace/perfetto-shape`, `trace/flush-order` |
| R8.26 | `trace/segment-rotation`, `trace/segment-restart` |
| R8.27 | `trace/segment-rotation`（写序含封段 checkpoint）, `trace/segment-restart` |

## 8. 与原版的锚点

- `pkg/traceevent/types.go`：`TraceEvent{Timestamp,Name,Phase,TraceID,SpanID,Fields,Category}`；Phase=B/E/X/I/C；Category=llm/tool/event/metrics/log。
- `pkg/traceevent/perfetto.go`：Perfetto JSON 导出结构（文件位置以仓库实际为准）。
- `pkg/traceevent/span.go`：`Span` 的 begin/end 与父子关系。
- 用户指示：trace 只做追踪日志，metrics 划掉。

## 9. 模块 done 判据

10 个向量 PASS；trace 模块不 import 任何业务模块；任何 emit 不阻塞调用方；flush 后两个文件可被独立解析。（R5c 后新增 `trace/cancel-turn-pair`，共 12 个向量。）