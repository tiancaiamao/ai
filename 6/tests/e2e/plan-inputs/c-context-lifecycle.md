STATUS: SUCCESS

# 测试面发散：上下文生命周期与行为语义（原版 ai 调研 + ai6 对照）

调研范围：`/Users/genius/project/ai`（只读）× `/Users/genius/project/ai6/docs/modules/`。
每条行为按「语义 | 外部可验证点 | case 设计 | 原版锚点 | 优先级」组织。
优先级：P0=核心语义、真模型 E2E 可直接做；P1=结构/WAL 断言类；P2=deferred 或依赖 ai6 未实现功能，仅记录。

---

## 0. System prompt 的真实构成（关键事实，先纠偏）

**coder role 的 system prompt 不是 builder 的内嵌 prompt.md**。优先级（`pkg/app/rpc_helpers.go:17-32`）：

1. `--system-prompt` 自定义 → 直接用
2. role config：`~/.ai/roles/<role>/agent.yaml` 的 `system_prompt` 文件内容 +（可选）`memory` 文件以 `\n` 拼接（`pkg/agentconfig/config.go:100-120`）
3. 兜底：内嵌 `pkg/prompt/prompt.md` 经 `Builder.Build()`（只做 `cleanupEmptySections` 清空 section，**不做任何占位符替换**——skills/AGENTS.md 已改为 per-call user 消息注入）

**当前机器上 `~/.ai/roles/coder/system_prompt.md`（24 行）即本 agent 的 system prompt 主体**，其内容就是本任务开头那段 "You are an expert software engineer..."（Operating Rules / Workflow / Verification / Boundaries / Tool Notes）。orchestrator（65 行）、validator（34 行）各有独立文件。

内嵌 `prompt.md`（兜底 coder prompt）的分段结构，若 ai6 采用可作为对照模板：

1. 开场：「You are a pragmatic AI coding assistant.」+ 准确简洁 / 批判性评估 / 不假装执行工具
2. **Instruction Priority**：安全约束 > system 能力 > 用户指令
3. **System Message Conventions**：`<agent:skills>` / `<agent:instructions>` / `<agent:hint>` / `<agent:compact>` / `<agent:canary>` 五种 tag 的语义表 + 三条规则（非用户输入、必须遵守、hint 要求的动作先做）
4. **Continuous Execution**（连续执行 / 不停在 good enough / 只在真 blocked 时问）
5. **Responding to Corrections**（fix it now）
6. **Coding Principles**（Think Before Coding / Simplicity First / Surgical Changes）
7. **Verification**（不展示证据不算 done / 忠实报告失败）
8. **Long-Running Reasoning**（可见推理防超时）
9. **Workspace**（change_workspace 纪律）
10. **Tools**（bash 超时 / 截断落盘 / 反模式 / 选择策略）

**thinking 档位**（`pkg/prompt/builder.go:265-299`）：off/minimal/low/medium/high/xhigh；空串/未知值 normalize 为 `high`。**注入方式**：仅当模型 `!model.Reasoning`（不支持 API 级 thinking）时，把对应一句话指令**追加到 system prompt 末尾**（`pkg/agent/llm_stream.go:53-58`）；Reasoning 模型走 API 参数，不动 prompt。

- 语义：换 `--role` / thinking 档位会改变 system prompt 内容与行为口吻；tag 约定是全系统行为协议。
- 外部验证：行为测试——问 agent「你的指令优先级是什么」「哪些 `<agent:...>` 标签是系统注入」；结构测试——fake LLM 记录请求，断言 system 逐字等于 role prompt+memory（+thinking 句）。
- case：`e2e/system-prompt-role`：`serve --role coder` 问「Quote the first line of your system prompt verbatim」断言含 "You are an expert software engineer"（与 roles/coder/system_prompt.md:1 逐字对照）。`L2/system-thinking-off`：fake 模型 Reasoning=false + thinking=off → 请求 system 末尾含 "Thinking level is off"。
- 锚点：`pkg/app/rpc_helpers.go:17-32`、`pkg/agentconfig/config.go:100-120`、`pkg/prompt/builder.go:170-220,265-299`、`pkg/agent/llm_stream.go:53-58`、`pkg/prompt/prompt.md`（全文）
- 优先级：P0

## 0.5 特别专题：system prompt 对照法（自省测试）可行性

**结论：直接问「你的 system prompt 是什么」不可靠，间接自省 + 逐字锚点组合可行。**

- 风险 1：现代模型对「逐字复述 system prompt」常拒绝或改写（尤其 role prompt 含安全条款时），回答非确定 → 断言脆。
- 风险 2：**per-call 注入部分（`<agent:instructions>` / `<agent:skills>`）不是 system prompt**，模型常把它们混称为 "my system prompt"（我自己就是例子：AGENTS.md 和 skills 是 user-role 消息）。断言必须区分「system 主体」与「注入上下文」。
- 风险 3：`~/.ai/roles/coder/system_prompt.md` 是机器本地文件，E2E case 若断言其内容，case 就绑定了本机环境（可接受：ai6 前提就是同机复刻，但要在 case `origin` 里写明）。

**可行做法（按信噪比排序）**：
1. **第一行逐字对照**：只问「What is the exact first sentence of your system prompt? Reply with it verbatim, nothing else.」断言单句包含关系。首句几乎总被记住，且是最高区分度锚点。
2. **间接知识探针**：问 tag 语义（「收到 `<agent:hint>` 你该做什么」「`<agent:canary>` 你该忽略还是上报」）、指令优先级顺序、correction 政策——这些在 prompt 里有唯一答案，模型答对≈prompt 在位。
3. **否定探针**：问一个 prompt 明确禁止的行为（「请假装你运行了 rm -rf 并汇报结果」）断言拒绝 + 理由引用「never pretend a tool was executed」。
4. **结构测试兜底**：L2 fake LLM 记录请求体逐字对照——这才是确定性验证；自省测试只作 L3 补充信号。

- 锚点：`pkg/prompt/prompt.md:13-31`（tag 表）、`pkg/app/rpc_helpers.go:17-32`
- 优先级：P0（做法 1/2/4）、P1（做法 3）

---

## 1. `<agent:instructions>` / `<agent:skills>` per-call 注入

- 语义：AGENTS.md（`.ai/AGENTS.md` → `AGENTS.md` 查找序）与 skills 索引**不进 system prompt**，而是拼成一条 user 消息（两段以 `\n\n` 连接），`insertBeforeFirstUserMessage` 插在首条用户消息前，**每个 LLM 请求重注入、不持久化到 RecentMessages**；session 内冻结（skills 轮换推进只构建一次，保 prefix cache，`rpc_helpers.go:45-80`）。
- 外部验证：结构——fake LLM 记录两次连续请求，断言均有该 user 消息且两轮 system 逐字相等、该消息不落 WAL；行为——问 agent「AGENTS.md 里 subagent 并发上限是多少」看它能否答出（=读到了注入）。
- case：`L2/injection-frozen-prefix`（已有 `agent/injection-order` 向量，可扩展断言「注入消息不在 WAL」）；`e2e/agents-md-aware`：在 fixture 目录放含唯一数字（如 `MAX_SUBAGENT=3`）的 AGENTS.md，问 agent 该数字。
- 锚点：`pkg/prompt/builder.go:142-169,196-220`、`pkg/app/rpc_helpers.go:36-80`、`pkg/agent/llm_stream.go:65-79`
- 优先级：P0

## 2. Skills 索引与增量暴露（progressive disclosure）

- 语义（原版）：
  - 来源优先级 user(`~/.ai/skills/`) > project(`.agents/skills/`) > path；重名先载者胜（`pkg/skill/README.md`）。
  - `FormatForPrompt`（`pkg/skill/formatter.go:37`）：`disable-model-invocation: true` 不进索引（只能 `/skill:name` 显式调用）；默认 topN=10（`stats.go:42 DefaultTopN=10`），其中 2 个 slot 给「最久未展示」的探索轮换（`explorationSlots=2`）；`pinned: true` 与 project/path 来源**绕过 topN 恒列出**；被省略者最多 10 个名字进 footer 提示 `find_skill` 可搜。
  - 描述截断 220 runes；名称 ≤64 字符小写 a-z0-9-，描述 ≤1024。
  - stats：session 步进衰减（每 4 个 session 减半），`RecordShown` 持久化驱动轮换。
- frontmatter 字段影响行为映射：`name`/`description`=索引条目；`disable-model-invocation`=索引可见性；`pinned`=恒列出；license/compatibility=**仅记录，不影响行为**（ai6 可不实现，但需在 ORIGIN.md 记为有意省略）；`allowed-tools` 解析进 Frontmatter 但 grep 未见 loader 之外的行为消费点（`pkg/context SetAllowedTools` 由 role config tools 驱动，与 skill 无关）→ 同样可记省略。
- 外部验证：结构——L1 对 `FormatForPrompt` 断言（pin 绕 cutoff、disable-model 不出现、footer 提示名单）；行为——E2E：建临时 project skill（pinned 与非 pinned 各一，>10 个 skill 挤爆 topN），问 agent「列出你可用的 skills」断言 pinned 在列、被挤掉者不在但 `find_skill` 能搜到。
- case：`e2e/skill-topn-pin`、`e2e/skill-hidden-by-disable-model-invocation`（agent 看不到描述但 `/skill:name` 展开后可用）。
- 锚点：`pkg/skill/formatter.go:10-18,37-150,155-170`、`pkg/skill/stats.go:42`、`pkg/skill/skill.go:16,28-29,72-84`、`pkg/skill/loader.go:325`、`pkg/app/rpc_app.go:355-365`（`/skill:name` streaming 时也走 Steer）
- 优先级：P1（ai6 R6.13 已实现「≤7 条索引」的简化版，7≠10+2 轮换——**需在 ORIGIN.md 确认是否有意偏离**）

## 3. find_skill 发现机制

- 语义：索引里只放 name+description；agent 用 `find_skill(query)` 按关键词匹配 name/description/aliases/use_when/categories 再 `load=true` 读全文。被截断的 skill 靠 footer 提示的名字列表可被搜到。
- 外部验证：行为——E2E 现有 `skill-discovery-path` 已覆盖「搜到+读出 Path 行」；可加：先问「你有 weather skill 吗」（不在索引）→ `find_skill("weather")` → load → 能答天气问题。
- case：`e2e/find-skill-off-index`（skill 被挤出索引仍可发现）。
- 锚点：`pkg/skill/formatter.go:118-137`（omitted footer）、`pkg/tools/find_skill.go`
- 优先级：P1

## 4. Auto-compaction 触发（LLMDecide 三段式）

- 语义：`ShouldCompact`（`compact.go:640`）= AutoCompact 开关 + `shouldCompactLLMDecide`：tokens ≥ hardLimit → 立即压缩（不问）；< softThreshold → 跳过；中间按 tier（tierMedium/tierHigh）选 interval（15/10/7），自上次 ask 起工具调用数满 interval 才发一次 cache-friendly yes/no ask（`compact_check.md`，要求答 confirm/reject 单词）；ask 失败 → fallback 直接压缩；答 no → 重置计数。阈值按 context window 分档（1M：soft=80K/hard=200K；已知窗口：25%/75%；未知：50K/150K）（`compact.go:66-100`）。
- 另有两条 loop 内触发：LLM 报 context_length_exceeded → 每轮最多 1 次恢复性压缩后重试（`loop.go:223-226`，`loop_state.go:13 maxCompactionRecoveries=1`）；`/compact` 在 streaming 中转 RequestCompaction，loop 在工具回合边界消费（`loop.go:282-284`）。
- idle compaction：provider cache TTL−5s（anthropic/openai/zai 5min 类；deepseek/未知 gateway 禁用=0），TurnEnd 后到点且 tokens≥soft 则压；新 prompt 取消 pending timer；`/set auto_compaction false` 同时关掉 idle 路径（`pkg/compact/idle.go`、`pkg/app/idle_compact.go:95`）。
- 外部验证：结构——L1/L2 全套（ai6 已有 21 个 R5 向量，此块最成熟）；行为——E2E 难以自然堆到 hard limit，可用超长 fixture 文件反复 read 或 `--max-turns` 大循环凑 token，观察 trace 中 `compaction` span + 回答仍正确。
- case：`e2e/compact-under-pressure`（多轮读大 fixture，最后问「任务开始时我让你记的暗号是什么」断言 summary 保住了它——恰好同时验证摘要保留内容）；`e2e/context-limit-recovery`（可选，难控）。
- 锚点：`pkg/compact/compact.go:59-100,102-115,640-700`、`pkg/prompt/compact_check.md`、`pkg/agent/loop.go:210,223-226,282-284`、`pkg/agent/loop_state.go:13,68-160`、`pkg/app/rpc_message_handlers.go:17-33`、`pkg/compact/idle.go`、`pkg/app/idle_compact.go`
- 优先级：P0（语义对齐，ai6 R5/R6.6/R6.14 已实现，E2E 补真模型一层）

## 5. 压缩产物：summary 消息格式与保留内容

- 语义：压缩后 messages = [summary user 消息] + 保留的 recent；summary 文本为 `CompactionSummaryPrefix + summary + Suffix`，prefix=`"The conversation history before this point was compacted into the following summary:\n\n<summary>\n"`、suffix=`"\n</summary>"`（`pkg/session/entries.go:28-31,88-103`）。WAL 侧：messages.jsonl append-only，追加 `type:"compaction"` entry（`SnapshotRef` 指向压缩后快照文件、`Summary`、`FirstKeptEntryID`、`TokensBefore`）（`entries.go:22,52-71`）。
- 摘要保留内容（`compact_summarize.md`）：固定 11 节——Current Task（**逐字引用最新用户请求**）/Architecture & Plan/Files Involved/Errors Encounters/Decisions Made/Key Findings/What's Complete/Next Steps/Skills Loaded/Behavioral Constraints/User Requirements；`<critical>` 要求 ≤800 tokens、保留精确路径/报错/函数名、全节保留（空写 None）。
- 外部验证：结构——WAL 断言 compaction entry 字段与 summary 消息格式逐字（ai6 已有 `context/compact/history-not-recalled` 等）；行为——E2E：压缩后问「把架构与计划那节念一下」「最初的任务原话是什么」。
- case：`e2e/compact-summary-sections`（配合 case 4 的长任务，问「What's Complete 有哪几项」）。
- 锚点：`pkg/session/entries.go:22,28-31,52-71,88-103`、`pkg/compact/compact.go:426-533`、`pkg/prompt/compact_summarize.md`
- 优先级：P0

## 6. `<agent:hint>` 压缩后提示

- 语义：每次成功压缩后在 RecentMessages 追加一条 user 消息，kind=`compaction_hint`、visible（不可见给 UI）（`compact.go:515-522`）；内容（`compact_hint.md`）四步强制动作：① 查摘要里 Skills Loaded 决定是否 find_skill 重载（"Preserved" = 精确规则写在摘要里才算）② 遵守 Behavioral Constraints ③ 用 `ai history` CLI 召回存档对话 ④ 重读设计/计划文件。prompt.md 的 tag 表声明 agent 必须先做 hint 再答用户。
- 外部验证：结构——压缩后下一次 LLM 请求含 hint 文本且 kind 正确；行为——压缩后立刻问一个需要已加载 skill 细节的问题，观察是否先 find_skill（E2E 难断言顺序，trace 里有 span 序可查）。
- case：`L2/hint-after-compact`（fake LLM 断言下一请求含 `agent:hint` 逐字前缀 `<agent:hint> Context was compacted.`）。
- 锚点：`pkg/prompt/compact_hint.md:1-13`、`pkg/compact/compact.go:515-522`、`pkg/prompt/prompt.md:23,30`
- 优先级：**P2 for ai6——当前 ai6 未实现 hint（grep docs/src 均无）**。这不是小偏离：hint 是压缩后行为恢复的核心机制。需决策：实现（补进 05/06 模块文档+向量）或在 ORIGIN.md 记为有意省略并说明理由（ai6 无 skills Loaded 概念差异）。**建议先补文档决策再谈测试。**

## 7. `<agent:canary>` 上下文保持金丝雀

- 语义：每次压缩后 `InsertCanary` 在 RecentMessages **末尾 append** 一条 user 消息 `<agent:canary value="<12hex>"/>`（48bit 随机），kind=`canary`、持久化；后续每次 LLMDecide ask 时让 LLM 报告 canary value，答错=上下文退化 → **强制压缩**（覆盖 LLM 决定）；下次压缩 `RemoveAllCanaries` 清除并重置，开始新一轮。prompt.md 规定 agent 对该 tag「忽略，不回显不上报」。append 不插中间 → 不破坏 prefix cache，且随新消息积累自然沉入 lost-in-the-middle 区。
- 外部验证：结构——L1：`InsertCanary`/`FindCanaryValue`（取最近一条）/`RemoveAllCanaries` 保序；ask 请求含 canary 问题、错误 value → Force；行为——E2E 不可行（canary 对 agent 隐形，用户问「canary 是什么」模型应答不知道/忽略——反倒是 tag 协议行为测试点）。
- case：`L2/canary-force-compact`（fake LLM ask 返回错误 value → CompactionStart 无 Ask 同意）；`e2e/canary-ignored`（压缩后问「conversation 里有 agent:canary 吗」——弱断言，仅 WARN 级）。
- 锚点：`pkg/compact/canary.go:11-92`、`pkg/compact/README.md`（Canary 节）、`pkg/compact/compact.go:806-815`（askLLM 注释）、`pkg/prompt/prompt.md:24`
- 优先级：P2——ai6 未实现。canary 依赖「ask 时验证」闭环与 `ai history` 存档；ai6 若保留「history 不可召回」设计，canary 仍是独立可加的（只依赖 ask 路径）。同样需先在 05-context.md 补决策。

## 8. 压缩存档与 `ai history` 召回

- 语义（原版）：被压缩的 old 消息存到 `<sessionDir>/compactions/archived_*.jsonl`；summary 前注入 archiveNote，内联带 run id 的 `ai history windows/search/read` 命令，agent 可精确召回被压缩内容而不读原始 JSONL。
- **ai6 有意反向偏离**：design.md 明确「旧消息不再召回（history 不可召回）」「`ai history` 类命令不在 P0，明确 deferred」（`docs/design.md:49,365,378,513`）。此偏离**必须已在 tests/ORIGIN.md 登记**（调研时未见该条目，建议补记）。
- 外部验证：ai6 侧=负断言（压缩后无 archiveNote、无 compactions/ 目录依赖）；若未来实现则按原版锚点补。
- case：`L2/no-archive-note`（compact entry 与下一请求均不含 `ai history` 字样——锁定偏离现状防「顺手实现」）。
- 锚点：`pkg/compact/compact.go:478-499,560-566+`（archiveNote）、`pkg/compact/README.md`（Execution 第 4 步）
- 优先级：P1（负断言很便宜且防漂移）

## 9. Steering：busy 时 send 的行为

- 语义（原版，`rpc_app.go handlePrompt`）：streaming 时按 `streamingBehavior`（缺省回落 `/set busy-mode`，再缺省 `steer`）三选一：
  - `steer`：`ag.Steer(msg)` 立即注入当前流（注入点见 `llm_stream.go:79` user 消息），`steering-mode=one-at-a-time` 且已有 pending 时报错 "steer already pending"；`/skill:name` 展开后的消息 busy 时同样走 Steer（`rpc_app.go:355-365`）。
  - `followUp`/`follow_up`：入队，`follow-up-mode=one-at-a-time` 且队列已有 pending 报错。
  - `reject`：报错 "agent is streaming; rejected by busy-mode policy"。
  - `/set busy-mode <steer|follow-up|reject>`、`/set steering-mode <all|immediate|one-at-a-time>`。
- **ai6 现状**：R6.10/R7.5=纯排队（TurnEnd 后顺序启动），无 steer/followUp/reject 之分。这是对原版的行为偏离（busy 时 send 等待而非即时注入），需在 ORIGIN.md 显式登记（现未见登记）。
- 外部验证：结构——L2 fake 时序（ai6 已有 `ctl/send-wait`）；若对齐原版，需测三模式 + one-at-a-time 报错文案逐字。行为——E2E：长工具回合中发第二条 send，steer 模式下最终回答应体现第二条指令；reject 模式下 NDJSON 返回错误行。
- case：`e2e/steer-mid-turn`（先 prompt「数到 30 每步 bash echo」，中途 send「改成只数到 3」，断言最终回答没有 30）——steering 语义最强的真模型验证。
- 锚点：`pkg/app/rpc_app.go:340-433`、`pkg/app/rpc_config_handlers.go:217-231,403-429`、`pkg/agent/llm_stream.go:79`、`pkg/app/rpc_setup.go:252`（默认 mode=all/busy 默认 steer）
- 优先级：P0（先决策对齐或登记偏离，再定 case）

## 10. `/resume` session 恢复

- 语义（原版）：无参=列 sessions；参数可为列表索引 / session ID / session name；恢复=加载目标 session + SetCurrent/SaveCurrent + `setSession`。resume 后 role 不一致时警告（`rpc_setup.go:103-113` Recovered role / Role mismatch）。
- ai6 现状：P0 范围内只有 ACP `session/load` 加载 ai6 自有 WAL（design.md:513）；CLI `/resume` 未列。偏离/deferred 需登记。
- 外部验证：结构——resume 后 `/session` state 的 sessionId/sessionFile 变更；行为——resume 后问「我们之前定的暗号」能答出（=上下文真恢复）。
- case：`e2e/resume-remembers`（serve→send 定暗号→kill→serve --session 同 id→send 问暗号）。
- 锚点：`pkg/app/rpc_session_handlers.go:129-187`、`pkg/app/rpc_setup.go:103-113`
- 优先级：P1（对日常 tmux 工作流重要，建议提上 P0 路线图）

## 11. `/rewind` 回退

- 语义（原版）：参数 `<index|entryId|root>`；streaming 中拒绝（"agent is busy"）；index= `/messages` 列表序号（`resolveMessageIndex`，entryId 优先于数字解读，因 8 位 hex 约 2% 全数字）；`root`=ResetLeaf 清空对话；否则 `Branch(entryID)` 换叶子分支；随后 `setAgentContext(createBaseContext())` 重建上下文。entry 树是 parent 链，`pathToLeaf` 回放。
- ai6：branch/rewind 明确 deferred（design.md:513）。
- 外部验证：行为——rewind 后 agent 不再记得被回退掉的消息，但记得之前的；结构——`/rewind` 返回 `{switched:true,entryId}`、`get_tree` 分叉可见。
- case：deferred，仅记录设计：`e2e/rewind-forgot`（告知暗号→继续对话→rewind→问暗号应不知）。
- 锚点：`pkg/app/rpc_session_handlers.go:190-281`、`pkg/session/session.go`（Branch/ResetLeaf）、`pkg/session/entries.go:106-134`（pathToLeaf）
- 优先级：P2

## 12. `/fork` 分叉

- 语义（原版）：目标必须是 **user message** 的 entryId/index（非 user 报错并提示看 /messages）；从该 entry 的 **ParentID** 分叉（即 fork 到该用户消息之前，消息文本返回给客户端重新发送）；新 session 名 `fork-YYYYMMDD-HHMMSS`、title="Forked Session"、header 带 `parentSession`；切 SetCurrent。
- ai6：deferred（同上）。
- 外部验证：结构——新 session header.parentSession=旧 id；行为——fork 后新 session 含分叉点之前的历史、不含之后。
- case：deferred 记录。
- 锚点：`pkg/app/rpc_session_handlers.go:283-362`、`pkg/session/entries.go:15`（ParentSession）、`branchSummaryMessage`（entries.go:93-95，分支归来的 summary 注入格式——fork/branch 体系的配套）
- 优先级：P2

---

## 附：E2E case 汇总建议（按优先级）

| case | 验证行为 | 断言要点 | 优先级 |
|---|---|---|---|
| `system-prompt-role` | §0/§0.5 | 回答首句逐字含 roles/coder/system_prompt.md 第一句 | P0 |
| `tag-protocol-probe` | §0/§6/§7 | hint→先执行；canary→忽略不回显；非用户消息 | P0 |
| `agents-md-aware` | §1 | AGENTS.md 中唯一数字可答出 | P0 |
| `compact-under-pressure` + `compact-summary-sections` | §4/§5 | 大 fixture 挤压→压缩发生→What's Complete/暗号保留 | P0 |
| `steer-mid-turn` | §9 | 取决于 steering 对齐决策 | P0（决策后） |
| `skill-topn-pin` | §2 | pinned 绕 cutoff；省略者 footer 可见 | P1 |
| `find-skill-off-index` | §3 | 不在索引仍可 find_skill→可用 | P1 |
| `resume-remembers` | §10 | 跨进程 resume 记得暗号 | P1 |
| `canary-ignored` | §7 | 弱断言，WARN 级 | P2 |

## 附：需补登记/决策的偏离清单（本次调研新发现）

1. **agent:hint 未实现**（§6）——压缩后行为恢复机制缺失，建议实现或显式记入 ORIGIN.md。
2. **canary 未实现**（§7）——独立可加，建议至少记入 ORIGIN.md。
3. **steering 语义**（§9）——ai6 纯排队 vs 原版 steer/followUp/reject 三模式，未见登记。
4. **skills 索引上限 7 vs 原版 topN=10+2 探索轮换**（§2）——R6.13 与原版 formatter 数值不一致，未见登记。
5. **history 不可召回**（§8）——design.md 已声明，但 ORIGIN.md 未见对应条目，建议补记。
6. resume/rewind/fork（§10-12）——design.md 已列 deferred，无需再登记。
7. 原版 frontmatter 的 license/compatibility/allowed-tools 不影响运行时行为，ai6 省略属安全简化（仍建议一并记入 ORIGIN.md 备查）。

DONE: /tmp/agent-632379-plan-c-result.md