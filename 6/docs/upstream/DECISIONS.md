# DECISIONS —— 原版设计 × ai6 现状：需要用户拍板的取舍

> **状态：20 篇全部核实完毕**（16 篇顶层 + 4 篇 ADR；`evolve-*` 5 篇按用户指示跳过，`archive/` 4 篇留待最后）。
> 事实标准：原版代码 @ `ae5b307`。逐篇证据：`docs/upstream/analysis/<doc>.md`（A 声明 / B 判定 / C 文档漏写 / D 与 ai6 差异 / E 建议 / F 问题）。
> 判定分布（20 篇合计）：约 100+ 条声明中约 55% 准确、28% 部分准确、6% 与代码冲突、11% 未实现/过时。
>
> 本节按「**P0 必须你定** / **P1 我按建议默认（可否决）** / **P2 明确不做** / **P2 仅记录**」分级。

---

## 运行期仓库根解析（用户要求）

会话目录保留常规工作树及 linked worktree 各自的根目录语义，运行期向上查找 `.git`，不启动 Git；特殊 Git 环境变量和非标准布局不保证兼容。控制客户端不为加载 agent 而探测工作区。

## 当前契约：ACP 模型身份

模型 catalog 的 value 与 currentValue 使用 `provider/id`；同名模型不得混淆。兼容唯一匹配的裸 ID，歧义时拒绝；新建和加载时读取实际活动模型。详见 `docs/design/rpc-protocol.md` §3.4。

## 当前契约：跨连接 steer 与 abort

同一 run 的连接可用 steer 请求取消活动 turn，待其收尾后优先启动新输入；`/abort` 只请求取消，不提交新输入。follow-up 不取消。每个 prompt 保留独立响应槽；ACP `session/cancel` 仍受活动请求的连接归属限制。取消是协作式的，不能回滚副作用，取消 `task_wait` 不会停止其后台任务。

## #558：ACP 外层事件隔离

stdio 与 Unix socket 的生产 ACP server 在启动外部 prompt 时分配 turn ID，并把 ID 和延迟响应一起记在 server 状态里。每个 turn 的独立桥持有自己的 sink，终态后退出，只将 `user` 事件镜像到 legacy ctl。只有当前绑定的 `user` 终态才能结束 prompt；`task_wake` 只向协商过的连接发送 `_task_wake_end`，不占用 prompt 响应槽。Unix socket 由 Hub 按连接记录协商结果。

ACP prompt 入队时携带自己的 sink；外层不能修改在途回合的路由。忙时 `steer` 取消当前回合并优先执行新输入，每个请求保留独立响应槽。真实 wake 接入见下文「空闲唤醒准入」。

## #558：默认托管执行

持久会话的 `bash` 以 turn 的 session ID 构造会话任务库，原始 WAL call ID 写入意图；与主程序配套的独立 worker 认领后运行。前台终态或超出预算的存活任务必须先持久化选路，再返回结果。仅当当前角色允许 `task_wait` 和 `task_kill` 时才交接；没有控制权限仍留在前台。

## #558：托管执行预算

前台执行硬截止后的结果包含已终止任务 ID，不建议为同一调用使用 tmux 重跑；交接仍只适用于存活任务。

启动前区分省略与显式零：省略的硬截止为 14400 秒，零为无截止。显式正数仍是从启动算起的执行硬截止（上限 14400 秒）；仅在 120 秒前台预算先耗尽时才可交接。非法参数在启动前拒绝。

## #558：工具调用批次的 WAL 确认

两棵运行时共用 [设计 §4](../../../docs/design-bash-task-lifecycle.md#4-storage-and-recovery)：完整有序的批次写入一条普通 assistant 消息，成功确认才可启动 worker。确认失败不重试执行，不把被拒绝的批次加入内存上下文。TA 沿用 session actor 的同步回执，不新增记录类型。S14 的非阻塞 turn 锁由 session actor 持有，覆盖压缩可见历史刷新、缺失结果修复和 turn 落盘；独立压缩用同一把锁刷新 WAL 并写入；压缩条目确认后才发布新上下文和成功结果。`/new` 只在 session owner 确认切换后通知 agent 与观察端。

## #558：任务启动许可与名额

采用 [会话契约 S15](../design/session-and-resume.md#1-不变量) 的 Go 兼容标记。TA 的 registry 恢复和 worker 通过同目录 rename 竞争，不用进程 PID 或进程内状态猜测是否启动。终态与撤销标记都保留，扫描失败不得以部分名额继续。结果读取按 worker 实际写出的字段名和时间格式验证，不承诺接受 Go JSON 解码器宽容处理的手写变体。worker 持有 `owner.lock` 时读取意图、认领及执行，终态在 `route.lock` 下提交；失败不补发许可。

## #558：托管命令的进程组收尾

按 [会话契约 S16](../design/session-and-resume.md#1-不变量)，TA 独立 worker 持有命令组长的 `Proc`，用 `process.exited` 观察退出但不回收，先 TERM 后 KILL，再用 `process.wait_group` 确认组消失。Go 的 guardian 与 TA 直接保留组长共用磁盘终态，不共用进程能力。stdout 与 stderr 合为一条最多保留 64 KiB 的日志，不以 EOF 判断完成；无法确认收尾则不写终态。用同一安装根的 `tavm` 启动私有预编译 worker 映像；不在启动时编译，不新增公开命令。

## #558：托管命令的 stdin

独立启动时把已批准的 stdin（含 sudo 输入）经匿名管道传入；输入不进入 argv、环境或任务记录。不需要输入时仍接 `/dev/null`。父端关闭写端后提供 EOF，worker 读取及收尾不依赖启动 VM 存活。独立启动 API 只增加写端能力，不把观察用 PID 变成可发信号的能力。

## #558：取消请求

按 [会话契约 S17](../design/session-and-resume.md#1-不变量)，请求方只提交 Go 兼容的 `cancel` 标记。和终态提交共用 `route.lock`，锁内重读，已有终态或已撤销时不写；重复请求只读已有标记。不会从磁盘 PID 发信号，也不会把请求写成终态。Go 在加锁前也检查终态，TA 以锁内检查防止晚到请求落盘。

## #558：任务观察和原子交接

按 [会话契约 S18](../design/session-and-resume.md#1-不变量)，终态、取消和选路共用 `route.lock`。会话 WAL 的 S14 锁使用 `Option` 表示是否持有，以便使用 TinyActor 的不透明 `FileLock`。TA 另区分未认领的许可与已认领的运行状态；探测 `owner.lock` 时只承认上游明确返回的 `busy`，普通 I/O 故障报错。路由使用 Go 的 `route.json` 格式，已提交后不改写。截止时间与 worker 共用 RFC3339Nano 转换，亚毫秒向上取整。

## #558：只读等待

按会话契约 S19，显式等待只读当前会话的任务观察值，不走选路入口。使用单调等待预算，阻塞只挂起调用 actor；取消不写任务状态。投递确认由后续接入层负责，不在等待器写回执。

## #558：工具调用身份

按 S13，工具执行依赖直接接收当前 turn 的会话 ID 和 WAL 批次中同一个调用 ID。工作目录或装配层可变会话状态不能代替 turn 身份；不新增 WAL 或 ACP 字段。

## #558：启动事务

按会话契约 S20，启动确认持有 registry 锁，使用单调时钟，不根据启动 API 返回的 PID 发信号。竞争者只在 `try_lock` 明确返回 `busy` 时挂起 actor，不能堵住负责认领的 VM 调度线程。若操作失败，只有确认未派生或撤销赢得竞争才报告未启动；若已认领或无法确认，必须带回同一持久 ID，不能重新执行。调用方传入持久会话任务根和原始 call ID。

## #558：完成候选与回执

按 S21 复用 Go 的 `receipt.json`；由持 turn 锁的消费者落盘，任务记录层只判断终态、路由和回执，不根据输出推断 WAL 配对。按 S22 会话 owner 只在匹配的 turn 内从 WAL 核实整批配对、结构化任务 ID 与模型响应引用，不以快照替代证据。组装适配器将两侧证据交叉验证；候选只含结构化终态，不将命令输出当成新指令。按 S23 在 `send_request` 边界持久化输入，收到可执行且已提交的响应才确认。

## #558：空闲唤醒准入

按 S24，legacy、stdio 与 Unix 请求共用一个外层 actor。周期信号只是目录提示：仅在当前会话的 turn 锁内验证配对和回执，忙时不启动模型。失败按会话暂停空闲唤醒，直到有效用户请求获准。终态携带原始 sid，经两种 ACP 入口投到已协商的观察者，不使用 legacy prompt 镜像。

## #558：等待参数与外层终态

`task_wait` 对空字符串 cursor 按省略处理，非空字符串仅用于分页快照。工具失败作为结果交给模型，外层 turn 继续按模型和执行的最终终态报告，不将已处理的工具失败升级为 turn 失败。

## ✅ 用户已拍板（2026-11-27，以此为准）

| # | 决定 | 备注 |
|---|---|---|
| Q1 | **按原版**：每进程一个 `App` + 一个长寿命 `Agent`，turn 只是消息驱动、状态不随 turn 销毁 | 结构性根因，先改 |
| Q2 | **收敛**：只保留 ACP 单协议，`Conn` 抽象 stdio / Unix socket；`ls/send/watch/kill` 变成 ACP client | ctl JSONL 退场 |
| Q3 | **做**：`session/load` 真水合（CWD → prompt/prefix → 历史 → compactor） | 失忆主症 |
| Q4 | **(c) 折中**：线性 WAL + 原版兼容外壳（header、`meta.json`、git 根 sanitize 目录、快照按 entryID 命名） | 见下「fork/rewind」 |
| Q5 | **接受**：git 根 sanitize 目录 + resume 恢复 CWD | |
| Q6 | **严格按原版设计**：真 ask-LLM（超时/失败兜底）、canary、官方摘要模板、3 次重试、archived 分页、`compaction_hint`、`toolout/`、`/compact` 三态、按 token 切分（`KeepRecentTokens=20000`、强制 30%） | 上下文管理是核心功能，不简化 |
| Q7 | **确认按原版**：前缀冻结 + skills 先于 instructions + 真实实现 `ctx_build` | |

**附加硬约束（用户强调）**

1. **`/resume` 必须完整支持**（实际使用中最重要的一条）；目录行为按原版（git 根 sanitize + `meta.json` cwd 恢复）。
2. **fork / rewind 不做**（用户实际几乎不碰）→ 因此 entry **树**、`branch_summary`、`leafID`、`ForkSessionFrom` 可明确跳过；Q4(c) 范围因此缩小为「线性 + 兼容外壳 + 一个可选 `parentId` 字段预留」。`/fork` 返回明确 unsupported 并写入 `tests/ORIGIN.md`。
3. **前缀缓存友好性是硬指标**：命中与不命中价格天差地别。设计必须写成可检查的不变量（前缀每 session 冻结一次、消息只追加、压缩 ask 的请求前缀与正常 turn 逐字相同、不在 turn 中途重排任何 system/前缀内容）。

---

## ✅ 第二轮问答（2026-11-27，覆盖之前所有「待确认」）

| # | 问题 | 用户答复 | 落到哪里 |
|---|---|---|---|
| 1 | base 目录 | **用 `~/.ai`**（与原版共用）。理由：对外接口不变时，文件格式属内部实现 | `session-and-resume.md` S11/S12、A6；`agent-control.md` A6；`history-cli.md` A5；`prompt-injection.md` A8 |
| 2 | AGENTS.md 查找范围 | **按原版**：仅 `<cwd>/.ai/AGENTS.md` + `<cwd>/AGENTS.md` 两级，不递归父目录、不截断 | `prompt-injection.md` §5 |
| 3 | canary 强制压缩失败 | **按代码事实**：不重试、不二次压缩；canary 留历史，下次 ask 再触发；idle 路径不重试 | `context-management.md` §3 |
| 4 | 安全面 | **可以不做 hooks**（含 `destructive_guard` 的 ai6 版本）；`allowedRoots` 收紧保留，登记 ORIGIN | `security-and-simplification.md` §4 |
| 5 | role 目录 | **不内建**：role 全部来自 `~/.ai/roles/<name>/`，其中 `example`/`orchestrator`/`validator` 是指向项目 `roles/*` 的符号链接，`claw`/`coder`/`reviewer` 是实目录；用户可自建 | `role-and-instructions.md` §2.2 |
| 6 | session 大文件 | **必须 lazy 加载**（自上次 compaction 点加载），不得全量读；`EnsureFullyLoaded` 仅用于需要全量的路径 | `session-and-resume.md` S12 + §5.1 |
| 7 | 测试覆盖率 | **后续要补，可延后但不放弃**：先以来源追踪为主门，覆盖率门按原版 `pkg/` 82% 排 P1 | `test-strategy.md` A2 |

> 附带结论：共用 `~/.ai` 使「ai6 写出的会话必须能被原版 `ai` 读取」成为硬约束（S11）；这条同时是格式正确性的最好验收向量（O13 交叉加载）。

---

## P0 —— 阻塞架构整改（已定，保留原分析供溯源）

### Q1 内核形态：单进程单 `App` + 长寿命 `Agent`（原版）还是每 turn 新 actor（ai6 现状）

原版（代码事实）：
- `serve` 每进程只有一个 `App` 与一个**长寿命** `Agent`；多客户端经 `Hub` 接到同一 ACP server；turn 结束进程不退出（`pkg/app/protocol.go:26-45`、`pkg/transport/hub.go:61-72`、`subcommand/run/run.go:383-390`）。
- `ai acp` **不是裸 stdio 管道**：它同时注册 run meta、events 镜像与 Unix control socket，所以能被 `ai ls/send/watch` 看见（`subcommand/acp/acp.go:5-8`、`subcommand/run/run.go:113-130`）。
- `Agent` 持有 messages/queue/cancel 是**进程级状态**；turn 只是它的一个执行片段。

ai6 现状：`serve` 用 wrapper actor，每 turn `agent_loop.run_turn` 新建 actor（`src/deps.ta:733-755`、`modules/agent/loop.ta:959-963`）；ACP `start_turn` 亦然（`src/main.ta:718-722`）——**这是「失忆」类问题的结构性根源**。

**建议：按原版改成进程级长寿命 agent actor**（turn 只是消息驱动，状态不随 turn 销毁）。风险：`modules/agent/loop.ta` 与 `src/deps.ta`/`src/main.ta` 都要改，ctl 与 acp 两条路径同时受影响。

### Q2 协议与传输：收敛到 ACP + 可替换 `Conn`，还是保留 ctl JSONL 双前端

原版：**唯一 public protocol 是 ACP**；transport 可替换（stdio / Unix socket / hub）；`serve/watch/send/kill` 都是「ACP over Unix socket」的本地 client（`pkg/protocol/acp.go:231-252`、`pkg/transport/unixsocket.go:26`、`subcommand/send/send.go:71-84`）。ctl 不是独立协议。旧 `pkg/rpc` 已移除（`subcommand/run` 取代）。

ai6 现状：ACP 只有 stdio（`src/acp_io.ta:1-4`）；`serve/watch/send/kill` 走**自建 TCP loopback JSONL**（`src/transport.ta:1-3`、`modules/ctl/protocol.ta:1-2`）；两套协议两套语义。

**建议：收敛为单协议**——ACP 为唯一协议，`Conn` 抽象出 stdio / Unix socket 两种；ctl 控制面（kill/ls/subscribe）也走 ACP（原版用 `_turn_end`、`__seq`、`run.json` 扫描实现）。**这是 D1/D2 的根因，也是「ACP 前端失忆」的一半原因。**
影响：`modules/ctl/*` 大半重写或降级为薄 client；`ai ls/send/watch/kill` 的 CLI 语义要按原版重核。

**#547 过渡决策**：非空 `acpSocket` 表示 run 已声明 ACP，不以握手结果重新判定协议。在线 `send/watch` 失败即报错；只在未声明 ACP 时沿用旧 ctl 路径。`kill` 保留既有清理分支，避免握手故障阻止清理。此步未移除 TCP 监听。

### Q3 `session/load` 是否 P0 做「真水合」

原版（`pkg/app/rpc_session_handlers.go`、`rpc_helpers.go:99-140`）：`session/load` 会
① 恢复 CWD → ② 重建 system prompt / agent-context prefix → ③ 把历史灌进 `RecentMessages` → ④ 按新 session 目录**重建 compactor**；然后才回放 UI 历史。
ai6 现状：只回放 WAL 给前端（`modules/acp/server.ta:151-175`），agent 上下文**没有装载**→ ACP 客户端 resume 后表现为「失忆」。

**建议：P0 必做**（这是用户最初报告的核心症状）。

### Q4 会话存储：entry 树还是线性 WAL

| 维度 | 原版 | ai6 |
|---|---|---|
| 结构 | **entry 树**：`parentId` + `leafID`，entry 类型 `session/message/compaction/branch_summary/session_info` | 线性 WAL `seq/type/ts/payload`，3 种 type |
| 目录 | `~/.ai/sessions/--<git 根 sanitize>--/<uuid>/`（跨 worktree 共享）+ `meta.json` | `~/.ai6/sessions/<uuid>/`（UUID 平铺） |
| 装载 | lazy 尾部扫描 + synthetic entry + `EnsureFullyLoaded` | `Init` 全量读 |
| 快照 | `compactions/compaction_<entryID>.jsonl` | `snapshot-<seq>.json` |
| 派生 | fork（`ForkSessionFrom`）/ rewind / 树回溯 / `branch_summary` | 全缺（`/fork` 返回 unsupported，`src/deps.ta:1504`） |

**选项**：(a) 完整移植树；(b) 保持线性、永久放弃 fork/rewind；(c) **折中**：线性 WAL + 原版兼容外壳（header、`meta.json` 含 role/cwd、git 根 sanitize 目录、快照按 entryID 命名），树列为后续。
**建议：(c)**。理由：直接解决 resume CWD 与 ACP 前端按目录取历史，不动内核；树模型与 fork 待 ACP 水合稳定后再评估。

### Q5 session 根目录 + resume 是否恢复 CWD

**建议：两者都按原版**（git 根 sanitize 目录；`meta.json.currentWorkdir` 恢复 CWD）。若拒绝 sanitize，需接受「同一仓库不同 worktree 互相看不见 session」。

### Q6 压缩链路的完整性（「失忆」体感的主要来源之一）

| 项 | 原版 | ai6 现状 | 建议 |
|---|---|---|---|
| ask-LLM 决策 | 真问 LLM：10min/2min 超时、Done 校验、ask 失败则直接压缩兜底 | `ask` 注入 `fn(){true}`（`src/deps.ta:1667`）——**从不真问** | **P0 补齐** |
| 摘要调用 | 3 次重试 + thinking 兜底 + cache-friendly 前缀 + 官方 64 行模板 | 单次调用 + 一句话 prompt（`modules/context/compact.ta:13`） | **P0 补模板与重试** |
| canary 退化检测 | 每次压缩后种 canary，recall 失败强制再压缩 | 全仓无 canary | **P0 补** |
| 归档与召回 | `archived_NNNNN.jsonl` 分页、`compaction_hint` 尾消息、`toolout/` 完整输出落盘、`ai history` 分页 | 全缺（压缩后历史不可召回） | hint + toolout + archived **P0**；`ai history` 见 Q12 |
| `/compact` 三态 | 空闲同步 / streaming 返回 `{"status":"queued"}` / 失败 error | 只有同步 | P1 |
| 切分策略 | 按 token（`KeepRecentTokens=20000`，强制 30% 切分） | 固定保留最近 5 条 | P1，建议先按 token |

### Q7 Prompt 前缀：冻结 + 顺序 + 真实实现

代码事实（`pkg/app/rpc_helpers.go:37-75`、`builder.go:133-164`）：
- `<agent:skills>` + `<agent:instructions>` 拼成**一条 user 消息前缀**，按 `sessionID + cwd` **冻结**；注释明确：重建会丢供应商前缀缓存、并让压缩 ask 与正常 turn 发散。
- 顺序 **skills 先、instructions 后**；ai6 设计写反（`docs/modules/06-agent.md`）。
- ai6 真实 deps 的 `ctx_build` 是**恒等函数**（`src/deps.ta:1655`），只有 fake 产出前缀（`tests/fake_agent.ta:588-594`）→ **实现缺口**，不只是设计分歧。

**建议：P0** —— 前缀冻结 + skills 先 + 真实实现 `ctx_build`，三处一起改。

---

## P1 —— 我按下面默认执行，你不反对就不用回

| # | 项 | 我的默认 |
|---|---|---|
| Q8 | `/find_skill` 排序与统计 | 移植原版：topN=10、7 级 relevance rank、usage 统计 + `0.5^(1/4)` 衰减（现为字典序、无统计）；文档里的 7/24 是错的 |
| Q9 | `AGENTS.md` loader / role 装配 | 按原版补 instructions loader 与 `--role` → system prompt 装配；`middlewares`/hooks **不做** |
| Q10 | `/env` | 补：bash 子进程作用域、不写进程环境、secret 只回请求方且**不入会话历史**。注意 ai6 现在「命令回复进 replay entries 并广播」，**必须同时改掉**，否则 secret 落历史 |
| Q11 | `ai history` / `session-history` skill | 先延后（依赖 Q4 的存储外壳）；在 `tests/ORIGIN.md` 记为 deferred，而非「等价」 |
| Q12 | 补 `models` / `login-codex` 子命令 | 补 `models`（小成本）；`login-codex` 按原版 OAuth 流程，**refresh + 代理不做**（写 ORIGIN） |
| Q13 | fork / rewind | 跟随 Q4 选 (c) 时延后；`/fork` 继续返回明确 unsupported |
| Q14 | 契约确认 | 接受原版「catalog 放 `result`、不 emit `config_option_update`」与「`_turn_end` 是统一 turn 边界」为正式契约 |
| Q15 | `watch --since` | 承认它是读 `events.jsonl` 的文件旁路（原版事实），不强行并入 ACP |

---

## P2 —— 建议明确「不做」（写进 ORIGIN 作有意偏离）

| 项 | 依据 |
|---|---|
| planner / evolve 全套 | 原版只是 `scripts/evolve_loop.sh` 的输入；用户已定 evolve 不做 |
| workflow engine（ADR002 全部） | 原版与 ai6 都无实现，纯计划 |
| tmux 自动清理 / `start_subagent` / `wait_all_sessions` / stale kill（ADR003 主体） | 原版无实现证据；ai6 ctl 不创建 tmux |
| middleware / hooks（role-design 的扩展点） | 与 ai6 `Deps` 注入模型重叠，收益低 |
| Codex OAuth refresh + 代理支持 | 可写 ORIGIN 作有意简化 |
| `.ag/` 存储、pluggable backend registry、performance 表 | 原版无可实现证据 |

---

## P2 —— 原版文档自身错误（仅记录：说明「文档不能照抄」）

| 文档 | 与代码冲突/过时之处 |
|---|---|
| `session-format.md` | `parentSession` 是**路径**不是 UUID；role 为 `user/assistant/toolResult` 且 tool call 是 content block（`arguments` 为 map）；`AgentState` 不持久化；`lastCompactionId`/`branch_summary`/`firstKeptEntryId`/`tokensBefore` **无生产写入者** |
| `context-management.md` | 阈值并非不可配置（`Config.LLMDecide` 可覆盖）；无 `llmDecideAnswer` 缓存；`EstimateTokens` 纯 `chars/4`（无 usage 回灌）；summary 并非总在 recent；`checkpoint_manager.go` **不存在** |
| `skill-progressive-disclosure.md` | topN 实为 10（非 7）；冷启动上限 10（非 24）；`<agent:skills>` 是**冻结**前缀（非每轮重排） |
| `test-strategy.md` | 文件表大面积过时；`make test` 实为 `go test ./pkg/... -timeout 30s`；E2E 默认 provider 与文档写法冲突 |
| `review-async-behavior-steer-events-autobg.md` | 主体机制**已回退**：无 `DrainEvent`/`eventQueue`/`popEvent`/`detach`；HEAD 的 steer = cancel + 新 prompt |
| `design-history-cli.md` | run ID 注入是 `<agent:runtime_state/>` 内 `run_id:`；skill 手册 144 行（非 ~50）；`--local`/`origin` 未实现 |
| `planner-system-prompt.md` | 5 级容错兜底（非严格拒绝）；多目标仅 WARN；8KB 预算只在 prompt 无代码校验 |
| `README.md`（upstream） | ADR002/003 在本表标 Superseded，但 ADR 文件本体仍写 Accepted |
| `role-design.md` | `--role` 由 run 解析后转发 serve（非 acp）；`/resume` 不重载 role；缺 system_prompt 只告警回退 |
| `ai-agent-control.md` | `watch --follow` 是 ACP stream 而非文件 poll；slash 走 `app.commands.Register` allow-list |
| `architecture.md` | `pkg/rpc`/`pkg/run` 目录不存在；ExecutorPool 无 per-tool timeout（工具自理）；system prompt/prefix 建一次不重建；entry 无 `truncate` 类型 |
| `rpc-protocol.md` | `config_option_update` 无 emit；catalog 在 result 里三种拼写；`send --wait` 实际等 `_turn_end` |
---

## 2026-12-16 施工单 P0-1 / P0-2（runaway turn 复盘）—— 无需拍板，按原版搬 + 偏离登记

来源：`docs/design/2026-12-16-runaway-and-trace-fixes.md`。两条都属「照原版补回」，
不需要新的取舍；下表只记录**实现时撞上的取舍点**与结论（细节与锚点在
`tests/ORIGIN.md#fix/ta-assistant-text-guard`）。

| # | 取舍点 | 结论 | 理由 |
|---|---|---|---|
| D1 | assistant 一步里 `thinking` / `text` / `toolCalls` 的落盘顺序 | 照原版 `buildContentBlocks`：content block = `thinking` → `text`，`toolCalls` 仍走 payload 顶层字段 | R4.12/R6.8 的 WAL 形制不变，只补回被丢掉的 text/thinking；`toolCalls` 在顶层是 TA 既有形制，改它要动 session 兼容面 |
| D2 | tool loop guard 的签名哈希口径 | 原版 `hashAny`（`json.Marshal` 重排键序）；TA 对 raw `argumentsJson` 求 sha256 | TA 侧没有「反序列化再规范序列化」这一层；影响「哪两次算同签名」，不影响拦截策略与反馈文案。登记为偏离 |
| D3 | 阈值（连续 6 / 反馈 2 / 模式 4）可配性 | 只保留原版默认值，常量写死 | TA 的 `types.Prompt` 无 `LoopConfig` 载体；加字段会波及 `modules/acp/server.ta` 等并行批次文件（本次禁改） |
| D4 | 硬中断的 WAL 落盘时机 | 在 R4.12 那条 assistant 记录**写入之前**判定，直接落「去掉 toolCalls + abort 说明 + `stopReason=aborted`」的单条 | 最终持久态与 Go 一致（Go 也回写 session），且不产生"先写带 toolCalls 再撤销"的中间态 |
| D5 | 后台阈值：`tool_loop_guard_triggered` trace 登记 | 本次只 emit，**不**登记进 `modules/trace/config.ta#known_events()` | 该文件属并行批次 P0-4 范围；生产 `prod_emit` 会过滤未登记事件名，需后续补登记才能在生产 trace 里看到 |
| D6 | ACP `_loop_guard` producer | 本次不发（协议层 `LoopGuard`/`loop_guard_update` 已存在但无 producer） | 新增 `types.TurnEvent` 变体会破坏 `modules/acp/server.ta adapt_event` 的穷尽 match（并行批次文件）；作为后续项登记 |

验收口径（施工单原文）：P0-1 = 新 run 的 session 里出现「text + toolCall」消息（离线向量
`agent/assistant-text-thinking` 覆盖）；P0-2 = 假 LLM 向量「连续同签名 7 次触发软反馈、第 3 轮硬中断；
输出变化时不中断；周期 2/3 各一条」（`agent/tool-loop-guard-{consecutive,polling,pattern2,pattern3}`）。
真实 run 复跑（步数下降）需真模型，本次未跑，属 opt-in 门。

---

## 增补（2026-12-16）：run-away turn 施工单 ta 侧三项取舍（P0-3 / P0-4 / P1-1）

来源：`docs/design/2026-12-16-runaway-and-trace-fixes.md`（3 个跑疯 run 的复盘）。

这几条不是「原版 vs ai6 文档分歧」，是实现时必须在两种修法里选一个，故补登记。

| # | 项 | 候选修法 | 选定 | 理由 |

|---|---|---|---|---|

| D-1 | P0-3 `llm_request_json` 被 clip 到 10K（相邻请求无法 diff） | (a) 给 `llm_request_json` 单独抬上限／按 `bytes` 写旁路文件 + trace 里记 path+sha；(b) 超限时改发**结构化摘要**（逐条 message 的 index/role/sha256/head + tools 名） | **(b)** | (a) 撞两堵硬墙：tinyactor sink payload 上限 ~64 KiB（超限整条 drop，实测请求体 125–226 KiB 装不下），且 emit 点在 `modules/agent/**`（本轮禁改，旁路写文件要在那里加）。摘要体 ~5.7 KiB，落在事件预算内，且 `sha256` 足以做「新增哪条 / 哪条变了」的 diff |

| D-2 | P0-4 默认事件集与 Go 不一致 | 改 `default_state()` vs 改 emit 点 | **改 `default_state()`**，排除 `text_delta`/`thinking_delta`/`tool_call_delta` + `llm_response_json` | emit 点不动（`modules/agent/**` 只按开关过滤），被排除的事件仍在目录里、`enable` 可开；对齐 `pkg/traceevent/config.go:241-283` defaultEnabledEvents |

| D-3 | P1-1 `ai send /abort` 「骗人」 | (a) 让 CLI 在收 result 帧前无限等；(b) 对 slash 文本开一个短窗（2s）读回帧，非 slash 保持 fire-and-forget | **(b)** | (a) 会让普通 prompt 也等（`send-nonwait-fire-and-forget` 向量的 `frames_before_return:2` 契约作废）。slash 命令在 server 侧必然回一帧（`CommandOk` → result，`CommandFail` → error），短窗内无帧才回落 fire-and-forget；未知名 slash 同理回落 |

P1-1 的另一半（turn 进行中 `/abort` 是否真停）若需改 agent 侧 cancel 路径，超出本轮 B 批允许范围，未改，登记在

`tests/ORIGIN.md`「B 批」节的「已知限制」。`--wait /abort` 命中成功路径后仍等不到「完成」信号（result 帧不是 turn 结束，见

`acp/send-wait-turn-end` 向量）→ 仍走既有超时，本次不改。

---

## 增补（2026-12-17）：`llm_request_json` 全量可观测（环外旁路 + compaction 请求体）

来源：实测 run `a1797427714702-15327-1`（`~/.ai/runs/.../trace-000001.bin`）。三件事：
环的硬天花板（`max_payload_bytes()`=32752）装不下 118–357 KiB 的真实请求体、
compaction 的 ask/summary 两次 LLM 调用完全没有 `llm_request_json`、以及
「节点摘要只留首 8 + 尾 8 条」后中段消息无法取证。细节与锚点在 `tests/ORIGIN.md`「D 批」。

| # | 项 | 候选修法 | 选定 | 理由 |
|---|---|---|---|---|

| D-4 | 超预算请求体的**原文**去哪（摘要只有 sha，取不回内容） | (a) 只留 `digest` 摘要、不留原文；(b) 原文写 `<trace_dir>/blobs/req-<sha16>.json`（内容寻址），事件里补 `json_blob` 相对路径，`digest.body_sha256` 仍留在事件里互验 | **(b)** | (a) 等于放弃取证与相邻 diff 的原文回溯。(b) 的代价只有磁盘：同 body 天然去重（文件名就是 sha 前缀），单 run 总量上限 64 MiB（按 mtime 从最旧删），写入走 tmp→rename 不会留半截文件。事件本体仍然是 `digest`（~6 KiB），环安全上限一条不变 |
| D-5 | 旁路写盘放哪一层 | (a) `modules/trace/types.ta` 的 `to_payload` 里落盘；(b) 装配层 `src/deps.ta` 的 emit 闭包（`trace_emit_prod`）包一层 `blob.enrich` | **(b)** | (a) 会让 `types.ta` 从纯函数变成有副作用（它 import 里刻意没有 fs），且 `to_payload` 在 dozens 处测试里被当成纯函数调。(b) 生产只有一个 emit 入口，副作用集中在装配层。判据 `types.over_budget(fields)` 仍由 `types.ta` 提供（与 `normalize_fields` 同源，不会出现「事件里没原文、环外也没备份」） |
| D-6 | compaction 的 ask/summary 请求体事件名 | (a) 新造 `compaction_request_json` 事件名（要登记 `known_events` 与默认事件集）；(b) 复用既有 `llm_request_json` + `source` 字段区分 `ask`/`summary` | **(b)** | `llm_request_json` 已在默认事件集里（原版对齐），复用不必动 `trace/config.ta`；`source` 与同 span 的 `llm_call` B/E 对齐，读侧按 `source` 过滤即可。span 沿用 `auto-compaction-<sid>-<source>`，与那一对 B/E 同名 |

未做/限制（如实登记）：blob 是**按 trace_dir 存**的、不在 Perfetto 里（要看原文得读 jsonl 的
`json_blob` 路径）；写盘失败不补事件（事件里就没 `json_blob`，摘要的 `body_sha256` 仍在）；
`prune` 的 mtime 粒度是秒（`fs_lib.stat_mtime`），同一秒内落的多份 blob 裁剪顺序不定，
唯一后果是留旧不留新、总量仍收敛到上限内。

| D-7 | compaction 的 `kept`（压缩后的可见消息）怎么跨过 `Deps.walAppend` 这道只收一个语义对象的接缝 | (a) 给 `agent_types.Deps` 加一个 `sessionAppendCompaction` 字段；(b) 把 `kept` 放进 compaction 语义对象，只有 `wal_append` 闭包读它、写进 session 的 compaction 快照（WAL 正文与 trace 镜像都不含） | **(b)** | (a) 要改 `agent_types.Deps`，192 处 `Deps(...)` 构造点全部跟着崩（本轮禁改面太大）。(b) 语义对象本来就是「会话侧语义」的载体（`op`/`summary`/`archived`/`tokensBefore` 同理），多一个 `kept` 不新增接缝。代价：`tests/deps_test.ta` 的 W6-FINAL/F1 把整条语义 `json.write` 当 WAL 文本比对，改成 compaction 条目只比 `archived`（断言意图「隐藏 result 不进归档页、不被当新消息重写」原样保留） |
| D-8 | 隐藏消息（agent loop 的 `hidden:` role 前缀）在快照里怎么表示 | (a) 照内存原样写 `role: "hidden:toolResult"`；(b) 还原裸 role + `metadata.agentVisible=false` | **(b)** | (a) 会被 `format.decode_message` 判 `unsupported message role` 整行丢弃（快照少行 = 上下文缺失）。(b) 是原版形制（`pkg/compact/compact_tools.go:59 WithVisibility(false, …)`，`pkg/context/conversion.go:27` 在转 LLM 消息时跳过）。**如实登记缺口**：TA 目前没有 `agentVisible` 的读取方（转 LLM 消息那步还没按它过滤），所以隐藏消息 resume 后重新可见——这一条要和「新 run 历史回灌」一起做，登记在 ORIGIN「D 批」已知限制 |

---

## 增补（2026-12-17）：serve / acp 的 stderr 落盘 `<run>/stderr.log`（D-9）

来源：现场 run `a1797427714702-15327-1` 的 OOM 复盘。tinyactor C 层的现场报告
（`** CRASH pid N: 'oom` + 栈、`tavm: actor heap arena exhausted …`、
`gc_heap_report` 的 arena walk 直方图）是 `write(2, …)` 直出**进程 stderr** 的
（`vendor/tinyactor/src/scheduler.c crash_report_write`，pin `49ca8c6` 起还有
autopsy 的 arena walk）；而 `ai serve` 多由 `ai serve --detach`、watchdog、工具转发
拉起，stderr 一进黑洞，进程内 actor OOM 的第一现场就永久丢了（watchdog 只把
`actor OOM` 一行摘要写进 `crash.log`）。实测探针：`TA_ACTOR_HEAP=65536` 下
`ai serve` 直接吐 14 行 autopsy 到 stderr，一个字都不落盘。

| # | 项 | 候选修法 | 选定 | 理由 |
|---|---|---|---|---|

| D-9 | stderr 落盘放哪一层 | (a) TA 进程内 `dup2`/把 stderr 换成文件；(b) `bin/ai` 这一层 fork + FIFO + `tee`，收尾按 pid 认领 run 目录搬成 `<run>/stderr.log` | **(b)** | (a) 走不通：TA 标准库没有 `dup2`/fd 重定向（`src/builtin.c` 无 dup 族、`lib/file.ta` 不返回可 dup 的 fd、`io.raw_from_fd` 只接受已有 fd），`crash_report_write` 又绕过 TA 直写 fd 2。而 `bin/ai` 就在**进程外边**，且 run 目录名（run id）与 fd 2 之间只有「pid → `run.json`」这一跳可对。(b) 的 `tee` 还顺带保住了「终端照旧看到 stderr」——`tests/daily_smoke.sh:817`、`tests/real_smoke.sh:295` 等 4 个 smoke 都在 grep serve 的终端 stderr |

实现要点（`6/bin/ai`，`serve_stderr_capture`）：只拦 `serve|acp` 两个子命令（其余仍是原来的
`exec` 直通）；`stderr → FIFO → tee -a <hidden> >&2`；落盘文件先用带**子进程 pid** 的隐藏名
`$HOME/.ai/runs/.ai-stderr-<pid>.log`（run 目录名是 run id，wrapper 事前不知道），子进程收尾后
按 `run.json` 里的 `"pid"` 认领 run 目录（先试 run id 形制 `a*-<pid>-*` 的快路，再 `grep -lE`
全扫兜底），`mv` 成 `<run>/stderr.log`；空文件不搬。**取材期地址**（进程还活着时）：
`<home>/.ai/runs/.ai-stderr-<run.json pid>.log`，serve/acp 一旦退出就搬到 run 目录里。

未做/限制（如实登记）：① 认领靠 pid → pid 复用（极端情况：认领前该 run 目录被
`prune` 掉）时不搬，日志留在隐藏名处不丢；② wrapper 自己不再是 `exec` 直通，白多一层 `/bin/sh`
进程，`ai serve --detach` 的 pid 语义不变（`run.json` 的 `pid` 仍是 tavm 子进程，`kill`/`status`
/`ai send` 都按它）；③ 异步列表的 stdin 会被 sh 换成 `/dev/null`（dash 连 `0<&0` 都不认），
acp 的 JSON-RPC 走 stdin，所以先 `exec 3<&0` 再让子进程 `0<&3`——不这么写 `ai acp` 直接哑；
④ 子进程若 fork 出孙进程攥着 stderr，FIFO 不 EOF，wrapper 等 2s 强制收尾（必要时截断 tail）。

补充（实测教训）：FIFO **不能**放 `~/.ai/runs/` 里——`tests/sudo_env_smoke.sh:502` 的
`sweep`（密文清扫，遍历整个隔离 HOME）`open()` 到这个**无写端**的 FIFO 就永久阻塞，
`make smoke` 卡死 30 分钟（实测）。改放 `${TMPDIR:-/tmp}/ai6-stderr-$$.fifo`（0700，
`umask 077` 下 mkfifo），隐藏日志仍在 `~/.ai/runs/`（普通文件，可安全遍历），收尾删 FIFO。

---

## 增补（2026-12-18）：ACP turn 入口的历史回灌 + `metadata.agentVisible` 读侧（D-10）

来源：现场 run `a1797434635841-39423-1`。`run.json` 的 session 是**旧 run** 的
`session-a1797427714702-15327-1-1797427714776`，而 trace 里首个 `llm_request_json`
只有 4 条消息 / 4874 token；该 turn 跑了 7.5 分钟、64 次 tool，几乎全花在
`ai history` 重建上下文。历史回灌此前只挂在 ACP `session/load` 上
（`handle_load` → `hydrate_session` → `acp_load_hydrate`）；绕过 load 的入口
（新 run 直接在旧 sid 上 `session/prompt`）首请求就只剩 system + 新消息，且
`deps.set_session_id` 会把 `run.json` 的 session 字段改写成旧 sid
（`src/deps.ta:512 record_session_fs`，load 失败也已改），prompt 随后写进旧 WAL。

| # | 项 | 候选修法 | 选定 | 理由 |
|---|---|---|---|---|
| D-10a | 历史回灌挂在哪 | (a) 继续只靠客户端发 `session/load`；(b) ACP turn 入口补一次「本进程首次为该 sid 起 turn」的水合 | **(b)** | (a) 依赖客户端（实测客户端会跳过 load / load 失败也照发 prompt），且 `session/new` 每个 run 造全新 sid，历史必然丢。(b) 与 `/resume` 的 O5（`cmd_resume` → `ensure_fully_loaded` → `decode_history` → `AgentResumeHydrated`）同语义，覆盖所有绕过 load 的入口 |
| D-10b | 水合放哪只 actor | (a) `start_turn` 内联（acp_server actor）；(b) reuse broker 内联；(c) broker 未命中时 spawn 一只**一次性 actor** 跑水合 | **(c)** | (a)(b) 都踩裸 recv：`session_actor.switch_session` 是 `match recv() { 'ready …}`、`deps.agent_deps_current` 是 `match recv() { d -> d }`（通配，队首什么都收），在别人的邮箱里跑会把排队的消息当头弹掉——`acp_server` 邮箱里是协议消息，broker 邮箱里是 `AcpReuseStart`（调用方于是永远等不到 `AcpReuseStarted`）。这与 run `a1797425511300-23178-1` 的 steer 偷消息（#529）同型。一次性 actor 的邮箱只有自己的回包，broker 侧用带标签的 `AcpHydrateDone` 收 |
| D-10c | `metadata.agentVisible=false` 怎么读回 | (a) `hydrate.ta` import `loop.ta` 复用 `HIDDEN_ROLE_PREFIX`；(b) 本地定义同值常量并注释指向写侧 | **(b)** | (a) 循环依赖（`loop.ta` → `hydrate.ta`）。(b) 一个常量字符串，注释里钉住写侧位置（`modules/agent/loop.ta:1064`、`modules/session/actor.ta:940`）。下游不必改：两个请求构造点都已按 `hidden:` 前缀过滤（`src/deps.ta:2295`、`modules/agent/loop.ta:1958 visible_llm_messages`） |

实现要点：
- `6/src/main.ta`：`pub fn acp_turn_hydrate(rd, registry, sid, sink) -> Bool`（sid_box 不等时
  先 `deps.set_session_id`；`session_actor.replay` 后 `wal_has_history` 为假即返回 false 走原路径，
  否则 `acp_load_hydrate`）；`acp_reuse_start_one` 在 registry **未命中**时才调
  `acp_hydrate_isolated(hydrate)` 并重查 registry；`acp_runtime_with_registry` 的 `start_turn`
  闭包把 `fn() { acp_turn_hydrate(rd, acp_registry, prompt_sid, acp_mirror) }` 传给 broker
  （新增 `acp_reuse_start_hydrated`；旧的 5 参 `acp_real_start_turn_reuse_broker` 保留为
  `hydrate = fn() { false }`，测试调用点不动）。
- `6/modules/agent/hydrate.ta`：`role_of(m)` 在 `metadata.agentVisible == false` 时给 role
  加 `hidden:` 前缀（`decode_canonical` 用它构造 `llm.Message`）。

未做/限制：① 只按 registry 未命中判「首次」——同进程第二个 turn 不起水合（常驻 actor 的上下文
已在内存）；② WAL 可见消息为 0 且无压缩摘要时仍走原路径（不起额外 actor）；③ 原版还有
`userVisible`/`priority` 的消费方，本仓仍无；④ 水合多一层 spawn（每 sid 每进程一次）。
向量与变异验证见 `tests/ORIGIN.md`「D 批 D-e」。

---

## 增补（2026-12-19）：watchdog 覆盖面 + 崩溃时 live 快照（D-11）

来源：现场 run `a1797434635841-39423-1` 的 `crash.log` 只有一行
`watchdog acp-server exited reason=crash:oom`。`core_watches`（`6/src/main.ta`）只挂
hub / acp-server / unix-acceptor / ctl-server / agent 五个，**session owner 与每个 sid 的
常驻 ACP agent actor 都不在 watch 清单**里——而这两个正是当时的内存嫌疑面
（session owner 每次 append 都 `str.concat(log_text, line)`，124 次累计 churn ≈62MB；
常驻 agent 各持 71K token 上下文）。于是「谁 OOM」只能猜。

| # | 项 | 候选修法 | 选定 | 理由 |
|---|---|---|---|---|
| D-11a | session owner 怎么进 watch 清单 | (a) 在 `core_watches` 里按 `deps.session_store_of(rd)` 的 `Store(pid)` 追加；(b) 让 session actor 自己注册 | **(a)** | 装配点已经拿得到 `rd`，`Store(pid)` 就是那个 actor 的 pid；store 可能为 nil（L1 假装配），nil 时返回空列表，不挂空 watch |
| D-11b | 每 sid 常驻 agent actor 怎么进 | (a) 装配期一次性 watch 全部 sid；(b) registry 在 `AcpPutAgent` 时用 `watchdog.add` 补挂 | **(b)** | (a) 不可能：agent actor 是跑到一半才 spawn 的（`acp_load_hydrate` / `acp_real_start_turn`），装配期还没有 pid。(b) registry 本来就独占 sid→pid 映射 |
| D-11c | 补挂的目标退出要不要触发止损（`on_crash` → cancel 全部 agent + mark run failed） | (a) 一视同仁 escalate；(b) 补挂带 `escalate=false`，只记 crash.log | **(b)** | 一个 sid 的 agent 崩掉只废掉那个 session，不该把整个 run 标 failed（acp-server 自己死了才走 promote 止损）。静态 watch 维持 escalate=true，语义不变 |
| D-11d | 快照记什么 | (a) 逐 actor 的 live/heap 数值；(b) TA 侧可观测量（WAL 字节数、压缩次数、常驻 agent 数） | **(b)** | (a) 做不到：pin `49ca8c6` 的 tinyactor **没有把 per-actor heap/live 暴露给 TA**——`vendor/tinyactor/src/builtin.c:240-259` 只注册 9 个原语（self/spawn/send/recv/recv_after/recv_peek/recv_commit/monitor/spawn_monitor），全库 `external fn` 无 heap/gc/stat 相关；`gc_heap_report(Proc*)` / `Proc.mbox_bytes` 只在 C 侧（`ta.h:336/1152`），且 `vendor/` 不入库、`make vendor` 会覆盖。**逐 actor 的 arena/heap 直方图走 vendor 的 OOM autopsy（写进程 stderr → `<run>/stderr.log`，见 D-9）**，(b) 只补 autopsy 给不出的三个「当时多大」 |

实现要点：
- `6/modules/ctl/watchdog.ta`：`WatchAdd(name, pid, escalate)` + `pub fn add(wd, name, pid, escalate)`
  （运行期补挂，fire-and-forget）；`loop` 里 DOWN 时先把 `names` 查到名字写退出行，再
  `on_down(name, reason, escalate)`（**每次** DOWN 都回调，含 normal），最后按
  「非 normal && escalate」才 `on_crash(name)`；静态 watch 的 escalate 缺省 true。
  `start_with` / 新增 `start_with_down(on_down, on_crash, log_line, watches)` 返回看门狗自己的
  pid（供 `add`）。
- `6/src/main.ta`：`pub fn session_watch(rd)`（D-11a，名字 `session`）追加进 `core_watches`；
  `pub fn acp_agent_registry_watch(registry, wd)`（D-11b，settle 后由装配方调）+ 新增
  `AcpRegistryWatch` / `AcpAgentCount` / `AcpAgentCounted` 消息，registry 在 `AcpPutAgent` 里
  `watchdog.add(wd, "agent/<sid>", pid, false)`（D-11c）；`pub fn snapshot_line(rd, acp_reg, name)`
  → `watchdog snapshot after=<name> wal_bytes=<n> compactions=<n> agents=<n>`（D-11d）；
  `core_on_down` 在**一次性 actor** 里算这行再交给 `crash_logger(dir)`（`session_actor.wal_size`
  / `compactions` / `acp_agent_count` 都是裸 `recv`，在 watchdog 邮箱里跑会吞掉排队的 DOWN）。
  两个装配点（`serve_acp_socket`、`acp_register_and_listen`）都改成
  `watchdog.start_with_down(...)` 并把返回的 pid 交给 registry。

未做/限制（如实登记）：① per-actor 的 live/heap **数值**拿不到（见 D-11d），要等 vendor 暴露
才有；② 快照是一次性 actor 里 best-effort 写的——真 OOM 时 `spawn` 本身可能失败，那就只剩
退出行 + `<run>/stderr.log` 的 autopsy；③ `acp_agent_count` 用 `recv_after(1000)`，只保证
「registry 已死时 1s 内返回 -1」，不重试；④ 补挂的 `agent/<sid>` 只在 `AcpPutAgent` 那一刻
挂上——registry 建 watch 之前的 agent 不会回溯（prod 装配序是先起 watchdog 再交给 registry，
L1 测试亦同）；⑤ reap 掉的 agent 也走 `WatchAdd` 那几个 ref，字典不删条目（只加不删，与
`AcpPutAgent` 语义一致；长 run 多 sid 时 `names` 字典随 sid 数增长）。
向量与变异验证见 `tests/ORIGIN.md`「D 批 D-f」。

---

| # | 项 | 候选修法 | 选定 | 理由 |
|---|---|---|---|---|

| D-12 | 恢复水合的上下文从哪来 | (a) `/resume` 沿用 `ensure_fully_loaded` → 全量状态；(b) 水合侧在 `hydrate.decode_history` 里按 compaction entry 截断；(c) session owner 新增 `context_state`，重走一次 lazy 扫描返回压缩口径视图 | **(c)** | (a) 实测错：`session-a1797427714702-15327-1`（WAL 340 条 message + 1 条 compaction）resume 后首个 `llm_request_json` 341 条 / 592060 B，压缩前的 199 条全回来了。(b) 走不通：被压掉的旧消息只留在 WAL（S6 不改写历史），压缩后的可见消息（`kept`）只在 `compactions/compaction_<id>.jsonl` 快照里，纯函数层拿不到；按 compaction entry「取其后」还会漏掉「保留的近期消息」（那些 entry 在 WAL 里位于 compaction 之前）。(c) 天然可用：`load_lazy`（S12 尾扫 + `snapshot_join`）本来就是原版 `LoadSession`→`lazy.go`→`buildSessionContext` 的口径，与 ACP `session/load` 的 D2 路径同源；且不看 actor 的 `s`，避开两处「`s` 含全部历史」：

**`s` 什么时候会不等于上下文**：① `ensure_fully_loaded` 之后（`/messages` 的 index→entryId、`ai history`、导出都会升级，UI 的 history 回放也在同一个 store 上做）；② 进程内刚压缩（`format.apply` 对 compaction 只移动指针、`messages` 原样保留）。这两种情况下 `replay(store)` 都返回整段历史，拿它水合就是复活。

实现（`modules/session/actor.ta`）：`ContextMsg(reply)` 在 owner 里跑 `load_lazy(deps, id, wal_path)` 并把视图回给调用方，**不动 actor 自己的 `s`/`log_text`**（全量状态仍留给需要完整 entry 的入口）；`pub fn context_state(store)` 是对外的唯一入口。接线三处：`src/deps.ta` 的 `/resume`（S5 ③④ 原来调 `ensure_fully_loaded`）、`src/main.ta` 的 ACP `session/load`（`hydrate_session`，原来是 `replay`，同一个 store 已被 UI history 回放升级过）、`src/main.ta` 的 ACP turn 入口 `acp_turn_hydrate`（D-10 新 run 起旧 session 的路径，原来也是 `replay`）。成本：每次水合多一次尾扫（256KB 起，S12 已规定 resume 的 IO 不得与文件总大小挂钩，压缩前的旧 entry 不读）。

未做/限制（如实登记）：① 水合仍**不做** `metadata.agentVisible` 过滤（见 ORIGIN「D 批 D-c」的已知限制，与 D-10 读侧配套）；② 手工构造的 legacy compaction（无 `snapshotRef`）按 `snapshot_join` 回落成「摘要 + 其后 entry」，与 `session-and-resume.md` §5 一致，但「保留的近期消息」无从恢复——原版 `FirstKeptEntryID` 分支 TA 未实现（无此字段写入方）；③ 快照本身若是旧版代码写的（压缩前消息），视图照旧复活——那是 `f2e1311` 写入侧修掉的，D-12 只管读侧。

## 增补（2026-12-20）：旧版压缩快照的读侧判据 + 尾窗首行 / 摘要回退 / `/compact` 快照摘要（D-13）

来源：PR #533（`bd73611`）合入后的端到端复验。隔离 HOME + fake LLM `/resume`
`session-a1797427714702-15327-1-1797427714776` 后首个 `llm_request_json` 仍是 347 条 / 555433 B、
摘要 0 处 —— D-12 的「压缩口径」没错，但那个 session 的 compaction 快照（seq 200，
`compactions/compaction_a1797434202227-15327-219.jsonl`，199 行）**是 #530 之前的二进制写的**，
行行都是压缩前消息，读侧无条件相信它，于是压缩前历史整段复活。D-12 的限制 ③ 当时如实记了
「旧版快照照旧复活」，现在必须修。

| # | 项 | 候选修法 | 选定 | 理由 |
|---|---|---|---|---|
| D-13a | 旧版快照怎么识别 | (a) 按文件 mtime / 写入版本号；(b) 快照首条非空行是不是摘要消息；(c) 快照行数 vs entry 的 `kept` 计数 | **(b)**，并加「entry 的 `summary` 非空」为与条件 | (a) 磁盘上没有版本号，mtime 只是猜测；(c) 存量 entry 没有 `kept` 计数（那些字段是本轮新加的，老 entry 只有 summary+snapshotRef）。语料统计（3656 个 compaction 快照）：3547 摘要开头、107「非摘要开头 + `summary` 非空」（全为 ta 旧版，349KB–936KB）、2「非摘要开头 + `summary` 空」——后者无从区分是「更老的写侧」还是「摘要本身就是空」，保守照用快照 |
| D-13b | 判据接在哪条路径 | (a) 每个拼快照的点各写一遍；(b) 只接 `snapshot_join`（唯一的「快照 + compaction + 其后 entry」拼接点） | **(b)** | 覆盖 lazy 尾扫 `join_canonical`、`visible_from_log`、以及无 `seq` 老 WAL（文件小于尾窗时也走 `join_canonical`）；`legacy_fold` 自己那份 `snapshot_entries` 只在无 compaction 可拼接时用，不接。代价：`vectors/session/wal/legacy-load.json` 的 fixture 快照得从裸消息改成真实写侧形状（摘要消息开头），断言文本随之改，条目数与顺序不变 |
| D-13c | 丢弃快照之后退化成什么 | (a) 报错让人手工修；(b) 退化成原版「无 `snapshotRef` 的历史文件」分支：`[Previous conversation summary]\n\n` + `summary`，再接 compaction 之后的 entry | **(b)** | (a) 把老 session 变成不可 resume；(b) 与原版 `buildSessionContext` 的 fallback 同形，且「保留的近期消息」仍从 WAL 的 compaction 之后拿得到。同时 `warn("legacy pre-compaction snapshot ignored")` 留痕 |
| D-13d | 尾窗首行丢弃条件 | (a) 首行「可用（能解析成 entry）」就丢（当时的写法）；(b) 与 `pkg/session/lazy.go:141-147` 一致：**解析失败才丢** | **(b)** | 实测 4 次 `skip legacy WAL line in lazy window` 假警告 = (a) 的副作用；且窗口起点恰好落在整行起点时会把该窗口里唯一的 compaction 丢掉，逼出一次多余的窗口翻倍读（变异验证：`window reads: 262144|262421`） |
| D-13e | `hydrate.decode_history` 的「有没有摘要」判据 | (a) 有非 `message` kind 的条目（当时写法）；(b) 只数 `compactionSummary` / `branchSummary` | **(b)** | (a) 里 `runtimeState` 也非 `message`，把 `has_summary` 变成恒真 → 摘要回退永不触发（实测 `messages[1]` 是 `<agent:skills>` 就是这个后果）。这是本仓**自己**的判据错，原版按 kind 分派的逻辑照 (b) |
| D-13f | `/compact`（`src/deps.ta cmd_compact`）写的快照 | (a) 只写 `kept`；(b) 首条补摘要消息 | **(b)** | (a) 在 D-13a 落地后会被读侧判成旧版快照丢掉（快照里没有摘要、entry `summary` 非空），`/compact` 白做。摘要文本用 `format.compact_summary_prefix()` + `summary` + `format.compact_summary_suffix()`，与 `modules/context/compact.ta` 的 `summary_message` 同形；回复计数 `Compacted: N -> M messages` 的 M 随之含摘要（旧向量期望 `1 -> 1` 改 `1 -> 2`）。顺带把三个摘要前缀 + 两个后缀统一放 `modules/session/format.ta`（`compact_/branch_/lazy_summary_prefix()`、`compact_/branch_summary_suffix()`、`is_summary_text()`），`hydrate.ta` 删掉本地 5 个 const |

实现要点：
- `6/modules/session/actor.ta`：新增 `block_text` / `message_text` / `snapshot_usable(deps, centry, text)`
  （首条非空行解析成功且 `metadata.kind` ∉ {compactionSummary, branchSummary} 且 `format.is_summary_text` 为假
  → 视为非摘要；再要求 `entry.summary` 非空才丢，丢时 warn）；`snapshot_join` 里接线；
  `scan_tail` 首行条件改回 `start > 0 && !(usable_first(car(split)))`。
- `6/modules/agent/hydrate.ta`：`has_summary` 只数 `compactionSummary`/`branchSummary`；摘要前缀/后缀改用 `format.*`。
- `6/src/deps.ta`：`cmd_compact` 首条插 `compact_summary_message(summary)`；回复计数用 `kept` 长度。
- `6/modules/session/format.ta`：摘要前缀/后缀常量 + `pub fn` 访问器 + `is_summary_text`（三前缀任一命中）。
- 文档：`docs/design/session-and-resume.md` §5.1 / §6 补「快照可信度判据」「快照首行必须是摘要消息」。

向量与变异验证见 `tests/ORIGIN.md`「fix/ta-legacy-snapshot」。

## 增补（2026-12-17，实测第二轮）：attach OOM 根因 + watch 渲染 + compaction 读写口径（D-14）

真实模型（`opencode/deepseek-v4.1-flash`）+ 真实旧会话 `session-a1797427714702-15327-1`
的端到端复验暴露 7 个问题（报告 `/tmp/ai6-facts/report/REPORT.md` §二）。分支
`fix/ta-legacy-snapshot`。

| # | 项 | 候选修法 | 选定 | 理由 |
|---|---|---|---|---|
| D-14a | attach OOM 的根因在哪 | (a) 只把 `session/load` 的 history 分帧（当时写法）；(b) 找出 spawn 的树拷贝为什么 31 MB | **(b)** | (a) 只是症状之一：`tavm` 记 `copy tree: 31460.3 KiB in 677168 objects`、`need 32215368 B > cap 16384 KiB`，`val_deep_copy` 做**树拷贝**（不保共享），13 个 Runtime 闭包各抓一份 `rd`（4.46 MB）→ ×13 就是 31 MB；actor arena 起步即半满，之后任何一次回调结果都必死（`gc_collect_internal` 用未压缩 `heap_ptr` 估 live，`need = heap_ptr + chunk + stack > cap(64MiB)`）。(b) 落地后 `copy tree` = 10397.9 KiB / `need 10647528 B`，`TA_ACTOR_HEAP=11010048` 也能起，连 attach 7 次全 ok |
| D-14b | 闭包抓 `rd` 怎么去掉 | (a) 给 `rd` 加引用计数共享（vendor 改不了）；(b) 把闭包真正用到的窄值提出来 | **(b)** | `main.ta` 把 `agent_pid`/`sid_box`/`store_ref` 提到 `acp_runtime_with_registry` 顶层；`deps.ta` 新增窄值入口 `agent_pid_of`/`sid_box_of`/`session_switch`/`agent_deps_of_pid`/`commands_set_model`/`set_agent_model_pid`，`set_session_id`/`agent_deps_current`/`set_agent_model`/`command_set_model` 改成委托（调用方语义不变，L1 向量未改期望）。`acp_turn_hydrate(store, sid_box, agent_pid, registry, sid, sink)` 签名随之改 |
| D-14c | `session/load` 的 history 怎么进 actor | (a) 一条消息塞整段（OOM 现场）；(b) 分帧写（每帧若干条 update） | **(b)** | 环/邮箱/事件都有字节上限；帧化顺带让 replay 的 backpressure 自然分层。见 `modules/acp/server.ta`（`write_messages` / `handle_load`） |
| D-14d | 周期快照（`snapshotInterval`）留不留 | (a) 保留但改成写对形状；(b) 删掉整条路径 | **(b)** | 原版 Go 没有周期快照（读侧只认 compaction 快照 + `summary` 回退），ai6 这条路径写的是 `compactions/compaction_<新 entryId>.jsonl`——落进 compaction 命名空间、内容是**压缩前全量**、又不写 WAL entry（无 `snapshotRef` 引用），实测在 342 行旧会话的长任务 run 里产出 745 KB 孤儿文件，读侧还会把它当压缩快照认（I-2）。`Deps.snapshotInterval` 字段、`check_snapshot_interval`/`check_default_interval` 两个内联断言、4 个向量的 `snapshotInterval` 键一并移除 |
| D-14e | watch 的渲染层放哪 | (a) `src/main.ta` 里直接 print；(b) `modules/acp/client.ta` 里做（`pretty_of_line`/`render_step`/`render_end`/`watch_render`），`real_watch` 只传 flag | **(b)** | 事件形状的解码属于 ACP 客户端；L1 可以对纯函数做向量（`tests/acp_client_test.ta`），不必起进程。样式对齐 `subcommand/run/watch_model.go:414,561-589`，不自行发挥 |
| D-14f | 斜杠命令回复怎么给 | (a) 原样吐 JSON；(b) 按命令名渲染成一行 | **(b)**，本轮只覆盖 `/compact`：`compaction done: <before> -> <after> tokens` | 原版 `pkg/app/render.go:29 FormatCommandResult` 至少按命令名/shape 渲染。其它命令的渲染层仍缺，留给后续轮次 |
| D-14g | skill 去重告警 | (a) 每名一行 WARN；(b) 聚合成一行 `WARN skill: N duplicate names skipped (a, b, c)` | **(b)** | 每条进程启动都刷 5 行（真实 HOME 里 skills 重名是常态），把真正的告警淹掉；聚合后信息量不减 |
| D-14h | `/compact` 的 summary 请求为什么破坏前缀缓存 | (a) 继续把消息摊平成一段文本；(b) 带着结构化 `messages` 发（保留 assistant `tool_calls`），末尾追加 compact 指令 | **(b)** | (a) 的历史前缀与上一轮 `llm_request` 对不上：实测正常 turn 请求(146 条)与 summary 请求(88 条) 前 88 条里 39 条不同（assistant 38 + tool 1，summary 那边 `tool_calls` 出现 0 次），**从第 3 条起前缀就岔** → 177 KB 请求整段前缀缓存 miss（trace 里也看不出，只有比对 blob 才发现）。`modules/context/compact.ta` 的 `AskRequest`/`SummaryRequest` 改为带 `messages`，`summary_request` 走 recent + 历史；实测 summary 请求 153 条里 66 条 assistant 都带 `tool_calls`，相邻两轮 `213/213` 逐条相同 |
| D-14i | 请求体摘要里「中段消息看不到」怎么解 | (a) `trace_decode` 加 `--inline-blobs`（vendor，不可改）；(b) 事件里多给一个覆盖全量的紧凑索引 `messages_all` | **(b)** | (a) 环每 worker 64 KiB、事件 payload 天花板 32752 B，118–357 KiB 的请求体物理上塞不进事件；且 vendor 不可改。(b)：单字符串 `index:role:bytes:sha16,…`（≈28 B/条，512 条 ≈ 14 KB < `max_event_bytes` 32000），取字符串不取对象数组是因为 `json.write` 平方级拼接（344 个子对象实测把 arena 打满）；`sha16` 与 `blobs/req-<sha16>.json` 同前缀可回查；`message_count > 512` 退回旧窗口形态。契约见 `docs/modules/08-trace.md` R8.13、`tests/ORIGIN.md` |

实现要点：
- `6/src/main.ta`：`acp_runtime_with_registry` 提升 `agent_pid`/`sid_box`/`store_ref`，7 个闭包不再抓 `rd`；
  `acp_turn_hydrate(store, sid_box, agent_pid, registry, sid, sink)`；`real_watch` 调
  `acpclient.watch_render(..., flags.bool(f,"pretty"), flags.bool(f,"summary"))`。
- `6/src/deps.ta`：窄值入口 6 个 + 4 个委托；`manual_compact_reply` → `compaction done: … tokens`；
  `skill_warning` 聚合；`llm_request_for_summary(req, shape, model, specs)` 改用 `req.messages`。
- `6/modules/acp/server.ta`：history 分帧（`write_messages`）。
- `6/modules/acp/client.ta`：渲染层（`pretty_of_line` / `render_step` / `render_end` / `watch_render`）。
- `6/modules/context/compact.ta`：`AskRequest`/`SummaryRequest` 带 `messages`。
- `6/modules/session/actor.ta`：删周期快照；`Deps.snapshotInterval` 移除。
- `6/modules/trace/types.ta`：`compact_text` / `digest_fields_with` → `messages_all`；导出
  `max_payload_bytes() = 32752`（护栏向量 `trace/ring-safe-payload`）。
- 文档：`docs/modules/08-trace.md` R8.13（`messages_all`）、`docs/modules/07-ctl-subagent.md` R7.3
  （`--pretty`/`--summary` 有渲染）。

未做/限制（如实登记）：① 除 `/compact` 之外的斜杠命令回复仍是裸 JSON；② acp-server 正在跑 turn 时
attach，`session/load` 被拒（`cannot load session while a prompt is in flight`），watch 打一行 warning
后只跟实时更新、不补历史回放；③ `ai send --wait` 对斜杠命令会等到超时（命令回复不发 `TurnEnd`）。

向量与断言见 `tests/ORIGIN.md`「fix/ta-legacy-snapshot」；实测产物见 `/tmp/ai6-facts/report/REPORT.md` §二。

## 增补（2026-12-17，实测第三轮）：perfetto 直读请求内容与前缀关系（D-15）

用户验收 §二 时指出：perfetto 里 `llm_request_json` 走 digest 后**看不到请求内容**
（只有 `messages_all` 的 `index:role:bytes:sha16` 索引），compact 的 ask/summary
请求更是连一条前缀信息都没有（215→153 的相邻两次请求，事件里看不出是不是前缀缓存），
要回答「这 153 条是不是那 215 条的前缀」只能回查 blobs + grep。报告
`/tmp/ai6-facts/report/REPORT.md` §三；分支 `fix/ta-legacy-snapshot`。

| # | 项 | 候选修法 | 选定 | 理由 |
|---|---|---|---|---|
| D-15a | 请求体太大了，perfetto 里怎么「直接读」 | (a) 放宽 `max_event_bytes` / 加大环；(b) 事件里带**增量全文**，原文仍走旁路 blob | **(b)** | (a) 物理上不可能：vendor `src/trace.c` 每 worker 一条 64 KiB 环（`TRACE_QUEUE_CAP` 1<<16），记录 >半环（32768，含 16 B 头）按概率整条丢弃，`max_event_bytes`=32000 是硬天花板，而请求体 118–357 KiB。(b)：正常情况下「只看上一个请求 + 本次增量」正是读 trace 的人要的，且增量（一两轮对话）通常几 KB |
| D-15b | 增量取哪一段 | (a) 固定取末尾 N 条；(b) 由前缀判定给出起点（共享前缀之后的全部） | **(b)** | (a) 会把已共享的重复显示、又漏掉真正的变化。(b) 主 turn 直接用 loop 的 `prefix_cache.Verdict`（`prefix_cache.shared_count`/`prev_count`/`tail_after` 三个纯函数派生，Verdict 九字段一字未改，Go 对齐向量不受影响）；`appended`→上次条数，`truncated`→本次条数，`messages_diverged`→`diverge_index`，其余→0 |
| D-15c | compact ask/summary 的 prev 从哪来 | (a) 让 agent loop 把「上一请求指纹」暴露给 deps；(b) 用会话快照的可见消息当 prev，并在事件里标注来源 | **(b)** | (a) 要把 loop 的 `St` 穿过 Deps 暴露出来，为一处可观测性改跨层契约，不划算。(b)：`ask_answer`/`summary_answer` 手上就有 `AskCtxSnapshot(messages, tokens)` + `ctx_build` + `system`，`filter(non_system, ctx_build(system, visible(snapshot)))` 与主 turn 发出去的 wire 同一口径；事件里 `prefix_prev_source:"session_snapshot"` 明写它是快照而不是上一请求的实际 body |
| D-15d | 前缀怎么比 | (a) 复用 `prefix_cache.fingerprint`/`compare` 的 message_json 哈希；(b) 比 provider 实际收到的**编码字节** | **(b)** | 实测 (a) 报 `shared=2`（真值 151）：`message_json` 把 assistant 顶层 `id` 也算进指纹，session 快照往返时被 `to_llm_message` 填成首个 call id，而 loop 现场构造是 `""`（loop 里 W6-REVIEWFIX2 已为归档比过这事）。前缀缓存只看 provider 收到的字节，`encoded_lcp` 逐条比 `providers.encode_messages(api, [msg])`，实测 151/152 与 blob 逐条比对一致 |
| D-15e | compact 事件用不用 loop 的 `prefix_hit` | (a) 套 `prefix_hit`/`prefix_reason`；(b) 用 compact 自己的 `prefix_shape` | **(b)** | (a) 会把 151/152 共享的请求标成 `hit:false`/`messages_diverged`（那是 loop「整段前缀可复用」的布尔），在 perfetto 上误导读成「缓存没命中」。(b)：`prefix_shape` ∈ `cold|appended|truncated|partial` + `prefix_shared` 数字，不冒充 loop 语义 |
| D-15f | delta 会撑爆事件怎么办 | (a) 不剪（超预算就整条事件走 clip，正文丢）；(b) emit 侧先剪到 12000 字符，digest 侧再按剩余预算二次裁剪并加显式标记 | **(b)** | (a) 大对话一次 diff 就能把整条摘要挤成 `truncated:true`（比不改更糟）。(b)：`types.delta_emit_chars()`（TA 没有 `pub const`，用函数导出，deps 用 `trace_types.delta_emit_chars()`，loop 用 `trace.delta_emit_chars()`）先蓄一次；`types.attach_delta` 在 digest 里按 `max_event_bytes - fields_bytes(base) - 128` 再剪，标记 `…[+N chars cut; full body in json_blob]`；连 1 字符都放不下就整条丢成 `delta_omitted:true`。护栏：`tests/trace_test.ta` `run_delta_fields`（13 断言） |

实现要点：
- `6/modules/trace/types.ta`：`digest_fields_with` 保留 caller 塞的 `prefix_*`/`prev_messages`/`dropped_messages`/`delta_messages`（只从 norm 里摘掉 `json` 与 `delta`），`attach_delta` + `fit_utf8` + `delta_emit_chars()`/`event_bytes_budget()`；`compact_text` 注释修正（`sha16` 与 blob 名**不同源**，不能按条回查）。
- `6/modules/llm/providers.ta`：新增 `encode_messages(api, messages)`（只编码 messages 数组，与 `encode_request` 同一条路）。
- `6/modules/agent/prefix_cache.ta`：新增 `shared_count`/`prev_count`/`tail_after`（`Verdict` 结构不动）。
- `6/modules/agent/loop.ta`：`send_request` 在 digest 路径调 `request_delta_fields`（`prefix_reason`/`prefix_hit`/`prefix_shared`/`prev_messages`/`dropped_messages`/`delta_messages`/`delta`）。
- `6/src/deps.ta`：`compact_delta_fields` + `encoded_lcp`；`compact_request_json`/`llm_text_once_traced`/`summary_answer` 增参（`prevMsgs`/`ctx_build`/`system`）。
- 文档：`docs/modules/08-trace.md` R8.13b。

未做/限制：① 增量超过 ~12 KB（例如单个 20 KB 的 tool 输出）会被剪，全文仍要看 `json_blob` 指的旁路 blob；② compact 侧的 prev 是会话快照不是上一请求的实际 body（`prefix_prev_source` 已标注）；③ 顺带观察到一次 `/compact` 触发了两轮 compaction（两次 summary 请求内容相同、同一 blob，见 `10-e2e-r3-compact.perfetto.json` 两个 `compaction B/E`），本轮未改。

## 增补（2026-12-17，实测第四轮）：压缩请求的 provider 用量（D-16）

用户验收 §三 时追问：`prefix_shared=151` 是我们自己算的，**provider 真的按缓存算了吗**？
查下来压缩路径的 `llm_call E` 只有 `{api,model,outcome,provider,source}`——`deps.llm_collect` 在
`llm.Done(usage)` 那一臂 `result.Ok(text)` 把 `Usage` 丢了，而主 turn 的 `emit_llm_call_end`
是写 `cache_read` 的，两条路口径不一致。

| # | 决策点 | 选项 | 选了 | 理由 |
|---|---|---|---|---|
| D-16a | 压缩请求的 usage 从哪来 | (a) 不补，只用我们自己算的 `prefix_shared`；(b) `llm_collect` 的 Done 臂保留 `llm.Usage` 并写进 `llm_call E` | **(b)** | (a) 就是用户这次驳回的点：没有 provider 侧证据，「前缀缓存命中」只是自述。(b) `tests/deps_test.ta` `f3a_compact_usage_vector`（6 断言） |
| D-16b | 公开 API 动不动 | (a) `llm_text_once`/`llm_text_once_reason` 改成回 `Result(F3aText, String)`；(b) 内部新增 `F3aText(text, usage)` + `llm_text_once_usage`，两个公开函数照旧回文本 | **(b)** | 公开签名被 `tests/deps_test.ta` 的 7 处向量钉着，且调用方只关心文本；usage 是 trace 专用，不值得污染公开面 |
| D-16c | 字段名与缺省语义 | (a) 自己起一套名字（`cached`/`prompt`）；(b) 与主 turn `llm_call E` 同名同义：`input_tokens`/`output_tokens`/`total_tokens`/`cache_read`，`cached < 0`（provider 未上报）不写、显式 `0` 保留；`B` 事件用量未知一并不写 | **(b)** | 同一事件名在两条路径上必须同名，否则 perfetto 里没法横向比；`-1` 表示「没上报」是既有约定（`llm/types.ta:67`） |

实测（run `a1797504188206-64995-1`，真实模型 `opencode/deepseek-v4.1-flash`）：
`/compact` 的 summary 请求（153 条）`input_tokens=80010, cache_read=80000`（99.99% 来自缓存），
两个 turn 请求 `118144/118289`、`118272/118347`。即 `prefix_shared=151` 不是我们编的。

口径澄清（写进文档）：`cold_start` 只表示**本进程还没有上一请求的指纹**，不等于 provider 没缓存；
r8 的第一次请求 `cache_read=118144` 就是反例。`prefix_*` 是我们的判定，`cache_read` 是 provider 的事实。

实现要点：
- `6/src/deps.ta`：`F3aText(text, usage)` + `f3a_text_of`；`llm_collect` 的 Done 臂不再丢 usage；`llm_text_once_usage`；`compact_usage_entries`（四个字段口径同 `loop.ta emit_llm_call_end`）。
- 文档：`docs/modules/08-trace.md` R8.13b 补一句：压缩请求的 `llm_call E` 带 usage。

未做/限制：① r8 里 `/compact` 依然发两轮 summary 请求，第二轮被 kill 掐断所以没有 usage 事件；
② provider 不上报 `prompt_tokens_details` 时仍只有 `cache_read` 缺失、只剩我们算的 `prefix_*`。

## 增补（2026-12-17，实测第五轮）：请求摘要对人可读——`preview` + `transcript`（D-17，取代 D-14i(b)）

> **第七轮已被 D-19 取代**：`messages` 窗口 / `preview` / `transcript` / `head` 全部从事件里删除
> （全文改由读侧 `tools/perfetto_view.py` 展开，见 D-18）。以下保留为决策过程记录。

用户验收 §四 时驳回：`messages_all` 那串 `index:role:bytes:sha16,…` 「根本不是正常人想要的」。
它对**机器** diff 有用，对**读 trace 的人**毫无信息量；而机器 diff 已经由窗口的 `sha256` +
`delta`/`prefix_shared`（D-15）覆盖了，D-14i(b) 是重复建设。

| # | 决策点 | 选项 | 选了 | 理由 |
|---|---|---|---|---|
| D-17a | `messages_all` 留不留 | (a) 留，再补一个可读字段；(b) 删掉，换成覆盖全量的**可读**列表 `transcript` | **(b)** | (a) 两个字段讲同一件事，事件预算（32000 B）不答应；sha16 CSV 的可读性补不回来——它本身就是索引不是内容。(b)：`transcript` 一行一条 `#index role 预览`，`str.split("\n")` 后就是人眼扫的对话列表 |
| D-17b | 一条消息「可读」取什么 | (a) 继续给 `json.write(msg)` 前缀（去转义后的 JSON 片段）；(b) 按语义取内容：`content` → `tool_calls` → `reasoning` | **(b)** | (a) 去转义后仍是 `{"role":"assistant","content":"","tool_calls":[{…`，读的人要自己在大括号里找正文。(b)：`content` 是字符串就直接用，是 Anthropic 块数组就取 `text` 块（非文本块记 `type:name`）；`content` 为空时把 `tool_calls` 缩成 `->name(args…)`（args 折行截 60）；再退 `reasoning_content`/`reasoning`。换行/制表折成空格 → **一条消息恒为一行**（否则一行拆成多行，`#index` 与内容对不上） |
| D-17c | transcript 形态与预算 | (a) 每行带字节数/sha16 便于回查；(b) 只有 `#index role 预览`，预览长度按条数自适应 | **(b)** | (a) 要逐条 `json.write`+`sha256`——120 条消息 × 1 KB 会明显抬高 arena 峰值（`make test-module M=trace` 的 128 MB 已经贴着边）；窗口 16 条已经带 `bytes`+`sha256`，全量再算一遍是重复。(b)：`transcript_preview_chars(n) = clamp((11000 - 16n)/n, 16, 120)`，120 条实测每行 75 字符、整串 ≈10 KB；`message_count > 512`（`digest_all_max_messages`）时不带该字段 |
| D-17d | 中段消息还算不算 `bytes`/`sha256` | (a) 照旧全算（只为留给 transcript）；(b) 只在首 8+尾 8 窗口内算 | **(b)** | 字段删了就没地方用（`indexed_digests` 的中段只剩 `index/role/preview`）；省下的正是 200+ 次 `json.write`+`sha256`。这也是本轮把 trace 测试从 OOM 拉回 128 MB 以内的主要一处 |
| D-17e | 带 transcript 后超预算怎么办 | (a) 整条摘要走 clip（正文全丢）；(b) 先试带 transcript 的形态，超预算就退回只有窗口的摘要 | **(b)** | (a) 比不改更糟：多一个字段反而让整条 `llm_request_json` 变成 `truncated:true` 的 10000 字节 blob。(b)：`fits_budget(full)` 不过就贴回 `base`，与 D-15f 的 delta 预算是同一套「超了就退回，不让可观测性字段自相残杀」 |

实现要点：
- `6/modules/trace/types.ta`：删 `compact_text`（`messages_all` 的 builder）；新增 `flat_ws`/`arg_text`/
  `content_text`/`call_text`/`calls_text`/`preview_source`/`message_preview`/`rune_head`（先
  `str.substr(text, 0, n*4+4)` 再按 rune 截，避免 `char_slice` 扫长串）/`transcript_preview_chars`/
  `transcript_line`/`transcript_text`/`in_window`；`digest_window` 的每条 `head` → `preview`；
  `digest_fields_with` 末尾 `attach_delta(if fits_budget(full) { full } else { base }, norm)`。
- 向量/断言：`tests/trace_test.ta`（`messages_all` 4 断言 → `transcript` 4 断言 + 「`messages_all`
  已不存在」；`first_head_*` → `first_preview_*`；新增 `run_preview_shapes` 8 断言钉四种真实形态）、
  `tests/vectors/trace/llm-request-digest.json`（`first_preview_chars=120`、`first_preview_prefix="m0xxx"`、
  `transcript_first_line="#0 user m0…"(75 字符)`、`transcript_last_line="#119 user m119…"`）。
- 文档：`docs/modules/08-trace.md` R8.13、`tests/ORIGIN.md`（`trace/llm-request-digest` 行 + 有意偏离段）。

未做/限制：① 预览宽度是字符数不是显示宽度（CJK 一行可能占两倍像素）；② `content` 块数组里
非文本块（`tool_result`/`image`）只留类型名，不回显其内容；③ 预览被截断时没有省略号标记，
只按字符数硬截。

---

## 增补（2026-12-17，第六轮）：全文**只在读侧**展开（D-18）

用户问：「64 KiB 环 / 单条 32768 B 这些约束哪来的，上游么？为什么是物理限制？perfetto.json
也应该能切片才合理，不然不是可以无限涨大？」——约束确实来自上游 tinyactor，但它是**预算
设计**不是物理定律：

| 约束 | 出处（`vendor/tinyactor/src/trace.c`） | 实际规则 |
|---|---|---|
| 每 worker 64 KiB 环 | `:60` `TRACE_QUEUE_CAP (1u<<16)` | 每 worker 一条 SPSC 字节环（生产=该 worker，消费=唯一写线程），不是全进程一个 |
| 单条 payload 上限 | `:568-571` `max_payload = min(size-80, 65520)` | **硬上限 65520**（环容量 − 16 B 记录头），不是 32768 |
| ai6 用 32000 | `6/modules/trace/types.ta:25-36` | 可靠阈值：跨环边界要预留 pad，超半环就**看写指针位置**决定能不能装下——实测 34–53 KiB 时 17 条丢 3 条 |
| 总量上限 | `:269 rotate_file` + 默认 `count=4, size=1 MiB` | 4 × 1 MiB 循环覆盖（`wb` 截断），老事件**被丢**；只有 span 走不轮转的 `trace-spans.bin` ledger |
| 溢出行为 | `enqueue()`：`len>max_payload` / `n+reserve>budget` / `h-tail+reserve>cap` → `dropped++` | 丢，不阻塞。热路径不持锁、不等、不放大块分配 |

所以「一条事件 = 整个 trace 的 0.8%」是稀缺资源，正文这类东西**本来就不该进事件**。
四层分工：写侧（常量）→ 事件（指针 + 判定）→ 内容（内容寻址存储）→ 视图（读侧物化 + 切片）。

| # | 决策点 | 选项 | 选了 | 理由 |
|---|---|---|---|---|
| D-18a | 展开放哪 | (a) 改 tinyactor `trace_decode` 加 `--inline-dir`；(b) ai 侧后处理脚本 | **(b)** | vendor 对我们只读；形态未定（逐条 args / 整段文本 / 切片口径都是产品决策）；`trace_decode` 里零 `blob` 字样，它只把 fields 原样倒出。通用的那半（按引用展开内容寻址 sidecar）等形态稳定再提上游 |
| D-18b | 展开成什么形态 | (a) 一整段 `transcript_full` 字符串；(b) **每条消息一个 arg** | **(b)** | 用户明确要在 ui.perfetto.dev 里逐条读。键 `msg[012] assistant`，值是该条可读全文（`[thinking]` / `content` / `->name(args)`）；事件原有的摘要 args 一个不动、排在后面 |
| D-18c | 要不要切片 | (a) 不切，全量展开；(b) `--request N[,N]` / `--from-ns` / `--to-ns` | **(b)** | 展开后体积由 blob store 决定，不再受 4 MiB 环约束：r9（6 请求）130 KB → 2.19 MB，33 请求的 run 会到几十 MB；perfetto UI 一次读整个文件。实测单请求切片 516 KB |
| D-18d | 顺手把事件预算放宽到 65520？ | (a) 放宽；(b) 不动 | **(b)** | 65520 是环的硬上限、不是可靠上限（超半环概率性丢事件）；而且整个 trace 才 4 MiB，一条大事件挤掉几十条小事件，得不偿失。方向相反：事件更瘦，内容放到读侧展开 |
| D-18e | blob 存储去重（消息级寻址 + manifest） | (a) 现在做；(b) 记为下一步 | **(b)** | 现在是请求级 `blobs/req-<sha16>.json`，213 条消息的 30 个请求各存一份。改成 `msgs/<msg_sha16>.json` + 请求 = 有序 sha 列表，能把长 run 的 blob 体积降到 O(新增内容)——但它只影响磁盘，不影响本轮要的「能读」，单独一轮做 |

实现要点（`6/tools/perfetto_view.py`，展示层工具，不入 `make build`/`make test`）：
- 输入 `trace_decode --perfetto` 的输出；`--run <run>` 解析事件里的 `json_blob` 相对路径
  （也吃逐字 `json` 字段的小请求体）；每条消息 → `msg[%03d] <role>` arg。
- 断言（r9，真实模型）：6 个 `llm_request_json` 的 `msg[...]` 条数 == `message_count`
  （213/215/217/219/155/155，0 mismatch）、`transcript`/`prefix_shared` 等原字段一个不少。

未做/限制：① arg 值里的换行原样保留，perfetto UI 的 args 表会不会把它们折成一行未实测
（折了也只是显示，不影响文件内容）；② 不做脱敏，`.bin` 与 blob 本来就同权限同目录；
③ 展开后单文件可能几十 MB，切片是使用者的责任（脚本只提供旋钮）。

---

## 增补（2026-12-17，第七轮）：摘要瘦身——事件里不留可读副本（D-19，取代 D-17）

用户验收 D-18 的展开能力后驳回 D-17：「你现在既有 msg 字段又有 messages 字段？！还什么
transcript / head / json_blob ... 冗余了不少内容呀；delta 是非常有意义的；如果每个都能做准
确的话，初始的加 delta 也算够用；遇到 compact 之类的时候就全量」。

指出的是真问题：第六轮把全文搬进 perfetto args（`msg[i]`，来自 `json_blob`）之后，
D-17 留在事件里的 `messages`（首 8+尾 8 窗口，每条 `{index,role,bytes,sha256,preview}`）、
`transcript`（全量可读列表 ≈10 KB）、`head`（请求体前 1024 字符）、`messages_omitted`
（`message_count`-16 就能推出）统统变成**同一份数据的第二份副本**，而且是写侧每请求
16 次 `json.write`+`sha256` 的代价。

| # | 决策点 | 选项 | 选了 | 理由 |
|---|---|---|---|---|
| D-19a | 事件内还留哪些字段 | (a) 照旧留窗口 + transcript + head；(b) 只留**指针**（`body_bytes`/`body_sha256`）+ **形状**（`model`/`message_count`/`tool_count`/`tools`）+ **前缀关系**（`prefix_*`/`prev_messages`/`dropped_messages`/`delta_messages`）+ **`delta`** | **(b)** | 读侧展开（D-18）已经把每条消息全文放进 perfetto args；事件再存 preview/transcript/head 是同数据两遍，`make test-module M=trace` 的 arena 还为此贴着 128 MB 边（D-17c 已记过这笔账）。留下的四类是**互补信息**：指针做身份/回查，形状做筛选，前缀关系做 diff，`delta` 做「增量内容」 |
| D-19b | `delta` 要不要一起删（毕竟全文也在 blob 里） | (a) 删，统一靠 blob + 前缀字段；(b) **留** | **(b)** | 用户点名「delta 是非常有意义的」。delta 是**增量**（相对上一请求新增消息的 wire JSON），blob 是**全量**——拿 blob 反推增量要先 diff 两份全文、而两侧全文都可能已被 cut。「初始 blob + 逐步 delta」正是用户认可的重建口径；compact 之类前缀不连续的请求，`delta` 天然就是那一坨新增内容，不需要额外规则 |
| D-19c | digest 版本号 | (a) 仍旧 `llm_request_v1`；(b) bump `llm_request_v2` | **(b)** | 字段集实质变化（v1 带窗口/transcript/head，v2 不带），读侧/向量/断言要能一眼分辨形态；同一个 tag 下两种字段集会让人以为「字段丢了」 |
| D-19d | 写侧那些 builder 怎么办 | (a) 留着备用；(b) 全删 | **(b)** | `message_preview`/`transcript_text`/`digest_window`/`indexed_digests`/`in_window`/`omitted_messages` 等 14 个函数 + 7 个常量只有摘要用、摘要删了就是死代码；`types.ta` 少 ~250 行 |
| D-19e | `fits_budget(full)` 回退还留不留 | (a) 留（多一个字段就退回 base）；(b) 删（瘦身后摘要必然远小于预算） | **(b)** | D-17e 的回退是给 transcript 那个 10 KB 字段准备的；v2 里最大的字段是 `tools`（64 个名字）与 `delta`（`delta_emit_chars` 12000，自己已有二次裁剪）。整条摘要进 clip 的路径仍在（裁剪 `json` 后仍超预算），只是不再有「多字段触发回退」这一层 |

实现要点：
- `6/modules/trace/types.ta`：`digest_tag` `llm_request_v1` → `llm_request_v2`；删 7 个常量
  （`digest_head_messages`/`digest_tail_messages`/`digest_message_preview_chars`/
  `digest_body_head_chars`/`digest_transcript_budget`/`digest_transcript_min_preview`/
  `digest_all_max_messages`）与 18 个函数（`tail_list`/`rune_head`/`flat_ws`/`arg_text`/
  `content_text`/`call_text`/`calls_text`/`preview_source`/`message_preview`/`message_digest`/
  `in_window`/`indexed_digests`/`digest_window`/`transcript_preview_chars`/`transcript_line`/
  `transcript_text`/`omitted_messages`/`digest_fields_with`）；`digest_fields` 收成
  「指针 + 形状」，末尾 `attach_delta(base, norm)`，不再有 `fits_budget(full)` 回退。
  保留 `head_chars`（`tool_names` 用）。
- 断言/向量：`tests/trace_test.ta#run_request_digest` 22 条（新增四条「字段已不在」：
  `messages`/`messages_omitted`/`head`/`transcript`），删 `run_preview_shapes`（8 断言）与
  `msg_of`；`tests/vectors/trace/llm-request-digest.json` expect 只留 v2 字段；
  `tests/deps_test.ta:3225` 摘要 tag 断言 → `llm_request_v2`。
- 收益（实测）：`make test-module M=trace` 需 arena 从 128 MB 贴边 → **8 MB 通过**（4 MB 仍
  `'oom`）；`llm_request_json` 事件单条从 ~10 KB 摘要降到指针级，4 MiB 环能装的请求数上升。
- 文档：`docs/modules/08-trace.md` R8.13 / R8.13c、`tests/ORIGIN.md`
  （`trace/llm-request-digest` 行 + 有意偏离段第七轮）。

未做/限制：① 事件里不再有逐条 `sha256`，所以「第 k 条消息变了」不能靠摘要直接定位——能定位的
是「新增了哪些消息」（`delta`）与「前缀共享了多少条」（`prefix_shared`），要看全文仍走读侧；
② 老 trace（v1 事件）里那四种字段照旧存在，读侧不在乎形态差别（只认 `json`/`json_blob`）；
③ 不做消息级 blob 去重（D-18e 仍挂着）。


## Codex 运行时兼容修订

用户要求 TA 实际使用现有 Codex 配置，故 Q12 中运行时代理不做的决定被本节取代：实现 provider proxy 与 Codex Responses；OAuth refresh 仍为独立偏离。

### Trace 工具事件默认值（观测降噪）

选择默认关闭 `tool_execution_start` / `tool_execution_end` 两个 event 镜像，保留显式启用；`tool_execution` span 与 `tool_start` / `tool_end` 仍默认启用。依据：`modules/agent/loop.ta#emit_event_mirror` 中镜像只携带调用 ID 和工具名，工具 trace 已记录同一执行；目标 run 的 35 次调用产生 70 条此类镜像。此项有意偏离原默认事件集，不改变 ACP 事件。
