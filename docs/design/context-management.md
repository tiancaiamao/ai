# context-management —— 上下文管理与压缩（设计契约）

This contract describes compaction and retained context. See [context module rules](../modules/05-context.md) for implementation tests and [historical porting notes](../README.md#history) for the Go comparison.

---

## 1. 不变量（违反即为 bug）

| # | 不变量 | 原版锚点 |
|---|---|---|
| I1 | **阈值检查发生在每次 LLM 调用前**：内层循环每次迭代先 `ShouldCompact` 再流式 LLM；工具回合不结束 turn，但每回合都会重新检查。不是「每个外层 turn 检查一次」。 | `pkg/agent/loop.go:203-221` |
| I2 | **系统决定何时问、LLM 决定压不压**：软阈值以下不问、硬阈值以上不问 LLM 直接压；中间按 tier interval 问；问失败按压缩兜底。 | `pkg/compact/compact.go:652-729` |
| I3 | **ask-LLM 与摘要请求复用正常 turn 的 system / tools / thinking / prefix / sessionID**，只有尾部指令是新内容；能力过滤（无视觉模型去图片）两路同序执行。 | `pkg/compact/compact.go:743-788`、`pkg/agent/llm_stream.go:42-83` |
| I4 | **canary 只在压缩成功后追加到历史尾部**，ask 只读不写；期望值从消息读回，不保存内存副本。canary 失败覆盖 yes/no 为强制压缩。 | `pkg/compact/canary.go:25-42,45-64`、`pkg/compact/compact.go:834-851,930-949` |
| I5 | **摘要使用官方 64 行模板**，最多 3 次调用（重试退避 2s/4s），空文本回退 thinking；失败时 `AgentContext` 不变，不阻塞 turn。 | `pkg/prompt/compact_summarize.md:1-64`、`pkg/compact/compact_summary.go:36-139`、`pkg/app/rpc_message_handlers.go:32-36` |
| I6 | **切分按 token**：`KeepRecentTokens=20000` 是默认预算，实际预算受窗口与上限钳制；估算全放得下但消息数过多时强制保留最近 30%。 | `pkg/compact/compact.go:102-113,270-297,426-463` |
| I7 | **压缩不丢历史**：旧消息写 `compactions/archived_NNNNN.jsonl` 分页（原版 CLI 不读归档页，检索由 ai6 `history` CLI 提供，见 `session-and-resume.md` §6），summary 前置 `ai history` 指引；快照 + append-only entry 的落盘语义见 `session-and-resume.md` S6/S7。 | `pkg/compact/compact.go:483-494,560-635`、`pkg/session/session.go:204-241` |
| I8 | **压缩后的可见消息是 `[summary, ...recent, compaction_hint]`**：summary 为 user 消息（`metadata.kind=compactionSummary`），hint 为 agent-visible / user-hidden 的 user 消息。 | `pkg/compact/compact.go:495-521`、`pkg/context/message.go:145-154` |
| I9 | **tool_call/tool_result 完整性**：切分跨界时软删除孤儿 result（`agentVisible=false`），剔除 assistant 中对应 call，空壳 assistant 隐藏；最近 1 条可见 result 受 grace 保护。 | `pkg/compact/compact_tools.go:99-210`、`pkg/compact/compact.go:31-34,478-481` |
| I10 | **可见 tool result 超过 `ToolCallCutoff=10` 时隐藏最旧的**，保留 user 可见；该软删除发生在压缩重建时。 | `pkg/compact/compact.go:108,499`、`pkg/compact/compact_tools.go:26-96` |
| I11 | **超长工具输出在 toolResult 生成时就地截断并落 `toolout/`**，marker 给绝对路径与 `read` 用法；同一 call 多块加 `-N`；>16MB 不落盘。 | `pkg/agent/tool_output.go:17-31,54-99,140-180` |
| I12 | **`/compact` 三态**、**idle 在 provider TTL 前 5s 触发且 TTL 未知则禁用**；失败不重试并保留旧上下文。 | `pkg/app/rpc_message_handlers.go:17-30`、`pkg/compact/idle.go:11,22-46` |
| I13 | **前缀缓存友好是硬指标**：相邻请求只允许「纯尾部追加」或「缩为前缀」；system/tools/model 变化即整段 miss；历史中间变化记 `messages_diverged` 与 `diverge_index`。 | `pkg/agent/llm_prefix_cache.go:13-25,100-134` |
| I14 | **压缩后显式 reset 指纹并立即重种 canary**：reset 记为已知 `compaction:<trigger>`，不伪装成 divergence。 | `pkg/agent/loop_state.go:152-170` |
| I15 | **`AgentState` 只在内存**：没有 `checkpoint_manager.go`，也没有按 `llmDecideAnswer` 缓存答案；幂等靠 `lastAskCount` 间隔控制。 | `pkg/compact/compact.go:147-155,680-684,717-719`；`pkg/agent/checkpoint_manager.go` 不存在 |

## 2. 触发点与阈值模型

### 2.1 检查位置与顺序

1. **每次内层 LLM 调用前**：`ShouldCompact` → 通过则 `Compact()` → 再 `BeforeModel` hooks → 再 `streamAssistantResponse`。工具回合循环回到顶部时重新执行，不是外层 turn 只做一次（`pkg/agent/loop.go:203-221`）。
2. **context-limit 恢复**：LLM 报 context-length 错误时强制 `Compact()`（跳过 `ShouldCompact`），**每 session 最多一次**（`maxCompactionRecoveries = 1`）（`pkg/agent/loop.go:223-227`、`pkg/agent/loop_state.go:13`）。
3. **`/compact`**：运行中置位，在工具步边界消费；最终回复时也在 `agent_end` 前执行（`pkg/agent/loop.go:279-284`）。空闲时走 §7 的同步路径。
4. **idle**：turn 结束后按 provider TTL 调度，见 §7（`pkg/app/idle_compact.go:28-43`）。
5. **任何路径压缩失败都不改变 `AgentContext`**：`Compact()` 只在摘要成功后才替换消息；下一次请求仍发送压缩前的上下文（`pkg/compact/compact.go:470-474,504-505`、`pkg/app/rpc_message_handlers.go:32-36`）。ask 失败本身不是 turn 失败：它等价于「同意压缩」，压缩照常进行（`pkg/compact/compact.go:694-698`）。

| 触发源 | 是否先问 LLM | 每次/每 session 上限 | trace `source` |
|---|---|---|---|
| `pre_llm_threshold` | 是（除硬阈值） | 每次 LLM 调用前 | `pre_llm_threshold` |
| `context_limit_recovery` | 否 | 每 session 1 次 | `context_limit_recovery` |
| `manual_command`（`/compact`） | 否 | 每次请求 1 次 | `manual_command` |
| `idle` | 否（执行时已是 soft 以上） | 每个 idle 周期至多 1 次，失败不重试 | `idle` |

（来源：`pkg/agent/loop.go:209-224,279-284`、`pkg/agent/loop_state.go:92-119`、`pkg/app/idle_compact.go:118-125`。）

### 2.2 阈值与预算

| 项 | 契约值 | 原版锚点 |
|---|---|---|
| 默认 `KeepRecentTokens` | `20000`；有效预算还受 `EffectiveTokenLimit/2` 与动态阈值 ×0.3 钳制 | `pkg/compact/compact.go:106,270-297,350-369` |
| 默认 `ReserveTokens` | `16384`（为回答预留）；`EffectiveTokenLimit = contextWindow - reserve`，无窗口时用 `MaxTokens`，来源 `context_window`/`max_tokens`/`none` 暴露给状态查询 | `pkg/compact/compact.go:107,342-348,371-387`、`pkg/compact/compaction_state.go:4-30` |
| `ForceCompactFactor = 0.3`（Q6 命名） | 原版**无此配置字段**，是两个 0.3 系数：保留预算不超过动态阈值 30%；估算全放得下但消息数 >50 时强制保留 `max(10, 30%)` 最近消息 | `pkg/compact/compact.go:277-283,442-456` |
| LLMDecide 三档 | 窗口 ≥800K → soft/hard/tier = 80K/200K/100K/120K；已知窗口 → 25%/75%/35%/50%；未知 → 50K/150K/70K/100K；interval 恒为 15/10/7 | `pkg/compact/compact.go:59-100` |
| 覆盖关系 | 默认按窗口自动选，但非零 `LLMDecideConfig` 字段会逐项覆盖默认值（原版文档的「不可配置」过强） | `pkg/compact/compact.go:187-214` |
| 动态压缩阈值 | 有窗口时 `0.75 × (contextWindow - system - tools - reserve)`，最小 4000；无窗口回退 `MaxTokens=8000` | `pkg/compact/compact.go:232-268,102-113` |
| `EstimateTokens` | `floor((len(system) + tools_json_chars×4 + Σ 可见消息 chars)/4)`；不含 usage 回灌；图片按 4800 chars（≈1200 token）；不可见消息计 0 | `pkg/context/token_estimation.go:9-19,65-99` |

**决策顺序**（`pkg/compact/compact.go:652-729`）：

```
tokens = EstimateTokens()
  tokens >= HardLimit                    → 压缩（reason=hard_limit，无 ask）
  tokens <  SoftThreshold                → 跳过（无 trace check）
  否则选 tier（low/medium/high）→ interval（15/10/7）
  currentCount - lastAskCount < interval → 跳过（不重复问）
  否则 → askLLM：
      error                              → decision=true（reason=ask_fallback）
      canary 失败                        → decision=true（reason=canary_forced）
      yes                                → decision=true（reason=ask_yes）
      no                                 → decision=false（reason=ask_no）
  lastAskCount = currentCount
```

每次询问都记录 `lastAskCount`，**没有**答案缓存；因此同一 interval 内多次调用 `ShouldCompact` 不会重复问 LLM（`pkg/compact/compact.go:147-155,680-684,717-719`）。trace 事件 `compact_llm_decide_check` 带 `decision/reason/tokens/tier/interval`（`pkg/compact/compact.go:721-727`）。

## 3. askLLM 与 canary

### 3.1 ask 的请求形状

```
[systemPrompt]                 ← 与正常 turn 同一份（含非 reasoning 模型的 thinking 指令）
[contextPrefix as user]        ← skills + AGENTS.md，冻结后的单条 user 消息
[...RecentMessages...]         ← 与正常 turn 同源，能力过滤同序
[trailing ask instruction]     ← 唯一新增部分
```

| 字段 | 契约 | 原版锚点 |
|---|---|---|
| `SystemPrompt` | 直接取 `agentCtx.SystemPrompt`，不另建一份 | `pkg/compact/compact.go:853-862`、`pkg/agent/llm_stream.go:52-63` |
| `Messages[0]` | 非空 prefix 时作为一条 `role=user` 消息前插；之后是转换后的历史消息 | `pkg/compact/compact.go:763-779` |
| `Tools` / `ThinkingLevel` / `SessionID` | 与正常 turn 一致，否则落进不同 cache partition | `pkg/compact/compact.go:781-787,336-340` |
| 尾部文本 | 官方 `compact_check.md`，唯一占位符为 `X% (n / hardLimit tokens)` | `pkg/prompt/compact_check.md:1-13`、`pkg/compact/compact.go:823-829` |

- 尾部指令要求首行只答 `confirm`/`reject`，拒绝时可带第二行理由，不得用工具、不得用其他语言；并提示历史仍可由 `ai history` 查询（`pkg/prompt/compact_check.md:3-11`）。
- **超时**：整体 10 分钟；首响应块间隔 2 分钟；二者镜像 agent loop 的 LLM 超时常量（`pkg/compact/compact.go:790-798,864-867`）。
- **完成校验**：必须收到 `Done` 事件；未收到（超时/断流/取消）返回 error 走压缩兜底，不能当作 `reject`（`pkg/compact/compact.go:869-906`）。文本为空但 thinking 非空时用 thinking 判定；仍为空报错并兜底（`pkg/compact/compact.go:908-919`）。
- **解析**：无 canary 时首行含 `confirm` 才压缩；有 canary 时首行是 canary 值（去掉常见引号/反引号）、第二行才判 confirm/reject（`pkg/compact/compact.go:921-957`）。

### 3.2 canary 生命周期

1. **生成**：压缩成功后追加一条 `<agent:canary value="…"/>` user 消息，`metadata.kind=canary`，agent-visible / user-hidden；值为 48-bit 随机 hex，随机数失败回退 `deadbeefcafe`（`pkg/compact/canary.go:11-43`）。种植发生在 loop 的 performCompaction 与空闲 `compactNow` 两条路径（`pkg/agent/loop_state.go:159-170`、`pkg/app/rpc_message_handlers.go:74-80`）。
2. **唯一真源**：`FindCanaryValue` 从最新 canary 消息**读回**期望值，而非内存副本；随消息持久化，因此 resume 后仍有效（`pkg/compact/canary.go:45-64`）。
3. **ask**：把 canary 指令**拼在尾部 ask 文本开头**（第 1 行报值、第 2 行 confirm/reject），不另发消息、不改历史、不重种 canary（原版文档的 `canaryValue` 字段与「每次 ask 重种」说法已过时）（`pkg/compact/compact.go:834-851`）。
4. **`canary_failed`**：答错/缺失时 `confirmed=true` 并置 `lastAskCanaryForced`，decide check 记 `reason=canary_forced`，ask span 记 `canary_ok=false`（`pkg/compact/compact.go:709-714,930-949,959-965`）。行为是**覆盖本次决策为强制压缩**：ask 内不重试、不二次压缩；一次 `ShouldCompact → Compact` 链路只压一次。若该次摘要失败则上下文不变、canary 仍在，后续 ask 会再次强制压缩；idle 失败不重试（§7）。
5. **清理**：下一次 `Compact()` 在组装新消息前 `RemoveAllCanaries`，压缩后重种一条新 canary，形成新周期；canary 永远是追加到尾部，不插入历史中间（`pkg/compact/compact.go:490,495-505`、`pkg/compact/canary.go:82-96`）。

## 4. 摘要生成与官方模板

### 4.1 请求结构

- 与 ask 同一个 `buildCacheFriendlyLLMContext`：`[system, prefix, oldMessages, summarization instruction]`；`oldMessages` 是完整对话的严格前缀（含上一轮压缩摘要），**不做二次截断**，否则破坏前缀对齐（`pkg/compact/compact_summary.go:20-53`）。
- 上一轮 summary 作为普通消息参与 `oldMessages`，LLM 无需额外提示即可看它（`pkg/compact/compact_summary.go:34-35`）。

### 4.2 官方模板逐条

| 段落 | 必须产出的内容 | 原版锚点 |
|---|---|---|
| 外壳 | `<agent:compact comment="DON'T ASK! …">`；只输出结构化摘要，不继续对话、不用工具 | `pkg/prompt/compact_summarize.md:1-3,62-64` |
| Current Task | **逐字引用**用户最新请求，再写当前目标 | `:5-6` |
| Architecture & Plan | 目标与分步计划、当前阶段与剩余、跨全程设计约束、计划文档路径；无多步计划写 `None` | `:8-14` |
| Files Involved | `path: status/changes` 列表 | `:16-18` |
| Errors Encountered | 精确错误 + resolved/unresolved | `:20-21` |
| Decisions Made | 决定 + 理由，独立成节不可合并 | `:23-24,54` |
| Key Findings | 非显然分析/统计/中间结论，带具体数字与模式 | `:26-27,53` |
| What's Complete / Next Steps | 完成项不可省略；下一步按序列出 | `:29-36,52` |
| Skills Loaded | 列出本轮 `find_skill` 加载过的技能；仅当规则已逐字写进摘要时可跳过重载 | `:38-40,56` |
| Behavioral Constraints | 从技能提取**可执行**规则，含精确命令、flag、工具调用语法、文件路径；抽象建议不算 | `:42-43,57` |
| User Requirements | 用户显式约束 | `:45-46` |
| `<critical>` | 最新请求逐字保留；精确路径/错误/函数名；所有章节即使为空也写 `None`；保留上列关键段落；总长 <800 tokens；丢弃客套与废弃方案 | `:48-60` |

### 4.3 调用策略与降级

| 事件 | 契约 | 原版锚点 |
|---|---|---|
| 调用次数 | 最多 3 次尝试（常量名 `maxRetries = 3`，即总共 3 次，不是首次之外再 3 次） | `pkg/compact/compact_summary.go:55-60,138` |
| 超时 | 每次总 5 分钟、首块 2 分钟；usage 无论成功失败都记入 span（含 `cache_read`） | `pkg/compact/compact_summary.go:56-57,61,87-97` |
| retryable error | 退避 `attempt × 2s`（2s、4s）后重试 | `pkg/compact/compact_summary.go:99-116` |
| non-retryable error | 第一次即返回，不再重试 | `pkg/compact/compact_summary.go:99-105` |
| 空文本 | thinking 非空则回退 thinking；两者皆空报 `empty summary generated` | `pkg/compact/compact_summary.go:118-132` |
| 失败降级 | `Compact()` 返回错误 → 不改上下文 → turn 继续用旧上下文；context-limit 恢复仍每 session 一次 | `pkg/compact/compact.go:470-474`、`pkg/agent/loop.go:222-227` |

## 5. 切分、配对与上下文重建

1. **token 回填**：从最新消息向前累加 `estimateMessageTokens`（不可见消息计 0；图片 4800 chars；tool_call 计 name + JSON args），直到预算；`start <= 0` 则全部进 summary，`start >= len` 则至少留最后一条（`pkg/compact/compact.go:389-420`、`pkg/compact/compact_summary.go:141-171`）。
2. **强制切**：估算认为全部放得下但消息数 >50 时，`keepCount = max(10, 30%)`；消息数 ≤50 且切不出 oldMessages 时直接返回 no-op（`tokensAfter == tokensBefore`），不产生 compaction entry（`pkg/compact/compact.go:442-463`）。
3. **配对修复**：oldMessages 中的 call ID 若对应 recent 的 result，隐藏 result（`metadata.kind=tool_result_archived`）；assistant 中属于 old 的 call 被剔除，只剩 thinking 的 shell 整体隐藏；`GracePeriod<=0` 钳到 1（`pkg/compact/compact_tools.go:99-210`）。
4. **cutoff**：可见 tool result 超过 10 时隐藏最旧的，同步删除 assistant 中对应 tool_call；若因此 assistant 只剩 thinking 则整体隐藏（`pkg/compact/compact_tools.go:26-96`）。
5. **组装**：`RemoveAllCanaries` → runtime_state 清理（§10 A7）→ `[NewCompactionSummaryMessage(summaryText), ...recent]` → 最后追加 hint（`pkg/compact/compact.go:478-521`）。
6. **摘要消息形状**：`role=user`、文本前缀 `[Previous conversation summary]`、`metadata.kind=compactionSummary`；session 回放用另一套 `<summary>` 包装，两套文本差异不是 bug（`pkg/context/message.go:145-154`、`pkg/session/entries.go:28-30`）。
7. **`firstKeptEntryId`**：是 `compaction` entry 的**读取字段**，原版压缩路径无生产写入者；ai6 若写它属于超集，不能当作「与原版等价」的证据（`pkg/session/entries.go:59-67`；[historical `DECISIONS.md`](https://github.com/tiancaiamao/ai/blob/048082910b859c8d12e042c1f7e0cf208f27261d/6/docs/upstream/DECISIONS.md) P2 `session-format.md` 行）。真正的切分可观察量是快照内容与下一次 LLM 请求的尾部。
8. **状态归零**：成功后 `ToolCallsSinceLastTrigger=0`、`llmDecideLastAskCount=0`；`compaction` span 与 `compaction_end` 事件记录 before/after/source/trigger（`pkg/compact/compact.go:511-513`、`pkg/agent/loop_state.go:108-119,172-195`）。

## 6. 压缩后的尾部与历史召回

- **归档分页**：被切掉的 `oldMessages` 写入 `compactions/archived_NNNNN.jsonl`（5 位递增，按已有 `archived_` 文件计数）；写失败只告警、不阻断压缩（`pkg/compact/compact.go:483-485,592-635`）。
- **`ai history` 指引**：作为 `<critical>` 块**前插在 summary 之前**，含 `ai history windows/search/read …` 可复制命令（有 runID 用 `--id`，否则 `--session '<dir>'`），并明确「不要直接 grep 原始 JSONL」（`pkg/compact/compact.go:487-494,560-584`）。会话目录含空格/元字符时做 shell 引号转义（`:566-590`）。
- **`compaction_hint`**：user 消息，`metadata.kind=compaction_hint`，agent-visible / user-hidden，追加在压缩结果**最后**。内容要求压缩后先核对 summary 的 `Skills Loaded` / `Behavioral Constraints`、仅在规则未被逐字保留时 `find_skill` 重载、用 `ai history` 召回、重新读设计文档，再回复用户（`pkg/compact/compact.go:515-521`、`pkg/prompt/compact_hint.md:1-12`）。
- **工具输出全文回读**：截断发生在 toolResult 生成时（`find_skill` 上限 30000 字符，其他默认 10000，配置上限 30000），marker 形如 `…N tokens truncated. Full output: N lines / X at /abs/path. Use read (offset/limit) or grep`；同名 call 内容不同则加内容 hash 后缀避免覆盖（`pkg/agent/tool_output.go:17-31,54-99,140-180`）。落盘目录与快照布局见 `session-and-resume.md` §2/§6。
- **命令面**：`ai history` 属于 Q11（可能延后），但归档文件、hint 与 toolout 必须在压缩时产出，否则后续补命令无数据可读。

## 7. `/compact` 三态与 idle compaction

| 状态 | 结果 | 原版锚点 |
|---|---|---|
| streaming 中 | 请求置位，立即返回 `{"status":"queued"}`，实际压缩在下一个工具步边界执行 | `pkg/app/rpc_message_handlers.go:17-27`、`pkg/agent/loop.go:279-284` |
| idle 且成功 | 同步返回 `{tokensBefore, tokensAfter}`；写入快照 + compaction entry | `pkg/app/rpc_message_handlers.go:37-111` |
| 失败 | 返回 error；上下文不变、无 WAL 写入；trace span / `compaction_end` 带 error | `pkg/app/rpc_message_handlers.go:65-69,107-110`、`pkg/agent/loop_state.go:124-139` |

**idle 调度**（`pkg/app/idle_compact.go:28-125`、`pkg/compact/idle.go:8-46`）：

1. turn 结束（`agent_end`）后 `idleEpoch++` 并 arm 定时器；新输入先 `cancelIdleCompaction()`（`idleEpoch++` + 停旧 timer）。
2. delay = provider TTL − 5s；`anthropic`/`openai`/`zai` 均按 5 分钟 TTL → **295s**；`deepseek`（数小时至数天）与未知网关 → `0`，**禁用**；避免对仍然温热的缓存提前付全价。
3. 定时器回调持 `idleCompactMu`，依次检查：epoch 未变、agent 不忙（非 streaming/compacting）、`autoCompactionEnabled`（`/set auto_compaction false` 同时关掉 idle）、tokens ≥ `IdleCompactThreshold()`（即 LLMDecide soft threshold）。
4. 满足才 `compactNow("idle", auto=true)`；成功后种 canary 并落盘；失败只写日志，trace span（`source=idle`）与 `compaction_end` 带 error，**不重试、不再 arm**。
5. 用户 prompt 同步等在 `idleCompactMu` 上，不与 idle 压缩争抢 `AgentContext`；`session/cancel` 也排在其后，不打断摘要调用（`pkg/app/idle_compact.go:63-69`）。

## 8. 前缀缓存硬不变量

- 指纹逐条比较：model / system / tools 任一变化即整段 miss；消息前缀按 JSON 哈希逐条比较，命中形态仅两种——**纯尾部追加**（`appended`）或**缩为严格前缀**（`truncated`）；否则记 `messages_diverged` 与首个 `diverge_index`（`pkg/agent/llm_prefix_cache.go:83-134`）。价差以原版 archive 记录的约 35× 为量级依据（[historical `archive/cache-friendly-message-architecture.md`](https://github.com/tiancaiamao/ai/blob/048082910b859c8d12e042c1f7e0cf208f27261d/6/docs/upstream/archive/cache-friendly-message-architecture.md#L5)）。
- prefix 按 `sessionID + cwd` 冻结：skills 探索 rotation 每次重建都会变，因此**禁止**在 session 中途重算；顺序是 skills 先、instructions 后，拼成一条 user 消息插在第一条 user 之前（`pkg/app/rpc_helpers.go:37-80`、`pkg/agent/llm_stream.go:65-83`）。
- `runtime_state` 在 turn 边界冻结为持久化 user 消息，内容仅身份信息（run_id/role/cwd/startup path），与上次文本相同则不追加；**禁止**每轮临时插入到历史中间（`pkg/agent/runtime_meta.go:78-102`、`pkg/agent/llm_stream.go:72-76,494-517`）。
- 压缩 ask / summary 的 prefix 与正常 turn **逐字相同**（I3）；压缩是已知 reset：清指纹（`compaction:<trigger>`）并重种 canary，之后从新前缀重新累积（`pkg/agent/loop_state.go:152-170`）。
- 可观测性：每个 `llm_call` span 带 `prefix_cache_hit` / `prefix_cache_reason` / `prefix_diverge_index`；miss 另有 `llm_prefix_cache_check` 事件记录 `system_changed`/`tools_changed`/`model_changed`（`pkg/agent/llm_prefix_cache.go:62-80`、`pkg/agent/llm_stream.go:100-111`）。
- **不做**历史中间插入/重排：malformed recovery 与 loop guard feedback 一律追加并持久化，tag 解析与最终 thinking 原地替换，tool output 在生成时截断（`pkg/agent/tool_guard.go:423-427`、`pkg/agent/tool_tag_parser.go:140`、`pkg/agent/llm_stream.go:276`、`pkg/agent/tool_output.go:54-99`）。

## 9. 可观察行为（验收向量来源）

| # | 可观察行为 | 观察方式 |
|---|---|---|
| O1 | 一次 turn 内 3 个工具回合：每回合 LLM 请求前各一次阈值检查 | fake LLM 记录请求 + trace `compact_llm_decide_check` 次数 |
| O2 | tokens 低于 soft：无 ask；达到 hard：无 ask 直接压缩；soft≤tokens<hard 且 interval 未满：无 ask | 控制 token 计数与 toolCalls |
| O3 | ask 请求与同刻正常 turn 请求比较：system / tools / thinking / prefix / 历史消息逐字相同，仅多一条尾部指令 | fake LLM 记录两次请求体 |
| O4 | ask 超时（10min）/首块静默（2min）/无 `Done` → 压缩照常发生，turn 不中断 | fake clock + fake stream |
| O5 | canary 种植后 ask 首行报值；答错 → 压缩发生且 trace `reason=canary_forced`、`canary_ok=false` | 注入回答 + trace |
| O6 | canary 随快照持久化；resume 后第一次 ask 仍能校验；压缩后旧 canary 消失、只留 1 条新值 | 读快照 + 请求体 |
| O7 | 摘要请求是官方模板（含 `Skills Loaded` / `Behavioral Constraints` / <800 tokens 约束），oldMessages 含上一轮 summary | fake LLM 记录 prompt |
| O8 | 可重试错误下摘要调用恰 3 次，退避 2s/4s；非可重试第一次即失败；空文本 thinking 兜底 | fake error + fake clock |
| O9 | 摘要失败：下一次 LLM 请求仍是压缩前全文，turn 继续；context-limit 恢复仍可再压一次 | fake LLM 请求体断言 |
| O10 | 消息数 >50 且 token 估算全放得下：强制保留 `max(10, 30%)` 最近消息 | 构造 60 条短消息 |
| O11 | ≤50 条且全放得下：压缩为 no-op，不产生快照/entry/hint | 读 session 文件 |
| O12 | 切分点拆开 call/result：下一次请求中无孤儿 result、无失效 call，最近一条 result 仍可见 | fake LLM 请求体断言 |
| O13 | 可见 tool result >10：最旧的从 LLM 请求消失但仍在会话文件里对用户可见 | 请求体 + 读 WAL |
| O14 | 压缩后 `archived_00001.jsonl` 出现（原版 `archived_%05d`、无页容量上限、写失败只 warn）；summary 前有 `ai history windows/search/read` 指引；尾部有 `compaction_hint`。检索验证只能用 ai6 `history` CLI（原版 CLI 不读归档页） | 文件 + 请求体 |
| O15 | 超长工具输出带绝对路径 marker，`read` 能取回全文；>16MB 无落盘文件 | fake 大输出 + 文件系统 |
| O16 | streaming 中 `/compact` 返回 `{"status":"queued"}`，压缩在工具步边界后发生 | ACP/slash 观察 |
| O17 | idle：anthropic/openai/zai 在 295s 触发一次；deepseek/未知 provider 无定时器 | fake clock |
| O18 | idle 期间新 prompt：epoch 失效、无压缩；prompt 等在在途压缩之后 | fake timer + prompt |
| O19 | `/set auto_compaction false`：idle 不压缩；失败不重试且上下文不变 | 配置切换 + trace |
| O20 | 相邻 turn 的前缀指纹为 `appended`；压缩后的第一次请求为 `compaction:*` reset 而非 `messages_diverged` | trace span 字段 |
| O21 | 无视觉模型压缩 ask 与正常 turn 同序去图片，二者前缀仍一致 | fake 多模态消息 |
| O22 | 重构 skills prefix 或每轮临时插 runtime_state → `system_prompt_changed`/`messages_diverged`，视为违反硬指标 | 负向测试 |

## 10. 有意偏离（同步 `tests/ORIGIN.md`）

| # | 偏离 | 理由 |
|---|---|---|
| A1 | 不实现 archive 的**双模式**（cache-first / context-first）与按 model 名自动选择；只有一条压缩路径 | 核实 `D7`/`D8` 为「仅是计划未实现」（[historical `analysis/archive-cache-friendly-message-architecture.md`](https://github.com/tiancaiamao/ai/blob/048082910b859c8d12e042c1f7e0cf208f27261d/6/docs/upstream/analysis/archive-cache-friendly-message-architecture.md) B 节）；原版代码只有单一决策流（`pkg/compact/compact.go:640-646`） |
| A2 | 不实现 `cache.mode` / `persist_runtime_state` 配置 | 同上 `D18`，配置解析处无此字段 |
| A3 | 不实现 `MessageMutationPolicy` / `RuntimeStateStrategy` / `registry.Disable` | 同上 `D17`，全仓无该接口 |
| A4 | 不实现 `truncate_messages` / `update_llm_context` / `compact` / `no_action` 四个「context management 工具」 | 同上 `D13` 与代码冲突：实际决策是阈值 + yes/no ask + `/compact` 命令（`pkg/compact/compact.go:640-729`、`pkg/app/rpc_message_handlers.go:17-30`） |
| A5 | 不把 archive 的 AS-1~AS-6（双模式字节断言、>50% 命中率、evolve `cache_mode` axis）写成验收契约；只采用**已实现**的指纹可观测性 | 同上 `D24`/`D25` 为计划；`D20` 测的是文本前缀而非 wire bytes。ai6 把「前缀不变量 + trace」列为硬指标（§8），不照抄未实现的实验场景 |
| A6 | 不写「消息发给 LLM 后永不改动」的绝对原则；只保证 turn 内不重排，压缩/visibility 软删除/thinking 原地替换是显式例外 | 同上 `D6` 与代码冲突（`pkg/compact/compact.go:495-505`、`pkg/compact/compact_tools.go:53-92`、`pkg/agent/llm_stream.go:276`） |
| A7 | **不复制原版 `cleanOldRuntimeState` 的 bug**：原版匹配字面量 `runtime_state`，真实消息 Kind 是 `runtimeState`，因此旧快照实际不会被清理。ai6 按意图匹配 `runtimeState`，压缩后只保留最新一条 | 同上 `D23`（`pkg/compact/compact.go:537-557` vs `pkg/agent/runtime_meta.go:81,101`）；复制 bug 只会让陈旧 cwd 快照长期堆积 |
| A8 | 不写 `llmDecideAnswer` 缓存、不写 `checkpoint_manager.go` 持久化，也不写「阈值完全不可配置」 | 原版文档过时（[historical `DECISIONS.md`](https://github.com/tiancaiamao/ai/blob/048082910b859c8d12e042c1f7e0cf208f27261d/6/docs/upstream/DECISIONS.md) P2 `context-management.md` 行）；实际靠 `lastAskCount` 间隔，`LLMDecideConfig` 可覆盖（`pkg/compact/compact.go:147-155,187-214`） |
| A9 | 不采用 ai6 现有「摘要失败仍保留最近 N 条继续」作为等价行为；按原版失败即内存 no-op | Q6 严格按原版；原版只在摘要成功后替换上下文（`pkg/compact/compact.go:470-505`） |
| A10 | 不写原版文档中的 usage+尾部启发式 token 估算、`lastAPIUsageTotalTokens` | 原版文档与代码冲突；实际是纯 chars/4（`pkg/context/token_estimation.go:9-19`，analysis D15） |

## 11. 当前实现缺口（2026-11-27）

| 缺口 | ai6 现状锚点 |
|---|---|
| `ctx_ask` 注入 `fn(){true}`，从不真问 LLM | `src/deps.ta:1669`、`modules/context/compact.ta:111-119` |
| 摘要为固定一句话、单次调用、无 64 行模板与 thinking 兜底 | `modules/context/compact.ta:13,308-325` |
| 无 canary 生成/校验/清理 | `modules/context/compact.ta` 全文无 canary |
| 切分按固定 `keepRecent=5`，无 token 预算、无 30% 强制切 | `modules/context/types.ta:27-31`、`modules/context/compact.ta:248-258` |
| 无 `archived_*.jsonl`、无 `compaction_hint`、无 `ai history` 指引 | `modules/context/compact.ta:327-346`、`docs/modules/05-context.md:7,48` |
| 无 `toolout/` 全文落盘，marker 无路径 | `modules/tools/exec.ta:24-49` |
| 无 prefix 指纹/reset trace；`ctx_build` 是恒等函数 | `src/deps.ta:1654-1655`、无 `llm_prefix_cache` 对应实现 |
| 无线程安全 compactor 包装（模型/session 切换同步 prefix/thinking） | `src/deps.ta:1636,1655-1669` |
| idle 有纯状态机但未接入真实 timer/agent 装配 | `modules/context/idle.ta:10-36`、`src/deps.ta` 无 `idle` 引用 |
| `/compact` 只有同步 WAL 压缩，无 streaming queued 态 | `src/deps.ta:1314-1329,1495` |
| 快照名 `snapshot-<tokensBefore>.json`，非 `compactions/compaction_<entryID>.jsonl` | `modules/context/compact.ta:343`、`modules/session/actor.ta:180-208` |
| 模块文档仍写「history 不可召回」，与本契约 I7 冲突 | `docs/modules/05-context.md:7,48,101` |

> 缺口只记事实；修复顺序由实现轮次任务书决定。与 session 落盘重复的缺口以 `session-and-resume.md` §10 为准。