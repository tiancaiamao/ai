# 08 — trace（进程级统一事件流）

> 本文件描述已落地实现。设计背景见 [design/observability.md](../design/observability.md)；
> 历史来源与规则登记见 `tests/ORIGIN.md` / `tests/rule-manifest.json`。
> 旧实现（ai6 自己的 `trace.jsonl` + Perfetto 分段导出）已删除：落盘归
> tinyactor 进程级文件环 + append-only span ledger，读侧归 `tools/trace_decode`。

## 1. 职责 / 非职责

**职责**：把业务事件序列化成不透明 JSON payload，交给 tinyactor 的进程级
trace sink；维护 span 句柄、事件目录与双层开关（业务组在 TA 侧过滤，runtime
组在 C sink 侧过滤）；提供测试/关停用的 `flush()`。

**非职责**：不写 jsonl、不生成 Perfetto 文件、不维护 `spans` 表、不做采样或
指标聚合；不启动 actor（模块本身无状态纯函数）；不决定落盘格式与轮转。

## 2. 可观测边界（黑盒视角）

| 观测点 | 形式 | 例子 |
|---|---|---|
| 输入 | `TraceEvent` 值 + 调用方注入的 `now()` / `new_id()` | `event(now(), "turn", "B", sid, span, "", "event", fields)` |
| 业务输出 | 进程级文件环中的业务记录 + `trace-spans.bin` span ledger | `~/.ai/runs/<id>/trace-000000.bin …`、`trace-spans.bin`；非 serve 装配落到 `~/.ai/traces/` |
| 解码输出 | `tools/trace_decode [--perfetto] <trace-*.bin>` | jsonl：`{"ts_ns", "file", "kind":"business", "payload":{…}}`；Perfetto：`{"traceEvents":[…]}`，事件含 `name/cat/ph/ts/pid/tid/args`，span 带 `dur`，instant 带 `s:"t"` |
| 读侧全文展开 | `tools/perfetto_view.py --run <run> raw.perfetto.json view.perfetto.json` | `llm_request_json` 的每条消息一个 arg（`msg[012] assistant` = 该条可读全文）；`--request N[,N]` / `--from-ns` / `--to-ns` 切片 |
| 开关输出 | `/set trace-events` 回显 + settings CSV | `events: turn,llm_call,…,sched` |
| 副作用 | 只写本进程的 sink 目录；不写 stdout | 业务 emit 入 C 队列即返回 |
| 不依赖 | llm / tools / agent / context / session / ctl | 只 import `tinyactor:lib/trace` 与基础库 |

**关键**：断言在解码产物上做（B/E 配对、字段齐全、`turn E` 收尾、Perfetto
包装合法）；`ts_ns` 是 sink 相对时间，解码器按它排序，业务 payload 里的
`ts` 是调用方注入的墙钟毫秒字符串，二者不混用。

## 3. 契约

```ta
type TraceEvent { ts, name, phase, traceId, spanId, parentSpanId, category : String,
                  fields : Dict(String, Json) }
type Span     { id, name, cat, parent : String }

pub fn event(ts, name, phase, traceId, spanId, parentSpanId, category, fields) -> TraceEvent
pub fn span_begin(new_id, name, cat, parent) -> Span          // 生成句柄；调用方发 B
pub fn span_end(span, fields) -> Int                          // 由句柄发 E，不查表
pub fn emit(event) -> Int                                     // B/E → trace.span；其余 → trace.emit
pub fn actor_spawn_event(pid, role) -> TraceEvent              // {pid, role} 登记事件
pub fn to_payload(event) -> String                            // name/phase/cat/fields + 元数据
pub fn set_sink(dir) -> Int                                   // 进程一次，count/size 取默认
pub fn set_runtime(names) -> Int                              // runtime 组：trace.set
pub fn is_runtime_enabled(name) -> Bool
pub fn dropped() -> Int
pub fn flush() -> Int                                         // 仅测试/关停
```

业务 payload 的固定键：`name`、`phase`、`cat`、`fields`、`ts`、`traceId`、
`spanId`、`parentSpanId`。解码器只读 `name/phase/cat` 做 Perfetto 包装，其余
键原样透传；ai6 不再有自己的落盘字节格式。

## 4. 状态归属与并发

- 一个进程一条流：runtime（sched/gc）与业务（llm/tool/event/log）共用 C 侧
  单写者线程与同一文件环；不存在融合工具、pid join 或 tid 分段。
- `set_sink` 由 `src/deps.ta` 的 `build_common` 在 run 目录确定后调用一次
  （tinyactor 默认 4 × 1 MiB 环）；第二个调用失败。B/E 同时进不轮转的
  `trace-spans.bin`，因此环环绕不丢层级。runtime 组出厂关闭，`enable/set`
  后从 enable 时刻开始记录。
- `emit` 是业务侧同步序列化 + 入队，不阻塞等落盘；`flush()` 阻塞排空 + fsync，
  只在测试断言前、ctl shutdown 和 `ai acp` stdio EOF 退出前调用，业务 turn
  路径不 flush。关停时 `dropped()` 非 0 会写 warn/STDERR。
- serve 每次 run 独立目录：`~/.ai/runs/<id>/trace-000000.bin …`；非 serve
  装配（如 `ai acp`）用 `~/.ai/traces/trace-*.bin`，绑定 sink 前清掉该目录旧
  `trace-*.bin`，避免解码器 glob 混入上个进程的相对时间戳记录。
- **遗留文件**：`~/.ai/traces/trace.jsonl` 是 #501（进程级 trace 流落地）之前
  旧实现的产物，现行代码（TA src、tinyactor C sink、Go 参考实现）都不读不写。
  旧构建（≤ #500，含 30c8e29 的非 serve 启动截断）的 `ai acp` 每次启动会把
  它截断成 0 字节，故老机器上残留的 0 字节 `trace.jsonl` 只是死文件，可安全
  删除；判断落盘健康只看 `trace-*.bin`/`trace-spans.bin`，与它无关。
- **可见性滞后**：写者线程逐条 `fwrite`，走 stdio 缓冲；只有 `flush()`
  （测试断言 / ctl shutdown / acp stdio EOF）才 `fflush`+`fsync`。活进程的
  `trace-*.bin`/`trace-spans.bin` 对其它进程可能显示 0 字节或大小不变
  （64 字节文件头仍在缓冲），不是「落盘断了」。

## 5. 行为规则

- **R8.1**（重定义）每条 `emit` 序列化一次 payload，按相位分流：`B/E` 调
  `tinyactor:lib/trace.span(payload_json)`（环 + append-only ledger），其余
  调 `tinyactor:lib/trace.emit(payload_json)`；调用点不变。payload 是
  `{name, phase, cat, fields, ts, traceId, spanId, parentSpanId}` 的
  JSON 对象。字节顺序由 sink 决定，ai6 不钉字节序；旧「逐字节相等的
  `trace.jsonl` 行」契约作废。
- **R8.2** `span_begin(new_id, …)` 返回带元数据的句柄 `{id, name, cat,
  parent}`，B 由调用方随句柄发出；`span_end(句柄, fields)` 用句柄自身的
  name/cat/parent 发 E，无需查 `spans` 表。JSONL 保留全部原始 B/E；Perfetto
  模式按 `spanId` 逐轮配对，丢弃未配对的 B/E，避免 import error。
- **R8.3** span 用于 turn、compaction、prompt/agent/event_loop 与单次工具调用；
  工具 span 的 `duration_ms` 由 E 事件补（#469 由 X 改回 B/E）。
- **R8.4**（修订）delta 为 `I`、category=`llm`：`text_delta`/`thinking_delta`
  带 `chars` + 逐字 `delta`，`tool_call_delta` 带 `content_index`/`tool_call_id`/
  `tool_name`；三者出厂**全部默认关**（对齐原版
  `pkg/traceevent/config.go:257-260` defaultEnabledEvents 对三个 delta 的注释），
  需要时用 `/set trace-events enable thinking_delta` 显式开启。曾用的 `C` 相位
  会让 Perfetto 报 `json_parser_failure`，已回退（run a1796829333808）。
- **R8.5**（退役）旧「逐条 append `trace.jsonl` + flush 全量重建 Perfetto」
  规则删除：写盘交给 C 写者线程，导出交给离线解码器；turn 边界不再 flush，
  O(n²) 重建与导出阻塞 sink 的事故路径从结构上消失。
- **R8.6**（重定义）Perfetto 产物由 `tools/trace_decode --perfetto` 离线生成，
  形如 `{"traceEvents":[…]}`；业务事件 `name/cat/ph` 取自 payload（`I/i`
  归一化为 Chrome trace 的小写 `i`，其它非法值也回退 `i`），`pid=1`、
  `tid=1`，`args` 为 payload 的 `fields`，`X` 事件按
  `fields.dur_ms`/`duration_ms` 输出整数微秒 `dur`，`i` 事件带 `s:"t"`；
  B/E/X 在同一 track 上恢复 span 与父子嵌套。runtime 事件由 C 记录直接
  映射：`run` 为带整数 `dur` 的 `X`，起点按结束时刻回推 `ts - dur`；
  `spawn/send` instant 按 emission 顺序配对同一 actor 的下一次 `run`
  并共享 `flow_ids`（UI 调用箭头）；`park/gc/die` 为带 `s:"t"` 的小写
  `i`，按 actor tid 分道。`ts` 为 sink 相对时间换算的整数微秒，不输出
  `displayTimeUnit`。旧「flush 时由 jsonl 重建」作废。
- **R8.7**（重定义）`set_sink` 失败（目录不可写/二次调用）返回 -1，生产路径
  尽力而为不中断业务；队列满或 payload 过大计 `dropped()`；旧「WARN trace
  append/flush failed」文本不再由 ai6 产生。
- **R8.8** 不实现 `metrics` category；若收到则降级为 `log`（历史兼容，当前
  生产路径不再构造该类别）。
- **R8.9** 每个 turn（done / cancelled / max_turns / 错误退出）恰好一个
  `turn E`，`fields.reason` 记收尾原因；取消路径同样配平。
- **R8.10** 工具 dispatch 前发 `tool_start I`（args/tool/tool_call_id）并开
  `tool_execution B`（raw_name/tool/tool_call_id），结束发 `tool_end I` 与
  `tool_execution E`（带 `duration_ms`/`error`，失败带 `error_message`）；
  取消路径补 `tool_execution E(error:true, error_message:cancelled)`。
- **R8.11** `/set trace-events <on|off|all|default|enable …|disable …>` 双层
  生效：业务选择器由 TA 侧 emit 闭包过滤；`sched`/`gc` 由 C sink 的
  `trace.set/enable/disable` 过滤；`off/none` 与裸 selector replace 同时作用
  两层，回显/settings CSV 含显式打开的 runtime 组；unknown selector 报错。
- **R8.12** warn sink 镜像 `log:warn`（category=log，fields
  `level/source/message`）；`log_event` 支持 info/warn/error，任意 `log:*`
  动态名可单独开关。
- **R8.13**（修订，第七轮 = digest `llm_request_v2`）`llm_request_json` 为 `I`、
  category=llm，fields 逐字保存请求体 `json` 与 `bytes`（`actor_pid` 为 ai6 扩展）；
  仅当单条事件 fields 序列化 >32000 字节（`types.max_event_bytes`，环安全上限，
  见 §6）时改写 fields：`json` 是**顶层含 `messages` 数组的可解析请求体**→ 换成
  **指针 + 形状**的摘要：`digest:"llm_request_v2"`、`body_bytes`、`body_sha256`
  （正文身份，与旁路 blob 文件名同前缀，可回读校验）、`model`、`message_count`、
  `tool_count`、`tools`（最多 64 个名字），请求体原文不进 payload、**不挂
  `truncated`**；前缀关系（`prefix_*`/`prev_messages`/`dropped_messages`/
  `delta_messages`）与 `delta` 见 R8.13b。其余超限事件照旧把字符串剪到 10000 字节
  并加 `truncated:true`；摘要本身仍超预算也回落同一 clip 路径。22KB 级请求体逐字
  保留（run a1796829333808 的旧截断口径已回退）。
  - **不再进事件的三种副本**（第七轮，用户驳回冗余）：`messages` 窗口（首 8+尾 8
    条 × `{index, role, bytes, sha256, preview}`）、`transcript`（全量可读列表，
    第五轮曾取代 I-7 的 `messages_all`）、`head`（请求体前 1024 字符）、
    `messages_omitted`（可由 `message_count` 推出）。理由：正文全文本来就在
    `json_blob` 旁路文件里，读侧 `tools/perfetto_view.py` 把 `messages[i]` 摊成
    perfetto args（R8.13c），事件里再存一份是**同一份数据存两遍**；顺带省掉写侧
    每条窗口消息一次 `json.write`+`sha256`（那正是之前 arena 贴边 `'oom` 的大头）。
  - 口径：`body_sha256`/`body_bytes` 覆盖整条请求体，`delta`（新增消息的 wire
    JSON）覆盖增量 → 「初始 blob + 逐步 delta」就能重建整段对话，不必在事件里
    再印一份全量列表；compact 之类前缀不连续的请求，`delta` 自然就是那一坨新增
    内容（`prefix_shape` 如实标注是 `cold|appended|truncated|partial`）。
- **R8.13b**（第三轮）摘要路径再加**可直读的增量与前缀关系**，perfetto 里不必回查
  blob / grep 索引：
  - `delta`：相对上一次请求**新增**那几条消息的 wire JSON（`providers.encode_messages`，
    与请求体同一条编码路，逐字可读）。起点由前缀判定给出：主 turn 用
    `prefix_cache.Verdict`（`appended`→上次条数，`truncated`→本次条数，
    `messages_diverged`→`diverge_index`，其余→0），compact ask/summary 用
    「会话快照可见消息（`filter(non_system, ctx_build(system, visible(snapshot)))`）
    对 `req.messages`」逐条比 **provider 收到的编码字节**（`encoded_lcp`：不用
    `prefix_cache.fingerprint` 的 message_json 哈希，那把 assistant 顶层 id 也
    算进指纹，快照往返会填 id、现场构造是 `""`，字节一致却报 diverge）。
    上限 `types.delta_emit_chars()`=12000 字符（emit 侧先剪），digest 侧
    `attach_delta` 再按剩余预算二次裁剪并加 `…[+N chars cut; full body in
    json_blob]` 标记，放不下就整条丢成 `delta_omitted:true`——绝不因为 delta
    把整条摘要挤进 clip 路径。
  - 主 turn 的 `llm_request_json`（digest 路径）另带 `prefix_reason`/`prefix_hit`/
    `prefix_shared`/`prev_messages`/`dropped_messages`/`delta_messages`，与同请求的
    `llm_call E`、`llm_prefix_cache_check` 同一份 verdict，不必回头对齐事件。
  - compact ask/summary 的 `llm_request_json`（`source=ask|summary`）带
    `prefix_shape`（`cold|appended|truncated|partial`，**自己的词**，不套 loop 的
    `prefix_hit` 语义：151/152 共享在那边也是 false）、`prefix_shared`、
    `prefix_prev_source:"session_snapshot"`、`prev_messages`、`curr_messages`、
    `dropped_messages`、`delta_messages`、`delta`。诚实标注：compact 侧没有 loop
    的「上一请求指纹」，prev 只能是会话快照，不是上一请求的实际 body。
  - 实测（run a1797502355449-74337-1，真实模型）：215 条请求 `prefix_reason=appended,
    prefix_shared=212, delta` 就是那 2 条新消息；153 条 summary 请求
    `prefix_shape=partial, prefix_shared=151, prev=214, dropped=63, delta_messages=1`，
        `delta` 就是那条 `<agent:compact comment="DON'T ASK! …">` 指令全文（3579 字符，
    一字未剪）。
  - **provider 侧证据**：压缩请求的 `llm_call E` 现在带用量，字段名与主 turn 的
    `llm_call E`（`loop.emit_llm_call_end`）同名同义——`input_tokens`/`output_tokens`/
    `total_tokens`/`cache_read`（`cached < 0` = provider 未上报则不写，显式 `0` 保留；
    `B` 事件用量未知，一个都不写）。没有这一层时 `deps.llm_collect` 在 `llm.Done`
    那一臂把 `Usage` 丢了，`prefix_shared` 只是我们算的判定、查不到 provider 是否真命中。
    实测（run a1797504188206-64995-1）：153 条 summary 请求
    `input_tokens=80010, cache_read=80000`（99.99% 来自前缀缓存）；两个 turn 请求
    `118144/118289`、`118272/118347`。
    口径澄清：`cold_start` 只表示本进程还没有上一请求指纹，**不等于** provider 没缓存
    （r8 第一次请求 `cache_read=118144`）；`prefix_*` 是我们的判定，`cache_read`
    是 provider 的事实。
- **R8.13c**（第六轮）**全文只在读侧展开**（`tools/perfetto_view.py`）。写侧永不为
  「可能想看全文」付内存和事件预算（这是前几轮 128 MB 贴边 `oom` 的根因）：事件
  里只留指针（`body_sha256`/`json_blob`）+ 形状 + 前缀关系 + `delta`
  （第七轮把剩下的 `messages`/`transcript`/`head` 副本也删了，见 R8.13）。想看全量就
  `trace_decode --perfetto` 之后跑本脚本，把 `json_blob`（或逐字 `json`）里的
  `messages[i]` 摊成 **每条一个 arg**：键 `msg[序号] role`，值是
  `[thinking] …` / `content` / `->name(args)` 按序拼接的可读全文（Anthropic 块数组
  取 `text` 块，非文本块记 `type:name`）。perfetto 里点中该 slice 就能在 args 表
  逐条读，不必回查 blob、不必 grep。切片（`--request N`/`--from-ns`/`--to-ns`）
  是必须的：展开后体积由 blob store 决定而非 4 MiB 环，长 run 会到几十 MB。
  实测（run a1797507696099-3712-1，真实模型）：6 个 `llm_request_json` 展开 1174 个
  arg，`r9.perfetto.json` 130 KB → 2.19 MB；单个请求切片 516 KB；最大单条 arg
  9996 字符（`msg[054] tool`）。
- **R8.14** phase 只允许大写 `B/E/X/I/C`；compaction 第三路即时事件（idle
  skip、compact 错误/ask、manual no-op）用 `I`。
- **R8.16** ai6 业务目录 33 名（含 `actor_spawn`、`tool_loop_guard_triggered` #617），组 `llm/tool/event/log`
  按生产实际 emit 裁剪；**出厂默认集 = 目录去掉 `text_delta`/`thinking_delta`/
  `tool_call_delta`、`llm_response_json`、`tool_execution_start` 与
  `tool_execution_end`**。前四项沿用原版默认值；后两项是 ai6 有意降噪：
  工具执行仍由 `tool_execution` span 和 `tool_start`/`tool_end` 事件记录。
  其余（含 `llm_request_json`、`log:info/warn/error`）默认开；runtime 组
  `sched/gc` 单独登记，**不并入目录**，故 `all/default/on` 不会把 runtime
  打开，只有显式点名才开。被默认集排除的事件仍在目录里，`enable` 可开。
- **R8.17** 事件镜像：`turn_start`/`turn_end`/`tool_execution_start`/
  `tool_execution_end`/`error`/`compaction_start`/`compaction_end` 为 `I` +
  category=event，fields 带自有字段，`turn_end` 镜像先于本 turn 的 `turn E`。
- **R8.18** 工具诊断事件 `tool_call_invalid_args`（tool/tool_call_id/raw_args/
  error）与 `tool_call_unresolved`（raw_name/args/available_tools）为 `I` +
  category=tool；失败 dispatch 仍收 `tool_execution B/E` 与 `tool_end I`。
- **R8.19** LLM 非 200 响应发 `llm_response_json`（kind ∈ api/rate_limit/
  reasoning_required/context_length），`I` + category=llm，fields
  `error_type`/`http_error:true`/逐字 `json`，在 recover 之前发出；该事件
  **不在出厂默认集**（原版 `llm_response_json` 默认关），需要时
  `/set trace-events enable llm_response_json`。
- **R8.20** `llm_call` B 带 `model`/`provider`/`api`，E 带 `input_tokens`/
  `output_tokens`/`total_tokens`/`duration_ms` 及 prefix cache 字段。
- **R8.21**（登记）`llm_call E` 的 `stop_reason`、prompt 计时/速率字段仍未发，
  作为独立字段缺口记录，不在本设计中改。
- **R8.22**（退役）旧「尾部事件要等下一次 flush 才出现在 Perfetto」不再成立：
  sink 入队即可被解码，turn 路径没有 flush 点。
- **R8.23**（重写）无内存事件列表、无 `spans` 表、无 exporter actor；模块状态
  为零，内存占用与 run 长度无关，R8.27 的 owner/exporter 分离动因消失。
- **R8.24 / R8.26 / R8.27**（退役）Perfetto 全量重建、分段 part/state 游标、
  exporter 与封段 checkpoint 均为旧实现的防事故设计，随落盘职责移交 runtime
  与解码器而删除；规则号保留仅用于历史 ORIGIN/向量来源追溯。
- **R8.25**（历史）delta C→I 与 1MB 截断口径已并入 R8.4/R8.13。
- **R8.28** LLM 流错误路径（`consume` 的 `llm.Error` 臂）在终态前发 `llm_call E`，
  fields `duration_ms`/`error`（错误消息逐字）/`error_type`（kind），对齐原版
  `pkg/agent/llm_stream.go` ChunkError 臂的 `llmSpan.AddField`——错误 turn 的
  trace 不再只有 B 无 E 的断头 span，`duration_ms` 口径与 R8.20 相同
  （`now - llm_start`）。

## 6. 错误与边界

- 目录不存在由调用方 `file_mkdir`；sink 一次绑定失败不改业务返回码。
- 不可 JSON 序列化的 field 值转字符串写进 payload，不丢事件。
- 事件到达序 ≠ 因果序（runtime RUN 的 ts 在 run 结束时刻）；decoder 输出
  X span 时回推起点，并把 `spawn/send` 与同一 actor 后续 RUN 连成
  `flow_ids`，读侧最终按 ts 归并，允许局部乱序；不做全局因果序断言。
- **环安全上限是环的一半，不是 sink 的 payload 上限**：tinyactor sink 每 worker
  一个 64 KiB 字节环（`src/trace.c` `TRACE_QUEUE_CAP` = 1<<16，记录头 16 字节），
  而 `enqueue()` 对**跨环边界**的记录还要多预留 `cap - off` 的 pad，于是
  `total > 32768` 的记录只有 `off >= total` 时才装得下，其余按概率整条丢弃。
  故 `types.max_event_bytes` = 32000、`max_payload_bytes()` = 32752（= 32768 − 16），
  字段预算再留 512 字节给事件壳（name/phase/cat/ts/traceId/spanId/parentSpanId）。
  `fields_bytes(d) > max_event_bytes` 时改写 fields：`llm_request_json` 的可解析
  请求体（顶层含 `messages`）走结构化摘要（R8.13，不挂 `truncated`），其余字符串
  剪到 10000 字节 + `truncated:true`；否则逐字保留（22 KiB 级请求体仍逐字进环）。
  护栏向量 `trace/ring-safe-payload` 钉住 32000 / 32752 与「壳 < 512」。
- 超预算请求体的**原文**走环外旁路（`modules/trace/blob.ta`）：`enrich(trace_dir, e)`
  只对 `llm_request_json` 且 `types.over_budget(fields)`（与 `to_payload` 同源的
  判据，避免「事件里没原文、环外也没备份」）的事件，把原文写进
  `<trace_dir>/blobs/req-<sha256 前 16 位>.json`（内容寻址，同一请求体不写第二份；
  tmp → rename，不留半截文件），事件补 `json_blob`（相对 trace_dir 的
  `blobs/req-….json`）；digest 里的 `body_sha256` 仍可回读校验。每次写成功后就地
  `prune`（按 mtime 从最旧删到总量 ≤ `max_blob_bytes` = 64 MiB）。`src/deps.ta` 的
  `trace_emit_prod` 包了这一层；blob 写失败只是不挂 `json_blob`，不改业务返回码、
  不丢事件。
- sink 有界队列满/超大 payload 计 `dropped()`，不回压业务路径。

## 7. 验证

L1（`make test-module M=trace`，22 个向量）：payload 键/相位/字段齐全、
span 句柄 B/E 元数据、parent 容忍、动态 selector、log 桥、截断边界、
环安全上限（`trace/ring-safe-payload`）、超预算请求体的结构化摘要
（`trace/llm-request-digest`）。

L2/L3：

| 层 | 入口 | 断言 |
|---|---|---|
| L2 | `make test-module M=deps` | `prod_emit_step` 的 `ProdEmitOutcome(allowed, emitted)`；默认过滤与显式 disable；环外 blob 旁路（内联向量 `blob/enrich`：只对 `llm_request_json` + 超预算写 `blobs/req-<sha16>.json`、事件补 `json_blob`、内容寻址不写第二份；`blob/prune`：mtime 从最旧删到 cap 内；`deps/ask-request-json`：compaction 的 ask/summary 也带请求体） |
| L3 | `tests/daily_smoke.sh` | `tools/trace_decode` 解码 run 目录 `trace-*.bin`（含 `trace-spans.bin`）：业务 payload 键齐全、`turn B/E` 配平且无孤儿/交叉、`prompt/event_loop/turn/llm_call/tool_execution` 五层 span 齐全、Perfetto `traceEvents` 合法；smoke 显式 `/set trace-events enable sched gc` 后断言 runtime `run` 为整数 `dur` 的 `X` 且有 `flow_ids`；`AI6_SMOKE_EXTRA_TURNS>0` 时强制默认 4 文件环轮转，并断言 ledger 保留全部 turn 与完整层级 |
| L3 | `tools/perfetto_view.py`（手工，见 R8.13c） | 展开后对每个 `llm_request_json` 断言 `msg[...]` 条数 == `message_count`、原摘要字段一个不少；`--request N` 只展开第 N 个请求 |
| L3 | `tests/sudo_env_smoke.sh` | 独立 HOME 的 `trace-*.bin` 存在且非空，secret 不进禁入信道 |
| L3 | `tests/e2e/run_cases.py` | 解码前后快照按新行隔离；按 payload `ts` + `llm_request_json` 哨兵对账 traceId，断言 `turn E`/cancel 数 |

旧向量 ID 保留作输入语料，断言已改为解码产物语义；`trace/flush-order`、
`trace/segment-rotation`、`trace/segment-restart` 的字节契约不再适用，
由 `tools/trace_decode` 的格式版本检查接管（格式变了解码器拒读）。

### 规则 → 向量覆盖

| 规则 | 向量 / 断言 |
|---|---|
| R8.1 / R8.2 / R8.3 / R8.4 / R8.5 / R8.6 / R8.7 / R8.8 / R8.9 | `trace/*` payload 断言 + `daily_smoke.sh#check-trace` |
| R8.10 / R8.17 / R8.18 / R8.19 / R8.20 / R8.21 | `trace/events-toggle`, `trace/cancel-turn-pair`, `trace/write-fail`, `tests/deps_test.ta#W11T3B` |
| R8.11 / R8.12 / R8.13 / R8.14 / R8.16 | `trace/events-toggle`, `deps/trace-events-settings`, `trace/log-bridge`, `trace/oversize-field`, `trace/field-verbatim`, `trace/llm-request-digest` |
| R8.23 / R8.24 / R8.26 / R8.27 | 退役；历史来源仍登记在 `tests/ORIGIN.md` |
| R8.28 | `agent/llm-response-json`（错误路径补 `llm_call E` span） |

## 8. 锚点

- tinyactor `lib/trace.ta` / `src/trace.c`：`set_sink`/`enable`/`set`/`emit`/`span`/`flush`
  external fn、单写者文件环、append-only span ledger、runtime 事件编码。
- tinyactor `tools/trace_decode.c`：jsonl / Perfetto 解码与排序，格式自描述头。
- 原版 `pkg/traceevent/*`、`pkg/agent/*`：事件名、相位与字段语义的对照来源；
  落盘形态不再对齐。
- 设计：[design/observability.md](../design/observability.md)、tinyactor
  `docs/trace-design.md`。

## 9. 模块 done 判据

22 个 L1 trace 向量 + 8 个 deps 向量 PASS；`daily_smoke.sh` /
`sudo_env_smoke.sh` PASS；`modules/trace` 不含 actor、文件句柄或 `spans` 表；
生产 turn 路径不调 `flush()`；run 目录的 trace 产物只有 `trace-*.bin`（环文件 +
`trace-spans.bin`，无 `trace.jsonl`/`trace.perfetto.json`/`state`），另有
`blobs/`（仅当出现过超预算请求体时）。