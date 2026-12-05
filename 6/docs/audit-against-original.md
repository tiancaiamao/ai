STATUS: SUCCESS

# ai6 模块文档 vs 原始 ai 设计文档对照审计（只读）

审计对象：`/Users/genius/project/ai6/docs/design.md`、`docs/modules/README.md`、`01-config.md` 至 `09-test-harness.md`。
对照对象：`/Users/genius/project/ai/docs/` 下 architecture / context-management / session-format / test-strategy / ai-agent-control / rpc-protocol / role-design / skill-progressive-disclosure / agent-harness-* / adr/001-004；必要时只读核对 `/Users/genius/project/ai/pkg/` 锚点。
范围约束：只写本文件；未修改任何既有文件/源码；未运行构建或测试；未派孙 agent。

判定口径：
- 对齐 = ai6 文档与原设计/源码锚点一致。
- 有意偏离 = 由用户指令或 ai6 设计明确声明的新取舍，不算缺陷，但需在 `tests/ORIGIN.md` 标来源。
- 有缺口 = 原设计有可观察行为，ai6 文档无规则/无向量。
- 有矛盾 = ai6 文档内部或与原设计冲突，且未声明为有意偏离。
- 锚点需复核 = ai6 引用的原文件名/数值/字段与仓库实际不符（即便结论可用，证据需换锚点）。

注意：原设计文档本身存在互相冲突处（`architecture.md:227` 的 bridge process vs `adr/003-tmux-subagent.md:19` 的 tmux；`architecture.md:148-149` 的 turn 末压缩 vs `context-management.md:204` 的 Pre-LLM check；`loop_characterization_test.go:189-193` 的每 LLM 调用一个 turn_end vs `architecture.md:148` 的 loop 后一次）。下文分别标注，不把原文档内部冲突误判为 ai6 单方错误。

## 一、9 篇逐篇结论

| 文档 | 结论 | 主要依据 | 一句话 |
|---|---|---|---|
| 01-config | 有缺口 + 有矛盾 | `:64,67,49` vs `skill-progressive-disclosure.md:5-8,146-177`；`role-design.md:125,211,235`；`pkg/llm/client.go:34-41` | skill 索引/统计与 provider api 字符串不兼容；role 缺失策略与原设计相反。 |
| 02-llm | 对齐为主 + 锚点需复核 | `:71-72,97` vs `pkg/agent/llm_retry.go:15-17`；`context-management.md:207-208` | 6 种事件与错误分类对齐，但重试默认值写错，且缺 context-length 恢复出口。 |
| 03-tools | 有矛盾 + 锚点需复核 | `:66,84,121` vs `pkg/middlewares/destructive_guard.go:12-25,49-79` | destructive guard 的语义被写反（原版是 AfterTool 追加警告，不是执行前拒绝）。 |
| 04-session | 有意偏离 + 文档计数错误 | `:42-49,72,124` vs `session-format.md:7-10,151-183` | 新 WAL 格式是有意不兼容；向量表 11 条但 done 判据写 10 条。 |
| 05-context | 有缺口 + 锚点需复核 | `:59-60,5,129` vs `pkg/compact/compact.go:59-99`、`token_estimation.go:9-18,61-99`、`context-management.md:216-263` | 阈值/token 估算与原版数值和算法不符；idle compaction 完全缺失。 |
| 06-agent | 对齐（双层为有意偏离） + 有缺口 | `:5,59-64,93,100,94,95,125` vs `design.md:239-284`、`architecture.md:141-149` | 双层 loop 与用户指令一致；context-length 恢复无规则/无向量；压缩触发点与 design.md 表述冲突。 |
| 07-ctl-subagent | 有矛盾 + 有缺口 | `:27-34,70,38,74,78,125,136` vs `design.md:256-259`、`cmd/ai/usage.go:52-63` | 控制协议形状与 design.md 自相矛盾；timeout 类型/flag 覆盖不全；R7.12 无专属向量。 |
| 08-trace | 对齐结论不成立（W11-3a 已修核心层） | `:25-32,56,61-64,108` vs `pkg/traceevent/config.go:33-117`、`slog_bridge.go:26-38`、`perfetto.go:66-108`、`client.go:157-163` | 审计（.pge/investigate-W11-trace.md）发现：事件开关未接生产 emit、log 桥缺失、llm_request_json 误为 C/event、compaction 即时事件 phase 小写、perfetto 缺 cat/dur/s；核心层 5 项已在 W11-3a 修复（规则 R8.11-R8.14，偏离登记 tests/ORIGIN.md W11-3a），emit 点层（A3-A8、B4、log info/error sink）留给 W11-3b。 |
| 09-test-harness | 框架对齐 + 计数矛盾 | `:61,73,100,127` vs `design.md:405,417` | 来源追踪纪律正确，`TestStream` 锚点有效；L2 向量数与 06 文档不一致；ORIGIN 尚未创建（DRAFT 门下预期）。 |

## 二、逐项对照表

| ai6 文档:行号 | 原设计文档:行号 | 结论 | 短引文 | 最小修正 |
|---|---|---|---|---|
| `design.md:20` | `skill-progressive-disclosure.md:26-27`; `adr/004-agents-instruction-loading.md:23-32` | 有缺口 | 成功标准要求「现有 prompt/role/skill 资产继续可用」，但原版把 skills 与 AGENTS.md 作为 per-turn user-role 前缀注入 | 补一条 agent 层规则：每轮 LLM 请求前注入 `<agent:skills>` + `<agent:instructions>`，system prompt 保持稳定；加对应 fake LLM 请求体向量 |
| `design.md:42` | `pkg/llm/types.go:186-227` | 对齐 | 6 种 `GetEventType()`：start/text_delta/thinking_delta/tool_call_delta/done/error | 保留；`02-llm.md:119` 锚点正确 |
| `design.md:43` | `pkg/config/config.go:74-77`; `pkg/agent/executor.go:29-32` | 有矛盾 | design 写「默认 10 并发、60s」，实际配置默认是 5/60 | 把「默认 10」改为「旧 executor 接受显式参数，当前 config 默认 5」；03 文档已写对，统一 design 表述 |
| `design.md:47,163` | `pkg/tools/multiedit.go:28` | 有矛盾 | design 工具名写 `multiedit`，源码 `Name()` 返回 `multi_edit` | design 两处统一为 `multi_edit`；03 工具表已正确 |
| `design.md:275-279`; `06-agent.md:59-64,93,100` | `architecture.md:141-148`; `loop_characterization_test.go:184-193` | 有意偏离 | ai6「内层不发 TurnEnd，外层恰好一个」；原版每 LLM 调用发 turn_end 且末尾有 agent_end | 不改行为；在 `tests/ORIGIN.md` 标「用户指令/AGENTS.md 委派」，避免被误认为原版等价 |
| `design.md:276` vs `06-agent.md:94` | `agent-harness-evolution.md:33-42`; `context-management.md:204` | 有矛盾 | design 写「每轮末」，06 写「每次新的 LLM 请求前」；原版循环顶部是 Pre-LLM check | design 改为「每次 LLM 请求前调用 ctx_decide」，与 06 和原版主路径一致 |
| `design.md:417` | `pkg/llm/client_test.go:16,65,114` | 对齐 | 锚点 `go test ./pkg/llm -run TestStream` 可匹配现存 `TestStreamLLM*` 测试 | 保留；建议在 ORIGIN 写明匹配的是 `TestStreamLLM*` 前缀 |
| `01-config.md:62`; `03-tools.md:70,122` | `pkg/config/config.go:74-77,69` | 对齐 | 5/60/10000 与原版当前 config 默认值一致 | 保留；design.md:43 的「10 并发」需同步修正 |
| `01-config.md:64` | `pkg/skill/skill.go:21-31`; `pkg/tools/find_skill.go:19-34` | 锚点需复核 | ai6 写「frontmatter 的 aliases/keywords/use_when/categories」；原版 frontmatter 只有 name/description/license/...，扩展字段在 `~/.ai/skill-index.json` | R1.7 改为只读 frontmatter 的 name/description/pinned 等；另加 R1.x 读 skill-index.json 的 aliases/keywords/use_when/categories |
| `01-config.md:67` | `role-design.md:120-125,208-213,235` | 有矛盾 | ai6「role 不存在 → WARN + 默认 role」；原版「不存在 → return error / 报错退出」 | 若保留新的降级策略，需在 ORIGIN 明确标「规格推导（ai6 可用性取舍）」；否则改为报错退出 |
| `01-config.md:5,66` | `role-design.md:124,213,237` | 有缺口 | 原版 role 目录下有 `skill-stats.json`，顶层与 role 模式分别统计 | 在 R1.9 或新增规则中写明 role 级 skill-stats 路径，并加向量 |
| `01-config.md:49`; `02-llm.md:65,101`; `design.md:486` | `pkg/llm/client.go:34-41`; `~/.ai/models.json` 实测值 | 有矛盾 | ai6 只认 `anthropic`；原版路由用 `anthropic-messages`、`openai-responses`、`openai-codex-responses` | R2.1 按原版字符串路由（至少补 `anthropic-messages` 与 `openai-codex-responses` 别名），否则现有 models.json 中 7 条会被错误当 OpenAI-compatible |
| `02-llm.md:72,96` | `pkg/agent/llm_retry.go:15-17,155-172` | 锚点需复核 | ai6「max_retries 默认 8」；原版 `defaultLLMMaxRetries=1`，rate limit=8，reasoning-content=2 | R2.8 改为按错误类型取默认次数，向量 `llm/error/rate-limit-exhaust` 保留 8，另加通用 api 错误默认 1 的向量 |
| `02-llm.md:71,97`; `06-agent.md:95,125` | `context-management.md:14-19,207-208`; `pkg/agent/loop.go:223-227`; `pkg/agent/loop_state.go:13` | 有缺口 | 原版 context-length 错误触发 Force Compact，且每 session 最多 1 次；ai6 直接发 `Error(context_length)` | 在 llm 规则里保留裸错误事件；在 agent/context 增 R：收到 context_length → compactOnce → 重试一次，加 `agent/context-limit-recovery` 向量 |
| `02-llm.md:119` | `pkg/llm/types.go:186-227` | 对齐 | 6 种事件名与字段来源准确 | 保留 |
| `03-tools.md:57` | `pkg/tools/multiedit.go:28` | 对齐 | 工具名 `multi_edit` 与原版 `Name()` 一致 | 保留；仅需修 design.md:47,163 |
| `03-tools.md:66,84,121`; `design.md:128,466` | `pkg/middlewares/destructive_guard.go:12-25,49-79`; `agent-harness-evolution.md:178,239-243` | 有矛盾 | ai6「执行子进程前拒绝，ok:false」；原版是 AfterTool 扫描工具**输出文本**、追加警告且保留原输出 | 二选一并写清：若要原版语义，改为 AfterTool hook + 保留输出；若保留执行前拒绝，在 ORIGIN 标「新安全策略，非原版等价」并改名避免同名误导 |
| `03-tools.md:60,74` | `skill-progressive-disclosure.md:146-177`; `pkg/tools/find_skill.go:19-34,82-100` | 有缺口 | 原版 query 搜索读 `~/.ai/skill-index.json`；ai6 只读「config 提供的 skill 列表」 | R3.10 改为读索引文件，保留字段名 `aliases/keywords/use_when/categories`；向量增加一份假 index.json |
| `03-tools.md:53,65` | `pkg/tools/bash.go:69-72,101-103` | 对齐 | `/bin/sh`、timeout 秒、默认 120、0=无限、上限 14400 均一致 | 保留 |
| `03-tools.md:68` | `pkg/truncate/truncate.go:115,154-155` | 有意偏离 | 截断标记 ai6 为 `[truncated, N chars omitted]`，原版为 `…N tokens truncated…` | 保留新标记；ORIGIN 标「规格推导（ai6 契约层）」，不要把它当原版差分向量 |
| `03-tools.md:81-96` vs `:127` | `09-test-harness.md:61` | 有矛盾 | 向量表 16 条，done 判据写 14 条 PASS | done 改为「16 个向量」或删去 2 条并同步规则覆盖表 |
| `04-session.md:42-49,72` | `session-format.md:7-10`; 用户指示（design.md:29） | 有意偏离 | 新 seq+type+ts+payload JSONL，隔离 `~/.ai6/`；原版是 parentId 树 + leafID | 保留；ORIGIN 标「用户明确不兼容旧 session」 |
| `04-session.md:55,80` | `session-format.md:153,173-183` | 对齐 | append-only + 外部快照 + 压缩后旧消息不可召回的思想一致 | 保留；summary 作为 synthetic user 消息见 `05-context.md:67` |
| `04-session.md:70` | `architecture.md:151`（仅「Checkpoint」一词） | 有缺口 | 「每 N 条 entry（默认100）写快照」在 session-format.md 无对应规则或默认值 | 若为新设计，在 ORIGIN 标「规格推导」；若对齐原版，锚点改为原版 snapshot-on-compaction 语义 |
| `04-session.md:86-99` vs `:124` | `09-test-harness.md:61` | 有矛盾 | 表中 11 个向量，done 写 10 个 | done 改为 11 |
| `05-context.md:59` | `context-management.md:174-183`; `pkg/context/token_estimation.go:9-18,61-99` | 锚点需复核 | ai6 `ceil(utf8 bytes/4)`；原版总估算是 `total/4`（floor），含 tool schema、图片约 1200 token，并有 usage 优先路径 | R5.1 改为显式新估算公式并在 ORIGIN 标「确定性简化，非原版等价」；若要对齐原版则补 tool schema/图片/usage 项 |
| `05-context.md:60` | `pkg/compact/compact.go:59-99` | 锚点需复核 | ai6「contextWindow≥128000 → soft=80k, hard=200k, tier=120k/160k」；原版 ≥800k 才是 80k/200k 且 tier=100k/120k，200k 窗口是 50k/150k、tier=70k/100k | 按 `DefaultLLMDecideConfig` 三档重写 R5.2；向量 `context/decide/tiers` 同步更新期望 |
| `05-context.md:65` | `context-management.md:83-85` | 对齐 | LLM 回答 yes 压缩、no 跳过、error fallback 压缩一致 | 保留 |
| `05-context.md:66-68` | `context-management.md:121-146`; `session-format.md:175-183` | 对齐 | keepRecent、配对修复、summary 作为 user 消息均可在原版锚定 | 保留 |
| `05-context.md:5,57-71` | `context-management.md:216-263` | 有缺口 | 原版第三个触发器 idle/off-cache compaction（agent_end 后定时、TTL−5s、epoch 防竞态、可 opt-out）在 ai6 全无 | 新增 R5.x + 向量：agent_end 后按 provider TTL 定时，用户输入取消/等待，token 达 soft 且 autoCompactionEnabled 才压缩 |
| `05-context.md:85-99` vs `:129` | `09-test-harness.md:61` | 有矛盾 | 表中 15 个向量，done 写 14 个 | done 改为 15 |
| `06-agent.md:5,59-64,93,100` | `AGENTS.md` 双层纪律; `design.md:239-284` | 对齐 | 内层不发 TurnEnd、外层恰好一次、maxTurns 计内层工具回合 | 保留；与原版 turn_end 粒度差异单列「有意偏离」 |
| `06-agent.md:94` | `agent-harness-evolution.md:33-42`; `context-management.md:204` | 对齐（design.md 冲突） | 每次 LLM 请求前 ctx_decide 与原版 loop 顶部 performCompaction 一致 | 保留 06；改 design.md:276 的「每轮末」 |
| `06-agent.md:95,125` | `context-management.md:207-208` | 有缺口 | 无 `llm/error/context-length` 对应的 agent 恢复向量 | 补 `agent/context-limit-recovery`：Force compact 一次后重试，第二次仍报错则 TurnEnd(error) |
| `06-agent.md:153` | `pkg/agent/llm_retry.go` | 锚点需复核 | 文件存在，但「重试在 LLM 层而不是 agent 层」与锚点位于 `pkg/agent/` 自相矛盾 | 改为「重试逻辑在 LLM 调用边界完成，agent 不自行重试」，避免包位置歧义 |
| `06-agent.md:115-128` | `09-test-harness.md:100` | 有矛盾 | 06 向量表 14 条；09 写「06-agent.md 的 13 个向量」 | 09 改为 14 |
| `07-ctl-subagent.md:27-34,70` | `design.md:256-259`; `rpc-protocol.md:35-66` | 有矛盾 | design 用 `{"id":n,"method":...}` + `result/error`；07 用无 id 的 `{"method":...}` + `error{message}` | 统一一种 JSONL envelope；建议保留 design 的 id/request-response 形状并把 07 的 CtlMsg 补 `id` 字段 |
| `07-ctl-subagent.md:29,38,74,92` | `cmd/ai/usage.go:52-63`; `ai-agent-control.md:74-75` | 有矛盾 | ai6 `timeout: Int`（秒）；原版 `--timeout <duration>`（2m，send 默认 4m），且有 `--summary`、`--output json`、`--since` | 把 timeout 改为 duration 字符串或明确声明整数秒为新协议；补 `--summary` 等现有 flag 的解析向量 |
| `07-ctl-subagent.md:78,125` | `09-test-harness.md:61` | 有缺口 | R7.12（socket 路径过长）只映射到 `registry-isolation`/`tmux-naming`，无长路径向量 | 增加 `ctl/socket-long-path`：超长 HOME + 短 hash 目录 + id-file 存真实 id |
| `07-ctl-subagent.md:90-106` vs `:136` | `09-test-harness.md:61` | 有矛盾 | 表中 15 个向量，done 写 14 个 | done 改为 15 |
| `07-ctl-subagent.md:62,74` | `ai-agent-control.md:146,162`; `adr/003-tmux-subagent.md:17-19` | 有意偏离 | 用 tmux 是按 ADR003/用户工作流（原 architecture.md:227 写 bridge process）；watch 退出信号从 agent_end 改为 TurnEnd | 保留；ORIGIN 写明「依 ADR003 + 用户日常工作流」，避免与 architecture D4 混用 |
| `07-ctl-subagent.md:7` | `rpc-protocol.md:21-31` | 有意偏离 | 明确不实现 ACP，只用自有 JSONL | 保留；design.md:28,469 已声明 deferred |
| `08-trace.md:25-32,56,61` | `pkg/traceevent/types.go:13-17,38-46`; `pkg/traceevent/handler.go:257` | 对齐 | Phase B/E/X/I/C、Category、Perfetto 文件名/结构一致 | 保留 |
| `08-trace.md:62` | `pkg/traceevent/*.go`（无 redact 实现） | 有意偏离 | 敏感字段 `<redacted>` 是 ai6 新增保护 | ORIGIN 标「规格推导（安全约束）」 |
| `08-trace.md:64,108` | `pkg/traceevent/types.go:16` | 有意偏离 | 原版有 `CategoryMetrics`；用户已划掉 metrics | 保留降级为 log 的规则；ORIGIN 注明来源为用户决定 |
| `09-test-harness.md:61,73,127` | `design.md:405,417-419` | 对齐 | id/module/source/normalize 必填、来源仅三类、禁止事后回填 | 保留 |
| `09-test-harness.md:48,68` | `pkg/llm/client_test.go:16,65,114` | 对齐 | `TestStream*` 测试确实存在，`GetEventType()` 锚点有效 | 保留 |
| `09-test-harness.md:100` | `06-agent.md:115-128` | 有矛盾 | 13 个 vs 14 个向量 | 统一为 14 |
| `09-test-harness.md:23` | `docs/` 目录现状 | 有缺口（DRAFT 门下预期） | `tests/ORIGIN.md` 尚未创建，`tests/` 目录也不存在 | 不改现状；实现门解除后的第一步按 design.md:497 建 ORIGIN 骨架 |

## 三、高优先级问题（≤10，按修复优先级）

1. **现有 models.json 的 api 字符串会被误路由（P0）**。
   证据：`01-config.md:63,49` 承诺兼容；`02-llm.md:65,101` 只认 `anthropic`；`pkg/llm/client.go:34-41` 实际分支是 `anthropic-messages` / `openai-responses` / `openai-codex-responses`；现有 `~/.ai/models.json` 中 6 条 `anthropic-messages`、1 条 `openai-codex-responses` 会被 R2.1 当未知 api 走 OpenAI-compatible + WARN。
   修正：R2.1 按原版字符串分派，至少增加 `anthropic-messages` 和 `openai-codex-responses` 别名；为每种 api 加一个 request-body 向量。

2. **skills / AGENTS.md 的 per-turn 注入路径缺失（P0）**。
   证据：`design.md:20,267,468` 把 skills 放进 system prompt 构造；`skill-progressive-disclosure.md:26-27,67-69` 明确 skills 用 per-turn user-role message、system prompt 保持稳定、top 7；`adr/004-agents-instruction-loading.md:23-32,54-65` 明确 AGENTS.md 每轮以 `<agent:instructions>` 用户消息注入、precedence 为 system > AGENTS.md > user；ai6 全部文档无此规则。
   修正：agent 层新增 R6.x「每轮 LLM 前按 order = system, AGENTS.md, skills, user 构造 messages」，并在 `fake_llm_requests.jsonl` 向量里断言 `<agent:instructions>` 与 `<agent:skills>` 的位置。

3. **context-limit recovery 缺失（P0）**。
   证据：`context-management.md:14-19,207-208` + `pkg/agent/loop.go:223-227` + `pkg/agent/loop_state.go:13`：API 报 context length 时 Force Compact，每 session 最多 1 次；ai6 `02-llm.md:97` 与 `06-agent.md:95,125` 直接终止 turn。
   修正：新增 `agent/context-limit-recovery` 向量：第一次 context_length → compact entry → 同样请求重试成功 → TurnEnd(done)；第二次仍失败才 TurnEnd(error)。

4. **idle（off-cache）compaction 缺失（P1）**。
   证据：`context-management.md:216-263` 定义 agent_end 后 `TTL−5s` 定时、用户输入取消/等待、epoch 防竞态、`autoCompactionEnabled` opt-out；ai6 全文只出现一次 "cache-friendly"（`05-context.md:65`），无 idle 规则。
   修正：新增 R5.x + 向量覆盖「定时触发 / 用户输入取消 / opt-out / provider TTL=0 不触发」。

5. **压缩阈值与 token 估算锚点失效（P1）**。
   证据：`05-context.md:59-60` 的 `ceil(bytes/4)` 与 tier=120k/160k，对比 `pkg/context/token_estimation.go:9-18,61-99`（floor、含 tools schema、图片 4800 chars）与 `pkg/compact/compact.go:59-99`（≥800k 才 80k/200k/100k/120k；其他窗口按 25/35/50/75% 计算）。
   修正：按源码三档重写 R5.2；R5.1 若坚持确定性简化，必须在 ORIGIN 标「规格推导」并改掉「与原版对齐」的措辞。

6. **destructive guard 语义被写反（P0 安全相关）**。
   证据：`03-tools.md:66,84,121`、`design.md:128,466` 说执行前拒绝；`pkg/middlewares/destructive_guard.go:12-25,49-79` 明确是 AfterTool 扫描 bash 输出文本、追加警告、保留原内容；`agent-harness-evolution.md:239-243` 是对应验收向量。
   修正：明确选择一种语义并落到向量；若保留执行前拒绝，改名（如 `pre_exec_guard`）并在 ORIGIN 标「非原版等价」，不能继续引用 `destructive_guard.go` 作锚点。

7. **控制协议 envelope 在 ai6 内部自相矛盾（P1）**。
   证据：`design.md:256-259` 用 `id + method + result/error`；`07-ctl-subagent.md:27-34,70` 用无 id 的 CtlMsg 与 `{"method":"error","params":{"message":...}}`。
   修正：固定一种形状并同步 design/07/向量；若沿用 JSON-RPC 风格，给 CtlMsg 加 `id: Int`，错误响应改为 `{"id":n,"error":{"code","message"}}`。

8. **CLI flag 契约与现有 CLI 不兼容（P1）**。
   证据：`07-ctl-subagent.md:29,38,74` 把 timeout 定为整数秒；`cmd/ai/usage.go:52-63` 是 duration（`--follow --timeout 2m`、send 默认 4m），还包含 `--summary`；`ai-agent-control.md:74-75` 还有 `--output json`、`--since`。
   修正：改 `timeout` 为 duration 字符串或在文档显著位置声明新协议；补 `--summary`/`--output`/`--since` 的解析（至少显式「不解析」），并加 `ctl/flags` 向量断言。

9. **向量覆盖与 done 判据系统性不一致，破坏证据门（P1）**。
   证据：01 表 8 条/done 7；03 表 16/done 14；04 表 11/done 10；05 表 15/done 14；07 表 15/done 14；09 写 06 为 13 条而 06 表 14 条；R7.12 无专属向量。
   修正：以向量表为准统一所有 done 数字；给 R7.12 补 `ctl/socket-long-path`；在 `make test` 增加「规则 ↔ 向量 ↔ ORIGIN」双向计数校验（09 已有条款但需落到命令）。

10. **主设计文档对原版的几处事实性描述有误（P2，易误导后续实现）**。
    证据：`design.md:43` 默认并发 10（实际 config 5）；`design.md:47,163` 工具名 `multiedit`（实际 `multi_edit`）；`design.md:276` 压缩时机「每轮末」与 `06-agent.md:94` 及原版 Pre-LLM 检查冲突；`02-llm.md:122` 写 `pkg/llm/llm_retry.go` 的实际位置是 `pkg/agent/llm_retry.go`（可保留，但建议直接写正确路径）。
    修正：逐条按上表改字；这些是文档事实修正，不涉及实现变更。

## 四、确认无误项

1. `LLMEvent` 六种事件名、无独立 `usage/end` 事件：`design.md:42` ↔ `pkg/llm/types.go:186-227`。
2. `bash` 参数与超时单位/上限：`03-tools.md:53,65` ↔ `pkg/tools/bash.go:69-72,101-103`。
3. `edit` 的 `oldText` 为空/多处匹配拒绝并给位置：`03-tools.md:72,87` ↔ `pkg/tools/edit.go:64-95,514-533`（ai6 只做精确匹配是 D4 已声明的取舍）。
4. `find_skill` 工具名与 query/load/name 参数形状：`03-tools.md:60,74` ↔ `pkg/tools/find_skill.go:71-100`（仅索引来源需补，见 HP2 同行）。
5. ask-LLM 的 yes/no/fallback 语义：`05-context.md:65` ↔ `context-management.md:81-85`。
6. 工具调用配对修复与 summary 作为 synthetic user 消息：`05-context.md:67-68` ↔ `context-management.md:121-146`、`session-format.md:175-183`、`pkg/session/entries.go:28-29,91`。
7. trace 的 Phase/Category/Perfetto 输出结构：`08-trace.md:25-32,56,61` ↔ `pkg/traceevent/types.go:13-17,38-46`、`handler.go:257`。
8. session 的 append-only + 外部快照 + 压缩后不可召回思想：`04-session.md:42-55,80` ↔ `session-format.md:7-10,151-173`（格式不兼容是用户明确要求）。
9. subagent 并发上限 5、tmux 隔离与按 run 清理：`07-ctl-subagent.md:56,62,75,77` ↔ `adr/003-tmux-subagent.md:17-19,145-157` 与用户日常工作流。
10. `09-test-harness.md` 的来源三分类、`source` 必填、禁止事后回填：`09-test-harness.md:61,73,115` ↔ `design.md:401-405`。

## 五、有意偏离清单（不算缺口，但必须写进 ORIGIN 来源）

- 双层 loop：内层不发 TurnEnd、外层恰好一个 `TurnEnd(reason)`，与原版每次 LLM 调用一个 turn_end + agent_end 不同（用户指令；`AGENTS.md` 架构纪律）。
- 其余偏离见上文表格；未列出的拿不准项一律回到原版行为（用户确立的默认原则）。
- session 新 WAL 格式 + `~/.ai6/` 隔离，不读旧 `~/.ai/sessions/`（用户明确不兼容）。
- 自有最小 JSONL 控制协议，不实现 ACP/TUI（design.md 非目标）。
- watch `--follow` 以 `TurnEnd` 而非原版 `agent_end` 为退出信号；tmux 命名 `agent-$RUN_ID-<slug>` 而非 ADR003 的 `subagent_<timestamp>_<hash>`（用户日常工作流）。
- metrics 类别裁剪为 log；trace redaction 为新增保护。
- 工具截断标记、精确匹配 edit（不做原版 fuzzy fallback）、默认 role 降级策略：均需在 ORIGIN 标「规格推导」。

审计结束；除本文件外未写入任何内容。

## 六、修复记录（主 agent 后续处理）

- 已修：`design.md` 并发事实、`multi_edit` 名、压缩触发点、per-turn 注入顺序、D4 守卫语义。
- 已修：`02-llm` api 别名与重试上限/锚点；`03-tools` 曾改为 `pre_exec_guard`（五轮按原版原则回退为 AfterTool 警告）；`05-context` 标注阈值偏离（idle compaction 随后二轮改为实现，四轮阈值回原版）；`06-agent` 新增注入顺序与 context-length 恢复规则/向量；`07` 统一协议 envelope、timeout 改 duration、补 socket-long-path 向量；`01/03/04/05/07/09` done 计数对齐。
- 已修（二轮）：`05-context` 按用户选择采用原版 idle compaction 语义（R5.11–R5.15 + 5 向量）；`07` 增加 `set_config` 控制消息与 opt-out 向量；`design.md` 增加 D6、数据流与 P0 Feature 5 场景；`06-agent` 明确 timer/epoch 归属。
- 已修（三轮）：`maxTurns` 默认改为 0 = 不限（与原版一致），新增 `agent/max-turns-unlimited` 向量；用户确立默认原则「拿不准以原版为准」，已写入 `AGENTS.md` 与 `design.md`。
- 已修（四轮）：按用户确立的「拿不准以原版为准」原则，`05-context` 的 token 估算公式与阈值改回原版（`EstimateTokens` / `DefaultLLMDecideConfig`），补 `context/tokens/tools-and-image` 向量并更新分层向量数值。
- 已修（五轮）：按同一原则回退自挑偏离——`03-tools` 危险守卫改回原版 AfterTool 追加警告、截断标记改回 `…N tokens truncated…`；`01-config` role 缺失改为报错退出；`08-trace` 移除新增 redaction（字段原样写，降低保护但与原版一致）。
- 未改（留待用户确认或设计批准后）：session 旧格式兼容、ACP/TUI、metrics 裁剪；`tests/ORIGIN.md` 按硬门尚未创建。
- 校验：`python3 /tmp/check_ai6_docs.py` → PASS（规则 → 覆盖 → 向量数一致）。

DONE
