# 可观测性：ai6 使用统一 trace 事件流（设计）

tinyactor 提供进程级 trace 事件流设施（文件环 + 不轮转的 span ledger +
动态开关 + 解码器，见 tinyactor `docs/trace-design.md` / `src/trace.c`）。本设计定义 ai6
作为应用**怎么用它**：业务事件进同一流、`/set trace-events` 双层分发、
模块形态收缩、测试断言改走解码器。本设计已落地，当前实现契约见
`modules/08-trace.md`。

## 1. 总原则

- **一个进程一条事件流**：runtime 事件（sched/gc）与业务事件（llm/tool/
  event/log）共用同一 sink、同一文件环、同一解码器。不存在融合工具——
  早先设计稿（未落地）中的 `trace.fuse`、pid join、tid 分段全部作废
  （同一流天然有序、天然对齐）。
- **ai6 自己的 trace 管线删除**：jsonl 写入器、perfetto 分段重建
  （R8.24/8.26）、exporter actor（R8.27）——落盘与转换全部归 runtime
  与 `tools/trace_decode`。现 `modules/trace` 993 行预计缩到 <200 行。
- 热路径红线不变：runtime 六类事件零分配；业务事件（每 turn 几十条）在
  调用方现场序列化 JSON 一次，成本可忽略。

## 2. 模块形态：无状态纯函数库

`modules/trace` 的 actor（owner + exporter 双 actor、`spans` dict）删除：

- `span_begin`（生成 id）/ `span_end` / `emit`（序列化 `{name, phase, cat,
  fields}` 为 JSON → B/E 走 `trace.span`，其余走 `trace.emit`，进 sink
  队列）——纯函数。
  span 句柄自带元数据：`span_begin` 返回 `{id, name, cat, parent}`，
  `span_end(句柄, fields)` 无需查表——这是删 `spans` dict 后 E 事件仍有
  name/parentSpanId/category 的前提（调用方 API 相应变化：入参从裸
  spanId 变为句柄）。
- `spans` dict 的 parent 校验取消：血缘由 payload 的 `parentSpanId` 承载；
  解码器在 JSONL 保留全部原始事件，在 Perfetto 模式丢弃未配对 B/E。
  B/E 另写 `trace-spans.bin`（append-only），环环绕后仍能恢复完整层级。
- 附带收益：R8.27 修复引入的 owner/exporter 分离从结构上消失（其动因——
  flush 导出阻塞 sink 的事故——因落盘移交写者线程、perfetto 导出离线
  到解码器而不复存在）。
- 业务侧注入边界不变：`deps_trace_emit(deps)` 仍是业务模块的唯一出口
  （agent 不决定落盘格式）。

## 3. `/set trace-events` 双层分发

selector 语法一套：组名、裸事件名与 `log:*` 动态名（与 tinyactor #613
同语法，无事件级微调），现 `config.ta apply` 的解析原样保留，出口分两层：

| selector | 门的位置 | 通路 |
|---|---|---|
| `sched` / `gc`（runtime 组） | C sink | external fn `trace.enable/disable` |
| `llm/tool/event/log`（业务组） | TA 侧 emit 封装（序列化前过滤） | 业务 enabled 集（C 层对业务 payload 无知，门只能在调用侧） |

The business defaults are owned by [trace rule R8.16](../modules/08-trace.md). Runtime scheduler and GC events are off by default and require explicit enablement.

实现注意：runtime 组走**独立目录**供 expand 单名展开与路由（`sched`/`gc`），
**不并入 `known_events()`**——否则 `all`/`default` 会把 runtime 组打开，
违背出厂关；`on`/`default`/`all` 维持现有业务语义，只有显式点名才开。
`off`/`none` 与裸 selector replace 同样作用于两层（显式关掉已开的
runtime 组）；`events:` 回显与 settings 持久化含 runtime 组状态。

## 4. `trace.flush()`

写者线程有有界延迟，测试确定性需要 external fn `trace.flush()`：阻塞到
队列排空 + fsync。只在测试断言前、ctl shutdown 和 `ai acp` stdio EOF 退出时调用；业务 turn 路径
不再 flush（jsonl→perfetto 的 flush 重建链——R8.5/R8.24 全量重建与
R8.26 分段重建——连同其写放大问题一起消失）。

## 5. 断言与产物契约

- run 目录产物：`trace-000000.bin … trace-NNNNNN.bin`（二进制文件环，
  默认 4 × 1 MiB）与 `trace-spans.bin`（B/E span ledger，不轮转）；非 serve
  装配落 `~/.ai/traces/`，取代 `trace.jsonl + trace.perfetto.json + state`
  三件套。
- 断言流程：`tools/trace_decode [--perfetto] <trace-*.bin>` → jsonl/perfetto
  → 在解码产物上跑现有断言（B/E 配对、字段齐全、`turn E`/`_turn_end`
  收尾等价 `agent_end`、perfetto 包装合法）。jsonl 行含
  `ts_ns`（sink 相对时间）、`file`（文件序号）、`kind`
  （runtime 名或 `business`）、`payload`（业务原对象）；business 事件
  的 `name/phase/cat` 由 payload 提供。跨 runtime/业务不做全局 ts 顺序
  断言（§6 的乱序容忍，读侧按 ts 归并）。
- 逐字节测试向量改为「emit 序列 → 解码产物」钉死；格式版本字节变了解码
  器拒读，不静默。
- `actor_spawn {pid, role}` 登记事件在各模块 spawn 处发出（spawn 返回值
  即 pid），供人工在解码产物中把 runtime pid 对应到业务角色；runtime 零
  业务感知。

### Serve and ACP stderr

[`bin/ai`](../../bin/ai) captures `serve` and `acp` stderr without changing stdout or hiding diagnostics from the launcher’s stderr. While the VM is running, look for `~/.ai/runs/.ai-stderr-<pid>.log` using the PID in `run.json`. After the VM exits, the wrapper moves the file to the matching run’s `stderr.log` if it can identify the owner; an unmatched nonempty log stays at the live path. The wrapper bounds the drain so a descendant holding stderr cannot keep it alive indefinitely. Keep the capture FIFO in the system temporary directory, not under `HOME`, where a file scanner could block opening it.

## 6. 已知取舍

- runtime 组默认关：事故后复盘时，enable 之前的 runtime 行为无留底
  （需要时带开关重放 run）。
- 事件到达序 ≠ 因果序（RUN 的 ts 记在 run 结束时刻）；decoder 输出 X span
  时回推起点，并把 `spawn/send` 与同一 actor 后续 RUN 连成 `flow_ids`，
  读侧最终按 ts 归并，诊断允许局部乱序。
- 事件体积天花板是 trace 环的一半（每 worker 64 KiB，跨环记录还要预留
  `cap - off` pad），不是 sink 的 payload 上限：`types.ta` 把事件预算压到
  32000 字节（`max_payload_bytes()` = 32752），超预算的可解析请求体换成结构化
  摘要（不挂 `truncated`），原文落到环外 `<trace_dir>/blobs/`（内容寻址，总量
  64 MiB 上限按 mtime 裁）；关停报告 `dropped()`。

## 7. 迁移（已落地）

1. tinyactor #614 落地 `lib/trace.ta` external fn + `tools/trace_decode`。
2. ai6：`modules/trace/{types,sink,config}.ta` 无状态化，删除
   `actor.ta`/`perfetto.ta`；`src/deps.ta` 启动时一次 `set_sink(run_dir)`，
   `/set trace-events` 同步业务过滤与 runtime 组。
3. L1 向量断言改为 payload 语义；`daily_smoke.sh`/`sudo_env_smoke.sh`/
   `e2e/run_cases.py` 改走解码器；`08-trace.md` 按本设计重写，
   R8.24/8.26/8.27 标记退役（规则号仅作历史追溯）。