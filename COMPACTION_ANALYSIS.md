# ai6 Compaction 综合分析（latest origin/main @ `d7b44dc`）

工作区：`.worktrees/compaction-pr`（分支 `fix/compaction-consolidated`，基于 `origin/main` `d7b44dc`）。
本文先诊断、后记录修复；历史证据来自 `~/.ai/runs/*`、已解码 trace（`/tmp/comp-*.txt`、`/tmp/ai6-followup-trace.jsonl`）以及子 agent `0c3903` 的 `/tmp/ai6-crash-followup-result.md`，均为事故复盘时的本地快照，仅供溯源。

---

## 0. 先说结论

1. **compaction 不是"完全坏"**：session 90052 上有一次完整成功（摘要调用 → 切分 → WAL entry → 3 个快照文件）；算法与落盘链路可用。
2. **线上失败分三类，不能混为一谈**：
   - API 400 `messages[4].role invalid`：摘要请求把内部控制符编码后的 role（如 `toolResult:call_x`）原样上送。崩溃分支在 `d0ac7b3` 修过；**main 已由 #510 `465f477` 独立补回同类修复**，因此本 PR 不再重复这段改动。
   - `transport: socket read failed (errno 100)`：上游读失败，与压缩算法无关。**更正**：复核 `git diff 1e1b98c..origin/main -- 6/modules/llm/client.ta`，main 同时含 head-phase 与 body-phase zero-delta 整流重试，崩溃分支只到 head-phase；原"各一半"口径不成立。
   - 崩溃 run **零次触发**：不是失败，是阈值没到（1M 窗口下 soft 80k / hard 200k；trace 中零个 Ask/Summary LLM 调用，`decide` 一直返回 `None`）。
3. **OOM 链条里 compaction 是前置条件而非直接原因**：没有 compaction 锚点 → WAL 2.56MB / 2029 条消息 → `scan_tail` 窗口翻倍后回退全量加载 → `hydrate.decode_history` 的 `list.append` 造成 O(n²) churn → 长 turn 中第二次并发加载越界 64MiB arena → watchdog `crash:oom`。
4. **最新 main 与崩溃分支已分叉**：merge-base `b93ed3e`（12-12）。两边互缺关键修复，直接拿 main 的结论去解释崩溃 run，或反过来，都会出错。

---

## 1. 最新代码里的触发链

| 环节 | 代码位置（本 worktree） | 说明 |
|---|---|---|
| 每次 LLM 请求前决策 | `6/modules/agent/loop.ta:1649` `await_llm` | `deps_decide(tokens, sinceCheck, budget)` → `None / Ask / Force` |
| 阈值决策 | `6/modules/context/budget.ta:208` `decide` | `tokens >= hard → Force`；`tokens < soft → None`；否则按 tier interval 与 `toolCallsSinceCheck` → `Ask` |
| 默认阈值 | `6/modules/context/budget.ta:167` `default_budget` | `window >= 800000` → `soft=80000, hard=200000`；否则按窗口 25%/75%；兜底 50k/150k |
| token 估算 | `6/modules/context/budget.ta:160` / `6/src/deps.ta:3626` | `estimate_tokens = (system字符 + tools*4 + 消息字符) / 4`，**不是 JSON body 字节 / 4** |
| Ask 路径 | `6/src/deps.ta:2293` `ask_bool` → `ask_answer`（2188） | 真发一次 canary LLM 请求，按回答决定是否压缩；生产 wiring 在 `recompute_deps` 里替换掉初始的 `fn(){false}` 占位 |
| Force 路径 | `6/modules/agent/loop.ta:1592` `compact_history` | 转换 `llm.Message → ctx.Message` 后调用注入的 `ctx_compact` |
| 空闲压缩 | `6/modules/context/compact.ta:792` `idle_compact`；`6/src/deps.ta:3675` | 失败保留旧上下文，End 事件带 error |
| 手工 `/compact` | `6/src/deps.ta:1523` `cmd_compact_manual` | busy 时 queue flag，下一工具步边界消费；非 busy 直接跑同一套 summary |

**关键含义**：生产环境压缩由"内存中的估算 token 压力"驱动，**不是**由 WAL 大小或消息条数驱动。会话 WAL 可以无限增长而不触发压缩，只要 token 估算没到阈值。

---

## 2. 摘要请求构造与失败语义

### 2.1 请求构造链

```
compact.summary_request            (6/modules/context/compact.ta:639)
  → truncate_summary_input          (A1 修复：toolResultChars 传真实值)
  → summary_request_for             (compact.ta:154)
  → messages.build_request_messages (6/modules/context/messages.ta:142)
  → deps.llm_request_for_summary    (6/src/deps.ta:2163)
  → deps.ctx_message_to_llm         (6/src/deps.ta:2137)
  → llm_text_once_traced(summary)   (6/src/deps.ta:2058)
```

`try_summary`（`compact.ta:654`）最多 3 次尝试，`summary_plan = SummaryPlan(3, 2000, 4000)`；退避只记事件，不真的 sleep；`is_retryable`（`compact.ta:623`）把底层错误截到第一个冒号后交给 `providers.is_retryable`，`transport` 判 true。

### 2.2 成功 / 失败语义

- 失败：`compact.ta:843 failure()` 发 `Error("compact-llm-failed:<kind>")`，**不替换上下文、不写 WAL**。`loop.ta:1592` 仍闭合 B/E span；若失败后 token 仍 ≥ hard，明确终止 turn（`context still over hard limit after failed compaction`），否则继续。这一条防止了"压缩失败还无限循环"。
- 成功：`compact.ta:742/778/813` 追加 `CompactEntry(summary, snapshot-<before>, before, after)`；agent 层 `loop.ta:1558 append_compact_wal` 再写一条 WAL `op=compaction`（带 `archived`、`tokensBefore/After`）；`session/format.ta:587 compaction_state`、`session/actor.ta:1308 append_compaction` 负责读取与落盘。
- trace 观察面：`production_trace_event`（`deps.ta:1378`）把 `CompactionStart/End` 映射为 `compaction B/E`，`compact-llm-failed:<kind>` 映射为 `compaction I` 的 error 字段。

### 2.3 role 编码 bug（最新 main 仍有）

`agent/loop.ta:1347` 的 `llm_to_ctx_message` 把 tool call id 编码进 role：
`"toolResult:<id>"` / `"assistant:<ids>"`。压缩内部用 `tool_call_id` / `tool_result_id` 解析，但**发上游前必须还原成裸 role**。

- 崩溃分支 `1e1b98c`：`ctx_message_to_llm` = `llm.Message(ctx_messages.bare_role(role), content, ctx_messages.encoded_result_id(role), ...)`（提交 `d0ac7b3`，12-13 19:52）。
- 最新 main `4c0644b`：`ctx_message_to_llm` = `llm.Message(role, content, "", nil, "")`（代码位置 `6/src/deps.ta:2137`），`messages.ta` 里 `bare_role` / `encoded_result_id` 也不存在了。

因此 12-10 创建者 run 的 `messages[4].role invalid` 在崩溃时已被修复；而**最新 main 上这个 bug 会重现**（main 与崩溃分支 merge-base `b93ed3e`，`d0ac7b3` 不在 main）。手工 `/compact` 与 auto/idle 共用 `summary_answer`，同样受影响。

---

## 3. 线上证据汇总

| run / session | compaction 事件 | WAL / 快照 | 失败原因 | 说明 |
|---|---|---|---|---|
| `a1797074491309-66686-1`（session 66686 创建者，12-10） | 82 个事件：B=21 / I=40 / E=21；21 次自动结束全部失败 | 0 条 WAL compaction，0 快照 | `compact-llm-failed:api ... param=messages[4].role` | role 编码 bug；手工 `/compact` 也失败 |
| `a1797163759162-33132-1`（同 session） | 126 个事件：B=23 / I=81 / E=22 | 0 条 WAL compaction，0 快照 | 22 次 `compact-llm-failed:transport: socket read failed (errno 100)`，每次两次 `summary-retry`；idle 路径同样失败 | 上游读失败；此时 role bug 已修 |
| `a1797172837687-40902-1`（崩溃 run） | **0**；解码 10323 行无 `compaction*`，无 `source=ask/summary` 的 `llm_call`，57 条 `llm_request_json` 全是主 turn（222–352KB） | 0 条 WAL compaction，0 快照 | 无 | 阈值未达到，根本没有触发 |
| `a1797165800406-5932-1`（adme / session 90052） | 1 次 B→E 成功，31.7 秒 | 1 条 WAL compaction，3 个 ~1.5MB 快照 + 归档 | 无 | 证明整条链路可用 |
| `a1797162935861-51365-1` 等短 run | 0 | 小 WAL | 无 | 消息量小，符合预期 |

session 66686 的 WAL 是 2029 条消息 / 2.56MB，4 条 "bad" 行是工具结果里的原始字节，不是 compaction 损坏。

---

## 4. 为什么崩溃 run 一次都没触发

1. 该 run 用 `deepseek-v4.1-flash`；`~/.ai/models.json` 中 `contextWindow=1000000` ≥ `LARGE_WINDOW(800000)`。
2. `default_budget` 因此取 **soft=80k / hard=200k**，`estimate_tokens` 按字符数 /4 估算。
3. `estimate_tokens` 数的是可见消息/system/tools 的字符数，不是 JSON body 字节；trace 中请求体 222–352KB（含 system、tools schema、JSON 转义）换算出的估算 token 落在 soft=80k 附近或以下，远低于 hard=200k。实测 trace 里**没有任何 Ask/Summary 的 `llm_call`**（无 `source=ask|summary`），说明 `decide` 实际一直返回 `None`，`await_llm` 直接发主请求。
4. 同一份解码 trace 里 `compaction*` 事件为 0，与上一条一致。
5. 对比：33132 run 的 idle 事件里出现过 `tokensBefore=123604`，越过 soft，Ask 路径才启动；所以同一 session 在更长上下文里会触发，只是那次摘要请求被 errno 100 打断。

**所以用户视角的"不合预期"是设计层面的**：2MB / 2029 条的会话历史应该有压缩锚点，但当前实现只在上下文 token 压力达标时才压缩，1M 窗口下这个门槛非常高。

---

## 5. 与 OOM 的因果关系（更新后的口径）

- 子 agent `0c3903` 的隔离复现否定了"单次全量 hydrate 必然爆 64MiB"：2033 条消息在 64MiB / 32MiB arena 下都能跑完 `format.replay + hydrate.decode_history`，只有 16MiB / 8MiB 才 OOM。
- 直接触发是 23:03:42 在 turn 174 仍 in-flight 时的**第二次** lazy 全量扫盘/水合，6.3 秒后 watchdog 记录 `crash:oom`。
- 入口推断：`handle_new`（`6/modules/acp/server.ta:161`）没有 `handle_load`（174）那样的 busy 守卫，并发 `session/new` 可重入 `deps.set_session_id → switch_session → scan_tail`。协议帧未进 trace，入口是推断而非直接观测。
- `session/actor.ta:25 TAIL_WINDOW=262144`，窗口 256K→512K→1M→2M 翻倍仍无锚点后回退全量加载；`agent/hydrate.ta:291` 用 `list.append(hs, cons(h,nil))`，`vendor/tinyactor/lib/list.ta` 复制左表 → O(n²)。
- watchdog `core_on_crash` 在崩溃分支只 cancel wrapper，不 cancel per-sid agent，agent 继续跑了约 34 分钟。main 上的 `d6ba059`（`/abort` 取消 live turn）尚未覆盖这个崩溃路径。
- 上述三条入口/放大链已在本次工作区逐项修复（busy 守卫、WAL 锚点、crash reap、`decode_history` 线性化）；详见第 7 节。

---

## 6. 分支分叉矩阵（解释"最新代码"与崩溃字节码的差异）

| 提交 | 内容 | 最新 main `d7b44dc` | 崩溃 HEAD `1e1b98c` |
|---|---|---|---|
| `07cb668`（12-11） | acp-server arena OOM + compaction 摘要无界 + watchdog 止损 | ✅ | ✅ |
| `3abaa86`（12-12） | trace 业务/运行时事件统一 | ✅ | ✅ |
| `b93ed3e`（12-12） | 两边 merge-base | ✅ | ✅ |
| `d0ac7b3`（12-13）/ `465f477`（#510） | **`bare_role` role 修复** | ✅（#510 独立补回） | ✅（d0ac7b3） |
| `9a5df51` / `e2e25b8` / `1e1b98c`（崩溃分支） | head-phase transport retry、向量、watch exit（main 也有 head-phase 重试） | ✅ | ✅ |
| `68d38a6` / `d6ba059` / `4c0644b`（main） | body-phase zero-delta retry、live turn abort、uptime clock | ✅ | ❌ |

结论：**role 修复已由 #510 进入 main；崩溃分支仍不含 main 的 body-phase retry / live turn abort / uptime clock**；head-phase retry 两边都有（原矩阵写反，已更正）。提交祖先关系不能代表语义等价（#510 与 d0ac7b3 是独立提交），分析时要明确以哪条线为准。

---

## 7. 修复状态（原优先级 → 已实现并回归）

1. **P0 ✅ role 裸化（上游已合入）**：#510 `465f477` 已在 `modules/context/messages.ta` 与 `src/deps.ta#ctx_message_to_llm` 完成，本 PR 基于 `d7b44dc` 重建后剔除了重复改动，只保留该向量作回归基线。
2. **P1 ✅ WAL 压力触发**：`WAL_COMPACT_BYTES = 524288`；`session_actor.wal_size` 走 owner 的 `fs_size`；`wal_pressure_pending` 要求 WAL ≥ 512KiB 且 `compaction_count == 0`，在 `wal_append` 的非 compaction 分支复用 `manual_compact_flag`，下一工具步边界由 `ctx_decide` 做一次 Force。该请求由一次性 latch 消费：摘要失败后不写 compaction 行，也不会在每次 append 时重新置位成 #472 式重试循环。`wal_size` 改为选择性接收，避免吞掉 `InnerCancel`。`deps`/`session: PASS`。
3. **P1 ✅ hydrate 线性化**：`decode_history` fold 改 `cons(h, hs)` + 末尾一次 `list.reverse`；20k 顺序断言通过，耗时 10.5s → 0.7s（同一 fake 语料）。
4. **P2 ✅ ACP 并发与崩溃止损**：`handle_new` 忙时拒绝 `session/new`（请求 -32600、notification 静默、不建 session）；`core_on_crash` 通过 `acp_agent_reap_no_wait` 停掉 registry 全部 per-sid agent，不等回执以免 registry 已死时卡住 watchdog。`acp_server`/`acp_wiring: PASS`。
5. **P2 未做（无需回灌 main）**：transport retry 合并——复核后 main 已覆盖 head+body 两阶段，崩溃分支只有 head-phase；后续工作应统一部署分支，而不是反向合并旧分支。
6. **可观测性未做**：已有 `compact-llm-failed:<kind>` 与 `summary-retry` 事件；建议把 `tokensBefore/After` 在失败路径也记为估算值（现在是 0），便于判断"未触发 vs 失败"；改 `Error` 类型会破坏已钉住的 trace 语义，本轮不动。

---

## 8. 复核命令

```bash
# 分支差异（role 修复语义已对称，不用 commit 祖先判断）
git log --oneline origin/main -- 6/src/deps.ta | head -10
git show 465f477 -- 6/modules/context/messages.ta 6/src/deps.ta

# 触发阈值
sed -n '160,176p;208,222p' 6/modules/context/budget.ta
grep -n 'let ask_bool' -A14 6/src/deps.ta

# 线上证据
grep -c 'compaction' /tmp/comp-batch.txt
head -8 /tmp/comp-creator.txt
head -8 /tmp/comp-detail.txt

# 本轮修复回归（lock 已 pin 到 tinyactor 0d87dfb）
make -C 6 test
make fmt && go build ./... && make test
```