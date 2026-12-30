# ai6: 用 TinyActor 重写 ai — 设计文档

> 状态：**APPROVED（用户 2026-11-21 16:15 明确说「开工！」，brainstorm hard gate 已通过）**
>
> 目标目录：`/Users/genius/project/ai6`
> 参考实现（只读）：`/Users/genius/project/ai`
> 实现语言：TinyActor（`/Users/genius/project/tinyactor`）
>
> **主题契约层**：`docs/design/README.md` — 按原版视角切分的 11 篇主题契约（架构 / 会话与恢复 / 上下文管理 / prompt 注入 / RPC 协议 / agent 控制 / env 与斜杠 / role 与指令 / history CLI / 测试策略 / 安全与简化）。
> **冲突时以主题契约为准**：它们是逐字核对原版源码后写的；本文 §3/§4 的早期选项（ctl 双协议、每 turn 新建 agent、ACP 只 stdio）已作废，§3 末尾 D7–D12 是取代它们的决定。
>
> **模块级下沉文档**：`docs/modules/README.md` — 每个模块的可观测边界、契约、行为规则与验证向量。模块拆解需按主题契约重新推导，原稿属待修订状态（§10 阶段 3）。

---

## 0. 一句话目标与成功标准

**目标**：用 TinyActor 实现一个新的 `ai`，使我能在日常 tmux 工作流里真正用它干活（`serve` + `watch/send/kill` + skills + tools + subagent），并由此产生第一个实际可用的 TinyActor 项目。

**成功标准（可观察）**：

1. 我能把新 binary alias 成 `ai`，用 `ai serve --role coder --input-file /tmp/task.md --name ... --id-file ...` 起一个主 agent，用 `ai watch --id ... --follow --pretty` 看它干活，用 `ai send --id ... --wait "..." ` 追加指令，用 `ai kill --id ...` 收尾。
2. 它读现有的 `~/.ai/config.json`、`~/.ai/models.json`、`~/.ai/skills/*/SKILL.md`、`~/.ai/roles/*/agent.yaml`，因此现有 prompt/role/skill 资产继续可用。
3. 一个真实任务（读代码 → 改文件 → 跑测试）能从提问一路跑到结束，中间产生正确的工具调用、上下文压缩、session 日志和 trace 日志。
4. 它可以作为 subagent 被同样的 CLI 接口启停，并发上限与现有 `subagent` 技能一致（最多 5 个）。
5. 每个模块在接入系统**之前**就有独立的、可重复执行的验证；验证的判据不是「自己的测试全绿」，而是下面第 6 节定义的证据链。

**非目标（明确不做）**：

- TUI（`ai run` 在现有实现里就是 `ai serve` + 一层 TUI，本轮不做）。
- 编辑器（AionUi 等）自身的 UI / 集成测试（P2）；`ai acp` stdio 协议本身已升为 in-scope（P0 Feature 9，用户 2026-11-22 授权），不再 deferred。
- session 历史格式兼容；旧 `~/.ai/sessions/**` 不读不写。
- 与旧 Go 实现做全量输入输出逐字节对照（用户已明确：难度过大，不是有效的切片方式）。
- 迁移旧 Go 的测试套件或包结构。

---

## 1. 现状（改之前是什么样）

### 1.1 参考实现 `~/project/ai`

- Go 项目，`pkg/` 下 23 个包，约 3 万行非测试代码。较大的包：`agent` 5242 行、`app` 4349 行、`tools` 3529 行、`llm` 3122 行、`session` 2854 行、`traceevent` 1700 行、`compact` 1525 行、`protocol` 1497 行、`skill` 1354 行、`context` 1015 行。
- 唯一公开协议是 ACP（`docs/rpc-protocol.md`）：`initialize`、`session/new`、`session/load`、`session/prompt`、`session/cancel`、`session/set_config_option`、`session/update`。前端形态有 `ai acp`（stdio）、`ai serve`（Unix socket），`ai run/watch/send/kill` 是 ACP 的本地客户端。
- 关键既有接口（写新实现时按这些语义对齐，不按包名照抄）：
  - `llm.LLMContext{SystemPrompt, Messages, Tools, ThinkingLevel, SessionID}` / `llm.LLMEvent`（`start`、`text_delta`、`thinking_delta`、`tool_call_delta`、`done`、`error`；实测 `pkg/llm/types.go` 的 `GetEventType()` 返回这 6 种，无独立的 `usage`/`end` 事件），见 `pkg/llm/types.go`。
  - `agent.ToolExecutor.Execute(ctx, tool, args) -> ([]ContentBlock, error)`，旧 executor 接受显式并发参数；当前 config 默认 5 并发、60s 排队超时，以 config 为准，见 `pkg/agent/executor.go` 与 `pkg/config/config.go`。
  - `context.Compactor{ShouldCompact, Compact} -> CompactionResult{summary, tokensBefore/After, messagesBefore/After, type: major|mini, ...}`，见 `pkg/context/compactor.go`。
  - `session.SessionEntry{Type, ID, ParentID, Timestamp, Message, SnapshotRef, Summary, ...}`；类型有 `session/message/compaction/branch_summary/session_info`；append-only JSONL + `parentId` 树 + `leafID` + 外部 compaction 快照，见 `pkg/session/entries.go` 与 `docs/session-format.md`。
  - `traceevent.TraceEvent{Timestamp, Name, Phase(B/E/X/I/C), TraceID, SpanID, Fields, Category}`，最终导出 Perfetto JSON，见 `pkg/traceevent/types.go`。
  - 工具注册表极薄：`tools.Registry{Register, All}`，见 `pkg/tools/registry.go`；实际工具是 `bash/read/write/edit/multi_edit/grep/find_skill/sudo/change_workspace/...`。
- 日常配置事实：`~/.ai/config.json`、`~/.ai/models.json`（`providers.<name>.models[]`，字段 `api/baseUrl/contextWindow/id/maxTokens/reasoning/input`），`~/.ai/skills/<name>/SKILL.md`（YAML frontmatter `name`/`description`），`~/.ai/roles/<role>/agent.yaml`（`version/system_prompt/memory/tools/middlewares`）。
- 上下文压缩策略：软阈值时先问 LLM「是否现在压缩」，硬阈值直接压缩；压缩产出 summary + 快照，旧消息不再出现在**压缩后的 LLM 请求体**（`history-not-recalled` 向量，契约 I7），但旧消息写入归档页，agent 后续可通过 `ai history` CLI 召回（契约 I7 要求，命令面已由 W8 的 `ai history` 交付；原版 CLI 不读归档页）。

### 1.2 前四次尝试（ai2–ai5）失败的模式

| 尝试 | 观察到的事实 | 教训 |
|---|---|---|
| ai2 | design 声称 5 个命令，实际只写 3 个；19 个包只规划 8 个，却宣称 drop-in replacement；复盘文档 `docs/retrospective-pipeline-improvements-v2.md` 自己承认偏差发生在 design 阶段 | 范围自相矛盾、未交代的包静默消失 |
| ai3 | design 912 行 + 12 份行为文档 + 885 行 test plan；`go test ./...` 296 个测试全过（我实测 exit 0） | 文档过载；测试自洽但从未与原版对照 |
| ai4 | 只有 design + tasks，0 实现（git 仅 1 commit） | 没有可运行的东西，验证无从谈起 |
| ai5 | design 468 行；`pytest` 386 passed（我实测 exit 0） | 同上：绿测试 ≠ 可用复刻 |

**共同根因**：四次 design 都围绕旧的 5 命令 JSON-RPC（`prompt/steer/follow_up/abort/ping`）展开，而当前 `ai` 早已是 ACP；规格本身过期，越忠实实现偏差越大。加上验收场景缺失，「测试通过」成了唯一 done 判据。

**本轮的直接对策**：

1. 不复刻协议表层，按内核模块切片（用户指定：llm / tools / traceevent / agent / context / session / subagent / 前端）。
2. 每个 P0 模块先定义可观察的验收场景和验证证据，再允许实现。
3. 原项目 23 个包逐项交代去向（第 9 节），不允许静默省略。
4. 文档保持 high-level + 可执行向量，不堆行为描述。

**默认取舍原则**：用户未明确指定且我拿不准的行为，以原版 ai 的既有实现为准（源码/文档锚点在 `/Users/genius/project/ai`）；任何偏离都必须在 `tests/ORIGIN.md` 标注来源与理由。

### 1.3 TinyActor 能力边界（决定设计取舍）

已有：`json.ta`（`Json`、`field_key/field_value/write` 等）、`http.ta`（`request` 缓冲完整响应；`listen_routes/serve`）、`tcp.ta`（`connect/read/write`）、`tls.ta`（`connect/read/write/raw_read`）、`bufio.ta`（`read_until/read_line/read_exact`）、`dict.ta`、`fs.ta`（`mkdir_p/list_dir/stat/...`）、`file.*`（read/write/exists）、`path.ta`、`process.ta`（`run/stdin_w/stdout_r/wait/close`）、`os.ta`（`args/getenv/exit`）、`random/time/sha256/url/strconv` 等；actor 原语 `spawn/send/recv/self`，`gen_server.ta`/`supervisor.ta`；模块通过 `tinyactor.deps` + `vendor/` 软链管理。

缺口与应对：

- **无 SSE 流式 HTTP**：`http.request` 收完整 body。方案：`llm` 模块用 `tcp`/`tls` + `bufio.read_until("\n\n")` 自己解 SSE（第 3 节 D3）。
- **无 regex 库**：`grep` 类工具通过 `process.run` 调用系统 `rg`，TA 侧只做参数构造、输出截断与结构化（第 3 节 D4）。
- **无 TUI**：确认不做，CLI 只提供 `serve/watch/send/kill/ls` 等。
- 依赖机制：ai6 根目录写 `tinyactor.deps`（`ai6 .` + `tinyactor ../tinyactor`），`vendor/` 为生成物；运行用 `tinyactor build` 产出 `.tabc`，`bin/ai` 包装 `tavm -q <img> "$@"`。

---

## 2. 为什么要重写

不是「Go 不好」，而是三个具体原因：

1. **要一个真实用户**：TinyActor 目前有自举编译器、11 套测试、示例 server，但缺一个每天被使用的应用。agent 正好是一个能同时用到 actor、JSON、进程、网络、文件、长生命周期状态的应用。
2. **旧实现的模块边界被包边界掩盖**：`agent`（5242 行）同时承担 loop、流式解析、工具规范化、并发执行、重试；`app`（4349 行）同时承担 ACP、渲染、配置、session 写入。重写的价值在于用窄接口把这些职责切开，而不是重新排列 Go 文件。
3. **前四次证明了「给 design + 给代码参考」这种复刻方式不成立**：真正缺的是模块契约和证据化的验证。本轮把验证做成一等公民。

---

## 3. 关键设计决策与取舍

### D1：按模块切，模块之间只通过窄 ADT 接口通信

候选：
- (a) 照搬 Go 的 23 个包 → 否决：把历史包袱一起搬过来，且 agent/app 的耦合原样保留。
- (b) **按职责切 8 个模块 + 一个薄 CLI 前端，依赖单向**（选中）。
- (c) 单个大 actor + 内部函数 → 否决：回到「一个文件 5000 行」，无法独立验证。

取舍：消息传递和类型转换会多写 ~15% 的胶水代码；换来的是每个模块可以单独喂向量、单独判定通过。模块边界见第 4/5 节。

### D2：验证 = 模块 golden 向量 + 内核脚本场景 + 日常 smoke（本设计的核心）

候选：
- (a) 把旧 Go 测试翻成 TA → 否决：旧测试测的是旧协议和旧包结构，且「翻完之后自己跑绿」正是 ai3/ai5 的陷阱。
- (b) 全量差分：同一输入喂旧 ai 和新实现，逐字节比对 → 否决：用户已判定不可行（环境字段、LLM 非确定性、协议表层无关紧要）。
- (c) **模块级证据链**（选中）：每个模块有来源标注的输入/输出向量；内核用脚本化 fake LLM 跑确定性场景；最后用真实日常任务做 smoke。详见第 6 节。

取舍：放弃「证明与旧版完全一致」，换取「每个模块的正确性有外部证据，且失败能定位到模块」。

### D3：LLM 走手写 SSE，不做非流式降级

候选：
- (a) `http.request` + 非流式返回 → 否决：日常使用会明显变慢，且工具调用后的长等待不可观测。
- (b) **tcp/tls + bufio 手写 SSE 解码**（选中）。
- (c) 写 C 模块接 libcurl → 否决：引入 C 全局状态和构建复杂度，与 TinyActor 的「值 → actor → 共享」纪律冲突。

取舍：多写一个 `llm/sse.ta`（~150 行）处理分片、注释行、`data:` 多行拼接、`[DONE]` 和错误帧；换来流式 UX 和纯 TA 可测性。

### D4：tools 用系统命令做「执行引擎」，TA 做「契约层」

候选：
- (a) 在 TA 里重写 grep/编辑逻辑 → 否决：无 regex，且重新实现 `edit` 的模糊匹配会吞掉大量时间。
- (b) **薄包装系统二进制 + TA 侧做 schema/校验/截断/退出码归一**（选中）。
- (c) 写 C 模块调 libgit2/libpcre → 否决：复杂度远超收益。

取舍：依赖机器上已有 `rg`/`git`/`sed` 等（用户环境已具备，旧 ai 的 bash 工具本来也依赖 shell）；换来工具模块小、行为可预测、向量容易写。危险操作守卫按原版 `destructive_guard.go`：bash 执行后扫描输出文本并追加警告，不执行前拒绝。

### D5：config/skills 只读兼容，session 用自己的 WAL 格式

候选：
- (a) 全部兼容（含 session）→ 否决：把 compaction 和树结构绑死在旧数据上，验证成本陡增；用户明确说 session 历史可以不兼容。
- (b) **config/models/skills/roles 兼容；session 新格式**（选中）。
- (c) 全部不兼容 → 否决：现有 skills 是每天要用的资产，不兼容就不算「日常可用」。

session 新格式沿用用户描述的思想：**先追加日志，再 apply，像 WAL**。简化点：只做线性日志 + reducer + 快照，不做 `parentId` 树/branch summary/rewind（P2）。

### D6：idle compaction 采用原版语义，timer 放在 agent actor 外层

候选：
- (a) 不自做，只在下次请求前压缩 → 否决：用户明确选择原版行为；长 idle 后首请求会全价重读上下文。
- (b) **agent actor 外层持有 timer + epoch，context 保持纯函数**（选中）。
- (c) 让 ctl.server 持有 timer → 否决：ctl 会反向感知 context/compaction，破坏模块单向依赖。

取舍：多一个定时 actor 与 epoch 防竞态；换来 prompt cache 过期前的廉价压缩，以及与 `/set auto_compaction false` 等价的 opt-out。TTL 表：`anthropic`/`openai`/`zai` = TTL−5s（295s），其余 provider 禁用。

### D7：一个 session 一个长寿命 agent（不再「每 turn 新建」）

早期方案让每个 turn 新建 agent、turn 结束销毁，靠 WAL 传递状态。核对原版后作废：原版是
**一个 session 一个内核 actor**，`session/prompt` 只是投递一条 prompt 消息。

- agent actor 独占 `messages` / prompt 队列 / cancel 状态 / idle timer；llm stream、tool exec、
  trace、session 都是注入的窄接口，actor 只持有 `Pid`。
- `session/load` 走**水合**而非重放会话历史到 LLM：读 header/entries → 还原 `messages` 与
  compaction 结果 → 之后的新请求只带还原后的上下文。
- 好处：取消与排队是 actor 内状态，不必跨进程重建；代价：actor 生命周期内要显式管理内存水位，
  靠 lazy 加载（D9）与 compaction（D10）控制。

### D8：ACP 是唯一控制协议，stdio 与 Unix socket 双 transport

早期方案让本地 JSONL 控制协议（ctl）与 ACP 并存，同一语义两套信封。作废。

- 只有一套 ACP NDJSON / JSON-RPC 2.0 信封；`Conn` 抽象出 transport，`serve` 默认 stdio，
    本地 `ls/send/watch/kill` 走 Unix socket（`~/.ai/runs/<id>/control.sock`）。
- 客户端能力（`ls`、`send`、`watch`）都变成 ACP client，不再有第二条协议要维护。
- 兼容期：旧 run 目录缺 socket 时按只读方式展示，不试图反连。
- 规则与向量见 `docs/design/rpc-protocol.md`、`docs/design/agent-control.md`。

### D9：会话存储与原版同格式、同目录，且**必须 lazy 加载**

用户决定 base 用 `~/.ai`（与原版共用）：对外接口不变时，文件格式属内部实现，共用后原版
`ai ls` / `ai history` 能直接看到 ai6 的会话。由此绑定两条硬约束：

- **格式对齐**：目录 sanitize、header/entry 形状、`meta.json` 字段、归档文件命名全部逐字对齐
  （`docs/design/session-and-resume.md`）。双向可读本身是最强的验收向量。
- **不得全量加载**：会话到后期可能极大，加载必须从**上次 compaction 之后的点**开始；
  只在明确需要全量的路径（如导出）才触发完整读取。全量加载会让长会话启动时间与内存随历史线性增长。

### D10：压缩严格按原版，不发明简化版

阈值模型、向 LLM 真发 ask、canary 校验、官方模板、切分与归档召回都按原版语义
（`docs/design/context-management.md`）。包括**失败路径的保守行为**：canary 首行校验失败按更具体的契约 I4（`docs/design/context-management.md:21,110-113`）视为确认压缩（`confirmed=true`），强制压缩一次，但不重试 ask、不二次压缩；摘要失败则内存 no-op，下一次请求仍是压缩前全文（I5/A9）。本段旧文「canary 不通过就不压缩、留待下次触发」已过期，以 I4 为准（W6-D1）。压缩是上下文管理的关键功能，不接受「先简单压一下再说」。

### D11：prompt 前缀缓存友好是硬不变量；不做 fork/rewind

- 前缀按 session + workspace 冻结，skills 先于 instructions 注入，`runtime_state` 等易变内容
  只允许出现在前缀之后；同一 session 内相邻请求的公共前缀不得因实现细节被破坏。
  可检查条款与指标见 `docs/design/prompt-injection.md` §8。
- **不做** fork / rewind：无 entry 树、无 `branch_summary`、无 leaf 切换；`parentId` 只作线性链保留。
  这是范围裁剪，不是遗漏。

### D12：不做 hooks / middlewares；路径收紧保留

- `middlewares` / hooks（含 `destructive_guard` 的 ai6 版本）不做：与 `Deps` 注入模型重叠，收益低。
- 文件工具的 `allowedRoots` 收紧保留：原版接受任意绝对路径，ai6 限制在允许根内。这是**有意偏离**，
  必须登记 `tests/ORIGIN.md`，不得当作与原版等价。
- 见 `docs/design/security-and-simplification.md`。

---

## 4. 总体结构

### 4.1 目录布局

```
ai6/
├── docs/design.md                  # 本文
├── tinyactor.deps                  # ai6 . / tinyactor ../tinyactor
├── Makefile                        # vendor / build / test / smoke
├── bin/ai                          # wrapper: tavm -q build/ai6.tabc "$@"
├── src/main.ta                     # CLI 分发（serve/watch/send/kill/ls/acp）
├── src/transport_io.ta             # transport 适配：stdio（fd 0/1）；Unix socket 在 modules/transport
├── modules/
│   ├── common.ta                   # Json 工具、时间戳归一、结果类型
│   ├── config.ta                   # config.json / models.json / skills / roles 只读加载
│   ├── llm/
│   │   ├── types.ta                # LLMRequest / LLMEvent / ToolSpec
│   │   ├── sse.ta                  # SSE 分片解码（纯函数，可单测）
│   │   ├── client.ta               # tcp/tls 请求 + 事件流
│   │   └── providers.ta            # api=openai-completions / anthropic 的序列化差异
│   ├── tools/
│   │   ├── registry.ta             # 注册表 + schema
│   │   ├── exec.ta                 # 并发上限 + 输出截断 + toolout 全文落盘
│   │   └── builtin.ta              # bash/read/write/edit/multi_edit/grep/change_workspace
│   ├── trace/{types,sink,config}.ta # 无状态 payload + sink 绑定 + 双层开关
│   ├── agent/
│   │   ├── events.ta               # TurnEvent ADT（text_delta/toolcall/.../turn_end）
│   │   ├── loop.ta                 # 核心状态机
│   │   └── retry.ta                # LLM 错误分类 + 退避
│   ├── context/
│   │   ├── message.ta              # Message/ContentBlock、可见性
│   │   ├── budget.ta               # 确定性 token 估算 + 阈值决策
│   │   └── compact.ta              # summary 调用 + 工具调用配对修复
│   ├── session/
│   │   ├── wal.ta                  # append-only JSONL 写入 + 归档分页
│   │   ├── state.ta                # apply(state, entry) -> state、快照
│   │   └── loader.ta               # 尾部 256KB 反向扫 compaction 点，lazy 加载
│   ├── subagent/ctl.ta             # run registry + id-file + 并发上限
│   ├── transport/{stdio.ta,unix.ta,hub.ta}  # framing + 单连接 + 多客户端 Hub（Conn 抽象）
│   └── acp/{protocol.ta,server.ta,client.ta} # ACP NDJSON/JSON-RPC 2.0：唯一控制协议
├── tests/
│   ├── vectors/<module>/*.json     # 输入/期望输出对（带来源标注）
│   ├── ORIGIN.md                   # 每条向量的来源与取得方式
│   ├── fake_llm.ta                 # 脚本化 SSE server，记录收到的请求
│   ├── <module>_test.ta            # 每模块一个可独立运行的测试入口
│   ├── scenarios/*.ta              # 内核场景（脚本化 LLM）
│   └── daily_smoke.sh              # serve/watch/send/kill 真任务 smoke
```

### 4.2 依赖方向（单向，无环）

```
CLI (src/main.ta)
  └─ acp.client ──(NDJSON JSON-RPC over Conn)── acp.server
        Conn = transport.{stdio,unix}  ← Hub 多客户端（serve 侧）
        ├─ subagent.ctl ── process.run(bin/ai serve ...)
        ├─ agent.loop（每 session 一个长寿命 actor）
        │    ├─ context.{message,budget,compact}
        │    ├─ llm.client ── llm.{sse,providers}
        │    ├─ tools.{registry,exec,builtin}
        │    ├─ trace.event        （只接收事件，不被其他模块调用）
        │    └─ session.{wal,state,loader}   （loader 按 compaction 点 lazy 读）
        ├─ config                 （只读；启动时加载一次）
        └─ common
```

规则：`llm`、`tools`、`trace`、`common` 不依赖任何上层模块；`agent` 不直接读文件/发 socket，只通过注入的函数发送消息。这样 fake LLM / fake tools 可以在测试里直接替换。

只有一套协议：`transport` 负责帧与连接，`acp` 负责信封与语义，二者都不认识 agent 内部结构；agent 只通过注入的 `Deps` 与 `TurnEvent` 与外界交互。`ls/send/watch/kill` 都是 `acp/client.ta` 的调用方，不再有第二条本地控制协议（D8）。规则与向量见 `docs/design/rpc-protocol.md`、`docs/design/agent-control.md`，模块级细节见 `docs/modules/10-acp.md`。

### 4.3 核心接口草案（TA 语法示意）

```ta
// common.ta
type Role { User; Assistant; Tool; System }
type Content { Text(s); ToolCall(id, name, args_json); ToolResult(id, ok, body) }
type Message = {role: Role, content: List(Content), ts: String}

// llm/types.ta
type LLMRequest = {
  system: String, messages: List(Message),
  tools: List(ToolSpec), thinking: String, model: Model
}
type LLMEvent {
  Start; TextDelta(s); ThinkingDelta(s);
  ToolCallDelta(id, name, args_delta);
  Done(usage: Usage); Error(kind, message)    // 对应原版 "done" / "error"
}
// client 是一个 actor：给 caller 发 LLMEvent；测试里由 fake_llm 提供同源事件
fn stream(req: LLMRequest, caller: Pid) -> Pid

// tools/registry.ta
type ToolSpec = {name: String, description: String, schema: Json}
type ToolResult = {id: String, ok: Bool, output: String}
fn execute(name: String, args_json: String, ctx: ExecCtx) -> ToolResult

// agent/events.ta
type TurnEvent {
  TurnStart; TextDelta(s); ThinkingDelta(s);
  ToolStart(id, name, args); ToolEnd(result); 
  CompactionStart(info); CompactionEnd(info);  // #518：CompactionInfo 形状 JSON
  TokenUsage(in, out); Error(msg, stack); TurnEnd
}
fn run_turn(req: Prompt, deps: Deps, sink: Pid) -> Pid
// 双层循环：外层 run_turn 管 prompt 队列与取消，内层 run_tool_call_loop
// 只处理「LLM 响应 → 工具 → 再 LLM」；只有外层发 TurnEnd。
fn run_tool_call_loop(req: Prompt, deps: Deps, sink: Pid) -> LoopResult
fn cancel(agent: Pid) -> Unit
fn enqueue(agent: Pid, p: Prompt) -> Unit
// Deps = { llm_stream, tool_execute, wal_append, trace_emit, now, new_id }
// 所有副作用都是注入的函数；tests 里替换成确定性实现

// session/state.ta
type WalEntry = {seq: Int, type: String, payload: Json, ts: String}
fn apply(state: SessionState, e: WalEntry) -> SessionState
fn replay(entries: List(WalEntry)) -> SessionState
fn fold_with_snapshot(snapshot: SessionState, entries: List(WalEntry)) -> SessionState

// trace/event.ta
fn emit(name: String, phase: String, fields: Json, span: Span) -> Unit

// ctl/protocol.ta — JSONL 请求/响应，字段固定
// req:  {"id":n,"method":"prompt"|"cancel"|"status"|"ping"|"set_config","params":{...}}
// resp: {"id":n,"result":...} | {"id":n,"error":{"code":..,"message":..}}
// update:{"method":"update","params":{"event":<TurnEvent as JSON>}}
```

### 4.4 一轮对话的数据流

```
bin/ai send --id X --wait "fix the bug"
  → ctl.client → unix socket → ctl.server → agent actor (prompt)
  → loop: context.build(系统提示 + <agent:instructions> + <agent:skills> + 最近消息)
    → ctx_decide（每次 LLM 请求前；必要时 compact）
    → llm.stream(req) → SSE 事件 → 归一为 LLMEvent
       ├→ trace.event.emit         （可观测）
       ├→ session.wal.append       （先写日志）
       └→ ctl.server → watch 的订阅者（实时流）
  → 内层「工具回合循环」（不发 TurnEnd）：
       ├→ ToolCallDelta 完整 → tools.execute（并发上限 + 守卫 + 截断）
       │     → ToolResult → 写 WAL → 再次 llm.stream
       └→ 最终响应无 tool_call → 退出内层
  → 外层「完整 turn」：写最终 assistant message，恰好一次
       TurnEnd(reason) → WAL → watch 退出 / 队列中的下一条 prompt
  → idle compaction（R5.11–R5.15）：TurnEnd 后按 provider TTL 安排 timer；新 prompt 提升 epoch 取消 stale timer 或等待在途压缩；满足阈值且 opt-out 未关闭才压缩（source=idle）
```

**注入顺序不变量**：每轮 LLM 请求的 messages 依次为 system（保持稳定）、`<agent:instructions>`、`<agent:skills>`、用户消息；与原版 skill progressive disclosure 和 ADR-004 对齐。

**双层不变量**：`TurnStart` 与唯一 `TurnEnd` 属于外层；`TextDelta` /
`ToolStart` / `ToolEnd` / `TokenUsage` 可以来自内层的多个工具回合。
`maxTurns` 计内层工具回合，不是外层 turn 数；默认 0 = 不限（与原版一致）。

---

## 5. 模块规格与 P0 验收场景

> 每个 P0 feature 都给出**可观察行为**，这些场景同时是第 6 节验证的输入来源。
>
> **状态**：本节与 `docs/modules/*.md` 是按早期方案写的模块拆解，需按 `docs/design/*.md` 主题契约
> 重新推导（尤其是 session / context / acp / ctl 四块）。在缺口表出来之前，本节用于理解分层意图，
> 不作为实现依据；实现以主题契约 + `tests/ORIGIN.md` 为准。

### P0 Feature 0：验证基础设施本身

**Accomplishment**：任何模块都能用一条命令验证，且证据可追溯。

**Acceptance Scenarios**：
1. `make test` 依次运行所有 `<module>_test.ta`，每个打印 `PASS`/`FAIL`，任一 `FAIL` 使整个命令非零退出。
2. 每个向量文件在 `tests/ORIGIN.md` 中有对应条目，写明来源（原项目文件路径 / 实测命令 / 规格推导）和归一化规则；无来源的向量在 `make test` 中报错。
3. 故意改坏某个模块的返回值后，只有该模块的测试失败，其他模块仍通过。
4. `tests/fake_llm.ta` 启动后，能把收到的每个请求体写成 JSONL，且脚本化响应按调用序号确定性地返回。

### P0 Feature 1：config / skills 兼容

**Acceptance Scenarios**：
1. 设置 `AI_CONFIG_PATH` 指向自定义 `config.json`，启动后使用的 model id 与文件内容一致。
2. `~/.ai/models.json` 中存在多个 provider；加载后能按 `id` 找到 model，并拿到 `baseUrl/api/contextWindow/maxTokens/reasoning`。
3. `~/.ai/skills/*/SKILL.md` 的 frontmatter（`name`/`description`）被解析；某个文件格式损坏时跳过并输出警告，不阻塞启动。
4. `~/.ai/roles/coder/agent.yaml` 的 `system_prompt`、`tools` 白名单、`middlewares` 配置被读取并影响 system prompt 与工具可用性。
5. 配置文件缺失时，使用内置默认值并继续启动。

### P0 Feature 2：llm 模块

**Acceptance Scenarios**：
1. fake server 返回 `data: {"choices":[{"delta":{"content":"hel"}}]}` 分片，模块依次发出 `TextDelta("h"),TextDelta("e"),TextDelta("l")`（按实际分片边界）。
2. SSE 中出现注释行 `: ping`、空行、`data:` 跨两行拼接时，不产生错误事件，拼接后的 JSON 被正确解析。
3. 收到 `data: [DONE]` 后发出 `Done(usage)` 并关闭连接。
4. HTTP 429 / `rate_limit_error` → 发出可重试错误，按退避表重试（测试中把退避替换为 0）；超过上限后发 `Error(rate_limit)`。
5. 连接中途断开 → 发出 `Error(transport)`，不挂起 caller。
6. `api=openai-completions` 与 `anthropic` 两种配置下，请求体 JSON 与对应向量一致（工具定义、thinking 字段位置正确）。

### P0 Feature 3：tools 模块

**Acceptance Scenarios**：
1. `bash` 执行 `printf hello` → `ToolResult{ok:true, output:"hello"}`；退出码非 0 → `ok:false` 且包含 stderr 摘要。
2. `read` / `write` / `edit` / `multi_edit` 在临时目录内按给定参数改动文件，结果与向量一致；路径越界被拒绝。
3. 工具输出超过上限时按字节/行截断，并在 output 末尾附加截断说明；截断阈值来自配置。
4. 并发 10 个工具调用时最多 `concurrency.maxConcurrentTools`（现有配置实测 5）个同时运行；排队超过 `queueTimeout`（60s）返回队列超时错误。
5. `bash` 输出含 `rm -rf` 文本 → 子进程照常执行、output 保留原文并追加 `⚠️ WARNING: Destructive command detected in output.`；不做执行前拒绝。

### P0 Feature 4：agent loop（核心）

**Acceptance Scenarios**：
1. 用户 prompt → LLM 返回纯文本 → watch 端按序看到 `TurnStart, TextDelta*, TurnEnd`，WAL 中有一条 user message 和一条 assistant message。
2. LLM 返回 tool_call → 工具执行 → 结果作为 tool message 回到 LLM → 第二轮返回文本并结束；全程只有 1 个 `TurnEnd` 和 1 个 `TurnStart`。
3. LLM 一次返回 3 个 tool_call → 三个工具并发执行，事件序列中 `ToolStart` 三条后再出现 `ToolEnd` 三条。
4. `MaxTurns=2` 计**内层工具回合**：LLM 连续两轮请求工具后强制退出内层，由外层发 `TurnEnd(reason=max_turns)` 并记录截断原因。
5. 中途 cancel → 立刻停止向 LLM 写、终止正在执行的工具，`TurnEnd(reason=cancelled)`，WAL 不留半条消息。
6. LLM 返回格式损坏的 tool_call（JSON 不完整）→ 归一化为错误结果回喂 LLM，不让 loop 崩溃。
7. 默认 `maxTurns=0` = 不限：连续 30 次工具调用仍不发 `TurnEnd(max_turns)`，最终文本后才恰好一个 `TurnEnd(done)`；只有显式配置正数才触发截断。

### P0 Feature 5：context / compaction

**Acceptance Scenarios**：
1. 消息序列固定时，确定性 token 估算结果与向量一致（不依赖模型分词器）。
2. tokens 在软阈值与硬阈值之间：模拟 LLM 回答「不压缩」→ 不压缩，下一次间隔再问；回答 yes → 压缩。
3. tokens ≥ 硬阈值 → 不等 LLM，直接压缩。
4. 压缩后：旧消息不再进入后续 prompt（history 不可召回），summary + 最近消息进入；tool_call / tool_result 配对完整。
5. 压缩产生 `CompactionStart/CompactionEnd` 事件，并在 session 中留一条 compaction entry + 快照文件；重放 WAL 后可见消息集合与压缩后一致，旧消息不会被召回。
6. `TurnEnd` 后 provider TTL=5 分钟：fake clock +295s 且 tokens≥soft → 一次 idle compaction（`source=idle`，WAL 有 compact entry）；新 prompt 在 timer 前到达则取消，无 compact entry。
7. `set_config(auto_compaction=false)` 后 timer 到期不压缩；TTL 表外的 provider 不安排 timer；idle 摘要失败时内存不变、不重试，trace/`CompactionEnd` 带错误。
8. token 估算包含 tools schema 与图片（每张按 4800 chars）；阈值按原版 `DefaultLLMDecideConfig`：1M 窗口 soft/hard=80k/200k、tier=100k/120k；200k 窗口按 25%/75%/35%/50%。

### P0 Feature 6：session（WAL 事件溯源）

**Acceptance Scenarios**：
1. 每轮产生 `seq` 严格递增的 entry；追加写是单行 JSON，进程被 kill 后最后一行不完整时，重放忽略该行。
2. `replay(entries)` 与逐条 `apply` 结果一致；给定同一日志，重放 100 次结果完全相同。
3. 达到快照间隔后写入快照；`fold_with_snapshot(snapshot, tail)` 与全量 replay 得到相同状态。
4. 新格式与旧 `~/.ai/sessions/**` 完全隔离：新实现不读旧目录，也不往里面写。
5. `ai history` 类命令 P0 期间 deferred（session 历史不兼容的前提下没有意义）；W8 已交付 ai6 自有 WAL 的 `ai history <windows|list|read|search>`（G8.4，读 `messages.jsonl` + compaction 快照 + 归档页；原版 CLI 不读归档页）。

### P0 Feature 7：subagent 生命周期与 CLI

**Acceptance Scenarios**：
1. `ai serve --role coder --input-file /tmp/task.md --name n --id-file /tmp/x.id` 在 tmux 中启动，写 id-file；`ai watch --id <id> --follow --pretty` 在 turn 结束时退出并输出完整事件流。
2. `ai send --id <id> --wait "do more"` 注入新 prompt 并等待完成，不打断已在运行的 turn（与现有 `send --wait` 语义一致）。
3. `ai kill --id <id>` 后进程确实退出；只 kill 指定 id，不影响其他 agent。
4. 并发第 6 个 subagent 时被拒绝，并给出限流提示（上限 5）。
5. `--pretty`、`--timeout` 等现有 flag 被接受（`--pretty` 可忽略实现），保证现有 skill 文档里的命令原样可用。

内部生命周期只用 Unix socket 控制面 + PID：serve 不创建 tmux session，kill 不调用 tmux；用户在自己的 tmux 里运行 serve/watch/send/kill 的 shell 工作流不变。

### P0 Feature 8：traceevent

**Acceptance Scenarios**：
1. 一轮对话的事件进入进程级 `trace-*.bin` 文件环，经 `tools/trace_decode` 解码后得到 LLM span（B/E）、工具 span（B/E）、关键事件（I），字段可被解析为合法 JSON。
2. 时间戳归一化后，事件序列与向量一致；span 的父子关系正确。
3. 导出的 Perfetto JSON 能被现有查看器打开（结构校验即可，不做视觉对照）。

### P0 Feature 9：ACP stdio 前端（用户 2026-11-22 授权升为 in-scope）

**Acceptance Scenarios**：
1. `ai acp` 从 stdin 读 NDJSON 帧（一行一条 JSON-RPC 2.0 消息），stdout 只写 JSON-RPC 消息；日志/启动诊断走 stderr；stdin EOF 触发优雅退出。
2. 可路由的方法恰好 6 个：`initialize`、`session/new`、`session/load`、`session/prompt`、`session/cancel`、`session/set_config_option`（含 3 个原版别名）；未知方法回 `-32601`。
3. `initialize` 固定回整数 `protocolVersion:1` + `loadSession`/`embeddedContext` 两项能力；`session/new`/`session/load`/选模型回 model catalog 三拼写并推 `available_commands_update`。
4. `session/prompt` 在 `agent_end` 才回 `{stopReason:"end_turn"|"cancelled"}`，`_turn_end` 先于响应；`session/cancel` 是 notification、无响应；`session/load` 在 prompt 在途时回 `-32600`；`session/new` 在 prompt 在途时幂等回当前 sid + catalog + commands（不重入 WAL），其 notification 静默。
5. 标准 7 种 + `_` 扩展 6 种 `session/update`、事件→update 映射与发送顺序见 `docs/modules/10-acp.md`；错误码只用 `-32600`/`-32601`/`-32602`（解析失败不用 `-32700`）。
6. 范围只取原版已实现部分：不实现 `ping`/`fs/*`/`terminal/*`，也不实现 schema 声明但原版未 emit 的 `plan`/`config_option_update` 等；ACP 是**唯一**控制协议（D8），协议层不直接读文件、连 socket 或写裸 stdout，transport 由 `Conn` 注入。

---

## 6. 验证体系（最重要的一节）

### 6.1 三层验证与通过条件

| 层 | 名字 | 运行方式 | 判据 | 谁负责 |
|---|---|---|---|---|
| L1 | 模块 golden 向量 | `make test-module M=llm` 等 | 每个向量的 `json.write(actual)` 与期望规范化文本完全一致 | 模块作者 |
| L2 | 内核脚本场景 | `make test-scenarios` | fake LLM 驱动下事件序列、WAL 内容、工具调用记录与场景文件一致 | 内核作者 |
| L3 | 日常 smoke | `make smoke` | 真起 `serve/watch/send/kill`，完成一个改文件+跑测试的任务，产物与日志可检查 | 集成 |
| L4 | 人工验收 | 用户实际使用 | 连续日常使用，不需要回退到旧 `ai` | 用户 |

**硬规则**：L1 不过，模块不许接进内核；L2 不过，不许宣称「可用」；L3 不过，不许交给用户。

### 6.2 golden 向量的规范

```json
{
  "id": "llm/sse/multi-line-data",
  "source": "pkg/llm/eventstream.go + 实测 fake server 2026-11-21",
  "input": { "...": "..." },
  "normalize": ["timestamp", "id", "sessionId"],
  "expect": { "...": "..." }
}
```

- `source` 必填，写清是「读原项目哪个文件得到的行为」还是「用原版实测得到」，杜绝凭空写的期望值。
- `normalize` 列出动态字段；比较前统一替换成占位符，避免 sessionId/时间戳噪音。
- 输入/期望都存成 JSON 文本文件，测试脚本用 `json.ta` 解析后比较；比较失败时打印 path + got/want。
- 每个模块至少覆盖：happy path、边界值、错误路径、并发/中断（若适用）。
- **不允许**「实现写完后根据输出反填期望值」；`tests/ORIGIN.md` 里的来源条目必须先于实现提交。

### 6.3 fake LLM server（`tests/fake_llm.ta`）

- 用 `http.listen_routes` 起本地 server，按调用序号返回脚本化响应（SSE 文本可能存在 `tests/vectors/llm/responses/*.sse`）。
- 每次请求把 body（含 system prompt、messages、tools）追加到 `tests/tmp/fake_llm_requests.jsonl`，供 L2 断言「压缩后的 prompt 不含旧消息」这类不变量。
- 可注入错误模式：429、`rate_limit_error`、半帧断开、`[DONE]` 缺失，用于 llm 和 retry 的向量。
- 因为 fake server 说 TA 自己的协议，L1 不是「TA 跟自己比」，而是「模块输出跟固定文本比」；脚本的 SSE 内容来自原项目行为的记录。

### 6.4 与原版的关系（明确边界）

- 不做全量差分。仅在两处做**有限对照**：
  1. `llm/sse.ta` 的 SSE 解析：用原版 `go test ./pkg/llm -run TestStream` 的测试输入作为向量来源之一（读取测试数据表，不搬测试代码）。
  2. `tools` 的命令行行为：对同一临时目录，分别用原版 `ai` 的 bash/read/edit 与新实现执行同一脚本，人工抽查输出差异并记录在 `tests/ORIGIN.md`。
- 其余模块以「原项目源码中读到的规则 + 文档 + 实测」作为向量来源。这样既有外部锚点，又不被全量对照卡住。

### 6.5 日常 smoke（`tests/daily_smoke.sh`）

```sh
# 1. 起 fake LLM（脚本化：一个 read → 一个 edit → 一个文本回复）
# 2. 起新 ai serve（独立 HOME/配置，指向 fake LLM 和一个临时 git 仓库）
# 3. ai watch --id $id --follow  → 断言出现预期工具名和 TurnEnd
# 4. ai send --id $id --wait "..." → 断言第二轮完成
# 5. ai kill --id $id → 断言进程退出
# 6. 断言：临时文件被改、WAL 可重放、trace-*.bin 解码产物合法
```

运行命令：`make smoke`，退出码 0 才算通过；输出保留在 `tests/tmp/smoke.log`。

---

## 7. 边界条件与特殊情况

- **LLM**：SSE 分片跨 TCP 包、注释行、多行 `data:`、连接半闭、429/5xx 退避上限、取消时不能继续写 socket、工具调用的 `arguments` 分片 JSON 必须拼完整才解析。
- **tools**：路径越界（工作目录之外）、符号链接、超大输出截断、工具超时、并发争抢 slot、AfterTool guard 只追加警告且不改退出码、退出码与 stderr 的归一。
- **agent**：重复 tool id、LLM 返回未知工具名、单轮工具调用数超过上限、cancel 与工具完成竞态、LLM 流结束后仍有未发出的 delta。
- **context/compact**：阈值正好等于边界、压缩时正在进行的工具调用、压缩失败时的回退（保留最近消息并标记）、summary 超过窗口、tool_call/result 配对修复后顺序正确。
- **session**：进程被 kill 导致最后一行 JSON 不完整、seq 不连续、快照文件损坏时回退到全量 replay、并发 append 必须串行（单 owner actor）。
- **subagent**：id-file 写入与 watch 的竞态、agent 进程死亡后 run registry 残留、`kill` 只作用于本 run 记录、并发第 6 个被拒绝、id-file 不写 tmux 字段且 kill 不调用 tmux。
- **CLI/配置**：`AI_CONFIG_PATH` 覆盖、models.json 字段缺失、skills 文件名含空格、HOME 不是默认路径、`--input-file` 长文本。
- **TinyActor 自身**：无 regex → 工具走系统命令；`http.request` 无流式 → 手写 SSE；C 模块不引入全局状态；parser 报错只有 token 编号，测试脚本失败时要能定位到具体文件。

---

## 8. 原项目 23 个包的处置清单（Completeness Checklist 对照）

> 本轮未触发 explore 技能（没有 explorer 输出 checklist），但为避免 ai2「19 个包只规划 8 个」的问题，逐项交代原项目包去向。

| 原包 | 处置 | 说明 |
|---|---|---|
| `agent` | ✅ Covered | `modules/agent/*`，P0 Feature 4 |
| `agentconfig` | 🔀 Merged | 合入 `config.ta`（role/tools/middleware 配置） |
| `app` | 🔀 Merged | 拆入 `src/main.ta` + `ctl/*` + `session/*`；不做 829 行渲染层 |
| `auth` | ⏸️ Deferred | Codex OAuth 登录；日常走现有 `ai login_codex` 产出的配置，P2 |
| `command` | 🔀 Merged | 合入 `modules/ctl/protocol.ta` 的命令分发 |
| `compact` | ✅ Covered | `modules/context/compact.ta`，P0 Feature 5 |
| `config` | ✅ Covered | `modules/config.ta`，P0 Feature 1 |
| `context` | ✅ Covered | `modules/context/message.ta` + `budget.ta`，P0 Feature 5 |
| `e2e` | 🔀 Merged | 空包（仅 doc.go）；职责由 `tests/daily_smoke.sh` 承担 |
| `llm` | ✅ Covered | `modules/llm/*`，P0 Feature 2 |
| `logger` | 🔀 Merged | 合入 `trace/event.ta`（日志作为 trace 的一类事件） |
| `middlewares` | ❌ Not implemented | 明确不做 hooks / middlewares，含 `destructive_guard`（D12，`docs/design/security-and-simplification.md` §4） |
| `modelselect` | 🔀 Merged | 合入 `config.ta` 的 model 解析，P0 Feature 1 |
| `prompt` | ✅ Covered | `agent/loop` 内的 system prompt 构造（skills + role + telemetry），P0 Feature 4/1 |
| `protocol` | ✅ Covered | ACP 是唯一控制协议：`modules/acp/*` + `modules/transport/*`（D8），stdio 与 Unix socket 双 transport；不再保留 ctl 自有 JSONL |
| `session` | ✅ Covered | `modules/session/*`：原版同格式同目录（base `~/.ai`）+ 按 compaction 点 lazy 加载（D9） |
| `skill` | ✅ Covered | `modules/config.ta` 解析 SKILL.md frontmatter，P0 Feature 1 |
| `testutil` | 🔀 Merged | 由 `tests/fake_llm.ta` + `<module>_test.ta` 承担，P0 Feature 0 |
| `tools` | ✅ Covered | `modules/tools/*`，P0 Feature 3 |
| `traceevent` | ✅ Covered | `modules/trace/event.ta`，P0 Feature 8 |
| `transport` | 🔀 Merged | ctl 保留 loopback JSONL；ACP 单独用 stdio fd 0/1 的 NDJSON 帧（P0 Feature 9），不实现原版 Unix socket ACP |
| `truncate` | ✅ Covered | `tools/exec.ta` 的输出截断，P0 Feature 3 |
| `version` | ⏸️ Deferred | 无发布流程，等到有 release 时再加；不影响日常使用 |

额外明确 deferred 的功能（不在包清单里但容易被误认为 P0）：`ai run` TUI、session branch/rewind、Codex OAuth、编辑器自身的 UI/集成、多模型路由。`ai history` 原列于此清单，W8 已交付（`ai history <windows|list|read|search>`，读 ai6 自有 WAL；见 P0 Feature 6 场景 5）。ACP `session/load` 已在 P0 Feature 9 范围内，但只加载 ai6 自有 WAL，不兼容旧 `~/.ai/sessions/**`。理由：剩余项都不是「tmux 里日常使用」的前置条件。

---

## 9. 风险与限制（已知，不隐瞒）

1. **TinyActor 语言摩擦**：SSE、时间戳、UUID、正则等缺失会让实现中出现胶水代码；如果某处胶水超过 ~150 行且反复出错，应记录到 tinyactor 的 `docs/ux-log.md`，而不是在 ai6 里堆 workaround。
2. **模型协议覆盖面**：P0 只保证 `openai-completions` 与 `anthropic` 两种序列化路径；其他 `api` 值走通用 OpenAI-compatible 路径，遇到特殊协议按错误上报，不静默出错。
3. **token 估算精度**：用确定性估算而非精确分词；压缩阈值行为与原版可能有边界差异，验收以向量为准，不追求与原版逐 token 一致。
4. **验证的证据强度**：L1/L2 证明的是「按固定脚本行为正确」；真实 LLM 的非确定性由 L3 + 用户日常使用兜底。这是有意接受的权衡，不是疏漏。
5. **时间成本**：手写 SSE + 工具层 + WAL + 控制协议加起来不小；模块 gate 允许先交付可用切片，再逐步扩张，但不允许用「先跑起来再说」跳过验证。

---

## 10. Gate

用户已批准（2026-11-21「开工！」）。按依赖顺序实现并逐个过 gate：
1. 先写 `tests/ORIGIN.md` 骨架 + 每模块的第一个 golden 向量（先有证据，再有代码）。
2. `common/config` → `llm/sse` → `tools` → `session`（lazy 加载 + 原版格式可双向读） →
   `context`（压缩按原版） → `agent`（单内核 actor + 双层循环） → `transport/acp` → `trace`。
3. L3 smoke 通过后，交给用户做 L4 日常验收。

### 阶段 3（当前）：契约 → 缺口表 → 实现

1. **已完成**：`docs/design/*.md` 11 篇主题契约 + [historical porting decision log](https://github.com/tiancaiamao/ai/blob/048082910b859c8d12e042c1f7e0cf208f27261d/6/docs/upstream/DECISIONS.md)。
2. **已完成**：`docs/design/GAPS.md` — 缺口总表（W1–W9 九个工作流、82 条施工项，
   含依赖序、验收向量、明确不做清单）。实现轮次以它排期。
3. 按 `GAPS.md` §2 的依赖序动手（W1 会话存储 → W4 单内核 → W2 传输/ACP → W3 控制面 →
   W5 前缀 → W6 压缩 → W7 命令面 → W8 resume/history → W9 门禁）；每完成一块回到四门（`build` / `test` / `test-scenarios` / `smoke` / `origin-check`）。
4. 覆盖率硬门按原版数值（`pkg/` 82%、排除 `pkg/app/`）作为 P1 补齐，不放弃。