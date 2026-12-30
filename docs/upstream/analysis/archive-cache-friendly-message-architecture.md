# archive/cache-friendly-message-architecture.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- D1（`archive/cache-friendly-message-architecture.md:9`）：prefix cache 要求请求字节前缀从第一条消息起完全一致；首次不一致点之后全部 miss。
- D2（`:23-31`）：`runtime_state` 每轮重算、注入 `[]llm.LLMMessage` 临时副本、不持久化，下一轮消失，导致 system 之后立刻断裂。
- D3（`:39`）：`AgentMessage.Timestamp` 不参与 `ConvertMessagesToLLM` 后的 API 序列化，非缓存问题。
- D4（`:40`）：tool call ID 首次生成后写入 Content blocks 并持久化，后续轮次读取存储值，不重新生成。
- D5（`:42`）：malformed recovery 与 loop guard feedback 追加并持久化到 RecentMessages，下一轮带为历史。
- D6（`:62`）：一旦消息发给 LLM 就固化，后续不修改、不删除、不移位。
- D7（`:68-79`）：双模式：cache-first 持久化 `runtime_state`、不主动 truncate、compaction 时清理旧 runtime_state；context-first 随用随弃、积极 truncate/compact。
- D8（`:83-86`）：`--model` 自动识别 DeepSeek→cache 模式、其他→context，用户配置可覆盖。
- D9（`:100-106`）：新行为把 `runtime_state` 作为持久化 `AgentMessage` 追加到 `RecentMessages`，位置不变。
- D10（`:121-127`）：该消息 Role 为 `user`；Visibility 为 agent-visible/user-hidden；cwd 只经 runtime_state 传递，system prompt 故意不硬编码 cwd。
- D11（`:131-134`）：每条 runtime_msg 约 200-400 tokens，10 轮约 +3000 tokens。
- D12（`:144-150`）：以下已对缓存友好、无需修改：tool definitions 静态、system prompt 模板稳定、skill index 进程启动后固定、tag parser 原地修改 assistant、tool output truncation 原地修改、malformed/loop guard 持久化。
- D13（`:156-165`）：当前 context management 由 LLM 通过 `truncate_messages` / `update_llm_context` / `compact` / `no_action` 四个工具操作历史；前三工具改变消息结构并破坏缓存。
- D14（`:182-185`）：设计不修改 context management 架构：cache-first 接受其 cache miss，context-first 行为不变。
- D15（`:191-195`）：`update_llm_context` 应写入新 runtime_msg 而非改旧消息；软删除可复用 `IsAgentVisible()`。
- D16（`:203-213`）：compact 未来改为尾部替换；cache-first 阈值计算应排除 runtime_state token。
- D17（`:219-258`）：引入 `MessageMutationPolicy`（`CanTruncate`/`CanModify`/`CanCompact`/`RuntimeStateStrategy`），Phase 1 两种 policy，未来可禁用 truncate 工具。
- D18（`:274-289`）：配置 `cache.mode: auto|cache|context` 与 `persist_runtime_state`；Phase 2+ 配置项预留不实现。
- D19（`:293-331`）：实验验证用 `usage.cache_read_input_tokens / usage.prompt_tokens` 算命中率，evolve 增加 `cache_mode` 等 axis，TUI 展示命中率。
- D20（`:337-348`，AS-1）：3 轮对话中第 2/3 轮 API 请求前缀与之前字节一致，`RecentMessages` 含持久化 `Kind: "runtime_state"` 消息。
- D21（`:350-358`，AS-2）：context 模式下 `runtime_state` 不持久化，使用 `insertBeforeLastUserMessage`。
- D22（`:360-368`，AS-3）：auto 模式按 model name 选择 cache/context。
- D23（`:370-376`，AS-4）：compaction 后旧 runtime_state 被清理，只留最新一条。
- D24（`:378-387`，AS-5）：10 轮后可从 API usage 提取 `cache_read_input_tokens`，命中率 > 50%。
- D25（`:389-397`，AS-6）：evolve benchmark 增加 cache axis 且通过率不低于 baseline。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 准确 | `pkg/agent/llm_prefix_cache.go:13-25`, `:119-133` | 指纹逐条比消息哈希，系统/工具/模型变化即整段 miss；纯尾部追加或缩为前缀才判 hit。 |
| D2 | 与代码冲突 | `pkg/agent/runtime_meta.go:83-102`, `pkg/agent/loop.go:153-160` | 当前在 turn 边界冻结为持久化消息并前置到输入；`llm_stream.go:72-76` 明确禁止每轮临时重注入。 |
| D3 | 准确 | `pkg/llm/types.go:49-61`, `pkg/context/conversion.go:35-37` | `LLMMessage` 无 timestamp 字段，转换只取 role/content/tool_calls/tool_call_id。 |
| D4 | 准确 | `pkg/agent/tool_call_normalize.go:25`, `:119-125`, `pkg/context/conversion.go:71-81` | 有合法 ID 就保留；缺失才合成并写入 ToolCallContent，后续由存储值转换。 |
| D5 | 准确 | `pkg/agent/tool_guard.go:423-427`, `:279`, `pkg/agent/loop_state.go:243` | recovery 和 loop-guard toolResult 都 append 到 `RecentMessages`；`pkg/agent/agent.go:321-340` 经事件写回会话。 |
| D6 | 与代码冲突 | `pkg/compact/compact.go:495-505`, `pkg/compact/compact_tools.go:53-92`, `pkg/agent/llm_stream.go:276` | compaction 整体替换历史、配对修复会隐藏/改内容，thinking 也会被最终值替换；绝对不可变不成立（文档后文亦承认）。 |
| D7 | 仅是计划未实现 | `pkg/compact/compact.go:640-646` | 全仓无 `cache.mode`/cache-first policy；只有单一自动/LLM-decide compaction 流程。 |
| D8 | 仅是计划未实现 | `pkg/app/rpc_config_handlers.go:179-195` | 只有 thinking/model 等配置切换；未找到按模型名选择缓存模式的代码。 |
| D9 | 部分准确 | `pkg/agent/runtime_meta.go:93-102`, `pkg/agent/loop.go:158-160` | 持久化 user 消息、位置稳定成立；但无 mode 分支，且实际 Kind 是 `runtimeState`、`Visibility` 默认双可见。 |
| D10 | 部分准确 | `pkg/agent/runtime_meta.go:101`, `subcommand/run/tui/event_parser.go:194-200`, `pkg/prompt/builder.go:170-180` | Role=user、cwd 不在 system prompt 成立；user-hidden 只在 TUI 按 kind 跳过，不是 metadata `UserVisible=false`。 |
| D11 | 与代码冲突 | `pkg/agent/llm_stream.go:494-517` | 快照只含 run_id/role/cwd/startup path，不含 token/message 计数；实际约几十 token，不是 200-400。 |
| D12 | 部分准确 | `pkg/app/rpc_setup.go:386-399`, `pkg/prompt/builder.go:170-180`, `pkg/tools/registry.go:24-30`, `pkg/app/rpc_helpers.go:46-56`, `pkg/agent/tool_tag_parser.go:140`, `pkg/agent/tool_output.go:99` | 静态工具集、模板系统提示、原地 tag 解析/截断、recovery 持久化成立；skill 会因为 rotation 在重建时变化，靠 prefix key 冻结；`Registry.All()` 用 map 迭代，顺序不保证稳定。 |
| D13 | 与代码冲突 | `pkg/compact/compact.go:640-692`, `pkg/app/rpc_message_handlers.go:162` | 无 `truncate_messages`/`update_llm_context`/`no_action` 工具；决策是 token 阈值 + yes/no `askLLM`，另有 `/compact` 命令。 |
| D14 | 仅是计划未实现 | `pkg/compact/compact.go:653-728` | 无双模式；单一 LLM-decide 流程在 fallback/硬阈值时直接 compaction。 |
| D15 | 部分准确 | `pkg/compact/canary.go:37-42`, `pkg/context/conversion.go:26-29` | canary 以 user 消息追加、不修改历史；`IsAgentVisible()` 软删除机制存在，但 `update_llm_context` 工具不存在。 |
| D16 | 与代码冲突 | `pkg/compact/compact.go:495-505`, `pkg/compact/compact.go:653`, `pkg/agent/runtime_meta.go:22` | 仍是 summary + recent 的整体替换；阈值用全部可见消息 token，未排除 runtime_state。 |
| D17 | 仅是计划未实现 | 全仓 grep `MessageMutationPolicy` / `RuntimeStateStrategy` 无结果；`pkg/tools/registry.go:19-30` | 没有策略接口，也没有 `Disable`。 |
| D18 | 仅是计划未实现 | `pkg/app/rpc_config_handlers.go:179-195` | 未找到 `cache.mode` / `persist_runtime_state` 配置解析或消费点。 |
| D19 | 部分准确 | `pkg/agent/llm_stream.go:205-213`, `pkg/app/render.go:749-761`, `agent/benchmarks/evolve/evolve-manifest.json` | usage cached tokens 被记录并在 TUI 显示原始数；未找到命中率、成本指标或 `cache_mode` axis。 |
| D20 | 部分准确 | `pkg/agent/loop_runtime_state_test.go:13-17`, `:72-90`, `:92-101`, `pkg/agent/llm_prefix_cache.go:87-97` | 有 3 轮纯追加测试并断言消息文本前缀；测的是文本而非 wire bytes，Kind 为 `runtimeState` 而非文档字面值。 |
| D21 | 与代码冲突 | 全仓 grep `insertBeforeLastUserMessage` 无结果；`pkg/agent/llm_stream.go:72-83` | 无 context 模式；skills prefix 插在第一条 user 之前，runtime_state 一律冻结持久化。 |
| D22 | 仅是计划未实现 | `pkg/app/rpc_config_handlers.go:179-195` | 未找到模型名→cache 模式的检测分支。 |
| D23 | 与代码冲突 | `pkg/compact/compact.go:537-557`, `pkg/agent/runtime_meta.go:81` | `cleanOldRuntimeState` 匹配 `runtime_state`，实际持久化消息的 Kind 是 `runtimeState`，真实路径不会清理；且 compaction 本身重建历史。 |
| D24 | 仅是计划未实现 | `pkg/compact/compact.go:883-888`, `pkg/app/render.go:749-761` | 只记录单次 cache_read token；未找到累计命中率或 >50% 的 benchmark 断言。 |
| D25 | 仅是计划未实现 | `agent/benchmarks/evolve/evolve-manifest.json`（grep 无 `cache_mode`） | 未找到 cache axis 与对应 baseline 对比结果。 |

## C. 代码里有、文档没写的重要行为

- C1（`pkg/agent/llm_stream.go:65-83`, `pkg/app/rpc_helpers.go:59-81`）：skills + AGENTS.md 合成**一条** user 消息，插在第一条 user 之前；不持久化，每轮重新注入但内容被冻结。
- C2（`pkg/app/rpc_helpers.go:40-56`, `pkg/app/rpc_session_handlers.go:36-49`）：prefix 以 `sessionID + cwd` 为 key 惰性重建；换 session 时先建 context 再建 compactor，并把 prefix/thinking 同步给 compactor。
- C3（`pkg/agent/llm_stream.go:42-49`, `pkg/compact/compact.go:763-774`）：能力过滤（如去图片）在两条请求路径中同序执行，之后才插 prefix，避免 ask/summary 与正常 turn 分叉。
- C4（`pkg/agent/llm_prefix_cache.go:34-80`, `:87-134`）：每个 `llm_call` span 记录 `prefix_cache_hit/reason/diverge_index`，miss 另有 `llm_prefix_cache_check` 事件；这是可观测硬约束而非文档中的设想。
- C5（`pkg/agent/loop_state.go:154-170`）：compaction 后主动清 fingerprint（记为已知 reset），并立即种新 canary。
- C6（`pkg/compact/compact.go:743-788`, `pkg/compact/compact_summary.go:20-35`）：askLLM 与 GenerateSummary 共用 `buildCacheFriendlyLLMContext`：同 system/tools/thinking/sessionID，只在尾部追加 ask 或 summary 指令。
- C7（`pkg/compact/canary.go:25-42`, `pkg/compact/compact.go:490,834-850`）：canary 是持久化 user 消息并追加到历史末尾；canary **指令**拼在 trailing ask 文本开头（不是另发消息），askLLM 只读历史不改；下次 compaction 统一清除。
- C8（`pkg/compact/compact_tools.go:53-92`, `:157-193`）：用 `AgentVisible=false` 软删除旧 tool_result，并同步剔除 assistant 中孤立 tool_call，避免 API 拒绝。
- C9（`pkg/agent/tool_output.go:54-99`, `pkg/agent/tool_exec.go:256-257`）：超长 tool output 先截断并落盘到 session/toolout，marker 给 `read` 路径；截断发生在 toolResult 生成时，之后历史不再变。
- C10（`pkg/compact/idle.go:8-45`, `pkg/app/idle_compact.go:29-43`）：idle compaction 在 anthropic/openai/zai 的 5 分钟 TTL 前 5s 触发；deepseek 等 TTL 未知或很长的 provider 禁用。
- C11（`pkg/agent/llm_stream.go:52-63`, `pkg/compact/compact.go:336-339`）：非 reasoning 模型把 thinking 指令追加到 system prompt；compactor 同步 thinkingLevel，否则 ask 会落进不同 cache partition。
- C12（`pkg/tools/registry.go:24-30`）：`Registry.All()` 遍历 map 不排序；工具定义集合不变，但单独重建 context 时 schema 顺序可能变，进而改变 tools hash。
- C13（`pkg/agent/tool_call_normalize.go:119-125`）：ID 缺失时合成 `tool_<UnixNano>_<seq>`，写入持久化 Content；不是每轮重新生成。
- C14（`pkg/agent/llm_stream.go:276`, `pkg/agent/tool_tag_parser.go:140`）：最终 thinking 与 XML tag 解析均原地替换消息内容，不追加新消息。
- C15（`pkg/context/agent_state.go:52-58`）：跨 provider 缓存指纹只保存在 `AgentState`，compaction 显式 reset；session resume 不复用上一进程指纹。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1 | 逐请求 system/tools/消息指纹与 miss 原因（`pkg/agent/llm_prefix_cache.go:34-134`） | 未实现；`modules/agent/loop.ta:824-825` 直接构造 `LLMRequest` 发送 | 缺失 |
| D2 | runtime_state 冻结成持久化 user 消息（`pkg/agent/loop.go:153-160`） | `src/deps.ta:1655` 的 `ctx_build` 是恒等函数；无 runtime_state 消息 | 缺失 |
| C1 | skills + AGENTS.md 单条 user prefix（`pkg/app/rpc_helpers.go:59-81`） | 规则写在 `docs/modules/06-agent.md:102`，真实装配仍是恒等 `ctx_build`；只在 `tests/fake_agent.ta:642-644` 注入 | 缺失 |
| C2 | prefix 按 session+cwd 冻结、compactor 同步（`pkg/app/rpc_helpers.go:46-56`） | 未实现；`src/deps.ta:1624` 只用启动时 system prompt | 缺失 |
| D6 | compaction 重建历史（`pkg/compact/compact.go:495-505`） | 同为 summary + recent 重建（`modules/context/compact.ta:339-346`） | 一致 |
| D10 | cwd 只在 runtime_state，不在 system prompt（`pkg/prompt/builder.go:170-180`） | system prompt 来自 role/override（`src/deps.ta:1555-1558`），无 cwd 注入 | 一致 |
| C6 | ask/summary 与正常 turn 同 system/tools/thinking/prefix，只追加尾部指令（`pkg/compact/compact.go:743-788`） | `src/deps.ta:788-794` 的 ask/summary 都是 `Err(...)` stub；`modules/context/compact.ta:310-312` 摘要只发 prompt + 过滤消息 | 缺失 |
| C7 | canary 尾部持久化 + ask 只读（`pkg/compact/canary.go:25-42`） | 未实现；`modules/context/compact.ta:14-15` 只有固定 ASK_HEAD/TAIL | 缺失 |
| D11 | runtime snapshot 仅身份信息（`pkg/agent/llm_stream.go:494-517`） | 未实现；`modules/context/types.ta:17-20` 的 Message 无 kind/metadata 字段 | 缺失 |
| D12 | tool output 原地截断 + 全文落盘（`pkg/agent/tool_output.go:54-99`） | 只截断不落盘（`modules/tools/exec.ta:36-47,100-101,233`） | 行为不同 |
| C8 | compaction 用 visibility 软删除 tool_result（`pkg/compact/compact_tools.go:53-92`） | `modules/context/messages.ta:67-73` 能过滤 visible:false，但 `modules/context/compact.ta:339-346` 未做软删除归档 | 缺失 |
| C10 | provider TTL 前 5s idle compaction（`pkg/compact/idle.go:8-45`） | `modules/context/idle.ta:10-36` 有同数值/TTL 表，但真实装配未接线，只在 `tests/context_test.ta:364` 等测试中使用 | 缺失 |
| C12 | 工具集合静态但 `Registry.All()` 顺序不稳（`pkg/tools/registry.go:24-30`） | `modules/agent/loop.ta:824-825` 用 `tool_specs` 列表；`src/deps.ta:1625-1632` 由 specs 顺序生成，无 map 迭代 | 行为不同 |
| D19 | cached token 上报 + TUI 显示（`pkg/app/render.go:749-761`） | 未实现；`modules/llm/types.ta:64` 的 `Usage` 只有 inputTokens/outputTokens | 缺失 |
| D7/D18 | 双模式配置（`cache.mode`、`persist_runtime_state`）（`pkg/app/rpc_config_handlers.go:179-195` 无此实现） | 未实现；`src/deps.ta:1555-1558` 仅解析 system prompt override | 缺失 |
| C5 | compaction reset 指纹（`pkg/agent/loop_state.go:154-157`） | 无指纹可 reset；未实现 | 缺失 |

## E. 建议

- D1/C4：**纳入设计** — 把「请求指纹只按 system/tools/消息逐条前缀比较」作为 ai6 可观测不变量与 trace 向量。
- D3/D4/D5/C13/C14：**纳入设计** — 这些是已实现的缓存安全事实：timestamp 不序列化、ID 稳定、recovery 持久化、原地替换。
- D9/D10/C1/C2：**修正后纳入** — 改成「user role 的冻结快照 + 单条 skills/AGENTS prefix，按 session+cwd 冻结」；去掉文档中的 `kind: runtime_state` / `UserVisible=false` 字面值。
- C6/C7/D23：**修正后纳入** — ask/summary 复用正常 turn 前缀并把新指令放尾部；canary 追加后只读，compaction 清理时必须匹配实际 Kind。
- C8/C9：**纳入设计** — 软删除而不是真删历史、截断在 toolResult 生成前完成，是避免前缀重写的具体机制。
- C10：**纳入设计** — idle compaction 的 TTL−5s 与 provider 白名单应作为性能约束写死，别只写成通用 compaction 规则。
- D6/D13/D14/D16/D17/D18/D21/D22/D24/D25：**只作背景** — archive 中的双模式/四工具/策略接口/evolve axis 均未实现，不得写成现行行为。
- D11/D12（skill 固定部分）：**丢弃或改写** — 200-400 token 快照与实际不符；「skill index 进程启动后固定」应改为「prefix 按 session+cwd 冻结，重建会推进 rotation」。

## F. 需要用户拍板的问题

1. ai6 是否把「system 稳定 + prefix 冻结 + 可见消息纯尾部追加」写成硬不变量，并让 `ctx_build` 的真实装配（当前是恒等函数）承担它？
2. runtime_state 是否必须像原版当前代码那样冻结成持久化 user 消息、内容只含身份信息；Kind 采用原版实际值 `runtimeState` 还是文档字面值 `runtime_state`？
3. compaction 的 ask/summary 是否必须与正常 turn 共用同一 system/tools/thinking/prefix、只在尾部追加指令；在真实 LLM 调用接通前是否算未完成？
4. ai6 是否照搬原版做法：canary 消息追加历史尾部、canary 指令拼在 trailing ask 文本开头（`pkg/compact/compact.go:841-849`），ask 只读历史、下次 compaction 才清理？
5. truncate / compact 造成的已知 cache miss 是否接受，还是把 visibility 软删除和阈值计算排除 runtime_state 升级为硬不变量？