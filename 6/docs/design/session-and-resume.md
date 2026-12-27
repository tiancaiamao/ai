# session-and-resume —— 会话存储与恢复（设计契约）

> **来源**：`docs/upstream/top/session-format.md`（原版 ai @ `ae5b307`），核实见
> `docs/upstream/analysis/session-format.md`；决定见 `docs/upstream/DECISIONS.md`（Q4 折中、Q5 目录、`/resume` 必做）。
>
> 本文件是**契约**：写磁盘格式、写入语义、恢复语义与可观察行为。实现结构见 `docs/modules/04-session.md`。
> 有意偏离集中在 §9，并同步登记 `tests/ORIGIN.md`。

---

## 1. 不变量

| # | 不变量 | 原版锚点 |
|---|---|---|
| S1 | **`messages.jsonl` 只追加，永不重写历史**。唯一例外：首次落盘、旧格式迁移、fork（ai6 不支持 fork，见 §9）。 | `pkg/session/session.go:552-635` |
| S2 | **首行是 `session` header**，其后每行一个 entry。header 缺失或版本不识别 → 加载失败，不猜测。 | `pkg/session/entries.go:33-47`、`:16` |
| S3 | **会话目录由 `git rev-parse --show-toplevel` 的输出决定**（以 cwd 为工作目录执行），不在 git 仓库时回退到 cwd。**linked worktree 各得自己的目录**——原版注释写「shared across git worktrees」，但 `--show-toplevel` 在 linked worktree 里返回该 worktree 自身根，实测量行为是两个 worktree 落到不同目录；契约按**实测行为**，不按注释。 | `pkg/session/session.go:797-808`、实测 2026-11-27（`git -C <main> rev-parse --show-toplevel` ≠ `git -C <wt> rev-parse --show-toplevel`） |
| S4 | **`meta.json` 是会话的权威元数据**（含 `workspace` 与 `currentWorkdir`），可独立于 `messages.jsonl` 更新；缺失时可从目录与文件反推。 | `pkg/session/manager.go:14-29,391-405` |
| S5 | **`/resume` 必须完整水合**：恢复 `currentWorkdir` → 重建 system prompt 与 agent-context prefix → 历史灌入 `RecentMessages` → 按新 session 目录重建 compactor。只回放 UI 不算 resume。 | `pkg/app/rpc_helpers.go:99-140`、`pkg/session/session.go:189-192` |
| S6 | **压缩不改写历史**：旧消息原样留在 `messages.jsonl`，新增一条 `compaction` entry 指向 `compactions/compaction_<entryID>.jsonl` 快照。 | `pkg/session/session.go:206-223` |
| S7 | **快照文件名用 compaction entry 的 ID**；同名已存在时加纳秒后缀，绝不覆盖旧快照。 | `pkg/session/session.go:206-223` |
| S8 | **写入 crash-safe**：`messages.jsonl.lock` 互斥 + 临时文件 rename + `fsync`。进程被 SIGKILL 后重放必须能得到「某个完整前缀」。 | `pkg/session/session.go:552-635` |
| S9 | **entry ID 进消息对象**：回放时把 entry ID 注入消息（`entryId`），`/messages` 一类 index→entryId 解析依赖它。 | `pkg/session/entries.go:186`、`pkg/app/rpc_session_handlers.go:253-291` |
| S10 | **`AgentState`（token/turn 计数）不落盘**，启动/replay 后重算；跨进程不复用上一进程的缓存指纹。 | `pkg/agent/runtime_meta.go:18-30`、`pkg/context/agent_state.go:52-58` |
| S11 | **双向可读**：ai6 写入的会话必须能被原版 `ai` 正常加载（共用 `~/.ai` 的前提），因此只写原版 schema 内的字段与类型，未知字段只允许 `seq`。 | `pkg/session/entries.go:17-70` |
| S12 | **大文件只从尾部加载**：加载不得读取整个 `messages.jsonl`；从文件末尾以 256KB 窗口向后扫描，找最后一次 `compaction` entry，只重建「快照 + 其后的 entry」。 | `pkg/session/lazy.go:102-273` |
| S13 | **工具启动前确认落盘**：完整且有序的 assistant 工具调用批次以一条普通消息追加，所有 worker 等待成功确认，并接收本次 turn 的会话 ID 和 WAL 中对应调用的同一 ID。失败结束 turn，不发布被拒绝的批次、不启动任何调用。按调用 ID 保留已提交结果，从压缩可见历史中按原顺序补齐缺失结果，标记结果未知，绝不重跑。 | [#558 设计 §4](../../../docs/design-bash-task-lifecycle.md#4-storage-and-recovery) |
| S14 | **会话 turn 独占**：锁句柄与未持有状态显式分离。Go 和 TA 共用非阻塞 `messages.jsonl.turn.lock`；从刷新和修复 WAL 持有到 turn 持久化结束。独立手工/idle 压缩在锁内刷新 WAL，写入确认后才发布摘要上下文和成功结果。竞争失败不切会话、不修复历史；`/new` 被拒绝时保留原会话；纯历史读取不做修复。释放时不删除锁文件。 | `pkg/session/turn.go`、`modules/session/actor.ta` |
| S15 | **许可只用一次**：任务目录以不同的 ID 独占创建；共享 `tasks/.registry.lock` 下回收名额。`launch` 只允许 rename 成 `claimed` 或 `revoked` 一次；恢复保留撤销标记，迟到 worker 不执行。worker 在持有 `owner.lock` 时读取意图并认领许可，启动失败或确认收尾后才可在 `route.lock` 下原子发布终态。仅解码通过的终态释放名额；结果的退出码、原因及完成时间必须符合 Go 写入的类型和 RFC3339Nano 格式，缺失及 `null` 保持可选字段的语义。无许可或标记矛盾且无终态的记录保守占用名额。目录或记录读取失败不得用部分扫描结果启动新任务。 | [#558 设计 §4](../../../docs/design-bash-task-lifecycle.md#4-storage-and-recovery)、`pkg/tasks/registry.go`、`pkg/tasks/launch.go`、`pkg/tasks/worker.go` |
| S16 | **收尾后才发布退出事实**：独立 TA worker 以自有句柄启动一个独立命令组，整个命令作为一次 `/bin/sh -c` 的单个参数。观察 shell 退出但不回收组长；属主向该组发送 TERM、必要时升级 KILL，回收后只做存在性探测。仅在组已消失时才发布终态；普通 `exit 137` 不是 SIGKILL。已启动后的错误若无法确认收尾，保留名额且不重跑。输出 EOF 不是完成信号，最终排空有时间界限。带输入的独立启动只将匿名管道传给命令的 stdin；启动 VM 可在写完并关闭管道后退出。 | [#558 设计 §2](../../../docs/design-bash-task-lifecycle.md#2-shell-execution-boundary) |
| S17 | **取消请求不等于终态**：仅按当前会话的任务 ID 写 `cancel`。持有 `route.lock` 后重读结果；已有终态或已撤销则不写。重复请求不覆盖已有标记；结果损坏或读取异常时返回错误。只由持有进程句柄的 worker 确认并发布终态；请求、未知状态和等待者退出都不能释放名额。 | [#558 设计 §4](../../../docs/design-bash-task-lifecycle.md#4-storage-and-recovery) |
| S18 | **交接只提交一次**：在 `route.lock` 内先读已有 `route.json` 和终态。已认领且 `owner.lock` 明确冲突才可判定运行；未认领保留等待，I/O 错误不视作持锁。终态或未知选 `foreground`；取消中或已到执行截止则不交接；只有仍运行且前台预算耗尽才写 `handed_off`。锁内不等待；现有路由不可改写。 | [#558 设计 §3–4](../../../docs/design-bash-task-lifecycle.md#4-storage-and-recovery)、`pkg/tasks/route.go` |
| S19 | **等待只观察**：按当前会话的任务 ID 读取状态；一项就绪即返回该轮所有就绪项。零预算读取快照；等待到期返回该轮全量快照，取消等待只结束等待者。不写路由或取消标记；未知可查询但不能释放名额或确认投递。 | [#558 设计 §3](../../../docs/design-bash-task-lifecycle.md#3-tool-and-model-contract)、`pkg/tasks/registry.go` |
| S20 | **启动确认**：持有 `.registry.lock` 回收并检查 10 个名额上限，再独占创建任务目录，依序落盘调用 ID、启动时间、执行截止和许可，才允许独立启动。启动确认最多等 3 秒；启动失败或超时只撤销尚未认领的许可。认领赢得竞争则保留同一 ID，不重试。需要返回失败时区分尚无 ID 与已有持久 ID。 | [#558 设计 §4](../../../docs/design-bash-task-lifecycle.md#4-storage-and-recovery)、`pkg/tasks/registry.go` |
| S21 | **完成候选与回执**：只扫描 `handed_off` 且有合法终态的记录；有效 `receipt.json` 跳过投递但不隐藏任务。回执使用 `<任务 ID>:terminal` 和两个非空 WAL entry ID，已存回执不覆盖，损坏记录使扫描失败。候选只是记录层查询，须由消费者验证整个工具批次已持久配对，待事件输入及成功模型响应落盘后持会话 turn 锁写入回执。 | `pkg/tasks/route.go`、`pkg/tasks/receipt.go`、[#558 设计 §5](../../../docs/design-bash-task-lifecycle.md#5-dispatch-and-delivery) |
| S22 | **核实 WAL 投递证据**：持有当前会话的 turn 锁时，从真实 WAL（不是压缩快照）检查交接任务的原始调用。只有同一 assistant 批次的每个调用都有结果，才释放该批次的完成候选；无锁或会话不匹配不返回证据。回执要求对应的 user 事件或成功的 `task_wait` 结果在 `message.metadata.taskCompletionIds` 中列出待确认的任务 ID，以及随后真实落盘的成功 assistant 响应；元数据不进入模型提示。 | `pkg/session/task_completion.go`、[#558 设计 §5](../../../docs/design-bash-task-lifecycle.md#5-dispatch-and-delivery) |
| S23 | **模型边界投递**：压缩与工具批次写入完成后，下一次模型请求前，优先认领确实进入该请求的阻塞 `task_wait` 结果，其余写入带 `taskCompletion` kind 的 user 输入。快照不认领；事件内容只含任务 ID 与结构化结果。历史 WAL 事件不自动进入模型历史；每次投递显式构建本次请求的输入。成功写入后才发给模型，凭该次请求的真实输入和可执行响应 ID 写回执；流错误、取消、空响应与 WAL 失败不写回执。 | `pkg/agent/task_completion.go`、[#558 设计 §5](../../../docs/design-bash-task-lifecycle.md#5-dispatch-and-delivery) |
| S24 | **空闲唤醒准入**：预览进程的 legacy 和两种 ACP 入口共用外层 agent。只在空闲且用户队列为空时，用不可切换会话的 turn 锁验证候选；无候选不启动模型。只写 `taskCompletion` 输入，不写空 user prompt。失败按会话暂停，直到有效用户请求获准。唤醒终态携带原始 sid，仅发往已协商的 ACP 观察者，不进入 legacy waiter。 | [#558 设计 §5–6](../../../docs/design-bash-task-lifecycle.md#5-dispatch-and-delivery) |

## 2. 目录布局（磁盘现实，非示意）

```
<base>/sessions/--<sanitized-git-root>--/<session-uuid>/
    messages.jsonl              第一行 header，其后 entry 行（append-only）
    messages.jsonl.lock         写入互斥
    messages.jsonl.turn.lock    turn 与恢复互斥（稳定文件，不删除）
    meta.json                   §3.4
    compactions/
        compaction_<entryID>.jsonl     压缩快照（post-compaction 内存消息）
        archived_NNNNN.jsonl           压缩掉的旧消息分页（ai6 history CLI 检索用；原版 CLI 不读）
    toolout/<call-id>.txt       超长工具输出全文（无 session 目录时回退 /tmp）
```

- **根解析**：`git rev-parse --show-toplevel`（cwd 为工作目录）→ 成功用它，失败回退 cwd。
  注意 linked worktree 会在各自根下得到**不同**的 `--…--` 目录（原版注释声称共享，实测不成立；
  ai6 按实测行为实现，见 §1 S3）。
- **sanitize 规则**（逐字对齐原版 `pkg/session/session.go:815-824`）：取 git 根 → `filepath.Clean` → 去掉前导 `/` → 把 `/`、`\`、`:` 全部替换为 `-` → 用 `--…--` 包裹。
- `<base>` = `~/.ai`——**与原版共用同一个根**（会话、run 目录、skill-stats、skills 根）。共用成立的前提是 §3 的兼容外壳：ai6 写出的会话必须能被原版 `ai` 读取（S11）。历史遗留的 `~/.ai6/sessions` 不自动迁移，只在启动时记一条提示。

## 3. 文件格式

### 3.1 header（`messages.jsonl` 第一行）

```json
{"type":"session","version":1,"id":"<uuid>","timestamp":"<RFC3339Nano>",
 "cwd":"<创建时会话目录根>","gitCommit":"<可选>","gitVersion":"<可选>"}
```

- `type` 固定 `session`，`version` 固定 `1`；不识别版本 → 拒绝加载。
- **不写** `parentSession`（fork 不支持）与 `lastCompactionId`（原版无生产写入者）。

### 3.2 entry 公共字段

```json
{"type":"message|compaction|session_info","id":"<uuid>","parentId":"<上一 entry 的 id，首条为 null>",
 "timestamp":"<RFC3339Nano>", "seq": <整数，ai6 追加字段>}
```

- **线性链**：`parentId` 恒为上一 entry 的 ID，形成单链，**不提供** `leafID`/分支/回溯语义（§9 A1）。
- `seq` 是 ai6 的追加字段（严格递增，用于快速回退与去重）；原版忽略未知字段，双方互不影响。
- entry 类型集合：`message` / `compaction` / `session_info`。`branch_summary` **永不写入**。

### 3.3 三类 entry 的 payload

| type | 字段 | 说明 |
|---|---|---|
| `message` | `message` | 单条消息，形状见 §3.5 |
| `session_info` | `name`、`title` | 创建与改名时追加（原版 `CreateSession` 也写，不只 fork） |
| `compaction` | `summary`、`snapshotRef`、`tokensBefore`（可选）、`firstKeptEntryId`（可选） | `snapshotRef` 相对会话目录，值为 `compactions/compaction_<entryID>.jsonl`；`summary` 只作人类可读副本，重建以快照为准 |

- `tokensBefore` / `firstKeptEntryId`：原版只有读取路径（`pkg/session/entries.go:66-67,192`），无生产写入。ai6 **写**这两个字段属于超集，登记 `tests/ORIGIN.md`。

### 3.4 `meta.json`

```json
{"id":"<uuid>","name":"…","title":"…","createdAt":"…","updatedAt":"…","messageCount":N,
 "workspace":"<启动时绑定的 git 根>","currentWorkdir":"<当前工作目录>","role":"<创建时的 role，空=默认>"}
```

- `currentWorkdir` 是 **resume 恢复工作目录的唯一来源**（S5）。
- `meta.json` 与 `messages.jsonl` 都缺 → 会话不存在；只有 `messages.jsonl` → 反推 meta（`id` 取目录名，`currentWorkdir` 取 header `cwd`）。

### 3.5 消息形状（持久化层）

| role | 必备字段 | 说明 |
|---|---|---|
| `user` | `content`（text blocks 或 string）、`metadata.kind` | `kind` 取值见下 |
| `assistant` | `content` blocks（含 `toolCall` block：`{id,type,name,arguments:<map>}`）、`usage`（可选） | `arguments` 是 **map，不是 JSON 字符串**；无顶层 `toolCalls` 字段 |
| `toolResult` | `toolCallId`、`toolName`、`isError`、`content` | tool 结果**不占** `user`/`assistant` |

- `metadata.kind` 已知取值：`runtimeState`、`compaction_hint`、`canary`（详见 `context-management.md`）；缺失 = 普通用户/助手消息。
- 每条消息回放时可带 `entryId`（S9）。
- 原版文档里的 `toolCalls` 顶层字段示例是**错的**，以本节为准。

## 4. 写入语义（crash-safe）

1. 追加：加 `messages.jsonl.lock` → 写一行 → `fsync` → 释放锁。
2. 压缩：先写快照文件（`compactions/compaction_<entryID>.jsonl`，临时文件 + rename） → 再追加 `compaction` entry → 更新 `meta.json`。
3. 崩溃恢复：重放到最后一个完整行；半行截断丢弃。时间戳/顺序由 `seq` 与文件顺序共同约束。
4. **禁止**：为「整理格式」重写 `messages.jsonl`（S1）。唯一允许的重写是首行 header 缺失的修复——但按 S2 应拒绝加载，因此实际不产生重写路径。

## 5. 加载与 `/resume` 四步水合

```
load(sessionID):
  1. 读 meta.json → 绑定 currentWorkdir（缺失回退 workspace，再回退 header.cwd）
  2. 读 messages.jsonl → 从头回放到尾：message 追加、compaction 用快照重建、session_info 只取元数据
  3. 以 sessionID + cwd 为 key 重建 system prompt 与 agent-context prefix
  4. 用新会话目录与 prefix/thinking 重建 compactor
  5. 向前端回放历史（replay 只发给请求连接）
```

- **忙时拒绝**：当前 agent 有在途 turn 时 `session/load` 返回 `-32600`，不打断在途 turn。
- **`session/new`**：新建 `<uuid>` 目录 + header + `session_info` + `meta.json`；`cwd` 参数接受但忽略（workspace 启动时绑定）。
- **compaction entry 回放**：`snapshotRef` 存在 → 直接读快照；不存在（历史文件或手工构造）→ 退化为 `[Previous conversation summary]` 前缀 + `summary` 文本重建，并保留其后 entry。
### 5.1 lazy 加载（必须实现，S12）

```
load(sessionID):
  0. 读文件首行 header（单独预读，不读全文）
  1. 从文件末尾取 256KB 窗口，向后扫描 JSONL 行
  2. 找到最近的 compaction entry → 停止；找不到则窗口翻倍（512KB / 1MB / …）
     直到找到或覆盖整个文件（→ 全量加载）
  3. 若有快照：读 compactions/compaction_<entryID>.jsonl，逐条重建成 message entry
     （合成 ID，线性链），把 compaction entry 挂在其后
  4. 追加 compaction 之后的 recent entries；首个 recent entry 的 parentId
     若指向未加载的 entry，则改指 compaction entry（无 compaction 则置 null）
  5. 得到「快照 + 近期」的可用历史 → recent messages → 重建 prompt/prefix/compactor
```

- **`EnsureFullyLoaded` 边界**：需要完整历史的操作（`/messages` 的 index→entryId 解析、`ai history` 查询、导出）在入口处显式升级为全量加载，加载后标记「已全量」避免重复扫描。
  **压缩不在其中**：压缩只针对当前可见上下文（最近快照 + 其后 entry），与原版 `buildSessionContext` / `compactNow` 语义一致；
  未被加载的早期消息不参与摘要/归档，也不会被改写（S6），原版 `ai history` 仍能读到它们。
- **水合只吃压缩口径的上下文**：`/resume` 第 5 步与 ACP `session/load` 的历史回放，
  取的是 `session_actor.context_state(store)`（重走一次上面的 lazy 扫描：快照/摘要 + 其后 entry，
  等价原版 `buildSessionContext`），**不是** actor 的全量状态（`s` / `ensure_fully_loaded` / `replay`）。
  全量状态含压缩前的全部 `message`（S6 保留的旧历史），拿它水合会让被压掉的旧历史整段复活
  （实测 `session-a1797427714702-15327-1`：WAL 340 条 message + 1 条 compaction，resume 后
  首个 `llm_request_json` 341 条 / 592060 B）；`/messages`、`ai history` 与 UI 的 history 回放
  会把同一个 store 升级成全量，视图也不能因此改变。决定见 DECISIONS D-12。
- **快照可信度判据（读侧 `session/actor.ta snapshot_usable`）**：快照首条非空行**是摘要消息**
  （`metadata.kind` ∈ {`compactionSummary`,`branchSummary`}，或文本以
  `The conversation history before this point was compacted …` / `The following is a summary of a branch …` /
  `[Previous conversation summary]` 开头）→ 直接用；不是摘要而且 compaction entry 的 `summary` 非空
  → 判为「旧版二进制写的压缩前快照」，丢弃 + warn `legacy pre-compaction snapshot ignored`，
  退化成快照缺失分支（`[Previous conversation summary]\n\n` + `summary` + compaction 之后的 entry）。
  `summary` 为空时保守照用（无从区分「老格式」与「摘要缺失」，原版两者都无）。
  判据接在 `snapshot_join`（唯一的「快照 + compaction + 其后 entry」拼接点），
  lazy 尾扫与 `visible_from_log` 都命中。决定见 DECISIONS D-13a/b/c。
- **尾窗首行**：与 `pkg/session/lazy.go:141-147` 一致 —— 窗口起点落在行中间时首行是半行，
  **解析失败才丢**；起点恰好落在整行起点时保留该行（否则会丢掉该窗口里唯一的 compaction
  entry，逼出一次多余的窗口翻倍读）。DECISIONS D-13d。
- **不得**在全量路径之外读全文：常见 resume 的 IO 必须与文件总大小基本无关。
- 全量加载只发生在上面第 2 步失败（无 compaction entry）或 `EnsureFullyLoaded` 被调用时。

## 6. 压缩落盘（与 `context-management.md` 的分工）

本文件只规定**落什么**，不规定**怎么切**：

- 快照：`compactions/compaction_<entryID>.jsonl`，JSONL，每行一条 post-compaction 消息（与 `messages.jsonl` 的消息形状一致）。
  **首行必须是摘要消息**（`modules/context/compact.ta` 的 `summary_message` 或 `src/deps.ta` 的
  `compact_summary_message`：`compact_summary_prefix` + `summary` + `compact_summary_suffix`），
  其后才是保留的近期消息 —— 原版 `pkg/app/rpc_message_handlers.go:97` 传给快照的 RecentMessages
  本身就含摘要。少了这条，读侧按 §5.1 的可信度判据会把它当旧版快照丢弃。
- 归档：被压缩掉的旧消息写入 `compactions/archived_NNNNN.jsonl` 分页（`archived_%05d`，按已有 `archived_` 前缀文件计数 +1，无单页容量上限），
  行形状就是原版 `AgentMessage` 单行 JSON（无 header / 无 `type`/`seq`/`parentId`），写失败只 warn、不阻断压缩 —— 逐字对齐 `pkg/compact/compact.go:592-635`。
  **读侧边界（原版代码事实，非 ai6 取舍）**：原版 `ai history` 只检索 `messages.jsonl` entry 与 compaction 快照，**不读 `archived_*.jsonl`**
  （`pkg/session/history.go:212-288`，且 `pkg/compact/compact.go:566-583` 的 `archiveNote` 文案与原版实现自相矛盾）；
  归档页专属检索由 W8 的 ai6 `history` CLI 提供。
- 上下文尾部：压缩后追加 `compaction_hint` user 消息（`metadata.kind=compaction_hint`），summary 前插 `ai history` 恢复指引（`pkg/compact/compact.go:490-527,566-588`）——两者都进 `messages.jsonl`，因此**影响后续请求的尾部，但不改前缀**。
- 完整工具输出：超长结果截断后全文落 `toolout/<call-id>.txt`，marker 指引 `read` 回读（`pkg/agent/tool_output.go:54-99,130-170`）。

## 7. 列表与查询

- `ls` 读 `meta.json`（缺失反推），按 `updatedAt` 排序；`currentWorkdir`/`role` 可展示。
- 会话检索（`history windows/read/search`）**ai6 侧**要读 `archived_*.jsonl` 与快照（原版不读归档页，见 §6）；**命令面属于 `history-cli.md`（P1，可能延后），但归档文件必须按本节落盘**，否则后续补命令时无数据可读。

## 8. 可观察行为（验收向量来源）

| # | 可观察行为 | 观察方式 |
|---|---|---|
| O1 | 同一目录（含不同写法、尾斜杠、`..`）→ 同一个 `--<sanitized>--`；两个 linked worktree → **各自独立**的 `--<sanitized>--`（与原版实测一致）；非 git 目录 → 回退 cwd 基名路径 | 文件系统断言 |
| O2 | 非 git 目录下起 `serve`，目录名基于 cwd | 同上 |
| O3 | `messages.jsonl` 第一行是 `type=session,version=1`；后续每行 `parentId` 串成单链 | 读文件 |
| O4 | `/resume` 曾 `cd` 到子目录的会话后，工具执行的工作目录即 `meta.json.currentWorkdir` | fake 工具记录 cwd |
| O5 | `/resume` 后第一条 prompt 的请求里带旧历史（不是空上下文） | fake LLM 记录请求体 |
| O6 | 压缩后 `messages.jsonl` 行数**只增不减**，旧 message 行仍在；`compactions/compaction_<id>.jsonl` 与之对应 | 读文件 |
| O7 | 压缩后 `compactions/archived_00001.jsonl` 出现且包含被压缩消息 | 读文件 |
| O8 | 同一 ID 连续压缩两次，两个快照文件名不同（不覆盖） | 读文件 |
| O9 | SIGKILL 后重启：会话可加载，最后一条半行被丢弃，无损坏 | kill -9 场景 |
| O10 | 超长工具输出：历史里是截断文本 + marker，`toolout/<call-id>.txt` 有全文 | fake 工具返回大输出 |
| O11 | 有在途 turn 时 `session/load` 返回 `-32600`，turn 正常完成 | 并发场景 |
| O12 | 10MB 的 `messages.jsonl`：resume 只读尾部窗口（加载 entry 数与读取字节数远小于文件总量） | 加载计数 / trace |
| O13 | 同一会话分别用原版 `ai` 与 ai6 加载，得到相同可见消息序列（S11 双向可读） | 交叉加载断言 |

## 9. 有意偏离（同步 `tests/ORIGIN.md`）

| # | 偏离 | 理由 |
|---|---|---|
| A1 | **不实现 fork / rewind / entry 树 / `branch_summary`**：无 `leafID`、无 `ForkSessionFrom`、无 `parentSession`、不写 `branch_summary` | 用户决定：实际几乎不用。`parentId` 保留为线性链，仅为格式兼容 |
| A2 | **不实现旧格式（纯消息 JSONL）迁移** | ai6 无历史包袱；遇到无 header 文件直接报错 |
| A3 | 不实现旧格式（纯消息 JSONL）迁移，也不实现 `branch_summary` 回放 | ai6 无历史包袱；遇到无 header 文件直接报错 |
| A4 | **不写 `lastCompactionId`**（原版也无生产写入者） | 避免写出无人读的字段 |
| A5 | 追加字段 `seq` 与 `parentId` 线性链 | ai6 内部需要快速回退；原版忽略未知字段，双向兼容 |
| A6 | `<base>` 用 `~/.ai`，与原版共用会话/run/skill-stats 根 | 用户决定：对外接口不变则文件格式属内部实现，共用才能让原版 `ai ls`/`ai history` 直接看到 ai6 会话；前提是 S11 双向可读。旧 `~/.ai6` 数据不自动迁移 |

## 10. 实现进度（2026-11-28 更新）

已闭合（Phase A 前段）：

| 项 | 落地点 |
|---|---|
| 目录 sanitize（git 根 → `--<path>--`）+ base 切 `~/.ai` | A2：`modules/session/wal/paths` 向量、`modules/ctl/paths.ta`、`src/deps.ta` |
| header 行 + entry `type/id/parentId/timestamp(+seq)`、五类 entry | A3：`modules/session/format.ta`、`modules/session/actor.ta` |
| `meta.json`（`workspace`/`currentWorkdir`/`role`/`messageCount`…） | A2：`modules/session/actor.ta`、`tests/vectors/session/wal/meta.json` |
| 快照 `compactions/compaction_<entryID>.jsonl`（写）；读按 `snapshotRef` | A3 |
| agent 只发语义，编码归 session owner | A3：`modules/agent/loop.ta`、`src/deps.ta` |
| 旧 trio（`types/wal/state.ta`）退场 | A3（已删除） |
| legacy 无-ID 行跳过 + warn；未知 content block warn | A2/A3 |
| `timestamp` 用 RFC3339Nano（UTC），与原版 `entries.go` 一致 | A3 返工 |

仍缺（按施工序）：

| 缺口 | 现状锚点 | 归属 |
|---|---|---|
| `/resume` 只切 id 与 server session，不恢复 CWD、不重建 prefix/compactor | `src/deps.ta` | Phase B–C |
| 无 `toolout/` 全文落盘（只截断） | `modules/tools/exec.ta` | Phase F / G1.11 |
| 压缩的 `compaction_hint` / summary 前 `ai history` 指引未产出；压缩后 agent 内存上下文未替换 | `modules/context/compact.ta`、`src/deps.ta` | W6 / G6.6、G6.12、G6.13 |
| 原版 `ai ls` 看不到 ai6 起的 run（ai6 写 `id.json`/`status.json`，原版读 `run.json`） | `modules/ctl/paths.ta` | W3 / G3.1 |

已完成（A1–A6，供对照）：格式层与懒加载、追加写 + `.lock` + fsync、归档分页、旧 `~/.ai6` 只提示。

> 本表只记事实；修复顺序与拆分由 `.pge/tasks/` 的任务书决定。
