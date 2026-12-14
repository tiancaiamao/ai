# prompt-injection —— Prompt 注入与前缀缓存（设计契约）

> **来源**：`docs/upstream/top/skill-progressive-disclosure.md`、`docs/upstream/adr/004-agents-instruction-loading.md`、
> `docs/upstream/archive/cache-friendly-message-architecture.md`、`docs/upstream/top/planner-system-prompt.md`
> （原版 ai @ `ae5b307`），核实见 `docs/upstream/analysis/skill-progressive-disclosure.md`、
> `docs/upstream/analysis/adr-004-agents-instruction-loading.md`、
> `docs/upstream/analysis/archive-cache-friendly-message-architecture.md`、
> `docs/upstream/analysis/planner-system-prompt.md`。
>
> **决定依据**：`docs/upstream/DECISIONS.md` Q7（前缀冻结 + skills 先于 instructions + 真实实现 `ctx_build`）、
> Q8（`find_skill` 移植原版排序与统计）、Q9（AGENTS.md loader / role 装配）、附加硬约束 3（前缀缓存友好性是硬指标）。
> 运行时架构见 `docs/design/architecture.md`，session 存储与 resume 见 `docs/design/session-and-resume.md`，本篇不重复。
>
> 本文件是**契约**：只写可观察请求形态、冻结时机、注入内容与缓存指标，不写实现（实现见 `docs/modules/*`）。
> 上游文档自身错误以**代码事实**为准（见 `docs/upstream/DECISIONS.md` P2 表）；archive 的「双模式 / 四工具 / 命中率 benchmark」
> 与 planner 的 8KB 预算均属未实现计划，不进入本篇契约，只在 §10 登记。

---

## 1. 不变量（违反即为 bug）

| # | 不变量 | 原版锚点 |
|---|---|---|
| P1 | **一个 session 只有一个 agent-context prefix**：`<agent:skills>` + `<agent:instructions>` 合成**一条** user 消息，恒为请求消息序列的第 0 条；skills 在前、instructions 在后，以 `\n\n` 连接。 | `pkg/app/rpc_helpers.go:59-81`、`pkg/agent/llm_stream.go:62-83` |
| P2 | prefix 按 `sessionID + "\x00" + cwd` **惰性冻结**；只有 key 变化才重建。重建会推进 skills 的探索 rotation，从而改变字节。 | `pkg/app/rpc_helpers.go:37-56`、`pkg/skill/formatter.go:125-127` |
| P3 | prefix **不持久化**到 `RecentMessages`；每次 LLM 调用重新注入**同一段字节**（内容是冻结快照，不是每轮重排）。 | `pkg/agent/llm_stream.go:66-70`、`pkg/app/rpc_helpers.go:121-126` |
| P4 | 请求形态为 `system` + `tools` + 有序 `messages`；`tools` 是顶层数组而非消息，且一个 session 内集合与顺序固定。 | `pkg/agent/llm_stream.go:85-88`、`pkg/tools/registry.go:18-30` |
| P5 | `system` 在 session 内逐字节稳定：不含 cwd、不含 workspace 事实文件、不含 skill 摘要；非 reasoning 模型把 thinking 指令以 `\n\n` 追加到 system，reasoning 模型改走 API 参数。 | `pkg/prompt/builder.go:170-180,265-283`、`pkg/agent/llm_stream.go:53-60` |
| P6 | 可见消息**只追加不重写**：已发送消息的 ID 与内容首次固化后不再重新生成；同义修整（thinking 最终值、XML tag 解析、超长 tool output 截断）在消息内**原地**完成，不新增/移位消息。 | `pkg/agent/tool_call_normalize.go:119-125`、`pkg/agent/llm_stream.go:276`、`pkg/agent/tool_output.go:54-99` |
| P7 | `runtime_state` 是**持久化 user 消息**（`Kind=runtimeState`），在 turn 边界冻结并追加在该轮用户输入之前；内容只在身份信息变化时新增一条，相同内容不重复追加。 | `pkg/agent/runtime_meta.go:78-102`、`pkg/agent/loop.go:153-160` |
| P8 | 压缩的 ask / summary 请求与正常 turn 共用同一 `system` / `tools` / `prefix` / thinking / `sessionID`，**只在尾部追加一条 user 指令**；能力过滤按同序执行。 | `pkg/compact/compact.go:743-788`、`pkg/agent/llm_stream.go:42-49` |
| P9 | `session/load` 先建 base context 固定 prefix，**再**建 compactor 并同步 prefix 与 thinking level，最后回放历史；否则压缩 ask 会用旧 prefix。 | `pkg/app/rpc_session_handlers.go:36-49`、`pkg/app/rpc_helpers.go:115-130` |
| P10 | 跨进程的 LLM request fingerprint 不复用；resume 后第一次请求按 `cold_start` 记，压缩造成的重建按显式 reset 记，不得报 `messages_diverged`。 | `pkg/context/agent_state.go:52-58`、`pkg/agent/loop_state.go:154-170` |
| P11 | skills 前缀候选集：`DisableModelInvocation=true` 的 skill 不进 prompt；topN=10，拆为 `topN-2` 个按 session 衰减分数的利用位 + 2 个「最久未展示」探索位；pinned / project / path 来源必列且不受 topN 截断。 | `pkg/skill/formatter.go:14-17,39-45,48-123`、`pkg/skill/stats.go:42,53-56` |
| P12 | usage 衰减按 **session** 步进：`Score × (0.5^(1/4))^step`，半衰期 4 个 agent session，与 wall-clock 无关；`Save` 与磁盘副本单调合并后原子落盘。 | `pkg/skill/stats.go:21-28,105-126,180-274` |
| P13 | `find_skill` 是内建工具：search 按 7 级 relevance rank 排序、最多 5 条；`load=true` 返回全文；search 与 load 都记 usage。 | `pkg/tools/find_skill.go:113-140,245-287,305-323` |
| P14 | 每个 `llm_call` span 写 `prefix_cache_hit` / `prefix_cache_reason` / `prefix_diverge_index`；miss 另记 `llm_prefix_cache_check`。 | `pkg/agent/llm_prefix_cache.go:13-25,50-75` |

---

## 2. 请求消息的整体顺序

请求序列自上而下为六段。`tools` 与 `system` 是顶层字段，其余四段落在 `messages` 数组里。

| 段 | 位置与形态 | 原版锚点 |
|---|---|---|
| ① system | 顶层字符串；session 内不变。非 reasoning 模型把 `ThinkingInstruction(level)` 拼在末尾（空 system 时直接取该指令）；reasoning 模型不拼文本。 | `pkg/agent/llm_stream.go:53-60`、`pkg/prompt/builder.go:265-283` |
| ② tools | 顶层 schema 数组；provider 会把它哈希进缓存前缀，因此集合与**顺序**在 session 内必须固定（见 §8 C5）。 | `pkg/agent/llm_stream.go:85-88`、`pkg/agent/llm_prefix_cache.go:13-23` |
| ③ prefix | 一条 `role=user` 消息，插在**第一条 user 消息之前**；skills 块在前、instructions 块在后，无内容时整段省略。 | `pkg/agent/llm_stream.go:62-83,519-535`、`pkg/app/rpc_helpers.go:59-81` |
| ④ runtime_state | 持久化 user 消息，`Kind=runtimeState`；在 turn 边界置于该轮 user 输入之前，后续轮次作为历史原位保留。首轮即 `[prefix][runtime_state₁][user₁]`。 | `pkg/agent/loop.go:153-160`、`pkg/agent/runtime_meta.go:83-102` |
| ⑤ 历史 | `RecentMessages` 的有序投影：`toolResult`→`tool` role；agent 不可见消息被过滤；timestamp 不参与 wire 序列化。 | `pkg/context/conversion.go:24-42`、`pkg/llm/types.go:49-61` |
| ⑥ 尾部指令 | 仅压缩 ask / summary 追加一条 `role=user` 指令；canary 指令写在该文本开头，**不另发一条消息**。正常 turn 没有第 ⑥ 段。 | `pkg/compact/compact.go:743-788,834-850`、`pkg/compact/canary.go:25-42` |

- 每一轮的请求都是上一轮请求的**纯尾部追加**：`[prefix][runtime₁][user₁][asst₁]…[runtimeₙ][userₙ]`。
- 能力过滤（如无 vision 模型去掉 `image_url` 内容块）在两条请求路径中**同序执行**，且在插入 prefix 之前完成，避免 ask / summary 与正常 turn 分叉。
  （`pkg/agent/llm_stream.go:42-49`、`pkg/compact/compact.go:763-774`）
- 第 ③ 段不是系统提示的一部分：system 模板不内联任何工作区事实文件，`%PROJECT_CONTEXT%` 已移除。
  （`docs/upstream/adr/004-agents-instruction-loading.md:28-31`；代码事实 `pkg/prompt/builder.go:182-220`）

**首轮 / 第二轮的请求形状（规范例）**：

```
turn 1:
  system   = <稳定 system prompt> [+ "\n\n" + ThinkingInstruction(level)]   // 非 reasoning 模型才有后半段
  tools    = [<schema₁>, <schema₂>, ...]                                   // 顺序固定
  messages = [ user("<agent:skills>…\n\n<agent:instructions>…</agent:instructions>"),
               user("<agent:runtime_state/>\n  role: …\n  current_workdir: …\n  startup_path: …"),
               user("<第一条真实输入>") ]

turn 2:
  system / tools / messages[0] 与 turn 1 逐字节相同
  messages = [ messages[0], runtime₁, user₁, assistant₁, runtime₂, user₂ ]
```

压缩 ask / summary 只在末尾**追加**一条 `user(<尾部指令>)`（canary 指令在该文本开头），

`system` / `tools` / `messages[0..n-1]` 与同一 session 的正常 turn 完全一致。（`pkg/compact/compact.go:743-788`）

---

## 3. 前缀冻结与重建条件


1. **冻结 key**：`sessionID + "\x00" + cwd`，惰性比较，key 未变直接复用旧 prefix。（`pkg/app/rpc_helpers.go:37-56`）
2. **重建触发**：换 session（`session/new` / `session/load` / resume）、换 cwd（`change_workspace`）。重建时 skills 的探索 rotation 会前进并持久化，因此**同一 session 内重建必然产生不同字节**——这正是禁止中途重建的原因。（`pkg/app/rpc_helpers.go:37-56`、`pkg/skill/formatter.go:125-127`）
3. **换 model 不是重建触发**：prefix 文本不含 model；model 变化只会让指纹判定为 `model_changed` 而重新 prefill。（`pkg/agent/llm_prefix_cache.go:13-23,119-133`）
4. **换 model 时 thinking 的形态变化按 `Reasoning` 能力决定**：非 reasoning 模型把 thinking 指令追加到 system（system hash 改变 → `system_prompt_changed`）；reasoning 模型只改 API 参数，system 不动。compactor 必须持有同一 thinking level，否则 ask 落进不同缓存分区。（`pkg/agent/llm_stream.go:53-60`、`pkg/agent/llm_stream.go:52-63`、`pkg/app/rpc_helpers.go:130`）
5. **恢复顺序**：`session/load` 先同步 prefix 到 loop config 与 agent，再建 compactor 并写入 prefix / thinking，最后回放历史；`AgentContextPrefix` 带 `json:"-"`，不显式同步会用构造期的旧值。（`pkg/app/rpc_session_handlers.go:36-49`、`pkg/app/rpc_helpers.go:115-130`）
6. **跨进程不继承缓存指纹**：fingerprint 只保存在 `AgentState`，resume 后从头计算；压缩重建历史时显式 `ResetLLMRequestFingerprint(reason)` 记一次已知 reset。（`pkg/context/agent_state.go:52-58`、`pkg/agent/loop_state.go:154-170`）
7. **错误路径**：key 变化后的首次请求必然 miss，这是可接受的**显式重建**；任何在 turn 中途发生的 `messages_diverged` / `system_prompt_changed` / `tools_changed` 都是 bug，不能靠「重新预热」掩盖。（`pkg/agent/llm_prefix_cache.go:13-25`）

**触发 → 变化 → 期望 reason**（用于测试向量断言）：

| 触发 | prefix 文本 | 请求其余部分 | 期望 `prefix_cache_reason` |
|---|---|---|---|
| 同 session 下一次 turn | 不变 | 仅尾部追加 | `appended` |
| 新 session / `session/load` / resume | 重建 | 历史换集 | `cold_start`（显式重建） |
| `change_workspace` | 重建（cwd 进 key） | 新增一条 runtime_state | `cold_start`（显式重建） |
| 换 model（能力不同） | **不变** | 能力过滤重跑；非 reasoning 时 system 追加 thinking 指令 | `model_changed` 或 `system_prompt_changed` |
| 压缩 | 不变（同步给 compactor） | 历史重建 + 尾部指令 | 显式 reset reason，不得是 `messages_diverged` |
| turn 中途改 skills / system / tools | 不应发生 | — | 若出现 `messages_diverged` / `system_prompt_changed` / `tools_changed` 判 bug |

---

## 4. Skills 注入与渐进披露

### 4.1 注入形态

- `<agent:skills>\n<format>\n</agent:skills>` 作为**一条 user 消息**的前半段；`<agent:instructions>\n<content>\n</agent:instructions>` 为后半段，二者用 `\n\n` 拼接。（`pkg/app/rpc_helpers.go:59-81`、`pkg/prompt/builder.go:133-164,207-219`）
- 空值不产生空标签：skills 为空且无加载告警时省略前半段，instructions 为空时省略后半段；两段都空则整个 prefix 为空，请求从第 ④/⑤ 段开始。（`pkg/prompt/builder.go:144-164,214-218`）
- skill 加载告警（如遗留 `.ai/skills`）进入 `<agent:skills>` 块，模型可见。（`pkg/app/rpc_helpers.go:83-95`、`pkg/prompt/builder.go:155-160`）
- prompt 内 description 截到 220 runes；被省略的 skill 名按分数排序，最多 10 个写入动态 footer：
  `*Additional skills are available via find_skill. Try names: ...*`。（`pkg/skill/formatter.go:12,145-173`）

### 4.2 候选集选择（topN=10）

| 步骤 | 规则 | 原版锚点 |
|---|---|---|
| 过滤 | 排除 `DisableModelInvocation=true`；stats 中已不在磁盘的名字跳过（全 stale 时回退显示已加载 skill，上限 topN）。 | `pkg/skill/formatter.go:39-45,75-88,112-118` |
| 冷启动 | stats 为空 → 显示所有可见 skill，上限 **10**（不是文档写的 7 或 24）。 | `pkg/skill/formatter.go:51-54,112-118`、`pkg/skill/stats.go:42,53-56` |
| 利用位 | 取 `topN - explorationSlots = 8` 个按 session 衰减分数最高的名字；`topN < 10` 会被强制升级为 10。 | `pkg/skill/formatter.go:14-17,51-66`、`pkg/skill/stats.go:53-56` |
| 探索位 | 余下 2 个按 `LastShown` 最久未展示优先（从未展示者在前，name 作为 tie-break）。 | `pkg/skill/formatter.go:66-111` |
| 必列位 | `pinned: true` 或 source 为 `project` / `path` 的 skill 追加列出，不受 topN 截断。 | `pkg/skill/formatter.go:121-123,184-195` |
| 记账 | 展示后写 `LastShown` 并 `Save`；写入前与磁盘副本单调合并（有效值按较大 step 比较、Count/LastUsed/LastShown 逐项取 max、条目并集），temp file + rename。 | `pkg/skill/formatter.go:125-127`、`pkg/skill/stats.go:180-274` |
| 衰减 | 每个 agent session 启动恰好一步 `DecayStep++`（仅 `len(Entries)>0` 时保存）；有效分 = `Score × 0.5^(1/4)^(step-lastDecay)`；`RecordUsage` 使 Count +1、Score +1 并重置 decay clock。 | `pkg/skill/stats.go:105-145`、`pkg/app/rpc_setup.go:447-455` |

stats 默认路径 `~/.ai/skill-stats.json`；指定 role 时随 role 变化并自动创建空文件（ai6 的 base 见 §10 A7）。
（`pkg/app/rpc_setup.go:202-215,447`、`pkg/skill/stats.go:53-59`）

文件格式与 Go 实现互通：ai6 读写同一 JSON（`entries` 为 name→条目的对象、`lastUsed`/`lastShown` 为 RFC3339 字符串；decode 兼容旧版数组容器与整数时间戳），因此 ai6 可直接消费 Go 写出的 stats 并按分数排序，其保存的文件也能被 Go `LoadStats` 读回。

### 4.3 `find_skill` 工具契约

| 参数 / 路径 | 行为 | 原版锚点 |
|---|---|---|
| `query` | search 模式必需；缺失 → 错误 `query parameter is required`。提取短关键词，对 name / description / aliases / use_when / categories 做大小写不敏感匹配。 | `pkg/tools/find_skill.go:82-100,113-140` |
| `name` | 精确名字；单独使用时返回一行摘要 + `Use find_skill with name=<skill_name> and load=true to read the full skill.`。 | `pkg/tools/find_skill.go:104-115,280` |
| `load=true` | 优先用 `name`，缺失时回退用 `query` 当名字；命中已加载 skill 返回 `location header + 全文`（预加载内容已剥 frontmatter）；磁盘回退读 `~/.ai/skills/<name>/SKILL.md`，**不剥离 frontmatter**。 | `pkg/tools/find_skill.go:108-115,305-367`、`pkg/skill/parser.go:96-99` |
| 排序 | 7 级 rank（数字越小越相关）：exact name=0、alias=1、keyword=2、category=3、use_when=4、description=5、name 子串=6；稳定排序后**最多返回 5 条**（不是文档写的 10）。 | `pkg/tools/find_skill.go:113-140,160-196,209-227,259-261` |
| 无结果 | 返回文本 `No skills found matching '<query>'. Try a different keyword.`，不抛错、不编造 skill。 | `pkg/tools/find_skill.go:248-254` |
| 记账 | search 对返回中**已加载**的 skill 记 usage，`load` 与 `/skill:name` 展开同样记 usage；因此「只搜不用」也会改变后续 prefix 的排名。 | `pkg/tools/find_skill.go:282-287,305-323`、`pkg/app/rpc_helpers.go:147-159` |

> 排名随 usage 变化是**有意**的：只有 prefix 冻结期（§3）内保持不变；key 变化时允许不同。

---

## 5. AGENTS.md 加载与 instructions 注入

1. **查找顺序**：先读 `<cwd>/.ai/AGENTS.md`（项目级，优先）；命中即返回，不再读根文件；否则读 `<cwd>/AGENTS.md`（工作区根）；两者都没有 → 空串。空文件内容等同「无 instructions」，不产出空标签。（`pkg/prompt/builder.go:182-205,207-219`、`pkg/prompt/builder_test.go:241-297`）
2. **组合顺序**：instructions 拼在 skills **之后**，一起构成 §2 第 ③ 段；优先级 `system > AGENTS.md > user` 仅由消息顺序表达，没有独立仲裁逻辑。（`pkg/app/rpc_helpers.go:59-75`、`pkg/agent/llm_stream.go:77-82`）
3. **唯一权威源**：`AGENTS.md` 是项目指令的唯一来源；prompt builder 不再内联 `TOOLS.md` / `IDENTITY.md` 等工作区事实文件，`%PROJECT_CONTEXT%` / `buildProjectContext` / `bootstrapFiles` 符号不存在。（`pkg/prompt/builder.go:182-220`、`docs/upstream/adr/004-agents-instruction-loading.md:28-31`）
4. **对所有 system prompt 来源生效**：default / role template / custom / agent-config 都经同一 prefix 通道注入，不按 system 来源分支。（`pkg/agent/llm_stream.go:77-82`）
5. **缺失行为**：找不到 `AGENTS.md` 时静默回退为「无 instructions」，不报错、不中断 turn；加载失败需可观测但不能变成空前缀以外的隐式行为。（`pkg/prompt/builder.go:214-218`、`pkg/prompt/builder_test.go:289-297`）
6. **不向父目录递归**：原版代码只查上述两级；「向上查找超过工作区根」不在契约内（见 §10 A1 与待确认项）。

---

## 6. runtime_state 冻结消息

- **内容模板**：`<agent:runtime_state/>` + 可选 `run_id:` + 可选 `role:` + `current_workdir:` + `startup_path:`（字符串做 YAML 引号转义）。**只含身份信息**；原版快照不含 model、不含 token/message 计数，因而体量是几十 token 而非 archive 文档写的 200–400。（`pkg/agent/llm_stream.go:494-517`、`pkg/agent/runtime_meta.go:15-65`）
- **角色与可见性**：`Role=user`，`Kind=runtimeState`（字面，注意不是文档里的 `runtime_state`）；`Visibility` 默认双可见，TUI / ACP replay 按 kind 跳过展示。（`pkg/agent/runtime_meta.go:78-83`、`subcommand/run/tui/event_parser.go:194-200`）
- **冻结时机**：turn 边界计算一次，与历史中最近一条 runtime_state 的文本**逐字比较**，相同则不新增；不同则新增一条 user 消息并前置到该轮 prompt 列表，随后作为历史固化。cwd 变化写入新消息，旧消息保持不动。（`pkg/agent/runtime_meta.go:83-102`、`pkg/agent/loop.go:153-160`）
- **清理规则**：压缩后只保留**最新一条** runtime_state（旧的在压缩时已经承受一次 cache miss）。原版 `cleanOldRuntimeState` 匹配字符串 `"runtime_state"`，与持久化消息实际 Kind `runtimeState` 不一致，真实路径不会清理；ai6 契约按实际 Kind 清理，见 §10 A2。（`pkg/compact/compact.go:532-557`、`pkg/agent/runtime_meta.go:81`）
- **错误路径**：快照为空（无身份信息）时不产生消息；身份未变但不小心重复追加，会被 §8 C3 判为 `messages_diverged`，视为 bug。

---

## 7. 压缩 turn 与非压缩 turn 共用前缀

- askLLM 与 GenerateSummary 使用同一构造路径：同 `systemPrompt`、`contextPrefix`、`tools`、`thinkingLevel`、`sessionID`；差异**只有**尾部那条指令文本。能力过滤在插入 prefix 之前按同序执行。（`pkg/compact/compact.go:743-788`、`pkg/agent/llm_stream.go:42-49`）
- **验证方式（必须落成测试向量）**：fake LLM 分别记录正常 turn 与 ask / summary 请求的 wire body，断言「从首条消息到尾部指令之前」逐字节相等；对应 span 的 `prefix_cache_reason` 只能是 `appended` / `truncated`，不得出现 `messages_diverged` / `system_prompt_changed` / `tools_changed`。压缩后历史重建导致的重建记为显式 reset，不算 divergence。（`pkg/agent/llm_prefix_cache.go:13-25,119-133`、`pkg/agent/loop_state.go:154-170`）
- canary 作为 user 消息**追加到历史尾部**，指令拼在 trailing ask 文本开头，askLLM 只读历史不改历史；下一次压缩统一清理。（`pkg/compact/canary.go:25-42`、`pkg/compact/compact.go:490,834-850`）

---

## 8. 前缀缓存不变量与配套指标（核心）

逐条可检查条款；每条失败即为 bug，不是「性能调优空间」。

| # | 可检查条款 | 原版锚点 |
|---|---|---|
| C1 | 同一 `(sessionID, cwd)` 下，所有 LLM 请求的首条 user 消息字节相同；跨 turn 只允许**追加**尾部消息。 | `pkg/app/rpc_helpers.go:37-56`、`pkg/agent/llm_stream.go:62-83` |
| C2 | `system` 字符串在 session 内字节相同（thinking 指令按模型能力一次算定）；`tools` schema 数组字节相同、**顺序固定**。 | `pkg/agent/llm_stream.go:53-60,85-88` |
| C3 | 指纹逐条哈希消息 JSON，先比 model / system / tools，再逐条比消息；仅 `appended`（前缀是上次请求的真前缀且更长）或 `truncated`（缩为严格前缀）判 hit，其余 miss 并给出 `diverge_index`。 | `pkg/agent/llm_prefix_cache.go:82-134` |
| C4 | 已发送消息的 ID / 内容不再变；错误恢复、loop-guard 反馈、工具输出截断均以「追加」或「原地替换」完成，不删除中间消息。 | `pkg/agent/tool_guard.go:423-427`、`pkg/agent/tool_output.go:54-99`、`pkg/agent/llm_stream.go:276` |
| C5 | 工具定义顺序显式固定。原版 `Registry.All()` 遍历 map，单独重建 context 时 schema 顺序可能变并改变 tools hash；ai6 必须消除这一不确定性。 | `pkg/tools/registry.go:24-30` |
| C6 | 压缩 ask / summary 与正常 turn 共用前缀，仅尾部指令不同；恢复 session 时 prefix 与 compactor 同步（§7）。 | `pkg/compact/compact.go:743-788`、`pkg/app/rpc_helpers.go:115-130` |
| C7 | runtime_state 每轮至多新增一条且内容只含身份信息；旧条目只在压缩时清理。 | `pkg/agent/runtime_meta.go:83-102`、`pkg/compact/compact.go:532-557` |
| C8 | 跨进程 resume 不复用上一进程指纹；压缩重建按显式 reset 记录。 | `pkg/context/agent_state.go:52-58`、`pkg/agent/loop_state.go:154-170` |
| C9 | capability filtering 在正常 turn 与压缩 ask 中同序；换 model 只产生 `model_changed`，不得连带改 prefix 文本。 | `pkg/agent/llm_stream.go:42-49`、`pkg/compact/compact.go:763-774` |

**指标（trace 可观测，命中与不命中价差巨大）**：

- `llm_call` span 字段：`prefix_cache_hit`（bool）、`prefix_cache_reason`（`cold_start` / `appended` / `truncated` / `model_changed` / `system_prompt_changed` / `tools_changed` / `messages_diverged` / 显式 reset reason）、`prefix_diverge_index`（仅 divergence 时给出）。
  （`pkg/agent/llm_prefix_cache.go:13-25,50-58`）
- miss 时另发 `llm_prefix_cache_check` 事件，字段 `hit` / `reason` / `diverge_index` / `prev_messages` / `curr_messages` / `system_changed` / `tools_changed` / `model_changed` / `model`；hit 是常态，不写事件以免噪声。
  （`pkg/agent/llm_prefix_cache.go:60-75`）
- cached token 上报：优先 `Timings.CacheN`，回退 `Usage.PromptTokensDetails.CachedTokens`；provider 未上报则省略 `cache_read`（显式 0 仍有意义）；session 统计展示 cache read / write tokens。
  （`pkg/agent/llm_stream.go:205-213`、`pkg/app/render.go:744-761`）
- 「累计命中率 > 50%」「evolve cache axis」是 archive 的设想，代码未实现，**不是**本篇契约（§10 A5）。

---

## 9. 可观察行为（验收向量来源）

| # | 行为 | 观察方式 |
|---|---|---|
| O1 | 请求 messages 第 0 条是单条 user prefix，含 `<agent:skills>` 且其内容位于 `<agent:instructions>` 之前。 | fake LLM 记录 wire body，断言标签顺序 |
| O2 | 连续 3 个 turn 的请求前缀逐字节相同，第 2/3 轮 span 为 `prefix_cache_hit=true, prefix_cache_reason=appended`。 | fake LLM + trace 断言 |
| O3 | 换 session / 换 cwd 后 prefix 重建，新 session 的 ask 也用新 prefix，不出现旧 session 的 skills 块。 | 两次 `session/load` + 比较请求体 |
| O4 | 非 reasoning 模型：thinking 指令出现在 system 末尾；reasoning 模型：system 不含该指令；两者 system 都不含 cwd。 | fake LLM 记录 system |
| O5 | 同一 session 两次请求的 `tools` 数组逐字相同（含顺序），`prefix_cache_reason != tools_changed`。 | fake LLM + trace |
| O6 | skills 候选集：冷启动显示上限 10；有 stats 时 8 个利用位 + 2 个探索位；pinned / project 常列；footer 列出被省略名。 | 注入不同 stats 文件后比较 prefix 文本 |
| O7 | 每个新 agent session 推进一次 decay（半衰期 4 session）；`/skill:name` 与 `find_skill` 都记 usage。 | 读 stats 文件 + 比较 prefix 排名 |
| O8 | `find_skill` 无 query 返回错误；无结果返回固定文案；`load=true` 返回全文；search 最多 5 条且按 rank 排序。 | 工具调用断言 |
| O9 | `.ai/AGENTS.md` 遮蔽根 `AGENTS.md`；两者都无或文件为空时不出现 `<agent:instructions>`。 | 三种工作区各跑一次请求 |
| O10 | 每 turn 一条 runtime_state（内容相同不重复），`Kind=runtimeState`，TUI 不展示；`change_workspace` 后新增一条。 | 读历史 + fake LLM + TUI 输出 |
| O11 | 压缩 ask / summary 请求与正常 turn 的 wire 前缀逐字节相同，仅尾部指令不同，无 `messages_diverged`。 | §7 的验证手法 |
| O12 | 压缩后只保留最新一条 runtime_state，其他身份消息被清理。 | 读压缩后历史 |
| O13 | resume 后首次请求按 `cold_start`，压缩后重建按显式 reset；不出现 `messages_diverged`。 | trace 断言 reason |
| O14 | 无 vision 模型下图片内容块被过滤，正常 turn 与 ask 的过滤顺序一致，不产生额外 divergence。 | fake LLM 记录两路请求 |

---

## 10. 有意偏离（同步 `tests/ORIGIN.md`）

| # | 偏离 | 理由 |
|---|---|---|
| A1 | AGENTS.md 只查 `<cwd>/.ai/AGENTS.md` → `<cwd>/AGENTS.md` 两级，**不向父目录递归**。 | 原版 `loadBootstrapFile` 即两级查找；任务书中的「向上查找」按代码事实收敛。若要求递归到 git 根，需用户明确批准。 |
| A2 | 压缩清理旧 runtime_state 时按实际 `Kind=runtimeState` 匹配。 | 原版 `cleanOldRuntimeState` 匹配 `"runtime_state"` 字面，与持久化 Kind 不一致（分析 D23），是 bug；契约按可观察事实修正。 |
| A3 | 工具定义顺序显式固定，不依赖 map 迭代顺序。 | 原版 `Registry.All()` 用 map，顺序不稳会改变 tools hash（分析 C12）；这是缓存友好硬指标要求的超集。 |
| A4 | 不实现 archive 设想的 `cache.mode` 双模式 / `persist_runtime_state` / `MessageMutationPolicy` / `truncate_messages` 等四工具。 | 核实报告标「仅是计划未实现」或「与代码冲突」；原版现行代码是单一冻结 append-only 路径。 |
| A5 | 不把命中率 > 50%、evolve cache axis、benchmark baseline 对比写成契约。 | archive AS-5/AS-6 未实现（分析 D24/D25）；指标只到 span 字段与 cached token 上报。 |
| A6 | 不实现 planner / evolve 全套；不采纳 8KB prompt 预算与 `thinking_level` YAML key。 | `docs/upstream/DECISIONS.md` P2「planner/evolve 不做」；8KB 仅 prompt 指令无代码校验，`thinking_level` 命名属 planner 旋钮。 |
| A7 | skill 冷启动 topN=10（原版 `DefaultTopN`），而非上游文档写的 7 / 24。 | 上游文档与代码冲突（分析 D9/D13），DECISIONS Q8 明确以 10 为准。 |
| A8 | stats / skill 根目录使用 `~/.ai`（与 `docs/design/session-and-resume.md` A6 一致），与原版共用 usage 统计与 skills 根。 | 共用 base 后两边的 skill 使用频次与 rank 继续累积，前缀候选集口径一致 |

---

## 11. 当前实现缺口（2026-11-27，供实现轮次排期）

| 缺口 | ai6 现状锚点(file:line) |
|---|---|
| 真实 `ctx_build` 是恒等函数，不产出 prefix；仅 fake 产出 | `src/deps.ta:1655`、`tests/fake_agent.ta:588-594,642-644` |
| 设计文档里的 skills / instructions 顺序与原版相反（instructions → skills），fake 也同序 | `docs/modules/06-agent.md:102,133`、`tests/fake_agent.ta:588-594` |
| 无 AGENTS.md loader / `.ai/` 遮蔽 / 空工作区回退（只有规则声明） | `docs/modules/06-agent.md:102`、`src/deps.ta:1655` |
| 无 prefix 按 sessionID + cwd 冻结，无重建 key | `src/deps.ta:1555-1558`、`modules/agent/loop.ta:821-825` |
| skill 无 stats / 衰减 / rank / topN=10 / pinned / 探索位；`find_skill` 按 name 字典序取 5 | `modules/tools/skills.ta:111-139`、`modules/config.ta:22-25,368-389` |
| 无 `<agent:skills>` / `<agent:instructions>` 注入（system prompt 只来自 role / override） | `src/deps.ta:1555-1558`、`docs/modules/06-agent.md:102` |
| 无 runtime_state 持久化消息；仅在展示层跳过该 kind | `modules/context/types.ta:17-20`、`src/main.ta:515,533` |
| 非 reasoning 模型无「thinking 指令追加到 system」分支（只走 API 参数） | `modules/llm/providers.ta:92-106`、`src/deps.ta:1555-1558` |
| 无逐请求指纹 / miss 原因 / diverge_index 指标 | `modules/agent/loop.ta:821-825`、`modules/llm/types.ta:64` |
| `Usage` 无 cached token 字段，无法上报 `cache_read` | `modules/llm/types.ta:64` |
| 压缩 ask / summary 是 stub，不复用正常 turn 前缀；摘要只发裸 prompt | `src/deps.ta:787-793`、`modules/context/compact.ta:310-312` |
| 无 canary 追加 / 清理，无旧 runtime_state 清理 | `modules/context/compact.ta:14-15`、`modules/context/types.ta:17-20` |
| 工具定义由 specs 列表生成，顺序已稳定但无显式契约 / 回归测试 | `src/deps.ta:1625-1632`、`modules/agent/loop.ta:824-825` |

> 缺口只记事实；修复顺序与拆分由实现轮次任务书决定（见 `docs/upstream/DECISIONS.md` P0 顺序）。