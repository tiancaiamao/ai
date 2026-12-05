# context-management.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- D1 agent loop 内有两个 compaction 触发器：每回合的 Pre-LLM 阈值检查、API 报错后的 Context-Limit Recovery（最多每 session 一次）（context-management.md:7-25，199-214）。
- D2 `sessionCompactor` 是持有 `*compact.Compactor` 的线程安全薄包装，允许换模型/session 而不重建 agent config（context-management.md:10，47）。
- D3 LLMDecide 阈值按模型窗口自动选择，用户不可配置、不读 `config.json`（context-management.md:54-68）。
- D4 决策流：`tokens >= HardLimit` 立即压缩；`< SoftThreshold` 跳过；中间按 tier 间隔询问 LLM；LLM 报错时压缩兜底（context-management.md:71-87）。
- D5 `askLLM` 用“system + contextPrefix + 对话 + 尾部问题”的 cache-friendly 请求，只有尾部是新增的（context-management.md:88-101）。
- D6 canary 在每次成功压缩后追加一条 agent-visible 消息，期望值存 `Compactor.canaryValue`，`askLLM` 不再种植（context-management.md:103-111）。
- D7 每次 `askLLM` 做 canary recall；答错则强制压缩，覆盖 LLM 的 yes/no（context-management.md:107-110）。
- D8 `Compact()` 调 `RemoveAllCanaries()` 清理 canary 并重置 `canaryValue`（context-management.md:111）。
- D9 LLM 决策按 `ToolCallsSinceLastTrigger` 缓存，`ShouldCompact` 一回合可安全多次调用，`Compact()` 后清缓存（context-management.md:113-115）。
- D10 `Compact()` 六步：按 `KeepRecentTokens` 切分（消息多但估算全放得下时强制保留最后 30%）→ 生成摘要 → 修 tool 配对 → 压缩工具结果 → 清 runtime_state → 组装 `[summary, ...recent]`（context-management.md:121-128）。
- D11 切分从最新消息向前累加 token，`KeepRecentTokens>0` 时 compaction summary 总在 recent 集合（context-management.md:130-136）。
- D12 配对修复：`ensureToolCallPairing` 隐藏孤儿 tool result，`ensureToolCallPairingWithGrace` 保护最近 N 条，空 assistant shell 隐藏（context-management.md:138-146）。
- D13 可见 tool result 超过 `ToolCallCutoff`（默认 10）时隐藏最旧的，并删除对应 assistant 消息里的 tool_call（context-management.md:148-155）。
- D14 摘要请求结构与 ask 相同、旧 summary 包含在 oldMessages、空文本可回退 thinking、最多 3 次指数退避重试（context-management.md:157-168）。
- D15 `EstimateTokens = lastAPIUsageTotalTokens + 对上次 usage 之后消息的 chars/4 启发式`，图片约 1200 token（context-management.md:170-183）。
- D16 compaction 存为 session entry：快照写 `compactions/compaction_NNNNN.jsonl`，`messages.jsonl` 永不重写，reload 按 snapshotRef 恢复（context-management.md:185-195）。
- D17 压缩成功后 `ToolCallsSinceLastTrigger` 归零、`llmDecideAnswer` 缓存清空、记录 trace event（context-management.md:199-214）。
- D18 idle compaction：agent_end 后调度 TTL−5s 定时器；prompt 取消旧周期并等待在途压缩；要求 epoch 未变、agent 空闲、`autoCompactionEnabled`、tokens ≥ soft threshold；provider 表 anthropic/openai/zai 启用，deepseek/未知网关禁用；失败不重试（context-management.md:216-263）。
- D19 工具输出统一规范化：文本截到 10000 字符（头尾保留）、错误模式优先保留、图片完整保留（context-management.md:267-275）。
- D20 截断时完整输出落 `<session-dir>/toolout/<call-id>.txt`，同条结果多块加 `-N`，回退内容 hash 与 `/tmp/ai-toolout-…`，超过 16MB 不落盘，marker 内嵌绝对路径（context-management.md:276-282）。
- D21 设计原则：系统决定何时问、LLM 决定是否压；ask 与摘要复用正常请求的 prefix；最近消息完整保留；tool 配对完整；ask 失败压缩兜底（context-management.md:315-327）。
- D22 关键文件索引列出 `pkg/agent/checkpoint_manager.go` 负责 AgentState 持久化生命周期（context-management.md:299）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 准确 | `pkg/agent/loop.go:210,223-228`, `pkg/agent/loop_state.go:13,92-128` | pre-LLM 每回合执行；context-limit 恢复由 `compactionRecs < 1` 限制。 |
| D2 | 准确 | `cmd/ai/session_writer.go:15-58` | mutex 包装持有可替换的 `agentctx.Compactor`，转发两个方法。 |
| D3 | 与代码冲突 | `pkg/compact/compact.go:37-40,187-215`, `pkg/app/rpc_setup.go:268-270` | 正常路径确实按窗口自动配置；但 `LLMDecideConfig` 是 `Config` 字段，`effectiveLLMDecideConfig` 会用非零配置覆盖默认值，文档“不可配置”过强。 |
| D4 | 准确 | `pkg/compact/compact.go:652-729` | 硬阈值、软阈值、tier 间隔、`askLLM` 错误时 `decision=true` 全部实现。 |
| D5 | 准确 | `pkg/compact/compact.go:753-789`, `pkg/prompt/compact_check.md:1-13` | `buildCacheFriendlyLLMContext` 按该顺序组装，尾部是指令。 |
| D6 | 部分准确 | `pkg/agent/loop_state.go:156-167`, `pkg/compact/canary.go:21-43,44-61`, `pkg/app/rpc_message_handlers.go:72-79` | 追加、agent-visible、askLLM 不重种都成立；期望值不再存 `canaryValue`，而是从消息中的 canary 读回，种植由 loop/wrapper/ccompactNow 完成。 |
| D7 | 准确 | `pkg/compact/compact.go:833-854,915-944` | 有 canary 时首行校验，失败直接 `confirmed=true` 并记 `canary_forced`。 |
| D8 | 部分准确 | `pkg/compact/compact.go:498-510`, `pkg/compact/canary.go:74-96` | `RemoveAllCanaries` 存在并被调用；没有 `canaryValue` 字段可重置。 |
| D9 | 与代码冲突 | `pkg/compact/compact.go:151-155,680-698,504-506` | 只有 `llmDecideLastAskCount` 间隔控制与 `lastAskCanaryForced` 标记，没有按计数缓存的 `llmDecideAnswer`。 |
| D10 | 部分准确 | `pkg/compact/compact.go:426-527` | 六步大体成立；实际顺序是摘要→配对→归档→清 canary→组装→`compactToolResults`→清 runtime_state→追加 hint；无可配置 `KeepRecentTokens` 时按预算切分。 |
| D11 | 与代码冲突 | `pkg/compact/compact_summary.go:134-171` | 从尾部累加成立；没有“summary 总在 recent”的特殊处理，summary 只是普通消息参与估算。 |
| D12 | 准确 | `pkg/compact/compact_tools.go:88-210` | `ensureToolCallPairingWithGrace`（`grace<=0` 钳到 1）、隐藏孤儿 result、过滤旧 call、空壳隐藏均实现。 |
| D13 | 准确 | `pkg/compact/compact_tools.go:22-86` | 超出的 result 设 `agentVisible=false` 并保留 userVisible，assistant 中对应 call 被删，空壳隐藏。 |
| D14 | 准确 | `pkg/compact/compact_summary.go:17-125,134-171` | cache-friendly 结构、旧 summary 在 oldMessages、thinking 兜底、3 次尝试加 `attempt*2s` 退避均实现。 |
| D15 | 与代码冲突 | `pkg/context/context.go:115-117`, `pkg/context/token_estimation.go:7-13,60-106` | `EstimateTokens` 只算 system + tools schema + 所有可见消息字符/4；没有 lastAPIUsageTotalTokens，也没有“自上次 usage 起”的尾随窗口。 |
| D16 | 准确 | `pkg/session/session.go:204-241` | 快照 + append entry；仅首次 flush/legacy 迁移/fork 会整文件重写（见 session-format 报告 D1）。 |
| D17 | 部分准确 | `pkg/compact/compact.go:504-506`, `pkg/agent/loop_state.go:145-198`, `pkg/compact/compact.go:151-155` | counter 归零与 trace span/compaction_end 成立；`llmDecideAnswer` 缓存不存在。 |
| D18 | 准确 | `pkg/app/idle_compact.go:24-125`, `pkg/compact/idle.go:12-46` | TTL−5s、epoch、busy/opt-out/阈值门、互斥等待、失败不重试与 provider 表逐项对应。 |
| D19 | 部分准确 | `pkg/agent/tool_output.go:16-30,64-67,95-105` | 默认 10000 字符、头尾保留、图片完整；`find_skill` 用 30000，`tool_output.go` 没有错误模式优先保留的实现。 |
| D20 | 部分准确 | `pkg/agent/tool_output.go:99-101,130-170`, `pkg/truncate/truncate.go:20-48,110-116` | 落盘命名/回退/16MB 上限成立；marker 实际为 `…N tokens truncated. Full output: N lines / X at /abs/path…`，且描述用行数+字节而非单纯 token 数。 |
| D21 | 准确 | `pkg/compact/compact.go:644-648,652-729`, `pkg/compact/compact.go:753-789`, `pkg/compact/compact.go:498-527` | 四项原则均有对应实现。 |
| D22 | 仅是计划未实现 | `pkg/agent/checkpoint_manager.go` 不存在 | 全仓无该文件；loop_state 注释称“checkpoint manager holds no resources”，AgentState 只在内存更新。 |

## C. 代码里有、文档没写的重要行为

1. `pkg/compact/compact.go:66-98`：阈值按窗口分三档（≥800K 用固定 80K/200K；其余 25%/75%；未知窗口 50K/150K），迁移时不能只抄一个百分比公式。
2. `pkg/compact/compact.go:791-797`：`askLLM` 总超时 10 分钟、首响应块间隔 2 分钟；未收到 `Done` 事件会被判为 error 并走压缩兜底（`:877-889`）。
3. `pkg/compact/compact.go:144-155`：`GracePeriod` 默认 1，配对修复不会归档最近一条可见 tool result。
4. `pkg/compact/compact.go:490-527`：压缩结果末尾追加 `compaction_hint` user 消息（`agentVisible=true`、`userVisible=false`），文档 §3 的组装顺序漏了它。
5. `pkg/compact/compact.go:566-627`：旧消息被写成 `compactions/archived_NNNNN.jsonl` 分页，并在 summary 前插入 `ai history` 恢复指引；这是“历史不丢”的实际机制。
6. `pkg/compact/canary.go:13-31`：canary 值是 48-bit 随机 hex，失败回退常量 `deadbeefcafe`；值以消息为唯一真源，避免内存副本漂移。
7. `pkg/compact/compact.go:232-300,343-372`：保留预算会按 `ReserveTokens`/窗口动态缩放，`KeepRecentTokens` 还可被上限钳制；不是固定 20000。
8. `pkg/agent/loop.go:210,283`：`/compact` 在运行中通过 `RequestCompaction()` 置位，在工具步边界消费；空闲时由 `handleCompact` 直接执行。
9. `pkg/app/rpc_message_handlers.go:17-31,34-112`：`/compact` 实际三态——streaming 时返回 `{"status":"queued"}`；空闲时同步执行并返回 `{tokensBefore,tokensAfter}`；失败返回 error 且 `AgentContext` 不变。
10. `pkg/app/rpc_setup.go:268-270`：`LLMDecide` 在 setup 中无条件设置为当前窗口的默认值，解释文档“不可配置”的来源。
11. `pkg/context/message.go:145-153`：compaction summary 文本前缀是 `[Previous conversation summary]`，`metadata.kind="compactionSummary"`，与 session 回放的 `<summary>` 包装不同。
12. `pkg/agent/tool_output.go:134-155`：同名 tool call ID 若内容不同会追加内容 hash 后缀，避免 offload 文件被覆盖。
13. `pkg/app/idle_compact.go:118-125`：idle 失败只写日志，由 trace span 与 `compaction_end` 事件携带错误，没有重试也没有再次 arm。
14. `pkg/compact/compact.go:872-876`：`askLLM` 在文本为空时也可使用 thinking 回答，与 `GenerateSummary` 的兜底成对存在。
15. `pkg/compact/compact.go:370-386`, `pkg/compact/compaction_state.go:17-28`：`EffectiveTokenLimit` 按 `context_window - reserve` / `MaxTokens` 计算上限并连同来源（`context_window`/`max_tokens`/`none`）暴露给 RPC 状态；文档只提阈值未提该来源信息。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1 | pre-LLM + 每 session 一次 context-limit 恢复（`loop.go:210,223`） | 两者均存在（`modules/agent/loop.ta:804-812,680-688`）；恢复许可由外层一次性给出 | 一致 |
| D2 | 线程安全 `sessionCompactor` 包装（`session_writer.go:15-58`） | 无包装；compact/ask/token 函数直接注入 agent（`src/deps.ta:1651-1667`） | 缺失 |
| D3 | 默认阈值按窗口自动选（`compact.go:66-98`） | 同样三段式（`modules/context/budget.ta:84-93`）；ai6 无覆盖入口 | 一致 |
| D4 | 硬/软阈值 + tier 间隔 + ask 失败兜底（`compact.go:652-729`） | `budget.decide` 与 ask 分支同构（`modules/context/budget.ta:110-119`, `modules/context/compact.ta:219-245`） | 一致 |
| D5 | cache-friendly 前缀请求（`compact.go:753-789`） | ai6 ask 注入为 `fn(){true}`，无 LLM 请求（`src/deps.ta:1667`）；摘要请求用 system+messages（`modules/context/compact.ta:307-312`） | 缺失 |
| D6/D7 | canary 种植与 recall 强制压缩（`canary.go:21-61`, `compact.go:833-944`） | 未实现（全仓无 canary） | 缺失 |
| D8 | `RemoveAllCanaries`（`compact.go:498-510`） | 未实现 | 缺失 |
| D9 | 文档声称按计数缓存答案（代码无，`compact.go:151-155`） | `AskState(last)` 记录上次询问时的 toolCalls（`modules/context/compact.ta:17-19,219-245`） | 一致 |
| D10/C4/C5 | 切分-摘要-配对-归档-hint（`compact.go:426-527`） | 切分/摘要/配对/组装在 `compact.ta:327-348,275-298`；无归档分页、无 hint、无 runtime_state 清理 | 行为不同 |
| D11 | 文档称 summary 总在 recent（代码无，`compact_summary.go:134-171`） | 按条数 `keepRecent=5` 切分（`modules/context/types.ta:26`, `modules/context/compact.ta:248-258`） | 行为不同 |
| D12 | grace 配对（`compact_tools.go:88-210`） | `pair_recent` 保护最近一条可见 result（`modules/context/compact.ta:275-298`） | 一致 |
| D13 | 超过 10 条 tool result 时归档（`compact_tools.go:22-86`） | 只有摘要输入的字符截断（`modules/context/compact.ta:141-172`），无可见性归档/cutoff | 缺失 |
| D14 | 摘要 3 次重试 + thinking 兜底 + cache-friendly prompt（`compact_summary.go:36-125`） | 单次摘要调用、错误直接失败（`modules/context/compact.ta:304-325`）；prompt 为固定一句话（`:13`） | 行为不同 |
| D15 | 文档称 usage + 尾部启发式（代码无，`token_estimation.go:7-13`） | 纯 system+tools+消息 chars/4（`modules/context/budget.ta:77-82`） | 一致 |
| D16 | snapshotRef + append-only entry（`session.go:204-241`） | WAL compact entry + `snapshot-<tokensBefore>.json`（`modules/agent/loop.ta:768-779`, `modules/session/actor.ta:180-208`） | 行为不同 |
| D17 | counter 归零 + trace（`loop_state.go:145-198`） | 请求前 `st_with_check(...,0)`；trace 事件 `source` 参数透传（`modules/agent/loop.ta:788-795`） | 一致 |
| D18 | idle TTL/epoch/opt-out/失败语义（`idle_compact.go:24-125`） | 纯状态机同语义（`modules/context/idle.ta:33-40,99-188`），timer 由注入层持有（`tests/ORIGIN.md:264`） | 一致 |
| D19 | 10000 字符截断 + 图片保留（`tool_output.go:16-30,95-105`） | 工具输出按配置截断（`modules/tools/exec.ta:26-36,101`），无错误模式优先保留 | 行为不同 |
| D20 | 完整输出落 `toolout/` 并在 marker 中给路径（`tool_output.go:99-170`） | 未实现 | 缺失 |
| D21 | ask 失败压缩兜底（`compact.go:680-698`） | ask error 走 compact（`modules/context/compact.ta:229-232`）；但当前 ask 注入恒 true（`src/deps.ta:1667`） | 行为不同 |
| D22 | checkpoint_manager.go 持久化 AgentState（文件不存在） | 无 AgentState 持久化（`modules/session/types.ta:9-14`） | 一致 |
| C1 | 三档阈值（`compact.go:66-98`） | 同三段式（`modules/context/budget.ta:84-93`） | 一致 |
| C2 | ask 10min/2min 超时与 Done 校验（`compact.go:791-797,877-889`） | 无 ask LLM 调用，超时语义未实现 | 缺失 |
| C3 | GracePeriod 默认 1（`compact.go:144-155`） | 最近一条可见 result 受保护（`modules/context/compact.ta:275-298`） | 一致 |
| C9 | `/compact` 三态（queued / 同步结果 / error） | `/compact` 走同步 WAL 压缩、无 streaming 排队态（`src/deps.ta:1314-1330,1495`） | 行为不同 |
| C11 | 两种 summary 文本包装（context vs session） | 只实现 session 风格的 `<summary>` 包装（`modules/context/compact.ta:11-13,261-264`） | 行为不同 |

## E. 建议

1. **纳入设计**：阈值三段式、决策流、grace=1 配对、idle TTL/epoch/opt-out——原版代码与 ai6 已对齐，直接固化。
2. **修正后纳入**：阈值“不可配置”改为“默认按窗口自动配置，但 `Config.LLMDecide` 可覆盖”，避免文档与代码冲突。
3. **修正后纳入**：token 估算改为“system + tools schema + 所有可见消息 chars/4”，删掉 lastAPIUsageTotalTokens 说法。
4. **修正后纳入**：`shouldCompact` 的幂等性写成“按 lastAskCount 间隔控制”，不要写不存在的 answer cache。
5. **修正后纳入**：canary 若纳入，写明值从消息读回、种植由 loop/compactNow 完成；若 ai6 不做，标为有意偏离。
6. **修正后纳入**：压缩后组装顺序补上 archived 分页前置说明与 `compaction_hint` 尾消息；否则“历史可召回”无法验证。
7. **修正后纳入**：摘要调用需补 3 次重试、thinking 兜底与 cache-friendly prompt，再声称与原版等价。
8. **修正后纳入**：`/compact` 三态是用户可观察契约，ai6 若暂缺应在模块文档标为 deferred 而非一致。
9. **只作背景**：`checkpoint_manager.go` 与 AgentState 持久化——原版文件不存在，属于过时索引。
10. **纳入设计**：ai6 失败时保留最近 `keepRecent` 条并继续 loop 的规则（`modules/context/compact.ta:388-398`）可作为明确的有意偏离写入 ORIGIN。

## F. 需要用户拍板的问题

1. ai6 是否要实现真正的 ask-LLM 决策（含 10min/2min 超时、canary recall），还是接受当前“注入恒 true”的简化？
2. canary 上下文退化检测是否属于 P0 必需，还是允许永久偏离？
3. 压缩历史是否必须支持 `ai history` 分页与 `toolout` 输出回放，还是 summary + snapshot 足够？
4. `/compact` 是否需要保留原版三态（streaming 时 queued、空闲同步返回、失败 error），还是接受仅同步实现？
5. `KeepRecentTokens=20000` / 强制 30% 切分与原版代码不符：ai6 的“固定保留最近 5 条”是否确认为有意简化？