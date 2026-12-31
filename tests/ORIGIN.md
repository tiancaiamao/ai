# tests/ORIGIN.md —golden 向量来源与归一化

## ACP 模型身份

`acp/model-qualified-catalog`（规格推导，`docs/design/rpc-protocol.md` §3.4）：同名模型以 provider/id 区分；唯一裸 ID 兼容、歧义拒绝；切换后重新获取 catalog 显示实际活动模型。`tests/acp_server_test.ta` 与 `tests/acp_wiring_test.ta`，无归一化。

## 压缩快照工具调用

`compact-compat`（规格推导，`docs/design/session-and-resume.md` S5、S12–S13 及 `context-management.md` I9）：`tests/session_test.ta` 分别使用旧语义 payload 快照与新写快照，验证非法及非对象调用参数按 WAL 规则回退空对象、调用和结果 ID 配对、隐藏结果不重新暴露，且新快照使用规范块和 metadata；无归一化。

`compact-calls`（规格推导，`docs/design/session-and-resume.md` S5、S12–S13）：`tests/session_test.ta` 使用独立 fake FS 写入包含顶层 `toolCalls` 的压缩快照，重开会话后经水合及 Codex Responses 编码验证调用 ID、参数与工具结果 ID 配对；无归一化。

## 运行期仓库发现与轻量 watch

- 来源：规格推导（`docs/design/session-and-resume.md` S3，用户要求运行期不调用 Git）。`deps_test.ta` 覆盖普通仓库、worktree 标记及非仓库回退；`scripts/test-install.sh` 在隔离安装中以 Git shim 验证 watch 不调用 Git、不加载 agent 配置。
- 有意偏离：不解析 Git 特殊环境变量、裸仓库与非标准布局；常规仓库和 linked worktree 的 session 根不变。

> 历史 Go agent 源码与测试路径可在 [`go` 分支切换基点 2868ba8](https://github.com/tiancaiamao/ai/tree/2868ba89ac56a6b334c1285406a5d20c914c814c) 查阅；`main` 保留 Go TUI 前端但不再包含 Go agent。现有向量与偏离记录保持不变。

本文件先于模块实现建立。` tests/vectors/**/*.json ` 的` id ` 必须与下表「向量ID 」一一对应；
` make origin-check ` 会检查每个向量文件都有条目，缺失则非零退出。

来源类型只允许三种：` 原源码` （原项目文件路径+ 行号/ 符号）、` 实测` （实际运行过的命令）、
` 规格推导` （用户/ 设计约束，备注中写明依据）。归一化只能消除与被测行为无关的差异，
不得掩盖事件顺序、载荷内容或副作用次数。

## #558：ACP 外层事件隔离（首个切片）

`acp/bound-prompt`（规格推导）：`docs/design-bash-task-lifecycle.md` §6；每个外部 prompt 应持有独立桥和绑定 ID，交错投递的事件保留原 ID。`tests/acp_bound_prompt_test.ta` 验证桥的生命周期和事件隔离。


`acp/wake-isolation`、`acp/wake-negotiation`（规格推导）：`docs/design-bash-task-lifecycle.md` §6；唤醒仅向协商客户端发独立终态，使用准入时的 session ID；旧桥接 wake 不得进入 legacy 广播或结束已绑定的用户 prompt，其他 ID 和无身份终态同样不得结束绑定 turn。内联于 `tests/acp_server_test.ta`，无归一化。此为注入测试；真实链路见 `acp/task-wake-live`。

`acp/queued-prompt-sinks`（规格推导，设计 §6）：同一个真实外层 actor 在首轮流被阻塞时准入第二个 prompt，两个独立 sink 各收到自己的一个 `TurnEnd`；内联 `tests/acp_wiring_test.ta`，无归一化。

`acp/production-turn-correlation`（规格推导，设计 §6）：`make test-acp` 验证真实 stdio prompt 终态含非空 ID、follow-up 与取消时两个延迟响应各自收口、steer 的替代回合使用新 ID；真实 Unix socket 验证协商及响应只回原连接。`tests/acp_bound_prompt_test.ta` 验证两个独立桥保持各自 ID 且在终态退出；无归一化。

`acp/task-wake-live`（规格推导，设计 §3.1、§5–6）：既有 `make smoke` 从正常安装入口运行 `tests/task_wake_smoke.py`；使用同包的独立 worker 和离线 fake LLM。验证默认工具注册、交接只执行一次、stdio/Unix 的独立唤醒与 legacy 隔离、失败后由用户 prompt 重试且只确认一次。作为交接测试的归一化，缩短前台预算；显式短硬截止覆盖真实命令终止并写 `foreground` 路由，不改执行截止。

`acp-wiring/turn-hydrate-old-session`（规格推导，S14）：真实共享 wrapper 的第一轮从持锁恢复的旧会话水合；fixture 用与生产相同的 journal 装配来验证换会话、压缩口径及拒绝忙会话。Go 与 TA 共用 WAL 口径，不要求 TA 的 actor 拓扑与 Go 一致。

## #558：托管执行预算

| 向量 ID | 来源 | 依据 | 归一化 | 文件 |
|---|---|---|---|---|
| `task-control/tools` | 原源码 | `pkg/tools/task_control.go` 的 `TaskWaitTool.Execute`、`TaskKillTool.Execute`，`pkg/tools/bash_managed.go` 的 `taskControlsAllowed`；`pkg/tasks/query_test.go` 的 `TestPageResumesAfterCursorRecordIsRemoved` | 取消信号由上层接入；覆盖空 cursor 等同省略、非法类型/位置及游标对应记录移除后仍可翻页；外层工具错误不污染成功 turn 由 `tests/vectors/agent/unknown-tool.json` 验证 | `tests/task_control_test.ta` |
| `task-live/wrapper` | 规格推导 | 共享设计 §2–4；实际独立 worker 使用原调用 ID、前台完成或持久交接；前台硬截止结果包含任务 ID；不依赖默认运行路径 | 前台预算在测试注入短值 | `tests/task_live_preview.ta` |
| `task-budget/parse` | 规格推导 | 共享设计 §3.1；省略、30、120、600、零、上限及非法参数区分，非法参数不得启动 | — | `tests/task_budget_test.ta` |

## #558：工具调用批次确认

| 向量 ID | 来源 | 依据 | 归一化 | 文件 |
|---|---|---|---|---|
| `agent/tool-result-wal-failure` | 规格推导 | `docs/design/session-and-resume.md` S13；结果未提交时不再请求模型或压缩 | `drop:ts` | `tests/vectors/agent/tool-result-wal-failure.json` |
| `agent/tool-batch-wal-failure` | 规格推导 | `docs/design/session-and-resume.md` S13、`docs/modules/06-agent.md` R6.8；拒绝完整批次且无 worker、无第二轮 | `drop:ts` | `tests/vectors/agent/tool-batch-wal-failure.json` |
| `session/wal/interrupted-tool-batch` | 规格推导 | `docs/design/session-and-resume.md` S13；按 ID 保留已提交结果、补齐缺口，重新打开不重复补写 | — | `tests/vectors/session/wal/interrupted-tool-batch.json` |

`agent/tool-concurrent` 补充观察点：工具入口看到 WAL 内完整、有序的调用 ID；并发入口接收当前 turn 的会话 ID、对应原始调用 ID 和原始工具参数。确认与工具启动的先后不做归一化；入口记录按内容排序以排除调度顺序。

S14（规格推导；依据 `docs/design/session-and-resume.md`）：`session/wal/interrupted-tool-batch` 覆盖锁占用时不修复、不换目标，释放后可以修复；`acp-wiring/turn-hydrate-old-session` 验证 ACP 入口拒绝忙会话、无模型调用；`tests/deps_test.ta` 的 `f3c_compact_refuses_live_turn` 用预占的 WAL 锁验证完整 `busy` 回包且不发压缩事件，`f3c_compaction_append_failure` 验证手工和 idle 压缩传播 WAL 错误，`new_session_refuses_active_turn` 验证 `/new` 被拒绝后保留旧 ID。`f3c_auto_off_vector` 同时验证 wrapper 的 deps 问询不消费预先排队的无关消息。

`tests/deps_test.ta` 的 W6G/W6-FINAL 与 W8-1 保留压缩 WAL、隐藏结果及 `/resume` 水合断言；夹具用带标签的回复或独立限时探针区分查询结果和异步消息。无 WAL 或 ACP 格式偏离。

## #558：任务启动许可

| 向量 ID | 来源 | 依据 | 归一化 | 文件 |
|---|---|---|---|---|
| `task-launch/permit` | 原源码 | `pkg/tasks/launch_test.go` 的 `TestReserveTaskDir`、`TestLaunchPermitRevokedBeforeLateClaim`、`TestLaunchPermitClaimRacesRecovery`、`TestRecoverUnusedLaunch` | — | `tests/task_launch_test.ta`（内联） |
| `task-launch/capacity-scan` | 规格推导 | `docs/design/session-and-resume.md` S15；按 Go 同名锁和终态字段扫描十个可撤销许可，重复恢复不重新授权；未知状态仍占用；无效记录使扫描失败 | 忽略目录枚举顺序 | `tests/task_launch_test.ta`（内联） |
| `task-launch/cross-runtime` | 规格推导 | S15；TA 读取 Go worker 真实写入的结果、拒绝 Go 持有的锁，然后撤销 Go 创建的许可；Go 重新打开后读取撤销事实 | — | `tests/task_launch_test.ta`、`pkg/tasks/launch_interop_test.go`（`AI_TEST_TINYACTOR` 显式启用） |
| `task-worker/claim-and-publish` | 原源码 | `pkg/tasks/worker.go` 的 `runWorker`、`pkg/tasks/registry.go` 的 `putResult`；坏意图不消耗许可，撤销或已有属主时不执行，回调在属主锁内只执行一次，Go 能读取 TA 写入的终态 | 本向量注入收尾结果；实际命令另验 | `tests/task_launch_test.ta`、`pkg/tasks/launch_interop_test.go` |
| `task-worker/detached-stdin`（候选） | 规格推导 | `docs/design-bash-task-lifecycle.md` §2.1–2.2、Go `pkg/tools/bash_managed.go`：已批准输入仅经匿名管道传递，关闭写端后子进程在启动 VM 退出后仍可读取，随后得到 EOF | 上游 primitive 先验收，再用真实任务端到端验收 | TinyActor `test/run_detached_process_tests.sh` |
| `task-launch/result-fields` | 原源码 | `pkg/tasks/registry.go` 的 `Result`、`readResult`；带偏移的时间和空可选字段可读；错误字段类型、错误时间及无效日历日阻止回收 | 只覆盖 writer 的字段名与时间格式，不模拟 Go 对手写变体的宽容解析 | `tests/task_launch_test.ta`（内联） |

本切片不接入运行中的 `bash`。目录读取中途报错的覆盖依赖上游 TinyActor #684；独立执行、终态发布和路由不在上述向量的验证范围内。

## #558：托管 shell 收尾

| 向量 ID | 来源 | 依据 | 归一化 | 文件 |
|---|---|---|---|---|
| `task-worker/shell` | 规格推导 | S16、共享设计 §2；保留管道、重定向、退出码、cwd 和继承环境，同一许可不重跑；合并 stderr 并截留日志尾部，区分真实信号与普通 137 | 不比较完成时间戳的具体值 | `tests/task_worker_preview.ta`、`tests/task_worker_offline.sh` |
| `task-worker/stop` | 规格推导 | S16、共享设计 §3；已关闭输出的活进程仍受 deadline 与取消约束；到期意图不执行命令 | 时限断言只取宽界限 | `tests/task_worker_preview.ta`、`tests/task_worker_offline.sh` |
| `task-worker/offline-stdin` | 规格推导 | S16、共享设计 §2.2；启动 VM 退出后独立 `tavm` 运行私有 worker 映像，命令仍能读取已交付的 stdin 并收到 EOF；cwd 由启动方传入 | 只记录校验和与文件标记，不落盘输入内容 | `tests/task_worker_offline.sh` |

## #558：取消请求

| 向量 ID | 来源 | 依据 | 归一化 | 文件 |
|---|---|---|---|---|
| `task-launch/cancel` | 规格推导 | S17；只接受当前任务库内的合法 ID，重复请求不覆盖标记，已有终态照原样返回，已撤销或损坏的记录不写标记；仅请求取消不释放名额 | — | `tests/task_launch_test.ta`（内联） |

## #558：任务观察和原子交接

| 用例 | 来源 | 依据 | 偏离 | 测试 |
|---|---|---|---|---|
| `task-launch/wait` | 规格推导 | S19；先完成 B、零预算、等待超时、取消等待、未知状态和非法 ID；等待不写路由和取消标记 | 回执由投递层接入 | `tests/task_wait_preview.ta`（内联，预览工具链） |
| `task-launch/start` | 规格推导 | S20；检查上限先于派生，按序落盘，启动错误与确认超时只撤销未认领许可，已认领不重跑 | — | `tests/task_start_preview.ta`（内联，预览工具链） |
| `task-launch/route` | 规格推导 | S18；未认领、已到期及取消中不交接；真实锁竞争后交接一次；终态先落盘必走前台；坏锁和坏路由不产生交接 | 未认领与运行分开 | `tests/task_route_preview.ta`（内联，预览工具链） |
| `task-launch/receipt` | 规格推导 | S21；只返回交接后的合法终态，使用 Go 回执字段，写入后不再投递但仍可查询，拒绝坏回执且重复写入保留首个引用 | 不覆盖模型投递，TA 的原子写同步文件但不另行同步父目录 | `tests/task_launch_test.ta`（内联） |
| `session/task-delivery-proof` | 规格推导 | S22；压缩不抹去真实配对，部分批次不可投递；仅本会话持锁时验证成功响应和事件/等待输入的父链 | — | `tests/session_test.ta`（内联） |
| `session/task-delivery-adapter` | 规格推导 | S21/S22；live inbox 检查 active sid 和会话 turn 锁（含空目录），只暴露整批配对后的终态；未提交响应或未绑定 ID 不得写回执；成功响应写回执后不再投递 | 此向量不启动模型或 shell | `tests/session_test.ta`（内联） |
| `agent/task-completion-input` | 规格推导 | S23；请求含已提交的事件，成功响应使用返回的真实 WAL ID 写回执；流错误不确认 | fake 不访问任务目录；真实 WAL 证据由 session 向量覆盖 | `tests/agent_test.ta`（内联） |
| `agent/task-wait-delivery` | 规格推导 | S23；当前请求内的阻塞等待结果优先认领，不重复投递事件；仅成功响应确认，工具结果写入失败或流失败不确认 | 结构化 ID 由真实工具向量覆盖；零预算快照不认领 | `tests/agent_test.ta`、`tests/task_control_test.ta`（内联） |
| `agent/task-wake` | 规格推导 | S24；仅空闲时准入，无候选不发请求、不附加空 user WAL；失败不确认或自重试，旧取消不打断唤醒，用户排队后独立完成 | 外层准入测试；未连接 ACP 和完成信号来源 | `tests/agent_test.ta`（内联） |

## 统一 trace 事件流迁移（2026-12，规则状态）

来源：`docs/design/observability.md` + tinyactor #614（`lib/trace.ta` /
`src/trace.c` / `tools/trace_decode`）+ 本仓库实现 `modules/trace/{types,sink,config}.ta`。
本表保留历史向量来源，不改写已执行过的取证记录；R8.1/R8.5/R8.6/R8.7/R8.22/
R8.23/R8.24/R8.26/R8.27 的**落盘/导出/flush 语义已退役**，现行为以
`docs/modules/08-trace.md` 为准：业务 B/E 经 `trace.span`（环 + ledger）、其余事件经
`trace.emit` 进进程级文件环，
断言在 `tools/trace_decode` 的解码产物上做；R8.2/R8.3/R8.4/R8.9/R8.10/
R8.11/R8.12/R8.13/R8.14/R8.16/R8.17/R8.18/R8.19/R8.20 的事件语义继续有效。
退役规则的向量 ID 与来源字符串保留作历史追溯，字节契约不再适用。

review #501 后续修正：`types.ta` 的截断阈值从 1 MiB 下调到 60 KiB（低于
`src/trace.c` 约 64 KiB 的 payload 上限），新增 `trace/near-limit-field`
回归；阈值后来再从 60 KiB 下调到 32 KiB（环的一半，见「环安全上限」一节），
新增 `trace/ring-safe-payload` 护栏；`trace/events-toggle` 增加 runtime op，覆盖 `all/on` 不隐式开 runtime、
显式 `enable sched` 才进 `runtime_enabled()`、`disable/off` 再关的双层门。

## W9-2：L3 E2E env 读取点契约（G9.2）

来源：`.pge/tasks/task-W9-2.md`（基线 `fca884f`）+ `.pge/w9-decisions.md`（G9.2 做，
「无 key/端点不可达 → SKIP 不 fail」且 SKIP 行为可自动化验证）；原版锚点
`pkg/e2e/scenarios_test.go` `requireEndpoint()`/`reachable()`（`E2E_BASE_URL` /
`E2E_ALLOW_UNREACHABLE` 的真实读取点，T8）；契约 `docs/design/GAPS.md` §11 G9.2、
`docs/design/test-strategy.md` T7/T8。属 ai6 自身测试门禁，不涉及与原版 ai 的行为等价性。

### 读取点与语义（tests/e2e/run_cases.py）

- `E2E_BASE_URL`：runner 级端点指定（`os.environ` 真实读取，`main()` 预检）。
  未设时走既有 `E2E_MODEL` 路径，不做任何 skip（不破坏 9 case 真模型流程）。
- `E2E_MODEL`：既有读取点（Makefile `test-e2e` → `--model`），本任务未改动。
- `E2E_ALLOW_UNREACHABLE`：**取值口径 = `1`/`true`/`yes`/`on`（大小写不敏感）为真值；
  未设/空/其他（含 `0`/`false`/`no`）一律为假**。
  - 真值 + 端点不可达 → runner 明确 SKIP（输出 `SKIP` 标记，exit 0，skip 不 fail）。
  - 假/未设 + 端点不可达 → **不静默 SKIP**，打印 NOTE 后按既有行为继续跑（skip 必须
    opt-in，不可达不掩盖；T7「不可达不掩盖」与任务书验收 2）。
- 可达性判定：`endpoint_reachable()` = HTTP GET 3s 超时，任何异常=不可达（原版
  `reachable()` 同口径）；不可达探针用本地必然拒绝端口 `http://127.0.0.1:9/v1`（T12）。

### 自动化门与变异验证

- 门：`make test-e2e-skip-gate`（`tests/e2e/skip_gate.sh`）——
  已并入 `make test` 前置（W9-6-fix）。
  `E2E_BASE_URL=http://127.0.0.1:9/v1 E2E_ALLOW_UNREACHABLE=1` 下 runner 必须
  exit 0 且输出含 `SKIP`，缺一即红。离线可跑，不连真实 provider。
- 对照（不设 `E2E_ALLOW_UNREACHABLE`）：同场景不静默 SKIP，runner 打印
  `NOTE ... running cases anyway` 并真跑 case（实测见 `/tmp/W9-2-report.md`）。
- 变异（硬条件，均使 skip-gate 变红后字节级还原，`cmp` 校验一致）：
  - M1 反转：`not endpoint_reachable(base_url)` → `endpoint_reachable(base_url)`
    → SKIP 分支在不可达场景永不进入 → 门 FAIL（无 SKIP 标记）。
  - M2 删除：skip 分支条件改为 `if 0:` → 同上门 FAIL。

### 有意偏离 / 非等价登记（相对原版 requireEndpoint）

- **SKIP 触发条件相反**：原版 `scenarios_test.go:88-90` 是「未设
  `E2E_ALLOW_UNREACHABLE` 且不可达 → skip；设了 → 强跑」；ai6 按任务书裁定改为
  「skip 必须 opt-in：真值 + 不可达 → SKIP；未设 → 既有失败路径不掩盖」。
- **E2E_BASE_URL 是 runner 级端点门，不重写被测二进制的 models.json**：原版通过
  `writeE2EModels` 给子进程 HOME 写隔离 models.json 让 base URL 真实生效；ai6 的
  `models.json` 路径固定于 `<ai_dir>/models.json`（`modules/config.ta:622`，无 env
  覆盖位），隔离 HOME 会牵动真实 `auth.json`/key 链路，超出本任务「不改产品源码、
  最小改动」边界。因此 `E2E_BASE_URL` 的生效面 = 可达性预检 + skip 契约；被测二进制
  的端点仍来自既有 models.json（既有 9 case 流程零改动）。
- **无 key → SKIP 未自动化**：GAPS G9.2 提「无 key 时跳过」，但任务书验收标准只规定
  端点不可达的可观察行为；无 key 判定需要 provider→key 来源映射（auth.json/env），
  留待另案，不在本任务冒充已覆盖。

## W15：门禁去 python3 化 + 工具链解析契约（origin_check.ta / corpus_list.ta）

来源：`.pge/tasks/task-W15.md`（T2/T3）+ `.pge/w15-decisions.md` 范围裁定
「Makefile 门禁 origin-check / rule-vector-check 及 L1 路径必须去 python3」。
本节属 ai6 自身测试门禁约定，不涉及与原版 ai 的行为等价性。

### 机器门实现迁移（T3）

- `make origin-check` / `make rule-vector-check` 由内联 python3 +
  `tests/rule_vector_check.py` 改为运行 `tests/origin_check.ta`（入口
  `$(TA) run tests/origin_check.ta .`，`ORIGIN_MD` 可覆盖负例演练文件）。
  W9-1 语义逐条等价迁移：向量必填字段、ORIGIN 同 ID 条目、重复 ID、反向清单覆盖、
  幽灵引用（含清单规则在归属文档的存在性）、G9.6 来源纪律（占位符判定、
  来源类别关键词）。违规文案与退出码契约与 python 版一致（FAIL 时违规明细走
  stdout——ta 无 stderr 原语，见 tinyactor `docs/ux-log.md` 登记；门禁只看退出码）。
- `tests/rule_vector_check.py` 保留为**差异验证 oracle**（仅供
  「ta 版 vs python 版」变异演练对照，不再是门禁路径；后续清理任务可删）。
- 等价性验证（2026-12-05，基线 `fd49675`）：双实现 PASS 输出一致
  （360 vectors / 104 manifest rules / 104 covered）；5 组变异演练
  （删向量必填字段 / 删 ORIGIN 条目 / 幽灵引用 R6.999 / 占位符 source /
  删唯一覆盖向量）两版违规列表逐字一致，FAIL 退出码均为 1。
- `make test-corpus` 的采样清单构建由 Makefile 内联 python3 迁移为
  `tests/corpus_list.ta`（`$HOME/.ai/sessions` 一/两层 glob、`compactions/`
  存在性、<2MiB 过滤、路径排序、`[::20][:24]` 采样）；`AI6_CORPUS_LIST`
  显式指定清单时跳过生成。同日验证：两实现 count=24 / candidates=617，
  清单文件逐字节一致。

### 工具链解析契约（T2）

- `Makefile` 的 `TA` 与 `bin/ai` 的安装根解析同序（契约来源：tinyactor #575；
  `#575` 指该 PR 引入的 tavm 安装根布局）：
  1. 显式 `TA=`（Makefile）/ `TINYACTOR_HOME`（两者）；
  2. PATH 上的 `tinyactor` / `tavm`；
  3. vendor 树内自举产物 `vendor/tinyactor/tinyactor` / `vendor/tinyactor/tavm`
     （`toolchain` order-only 目标按需在 vendor 树内 `make` 自举，TA 来自
     安装根/PATH 时为 no-op）。
  全缺 → make 解析期 `$(error)` 带 bootstrap 指引；bin/ai 报错同样给指引。
- Makefile `export TINYACTOR_HOME`：命令行传入的安装根必须传达到 recipe 子进程
  （bin/ai、daily_smoke.sh 同序解析），否则 fresh 环境 `make smoke` 找不到 tavm。
- `tests/gate-integrity.sh` 的 tinyactor 源码树定位同契约：`TINYACTOR_HOME`
  优先，回退 `../tinyactor`，皆缺时报错退出。
- `make test` / `test-scenarios` 前置 `mkdir -p tests/tmp`：该目录被 gitignore，
  acp_client 等测试的 socket 路径依赖它存在（fresh clone 首跑暴露）。

### CI（T4）

- `.github/workflows/ci.yml` 新增 `ta-tests` job：checkout ai + checkout
  tinyactor（pinned ref）→ `make -C tinyactor` 构建工具链 →
  `make -C 6 vendor test test-scenarios smoke TINYACTOR_HOME=...`。
  check-real / test-e2e / test-corpus 不进 CI（真实模型 / 真实 HOME 语料）。

### 遗留 python3（范围裁定保留）

`tests/e2e/run_cases.py`（L3 真模型 runner）、`tests/daily_smoke.sh` /
`tests/real_smoke.sh` 等 L3 shell harness 内嵌 python、
`tests/gate-integrity.sh` 的 `inject()` 静态解析，本任务不迁移。
CI ta-tests job 中 `test`（经 `test-e2e-skip-gate` → `run_cases.py` SKIP 契约模式）
与 `smoke`（`daily_smoke.sh` 内嵌 `smoke_helper.py`：fake LLM 服务器、端口/进程
管理、WAL/trace/usage 断言）仍执行 python3；ubuntu runner 预装满足，非故障，
彻底消除待后续专项任务。

### gate-integrity 的 macOS bash 3.2 规避（LC_ALL=C）

`tests/gate-integrity.sh` 含多字节（中文）文案，macOS `/bin/sh`（bash 3.2.57，
EOL）的 UTF-8 解析缺陷下会出现中段伪 syntax error / 无输出停滞（`sh -n` 全文
静态解析反而通过；Linux bash 5 无此问题，CI 不受影响）。本机规避：
`LC_ALL=C bash tests/gate-integrity.sh`（实测 32/32 PASS rc=0）。
来源：实测（W15 两次独立观察，Generator/Evaluator 各一）。

## W9-3：L2 场景补全——steer / follow-up / 前缀冻结组合（G9.5）

来源：`.pge/tasks/task-W9-3.md`（基线 `fca884f`，实施于 `acd0543` 工作树）+
`.pge/w9-decisions.md`（G9.5 做：变异验证是硬条件）；契约 `docs/design/GAPS.md` G9.5、
`docs/modules/06-agent.md` §5 规则表、`docs/design/test-strategy.md` T3/T11/T12。
三条新向量均为 L2 组合断言（fake LLM/tools/WAL/trace，真实 SSE 解码进 agent），
期望值来自规则表与既有向量形状（steer-cancel/r5b 的合成 toolResult 逐字形状），
不用本测试自身输出当金标准。R6.15 首次被向量 source 引用，按 W9-1 更新纪律
纳入 `tests/rule-manifest.json`（06-agent.md 存在 R6.15 编号双关：§5 :110 是
「tools 数组固定」，§9 水合规则复用同一编号；本处引用指 §5 :110，见报告）。

| 向量ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `scenarios/steer-prefix-freeze` | 规格推导 + 原版锚点 | `docs/modules/06-agent.md` §5 R6.15（tools 数组集合与顺序固定，逐请求复用 `Deps.tool_specs`，wire 按 `llm_request_json` body 的 `tools` 逐字比较）× R6.12（外层恰一次 TurnStart/TurnEnd）× R6.9（cancel 合成 toolResult）；合成 toolResult 形状逐字沿用 `scenarios/steer-cancel`（R5 实测 F-GS11-1，`/Users/genius/project/ai/pkg/tools/bash.go:489-495`、`pkg/agent/agent.go:481-530`） | 同 scenarios 表（`drop:ts`、`sort:fields`、`loopback-port`、`fixed:apiKey`、`inline:sse`） | `tests/vectors/scenarios/steer-prefix-freeze.json` | busy steer（`SteerAgent` 门，两工具 `["bash","read"]`）后断言：①每个 LLM 请求 body 顶层 `tools` 数组逐名逐序 == 装配顺序（新增 `request_tools` 断言面）；②第二请求 messages == 首请求前缀 + assistant/toolResult/steer user 追加（前缀不被改向破坏）；③prefix_cache `appended` 命中、`tools_changed:false`；④两 prompt 两 turn、恰一次 `TurnEnd(cancelled)` + 一次 `TurnEnd(done)`。 |
| `scenarios/followup-single-turn-end` | 规格推导 + 原源码 | `docs/modules/06-agent.md` §5 R6.10（follow-up 在外层当前 TurnEnd 后启动新 turn、复用同一 session 上下文）× R6.12（每 prompt 恰一次 TurnStart/TurnEnd）× §6 :258（enqueue 进同一外层 actor FIFO）；原源码锚点 `/Users/genius/project/ai/pkg/agent/agent.go:190-215,547-553`（followUpQueue FIFO） | 同上 | `tests/vectors/scenarios/followup-single-turn-end.json` | 组合扩展 `scenarios/queue-second-prompt` 至三条连续 prompt（同 turn 内两次 enqueue 门）：断言 3×`TurnStart`/3×`TurnEnd(done)`（每 prompt 恰一个 TurnEnd）、WAL 六条按 FIFO 严格交错（user1,assistant1,user2,assistant2,user3,assistant3）、第 2/3 请求体按 FIFO 顺序继承前轮 assistant 结果。 |
| `scenarios/steer-queue-front` | 规格推导 + 原源码 | `docs/modules/06-agent.md` §6 :258（steer 取消当前回合并把新 prompt 放队列前部，三种路径只写同一 `OuterState.messages`）× R6.12 × R6.9；组合强化 `scenarios/r5b-steer-wal-pair`（R5b 原源码锚点 `/Users/genius/project/ai/pkg/app/rpc_app.go:190-201,350-432`） | 同上 | `tests/vectors/scenarios/steer-queue-front.json` | 先入队一条 follow-up（source=user）再 steer：断言 steer prompt 先于先入队的 follow-up 被处理（WAL 顺序 steer user → FRONT-ACK → queued follow-up → QUEUED-ACK，即队列前部可观察）、三个 prompt 恰三次 TurnStart/两次 TurnEnd(done)+一次 TurnEnd(cancelled)、WAL 七条每条恰一次（无重复写）。 |

## W9-1：规则↔向量双向机器门 + 来源纪律（G9.1 + G9.6）

来源：`.pge/tasks/task-W9-1.md`（G9.1/G9.6，基线 `fca884f`）+ `.pge/w9-decisions.md` 范围裁定
「每一项都必须产出能自动挡住回归的门」。以下为本任务新增约定（属 ai6 自身测试门禁，
不涉及与原版 ai 的行为等价性）。

### 机器门

- `make origin-check` 在原有「向量字段齐全 + ORIGIN 同 ID 条目」之外，追加运行
  `tests/rule_vector_check.py`；`make rule-vector-check` 是同一脚本的独立入口。
- 清单：`tests/rule-manifest.json`，受版本控制。范围 = 现存向量 `source`
  实际引用的全部模块限定规则编号（95 条，覆盖 9 个模块文档），不是全部 docs 规则：
  docs/modules 共 160 条 distinct 规则，未列入的 65 条如实登记为 debt，
  按诚实原则不造向量凑数（T11）。
- 规则编号解析规则（显式）：在向量 `source` 字段里匹配 `R<m>.<n>`（前面不是字母/数字），
  按 R 家族唯一映射到模块文档：R1→01-config、R2→02-llm、R3→03-tools、R4→04-session、
  R5→05-context、R6→06-agent、R7→07-ctl-subagent、R8→08-trace、R10→10-acp
  （docs/modules 下每个 R 家族恰好归属一个文档；09-test-harness.md 无 R 规则）。
- 双向语义：
  - 反向：清单里每条规则必须至少被一个现存向量的 `source` 引用；
    删掉向量文件或删掉 `source` 里的规则引用都会让门变红。
  - 反幽灵：向量 `source` 声明的每个规则编号必须在清单里，且清单规则必须真实存在于
    对应 docs/modules 文档（防指向不存在规则的幽灵引用）。
- G9.6 来源纪律：`source` 不得为空/占位符（`""`/`TODO`/`tbd`/`待定`/`n/a` 等，
  或去空白后短于 8 字符），且必须命中约定来源类别之一（原源码/原版锚点——含
  `/Users/genius/project/ai/` 路径锚点、实测/实跑、规格推导/设计推导/契约/裁定/审计等、
  用户验收场景、`.pge` 任务推导）。违反则门失败。
- 更新纪律：新增向量引用新规则编号前，必须先把该规则加入 `tests/rule-manifest.json`
  并补足覆盖向量，否则门红；删除受门禁保护的向量同理。

### Debt（未受门禁保护的规则）

docs/modules 现有 160 条 distinct 规则中，清单纳入 95 条；其余 65 条暂无向量覆盖、
暂不纳入清单，缺口随后续向量补齐逐步收编（每收编一条：加清单 + 至少一个向量
`source` 引用它）。本任务不为凑覆盖率新造向量。

| 向量ID | 来源类型| 来源| 归一化规则| 对应向量文件| 备注|
| - - - | - - - | - - - | - - - | - - - | - - - |
| ` config/override-path ` | 原源码| ` / Users/genius/project/ai/pkg/config/config.go : 183 -190 ` ` ResolveConfigPath ` ；` docs/modules/01-config.md ` §7 | ` sort : fields `, ` trim : trailing ` | ` tests/vectors/config/override-path.json ` | ` AI_CONFIG_PATH ` 优先于默认路径；只断言model.id 与来源标记|
| ` llm/sse/simple-delta ` | 原源码| ` / Users/genius/project/ai/pkg/llm/types.go : 181 -220 ` ` GetEventType() ` ；` docs/modules/02-llm.md ` §7 | ` drop : ts `, ` trim : trailing ` | ` tests/vectors/llm/sse/simple-delta.json ` | 事件名以` GetEventType() ` 为准；delta 按分片边界发出|
| ` tools/bash/ok ` | 原源码| ` / Users/genius/project/ai/pkg/tools/bash.go : 254 ` ` / bin/sh - c ` ；` docs/modules/03-tools.md ` §7 | ` trim : trailing ` | ` tests/vectors/tools/bash/ok.json ` | 断言argv 、stdout 与ok ；不执行真实危险命令|
| ` session/wal/append-order ` | 规格推导| ` docs/modules/04-session.md ` §7 ；` docs/archive/tinyactor-rewrite-design.md ` §5 P0 Feature 6 (1) | ` drop : ts `, ` sort : fields ` | ` tests/vectors/session/wal/append-order.json ` | ai6 使用新WAL 格式，seq 从1 严格递增；依据「先写日志，再apply 」设计约束|
| ` context/tokens/deterministic ` | 原源码| ` / Users/genius/project/ai/pkg/context/token_estimation.go : 10 -20 ` ` EstimateTokens ` | ` sort : fields ` | ` tests/vectors/context/tokens/deterministic.json ` | 公式` floor((len(system) + Σlen(message)) / 4) ` ；输入为固定10 / 4 / 8 / 12 / 1 / 9 字符|
| ` agent/text-only ` | 原源码| ` / Users/genius/project/ai/pkg/agent/event.go : 60 -67 ` 事件名；` docs/modules/06-agent.md ` §7 | ` drop : ts `, ` sort : fields ` | ` tests/vectors/agent/text-only.json ` | 依据设计§5 P0 Feature 4 (1) ：纯文本回复仅一个TurnEnd ，WAL 含user+assistant |
| ` ctl/flags ` | 原源码| ` / Users/genius/project/ai/subcommand/run/watch_model.go : 413 -415 ` 、` / Users/genius/project/ai/subcommand/send/send.go : 24 ` | ` sort : fields ` | ` tests/vectors/ctl/flags.json ` | 现有CLI 接受` - - pretty ` / ` - - timeout ` ；未知flag 报错|
| `ctl/serve-idfile` | 原源码 + 用户验收场景 | `/Users/genius/project/ai/subcommand/run/run.go:352-353`（id-file 写 `id+"\n"`）；B1 Bug 3（2026-11-28 实测 `ID=$(cat $ID_FILE)` 互操作失败） | `sort:fields`, `replace:HOME`, `trim:trailing` | `tests/vectors/ctl/serve-idfile.json`、`tests/vectors/ctl/serve-idfile-no-role.json` | B1 起公开 id-file 与原版逐字对齐；ai6 控制面元数据拆到 `<run_dir>/run.json`（socket/pid/role 等），是有意拆分而非等价：原版元数据文件名同为 run.json。无 `--role` 时 `run.json.role` 必须为空串（原版 `ai serve` 不默认 coder；空 role 对应全局 skill stats 路径），不得写死 `"coder"`。 |
| `ctl/no-run-limit` | 原源码 + 实测 + 用户决定 | 原版源码 grep（`pkg`/`subcommand`/`cmd` 中 `max 5 concurrent runs`、`MAX_RUNS`、`concurrent runs`、`acquire_slot` 均 0 命中，exit=1）；用户机器实测（`~/.ai/runs` ~5952 个历史 run 目录时 `bin/ai serve` 启动 ~3.6s，干净 HOME 仅 ~69ms，唯一变量是 run 目录数）；W12-1（本次会话）用户明确决定移除 ai6 自加的 ≤5 并发闸门 | `sort:fields`, `replace:HOME`, `replace:PID`, `trim:trailing` | `tests/vectors/ctl/no-run-limit.json`、`tests/ctl_test.ta#run_no_run_limit` | W12-1 强化：7 个历史 run 均为 PID 存活且带 `subagent` 标记的 live subagent run，7 个新 serve 仍全部成功（code=0、7 个 id-file 写入、无 `limit reached` 文案）、缓存历史状态不变，且启动调用序中无 runs 目录 `list` 扫描（`register_run` 增量写缓存，启动与历史 run 数量解耦）。原 `ctl/limit-6*` 7 个向量随闸门移除一并删除，规则非 weaken 而是整体移除（见 W12-1 小节）。 |

| ` ctl/registry-isolation ` | 规格推导| ` docs/archive/tinyactor-rewrite-design.md ` §4.1 / §4.2 、` docs/modules/07-ctl-subagent.md ` §5 R7.12 ；锚点原版` subcommand/run/tui/meta.go : 47 -67 ` （` ~ / . ai/runs ` ）；W12-1 断言反转：启动不再扫描 runs 目录 | ` sort : fields `, ` replace : HOME `, ` trim : trailing ` | ` tests/vectors/ctl/registry-isolation.json ` | 有意偏离：ai6 只读` ~ / . ai/runs ` ；断言旧` ~ / . ai/runs ` 零fs/proc/socket 访问，旧文件内容不变。W12-1 起断言 serve 启动调用序中**无** runs 目录 `list` 扫描（`register_run` 增量写缓存，启动与历史 run 数解耦）。A2 就地更新：base 从 `~/.ai6` 切到 `~/.ai`，fixture/期望路径随新 base 改变，行为断言不变。 |
| ` ctl/tmux-naming ` | 规格推导| 原版` skills/subagent/SKILL.md ` 的` agent- $ RUN_ID-* ` 命名纪律；` docs/modules/07-ctl-subagent.md ` §5 R7.12 （slug `[a-z0-9-] ` ）| ` sort : fields `, ` trim : trailing ` | ` tests/vectors/ctl/tmux-naming.json ` | slug 规则来自设计；空格丢弃而非替换；断言fake proc 的argv 与slug 字符集合法性|
| `ctl/watchdog-crash-log` | 规格推导（ai6 健壮性补强，偏离登记） | 2026-02 PID 55423 事故：serve stderr 被重定向 /dev/null，关键 actor（hub/acp-server/ctl-server/agent/unix-acceptor）死亡零取证；原版 Go 无此问题（pprof/日志体系不同） | 无 | `tests/vectors/ctl/watchdog-crash-log.json`；`tests/watchdog_test.ta#main` | watchdog monitor 关键 actor，DOWN（含 normal）逐条追加 `<run_dir>/crash.log`（毫秒时间戳前缀）并写 stderr；断言 crash 与 normal 两种 reason 都落盘。 |
| `ctl/watchdog-on-crash` | 故障取证（run a1796906456169-83728-1）+ 规格推导 | 故障：acp-server `crash:oom` 后 agent 孤儿化继续烧 LLM tokens、run 状态停在 running；`modules/ctl/watchdog.ta#start_with`、`src/main.ta#core_on_crash`（cancel agent + `registry.mark_status(cdep, run_id, "failed")`） | 无（内联断言） | `tests/watchdog_test.ta#main`（on_crash 场景） | watchdog 升级：`start_with(on_crash, log_line, watches)` 在非 normal 退出（crash/noproc）时触发回调，normal 退出不触发；serve/acp 装配注入 cancel 在跑 agent + 标 run failed。**ai6 增强（无原版对应）**：原版 supervisor 语义由进程树天然兜底，ai6 actor 树需显式止损。
| `acp/watch-seq` | 原源码 | `/Users/genius/project/ai/subcommand/run/watch_model.go:616-653` `followWatch`（每 update `seq++`、结束无条件 stderr `__seq:%d` 单行）；`docs/design/agent-control.md` §3.3 C8/D5/D9 | `drop:ts`, `sort:fields` | `tests/vectors/acp/watch-seq.json` | 断言 from_seq 起点接续（行内 seq 从 from_seq+1 起）与结束 `__seq` 终值单调递增。非等价/推导：①`__seq` 只在 watch 结束 stderr 输出单行（契约 C8/D5/D9「不每行输出一个」+原版 :652），任务书 C「每条事件行带单调递增的 __seq 输出」解释为「每条事件行使 seq 计数递增」——原版 ACPUpdate 无 Seq 字段，envelope 不落 seq；②跨 follow 接续的持久起点 `run.json` 的 `watchSeq` 字段是 ai6 推导（原版 fromSeq CLI 恒 0），依据任务书 C/向量 4「不倒退不重复」指 seq 值。 |
| `agent/events-mirror` | 原源码 | `/Users/genius/project/ai/subcommand/run/run.go:380-419` `mirror`（只镜像 `_turn_end`、每 turn 恰一次）；`/Users/genius/project/ai/subcommand/run/acp.go:776-778` `meta`（success=Error==""）；`docs/modules/06-agent.md` §3 TurnEnd 不变量 | `drop:ts`, `sort:fields` | `tests/vectors/agent/events-mirror.json` | 断言每次 TurnEnd 恰好一次镜像回调（`events_mirror_calls: ["true:"]` 单元素=恰一次）。error/cancelled/max_turns 的映射由 `tests/vectors/ctl/events-since-seq.json` 的 mirror_reason_cases 覆盖（推导依据同该条目）。 |
| `ctl/events-since-seq` | 原源码 | `/Users/genius/project/ai/subcommand/run/watch_model.go:495-555` `machineWatch`（stat+seek+ReadString 到 EOF 原样打印、末尾 `__offset`、offset>size 不报错）；`/Users/genius/project/ai/subcommand/run/run.go:380-419` `mirror`（agent_end 四字段 JSON）；`/Users/genius/project/ai/subcommand/run/acp.go:776-778` `meta`（success=Error==""） | `sort:fields`, `drop:ts` | `tests/vectors/ctl/events-since-seq.json` | machine_read 三组边角（缺失报错 exit 1／空文件 `__offset:0`／offset 超 EOF 输出 `<offset>`）与尾残行拼 `__offset` 的字面形态逐条对齐 `machineWatch`。非等价/推导：①镜像映射表 ai6 reason→(success,error)：done/max_turns/cancelled→(true,"")，error→(false,"error")——ai6 链路缺失错误文本，原版 meta 只有 success/error 两字段；②warn 文案 `error: cannot open events file: <path>` 与原版 Go `%v` 错误串不同；③原版 Seek 失败分支（`error: seek failed`）在 ai6 不可达（offset>=0 恒成功）故不实现。 |
| `ctl/resolve-machine` | 原源码 | `/Users/genius/project/ai/subcommand/run/watch_model.go:852-889` `resolveRunForMachineWatch`（`--since` 机器模式：显式 id 先按 run 目录精确 `LoadRunMeta`、不看 status；其次前缀 `FindByPrefix` 全状态；无匹配 exit 1、歧义 exit 2） | `sort:fields` | `tests/vectors/ctl/resolve-machine.json` | 断言 done/killed 状态的 run 也能被 `--since` 解析（`resolve.resolve` 的 visible=running/failed 过滤不适用）；歧义与无匹配的文案按原版 `ambiguous prefix %q matches %d runs` / `no run found matching %q`。非等价：ai6 无 `--id` 缺省时的 cwd 自动选择（`resolve.resolve` 既有差异），`--since` 同样要求显式 `--id`/`--id-file`。 |
| `ctl/watch-since-branch` | 原源码 | `/Users/genius/project/ai/subcommand/run/watch_model.go:411` `sinceFlag`（默认 -1）、`:418` `machineMode := *followFlag || *sinceFlag >= 0`、`:436` `if *followFlag` 先于 `:460` `if *sinceFlag >= 0`、`:503-532` `machineWatch`（只读文件、不连 socket） | `sort:fields` | `tests/daily_smoke.sh` STEP 3b（L3 观测；无独立 L1 向量，L1 侧由 `ctl/events-since-seq` + `ctl/resolve-machine` 覆盖） | 断言：`watch --since 0` 只读 `events.jsonl`（同 run 的 fake 计数 unix socket 连接数 = 0）、末尾 `__offset:<stat 字节数>`；文件未增长时只输出 `__offset` 不重播；`--since` 与 `--follow` 同给时 follow 赢（exit≠0 且无 `__offset`）。非等价：①`--since abc` 经 `str.to_int` 得 0（原版 `flag.Int64` 直接报错退出），非法值按「从 0 开始」处理；②ai6 无 TUI attach 模式，非机器模式统一走 ACP watch。 |
| ` ctl/socket-long-path ` | 规格推导| ` docs/modules/07-ctl-subagent.md ` §5 R7.12 、` docs/archive/tinyactor-rewrite-design.md ` §3 / §4.2 | ` sort : fields `, ` trim : trailing ` | ` tests/vectors/ctl/socket-long-path.json ` | 短目录为` h- ` + sha256(id) 前16 位，同id 稳定；真实id 保留在id-file 。传输层有意偏离：TA 只有` lib/tcp.ta ` 无Unix domain socket ，id-file.socket 存` 127.0 . 0.1 : < port> ` ，运行态文件在` ~ / . ai6/runs/<dir>/ ` ；目的同为本地控制，L3 smoke 才用真loopback |
| ` trace/round-trip ` | 原源码| ` / Users/genius/project/ai/pkg/traceevent/types.go : 38 -64 ` ` Phase ` / ` TraceEvent ` ；` docs/modules/08-trace.md ` §7 | ` sort : fields `, ` drop : ts ` | ` tests/vectors/trace/round-trip.json ` | 固定now ，5 行JSONL ；时间戳字段不参与逐字节比较|
| ` harness/fake-llm-deterministic ` | 规格推导| ` docs/modules/09-test-harness.md ` §3 / §6 ；` docs/archive/tinyactor-rewrite-design.md ` §6.3 | ` trim : trailing `, ` sort : fields ` | ` tests/vectors/harness/fake-llm-deterministic.json ` | 依据「按调用序号返回脚本响应、请求体追加JSONL 」约束；本任务只建fake 本身，不含真实HTTP server |
| ` config/default-path ` | 原源码| ` / Users/genius/project/ai/pkg/config/config.go : 183 -196 ` ` ResolveConfigPath ` / ` GetDefaultConfigPath ` ；` docs/modules/01-config.md ` §7 | ` sort : fields `, ` trim : trailing ` | ` tests/vectors/config/default-path.json ` | 无` AI_CONFIG_PATH ` 时固定` $ HOME/.ai/config.json ` ；假FS 中` thinkingLevel=high ` |
| ` config/defaults ` | 原源码| ` / Users/genius/project/ai/pkg/config/config.go : 206 -235 ` ` DefaultConfig ` ；` / Users/genius/project/ai/pkg/compact/compact.go : 103 -113 ` ` DefaultConfig ` ；` docs/modules/01-config.md ` §7 | ` sort : fields `, ` trim : trailing ` | ` tests/vectors/config/defaults.json ` | 空` { } ` 触发内置默认：5 / 60 / 10000 、compactor 原版数值|
| ` config/model-lookup ` | 实测| ` ~ / . ai/models.json ` 2026 -11 -21 读取（` providers.<name>.models[] ` ）；` docs/modules/01-config.md ` §5 R1.6 、§7 | ` sort : fields `, ` trim : trailing ` | ` tests/vectors/config/model-lookup.json ` | 跨provider 按id 查找；输入含` apiKey ` 但期望与` Config ` 均不含该字段|
| ` config/skill-frontmatter ` | 原源码| ` / Users/genius/project/ai/pkg/skill/parser.go ` ` parseFrontmatter ` 、` / Users/genius/project/ai/pkg/skill/loader.go ` ` loadFromDir ` ；` docs/modules/01-config.md ` §5 R1.7-R1.8 、§6 、§7 | ` sort : fields `, ` trim : trailing ` | ` tests/vectors/config/skill-frontmatter.json ` | 在§7 的3 个skill 基础上增加1 个重名目录，覆盖§6 重复名警告；输入含空` models.json ` 以隔离skill 警告；警告文本由纯函数返回，后续CLI 原样写stderr |
| ` config/role-whitelist ` | 实测| ` ~ / . ai/roles/coder/agent.yaml ` 2026 -11 -21 读取；` docs/modules/01-config.md ` §5 R1.9 、§7 | ` sort : fields `, ` trim : trailing ` | ` tests/vectors/config/role-whitelist.json ` | ` enabled : true ` 白名单按YAML 顺序保留；` system_prompt ` 相对role 目录解析|
| ` config/missing-all ` | 规格推导| ` docs/modules/01-config.md ` §5 R1.5 、§6 、§7 ；原项目默认配置值| ` sort : fields `, ` trim : trailing ` | ` tests/vectors/config/missing-all.json ` | 依据「文件不存在降级为默认值+ 警告，不阻塞启动」；缺文件警告为精确期望|
| ` config/role-missing ` | 规格推导| ` docs/modules/01-config.md ` §5 R1.10 、§7 ；原项目role-design.md （` - - role ` 不存在不回退）| ` sort : fields `, ` trim : trailing ` | ` tests/vectors/config/role-missing.json ` | ` load ` 返回` Err("role not found: nope") ` ；非0 退出码由后续CLI 任务实现，本向量只断言错误文本|
| ` llm/sse/multi-line-data ` | 原源码| ` / Users/genius/project/ai/pkg/llm/client.go : 264 -279 ` ` data : ` 行解析+ JSON 解析；` / Users/genius/project/ai/pkg/llm/client_test.go : 120 -122 ` （`[DONE] ` 前的usage-only 帧）；WHATWG 多行` data : ` 以` \ n ` 拼接；` docs/modules/02-llm.md ` §5 R2.3-R2.4 、§7 | ` drop : ts `, ` trim : trailing ` | ` tests/vectors/llm/sse/multi-line-data.json ` | 两个` data : ` 行位于同一帧，拼接后才是合法JSON ；` expect.usage ` 断言累计usage 随` Done ` 带回；本层只映射事件，不解析` argsDelta ` 之外的语义|
| ` llm/sse/comment-and-blank ` | 原源码| ` / Users/genius/project/ai/pkg/llm/responses_stream.go : 55 -58 ` （` : ` / 空行/ 非data 行忽略）；` / Users/genius/project/ai/pkg/llm/client.go : 275 -282 ` （`[DONE] ` 后立即返回）；` docs/modules/02-llm.md ` §5 R2.3-R2.4 | ` drop : ts `, ` trim : trailing ` | ` tests/vectors/llm/sse/comment-and-blank.json ` | 同时断言`[DONE] ` 后的text delta 帧不再产生事件（终止后关闭流）；本向量不修改` simple-delta ` |
| ` llm/sse/tool-delta ` | 原源码| ` / Users/genius/project/ai/pkg/llm/client_test.go : 348 -361 ` （id/name 首帧+ arguments 两片段+ `[DONE] ` ）；` / Users/genius/project/ai/pkg/llm/client.go : 374 -399 ` ；` docs/modules/02-llm.md ` §5 R2.6 | ` drop : ts `, ` trim : trailing ` | ` tests/vectors/llm/sse/tool-delta.json ` | 三条` tool_call_delta ` 的` argsDelta ` 拼接后必须等于向量的` args_json ` ；本层不解析该JSON ，只由测试校验拼接结果|
| ` llm/sse/thinking ` | 原源码| ` / Users/genius/project/ai/pkg/llm/client_test.go : 676 -680 ` （` reasoning_content ` ）；` / Users/genius/project/ai/pkg/llm/anthropic.go : 239 -267 ` （` content_block_delta ` 的` text_delta ` / ` thinking_delta ` / ` input_json_delta ` ）；` docs/modules/02-llm.md ` §5 R2.6 | ` drop : ts `, ` trim : trailing ` | ` tests/vectors/llm/sse/thinking.json ` | 两种provider 的delta 形状走同一事件名；原版Anthropic ` thinking_delta ` 取` delta.thinking ` ，不是` delta.text `；双键去重及优先级向量依据用户提供的 radiance 双字段实测和本任务约定（reasoning_content > thinking > reasoning，空值回退）。 |
| ` llm/sse/malformed-3 ` | 规格推导| ` / Users/genius/project/ai/pkg/llm/client.go : 314 -315 ` 、` / Users/genius/project/ai/pkg/llm/anthropic.go : 196 -198 ` （单帧坏JSON ` continue ` 跳过，不报错）；` docs/modules/02-llm.md ` §5 R2.5 、§6 （连续3 帧失败终止）、§7 | ` drop : ts `, ` trim : trailing ` | ` tests/vectors/llm/sse/malformed-3.json ` | 原版只有「跳过坏帧」；「连续3 帧→` Error("transport", "malformed sse") ` 且不发` Done ` 」来自ai6 设计约束，属有意增强；输入使用CRLF 且末尾无换行|
| ` llm/sse/split-invariance ` | 规格推导| ` docs/modules/02-llm.md ` §3 不变量（任意分片同帧序列）/ §9 （1 / 3 / 7 字节属性测试）；` docs/archive/tinyactor-rewrite-design.md ` §5 P0 Feature 2 (1) -2 (3) 、§7 （CRLF/ 半闭/ 超帧）| ` drop : ts `, ` trim : trailing ` | ` tests/vectors/llm/sse/split-invariance.json ` | 属性向量：同一文本按1 / 3 / 7 字节切分后帧种类与事件序列必须一致；首帧用CRLF 覆盖跨分片边界；超帧输入按向量的` max_frame_bytes+1 ` 构造3 帧，期望` Error(transport) ` ，等价于R2.5 的超限容错|

# # SSE 测试归一化说明

- 本批7 个` llm/sse/* ` 向量（含既有` simple-delta ` ）的SSE 文本都不含` start ` 帧；` tests/llm_test.ta ` 在把帧映射为事件后于头部补入一个` types.Start ` 。这是测试侧的流级归一化，不是` frame_to_events ` 的行为：纯函数层只逐帧映射，由后续` stream ` actor 负责在流首发` Start ` 。此说明独立于` simple-delta ` 既有备注，对该向量同样适用。
- ` llm/sse/split-invariance ` 与` llm/sse/malformed-3 ` 的尾部无空行帧由解码层的EOF flush （` sse.finish ` ）交付，与流式调用方在连接半闭时flush 的行为一致；不改动向量文本。
- 超帧断言直接调用纯函数` sse.classify_frame ` 逐帧判定（向量` max_frame_bytes+1 ` 构造3 帧），不把1 MB 文本喂给基础库的逐字符缓冲：基础库没有长度上限，超帧行为在ai6 的帧分类边界观测。理由见最终报告Risks 。

# # 有意偏离原版

- session WAL ：不读取/ 兼容旧` ~ / . ai/sessions/** ` 格式（设计§5 P0 Feature 6 、用户明确指示），故` session/wal/append-order ` 为规格推导而非原源码逐字节对照。
- tools 并发：` docs/modules/03-tools.md ` §8 记录了原版默认10 / 排队60 s 与ai6 配置默认5 的差异；首个向量不涉及并发，暂不产生偏离条目。
- config 警告：原版直接写stderr ；ai6 的` config.load ` 保持纯函数，把警告文本放进` Config.warnings ` （` WARN skill .. . ` 、` WARN config .. . ` 、` WARN models .. . ` ），由后续CLI 原样写stderr 。理由：任务约束禁止config 写文件/ 进程副作用，且要让假FS 测试可精确断言文本。
- config 额外字段：` Config ` 增加` configPath ` 、` pathSource ` 、` warnings ` ，` Role ` 增加` prompt ` 、` toolOrder ` ，用来承载R1.1/R1.2 路径来源、R1.10 prompt 和R1.9 白名单顺序；原版结构体字段名不同，但可观察值来自上述锚点。
- role 参数入口：纯函数` load(env, fs) ` 用` AI_ROLE ` 传递原版CLI 的` - - role ` ；后续CLI 任务负责把flag 映射为该env 项。

# # P2-T2 新增向量（请求编码+ 错误策略）

以下9 条只追加在本文末尾，不改动P2-T1 的既有条目。请求向量的` input.apiKey ` 是测试哨兵：
` expect.body ` 与实现输出都不允许出现该字符串；凭据由后续stream actor 注入HTTP 头。

| 向量ID | 来源类型| 来源| 归一化规则| 对应向量文件| 备注|
| - - - | - - - | - - - | - - - | - - - | - - - |
| ` llm/request/openai ` | 原源码| ` / Users/genius/project/ai/pkg/llm/client.go : 103 -155 ` （model/messages/tools/stream/stream_options/tool_choice/max_tokens ）、` / Users/genius/project/ai/pkg/llm/thinking.go : 16 -70 ` （reasoning_effort ）、` docs/modules/02-llm.md ` §5 R2.1-R2.2 、§7 | ` sort : fields `, ` drop : sessionId `, ` trim : trailing ` | ` tests/vectors/llm/request/openai.json ` | ` api=openai-completions ` ；assistant 的` reasoning_content ` 按` pkg/llm/types.go : 64 -107 ` 放同层；tool_calls 的` type : function ` 用原版工具形状；` apiKey ` 只作哨兵不进body |
| ` llm/request/anthropic ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/llm/anthropic.go : 366 -525 ` （system blocks 、tool_use/tool_result 分组、input_schema 、tool_choice 、max_tokens ）；thinking 对象来自` docs/modules/02-llm.md ` §5 R2.2 （原版builder 无该字段）| ` sort : fields `, ` drop : sessionId `, ` trim : trailing ` | ` tests/vectors/llm/request/anthropic.json ` | ` thinking= { "type" : "enabled" } ` ；原版Anthropic builder 没有注入thinking ，也没有budget_tokens ，设计未给出budget 数值，故不臆造；有意偏离见下|
| ` llm/request/anthropic-messages ` | 原源码+ 规格推导| 同` llm/request/anthropic ` ；别名映射来自` docs/modules/02-llm.md ` §5 R2.1 | ` sort : fields `, ` drop : sessionId `, ` trim : trailing ` | ` tests/vectors/llm/request/anthropic-messages.json ` | ` anthropic-messages ` 必须与` anthropic ` 同body 且warnings 为空|
| ` llm/request/codex-responses ` | 规格推导| ` docs/modules/02-llm.md ` §5 R2.1 （` openai-responses ` / ` openai-codex-responses ` →openai-completions 序列化器）；原版差异见` / Users/genius/project/ai/pkg/llm/openai_responses.go : 438 -580 ` | ` sort : fields `, ` drop : sessionId `, ` trim : trailing ` | ` tests/vectors/llm/request/codex-responses.json ` | 有意偏离原版Responses API 的` input ` / ` store : false ` / 扁平tools / ` reasoning.effort ` 形状；按ai6 设计统一为OpenAI 兼容body ；sessionId 不进body |
| ` llm/request/unknown-api ` | 规格推导| ` docs/modules/02-llm.md ` §5 R2.1 （未知api 按OpenAI 兼容处理并返回一次WARN ）；原版` / Users/genius/project/ai/pkg/llm/client.go : 30 -38 ` 静默走默认分支| ` sort : fields `, ` drop : sessionId `, ` trim : trailing ` | ` tests/vectors/llm/request/unknown-api.json ` | 警告以` warnings ` 数据返回；文本固定为` WARN llm : unknown api mystery-api, using openai-completions serializer ` ；有且仅有一条，不写文件、不打印stdout |
| ` llm/error/rate-limit ` | 原源码| ` / Users/genius/project/ai/pkg/llm/errors.go : 310 -323 ` （` too many requests ` / ` quota exceeded ` 等关键词）、` : 197 -214 ` ；` / Users/genius/project/ai/pkg/agent/llm_retry.go : 15 -20, 178 -190 ` | ` sort : fields `, ` trim : trailing ` | ` tests/vectors/llm/error/rate-limit.json ` | 第一次429 后重试一次成功；额外断言400 + ` quota exceeded ` 也分类为rate_limit 、500 / 502 / 503 / 504 可重试、401 / 403 不重试；只观察次数与退避数值，不真实sleep |
| ` llm/error/rate-limit-exhaust ` | 原源码| ` / Users/genius/project/ai/pkg/agent/llm_retry.go : 16 ` （8 次）、` : 178 -190 ` （` base * 2 ^ (n-1) ` ）；` docs/modules/02-llm.md ` §5 R2.8 | ` sort : fields `, ` trim : trailing ` | ` tests/vectors/llm/error/rate-limit-exhaust.json ` | 9 次请求/ 8 次重试后终端` Error(rate_limit, .. .) ` ；ai6 的` n ` 从0 起算（首次重试延迟= base_delay_ms ），无jitter/30s 上限，见下|
| ` llm/error/context-length ` | 原源码| ` / Users/genius/project/ai/pkg/llm/errors.go : 129 -145, 277 -308 ` （context 关键词优先）；` / Users/genius/project/ai/pkg/agent/llm_retry.go : 40 -63 ` （不重试）| ` sort : fields `, ` trim : trailing ` | ` tests/vectors/llm/error/context-length.json ` | 400 + ` maximum context length exceeded ` →0 次重试，终端` Error(context_length, .. .) ` |
| ` llm/error/reasoning-required ` | 原源码| ` / Users/genius/project/ai/pkg/llm/errors.go : 104 -120, 150 -160 ` （` reasoning_content ` + ` passed back ` ）、` / Users/genius/project/ai/pkg/agent/llm_retry.go : 17 -20, 40 -53 ` （上限2 且可重试）| ` sort : fields `, ` trim : trailing ` | ` tests/vectors/llm/error/reasoning-required.json ` | 400 但该条件瞬时可重试；第一次重试后成功，故只发生1 次重试|

# # # P2-T2 有意偏离原版

- ` openai-responses ` / ` openai-codex-responses ` ：原版` pkg/llm/openai_responses.go : 438 -580 ` 使用Responses API 专用body ；ai6 按` docs/modules/02-llm.md ` §5 R2.1 与任务约束统一走OpenAI 兼容序列化器。依据是用户的明确规则，不是「与原版等价」。
- Anthropic thinking ：原版` buildAnthropicRequest ` 不注入thinking ；ai6 按R2.2 增加顶层` thinking= { "type" : "enabled" } ` 。设计未给出` budget_tokens ` 数值，故不补该字段。
- 未知api WARN ：原版静默使用默认分支；R2.1 要求返回一次WARN 。` encode_request ` 保持任务契约返回String ，WARN 由同模块纯函数` encode_request_with_warnings ` 的` EncodedRequest.warnings ` 承载，供后续actor 决定如何输出。
- 401 / 403 ：任务约束「不重试」优先；即使body 命中rate-limit 关键词，` is_retryable ` 也返回false 。原版` IsRetryableError ` 对` RateLimitError ` 无条件返回true 。
- 退避：` backoff_ms(base, n) ` 中` n ` 是已重试次数（0 起），首次重试为` base ` ；原版` retryDelay ` 用1 起attempt 、rate-limit 固定3 s 基值、30 s 上限与时间jitter 。ai6 只计算纯数值，base 由调用方注入，不做jitter/ 上限；测试只断言次数与数值序列。
- ` apiKey ` ：配置` Model ` （` modules/config.ta : 16 -19 ` ）没有该字段；后续actor 负责头部凭据，编码层不接触它。

| ` llm/error/mid-stream-eof ` | 规格推导+ 原源码SSE 形状| ` docs/modules/02-llm.md ` §5 R2.9 、§7 ；` docs/archive/tinyactor-rewrite-design.md ` §5 P0 Feature 2 (5) ；delta 帧形状来自` / Users/genius/project/ai/pkg/llm/types.go : 181 -220 ` （经` tests/vectors/llm/sse/simple-delta.json ` ）；脚本` tests/vectors/llm/responses/mid-stream-eof.sse ` | ` drop : error_message `, ` trim : trailing ` | ` tests/vectors/llm/error/mid-stream-eof.json ` | ` drop : error_message ` ：只断言终端kind=transport ，错误文案由actor 实现决定；末帧在JSON 中途截断且无` \ n \ n ` ，fake server 随即关闭socket ；必须无` done ` |
| ` llm/cancel ` | 规格推导| ` docs/modules/02-llm.md ` §5 R2.10 、§4 、§7 ；` docs/archive/tinyactor-rewrite-design.md ` §4.3 / §5 P0 Feature 4 (5) ；无限流帧形状来自` tests/vectors/llm/responses/infinite.sse ` （同simple-delta 的原版` text_delta ` ，每次写出的帧带` \ n \ n ` 帧结束符以便增量解码）| ` drop : error_message `, ` drop : ts `, ` trim : trailing ` | ` tests/vectors/llm/cancel.json ` | 取消后终端kind=cancelled ；观察窗口内delta 数为0 ；连接关闭由fake server 的发帧actor 报告` 'closed ` 作为可观察证据|

# # # P2-T3 集成归一化说明

- 事件文本统一为` start ` / ` text_delta : < s> ` / ` thinking_delta : < s> ` / ` tool_call_delta : < id> | < name> | < args> ` / ` done ` / ` error : < kind> ` ；` error ` 的message 字段按新向量的` drop : error_message ` 归一，只比较kind 。时间/ 请求id 不在` LLMEvent ` 中，` drop : ts ` 仅表示无动态字段参与比较。
- 重试向量沿用P2-T2 的` expect.delays ` / ` expect.requests ` / ` expect.events ` 作为期望来源：注入` sleep=0 ` 但用独立探针actor 记录每次调用参数，退避数值作为单独断言比对（不混进caller 的LLMEvent 序列）；请求次数与请求体从` tests/tmp/fake_llm_requests.jsonl ` 读取。
- 凭据头部命名来自原源码` / Users/genius/project/ai/pkg/llm/client.go : 176 ` （` Authorization : Bearer < apiKey> ` ）与` / Users/genius/project/ai/pkg/llm/anthropic.go : 90 -92 ` （` x-api-key ` + ` anthropic-version : 2023 -06 -01 ` ）；设计推导部分：ai6 由` LLMDeps.apiKey ` 注入，且断言apiKey 不进入body 。原版` x-opencode-session ` （client.go : 177 -179 ）未纳入本任务，因为sessionId 不在body 且fake server 不模拟opencode provider 。
- 有意偏离：原版HTTP 客户端整体带超时/ 重定向与TLS ，ai6 集成向量只走loopback HTTP 与注入的` connect ` ；`[DONE] ` 后终止读、EOF 报transport 、cancel 发Error("cancelled") 均为` docs/modules/02-llm.md ` R2.4/R2.9/R2.10 的设计推导，不是原版差分实测。退避上限、关键词分类、序列化继续复用P2-T2 纯函数，不在actor 内复制。

# # # P2-T4a tools 执行契约（registry / bash / guard / truncate ）

| 向量ID | 来源类型| 来源| 归一化规则| 对应向量文件| 备注|
| - - - | - - - | - - - | - - - | - - - | - - - |
| ` tools/bash/ok ` | 原源码| ` / Users/genius/project/ai/pkg/tools/bash.go : 254 ` ` / bin/sh - c ` ；` docs/modules/03-tools.md ` §7 | ` trim : trailing ` | ` tests/vectors/tools/bash/ok.json ` | 假Proc 返回固定stdout ；断言argv 精确为` / bin/sh - c printf hello ` ，不启动真实shell |
| ` tools/bash/nonzero ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/tools/bash.go : 521 -539 ` （` Command exited with error(exit code N) ` ）；` docs/modules/03-tools.md ` §6 R3.5 、§7 | ` trim : trailing ` | ` tests/vectors/tools/bash/nonzero.json ` | 原版把stderr 混入output 流；ai6 额外以` stderr : < summary> ` 明确摘要（最多500 字符），格式差异见下；ok 语义修正（E2E 实跑 2026-11-26）：非零退出→ok:true（原版 bash.go:498/483 返回 (content,nil)、tool_exec.go:258 仅 err!=nil 才 IsError，ACP status=completed）。|
| ` tools/bash/timeout ` | 原源码| ` / Users/genius/project/ai/pkg/tools/bash.go : 136 -163 ` （timeout 单位秒、默认120 、0 = 无限、上限14400 、超时kill ）；` docs/modules/03-tools.md ` §6 R3.1 、§7 | ` trim : trailing ` | ` tests/vectors/tools/bash/timeout.json ` | 假Proc 返回` timedOut=true ` + 部分stdout 作为kill 证据；向量断言timeout=1 被记录到ProcCall；ok 语义修正（同 nonzero）：超时→ok:true。|
| ` tools/bash/guard ` | 原源码| ` / Users/genius/project/ai/pkg/middlewares/destructive_guard.go : 20 -63 ` （` defaultProtectedPatterns ` 、` warningText ` ）；` docs/modules/03-tools.md ` §6 R3.2 、§7 | ` trim : trailing ` | ` tests/vectors/tools/bash/guard.json ` | 只追加警告、原文与退出码不变；ProcCall 仍恰好1 条|
| ` tools/bash/kill-guard-block ` | 原源码| ` / Users/genius/project/ai/pkg/tools/bash.go : 136 -149 、:704 -707 ` （` isDangerousTmuxKill ` ，正则` \btmux\s+kill-server\b ` ）；` pkg/tools/bash_timeout_test.go : 167 -187 ` （绕过变体）；` docs/modules/03-tools.md ` §6 R3.14 | ` trim : trailing ` | ` tests/vectors/tools/bash/kill-guard-block.json ` | 6 条命中命令在构造ProcCall 前返回` ok:true ` + 原版逐字提示；` ProcCall ` 为0 条，证明未执行|
| ` tools/bash/kill-guard-allow ` | 原源码| ` / Users/genius/project/ai/pkg/tools/bash.go : 706 -707 ` （` \b ` 词边界）与` pkg/tools/bash_timeout_test.go : 175 -181 ` （允许用例）；` docs/modules/03-tools.md ` §6 R3.14 | ` trim : trailing ` | ` tests/vectors/tools/bash/kill-guard-allow.json ` | ` xtmux ` 前缀、` kill-session ` /` list-sessions ` 与` grep -r 'kill-server' ` 文本提及不命中；ProcCall 恰好1 条且argv 逐字一致|
| ` tools/output/truncate ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/truncate/truncate.go : 20 -60 ` （marker 格式）、` / Users/genius/project/ai/pkg/truncate/estimate.go : 5 -23 ` （ceil(chars/4) ）；` docs/modules/03-tools.md ` §6 R3.4 、§7 | ` trim : trailing ` | ` tests/vectors/tools/output/truncate.json ` | 20000 个x 、maxChars=10000 ；保留前缀并在末尾追加marker ，剩余10027 字符→ceil(10027 / 4) = 2507 tokens |
| ` tools/unknown ` | 规格推导| ` docs/modules/03-tools.md ` §6 R3.11 、§7 | ` trim : trailing ` | ` tests/vectors/tools/unknown.json ` | 未知工具不查注册表runner 、不调用Proc ；` output ` 以` unknown tool : ` 开头|
| ` tools/specs-sorted ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/tools/ { registry.go, bash.go, read.go, write.go, edit.go, multiedit.go, grep.go, find_skill.go, change_workspace.go } ` 的` Name() ` / ` Parameters() ` ；` docs/modules/03-tools.md ` §5 / §6 、` docs/archive/tinyactor-rewrite-design.md ` §4.3 | ` sort : fields `, ` trim : trailing ` | ` tests/vectors/tools/specs-sorted.json ` | 8 个builtin spec 元数据先列出但不实现执行（2026-12-06 删除 ai6 自有 find 工具，原版无同名工具）；测试注册` zeta_helper ` 验证排序与role 过滤|

# # # # P2-T4a 有意偏离与边界说明

- 注册表用不可变值` Registry ` 显式传递（` new/register/specs ` ），` execute(reg, .. .) ` 多一个注册表参数。TA 没有顶层可变状态；原版` Registry { Register, All } ` 的语义（按名字覆盖、列表可复现）由值传递保留。
- ` ProcCall ` 比文档§3 多` timeoutSec ` 字段，` ProcOutcome ` 多` timedOut ` 字段：这是R3.1 「timeout 必须可被假Proc 观察」的最小可观测扩展，不是原版接口。
- ` ToolResult.id ` 在P2-T4a 固定为空串：本任务没有LLM tool_call id 来源；agent 层后续负责填id 。
- 非零退出码文本不等于原版逐字节输出：原版把stderr 流式混入output ，只追加` Command exited with error(exit code N) ` ；ai6 按R3.5 额外输出` stderr : < summary> ` 并限制500 字符，向量锚定该格式。
- 截断marker 文本沿用原版` …N tokens truncated …` 与ceil(chars/4) 估算，但保留方式改为「前缀+ 末尾marker 」（任务明确要求末尾追加），不同于原版的prefix+marker+suffix 50 / 50 保留；` output_length == maxChars ` 。
- Destructive guard 用大小写敏感的子串匹配（先把空白归一为单空格）近似原版7 条正则；覆盖` rm - rf/-fr/-r ` 、` kill -9 ` 、` mkfs ` 、` dd if= ` 与fork-bomb 字面量，不做正则等价声明。
- builtin spec 的` description ` 取原版` Description() ` 的首句（或模块文档摘要），并非全文；本向量只断言name + schema 。
- 9 个builtin 中只有` bash ` 的` execute ` 可运行；其余工具调用返回` ok : false ` + ` tool not implemented : < name> ` ，不生成ProcCall ；ORIGIN 不把它们标记为已实现。

# # P2-T4b —tools 文件工具/ 路径/ 命令/ skill （9 个新向量）

` ExecCtx ` 扩展（来源：` docs/modules/03-tools.md ` §3 / §5 / §6 R3.3/R3.10 + 原项目只读锚点）：P2-T4a 的4 字段不足以表达「允许根目录」「HOME 」「文件副作用注入」「config skill 索引」，故在` modules/tools/types.ta ` 追加` allowedRoots ` 、` homeDir ` 、` fs : Fs(read, write, mkdir_p) ` 、` skills : List(config.Skill) ` ；` fs ` 的函数字段与` Proc ` 同形（TA 函数字段不能标注类型）。旧7 向量未提供这些字段，测试入口按cwd 兜底allowedRoots/home 、注入空假Fs 与空skill 列表，保持原断言不变。原4 字段顺序与语义不变。

| 向量ID | 来源类型| 来源路径| 归一化规则| 向量文件| 备注|
| - - - | - - - | - - - | - - - | - - - | - - - |
| ` tools/read/range ` | 原源码+ 模块文档| ` / Users/genius/project/ai/pkg/tools/read.go : 157 -195 ` （offset 1 - indexed 、limit 默认4000 、切行）；` docs/modules/03-tools.md ` §5 / §6 R3.3/R3.7 | ` trim : trailing ` | ` tests/vectors/tools/read/range.json ` | 3 个step 覆盖相对cwd 、` ~ / ` HOME 展开、offset 越界取可用范围；文件读只经假Fs ，` fs_calls ` 记录解析后的绝对路径|
| ` tools/write-then-read ` | 原源码+ 模块文档| ` / Users/genius/project/ai/pkg/tools/write.go : 50 -96 ` （MkdirAll + WriteFile + 成功文本）、` read.go : 157 -195 ` | ` trim : trailing ` | ` tests/vectors/tools/write/write-then-read.json ` | write →read 内容一致；临时目录只在假Fs 的` tests/tmp ` 隔离视图内，真机文件零副作用|
| ` tools/edit/ambiguous ` | 原源码+ 模块文档| ` / Users/genius/project/ai/pkg/tools/edit.go : 64 -95, 150 -165 ` （oldText 非空、多处匹配列出位置）| ` trim : trailing ` | ` tests/vectors/tools/edit/ambiguous.json ` | 输出含` line 1 ` / ` line 3 ` ；` files_after ` 断言文件未改|
| ` tools/edit/multiedit-atomic ` | 原源码+ 模块文档| ` / Users/genius/project/ai/pkg/tools/multiedit.go : 79 -160 ` （任一步失败不写回）；` docs/modules/03-tools.md ` §5 / §6 R3.8 | ` trim : trailing ` | ` tests/vectors/tools/edit/multiedit-atomic.json ` | ai6 按模块文档「顺序执行」在工作串上做，最后一次性写回；原版是基于原始内容的区间变换，失败语义相同|
| ` tools/grep/literal ` | 原源码+ 模块文档| ` / Users/genius/project/ai/pkg/tools/grep.go : 71 -124, 142 -165 ` （` rg - F ` / ` - m ` / ` - - no-heading ` / ` - - line-number ` 、` limitMatches ` ）| ` trim : trailing ` | ` tests/vectors/tools/grep/literal.json ` | 只经注入Proc ；argv 精确断言` rg .. . - F - m 2 ` ；输出取前2 条` path : line : text ` 行|
| ` tools/path/escape ` | 模块文档| ` docs/modules/03-tools.md ` §5 / §6 R3.3 （解析后必须在允许根目录内）| ` trim : trailing ` | ` tests/vectors/tools/path/escape.json ` | ` .. / .. / etc/passwd ` 归一为` / etc/passwd ` 后越界；` fs_calls=[] ` 、` proc_calls=[] ` 证明没有读写或进程调用|
| ` tools/find-skill/query-load ` | 原源码+ 模块文档| ` / Users/genius/project/ai/pkg/tools/find_skill.go : 102 -176, 259 -281, 315 -327 ` ；skill 字段来自` modules/config.ta : 21 -24 ` ；` docs/modules/03-tools.md ` §5 / §6 R3.10/R3.12 | ` trim : trailing ` | ` tests/vectors/tools/find-skill/query-load.json ` | 6 个查询覆盖name/description/aliases/keywords/useWhen/categories ；搜索结果含` Path : ` 行与尾部load 提示（:270-281 ）；`load=true` 的 location header 与 frontmatter 保留由 `tools/find-skill/rank` 覆盖，本向量只断言全文；全程无ProcCall |
| ` tools/find-skill/search-output ` | 原源码| ` / Users/genius/project/ai/pkg/tools/find_skill.go : 259 -281 ` （限5 条、` - name : desc ` + ` Path : ` 行、无FilePath 时` ( from index …) ` 标记、尾部提示行）| ` trim : trailing ` | ` tests/vectors/tools/find-skill/search-output.json ` | 7 个skill / 6 命中验证限5 条与输出格式；无path 条目验证` ( from index …) ` 标记。按 W5-D5 / P13 已改为 7 级 relevance rank + 稳定并列 + 上限 5；字典序仅为旧实现的非等价偏离，已撤销。150 rune 描述截断未实现（TA 无rune 截断原语，保留全文）。发现路径：AionUi 接入session a1795694347275-0 中模型因缺提示行而未能加载subagent 技能，用户问题未被回答 |
| `tools/find-skill/skill-index` | 原源码 + 实测 | `/Users/genius/project/ai/pkg/tools/find_skill.go:44-49`（默认路径 `$HOME/.ai/skill-index.json`）、`175-244`（Phase1 direct 命中登记 directMatches 并跳过 Phase2 重排名；Phase2 按 aliases(rank1)/keywords(rank2)/categories(rank3)/use_when(rank4) OR 单 token 匹配；未加载条目以无 path 形式返回）、`384-402`（loadSkillIndex）；index 条目内容摘自真实 `~/.ai/skill-index.json` 的 subagent/tmux/agent-browser 条目（2026-11 实读：subagent frontmatter description 无 "subagent" 字样，纯 frontmatter 匹配搜不到，任务书 W14 根因）；任务书 W14 V1-V4/V6 | `trim:trailing` | `tests/vectors/tools/find-skill/skill-index.json` | 8 个 case（W14-fix-round1 起：`tools/find-skill/skill-index` 与 `index-missing` 在 tools_test 的 dispatch 显式路由到 cases 型 runner `run_rank_vector`，此前误入通用 `run_steps` 分支空转通过，Evaluator 判 FAIL 后修复）：`subagent` 经 index keywords 命中（V1）、中文别名 `子代理` 与多词别名 `多 agent` 经 aliases 命中（V2，`matchTokens` 任一 token 命中即 true）、`pane` 经 tmux index keywords 命中（V3）、`browser automation screenshot` 经 frontmatter description 全 token 直配 rank5 且不被 Phase2 重排名（V4 回归）、`load=true name=code-rag` 按名加载不变（V4 回归）、仅存在于 index 的 `ones` 输出 `(from index — skill may not be currently loaded)` 且不记 usage（V6）；`browser automation cli` 同时命中已加载 agent-browser 的 desc 全 token 直配(rank5)与 index alias(本应 rank1)，断言整段输出顺序为 use_when rank4 的 index-only `shell-tools` 在前、agent-browser 保持 rank5 在后（若 Phase2 重排名则 alias rank1 会使 agent-browser 排到最前，断言 FAIL）——V4「直配不被 Phase2 重排名」的可观察等价 case（`find_skill.go:175-196,259-261`）；每个 search case 断言恰好一次 `read:$HOME/.ai/skill-index.json`。**机制偏离（登记）**：原版在 `NewFindSkillTool` 构造时读一次 index，ai6 无构造 seam，改为 search 分支经注入 Fs 惰性读一次，路径与读取失败降级语义一致。 |
| `tools/find-skill/index-missing` | 原源码 | `/Users/genius/project/ai/pkg/tools/find_skill.go:384-402`（loadSkillIndex 读不到返回 nil 即静默跳过 Phase2，不报错；坏 JSON 同路径降级，由 config_test 的 parse_skill_index 单测覆盖）；任务书 W14 V5 | `trim:trailing` | `tests/vectors/tools/find-skill/index-missing.json` | index 文件缺失时 search 不报错，frontmatter description 匹配路径不受影响，仍恰好一次 index 读调用（返回 nil 后降级为无 index）。 |
| `tools/find-skill/rank` | 原源码 + 规格推导（P13/A7/W5-D5） | `/Users/genius/project/ai/pkg/tools/find_skill.go:113-140,160-196,209-227,245-287,305-367`；`docs/design/prompt-injection.md:130-143`（排序行「数字越小越相关」）；`.pge/w5-decisions.md` W5-D5；W5-2 `modules/tools/skill_stats.ta:record_usage` | `trim:trailing` | `tests/vectors/tools/find-skill/rank.json` | 18 个案例覆盖 exact/alias/keyword/category/use_when/description/name 子串 7 级 rank、大小写不敏感、同 rank 稳定保留输入顺序、上限 5、缺失 query 精确报错、无结果固定文案、name 单独提示、load 已加载 skill 的 location header + 全文与磁盘回退保留 frontmatter，并断言 search/load 经 W5-2 stats 增加 usage 计数。W5-3b 补入 2 条：`rank-direction-lower-rank-first-across-layers` 用单个 query 同时命中 alias(rank 1) 与 description(rank 5)，断言低 rank 在前并钉死「数字越小越相关」方向（原 16 case 全为单层命中，无法捕获整体优先级取负）；`pathless-from-index-marker` 恢复无 path skill 的 `(from index — skill may not be currently loaded)` 逐条标记断言，并断言该条目不记 usage、同 query 命中的已加载条目正常记 usage（来源 `find_skill.go:270-281` 与既有 `tools/find-skill/search-output` 来源登记）。W14 更新：aliases/keywords/categories/use_when 数据源从 `input.skills` 字段改为真实形状的 `skill-index.json` fixture（`$HOME/.ai/skill-index.json`），`index-only` 条目移出 skills 列表、只存在于 index；search case 的 `fs_calls` 相应断言一次 index 读。18 个 case 的输出/排序/usage 期望在 Phase1(0/6/5)+Phase2(1-4) 两层语义下逐条复核不变（`rank-direction-lower-rank-first-across-layers` 的 alias(1) 先于 desc(5) 与原版双层语义一致，单函数合并 rank 已撤销）。**按契约实现，非偏离**：排序不再是名字典序（旧 `search-output` 向量的字典序期望已由本向量取代）。 |
| ` tools/change-workspace ` | * * 设计推导* * | ` docs/modules/03-tools.md ` §5 （只返回新cwd ，workspace 状态由ctl 层持有）；原项目` pkg/tools/change_workspace.go ` 仅作参数名/ 相对路径解析锚点| ` trim : trailing ` | ` tests/vectors/tools/change-workspace/basic.json ` | 设计推导：ai6 不在此工具内改进程cwd 、不解析symlink 、不查git root ；只返回解析后的新cwd 文本，环境切换留给ctl |

` specs-sorted.json ` 未修改：9 个builtin 的schema 在P2-T4a 已固定；本任务把registry 中除bash 外的8 个stub 换成真实runner ，bash 仍由` exec.execute ` 的专用路径执行以保留R3.1/R3.2/R3.4/R3.5 语义。

补充偏差说明（对应` tools/read/range ` ）：step 3 的` offset=9, limit=5 ` （10 行文件）按` docs/modules/03-tools.md ` §6 R3.7 返回可用范围（第9 –10 行）；原项目` / Users/genius/project/ai/pkg/tools/read.go : 184 -186 ` 在` offset > totalLines ` 时返回error 。ai6 以模块文档规则为准，不与原版等价。

# # P2-T4c —tools 并发上限与队列超时（2 个新向量）

并发契约来源：` / Users/genius/project/ai/pkg/agent/executor.go : 22 -53 ` （带缓冲channel 作为信号量、` queueTimeout ` 秒数、0 = 无限等待、超时返回` tool queue full, timeout after .. . ` ）；` docs/modules/03-tools.md ` §6 R3.6/ §7 ；` docs/archive/tinyactor-rewrite-design.md ` §5 P0 Feature 3 (4) （当前config 默认` maxConcurrentTools=5 ` 、` queueTimeout=60 ` ）。ai6 由` modules/config.ta ` 的` Concurrency(maxConcurrentTools=5, queueTimeout=60) ` 提供参数，原版Go 默认10 与ai6 默认5 的差异沿用P2-T4a 已记录的说明；本实现以现有config 为准。

| 向量ID | 来源类型| 来源路径| 归一化规则| 向量文件| 备注|
| - - - | - - - | - - - | - - - | - - - | - - - |
| ` tools/concurrency/peak ` | 原源码+ 模块文档| ` / Users/genius/project/ai/pkg/agent/executor.go : 29 -53 ` （带缓冲信号量、并发上限、release ）；` docs/modules/03-tools.md ` §6 R3.6 、§7 | ` unordered : ProcCall.argv `, ` trim : trailing ` | ` tests/vectors/tools/concurrency/peak.json ` | 10 个bash 调用、上限5 ；记录actor 观察acquire/release 各10 、峰值并发5 、排队5 、超时0 ；10 个结果齐全且ok : true 。并发ProcCall 到达顺序不确定，argv 用无序成员比较|
| ` tools/concurrency/queue-timeout ` | 原源码+ 模块文档| ` / Users/genius/project/ai/pkg/agent/executor.go : 39 -53 ` （抢不到slot 时计时等待、超时返回` tool queue full ` ）；` docs/modules/03-tools.md ` §6 R3.6 、§7 | ` unordered : ProcCall.argv `, ` contains : output `, ` trim : trailing ` | ` tests/vectors/tools/concurrency/queue-timeout.json ` | 前5 个占满slot ，第6 个排队；假时钟推进两次越过queueTimeout=1 后该结果ok : false 且output 含` tool queue full ` ，ProcCall 仍只有5 条，前5 个正常完成|

# # # # P2-T4c 有意偏离与边界说明

- 并发状态放在` modules/tools/concurrency.ta ` 的* * 单owner actor** （` Gate(pid) ` ）里：计数、FIFO 等待队列、` queueTimeout ` deadline 都由该actor 独占；调用方只通过` acquire/release/tick ` 消息访问，不持有共享可变计数。原版用` chan struct { } ` 信号量+ ` time.After ` ，ai6 用actor mailbox + 注入的假时钟，可观察语义相同但实现不等价。
- ` execute(reg, name, args_json, ctx, proc, gate) ` 新增第6 个` gate ` 参数，而不是扩展` ExecCtx ` ：` Gate ` 是actor Pid （运行时句柄），放在纯值` ExecCtx ` 里会让所有既有工具runner 的上下文构造都带上门；显式传参让16 个旧向量用` concurrency.unlimited() ` （` Gate(nil) ` ）保持同步语义不变。` Gate(nil) ` 不启动actor 、无消息开销。
- 超时是逻辑tick 驱动（` concurrency.tick(gate) ` 发送` TickMsg ` ），不是真实60 秒等待；测试向量把` queueTimeout ` 设为1 并推进两次tick 。` queueTimeout<=0 ` 时deadline=-1 表示无限等待，对齐原版` 0 = wait indefinitely ` 。
- 记录actor 只存在于测试侧（` tests/fake_concurrency.ta ` ）：通过` GateEvent ` + 同步ack 观察Acquired/Released/Queued/TimedOut ，峰值按` active - released ` 计算；生产路径observer 为nil ，零可观察副作用。` tests/fake_proc.ta ` 新增阻塞式假Proc （等待控制器放行），没有真实进程、真实sleep 或真实墙钟依赖。

# # # # P3-T1a session 纯函数层（9 个规格推导向量）

| 向量ID | 来源类型| 来源| 归一化规则| 对应向量文件| 备注|
| - - - | - - - | - - - | - - - | - - - | - - - |
| ` session/wal/bytes ` | 规格推导| ` docs/modules/04-session.md ` §3 文件格式/ §5 R4.9 ；` docs/archive/tinyactor-rewrite-design.md ` §4 D5 、§5 P0 Feature 6 | `[] ` （ts 固定，逐字节比较）| ` tests/vectors/session/wal/bytes.json ` | 外层字段顺序固定` seq, type, ts, payload ` ；payload 走` json.write ` 的键升序规范化；payload 内换行转义为` \ n ` ；每行以` \ n ` 结尾。固定ts 来自R4.9 的注入` now() ` |
| ` session/wal/partial-line ` | 规格推导| ` docs/modules/04-session.md ` §5 R4.2 、§6 ；` docs/archive/tinyactor-rewrite-design.md ` §7 session 边界| ` sort : fields ` | ` tests/vectors/session/wal/partial-line.json ` | 只有列表最后一行解析失败才忽略；前面完整行必须照常apply ；返回Ok ，不产生Error |
| ` session/wal/seq-gap ` | 规格推导| ` docs/modules/04-session.md ` §5 R4.3 、§7 | ` sort : fields ` | ` tests/vectors/session/wal/seq-gap.json ` | 期望值want=3 、实际值got=4 ；不猜测、不跳过后续行继续apply |
| ` session/wal/bad-entry ` | 规格推导| ` docs/modules/04-session.md ` §6 、§7 ；` docs/archive/tinyactor-rewrite-design.md ` §6.2 「来源必须可追溯」| ` sort : fields ` | ` tests/vectors/session/wal/bad-entry.json ` | 合法JSON 缺` type ` 字段→` bad-entry(seq=3) ` ；错误分类与seq 都来自解码层，不猜测字段|
| ` session/wal/replay-deterministic ` | 规格推导| ` docs/modules/04-session.md ` §5 R4.10 ；` docs/archive/tinyactor-rewrite-design.md ` §5 P0 Feature 6 (2) | ` sort : fields ` | ` tests/vectors/session/wal/replay-deterministic.json ` | 20 条entry ×100 次replay ，状态经` json.write ` 规范化后逐次相等；不用当前时间、不用随机id |
| ` session/wal/compact-apply ` | 规格推导| ` docs/modules/04-session.md ` §5 R4.4 、§7 ；摘要消息形状锚定原版` / Users/genius/project/ai/pkg/session/entries.go ` 的` compactionSummaryMessage ` / ` CompactionSummaryPrefix ` | ` sort : fields ` | ` tests/vectors/session/wal/compact-apply.json ` | compact payload 的` messages ` 数组是快照内容；apply 用「摘要消息+ 快照内容」替换messages ，旧5 条不可召回，并记录` lastCompaction=6 ` 。摘要外层文本沿用原版prefix/suffix ，但WAL 字段是新格式|
| ` session/wal/snapshot-equivalence ` | 规格推导| ` docs/modules/04-session.md ` §5 R4.6-R4.7 ；` docs/archive/tinyactor-rewrite-design.md ` §5 P0 Feature 6 (3) | ` sort : fields ` | ` tests/vectors/session/wal/snapshot-equivalence.json ` | 250 条entry ，间隔100 ；快照状态来自前100 行全量replay ；fold 只apply seq>100 的entry ；两种路径规范化状态文本相等|
| `session/wal/snapshot-missing` | 规格推导 | `docs/design/session-and-resume.md` §5.1 step 3、§3.3、§9 A5；原项目 `pkg/context/message.go:151` 的 summary 前缀；`docs/modules/04-session.md` §5 R4.7 | `sort:fields` | `tests/vectors/session/wal/snapshot-missing.json` | A4 就地更新：按 §5.1，lazy 加载遇到 `snapshotRef` 缺失时退化为 `[Previous conversation summary]\n\n<summary>` 重建（warn 一次），不是完整历史回放；A3 旧断言完整 m1/m2/m3 与契约冲突。保留 `lastSeq=4`，把 `fallback_error_kind` 从 `snapshot-missing` 升级为 `ok` 并断言可见 summary 消息，语义更强。 |
| ` session/wal/meta-only ` | 规格推导| ` docs/modules/04-session.md ` §5 R4.5 、§7 | ` sort : fields ` | ` tests/vectors/session/wal/meta-only.json ` | meta entry 按key 合并进` meta ` （新值覆盖旧值），不动` messages ` ，` lastSeq ` 递增|

边界与分段交付说明（非行为偏离）：

- 新WAL 格式按` docs/modules/04-session.md ` §3 定义，* * 明确不兼容* * 旧` ~ / . ai/sessions/** ` ；纯函数层没有文件IO ，也不读旧目录。` R4.1 ` 的写入顺序、` R4.8 ` 的目录隔离与` > 4 MB ` 写入门禁由P3-T1b 的owner actor 实现，本段只在解码层识别` too-large ` 错误类别。
- ` ts ` 由向量输入固定注入（R4.9 ），纯函数不读取系统时钟；` apply ` 只做状态折叠，不产生副作用。
- ` SessionState ` 的「结构相等」用` json.write ` 后的规范化文本比较：TA 的` == ` 对堆对象按身份比较，直接用它会把同一状态的不同构建路径误判为不等。

# # # # P3-T1b session owner actor 与目录隔离（2 个向量）

| 向量ID | 来源类型| 来源路径| 归一化规则| 向量文件| 备注|
| - - - | - - - | - - - | - - - | - - - | - - - |
| ` session/wal/isolation ` | A2 更新（用户验收场景+规格推导）| `docs/design/session-and-resume.md` §1 S3、§2；`docs/archive/tinyactor-rewrite-design.md` §4 D5；用户验收场景「旧 `~/.ai6/sessions` 不迁移、新 base 与旧版共用 `~/.ai`」| `drop:dynamic-paths` | `tests/vectors/session/wal/isolation.json` | A2 就地更新：fake FS 预置 `~/.ai6/sessions/legacy/messages.jsonl`，断言旧 ai6 目录零访问、写入全在 `~/.ai/sessions/`；`new_writes=2` 包含 WAL 与新增 `meta.json` |
| ` session/wal/append-order ` （输入/ 期望校正）| 规格推导| ` docs/modules/04-session.md ` §3 文件格式、§4 单owner actor 、§5 R4.1/R4.9 、§7 ；` docs/archive/tinyactor-rewrite-design.md ` §5 P0 Feature 6 (1) | `[] ` （ts 固定，文件字节逐字比较）| ` tests/vectors/session/wal/append-order.json ` | 原向量用语义名` message ` 且无可编码的payload/ts ，无法驱动契约里的WAL 写入；按§3 校正为` etype : "msg" ` + 新格式payload + 注入固定` now() ` ，并补` file_text ` 逐字节期望。断言仍是3 行、seq=1, 2, 3 、` Appended ` 同序，未放宽|

分段说明（非行为偏离）：

- fake FS （` tests/fake_session.ta ` ）实现session 自有的注入接口` Fs(read, write, mkdir_p) ` ，内部recorder 只记录` op : path ` 与文件内容；写失败路径可按向量/ 内联断言注入一次性` -1 ` 。owner actor 是唯一调用注入接口的地方，调用方只收发消息，不持有计数、` SessionState ` 或句柄。
- 单owner actor （` modules/session/actor.ta ` ）在` new() ` 时spawn 一个递归` owner ` 并同步等待初始化完成；它独占` lastSeq ` 、内存` SessionState ` 与WAL 文本（相当于唯一持有的append 句柄）。每条append 先由注入` write ` 写整段JSONL 文本，返回成功后才回` Appended(seq, entry) ` ；写失败回` Error("write") ` ，seq 、内存状态和文件都不变。
- 快照：只有 compact 一种——先写「压缩后可见消息」快照再写 compact 行，快照失败回 `Error("snapshot-write")` 且日志一字不改。实际文件 IO 由注入函数完成，模块内没有文件句柄、真实时钟、进程或网络调用。**I-2 更正（本轮）**：原「每 N 条 entry 周期写全量快照」路径已删除——它落在 `compactions/compaction_<新 entryId>.jsonl` 这个 compaction 命名空间里、内容却是压缩前全量、又不写 WAL entry（无 `snapshotRef` 引用），实测在 342 行旧会话的长任务 run 里产出 745 KB 孤儿文件。原版 Go 无此周期快照，读侧也只有 compaction 快照 + `summary` 回退，故直接删路径；`Deps.snapshotInterval` 字段与 `check_snapshot_interval` / `check_default_interval` 两个内联断言、4 个向量的 `snapshotInterval` 键一并移除。
- A2 更新：新根目录由注入的 `HOME` 与 git 根派生为 `$HOME/.ai/sessions/--<sanitized-git-root>--/<id>/`；与旧版共用 `~/.ai/sessions`，只读兼容历史会话，不读不写旧 ai6 的 `~/.ai6/sessions/**`，也不迁移旧格式（此前 P3-T1a 的「明确不兼容」说明继续有效）。> 4 MB 的编码行在写入前拒绝并返回 `Error("too-large")`。

- ~~快照间隔语义细化（R4.6 ）~~：随 I-2 删除周期快照路径一并废弃（`Deps.snapshotInterval` 字段已不存在）。
# # # # P3-T2a context token 估算与压缩决策纯函数（6 个向量）

| 向量ID | 来源类型| 来源路径| 归一化规则| 向量文件| 备注|
| - - - | - - - | - - - | - - - | - - - | - - - |
| ` context/tokens/tools-and-image ` | 原源码| ` / Users/genius/project/ai/pkg/context/token_estimation.go : 10 -20 ` ` EstimateTokens ` 、` : 23 -56 ` ` EstimateToolsTokens ` 、` : 59 -103 ` ` EstimateMessageTokens ` 、` : 106 -141 ` ` estimateMessageChars ` ；` docs/modules/05-context.md ` §5 R5.1 、§7 | ` sort : fields ` （只固定JSON 字段展示顺序；字符数按紧凑序列化逐字计算）| ` tests/vectors/context/tokens/tools-and-image.json ` | 输入system=13 chars 、两个工具schema 、text/thinking/tool_call/image 与一条invisible 消息。期望逐项写清：tools_json 字面串335 chars →83 tokens →回乘332 chars ；消息4836 chars （image=4800 ，invisible=0 ）→` (13 + 332 + 4836) / 4 = 1295 ` 。断言tools_json 字面串，确保字段顺序与压缩方式可见。|
| ` context/decide/below-soft ` | 原源码| ` / Users/genius/project/ai/pkg/compact/compact.go : 649 -680 ` ` shouldCompactLLMDecide ` （tokens < SoftThreshold 返回false ）、` : 70 -98 ` ` DefaultLLMDecideConfig ` ；` docs/modules/05-context.md ` §5 R5.2/R5.3 、§7 | ` sort : fields ` | ` tests/vectors/context/decide/below-soft.json ` | 1 M 窗口阈值80 k/200k/100k/120k 、interval 15 / 10 / 7 ；tokens=79999 即使计数100 仍为None ；同时断言100 次调用结果一致。|
| ` context/decide/soft-boundary ` | 原源码| ` / Users/genius/project/ai/pkg/compact/compact.go : 649 -715 ` ` shouldCompactLLMDecide ` ；` docs/modules/05-context.md ` §5 R5.3 、§7 | ` sort : fields ` | ` tests/vectors/context/decide/soft-boundary.json ` | tokens==soft 按` >= ` 进入low tier ；callsSince=0/14 →None ，= 15 →Ask ；向量输入的工具调用数已归一为「距上次检查的差值」。|
| ` context/decide/hard-force ` | 原源码 + 规格推导 | ` / Users/genius/project/ai/pkg/compact/compact.go : 649 -668 ` ` shouldCompactLLMDecide ` （HardLimit 分支在tier/interval 与askFunc 之前）；` /Users/genius/project/ai/pkg/compact/canary.go:25-42,45-64`、`pkg/compact/compact.go:930-949`（canary_failed→confirmed=true 强制压缩）；` docs/modules/05-context.md ` §5 R5.2/R5.3 、§7 ；契约 `docs/design/context-management.md` I4；`.pge/w6-decisions.md` W6-D1 | ` sort : fields ` | ` tests/vectors/context/decide/hard-force.json ` | 199999 / 0 →None ，200000 / 0 与240000 / 0 →Force ；等于hard 按` >= ` 处理，Force 不询问LLM 。W6-F1 补入 I4 canary_failed → `canary_forced` → Force（先于软/硬阈值），canary 失败只强制一次、不重试 ask、不二次压缩；来源取更具体的 I4，不采用 `docs/archive/tinyactor-rewrite-design.md` 旧 D10「不通过就不压缩」。 |
| ` context/decide/tiers ` | 原源码| ` / Users/genius/project/ai/pkg/compact/compact.go : 717 -740 ` ` llmDecideInterval ` 、` : 70 -98 ` ` DefaultLLMDecideConfig ` ；` docs/modules/05-context.md ` §5 R5.3 、§7 | ` sort : fields ` | ` tests/vectors/context/decide/tiers.json ` | 99999 / 12 →low(15) None ；110000 / 9 →medium(10) None 、110000 / 12 →Ask ；130000 / 6 →high(7) None 、130000 / 12 →Ask 。|
| ` context/thresholds/small-window ` | 原源码| ` / Users/genius/project/ai/pkg/compact/compact.go : 70 -98 ` ` DefaultLLMDecideConfig ` （0 < window < 800000 走百分比分支）；` docs/modules/05-context.md ` §5 R5.2 、§7 | ` sort : fields ` | ` tests/vectors/context/thresholds/small-window.json ` | window=32000 →soft=8000/hard=24000/medium=11200/high=16000 ；tokens=24000 →Force ，8000 / 0 →None 。|

分段说明（纯函数拆分，非行为偏离）：

- 本阶段只实现R5.1 –R5.3 的确定性纯函数与默认阈值；R5.4 –R5.15 （yes/no 询问、压缩执行、idle timer 、事件与WAL ）留给P3-T2b/T2c 。` decide ` 只返回` None/Ask/Force ` 决策值，不发LLM 请求、不写事件、不读时钟。
- ` context/tokens/deterministic ` 沿用P1 原条目，未修改向量文件或ORIGIN 条目；本阶段测试同时加载它并重复100 次，验证与原版` floor((len(system) + Σlen(message)) / 4) ` 一致。
- 工具schema 的等价近似：原版用Go ` json.Marshal([] toolDef) ` ，struct 字段顺序固定为` type, function ` 与` name, description, parameters(omitempty) ` ，参数map 的键由Go 按字典序写出；ai6 按同一字段顺序拼接，参数对象用TA ` json.write ` （对象键升序，与Go 的map 排序一致，ASCII 场景逐字相同）。与原版不同的是Go 会把` < ` 、` > ` 、` & ` 转成` \ u003c ` 等HTML 转义，TA 只转义` "`、`\` 与控制字符；本向量刻意只含ASCII 字母/空格，规避该差异；含这些字符的工具描述属于后续需要显式对齐的情况，当前未声称等价。
- 字符数按`str.length`（字节数）计算，与原版Go `len(string)` 一致；本阶段向量字符串均为ASCII。图片按固定4800 chars；不可见消息计0；`charCount==0` 时回退到`ExtractText()` 的text 块长度（原版四种内建block 下该分支结果同为0，故不单列向量）。
- 默认`keepRecent=5` 与三档interval 15/10/7 来自`DefaultLLMDecideConfig` 与`docs/modules/05-context.md` §3；本阶段只在阈值向量中断言，不做压缩选取。#### P3-T2b context ask / compact 核心/ 事件/ 可见性（7 个向量）

| 向量ID | 来源类型| 来源路径| 归一化规则| 向量文件| 备注|
|---|---|---|---|---|---|
| `context/ask/no` | 原源码+ 规格推导| `/Users/genius/project/ai/pkg/compact/compact.go:649-741` `shouldCompactLLMDecide`（`currentCount-lastAskCount < interval` 禁止重问；yes/no/error 均记录`lastAskCount=currentCount`）、`:927-951` 首行解析；`docs/modules/05-context.md` §5 R5.4、§6、§7 | `sort:fields`, `script:llm=no-network`, `render:llm-message=role|text`；计数用注入的`toolCalls` 与`lastAskCounts` 观察，不读内部字段| `tests/vectors/context/ask/no.json` | 15→Ask(no)、18→None（差3）、30→Ask(no)（差15）；三次事件只有两个`CompactionAsk`，无Start/End 与session entry；ask prompt 逐字断言含tokens/budget。|
| `context/ask/yes` | 原源码| `/Users/genius/project/ai/pkg/compact/compact.go:649-741` ask-yes 分支、`:815-950` `askLLM` 固定prompt 与`confirm` 首行解析、`:426-530` `Compact`；`/Users/genius/project/ai/pkg/session/entries.go:28-31,91-103` summary user 消息；`docs/modules/05-context.md` §5 R5.4/R5.6/R5.8、§7 | 同上；事件按发生顺序渲染为名称，entry 渲染为`Compact|summary|snapshotRef|tokensBefore|tokensAfter` | `tests/vectors/context/ask/yes.json` | ask 1 次、summary 1 次；事件恰为Ask/Start/End；一条Compact entry；下一次请求含SUMMARY-YES 且无任一OLD-xx。|
| `context/ask/failed` | 原源码+ 规格推导| `/Users/genius/project/ai/pkg/compact/compact.go:685-710` ask error →`ask_fallback` 直接压缩、`:815-950` 无完成事件/空响应视为错误；`docs/modules/05-context.md` §5 R5.4/R5.8、§6、§7 | 同上；注入错误通过`{"

err ": ...}` 脚本，错误文本作为`errorLeakFree` 反例断言| `tests/vectors/context/ask/failed.json` | ask 错误仍压缩，事件/session 与yes 同形；错误文本既不进summary 请求也不进summary。|
| `context/compact/history-not-recalled` | 原源码 + 设计契约 + 规格推导 | `/Users/genius/project/ai/pkg/compact/compact.go:434-500` `Compact` 仅对旧前缀做摘要并重建`summary+recent`；`/Users/genius/project/ai/pkg/context/constants.go:3-4` `RecentMessagesKeep=5`；`/Users/genius/project/ai/pkg/session/entries.go:28-31,91-103` `CompactionSummaryPrefix/Suffix` 与`summaryMessage(role=user)`；`docs/modules/05-context.md` §5 R5.5/R5.6/R5.8、§7；契约 `docs/design/context-management.md` I7；`.pge/w6-decisions.md` W6-D8 | 同上；summary 消息逐字断言`user|<prefix>+summary+<suffix>` | `tests/vectors/context/compact/history-not-recalled.json` | 前15 条OLD-xx 只出现在summary 请求，后5 条RECENT-xx 全保留；下一次请求OLD-xx 零出现。W6-D8 澄清两义：本向量只证明**压缩后 LLM 请求体不含旧消息**；I7 另要求旧消息归档到 `compactions/archived_NNNNN.jsonl`，agent 可由 ai6 `ai history` CLI 召回（命令面 W8）。原版 CLI 不读归档页，不把两者混写成「history 不可召回」。 |
| `context/compact/failure` | 原源码 + 设计契约 + 规格推导 | `/Users/genius/project/ai/pkg/compact/compact_summary.go:96-135` 摘要失败返回错误、`compact.go:467-472` 失败不改消息；`/Users/genius/project/ai/pkg/agent/loop_state.go:115-147` 失败事件语义；`docs/modules/05-context.md` §5 R5.9、§6、§7；契约 `docs/design/context-management.md` I5/A9；`.pge/w6-decisions.md` W6-D2、`.pge/eval-W6-F1.md` | 同上；错误kind 固定渲染为`Error:compact-llm-failed` | `tests/vectors/context/compact/failure.json` | 摘要失败 3 次 retryable 调用后退避事件 `Error:summary-retry:1:2000:retryable:model-down`/`:2:4000:retryable:model-down`、末次 `Error:compact-llm-failed:retryable:model-down`（A2 kind 透传，run a1796906 修复：事件文本追加底层错误 kind，`CompactResult.kind` 语义不变）；无 `CompactionEnd`、无 compact entry、错误文本不泄漏。W6-D2 修正旧文「保留最近5条」：`finalExcludes=[]`、`finalIncludes`/`builtIncludes` 为全部 20 条 OLD-*+RECENT-*，下一次请求仍是压缩前全文，turn 继续。**非等价项**：原版 `loop_state.go:115-147` 失败发 End(error)，ai6 阶段实现只发 Error、不发 `CompactionEnd`；不改称为逐字等价。 |
| `context/visibility` | 原源码| `/Users/genius/project/ai/pkg/context/message.go:215-229` `IsAgentVisible`（`AgentVisible=false` 不发给模型）；`/Users/genius/project/ai/pkg/session/entries.go:91-103` 会话消息日志保留原始消息；`docs/modules/05-context.md` §2/§5 R5.10、§7 | 同上；session 日志与LLM 视图分别记录，逐项比较包含/排除| `tests/vectors/context/visibility.json` | HIDDEN-MARKER 在session 日志出现，既不在`build_llm_messages` 结果也不在下一次请求；可见消息不受影响。|
| `context/summary-twice` | 规格推导| `docs/modules/05-context.md` §5 R5.9、§6「summary 本身超过window →二次摘要（最多2 次）」、§7；对照`/Users/genius/project/ai/pkg/compact/compact_summary.go:70-135`（原版重试只针对可重试错误）| 同上；`spec:docs/modules/05-context.md §6` 标明「大小触发二次」而非错误重试；第三次脚本项用于检测多余调用| `tests/vectors/context/summary-twice.json` | 第一次长summary 注入后tokens>=window →第二次短summary 成功；调用恰好2 次、无第三次；事件仍只有一轮Start/End。|

分段说明（本阶段拆分与等价边界，非行为偏离）：

- P3-T2b 只实现R5.4/R5.5/R5.6/R5.8/R5.9/R5.10 与§6 的二次摘要；R5.7（配对修复/大结果截断）与R5.11–R5.15（idle compaction）按任务拆分留给P3-T2c。这是交付切片，不是与原版行为不等价的声称；未实现规则不标记为通过。
- ask 请求逐字沿用`/Users/genius/project/ai/pkg/prompt/compact_check.md` 的`<agent:compact-check>` 模板（`budgetPct = tokens*100/hardLimit` + `tokens / hardLimit tokens`）。首行解析对原版`strings.Contains(line, "

confirm ")` 做保守归一化：`confirm`/`yes` 视为yes，`reject`/`no`/其他字符串/空响应视为no；错误或空响应在原版是error →fallback 压缩，本阶段用注入`result.Err` 表达。非yes/no 文本视为no 而不进入prompt（§6）。
- 计数器可观察归一化：`lastAskCounts` 由`compact.check` 的返回值逐次给出，等价原版`c.llmDecideLastAskCount = currentCount`（yes/no/error 都更新）；下一次Ask 判定用`toolCalls - lastAskCount >= interval`，hard limit 的Force 分支不更新（与原版先返回一致）。
- summary 前后缀逐字来源：`/Users/genius/project/ai/pkg/session/entries.go:28-31` 的`CompactionSummaryPrefix = "

The conversation history before this point was compacted into the following summary : \ n \ n<summary> \ n "` 与`Suffix = " \ n</summary> "`，`:91-103` 的`summaryMessage` 角色为`user`；ai6 常量与断言均逐字复制，不做改写。
- 选取策略归一化：原版`splitMessagesByTokenBudget` 先按token 预算切分并在>50 条时强制切分；本阶段按`keepRecent`（默认5，由BudgetCfg 注入）做确定性的计数切分，更早消息整体交给summary LLM。R5.7 的切分点配对修复/大结果截断明确留给P3-T2c；7 个向量不覆盖这些情形。
- `snapshotRef` 是确定性引用字符串`snapshot-<tokensBefore>.json`，由context 产出后交给注入的`session_append`；context 不写文件。原版由session owner 生成相对路径并写快照（`/Users/genius/project/ai/pkg/session/session.go:220-244`），ai6 的文件写入仍归session 模块。
- 失败语义：摘要调用返回错误（含重试脚本第一项就失败）立即发`Error("

compact-llm-failed ")`、保留最近`keepRecent` 条、不写entry，也不重试；二次摘要只由「第一次摘要注入后tokens 仍>= hardLimit」触发，最多两次，第二次仍过大按同样失败处理。这与原版`compact_summary.go` 对可重试错误的时间退避重试是不同触发条件，不能混为一谈。
- 所有LLM 请求、事件、session entry 都经注入接口记录；fake 只维护内存recorder 与确定性脚本，不碰真实磁盘、网络、时钟或sleep。`tokens` 在check 向量中由调用方注入，与消息字节估算解耦（真实agent 调用点会传入`estimate_tokens`）；tokensBefore/After 的期望值按R5.1 公式与summary 前后缀字节数独立算出。
- 同批修正（事件时序）：失败路径在摘要调用前已经发出`CompactionStart`，因此`context/compact/failure` 的事件序列是`CompactionStart, Error:compact-llm-failed`；R5.9 只要求有Error、无`CompactionEnd`、无compact entry。上文该行「只发Error」按本条修正，时序与原版`/Users/genius/project/ai/pkg/agent/loop_state.go:115-147` 先发Start 再处理失败一致。


#### P3-T2c context pairing / 大工具结果截断（2 个向量）

| 向量ID | 来源类型| 来源路径| 归一化规则| 向量文件| 备注|
|---|---|---|---|---|---|
| `context/compact/pairing` | 原源码+ 规格推导| `/Users/genius/project/ai/pkg/compact/compact.go:475-505` Compact 在摘要之后调用配对修复与结果压缩；`/Users/genius/project/ai/pkg/compact/compact_tools.go:99-210` `ensureToolCallPairingWithGrace`（旧call id 集合→result 归档为`visible=false`、assistant 中旧call 过滤为空壳时整条隐藏、grace 保护最近1 条result）；`/Users/genius/project/ai/pkg/compact/compact_tool_pairing_test.go:1-210` call/result 跨切分边界场景；`docs/modules/05-context.md` §5 R5.7、§7 | `sort:fields`, `script:llm=no-network`, `render:llm-message=role|text`, `tool-result-role=toolResult:<id>`, `tool-call-role=assistant:<id>`；用`V|role` / `H|role` 记录压缩后每条消息的可见性，不读模块内部列表| `tests/vectors/context/compact/pairing.json` | 12 条消息、keepRecent=5 →切分点正好在`assistant:call_p` 与`toolResult:call_p` 之间；归一化取原版「结果归档/隐藏+ 过滤旧call」分支（grace 由后面的`call_q` 结果占用）：`call_p` 只进摘要请求、结果不可见、recent 中重复`call_p` 被过滤（保留文本），`call_q` 的call/result 仍同时可见；事件/entry/session 日志仍按T2b 语义。|
| `context/compact/large-tool-result` | 原源码+ 规格推导| `/Users/genius/project/ai/pkg/session/history.go:501-508` `truncateHistoryContent` / `truncateRunes`（`…[truncated, %d chars total]`）；`/Users/genius/project/ai/pkg/agent/tool_output_test.go:15-35,38-70`（超上限截断、图片block 保留）；`/Users/genius/project/ai/pkg/compact/compact.go:475-499` 摘要输入构造；`docs/modules/05-context.md` §5 R5.7、§7 | 同上，另加`truncation:chars=bytes(ascii-only vector)`、`limit:toolResultChars=64(injected)`；100000 chars 由向量逐字给出，不作运行时生成| `tests/vectors/context/compact/large-tool-result.json` | 单条tool result 文本100000 chars，注入上限N=64：摘要输入逐字断言前64 chars + `…[truncated, 100000 chars total]`，同一条消息的image block 保留为`[image]`；长尾标记不进摘要请求、不进下一次请求；summary 仍是`user|<prefix>+summary+<suffix>`。|

分段说明（本阶段拆分与等价边界，非行为偏离）：

- **R5.7 拆分到P3-T2c 不是行为偏离**：P3-T2a/T2b 的交付切片明确把配对修复与大结果截断留给本阶段；本阶段补齐后，docs 中R5.7 的两个向量才第一次运行。R5.11–R5.15（idle compaction）按任务书继续留给P3-T2d，仍未标记为通过。
- **pairing 归一化**：原版`ensureToolCallPairingWithGrace` 对「旧call 的结果落在新前缀」采取「结果`WithVisibility(false)` 归档+ assistant 中旧call 过滤（空壳整条隐藏）」，而不是把结果塞回摘要；本实现等价采用这条分支，保证下一次请求中call 与result 同时不可见。ai6 的`Message` 只保留`role/content/visible`，因此向量用`assistant:<id>` / `toolResult:<id>` 的role 前缀表达原版`ToolCallContent.ID` 与`AgentMessage.ToolCallID`；这是**向量与模块边界的编码约定**，不是原版消息格式，也不是行为差异。grace 固定为1（原版`GracePeriod <= 0` 的钳制值），向量用另一条更近的`call_q` 结果占用grace，避免与原版的保护分支混淆。
- **截断来源与注入**：说明格式`…[truncated, %d chars total]` 逐字取自`pkg/session/history.go:501-508`（`utf8.RuneCountInString` 计数），N 来自`ContextDeps.toolResultChars` 注入；向量固定N=64，原版默认工具输出限制10000（`tool_output_test.go`）仅作为未指定时的回退值。向量文本为纯ASCII，TA `str.length`（字节）与原版rune 计数一致；非ASCII 逐rune 等价尚未声称。
- **图片不截断**：截断只映射`Text` block，`Image` block 原样保留；这与`TestTruncateToolContentPreservesImageBlocks` 的断言一致。摘要请求仍按T2b 的`SUMMARY_PREFIX/SUFFIX` 与`user` 角色注入；compaction entry/事件不因截断改变形状。
- `tokensBefore/After` 期望值按R5.1 公式独立计算：pairing 向量before=23（system 3 + old 42 + recent 48）、after=39（summary 消息119 + 配对后可见recent 35 + system 3）；large 向量before=26221（100000 文本+ 4800 图片+ 81 其他字符+ system 3）、after=42（summary 消息120 + recent 45 + system 3）。所有LLM 请求、事件、session entry 仍只经fake 注入，无真实磁盘/网络/时钟/sleep。


#### P3-T2d context idle compaction（5 个向量）

| 向量ID | 来源类型| 来源路径| 归一化规则| 向量文件| 备注|
|---|---|---|---|---|---|
| `context/idle/warm-cache` | 原源码+ 设计推导| `/Users/genius/project/ai/pkg/app/idle_compact.go:28-125`（schedule/cancel/run：epoch、busy、auto、soft 阈值、source=idle）、`pkg/compact/idle.go:9-45`（TTL−5s）、`pkg/compact/compact.go:313-320`（IdleCompactThreshold=SoftThreshold）、`pkg/app/idle_compact_test.go:44-74,77-103,135-151`；`docs/modules/05-context.md` §5 R5.11/R5.12、§7 | `sort:fields`, `script:llm=no-network`, `render:llm-message=role|text`, `fake-clock=timer+epoch injected`；tokens 在向量中注入，代表`AgentContext.EstimateTokens()` | `tests/vectors/context/idle/warm-cache.json` | 三阶段同一TurnEnd 调度：tokens<soft 与streaming 只记录skip，warm 阶段恰好一轮`CompactionStart/End(source=idle)`、一条WAL compact entry；下一次请求含summary+recent、无OLD-xx。事件文本额外带`|idle` 与`ok/err` 字段，是本阶段的可观察编码。|
| `context/idle/prompt-cancels` | 原源码+ 设计推导| `/Users/genius/project/ai/pkg/app/idle_compact.go:53-66`（cancel epoch+1）、`:69-79`（waitForIdleCompaction）、`:100-108`（stale epoch 丢弃）、`pkg/app/idle_compact_test.go:153-199,202-233`；`docs/modules/05-context.md` §5 R5.13、§7 | 同上；in-flight 压缩用`begin/finish` 两个注入阶段模拟「已持有idleCompactMu」，不启动真实goroutine | `tests/vectors/context/idle/prompt-cancels.json` | 新prompt →epoch 1→2、timer.cancel、prompt 立即入队；stale 回调`note:idle.stale@1` 后无entry；压缩运行中prompt 进入queued，finish 后入队。|
| `context/idle/opt-out` | 原源码+ 设计推导| `/Users/genius/project/ai/pkg/app/rpc_config_handlers.go:169-175`（set auto_compaction）、`pkg/app/idle_compact.go:110-115`（auto=false skip）、`pkg/app/idle_compact_test.go:135-151`；`docs/modules/05-context.md` §5 R5.14、§7 | 同上| `tests/vectors/context/idle/opt-out.json` | auto=false 令epoch+1 并取消timer；重新true 不arm，只有下一次TurnEnd 才安排（向量中epoch 从1→2→3 连续可见）。|
| `context/idle/provider-ttl` | 原源码| `/Users/genius/project/ai/pkg/compact/idle.go:15-45`（promptCacheTTL/IdleCompactDelay：anthropic/openai/zai=5min−5s，其余禁用）、`pkg/app/idle_compact.go:31-46`（delay<=0 不arm）、`pkg/app/idle_compact_test.go:236-270`；`docs/modules/05-context.md` §5 R5.11、§7 | 同上；provider 取当前模型对象的`provider` 字段并做`lower(trim(...))`，`api` 字段是干扰项| `tests/vectors/context/idle/provider-ttl.json` | anthropic/api=deepseek、OPENAI、zai →295000 且arm；deepseek/api=anthropic、gateway、custom-proxy →0、只cancel、无entry。|
| `context/idle/failure` | 原源码+ 设计推导| `/Users/genius/project/ai/pkg/app/idle_compact.go:118-124`（失败不重试）、`pkg/agent/loop_state.go:115-147`（End 带error）、`pkg/app/idle_compact_test.go:44-74`；`docs/modules/05-context.md` §5 R5.15、§7 | 同上| `tests/vectors/context/idle/failure.json` | 摘要脚本始终`err=model-down`：调用一次、无entry、无重试/无二次arm，`CompactionEnd|idle|err:compact-llm-failed:model-down|`（A2 kind 透传，run a1796906 修复），下一次请求仍含全部原消息。|

分段说明（注入、拆分与非行为偏离）：

- **timer / clock / epoch 由fake 注入**：原版用`time.AfterFunc`、`idleMu`、`idleCompactMu` 与真实时钟；ai6 的`idle.ta` 只暴露`IdleDeps(arm,cancel,note,prompt,run)`，`tests/fake_context.ta` 的`FakeIdle` 在内存中记录now/due/epoch 与事件序列。向量中的`advance:N` 只推进fake clock，`fire_due` 把到期epoch 交给状态机；没有真实sleep、磁盘或网络。`trace` 字符串是fake 对注入回调的逐字记录，不是生产日志。
- **状态机放在context 而不是agent**：docs §4 描述idle timer/epoch 原属于agent actor 外层；P4 才会实现agent 双层loop。本阶段按任务边界在context 内实现可注入的纯状态机（`turn_end`/`prompt`/`set_config`/`fire`/`begin`/`finish`），等P4 接入时由agent 持有`IdleState` 并注入真实timer；这是交付位置差异，不是行为偏离。`begin/finish` 为模拟原版`waitForIdleCompaction` 的锁等待，不改变`prompt` 排队/epoch 语义。
- **source=idle 字段来源**：原版`idleCompactionRun(app, "

idle ")` →`compactNow(trigger, true)` →`CompactionInfo.Trigger=" idle "`、`Auto=true`；ai6 在idle 专用事件变体上编码为`CompactionStart|idle` / `CompactionEnd|idle|ok|summary`（失败为`err:<kind>`）。这是字段编码约定，事件名与trigger 值逐字来自原版。
- **provider TTL 映射来源**：`pkg/compact/idle.go` 的`promptCacheTTL` 只认`anthropic/openai/zai`（5 分钟），`IdleCompactDelay` 减`idleCompactMargin=5s` 得295000ms；provider 来自`llm.Model.Provider`，而非`API` 字符串。向量刻意把`api` 设成相反的provider，确保实现不被误导。
- **与T2c 的拆分**：T2c 已完成R5.7；本阶段只新增R5.11–R5.15，未修改T2a/b/c 的16 个向量或`ContextDeps` 既有字段。`ContextEvent` 只追加idle 专用变体，`compact()` 的成功/失败路径与事件文本保持不变。
- **idle 失败不复用R5.9 的失败路径**：T2b 的`compact()` 失败会保留最近5 条并只发`Error`；R5.15 要求idle 失败「内存状态不变+ End 带错误+ 不重试」，因此`idle_compact()` 在失败时返回原始消息列表并发`CompactionEnd` 的错误变体。两条路径面向不同规则，不能互相声称等价。
## P3-T3a —traceevent 纯函数层（5 向量，追加）

前表的`trace/round-trip` 行是P0 阶段建的占位来源记录；本段5 行是P3-T3a 实际执行的golden 证据，该文件`normalize` 已改为`[]`，覆盖旧行的「sort:fields/drop:ts」归一化约定。

| 向量ID | 来源类型| 来源| 归一化规则| 对应向量文件| 备注|
|---|---|---|---|---|---|
| `trace/round-trip` | 原源码+ 规格推导| `/Users/genius/project/ai/pkg/traceevent/types.go:38-64`（`Phase` B/E/X/I/C、`TraceEvent` 字段）；`docs/modules/08-trace.md` §3/§5 R8.1、§7 | `[]`（固定注入ts，逐字节比较，不排序字段）| `tests/vectors/trace/round-trip.json` | 5 事件固定now，期望5 行JSONL 的精确字节；外层字段顺序ts,name,phase,traceId,spanId,parentSpanId,category,fields，`fields` 由`json.write` 升序键序规范化。|
| `trace/perfetto-shape` | 原源码+ 规格推导| `/Users/genius/project/ai/pkg/traceevent/perfetto.go:36-47`（`displayTimeUnit`/`traceEvents`）、`:66-84`（`name,ph,ts,pid,tid,args`）；`docs/modules/08-trace.md` §3 R8.6、§7 | `replace:ts=quote`（TA VM Int 仅48 位，`json.parse` 前把微秒整数token 加引号；原始输出字节另做整串断言）| `tests/vectors/trace/perfetto-shape.json` | 2 事件；期望`{"

traceEvents ":[...]," displayTimeUnit ":" ms "}`，每个事件字段顺序name,ph,ts,pid,tid,args，pid/tid 固定1，ts 为注入ISO 时间的Unix 微秒整数文本。|
| `trace/counter` | 原源码+ 规格推导| `/Users/genius/project/ai/pkg/traceevent/types.go:29-34`（PhaseCounter）；`/Users/genius/project/ai/pkg/llm/types.go:GetEventType()`（TextDelta/ThinkingDelta）；`docs/modules/08-trace.md` §5 R8.4、§7 | `replace:ts=quote`（同上）| `tests/vectors/trace/counter.json` | 3 个增量片段经`text_delta`/`thinking_delta` 生成`C` 事件；断言name、ph、`args.chars` = 片段长度（3/2/4）与jsonl phases。向量全为ASCII，`str.length` 的字节长度与字符长度一致。|
| `trace/oversize-field` | 规格推导| `docs/modules/08-trace.md` §6（字段字符串截断到10000 + `truncated:true`；不可序列化值转字符串）；任务约束把触发边界明确为单字段字符串>10000 | `[]`（以字段长度/marker/整行sha256 断言，不保存20000 字符golden）| `tests/vectors/trace/oversize-field.json` | 输入20000 字符`blob` + 含`"
| `trace/field-verbatim` | 原源码+ 用户验收| `/Users/genius/project/ai/pkg/llm/client.go:157-163`（jsonBody 逐字全存，无截断）；`docs/modules/08-trace.md` §6（事件 <60 KiB 不截断）；用户验收：run a1796829333808 的 22KB `llm_request_json` 不得截断 | `[]`（以字段长度/marker/整行sha256 断言）| `tests/vectors/trace/field-verbatim.json` | 22000 字符`blob` 的单事件（约 22KB < 60 KiB）：jsonl 与 perfetto 的字段逐字保留、无 `truncated` 标记、仍为 1 条。|
| `trace/near-limit-field` | 规格推导 | tinyactor `src/trace.c` `set_sink` 的 ~64 KiB payload 上限 + `docs/modules/08-trace.md` §6；70KB 字段必须在 `types.ta` 以 60 KiB 阈值剪到 10000 + `truncated:true`，防止 sink 整条丢弃 | `[]`（字段长度 + truncated 标记） | `tests/vectors/trace/near-limit-field.json` | review #501 回归：1 MiB 阈值在 64 KiB sink 下不可达。 |

` / ` < & > ` 的raw 字段；断言截断为恰好10000 、marker 出现在jsonl 与perfetto 的` fields/args ` 、事件仍为1 条、原始raw 字符串被转义后仍可解析。|
| ` trace/deterministic ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/traceevent/perfetto.go : 36 -47 ` （JSON 编码结构）；` docs/modules/08-trace.md ` §3 （纯函数）、§6 （乱序按接收顺序，不排序）；任务约束「100 次哈希相同」| ` replace : ts=quote ` （同上）| ` tests/vectors/trace/deterministic.json ` | 同一列表调用` to_perfetto ` 100 次，逐次sha256 与golden 哈希相同；输入ts 故意倒序，断言输出顺序保持接收顺序（顺序即因果）。|

分段说明（拆分、来源与归一化）：

- * * T3a/b 拆分不是行为偏离* * ：T3a 只交付` TraceEvent ` 纯函数层与5 个向量（R8.1 、R8.4 、R8.6 、§6 oversize/ 确定性）。actor 、` span_begin/end ` 、` flush ` 顺序、写失败WARN 、metrics 降级及对应5 个向量（` span-parent ` 、` phase-x ` 、` flush-order ` 、` write-fail ` 、` metrics-degraded ` ）留T3b ；docs §7 的10 向量done 判据不变，未把未实现的规则标成PASS 。
- * * 字段顺序来源* * ：原版Go ` TraceEvent ` 的结构字段顺序是` Timestamp, Name, Phase, TraceID, SpanID, Fields, Category ` ；ai6 按docs R8.1 与任务约束固定为` ts, name, phase, traceId, spanId, parentSpanId, category, fields ` （新增parentSpanId ）。这是ai6 的新JSONL 字节契约，不声称与原版Go 的序列化逐字节等价。
- * * ts 微秒来源* * ：原版` perfetto.go : 72 ` 用` event.Timestamp.UnixMicro() ` ；ai6 由调用方注入ISO8601 字符串，` ts_micros ` 纯函数按民用日算法换算Unix 秒再转微秒整数，无真实时钟。TA VM 的Int 上限约1.4 e14 ，2026 年微秒值（约1.8 e15 ）放不下，因此按1 e9 分高低两位拼成十进制整数文本；输出仍是未加引号的合法JSON 数字，只有测试解析前把它临时加引号（归一化` replace : ts=quote ` ），整串字节另由` vec_str ` 校验。
- * * oversize 边界来源* * ：docs §6 原文是「单条事件> 1 MB →截断fields 中字符串值到10000 字符并加` truncated : true ` 」；本任务把可测触发条件收紧为「单个字段字符串> 10000 」，严格大于才截断（10000 原样保留）。marker 写在` fields ` （perfetto 中为` args ` ）内，超长字段与其他字段一起保留，不丢事件；非JSON 值在` field_value ` 构造边界转字符串（raw 值用` str.from_int ` / JStr 路径），同样不丢事件。
- * * 确定性与隔离* * ：` to_perfetto ` 不排序、不读时钟/ 文件/ 网络、不打印；模块只import ` ai6 : modules/trace/types ` 与TA 标准库。测试无sleep 、无真实磁盘写入（向量通过` json.try_load ` 只读加载），哈希用` sha256.digest ` 。
T3b 分段（actor / flush / 写失败/ metrics 降级，5 个新向量）：

| 向量ID | 来源类型| 来源| 归一化规则| 对应向量文件| 备注|
| - - - | - - - | - - - | - - - | - - - | - - - |
| ` trace/span-parent ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/traceevent/types.go : 65 -133 ` （` StartSpan ` / ` StartChild ` / ` End ` 的spanID 、parentID 、` ended ` 幂等）；` docs/modules/08-trace.md ` §3 / §5 R8.2 、§7 | `[] ` （JSONL 的ts 是ISO 字符串，可逐字节比较）| ` tests/vectors/trace/span-parent.json ` | turn B →tool X →compaction B/E →turn E ；spanId 由注入` new_id() ` 产生（先生成traceId ，再生成两个spanId ），parentSpanId 只引用已存在的span ，不存在则为空根；E 复用B 的name/category/parent ，重复end 被忽略。|
| ` trace/phase-x ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/traceevent/types.go : 29 -34, 65 -133 ` （` PhaseComplete=X ` 、` duration_ms ` ）；` docs/modules/08-trace.md ` §5 R8.3/R8.6 、§7 | ` replace : ts=quote ` （沿用T3a ：解析Perfetto 前给微秒整数token 加引号；整串字节另由` output ` 断言）| ` tests/vectors/trace/phase-x.json ` | 单次工具调用为一条` X ` ，` args.dur_ms ` = 注入值12 ；ts 由deps.now 在接收时注入，traceId 由actor 统一覆盖。|
| ` trace/flush-order ` | 规格推导| ` docs/modules/08-trace.md ` §4 （flush 后立即可读）、§5 R8.5 、§7 | ` replace : ts=quote ` （同上）| ` tests/vectors/trace/flush-order.json ` | fake Fs 的` write : path ` 调用序列断言先` trace.jsonl ` 后` trace.perfetto.json ` ；两次flush （中间追加事件）验证perfetto 整体覆盖写且最终两个文件都可解析。|
| ` trace/write-fail ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/traceevent/buffer.go : 188 -219 ` （Flush 写失败返回error ，buffer 不清空可重试）；` docs/modules/08-trace.md ` §5 R8.7 | ` replace : ts=quote ` （同上）| ` tests/vectors/trace/write-fail.json ` | 注入一次性jsonl 写失败：WARN 文本/ 次数可观察；第二次flush 仍写完整两行，证明emit 不抛且actor 继续接收；perfetto 仍按序尝试写。|
| ` trace/metrics-degraded ` | 原源码+ 用户指示+ 规格推导| ` / Users/genius/project/ai/pkg/traceevent/types.go : 9 -27 ` （CategoryMetrics ）；用户「metrics 划掉」；` docs/modules/08-trace.md ` §5 R8.8 | `[] ` （JSONL ts 为ISO 字符串）| ` tests/vectors/trace/metrics-degraded.json ` | 收到category=metrics 转为log 并WARN ；不实现metrics 类别本身。|

T3b 新增实现推导与归一化说明：

- * * actor 边界* * ：` start(dir, deps) ` 返回` TraceActor(Pid) ` ；` emit ` / ` span_end ` 只投递消息（非阻塞），` span_begin ` （需要返回spanId ）与` flush ` （需要文件可读）用reply 同步。T3b 新增这类同步/ 异步区分属于设计推导，不声称与原版Go 的handler API 等价。
- * * ts/traceId 覆盖* * ：actor 收到消息时调用注入` now() ` 填写ts ，并用start 时首个` new_id() ` 生成traceId 覆盖事件自带值；向量ops 中的ts/traceId 留空。这是「时间戳按接收注入」「同traceId 」的实现推导，T3a 纯函数层行为不变。
- * * WARN 文本* * ：` WARN trace flush failed : < path> ` 与` WARN trace metrics category degraded to log : < name> ` 为docs R8.7/R8.8 的新文本契约（原版只写stderr ，不固定文案）；WARN 通过注入函数输出，模块内无` print(` ，测试用fake 记录器断言。
- * * 目录* * ：trace 不mkdir ，目录由调用方在start 前创建（docs §6 ）；fake Fs 只注入write ，路径由` path.join(dir, .. .) ` 生成。
- * * 无新归一化* * ：T3b 沿用T3a 的` replace : ts=quote ` （只在解析Perfetto 时临时给超48 位整数加引号，原始字节仍整串断言），未新增其他归一化。

P4-T1a 分段（agent 单turn 核心，5 个向量；text-only 行为见上面已有条目）：

| 向量ID | 来源类型| 来源| 归一化规则| 对应向量文件| 备注|
| - - - | - - - | - - - | - - - | - - - | - - - |
| ` agent/tool-loop ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/agent/loop.go : 207 -305 ` 、` / Users/genius/project/ai/pkg/agent/loop_state.go : 205 -290 ` ；` docs/modules/06-agent.md ` §5 R6.2/R6.3/R6.8/R6.12 、§7 ；` docs/archive/tinyactor-rewrite-design.md ` §5 P0 Feature 4 (2) | ` drop : ts `, ` sort : fields ` | ` tests/vectors/agent/tool-loop.json ` | 第2 轮LLM 请求必须含tool message ；TokenUsage 在每次LLM Done 发送是R6.8 的显式展开，向量逐条断言，未用归一化隐藏。|
| ` agent/tool-concurrent ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/agent/executor.go : 20 -57 ` 、` / Users/genius/project/ai/pkg/agent/tool_exec.go : 80 -150 ` ；` docs/modules/06-agent.md ` §5 R6.3 、§7 ；` docs/archive/tinyactor-rewrite-design.md ` §5 P0 Feature 4 (3) | ` drop : ts `, ` sort : fields ` | ` tests/vectors/agent/tool-concurrent.json ` | fake 用两道屏栅：3 次tool_execute 全部到达后才放行，且结果按` release_order=[2, 0, 1] ` 倒序回到agent ；WAL/ 第2 轮请求的tool message 仍按call 顺序。|
| ` agent/malformed-tool-args ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/agent/tool_exec.go : 80 -120 ` （参数解析失败转错误结果）；` docs/modules/06-agent.md ` §5 R6.2 、§6 、§7 ；` docs/archive/tinyactor-rewrite-design.md ` §5 P0 Feature 4 (6) | ` drop : ts `, ` sort : fields ` | ` tests/vectors/agent/malformed-tool-args.json ` | ` { "path" : ` 走` Error("invalid tool args", args) ` + ` ok : false ` tool_result ，不调用tool_execute ，loop 继续到第2 轮文本。|
  | ` agent/unknown-tool ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/agent/tool_exec.go : 120 -152 ` （未注册工具的错误结果）；` docs/modules/06-agent.md ` §5 R6.4 、§7 | ` drop : ts `, ` sort : fields ` | ` tests/vectors/agent/unknown-tool.json ` | ` unknown tool : ` 文案来自ai6 规格（原版为` agentctx.Tool not found ` ），属有意偏离，不是逐字节等价；未调用deps.tool_execute 。|
| `agent/tool-call-fragments` | 真实端点实测/ 原项目实测| opencode hy4-flash-free 真流分片形态（e2e 探针：首片id+name、后续片仅index+arguments，/tmp/probe_toolcall_sse.py）；原版按Index 归并`/Users/genius/project/ai/pkg/llm/anthropic.go:226-286`（`partial.ToolCalls[deltaEvent.Index]`）| `drop:ts`, `sort:fields` | `tests/vectors/agent/tool-call-fragments.json` | 修复真模型e2e 暴露的聚合缺陷：分片id 为空时add_call 按id 匹配失败，read 调用args 为空报invalid tool args。向量用4 段脚本`index|id|name|args` 模拟真实分片流，断言分片按index 归并出完整args、工具收到`read|{"file_path": "task.txt"}`。|
| `agent/tool-call-fragments-multi` | 原项目实测/ 设计推导| OpenAI chat completions 流式协议：多tool_calls 分片可按index 交错；原版归并`/Users/genius/project/ai/pkg/llm/anthropic.go:226-286` | `drop:ts`, `sort:fields` | `tests/vectors/agent/tool-call-fragments-multi.json` | 双工具index 0/1 分片交错流，断言两个call 各自归并出完整args（防止「追加到最后一个call」式弱实现混过单工具向量）。|

  P4-T1a 拆分、归一化与设计推导说明：

  - * * 分段非行为偏离* * ：T1a 只做单turn 核心5 向量；` maxTurns ` 上限、cancel 、queue 、compaction/context_length 、注入顺序与trace 顺序留给T1b/c/d 。` docs/modules/06-agent.md ` 的17 个向量中未实现的规则在本轮* * 不标PASS** ；` run_turn ` 仍只发一个` TurnEnd(done) ` 。
  - * * 双层边界与原版差异* * ：原版` pkg/agent/loop.go : 207 -305 ` 在每次内层工具回合后push 一个` TurnEndEvent ` ；ai6 设计` docs/modules/06-agent.md ` §3 / §5 R6.12 明确改为一次prompt 仅一个` TurnEnd ` 。` turn-end-count ` 断言按ai6 设计推导，不声称与原版事件流逐条等价。
   - **Deps 扩展**：文档§3 的 `Deps` 没有工具白名单与请求构造输入。实现增加 `toolNames : List(String)`（R6.4 判定未知工具，不调用 tool_execute）、`system : String`、`model : config.Model`、`execCtx : tools.ExecCtx`，并由注入的 `ctx_build(system, messages)` 决定首条消息；这是让注入顺序向量 T1d 可接入的结构推导，W5-7 已按契约验证单 user 消息前缀形状（见 W5-7 段），字段清单以 `modules/agent/types.ta` 为准。
  - * * WAL 载荷* * ：` wal_append ` 收到` session.WalEntry ` ，payload 用` { role, content :[{ type : "text", text }], toolCallId?, toolCalls? } ` ；seq 从user=1 起严格递增，ts 来自注入` now() ` 。工具调用与结果的JSON 编码是ai6 内部契约，测试按role/id/text/toolCalls 渲染后断言，非原版WAL 格式。
  - * * fake 归一化与并发* * ：` tests/fake_agent.ta ` 只记录注入调用，不读真实时钟/ 文件/ 网络、不sleep ；脚本字符串在fake 内解析为` llm.LLMEvent ` 。` tool-concurrent ` 的完成乱序由fake 的释放顺序强制，agent 必须按call id 原序写WAL/ 回喂。
  - * * 失败可见性* * ：所有断言label 携带` vector id(向量路径) : what ` ，` tests/harness.ta ` 的字符串/ 整数/ 列表断言打印got/want ；任一向量失败使` make test-module M=agent ` 非零退出。

  P4-T1b 分段（agent limits / error / empty ，新增5 个向量）：

  | 向量ID | 来源类型| 来源| 归一化规则| 对应向量文件| 备注|
  | - - - | - - - | - - - | - - - | - - - | - - - |
  | ` agent/single-turn-end ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/agent/loop.go : 207 -305 ` （原版每工具回合发TurnEnd ）；` docs/modules/06-agent.md ` §3 不变量、§5 R6.12 、§7 ；` docs/archive/tinyactor-rewrite-design.md ` §5 P0 Feature 4 (1) | ` drop : ts `, ` sort : fields ` | ` tests/vectors/agent/single-turn-end.json ` | 连续3 个工具回合后文本回答；断言只有1 个TurnStart / 1 个TurnEnd(done) 、3 组ToolStart/ToolEnd 、第3 轮请求含前两轮tool result 。ai6 的双层边界是设计推导，不声称与原版逐条事件等价。|
  | ` agent/max-turns ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/agent/loop.go : 66 -67 ` （` MaxTurns ` 0 = default=unlimited ）、` / Users/genius/project/ai/pkg/agent/loop_state.go : 64 -68 ` （` > 0 && turnCount>=MaxTurns ` 才停）；` docs/modules/06-agent.md ` §5 R6.5/R6.12 、§7 | ` drop : ts `, ` sort : fields ` | ` tests/vectors/agent/max-turns.json ` | ` maxTurns=2 ` 时第2 次LLM ` Done ` 已达上限且仍有tool_call ：内层立即返回` max_turns ` ，第2 轮的tool_call 不执行；外层写` assistant ` 文本` max turns reached ` 截断说明并发唯一` TurnEnd(max_turns) ` 。计步口径与截断说明文案为ai6 设计推导。|
  | ` agent/max-turns-unlimited ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/agent/loop.go : 66 -67 ` （0 = default=unlimited ）、` / Users/genius/project/ai/pkg/agent/loop_state.go : 64 ` （仅` > 0 ` 检查）；` docs/modules/06-agent.md ` §5 R6.5/R6.12 、§7 | ` drop : ts `, ` sort : fields ` | ` tests/vectors/agent/max-turns-unlimited.json ` | 默认0 ，30 轮tool_call 后文本：31 次LLM 请求、30 组ToolStart/ToolEnd 、无` TurnEnd(max_turns) ` ，仍只有1 个TurnEnd(done) 。|
  | ` agent/llm-error ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/agent/llm_retry.go : 16 -54 ` ` shouldRetryLLMError ` （重试属于llm 层，agent 层不重试）、` / Users/genius/project/ai/pkg/agent/event.go : 129 -140 ` ` NewErrorEvent ` ；` docs/modules/06-agent.md ` §5 R6.7 、§6 、§7 | ` drop : ts `, ` sort : fields ` | ` tests/vectors/agent/llm-error.json ` | fake 脚本新增` error : < kind> | < message> ` 解析。` Error(kind, message) ` 后只发一次TurnEnd(error) 、llm_calls=1 、WAL 只有user ，不写assistant ；context_length 恢复留给T1d 。|
  | ` agent/empty-response ` | 规格推导（含原版锚点）| ` / Users/genius/project/ai/pkg/agent/loop.go : 303 -311 ` 与` 338 -358 ` （原版对空响应最多内部重试2 次）；` docs/modules/06-agent.md ` §5 R6.8 、§6 、§7 | ` drop : ts `, ` sort : fields ` | ` tests/vectors/agent/empty-response.json ` | 原版空响应会重试；ai6 设计§6 明确改为不重试、写空assistant 并在payload ` meta.empty_response=true ` 标记，属有意偏离。向量通过` wal_meta ` 逐条断言meta ，只在该条assistant 上出现。|

  P4-T1b 拆分、归一化与设计推导说明：

  - * * 拆分非行为偏离* * ：T1b 只在T1a 的5 向量上补齐limits/error/empty 5 向量；cancel/queue/compaction/injection-order/trace/context-limit 留给T1c/d ，本轮不标PASS ，` docs/modules/06-agent.md ` 的17 向量尚未全部实现。
  - * * ` maxTurns=0 ` 语义* * ：来自原源码` / Users/genius/project/ai/pkg/agent/loop.go : 66 -67 ` 的` MaxTurns is the maximum number of conversation turns(0 = default=unlimited) ` 与` loop_state.go : 64 ` 的` config.MaxTurns > 0 ` 守卫；ai6 把它限定为内层工具回合数（文档§3 / §5 R6.5 ），计步口径为每次LLM ` Done ` 后+ 1 。
  - * * error/empty 边界* * ：` llm_retry.go ` 的重试在LLM 层，agent 层收到` LLMEvent.Error ` 直接结束turn ；原版空响应有内部重试，ai6 §6 有意改为写空assistant + ` empty_response ` meta 、无重试。两者分别记录如上，不把ai6 行为标成与原版等价。
  - * * 截断说明* * ：` max_turns ` 只在达到上限且仍有tool_call 时由外层写一条assistant WAL （` max turns reached ` ），然后发唯一` TurnEnd(max_turns) ` ；内层只返回` LoopResult(reason=max_turns) ` ，不发TurnEnd 。
  - * * 断言与可见性* * ：除了向量自带字段，` tests/agent_test.ta ` 对全部10 个向量追加首尾不变量（首事件TurnStart 、末事件TurnEnd 、恰好一个TurnEnd ），失败label 仍含向量id/ 路径，harness 打印got/want 。
  - * * ` LoopResult.seq ` * * ：为让外层在` max_turns ` 时写截断说明仍能保持WAL seq 严格递增，` LoopResult ` 增加` seq : Int ` （内层最后一次WAL 后的下一个序号），外层用它构造截断WAL ；` run_tool_call_loop ` 的调用语义不变。10 个向量统一断言WAL seq 从1 起每次+ 1 。

  P4-T1c 分段（agent cancel + queue ，新增3 个向量）：

  | 向量ID | 来源类型| 来源| 归一化规则| 对应向量文件| 备注|
  | - - - | - - - | - - - | - - - | - - - | - - - |
  | ` agent/cancel-stream ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/agent/agent.go : 488 -491 ` ` Abort ` （取消当前ctx ）、` / Users/genius/project/ai/pkg/agent/agent.go : 377 -391 ` （ctx 取消后不再推进stream tail ）；` docs/modules/06-agent.md ` §3 不变量、§5 R6.9 、§7 ；` docs/archive/tinyactor-rewrite-design.md ` §5 P0 Feature 4 (5) | ` drop : ts `, ` sort : fields ` | ` tests/vectors/agent/cancel-stream.json ` | fake 在3 个delta 后设gate ；测试观察到3 个TextDelta 后cancel （并再cancel 一次）。断言LLM stream actor 恰好收到一次cancel 、cancel 后无TextDelta/WAL 、唯一` TurnEnd(cancelled) ` ；WAL 只保留user 。|
  | ` agent/cancel-tool ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/agent/agent.go : 528 -531 ` ` Abort ` 取消ctx ；` / Users/genius/project/ai/pkg/agent/executor.go : 50 -59 ` 在途工具等ctx done ；` docs/modules/06-agent.md ` §5 R6.9 、§7 | ` drop : ts `, ` sort : fields ` | ` tests/vectors/agent/cancel-tool.json ` | fake 把工具停在in-flight （不用墙钟）；测试看到ToolStart 后cancel 两次。断言工具执行句柄收到一次cancel 、无ToolEnd 、无assistant/tool WAL 、唯一` TurnEnd(cancelled) ` 。|
  | ` agent/steer-cancel-tool ` | 规格推导（#543 P0 回归，无原版对应）| ai6 ` modules/agent/loop.ta ` ` steer_inner ` → ` cancel_inner ` → ` cancelled_result ` → 队列回放 ` outer_start ` 链路；` docs/modules/06-agent.md ` §5 R6.9 、R6.10 、§7 | ` drop : ts `, ` sort : fields ` | ` tests/vectors/agent/steer-cancel-tool.json ` | #543 P0 回归：工具停在in-flight （hold_tools ），测试看到TurnStart+ToolStart 后enqueue ` source=steer ` 的第二条prompt 。断言在飞工具落 ` Command canceled. ` 的toolResult 并以` TurnEnd(cancelled) ` 收束，agent 存活且继续执行排队steer turn 至` TurnEnd(done) ` （WAL 五条：user/assistant/toolResult/user/assistant ，两请求两脚本响应）。|
  | ` agent/queue ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/agent/agent.go : 190 -215 ` （当前prompt 完成后FIFO 消费followUpQueue ）、` / Users/genius/project/ai/pkg/agent/agent.go : 547 -553 ` ` FollowUp ` 入队；` / Users/genius/project/ai/subcommand/send/send.go : 91 -98 ` （` send - - wait ` 等本次turn 完成）；` docs/modules/06-agent.md ` §4 状态归属、§5 R6.10 、§7 | ` drop : ts `, ` sort : fields ` | ` tests/vectors/agent/queue.json ` | fake 在首轮LLM gate 处让测试入队第二条；断言第一个` TurnEnd(done) ` 后才出现第二个` TurnStart ` ，第二轮请求messages 含第一轮assistant 文本，两个turn 各一TurnStart/TurnEnd ，WAL seq 跨turn 连续。|

  P4-T1c 设计推导说明：

  - * * 拆分非行为偏离* * ：T1c 只在T1a/T1b 的10 向量上补cancel/queue 3 向量；compaction / injection-order / trace-order / context-limit 留给T1d ，L2/L3 留后续，不把T1c 拆分标成行为偏离。
  - * * cancel 通知* * ：文档§3 只锁定` cancel(agent : Pid) ` 入口，没有规定通知线缆。ai6 由外层actor 保存当前LLM stream 与在途工具执行句柄的Pid ，收到cancel 后向这些句柄发同一个` CancelSignal ` 并通知内层停止；fake 在每次收到` CancelSignal ` 时记录` "llm" ` / ` "tool" ` ，因此「通知到了」可观察。原版对应机制是` context.CancelFunc ` 与工具` select ctx.Done() ` ，不是同构API ，故列为设计推导而非逐行等价。
  - * * 无残留WAL** ：R6.9 要求cancel 后不再` wal_append ` 。为保证工具执行中被取消时没有半条assistant/tool WAL ，带tool_call 的assistant WAL 延迟到工具全部完成后再写（事件序与最终WAL 内容不变）；cancel 时直接丢弃该回合的assistant/tool 记录。此延迟写是ai6 设计推导，原版没有可逐条对照的WAL 时序。
  - * * cancel 幂等* * ：外层actor 的` cancelled ` 标志使第二次cancel 不再转发` CancelSignal ` 、不再通知内层、也不产生第二个` TurnEnd ` ，与文档§6 「两次cancel 到达：第二次忽略」一致；原版` Abort ` 会把` a.cancel ` 置nil ，语义锚点为` / Users/genius/project/ai/pkg/agent/agent.go : 528 -531 ` 。
  - * * queue 上下文承接* * ：原版follow-up 共享同一` Agent.context ` ，因此后续prompt 能看到上一轮结果（` / Users/genius/project/ai/pkg/agent/agent.go : 190 -215 ` ）。ai6 由内层` LoopResult.messages ` 返回完整消息列表，外层在启动下一个prompt 时把它作为初始上下文并续用WAL seq ；第二轮LLM 请求内容由fake 记录断言。
  - * * 断言与可见性* * ：3 个新向量沿用` drop : ts ` / ` sort : fields ` 归一化；` cancel_records ` 、` turn_end_reasons ` 、` llm_requests ` 、` wal_details ` 按数组原序断言；失败label 仍含向量id/ 路径，harness 打印got/want 。13 个向量统一检查首尾不变量（queue 检查两个turn 的配对与分隔）。

  P4-T1d-a 分段（agent 主动压缩+ 注入顺序，新增2 个向量）：

  | 向量ID | 来源类型| 来源| 归一化规则| 对应向量文件| 备注|
  | - - - | - - - | - - - | - - - | - - - | - - - |
  | ` agent/compaction ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/agent/loop.go : 210 -212 ` （pre-LLM compaction ）；` / Users/genius/project/ai/pkg/compact/compact.go : 638 -741 ` ` ShouldCompact ` 、` : 426 -530 ` ` Compact ` ；` / Users/genius/project/ai/pkg/session/entries.go : 28 -31, 91 -103 ` （summary 作为user 消息）；` docs/modules/06-agent.md ` §5 R6.6/ §7 ；` docs/modules/05-context.md ` §5 R5.4/R5.6 、§8 | ` drop : ts `, ` sort : fields ` ；数组按发生顺序比较，compact entry 以type + summary 断言| ` tests/vectors/agent/compaction.json ` | fake 的` tokens_by_call=[10, 90000] ` 与` decide_script=[none, force] ` 让第2 次LLM 请求前触发Force 。断言无` CompactionAsk ` ，事件序为` CompactionStart →CompactionEnd ` ，WAL 有compact entry ，压缩后的请求只含summary （旧user/assistant/tool 记录不再出现），且仍只有一个TurnEnd 。|
   | `agent/injection-order` | 原源码 + 设计契约 + 设计推导 | `/Users/genius/project/ai/docs/skill-progressive-disclosure.md:27,34`（system 缓存稳定、per-turn user-role 注入）；`/Users/genius/project/ai/docs/adr/004-agents-instruction-loading.md:56-57` `BuildInstructionsMessage()`；`/Users/genius/project/ai/pkg/agent/loop.go:214-217` BeforeModel hooks；`docs/design/prompt-injection.md:24,105-113` P1/§4.1、`docs/design/role-and-instructions.md:34,163-168` I10/§4.3；`.pge/w5-decisions.md` W5-D1/D2；`/tmp/w5-audit.md` §1.2/§3.2；任务书 W5-7 | `drop:ts`, `sort:fields`；messages 与 system 数组按请求/消息顺序比较 | `tests/vectors/agent/injection-order.json`；`tests/agent_test.ta#injection_prefix_fails` | W5-7 起断言首轮与一次工具回合后的第二轮 `messages[0]` 均为**同一条** `role=user` 消息：`<agent:skills>` 在前、`<agent:instructions>` 在后，`\n\n` 相连；两轮 system 逐字相等且不含 `<agent:` 标签。旧断言的 system→instructions→skills 两条消息顺序与契约冲突，**非等价行为**，已撤销；≤7 条是旧 fake 口径，契约 topN=10。 |

  P4-T1d-a 设计推导说明：

  - * * 拆分非行为偏离* * ：本段只补` agent/compaction ` 与` agent/injection-order ` ；` trace-order ` / ` context-limit-recovery ` 留T1d-b ，L2/L3 留后续，不把拆分标成行为偏离。
  - * * 压缩触发点* * ：原版在` runInnerLoop ` 每次流式请求前调用` performCompaction(.. ., "pre_llm_threshold", .. .) ` （` / Users/genius/project/ai/pkg/agent/loop.go : 210 -212 ` ）；ai6 由内层在每次` llm_stream ` 之前调用注入的` ctx_tokens ` / ` ctx_decide(tokens, toolCallsSinceCheck, budget) ` ，` None ` 不动作，` Ask ` 发` CompactionAsk ` 并经注入的` ctx_ask ` 取得同意，` Force ` （或同意后的` Ask ` ）才压缩。token 估算与yes/no 问答的传输线缆是设计推导，不是原版API 逐行等价。
  - * * 压缩产物* * ：` ctx_compact(messages, ctx_compact_ctx) ` 返回` CompactResult ` ；agent 只把其` messages ` 转成下一轮上下文，发` CompactionStart/CompactionEnd(summary) ` ，并经` wal_append ` 写` session.Compact ` entry （payload ` summary/snapshot/tokensBefore/tokensAfter ` ）。压缩算法、快照文件与摘要LLM 调用仍属于context/session ，agent 不实现、不读文件。
   - **注入构造（W5-7 修订）**：`R6.13` 的固定形状由 `Deps.ctx_build` 在每次请求前构造：fake 与真实 deps 都调用 `prompt.ctx_build`，产出一条 `role=user` 的 `<agent:skills>` + `\n\n` + `<agent:instructions>` 消息置于 `messages[0]`；空块省略、两块皆空不注入。内容来源（AGENTS.md / skill loader）在 real deps 中读取，agent 源码无文件 IO；旧文案的 instructions→skills 两条消息为非等价错误，已撤销。
  - * * Deps 最小扩展* * ：在T1a/b/c 的toolNames/system/model/execCtx 之外，新增` budget ` （决策配置）、` ctx_tokens ` （注入式token 计数）、` ctx_compact_ctx ` （压缩上下文值，原样传给` ctx_compact ` ）、` ctx_ask ` （Ask 的同意问答）、` events_mirror ` （W3-2 agent_end 镜像回调）、` toolspecs ` （W3-2：LLM 请求用的真实工具定义 name/description/parameters，取自 tools 注册表）。公共入口` run_turn/cancel/enqueue ` 与双层不变量不变；注入是设计推导而非与原版同构API 。证据（W3-2）：原版` buildTools ` 发三件齐全的 tool 定义；ai6 曾以`llm.ToolSpec(name, "", json.JNull) ` 占位，真实端点实测 qwen 退化成 9 次空参`read ` 调用、`finish_reason=length `，内层工具循环不收敛导致` send --wait ` 挂死；接真实 schema 后` make smoke-real `（ollama/qwen）通过。

  P4-T1d-b 分段（agent trace 顺序+ context-length 恢复，新增2 个向量）：

  | 向量ID | 来源类型| 来源| 归一化规则| 对应向量文件| 备注|
  | - - - | - - - | - - - | - - - | - - - | - - - |
  | ` agent/trace-order ` | 规格推导+ 原源码| ` / Users/genius/project/ai/pkg/agent/loop_state.go : 109 -114 ` （compaction span 与source 字段）；` docs/modules/06-agent.md ` §5 R6.11 、§7 ；` docs/modules/08-trace.md ` §3 / §5 R8.2-R8.4 （trace span 因果顺序、工具X 带dur 、TextDelta C 带chars ）| ` drop : ts `, ` sort : fields ` ；trace 事件按发生原序比较，标签为` name \ | phase \ | spanId \ | parentSpanId \ | chars ` | ` tests/vectors/agent/trace-order.json ` | 一个工具回合+ 文本回答：turn 用B/E 单span （外层在TurnStart 前B 、TurnEnd 前E ），工具调用为以turn 为父的X ，TextDelta 为携带` chars=4 ` 的C ；断言trace 序列为` turn : B →tool.exec : X →TextDelta : C →turn : E ` ，同时sink 只有一个TurnStart/TurnEnd 。spanId 由注入` new_id() ` 分配（id-1=turn 、id-2=tool ；fake 计数器从1 起），时间由注入` now() ` 提供。|
  | ` agent/context-limit-recovery ` | 原源码+ 规格推导| ` / Users/genius/project/ai/pkg/agent/loop.go : 220 -228 ` （` IsContextLengthExceeded ` 且` compactionRecoveries < maxCompactionRecoveries ` 才performCompaction + ` continue ` ）、` / Users/genius/project/ai/pkg/agent/loop_state.go : 13, 22, 190 -200 ` （` maxCompactionRecoveries=1 ` 、计数器属于loopState 、成功恢复才自增）、` / Users/genius/project/ai/pkg/agent/llm_retry.go : 16 -54 ` （普通错误由llm 层分类，agent 不重试）；` docs/modules/06-agent.md ` §5 R6.7/R6.14 、§7 ；` docs/modules/05-context.md ` §5 R5.6 、§8 | ` drop : ts `, ` sort : fields ` ；三个case 各自独立fake ，事件/ trace/WAL/ 请求按发生原序比较| ` tests/vectors/agent/context-limit-recovery.json ` | 成功路：第一次context_length →一次` CompactionStart/End ` + compact WAL entry →第二次请求含summary →恰好一个` TurnEnd(done) ` ；失败路：第二次仍context_length ，外层拒绝再次恢复，只有一次compact 、发Error + ` TurnEnd(error) ` ；普通rate_limit 路：llm_calls=1 、无compact 、直接Error + ` TurnEnd(error) ` 。三路均只有一个TurnStart/TurnEnd 。|

  P4-T1d-b 设计推导说明：

  - * * 拆分非行为偏离* * ：本段只补` trace-order ` / ` context-limit-recovery ` ；T1d-a 已交付` compaction ` / ` injection-order ` ，L2/L3 由后续任务安排，不把拆分标成行为偏离。
  - * * trace span 因果顺序* * ：06 文档§5 R6.11 与08 文档§5 R8.2/R8.3 对「X span 」与「B/E span 」措辞不同；这里按08 的span-parent 向量取一致布局：turn = 单个B/E span （外层发），compaction = 嵌套B/E span ，工具调用= 嵌套X complete 事件（` dur_ms=0 ` ，因为不读真实时钟），TextDelta = C 事件（` chars ` 为片段长度）。事件全部经` deps.trace_emit ` 发出，agent 不写文件、不读时钟，spanId 由注入的` new_id() ` 给出。这是规格推导的布局选择，非原版逐字段等价。
  - * * 恢复状态归属* * ：原版` maxCompactionRecoveries=1 ` 与` compactionRecs ` 计数器属于` loopState ` （每agent/session 生命周期）；ai6 的外层agent actor 持有` recovered ` 标志并在新prompt 启动时保留，内层遇到` context_length ` 向外层申请一次性许可，外层只允许一次并把标志置真，第二次错误直接走R6.7 。重试不启动新的外层turn ，也不产生第二个TurnStart/TurnEnd 。
  - * * 「相同请求」的落地* * ：原版恢复后` continue ` 重新进入同一` runInnerLoop ` 迭代；ai6 复用` compact_history ` （注入的` ctx_compact ` + compact WAL entry ），然后用压缩后的messages 重新构造同一个prompt/model/tools 请求，因此第二次请求含summary （R5.6 ），不再走` ctx_decide ` 的额外压缩决策。压缩算法、trace 落盘与重试分类全部属于注入的deps 。
  - * * 公共契约与扩展* * ：` run_turn/cancel/enqueue ` 参数与双层不变量不变。` OuterState ` 新增` recovered ` 标志与turn spanId 、` St ` 新增turn spanId ；` Deps ` 不新增字段（复用已有的` trace_emit/now/new_id/ctx_compact ` ），新增对外messages 仅为控制恢复许可的内部消息。
  P4-L2 组合场景（新增3 个场景向量，id 可被` origin-check ` 覆盖）：

  | 向量ID | 来源类型| 来源| 归一化规则| 对应向量文件| 备注|
  | - - - | - - - | - - - | - - - | - - - | - - - |
  | ` scenarios/tool-round ` | 规格推导（组合既有L1 向量+ 原源码锚点）| ` docs/archive/tinyactor-rewrite-design.md ` §5 P0 Feature 4 、§6.1 / §6.3 ；` docs/modules/06-agent.md ` §2 - §7 R6.2/R6.3/R6.8/R6.11/R6.12 ；` docs/modules/09-test-harness.md ` §6 / §7 ；组合自` agent/tool-loop.json ` + ` agent/trace-order.json ` + ` agent/injection-order.json ` ；SSE 帧格式锚定` tests/vectors/llm/responses/success.sse ` 与` / Users/genius/project/ai/pkg/llm/eventstream.go ` | ` drop : ts `, ` sort : fields `, ` loopback-port ` （fake 端口不进入断言/ 输出）, ` fixed : apiKey ` （` sk-scenario ` 固定注入）, ` inline : sse ` （SSE 脚本内联在向量JSON ，不产生新文件）| ` tests/vectors/scenarios/tool-round.json ` | 同一run 里断言sink event ↔WAL ↔tool 调用↔trace ↔HTTP 请求体的顺序与内容；首帧先发` PREFIX ` 文本再发tool_call ，符合` finish ` 对「有tool_call 时assistant content 为空」的处理（文本仍出现在sink 与trace C 事件）。|
  | ` scenarios/queue-second-prompt ` | 规格推导（原源码锚点+ 组合既有L1 向量）| ` / Users/genius/project/ai/pkg/agent/agent.go : 190 -215, 547 -553 ` （followUpQueue FIFO ）；` docs/archive/tinyactor-rewrite-design.md ` §5 P0 Feature 7 (2) ；` docs/modules/06-agent.md ` §4 / §5 R6.10 、§7 ；组合自` agent/queue.json ` + ` agent/text-only.json ` | 同上| ` tests/vectors/scenarios/queue-second-prompt.json ` | 观察到第一个` TurnStart ` 后enqueue 第二条；断言` TurnEnd(done) ` 严格先于第二个` TurnStart ` ，两prompt 各一个turn ，第二条请求体继承第一条assistant 文本，WAL/trace 与两轮sink 事件按序吻合。|
  | ` scenarios/compact-request ` | 规格推导（原源码锚点+ 组合既有L1 向量）+ W6-F2 接线 | ` / Users/genius/project/ai/pkg/agent/loop.go : 210 -212 ` 、` / Users/genius/project/ai/pkg/compact/compact.go : 638 -741 ` 、` / Users/genius/project/ai/pkg/session/entries.go : 28 -31, 91 -103 ` ；` docs/modules/05-context.md ` §5 R5.6 ；` docs/modules/06-agent.md ` §5 R6.6/ §7 ；` docs/modules/09-test-harness.md ` §6 （请求JSONL 观察压缩后prompt ）；组合自` agent/compaction.json ` + ` agent/tool-loop.json ` + ` agent/trace-order.json ` ；`.pge/eval-W6-F2.md` | 同上| ` tests/vectors/scenarios/compact-request.json ` | 第二次` ctx_decide ` 注入` force ` ：断言` CompactionStart/End ` 、compact WAL entry 、compaction B/E trace 嵌套于turn span ，且第二次HTTP 请求体只含summary ，不含旧user 文本或工具输出。W6-F2 后 `trace_labels` 的压缩后前缀指纹为显式 reset `compaction:pre_llm_threshold`（`diverge_index=-1`），不是原先的 `messages_diverged`；这是 ai6 在压缩点接入显式 reset 的可观察差异，非等价登记见文末 W6 节。|
|  | ` scenarios/tool-thought-multi ` | 原版/Users/genius/project/ai/pkg/llm/anthropic.go:226-286 按Index 归并tool_call 分片；真模型实测（opencode/hy4-flash-free，2026-11-26 /tmp/acp_realtask_e2e.py）：同一回合reasoning_content 流+ 4 个并行tool_call（edit×2/write×2），仅首片带id/name，后续片仅index+arguments | ` agent/tool-call-fragments.json ` + ` agent/tool-call-fragments-multi.json ` | ` drop:ts `, ` sort:fields `, ` loopback-port `, ` fixed:apiKey `, ` inline:sse ` | ` tests/vectors/scenarios/tool-thought-multi.json ` | 组合既有L1 向量agent/tool-call-fragments.json + agent/tool-call-fragments-multi.json；同时护栏「同一回合reasoning 流+ 4 并发工具」collect/dispatch 不挂死（真模型e2e 疑案回归）|

  P4-L2 归一化与设计推导说明：

  - * * loopback 非确定性* * ：` fake_llm.start ` 用` # 50000 -55000 ` 的随机端口，端口只出现在测试内部构造的base URL 与断言label 之外，不打印、不写入向量；请求JSONL 记录的是HTTP body ，不含端口，故重复运行输出确定一致。
  - * * 组合面而非L1 重放* * ：LLM 事件经` client.stream ` 的loopback HTTP/SSE 解码后进入真实` loop.run_turn ` ；` fake_agent ` 只提供WAL/trace/tool/ID/ctx 决策recorder ，测试替换其` llm_stream ` 为真实client ，` ctx_build ` 为恒等以免与` providers.encode_openai ` 的system 注入重复。
  - * * SSE 脚本内联* * ：每个场景向量的` input.sse_bodies ` 是若干完整SSE 响应文本（data 帧格式锚定` tests/vectors/llm/responses/success.sse ` ），由测试按序装进fake LLM 的Script ；不新增` . sse ` 文件，避免把脚本放到向量JSON 之外的测试目录。
  - * * 工具释放屏栅* * ：含工具调用的场景在` input.release_order ` 里列出本轮工具序号（`[0] ` ）；这不是新的行为断言，而是` fake_agent ` recorder 发出末尾` ToolGo ` 所需的注入配置，来源同L1 ` agent/tool-loop.json ` 。
  - * * trace 标签* * ：L2 标签为` name | phase | spanId | parent | fields ` ，` fields ` 经` json.write ` 规范为按键名排序的固定文本；tool X 的` name/tool_call_id/dur_ms ` 与compaction B/E 的` source ` 均来自agent 的注入字段，TextDelta C 的` chars ` 来自` trace.text_delta ` 。
  - * * 清理* * ：每个场景的fake server 连接数等于脚本SSE 文件数，测试断言observer 收到每连接` 'closed ` 与` 'server_done ` 后才结束，并显式` fake.stop(pid) ` ；请求日志路径固定在` tests/tmp/scenarios_fake_llm_requests.jsonl ` ，每场景开始清空，避免污染L1 日志。

  # # ctl 结构层（P5-T1a ）的实现映射与偏离

  - * * 模块映射* * ：设计§4.1 的` modules/subagent/ctl.ta ` （run registry + id-file + 并发上限）在本任务合并到` modules/ctl/registry.ta ` ，路径/ 命名规则放` modules/ctl/paths.ta ` ，serve 顺序放` modules/ctl/serve.ta ` ；不另建` modules/subagent/ ` 。映射原因是避免两套registry 状态源，后续P5-T1b/T1c 直接复用同一组函数。
  - * * 传输层* * ：设计写Unix socket ，TinyActor 只有` lib/tcp.ta : listen/connect ` （无Unix domain socket 库）。ai6 用TCP loopback ：` id-file.socket = 127.0 . 0.1 : < port> ` ，` ~ / . ai6/runs/<dir>/ ` 存registry 与运行态文件。等价性仅限「本地控制通道」这一目的；不声称` control.sock ` 文件系统语义等价。L1 全部fake ，真实端口/ 进程留给P5-T2 smoke 。
  - * * id-file** ：【B1 已覆写】原版` subcommand/run/run.go : 353 ` 写裸id ；早期 ai6 按设计§3 写七字段JSON ，B1 按用户验收改回` id + "\n" ` 逐字对齐；ai6 控制面元数据拆到`<run_dir>/run.json` （有意偏离，见 B1 小节），读取侧仍兼容旧 JSON。原历史记录仅保留设计演化轨迹。
  - * * 根目录* * ：原版` subcommand/run/tui/meta.go : 47 -67 ` 用` ~ / . ai/runs ` ；ai6 只读` ~ / . ai/runs ` ，旧目录零访问（` ctl/registry-isolation ` ）。
  - * * 副作用边界* * ：ctl 模块不打开文件、不监听端口、不启动进程；fs/proc/time/ids/port/listen 全部经` CtlDeps ` 注入，` tests/ctl_test.ta ` 的单一fake recorder 记录调用序，L1 不sleep 、不真实占用端口。
  - * * registry API 形状* * ：【B2 已撤销上限部分】设计§3 契约写` acquire_slot(reg, id) -> Result(Unit, String) ` ；B1 前 ai6 误扩成` MAX_RUNS=5 ` 与拒绝文案，B2 按原版行为撤销。现在只保留` register_run(deps, id) ` 写 status.json + cache；` mark_stopped(deps, id) ` 仍写 stopped ，` release_slot ` 仍从缓存移除本 run。此为撤销偏离后的最终形状，不是与原版逐行等价。
  - * * 并发上限归属* * ：【W12-1 已整体移除】旧` MAX_RUNS=5 ` 与文案` limit reached : max 5 concurrent runs ` 来自早期把 subagent 编排纪律误扩成产品规则；原版 Go 源码 zero grep hits，用户真机 5381 条缓存导致 ai6 起不来。B2 曾把它收窄为 live+subagent ≤5，W12-1 按用户明确决定整体移除（启动与历史 run 数量解耦，`register_run` 增量写缓存）。来源与证据见文末 B2 小节、W12-1 小节与` ctl/no-run-limit ` 。

  P5-T1b 新增向量（控制协议与subscribe/watch ，沿用T1a 的TCP loopback 传输层偏离记录）：

  | 向量ID | 来源类型| 来源| 归一化规则| 备注|
  | - - - | - - - | - - - | - - - | - - - |
  | ` ctl/protocol-prompt ` | 规格推导| ` docs/modules/07-ctl-subagent.md ` §3 CtlMsg 、§5 R7.4/R7.5 ；锚点` / Users/genius/project/ai/docs/rpc-protocol.md ` 的session/prompt 与` pkg/protocol/acp.go ` 的update 通知| ` sort : fields `, ` trim : trailing ` | 请求/ 成功响应逐字段断言；fake agent actor 直接收到agent types 的` Prompt ` ，断言text/source ；` sessionId/role/maxTurns ` 取注入默认值，不是原版ACP 字段|
  | ` ctl/protocol-unknown ` | 规格推导| ` docs/modules/07-ctl-subagent.md ` §5 R7.4/ §6 ；对照` / Users/genius/project/ai/docs/rpc-protocol.md ` 的method-not-found | ` sort : fields `, ` trim : trailing ` | 断言` error.code=unknown_method ` 、message 含方法名、fake socket 无close 调用，且后续合法prompt 仍得到响应|
  | ` ctl/protocol-cancel ` | 规格推导| ` docs/modules/07-ctl-subagent.md ` §5 R7.6 ；锚点` / Users/genius/project/ai/docs/rpc-protocol.md ` 的session/cancel | ` sort : fields `, ` trim : trailing ` | 断言agent actor 收到` CancelAgent ` ，取消前后缓存seq/ 类型完全一致|
  | ` ctl/watch-replay ` | 规格推导| ` docs/modules/07-ctl-subagent.md ` §5 R7.7 、§3 update 形状；锚点` / Users/genius/project/ai/subcommand/run/watch_model.go : 851 ` （` - - since ` 回放）| ` sort : fields `, ` trim : trailing ` | fromSeq=3 只回放3, 4, 5 且顺序断言；缺段缓存回` error.code=gap ` ，不是` unknown_method ` |
  | ` ctl/watch-follow-exit ` | 规格推导| ` docs/modules/07-ctl-subagent.md ` §5 R7.8 ；锚点` / Users/genius/project/ai/subcommand/run/watch_model.go : 539 -546 ` （ended →0 ）| ` sort : fields `, ` trim : trailing ` | 实时` TurnEnd(done) ` 后打印全部回放+ 实时事件，退出码0 ；` --pretty `/` --summary ` 的渲染口径见 `acp/client-render`（**I-3 更正**：`--pretty` 已不是接受但忽略，R7.3 现要求真渲染）|
  | ` ctl/watch-timeout ` | 规格推导| ` docs/modules/07-ctl-subagent.md ` §5 R7.8 ；锚点` / Users/genius/project/ai/subcommand/run/watch_model.go : 412 -415, 539 -546 ` （duration flag 、timedOut →2 ）| ` sort : fields `, ` trim : trailing ` | 退出码2 来自原版` followWatchExitCode ` ；L1 只用注入fake tick 触发，不真实sleep ，断言超时前已收到的事件仍被打印|

  - * * 传输层与控制面拆分* * ：` modules/ctl/protocol.ta ` 只做JSONL 编解码与事件形状转换；` modules/ctl/server.ta ` actor 独占环形缓存/ 订阅者/ agent Pid/shutdown ；` modules/ctl/client.ta ` 的watch actor 只经注入的` Socket ` / timer/output 与外界通信。L1 的fake socket 只记录行并按行喂消息，真实loopback 留T2 smoke ；这延续T1a 已登记的「TA 无Unix domain socket 」偏离，不新增第二种传输语义。
  - * * TurnEvent JSON 形状* * ：` protocol.event_to_json/event_from_json ` 直接映射` modules/agent/types.ta ` 的真实构造器字段（` TextDelta.s ` 在JSON 中命名为` text ` ，` Error(msg, stack) ` 命名为` message/stack ` ），向量输入用该形状描述缓存事件，测试解码后才注入server ，不伪造agent 事件字段。

  P5-T1c 新增向量（send-wait/kill/set-config/serve-input-file ；传输层沿用T1a 已登记的loopback 偏离，不重复记录）：

  | 向量ID | 来源类型| 来源| 归一化规则| 备注|
  | - - - | - - - | - - - | - - - | - - - |
  | ` ctl/send-wait ` | 规格推导| ` docs/modules/07-ctl-subagent.md ` §5 R7.5 、§6 ；锚点` / Users/genius/project/ai/subcommand/send/send.go : 65 -133 ` （只认` _turn_end ` ，stream 关闭返回1 ，超时返回2 ）| ` sort : fields `, ` trim : trailing ` | 断言：首条prompt 立即入队，第二条在首个` TurnEnd(done) ` 前不入队且send 未返回；期间` TextDelta ` / ` ToolStart ` 不影响等待；` TurnEnd ` 后第二条入队、send 返回0 ；socket 断连返回1 。等待对象严格为agent 真实` TurnEnd(reason ∈{ done, error, max_turns }) ` ，不是任意事件。L1 用注入fake 行/ tick ，不真实sleep |
  | ` ctl/kill-target ` | 规格推导| ` docs/modules/07-ctl-subagent.md ` §5 R7.9 、§4 ；锚点` / Users/genius/project/ai/subcommand/kill/kill.go : 37 -72 ` （5 s waitForExit 、processAlive →SIGKILL ）| ` sort : fields `, ` trim : trailing ` | 断言：仅A 的pid/socket/tmux 被操作；顺序shutdown →wait(5000) →kill_pid/kill_tmux →release_slot →stopped ；B 的id-file/registry 零操作。等待时长由注入的` wait_exit ` 记录，L1 不真实等待 A2 就地更新：base 从 `~/.ai6` 切到 `~/.ai`，fixture/期望路径随新 base 改变，行为断言不变。 |
  | ` ctl/kill-stale ` | 规格推导| ` docs/modules/07-ctl-subagent.md ` §5 R7.10 、§4 ；锚点` / Users/genius/project/ai/subcommand/kill/kill.go : 57 -72 ` | ` sort : fields `, ` trim : trailing ` | 断言：pid 探测为dead 时kill 只release_slot + 标记stopped ，零shutdown/wait/kill 调用且code=0/stderr 空；` ls ` 对running 但pid 已死的项输出` stale ` ，id-file 保留 A2 就地更新：base 从 `~/.ai6` 切到 `~/.ai`，fixture/期望路径随新 base 改变，行为断言不变。 |
  | ` ctl/set-config-auto-compaction ` | 规格推导 + W6-F3b 生产接线 | ` docs/modules/07-ctl-subagent.md ` §5 R7.13 ；语义锚点` modules/context/idle.ta : : set_config/turn_end/fire ` ；对照` / Users/genius/project/ai/docs/rpc-protocol.md ` 的` session/set_config_option ` ；`.pge/eval-W6-F3b.md`；`tests/vectors/ctl/set-config-auto-compaction.json` 的 `production.f3c` | ` sort : fields `, ` trim : trailing ` | `tests/vectors/ctl/set-config-auto-compaction.json`；`tests/deps_test.ta#f3b_prod_idle_vector`/`#f3c_flag_vector`/`#f3c_auto_off_vector` | 断言：server 校验后经注入把` auto_compaction=false ` 转发agent （fake 直接调用idle 状态机）；随后TurnEnd + timer 到期只有` idle.skip : auto-off ` 、无compact entry ；设true 本身不arm ，下一次TurnEnd 才arm ，再到期才compact ；未知key 回` unknown_config_key ` 且无close 。不在ctl 里实现compaction 逻辑。W6-F3b 修掉生产 wrapper 吞掉 config 的旧缺口：现在真实 `src/deps.ta` 的 `set_config` 影响 idle arm；W6-F3c 又在同一 JSON 的 `production.f3c` 钉住 `/compact` 三态回包与 trace 形状。 |
  | ` ctl/serve-input-file ` | 规格推导| ` docs/modules/07-ctl-subagent.md ` §5 R7.1/R7.2 ；锚点` / Users/genius/project/ai/subcommand/run/run.go : 87 -99 ` | ` sort : fields `, ` trim : trailing ` | 断言：` serve.start_with_agent ` 读input-file 后向agent 注入` Prompt { text : "hello", source : "user" } ` ；source 取协议prompt 的默认用户来源（原版PromptAsync 无source 字段），不是原版逐字段等价 A2 就地更新：base 从 `~/.ai6` 切到 `~/.ai`，fixture/期望路径随新 base 改变，行为断言不变。 |

  - * * 新Deps 字段归属* * ：` CtlDeps ` 末尾新增` ops : CtlOps ` （set_config/turn_end/alive/wait_exit/kill_pid/kill_tmux 六个注入函数），` AgentConfigMsg ` / ` AgentTurnMsg ` 是ctl →agent 的控制消息。此前16 个字段与所有已通过向量的构造顺序保持前缀不变；副作用只经注入字段，L1 fake 可记录。kill/ls 的id-file 路径由` paths.id_file(home, id) ` 推导（设计§3 的run 子目录约定），T2 CLI 分发沿用。
  - * * kill 与原版的差异* * ：原版graceful kill 先` cancel ` 再` SIGTERM ` ；设计R7.9 改为先` shutdown ` （JSONL 方法）→等退出5 s →按id-file 的pid/tmux 强杀，并明确只作用于目标id 。此差异以设计文档为准，不是「与原版等价」；tmux 杀也只在pid 仍存活时执行。
  - * * server 的prompt 时序* * ：R7.5 的「第二条prompt 在首个TurnEnd 前不入队」在ctl server 层实现：server 独占` busy ` / ` pending ` ，turn 中收到的prompt 暂存，TurnEnd （任意reason ）后按序enqueue ；agent 自身的队列仍独立存在。这是对设计R7.5 + 验收场景的推导，不是原版ACP 逐行行为。

  P5-T2a 新增（真实CLI/TCP 接线；断言来自设计R7.4/R7.5/R7.7 与L3 生命周期）：

  - * * ` send - - wait ` 的历史回放隔离* * ：真实TCP 下server 先收到prompt 再收到subscribe ，可能把本条prompt 之前的历史` TurnEnd ` 回放给send 。send actor 以subscribe 响应（成功或` gap ` ）作为回放结束标志，之前的update 不参与等待；这兑现R7.5 「等下一条TurnEnd 」而非「任一TurnEnd 」。L1 向量种子只有` TurnStart ` ，未覆盖历史` TurnEnd ` ，此补充为设计推导。
  - * * 空缓存subscribe** ：` cache_from ` 对空缓存仍返回` gap ` ，但server 在回错后也登记订阅者，否则首次` send - - wait ` （serve 无input-file ）收不到本次turn 的事件。R7.7 只规定回` error { gap } ` ，未禁止登记；属设计推导。
  - * * 真实进程adapter 的可执行文件* * ：TinyActor ` process.run ` 不做PATH 查找（同` modules/tools/exec.ta ` 已用` / bin/sh ` ），因此kill/ls 的` alive ` / ` kill_pid ` / ` kill_tmux ` 分别用` / bin/kill ` 与` / usr/bin/env tmux ` 。属运行环境适配，不改变R7.9/R7.10 的注入边界与调用顺序。


## P5-T2b ：L3  日常smoke  与实跑暴露的实现修复

|  条目|  来源类型|  来源|  说明|
|---|---|---|---|
| `tests/daily_smoke.sh`  六步断言|  设计推导+  原版锚点| `docs/archive/tinyactor-rewrite-design.md`  §6.5 （六步与`make smoke` ）；`tests/vectors/scenarios/tool-round.json` （tool_call SSE  形状）；`.pge/eval-p5-t2a.md` （serve/watch/send/kill  真进程生命周期）| fake LLM  依次返回read 、edit 、最终文本、第二轮文本；断言watch  工具名/TurnEnd 、send  新TurnEnd 、kill  清理、WAL seq  连续和trace  合法。|
| `src/deps.ta::file_write`  返回值适配|  源码契约+  实测| `modules/session/actor.ta`  的`Fs`  注释（write  返回0  成功）；TinyActor `file.write`  实测成功返回1 |  在deps  边界把1  映射为0 ，否则WAL  追加被误判为写失败，只剩最后一行。未改session actor 。|
| `src/deps.ta` trace  刷新|  规格推导+  现有实现| `docs/archive/tinyactor-rewrite-design.md`  §6.5 （trace.jsonl  产物）；`modules/trace/actor.ta::flush` |  在`turn`  事件的E  相位后同步flush ，保证kill  前trace  落盘；不改事件序列。|
| `modules/trace/perfetto.ta::ts_micros`  接受epoch  毫秒|  原源码+  实跑证据| `/Users/genius/project/ai/pkg/traceevent/perfetto.go:buildTraceEventJSON` （`event.Timestamp.UnixMicro()` ）；`src/deps.ta`  真时钟注入`time.now_ms()`  字符串；L3  实跑perfetto  出现`-5280346-800000000` |  真实时钟与L1 ISO  注入两种时间字符串都换算为Unix  微秒整数；ISO  路径与既有向量期望不变。|

## P5-L4FIX ：冷启动空缓存 subscribe 误报 gap

|  向量 ID |  来源类型 |  来源 |  归一化 |  断言 |
|---|---|---|---|---|
| `ctl/watch-cold-start` | 用户实测 + 设计推导 | 用户 L4 实测 2026-11-22（冷启动 serve 后立刻 `bin/ai watch --id X --follow --pretty` 收到 `error{gap}` 并以 code 2 退出）；`docs/modules/07-ctl-subagent.md` §5 R7.7（先回放 seq ≥ fromSeq 再实时推送；只有缓存缺段才 `error{gap}`） | `sort:fields`, `trim:trailing` | 空缓存 fromSeq=1 回放为空、subscribe 成功回 `result{replayDone:true}` 并登记订阅者；follow 不提前 done，随后 read/edit 工具名与 TurnEnd 到达后 code=0 退出；空缓存下 send --wait 仍等本次 TurnEnd；区间有洞与 from 小于最早 seq 仍回 `gap`，错误码 / message / request id 回显不变。 |

  - ** 与旧条目的关系 **：P5-T2a 登记的「空缓存 subscribe 仍返回 gap，但 server 回错后登记订阅者」是当时的权宜实现，不是 R7.7 要求的语义；本次按 R7.7 把空缓存判定为无缺段，`cache_from(nil, 1) -> Ok(nil)`，server 正常回 subscribe result 并登记订阅者。真缺段判定（早于最早 seq / 区间有洞）与 wire 格式均不变。

## P6-NOTMUX：移除 ai6 内部 tmux 依赖

| 向量 ID | 来源类型 | 来源 | 归一化 | 断言 |
|---|---|---|---|---|
| `ctl/no-tmux-dependency` | 用户实测 + 原源码（现行架构）+ 规格推导 | 用户 L4 实测 2026-11-22（`bin/ai kill <id>` 打印 `can't find session: agent-<id>-...`）；原版 `docs/adr/003-tmux-subagent.md` 状态 Superseded、`docs/README.md` ADR 表 003 → Superseded、`docs/architecture.md` Decision 4（每 agent 独立 detached bridge process，"not tmux" / "No tmux dependency"）、`CHANGELOG.md` 2026-04（bridge-per-agent，No tmux dependency）；`docs/modules/07-ctl-subagent.md` §5 R7.1/R7.9 去 tmux 后的推导 | `sort:fields`, `trim:trailing` | serve 写出的 id-file 只含 id/pid/socket/role/name/createdAt，fake proc 记录中无 tmux 调用；kill 遇到旧 id-file 残留的 tmux 字段仍只发 shutdown、wait_exit(5s)、kill_pid，registry 只把目标 id 置 stopped；serve/kill 全程无 tmux 调用，kill stderr 不含 `tmux` 或 `can't find session`。 A2 就地更新：base 从 `~/.ai6` 切到 `~/.ai`，fixture/期望路径随新 base 改变，行为断言不变。 |

  - **与旧条目的关系**：`ctl/serve-idfile`、`ctl/kill-target`、`ctl/kill-stale`、`ctl/limit-6` 中 tmux 字段/调用断言同步删除；`ctl/tmux-naming` 向量删除，不再有内部 tmux 命名规则。旧设计以 ADR-003 为锚点，但该 ADR 已 Superseded，原版现行架构是每 agent 独立 bridge process + Unix socket 控制面（无 tmux 依赖）；调用方用 shell/tmux 运行 serve 的工作流不在此变更范围内。


## P7-T2 —LLM client 真实端点改造（ac1-ac4 向量）

| 向量ID | 来源与理由| 归一化|
| --- | --- | --- |
| `llm/transport/path` | 原版`/Users/genius/project/ai/pkg/llm/client.go:166`：`url := model.BaseURL + "/chat/completions"`；P7-T2 AC1：baseUrl 已含`/v1` 时不得拼出`/v1/v1`。AC3：http 仍明文。| `expect.connect` 的`<PORT>` 由fake server 实际端口替换；事件文本取自`tests/vectors/llm/responses/success.sse`。|
| `llm/transport/opencode-session` | 原版`client.go:166` + `client.go:178`（`Provider=="opencode" && SessionID!=""` 发`x-opencode-session`）；HTTPS 端口443 + TLS 是Go `http.Client` 按scheme 推断的既有行为；P7-T2 AC1/AC2/AC3/AC4。偏离实现：TLS handle 绑定owner actor，client 的read/write 不跨actor（tinyactor `lib/tls.ta` v1 限制），因此取消通过每次read 后的非阻塞轮询实现。| 同上；HTTPS 注入只记录scheme/host/port，连接仍指向loopback fake；真实握手由AC6 探针验证。|
| `llm/transport/chunked` | Go `net/http` 自动解chunked framing；tinyactor `lib/chunked.ta` 是P7-T1 的基本能力；P7-T2 AC4：跨TCP 5 字节小分片与7 字节HTTP chunk 边界仍按序发文本增量。| 同上。|
| `llm/transport/head-chunk-timeout` | R2.11（docs/modules/02-llm.md）：头阶段读超时（chunk 间隔上限，真实默认120s 来自原版`pkg/agent/loop.go:24`）。原版Go net/http 的ResponseHeaderTimeout 超时后整流重试；ai6：头阶段无事件发射，kind "timeout" 可重试（上限1），耗尽后发`Error("timeout")` 终止。| fake server `mode:"silent"`：收下请求后不写任何字节，连接保持打开；注入chunkTimeoutMs=300。可观察向量：恰好2 条HTTP 请求（重试一次）、事件`start, error:timeout`、无done。|
| `llm/transport/head-timeout-shared-budget` | R2.11-D 判定表第二行的直接数值向量。来源：原版`pkg/agent/llm_retry.go:292-296` 每次 retry 新建 `attemptCtx`，`pkg/llm/client.go:181-195` 把该次 deadline 剩余赋给 `client.Timeout`（同一 attempt 重新拿满额上限）；ai6 有意偏离：`stream` 入口锚定总预算，重试只取 `start+total-now()`。| fake server `mode:"silent"` 两条脚本；注入 `chunkTimeoutMs=5000,totalTimeoutMs=9000`，并用记录 `read_fn(ms)` 的注入 deps。B2.4 起 `now_fn` 改为确定性假时钟（前三次调用返回 0，此后 5000ms），`read_fn` 立即返回 timeout，避免真实等待的调度抖动；请求日志在断言前轮询等待落盘（上限约 1s，`requests=2` 不放宽）。可观察向量：第一次 read 预算=5000（chunk 上限），第二次 read 预算=3000–4800ms（剩余精确 4000ms），不是重新计满后的 5000ms；请求数=2，事件 `start, error:timeout`。若改为每 attempt 重置，第二次预算会是 5000，向量 FAIL。真实 `tcp.read_timeout` 的 deadline 生效仍由 `head-chunk-timeout` / `total-timeout` / `write-no-read-timeout` 覆盖。|
| `llm/transport/total-timeout` | R2.11（docs/modules/02-llm.md）：流中总时限耗尽（真实默认600s 来自原版`pkg/agent/loop.go:25` TotalTimeout 的context deadline）。原版超时后整个请求取消，不重试；ai6：流中部分delta 已发射，重试会重复发射，故直接`Error("timeout")` 终止。| fake server `mode:"head-then-silent"`：写响应头+ 一帧（infinite.sse 的单帧tick）后沉默；注入totalTimeoutMs=300。可观察向量：恰好1 条请求（不重试）、事件`start, text_delta:tick, error:timeout`、无done。|
| `llm/transport/write-no-read-timeout` | 原源码 + 用户验收场景：原版`pkg/llm/client.go:181-195` 把context deadline 剩余值赋给`client.Timeout`；Go `$(go env GOROOT)/src/net/http/client.go:90-94` 明确 Timeout 覆盖连接、请求体写出与响应体读取。B2.1 三条故障对端之(a)：accept 后永不读请求体。修前真实 loopback 悬挂>8s、只有`TurnStart`，`sample` 显示 actor 挂在 poller（POLLOUT）；修后用 TinyActor 原生 `net.write_timeout`/`tcp.write_timeout`/`tls.write_timeout`（非 sleep 兜底），在注入 totalTimeoutMs=400 内发`Error("timeout")` 并继续服务。| fake server `mode:"no-read"`：accept 后一字节不读、连接保持打开；请求体 system 为 4MiB，确保写阻塞真实发生；两条脚本供头阶段超时整流重试，对端不记录请求体（故`requests=0`）。断言事件`start, error:timeout`、无done、collect 未超时（不悬挂）。未改既有 timeout 重试次数/退避；总时限改为跨重试共享预算，**有意偏离**原版每次 attempt 新建 context（`llm_stream.go:26-32`、`llm_retry.go:292-296`、`client.go:181-195`）：避免单次超时被 N 次重试无限续命、让 4min CLI 等待与 10min 总限关系可预测；后果是首个 attempt 吃掉大部分预算后重试可能只剩 0ms、直接 `Error("timeout","total timeout")` 且不开第二条连接。登记为**设计决策**，判定表见 `docs/modules/02-llm.md` R2.11-D。 |
| `llm/transport/sleep-clock-source` | 原源码 + 实跑事故：原版 `pkg/agent/llm_stream.go:26-32` 的 `context.WithTimeout`、`pkg/llm/client.go:181-195` 的 `client.Timeout` 都从 `time.Now()` 取带单调读数的 deadline；Darwin 上 Go runtime 的单调源是 `mach_absolute_time`（`$(go env GOROOT)/src/runtime/sys_darwin_arm64.s:147`），而 macOS `CLOCK_UPTIME_RAW` 与之等价、`CLOCK_MONOTONIC` 在休眠时继续走（`man 3 clock_gettime`）。ai6 生产装配原把墙钟 `time.now_ms()`（`CLOCK_REALTIME`）注入 `LLMDeps.now`，休眠时长被算进 600s 整流预算。 | run `a1797165800406-5932-1` 现场：`pmset -g log` 23:21:32 进入 Maintenance Sleep（与最后一条 `llm_call B` trace 同秒），23:36:52 / 23:53:31 DarkWake；`events.jsonl` 的失败时刻 23:54:42 在唤醒窗口。预算归零后错误序列正是 `LLM retry 1/1 (timeout)` → `Error("timeout","total timeout")`。修复把生产 `now_fn` 换成休眠停走的 `time.uptime_ms()`（macOS `CLOCK_UPTIME_RAW`，Linux `CLOCK_MONOTONIC`），数组默认 `chunk=120000,total=600000` 与 L1 假时钟注入都不变；这是恢复原版计时语义，不是新偏离。无法用 L1/L2 假时钟模拟 macOS 休眠，故本向量只能靠真机唤醒后 turn 不再因墙钟跳变而 `total timeout` 复验；门禁只保证既有超时语义未被破坏。 |



| `ctl/session-id` | 原版锚点：`pkg/agent/llm_stream.go:95` `llmCtxParams.SessionID = config.GetSessionID()`、`pkg/agent/loop.go:43` `GetSessionID func() string`、`subcommand/run/run.go:348` `sp.sessionID = sessionID`（connectACP 每run 一个稳定ID，初始与后续prompt 共用）。P7-T3 真端点E2E：`x-opencode-session` 缺失导致`Request is missing x-opencode-session`。设计推导：ai6 由ctl/serve 在启动时按run id + createdAt 生成非空sessionId，server 持有并复用于所有prompt；不同run 的id/createdAt 不同，因此互不串。| 两个fake run 各自经`serve.start_with_agent` 发初始prompt、经server `prompt` 请求发后续prompt；断言每次run 两条Prompt 的sessionId 非空且相等，两个run 之间不相等。 A2 就地更新：base 从 `~/.ai6` 切到 `~/.ai`，fixture/期望路径随新 base 改变，行为断言不变。 |


## P8 —API key 解析（auth-first / env 回退）

| 向量ID | 来源与理由| 归一化|
| --- | --- | --- |
| `auth/string-entry` | 原版锚点`pkg/config/auth.go` `ResolveAPIKeyWithProxy`：默认auth-first，`resolveAPIKeyFromAuth` 支持纯字符串entry；P8 AC1(a)。此向量同时让provider 专属env 存在，确保auth 默认优先。| `sort:fields`, `trim:trailing`；断言`auth.resolve` 返回字符串。|
| `auth/object-entry` | 原版`resolveAPIKeyFromAuth` 对AuthEntry 依次取`apiKey`/`key`/`token`；P8 AC1(b)。| 同上。|
| `auth/key-over-token` | 同上（无apiKey 时`key` 优先于`token`）；P8 AC1(b) 优先级。| 同上。|
| `auth/case-insensitive` | 原版`strings.ToLower(strings.TrimSpace(provider))` 与遍历raw map 的`strings.EqualFold`；P8 AC1(c)。| 同上。|
| `auth/missing-file` | 原版缺文件时`resolveAPIKeyFromAuth` 返回空值+ path，最终报错`set ... or add <authPath>`；P8 AC1(d)：错误含provider/path，不含key 值。| 同上；断言完整错误信息。|
| `auth/missing-provider` | 原版raw map 中找不到provider entry 时返回空值+ path，最终报同一类缺key 错误；P8 AC1(d)。| 同上。|
| `auth/env-source` | 原版`AI_API_KEY_SOURCE=env` 时env 优先于auth.json；P8 AC1(e)。| 同上。|
| `auth/env-fallback` | 原版`envVar = strings.ToUpper(provider)+"_API_KEY"` 回退；P8 约束「保留provider 专属环境变量」。| 同上。|
| `auth/ai-api-key-compat` | 偏离原版：ai6 旧实现从`AI_API_KEY` 取key，fake 测试依赖它；保留为provider 专属env 之后的回退，不破坏既有测试注入方式。| 同上。|

前几轮P7「真端点E2E」的harness（`/tmp/p7t4_e2e.sh:290`）自行读取`~/.ai/auth.json` 并`export AI_API_KEY`，补出了用户真实shell 中不存在的变量，从而掩盖了CLI 只从环境变量取key 的缺陷（与P7-T3 sessionId 同构的测试替身缺陷）。P8 的E2E 禁用所有key 环境变量导出，key 只能来自隔离HOME 软链的真实auth.json。
## ACP-0 —ACP 协议向量（R10.x，docs/modules/10-acp.md）

本段由ACP-0 追加：下列21 行为可执行向量（`tests/acp_test.ta` 由ACP-1 创建），随后7 行为**有意偏离声明**（`向量文件` 列为`—`，不计入向量数）。锚点来自只读探索报告`.pge/explore/acp-{core,tests,lifecycle,ai6-integration}.md`；原版e2e 用例带`e2e` build tag，未进入基线`go test` 运行，凡引用处均注明。

| 向量ID | 来源类型| 来源锚点| 归一化| 向量文件| 备注|
|---|---|---|---|---|---|
| `acp/ndjson-frame` | 原项目实测| `pkg/protocol/acp.go:206-229` 读循环、`:814-824` `writeMessage`；`pkg/transport/stdio.go:27-29,47-56`（4MB/16MB 行缓冲、mutex 写、追加`\n`）；`docs/design/rpc-protocol.md` Framing；枚举见`.pge/explore/acp-tests.md` 测试2/4 | `trim:trailing` | `tests/acp_test.ta` | 一行一条JSON-RPC 2.0；ai6 的fd 0/1 适配在`src/transport_stdio.ta`（`src/acp_io.ta` 仅为薄兼容委托） |
| `acp/stdout-only-jsonrpc` | 设计推导/ 用户验收场景| `subcommand/acp/acp.go:29-30,42-46`（启动错误写stderr，因stdout 是ACP 信道）；`.pge/explore/acp-lifecycle.md` “ai acp frontend”；AionUi 以piped stdio 驱动（`.pge/explore/aionui-acp-transport.md`）| `sort:fields`, `trim:trailing` | `tests/acp_test.ta` | 任何stdout 日志都会破坏帧；非原版单测直接断言，属AionUi 驱动推导|
| `acp/envelope-notification` | 原项目实测| `pkg/protocol/acp.go:70-101`（`acpRequest.isNotification`、响应/通知结构）、`:218-229`；`pkg/protocol/acp_test.go:190-227`（cancel notification 无输出，坏jsonrpc）| `sort:fields` | `tests/acp_test.ta` | request 回显id；notification 无响应|
| `acp/dispatch-six` | 原项目实测| `pkg/protocol/acp.go:231-253` dispatch switch（含`:243-248` 三个别名）；`.pge/spec-acp.md` §2 方法清单；`.pge/explore/acp-core.md` “Full list of ACP methods handled”| `sort:fields`, `replace:sessionId` | `tests/acp_test.ta` | 6 方法恰好可路由；`fs/read_text_file` 未在switch 内|
| `acp/initialize` | 原项目实测| `pkg/protocol/acp.go:54-55,255-269`；`pkg/protocol/acp_test.go:98-133`（基线`TestACPInitialize` PASS，见`explore/acp-tests.md` 测试2）| `sort:fields` | `tests/acp_test.ta` | 客户端传`protocolVersion:99` 也必须回1；两项capability 为true |
| `acp/session-new` | 原项目实测| `pkg/protocol/acp.go:272-302`；`pkg/protocol/acp_config.go:12-56` catalog；`pkg/protocol/acp_test.go:135-187`；`pkg/protocol/acp_config_test.go:57-112`（测试3/16）| `sort:fields`, `replace:sessionId` | `tests/acp_test.ta` | 三拼写catalog 字节一致；结果之后立刻`available_commands_update`；`cwd`/`mcpServers` 原版接受但忽略|
| `acp/busy-watch-replay` | 规格推导 | 运行中观察当前 agent 的回放需求 | 无 | `tests/acp_server_test.ta#run_busy_watch_replay`、`tests/acp_smoke.sh` | 当前 session 忙时允许只读回放，不水合或切换 agent；其他 session 仍拒绝。此为对原版 busy-load 守卫的有意偏离。 |
| `acp/session-load-validate` | 原项目实测| `pkg/protocol/acp.go:310-339`（空id `-32602`、in-flight `-32600`、load 失败`-32602`）；`pkg/protocol/acp_test.go:234-290`（测试5 前半）| `sort:fields` | `tests/acp_test.ta` | 原版只对load 做busy 保护，不额外保护并发第二个prompt |
| `acp/session-load-replay` | 原项目实测| `pkg/protocol/acp.go:343-417` `replayHistory`、`:419-443` `sendReplayText`；`pkg/protocol/acp_test.go:292-372,378-437`（测试5/6，固定6 条update 顺序）| `sort:fields`, `replace:sessionId` | `tests/acp_test.ta` | 中断的tool call 由原版force-close 为completed；末条响应`stopReason:"end_turn"` 是原版本地约定|
| `acp/session-prompt-validate` | 原项目实测| `pkg/protocol/acp.go:445-462`；`pkg/protocol/acp_test.go:136-187`（bogus sessionId / 全空白文本→`-32602`）| `sort:fields` | `tests/acp_test.ta` | 校验失败时无`user_message_chunk` |
| `acp/prompt-deferred` | 原项目实测| `pkg/protocol/acp.go:483-507,760-789`；`pkg/protocol/acp_test.go` stopReason 常量`:23-29`；`pkg/protocol/acp_extension_test.go:128-180`（`EventAgentEnd` 清pending 并回响应，测试15）| `sort:fields` | `tests/acp_test.ta` | 响应只在`agent_end` 发；stopReason 集合仅`end_turn`/`cancelled` |
| `acp/cancel` | 原项目实测| `pkg/protocol/acp.go:627-638,760-789`；`pkg/protocol/acp_test.go:190-227`（notification 无响应）；`.pge/explore/acp-lifecycle.md` “Cancel sets flag + Abort()”| `sort:fields` | `tests/acp_test.ta` | cancel 本身不回消息；在途prompt 仍收到`cancelled` 响应|
| `acp/streaming-behavior` | 原项目实测 | `pkg/app/rpc_app.go:350-432` `handlePrompt`（`reject` / `invalid streamingBehavior` 逐字错误、缺省回落 busyMode）、`pkg/protocol/acp.go:502`（ACP 恒传空）；R5 原版实测 | `sort:fields` | `tests/acp_server_test.ta` | busy 时按 `streamingBehavior` 分流：`steer` cancel 并将请求放队首待收尾后启动，`reject`/非法值回 JSON-RPC error，空值取 `/set busy-mode` |

| `acp/set-config-option` | 原项目实测| `pkg/protocol/acp.go:243-248` 别名；`pkg/protocol/acp_config.go:59-128` catalog 与宽松解析；`pkg/protocol/acp_test.go` 无此用例，`pkg/protocol/acp_config_test.go:114-195`（测试17）、`acp_config_internal_test.go:8-34`（测试18，基线正则未选中）| `sort:fields` | `tests/acp_test.ta` | 三个别名是非spec 的原版防御实现，ai6 照做；未知id/value →`-32602` |
| `acp/error-codes` | 原项目实测| `pkg/protocol/acp.go:57-62,218-225,250-252,277-279`；`pkg/protocol/acp_test.go:23-29,190-227`；`.pge/explore/acp-tests.md` 测试3/4/11 与“Consolidated Behavioral Vectors”| `sort:fields` | `tests/acp_test.ta` | 解析错误归`-32600`；断言不出现`-32700` |
| `acp/update-standard` | 原项目实测| `pkg/protocol/acp.go:109-129,648-721,794-800`；`.pge/explore/acp-core.md` “Standard variants actually emitted”表；`pkg/protocol/acp_schema_internal_test.go:47-76`（测试13）| `sort:fields`, `replace:sessionId` | `tests/acp_test.ta` | 7 个变体逐项断言payload 字段；`config_option_update` 不在其中|
| `acp/update-extensions` | 原项目实测| `pkg/protocol/acp.go:723-758,780`；`pkg/protocol/acp_extension_test.go:1-9,77-180`（测试14/15，明确NON-schema-conformant）；`.pge/explore/acp-core.md` 扩展表| `sort:fields` | `tests/acp_test.ta` | 6 个`_` 变体数据在`_meta`；官方schema 不约束|
| `acp/event-mapping` | 原项目实测| `pkg/protocol/acp.go:648-792` `emit()` 11 条映射；`pkg/agent/event.go:56-76`；`pkg/protocol/acp_schema_internal_test.go:47-76`；`.pge/explore/acp-core.md` 事件映射表| `sort:fields` | `tests/acp_test.ta` | `agent_start`/`turn_start`/`turn_end`/`message_start` 等内部事件不外发|
| `acp/update-order` | 原项目实测| `pkg/protocol/acp.go:490-496`（user echo）、`:687-721`（tool_call 批次）、`:760-789`（`_turn_end` 先于响应）；`pkg/protocol/acp_test.go:292-318`；`pkg/protocol/acp_compact_echo_test.go:33-100`（测试24，严格顺序）| `sort:fields` | `tests/acp_test.ta` | `/compact` 的echo + start 必须早于handler 完成，不能合并成单批|
| `acp/slash-command` | 原项目实测 | `pkg/protocol/acp.go:445-547`（allow-list + matchACPCommand：先判 TrimSpace 后是否以 `/` 开头；仅不以 `/` 开头才回退最后一行；skill/未知/裸 / 落回普通 prompt；dispatch 失败 chunk + error）；orchestrator 实测 `/nonexistent\n/help` 不回退末行；`pkg/protocol/acp_test.go:547-690`（测试8/9/10：同步chunk + end_turn、失败chunk + error）；`docs/design/rpc-protocol.md` | `sort:fields` | `tests/acp_test.ta` | 实测 `/nonexistent`、裸 `/`、`/MODEL` 落回 LLM；`/skill:*` 走正常 agent 路径展开；命令 chunk 必须是无 `id` 的 notification |
| `acp/eof-shutdown` | 设计推导/ 用户验收场景| `subcommand/run/run.go:122-161` `StdioServe`/`newEOFConn`（`eofConn.onEOF` 只触发一次）；`pkg/e2e/acp_run_registration_test.go:78-97`（测试26，e2e build tag，**未进基线运行**）；AionUi spawn 关闭stdin 即结束agent | `trim:trailing` | `tests/acp_test.ta` | L1 用fake `Conn.read_line()` 返回EOF；L3 真进程退出由ACP-4 验|
| `acp/injected-io` | 设计推导| `pkg/protocol/runtime.go:11-40`（`Conn` + `Runtime` 注入面）；`.pge/explore/acp-core.md` “Architecture Constraints”；AGENTS.md actor 模型；`.pge/spec-acp.md` §4 | —| `tests/acp_test.ta` | 静态断言与fake-only 测试；agent 侧零IO 副作用|
| `acp/structured-conformance` | 设计推导/ 原项目实测| 原版`pkg/protocol/acp_schema_test.go:56-100`、`acp_schema_internal_test.go:47-76`、`acp_extension_test.go:1-9`；`.pge/spec-acp.md` §3；`.pge/explore/acp-core.md` “Declared in schema/docs but NOT emitted”| `sort:fields` | `tests/acp_test.ta` | 结构化断言替代jsonschema；`_` 扩展豁免，且不得凭空生成`plan`/`config_option_update` |

### 有意偏离声明（不计入21 条向量）

| 向量ID | 来源类型| 来源锚点| 归一化| 向量文件| 备注|
|---|---|---|---|---|---|
| `acp/deviation/protocol-version` | 设计推导/ 原项目实测| `pkg/protocol/acp.go:54-55,255-259`；schema `testdata/acp_schema_v1.json:2403-2409`（uint16 版本）；`.pge/explore/acp-core.md` §3 | —| —| 规范允许协商，原版忽略客户端版本；ai6 固定返回整数`1`，不做版本字符串或协商|
| `acp/deviation/no-32700` | 原项目实测| `pkg/protocol/acp.go:57-62,218-225`；`pkg/protocol/acp_test.go:198-199,220-226`；`.pge/explore/acp-core.md` “Gotchas”| —| —| JSON-RPC 规范常用`-32700` parse error；原版把格式错误/坏`jsonrpc` 归`-32600`，ai6 跟随原版，不实现`-32700` |
| `acp/deviation/no-jsonschema` | 设计推导| 原版conformance：`pkg/protocol/acp_schema_test.go:56-79`、`acp_schema_internal_test.go:47-76`、内嵌5749 行`testdata/acp_schema_v1.json`；`.pge/spec-acp.md` §3 | —| —| TinyActor 无JSON Schema validator；ai6 用字段/类型/枚举/错误码的结构化断言替代，**不得声称schema-validated**；`_` 扩展同样豁免|
| `acp/deviation/declared-not-emitted` | 原项目实测| `.pge/explore/acp-core.md` “Declared in schema/docs but NOT emitted”；`docs/plan-acp-transport.md` 事件表（声称model switch 发`config_option_update`）；`pkg/protocol/acp_config.go:88`（实际只在result 回catalog）| —| —| `plan` / `config_option_update` / `current_mode_update` / `session_info_update` 只有schema/doc 声明，原版代码从不emit；ai6 不实现，不把doc-vs-code gap 当等价|
| `acp/deviation/stdio-only` | 用户验收场景/ 设计推导| `.pge/explore/aionui-acp-transport.md`、`aionui-providers.md`（aioncore 用piped stdio + LinesCodec spawn ACP agent，无HTTP ACP transport）；`docs/design/rpc-protocol.md`（原版stdio + Unix socket 两种）| —| —| 原版两种transport，ai6 本轮只做`ai acp` stdio；不实现Unix-socket ACP / TCP ACP / HTTP ACP（AionUi 驱动）|
| `acp/deviation/no-acpclient-markers` | 设计推导| `pkg/protocol/acp_client.go:41-46`（`_session_load_end` / `_request_error` 是客户端内部标记，从不上线）；`.pge/explore/acp-tests.md` 测试20-23 | —| —| ai6 不实现Go `ACPClient` 等价物（ctl 是自有协议，AionUi 是外部客户端）；这两个client-only 标记不在ai6 wire 行为内|
| `acp/deviation/load-local-conventions` | 原项目实测/ 设计推导| `pkg/protocol/acp.go:293-299`（catalog 三拼写）、`:345-347`（load 响应带`stopReason`）；`.pge/explore/acp-core.md` “Gotchas”| —| —| 二者偏离官方`LoadSessionResponse` 但原版确有实现；ai6 有意保留原版host-compat 约定，不是「新增规范行为」|
## ACP-4b —接线补齐与交付向量（任务ACP-4b）

本段由ACP-4b 追加：前4 条是`.pge/state.md` 「ACP Known Issues（交付前须处理）」要求补的来源锚点；第5 条是本任务发现的、无法在冻结的`modules/acp/protocol.ta` 内消除的显式偏离（见`tests/tmp/acp_replay_alignment_probe.ta` 的失败输出）。

| 向量ID | 来源类型| 来源锚点| 归一化| 向量文件| 备注|
|---|---|---|---|---|---|
| `acp/deviation/prompt-queue` | 原项目实测/ 设计推导| `/Users/genius/project/ai/pkg/protocol/acp.go:483-507`（原版`pendingPrompt` 单槽位直接覆盖）；`.pge/state.md` 「ACP Known Issues」第1 条；`docs/modules/06-agent.md` §3/§4（`agent/queue` 向量）| —| —| 有意偏离：ai6 把并发prompt 交给agent 外层队列按序执行（R5.10），不覆盖在途请求；原版「后到覆盖前到」语义未实现，不声称等价。ACP-2 Evaluator 已判非阻断，本轮按约定补记。|
| `acp/deviation/token-usage-size` | 原项目实测/ 设计推导| `/Users/genius/project/ai/pkg/protocol/acp.go:674-692`（`used=Usage.TotalTokens`、`size=app.ContextWindow()`）；`modules/agent/types.ta:26` `TokenUsage(input, output)`；`.pge/state.md` 「ACP Known Issues」第2 条| —| —| 有意偏离：ai6 的`TokenUsage` 无context-window seam，`modules/acp/server.ta:328` 只能映射`used=input+output`、`size=input+output`；这不是原版ContextWindow，真实端点未验证。|
| `acp/vector/4a-wiring` | 设计推导/ 任务书| `tests/acp_wiring_test.ta:1-8` 头注释（任务ACP-4a AC4a-1/AC4a-2 + `docs/modules/10-acp.md` §4/§7 + `docs/modules/06-agent.md` §3/§4）；`.pge/eval-acp-4a.md` AC4a-1/2（19 条断言，注错红测）| `sort:fields`, `replace:sessionId` | `tests/acp_wiring_test.ta` | 真实`agent_loop.run_turn` + fake LLM/工具；来源在4a 只写测试头注释，本轮按ACP-4a Evaluator 的跟进项统一登记。|
| `acp/vector/4b-l3` | 设计推导/ 用户验收场景| 任务ACP-4b AC4b-4 + `.pge/DELIVERY_RULES.md` §1-3 + `docs/modules/10-acp.md` §2/§7（真实fd L3 端口）；`docs/archive/tinyactor-rewrite-design.md` P0 Feature 9 场景1-5 | `sort:fields`, `replace:sessionId`, `replace:port` | `tests/acp_smoke.sh` | 36 条断言：真实`bin/ai acp` 进程 + stdio/UDS + 真实 agent_loop + 两个本地 fake LLM HTTP provider（隔离 HOME，无真实端点/凭据）；证据在`tests/tmp/acp_smoke/`。|
| `acp/deviation/replay-tool-order` | 原项目实测/ 任务书约束| `/Users/genius/project/ai/pkg/protocol/acp.go:365-411`（一次assistant 消息中先循环发全部`tool_call`，toolResult 消息随后发`tool_call_update`）；`modules/acp/protocol.ta:594` + `modules/acp/protocol.ta` 的`HistoryTool`（单条消息内pending/update 相邻，冻结文件不得改）；`modules/agent/loop.ta:388`（同一assistant 消息可含多个toolCalls）| —| `tests/acp_replay_test.ta`（单tool_call 等价断言）；`tests/tmp/acp_replay_alignment_probe.ta`（多tool_call 失败探针）| 有意偏离，仅影响「同一条assistant WAL 消息含>1 个tool call」的回放顺序：原版为全部pending 后全部update，ai6 为逐call 的pending+update 相邻。单call 与普通文本/thinking/悬空收尾严格等价；不改冻结的ACP-1 协议层，不声称多call 顺序等价。|

## Phase 4 —serve --model（R7.15）

| 向量ID | 来源类型| 来源锚点| 归一化| 向量文件| 备注|
|---|---|---|---|---|---|
| `ctl/serve-model` | 原项目实测/ 设计推导| `cmd/ai/usage.go:33,46`（`--model` flag，provider/id 语法）；`pkg/app/rpc_app.go:516` `ResolveModelOption`（provider/id 精确匹配，失败`unknown model: %s`，空值`empty model value`）；`docs/modules/07-ctl-subagent.md` R7.15 | `trim:trailing` | `tests/vectors/ctl/serve-model.json` | 纯解析向量（`src/main.ta` `resolve_model_value`）：解析成功id/provider、未知值错误文案、空值错误文案；serve 层接线（flag→SetAgentModel→首prompt 前生效）由向量+ L3 真模型smoke 覆盖。2026-12-12 修复：接线补 `deps.command_set_model`（与 ACP `set_config_option` 同构），斜杠命令侧 `/context` `/stats` 同步显示切换后的模型；L1 见 `tests/acp_replay_test.ta#run_serve_model_flag_sync`。 |
| `ctl/send-wait-output` | 原源码| `/Users/genius/project/ai/subcommand/send/send.go:99-165`（`sendAndWait`：`--wait` 流式打印事件；`--summary` 抑制事件、TurnEnd 后`finishSend` 打 trim 后的最终assistant 文本；:110 `currentText` + :137-139 仅累计assistant 文本）| `trim:trailing` | `tests/vectors/ctl/send-wait-output.json` | summary 恰打1 次累计文本、0 次事件行；默认模式每条update 行（含TurnEnd）NDJSON emit，与watch 默认输出同形（ai6 自洽约定，非原版tui 格式，见`docs/modules/07-ctl-subagent.md` R7.16）；两模式退出码0。L3 真模型smoke 复核。|
| `tools/output/truncate-utf8` | 原源码 + 回归| `/Users/genius/project/ai/pkg/truncate/truncate.go:60-105`（splitString 按 rune 迭代，UTF-8 boundary safety）；`pkg/truncate/estimate.go:5-23`（ceil(chars/4)）；E2E 实跑发现（2026-11-26 skill-discovery-path：WAL 中 0xe5 悬空字节紧邻截断 marker）| `trim:trailing` | `tests/vectors/tools/output/truncate-utf8.json` | 回归：字节预算截断会把多字节字符切成两半产生非法 UTF-8。修复=`modules/tools/exec.ta` rune_backoff（截断点回退到 s[n] 非续字节处）。断言 73 字节 prefix（回退 1 字节）+ `…14982 tokens truncated…`。|
| `tools/param-error-texts` | 原源码（E2E 实跑发现偏离）| `pkg/tools/read.go:104`、`grep.go:76`、`change_workspace.go:50`、`bash.go:117-119`、`write.go:55`、`edit.go:61/66/74` | — | — | 行为规则登记（无独立向量；错误文案在 L1 各工具向量中以具体 input 断言，L2 场景+E2E 覆盖）：ai6 原自拟文案已逐字改为原版。发现来源：E2E case file-read-answer 实跑，模型误发 `file_path`/`cmd` 参数名暴露文案差异。|

## fix-r1 — CLI/可观测层 P0 修复（第 1 轮）

| 向量ID | 来源类型 | 来源锚点 | 归一化 | 向量文件 | 备注 |
|---|---|---|---|---|---|
| `ctl/subcommand-help` | 原源码 + 实测 | `subcommand/*/*.go`（flag.NewFlagSet + -h/--help → stdout usage/exit 0）；原版 `cmd/ai/usage.go:6-101`（顶层 usage 逐条列 Subcommands + flags 分组）；`docs/archive/e2e-findings.md` F-GS1-1 | `trim:trailing` | `tests/vectors/ctl/subcommand-help.json` | 子命令 usage 含命令名/flag/默认值，`history` 也在 commands 表内且其文本唯一来源是 `modules/ctl/flags.ta#history_usage`（`ai history --help`、无 action、未知 action 共用）；**顶层 usage**（`ai --help` / `-h` / 裸 `ai` / 未知命令）逐条列出全部子命令 + 一行摘要并以 `per-command usage: ai <command> --help` 指路，由向量 `root_needles` 断言——修复起因：旧顶层文本漏了 `history`，agent 读 help 后误判该命令不存在。dispatch 拦截 help 且不调用命令 handler，L1 fake 观察无 listen/id-file 写。 |
| `ctl/id-resolution` | 原源码 + 实测 | `subcommand/helpers/helpers.go:37-57`（精确→前缀→`no running run found matching`）；`subcommand/kill/kill.go:20-21`（`--force`）；`docs/archive/e2e-findings.md` F-GS1-3/F-GS1-11 | `trim:trailing` | `tests/vectors/ctl/id-resolution.json` | 显式 id-file 注册副本 + registry 解析（歧义/0 命中/双给）；kill --force 快杀路径。 |
| `ctl/timeout-semantics` | 原源码 + 实测 | `subcommand/send/send.go:24,101-147`（4m/0 unlimited/STILL IN FLIGHT）；`subcommand/run/watch_model.go:413`（10m）；`docs/archive/e2e-findings.md` F-GS1-4 | `trim:trailing` | `tests/vectors/ctl/timeout-semantics.json` | 默认 4m/10m、duration 解析、0=不限、超时 stderr 文案、断线重连从 lastSeq+1 续传。 |
| `trace/per-run-isolation` | 规格推导 + 实测 | `docs/modules/08-trace.md` §4「多 run 各自写自己的 `~/.ai6/runs/<id>/trace.jsonl`；无共享文件」+ R8.1/R8.5；`docs/archive/e2e-findings.md` F-GS1-13 | — | `tests/vectors/trace/per-run-isolation.json` | 两个 trace actor 分别写自己的目录；同 run 两次 flush 保留全部事件；Perfetto 也按 run 隔离。 |
| `ctl/serve-stale-view` | 实测 + 原源码（B2 更新） | 用户机器实测：`registry.json` 中 running 条目 PID 已死；原版无并发闸门（见 `ctl/no-run-limit`） | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/serve-stale-view.json` | 只读视图把 PID 已死的 running 标 stale，缓存/status.json 不被改写；新 run 正常启动。旧「serve 启动时收敛并释放槽」语义已撤销。 |
| `ctl/registry-concurrent-merge` | 实测 | 实测（orchestrator 并发 serve 复现）：两个 serve 整文件读改写 registry.json 丢条目 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/registry-concurrent-merge.json` | 两个 run 各自写 status.json；终态 registry 并集两条都在、status 均 running。 |
| `ctl/registry-lost-entry-reachable` | 用户验收场景（R2 更正） | registry 丢条目但进程活着时，run 必须能被 ls 看见并被 kill 定位；daemon 语义下不能运维失明 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/registry-lost-entry-reachable.json` | registry.json 为空但 runs/<id>/id.json+status.json 存在：ls 列出该 run，--id 解析成功，kill 收尾后状态 stopped。 A2 就地更新：base 从 `~/.ai6` 切到 `~/.ai`，fixture/期望路径随新 base 改变，行为断言不变。 |
| `ctl/serve-unknown-pid-view` | 实测 + 原源码（B2 更新） | 用户机器实测：缺 run.json/pid 时无法确认死亡；原版无并发闸门（见 `ctl/no-run-limit`） | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/serve-unknown-pid-view.json` | 只有 PID 可确认死亡才在只读视图标 stale；未知 PID 保持 running 且缓存不被改写；新 run 正常启动。旧「占槽」语义已撤销。 |

| `tools/bash/timeout-string` | 实测 | 实测（orchestrator 真 CLI 复现 F-R1-reg-1）：WAL `argumentsJson` 里 `"timeout":"2"`；原实现只认 JSON int，落到 ctx 默认 120s，请求超时未生效 | `trim:trailing` | `tests/vectors/tools/bash/timeout-string.json` | 字符串数字 `"2"` 必须解析为 `ProcCall.timeoutSec=2`；整数语义沿用 `tools/bash/timeout`。 |
| `tools/bash/timeout-clamp` | 原源码 | `pkg/tools/bash.go:211-223`（请求值 > 14400s 时 clamp 到 4h 并输出警告，文案允许中文） | `trim:trailing` | `tests/vectors/tools/bash/timeout-clamp.json` | 请求 20000s → `ProcCall.timeoutSec=14400` 且输出含 clamp 警告；0=不限时由执行层向量覆盖。 |
| `deps/run-id-unique` | 实测 | 实测（orchestrator 并发 serve 复现）：同毫秒启动两个 serve 原 run id 相同 | `trim:trailing` | `tests/vectors/deps/run-id-unique.json` | 同 now_ms、不同 pid 与序号生成唯一 id。 |
| `deps/kill-stderr-redirect` | 实测 | 实测（orchestrator P2）：stale 清理时 `/bin/kill -TERM` 与探活 `/bin/kill -0` 的 `No such process` 原文都泄漏到 CLI stderr | `trim:trailing` | `tests/vectors/deps/kill-stderr-redirect.json` | kill argv 与 alive argv 末尾都带 `2>/dev/null`。 |
| `deps/bash-timeout-no-output` | 实测 | 实测（orchestrator 真 CLI 复现 F-R1-reg-1）：无输出 + timeout=2 必须等待约 2s 后进程组 kill；nil（暂无数据）不得当 EOF | `trim:trailing` | `tests/vectors/deps/bash-timeout-no-output.json` | 真进程：timed_out=true、stdout 为空、耗时 ≥1800ms、孙进程未写 marker。 |
| `deps/bash-timeout-partial-hang` | 实测 | 实测（orchestrator 真 CLI 复现 F-R1-reg-1）：先输出后挂住 + timeout=2，保留 partial 并超时 kill | `trim:trailing` | `tests/vectors/deps/bash-timeout-partial-hang.json` | 真进程：timed_out=true、partial stdout 保留、耗时 ≥1800ms。 |
| `deps/bash-timeout-process-group` | 原源码 + 实测 | `pkg/tools/bash.go:211-260`（timeout 秒数、0=不限时、Setpgid + kill(-pgid,SIGKILL)）；`docs/archive/e2e-findings.md` F-GS1-2；tinyactor `docs/ux-log.md` §19 | `trim:trailing` | `tests/vectors/deps/bash-timeout-process-group.json` | 真进程执行 1s 超时：timedOut=true、非零退出、保留 partial stdout、2s 后孙进程未写 marker（证明整组 kill）；timeout=0 立即正常返回。 |
| `session/wal/explicit-ts` | 实测 | 实测（orchestrator R2 问题1）：assistant(toolCalls) 条目在工具完成后才写 WAL，但 ts 必须是工具回合开始时刻；否则 seq2→seq3 只有 2ms，无法证明工具真的等待 2s | `sort:fields` | `tests/vectors/session/wal/explicit-ts.json` | 显式 ts 的 append 原样落盘；未提供 ts 的 append 仍回退注入 now()。 |


## fix-r3 — 斜杠命令面 parity + system-prompt + find_skill(name)

| `tools/find-skill/name-param` | 原源码 + 技能文档契约 | `/Users/genius/project/ai/pkg/tools/find_skill.go:102-176,315-327`；`~/.ai/skills/*/SKILL.md` 的 `find_skill(name="X", load=true)` 用法 | `trim:trailing` | `tests/vectors/tools/find-skill/name-param.json` | `name` 精确命中（可单独搜索、可与 `load` 组合返回全文），`query` 搜索保留；两者缺省按 P13 报 `query parameter is required`（旧文案 `query or name parameter is required` 为非等价偏离，已撤销；旧向量输入保留，排序/文案断言由 `tools/find-skill/rank` 取代）。 |
| `ctl/system-prompt` | 原源码 | `/Users/genius/project/ai/subcommand/helpers/helpers.go:12-35`（ParseSystemPrompt：@file/空路径/64KB 截断+warn）；`pkg/app/rpc_helpers.go:13-20`（--system-prompt 覆盖 role 与内建 prompt） | `trim:trailing` | `tests/vectors/ctl/system-prompt.json` | 纯解析由 `modules/ctl/flags.ta` 完成；文件读取经闭包注入，真实装配只在 `src/deps.ta` 调用 `file.read`。 |
| `ctl/send-command-error` | 原源码 | `/Users/genius/project/ai/pkg/protocol/acp.go:552-566`（dispatchACPCommand 失败时先发 `agent_message_chunk` 文本 `/<name> failed: <err>`，再发 JSON-RPC error；客户端以失败退出） | `trim:trailing` | `tests/vectors/ctl/send-command-error.json` | 错误文本经 update 回放逐行打印；prompt 请求的 `error` 帧让 `send --wait` 立即 exit 1，不等 TurnEnd timeout。 |
| `ctl/send-replayed-turnend` | L3 回归 | `subcommand/send/send.go:115-146`（`sendAndWait` 用 `PromptAsync` 后只消费本次 prompt 的 update，从不回放历史）；`src/main.ta:157` subscription_from 无 --session 恒为 1；`tests/daily_smoke.sh` STEP 4（第二个 prompt 的 `SECOND-TURN-DONE`） | `trim:trailing` | `tests/vectors/ctl/send-replayed-turnend.json` | send 的 subscribe 带 `liveOnly=true`，只登记订阅者不回放；历史 TextDelta/TurnEnd 既不打印也不置 done，只有本次新 TurnEnd 才置 done/reason/exit 0；smoke 失败时保留 WORK 并打印路径供举证。 |
| `ctl/send-command-replay` | 原版实测 | `/tmp/a10-orig-golden.txt`（斜杠命令无 `_turn_end`，send 打印输出后等 timeout 才退出）；`subcommand/send/send.go:99-165`（sendAndWait 流式打印） | `trim:trailing` | `tests/vectors/ctl/send-command-replay.json` | 命令的 TextDelta 行无论经回放还是 liveOnly 订阅实时推送，都逐行打印；无 TurnEnd 时 waiter 保持 pending（真实 CLI 到 `--timeout` 才 exit 2）。 |

| 向量ID | 来源类型 | 来源锚点 | 归一化 | 向量文件 | 备注 |
|---|---|---|---|---|---|
| `acp/slash-last-line-conditions` | 原源码 + 实测 | `/Users/genius/project/ai/pkg/protocol/acp.go:515-547`（matchACPCommand 条件回退）；orchestrator 实测 `/nonexistent\n/help` 落回普通 prompt | — | `tests/acp_wiring_test.ta` | 首行以 `/` 开头时用整条消息解析，不回退末行；仅首行不以 `/` 开头时才取最后一行。 |
| `acp/skill-prompt-expansion` | 原源码 | `/Users/genius/project/ai/pkg/protocol/acp.go:515-547`（`/skill:*` 不是 ACP 命令，落回 prompt）；`pkg/app/rpc_app.go:362-380`（技能展开成全文后驱动 turn） | — | `tests/acp_wiring_test.ta` | `main.acp_prompt_text` 在普通 prompt 路径把 `/skill:<name>` 展开为技能全文；非 skill 文本原样。 |
| `deps/model-keys` | 原源码 + R5 任务 5 | `/Users/genius/project/ai/pkg/app/rpc_config_handlers.go:482-520,139-167`；`pkg/config/model_helpers.go:76-84`；`pkg/app/render.go:596-600`（`name` 缺失回落 id）；用户 R3 追加要求 6 实测 | `trim:trailing` | `tests/vectors/deps/model-keys.json` | `/model` 列表与整数索引都基于「可解析 API key」的过滤后列表；越界/空 provider/id/未知 selector 文案逐字对齐；R5 追加断言显示名取 `models.json` 的 `name`。 |
| `deps/model-no-keys` | 原源码 + 用户 R3 追加要求 6 | `/Users/genius/project/ai/pkg/app/rpc_config_handlers.go:139-167`（过滤后为空返回 `no models available`）；`pkg/config/model_helpers.go:76-84` | `trim:trailing` | `tests/vectors/deps/model-no-keys.json` | 全部模型都无 key 时列表为空，数字下标与 selector 都返回 `no models available`，不得泄露 key 内容。 |
| `deps/context-stats` | 原源码 + 用户 R3 校正 4 | `pkg/context/token_estimation.go`（字符串长度估算）＋ ai6 `modules/context/budget.ta`；WAL `toolCalls` / role=tool / compact 条目 | — | `tests/deps_test.ta` | `/context` 的 tokensUsed/System prompt/System tools/Messages 用真实估算；Tools 与 Compactions 从 WAL 统计，禁止硬编码 0。 |
| `agent/llm-request-trace/events` | 原源码 | `/Users/genius/project/ai/pkg/traceevent/config.go:241-282`（defaultEnabledEvents 含 `llm_request_json`）；`pkg/llm/client.go:157`（请求打点） | `drop:ts`, `sort:fields` | `tests/vectors/scenarios/*.json` | scenario 的 trace_labels 期望包含 `llm_request_json`，位于 `turn|B` 之后、首个 `TextDelta` 之前（多轮每轮一行）；body 在 tests/scenarios_test.ta 里归一化为 `<request-body>`（#469 后字段名为 `json`）——请求编码正确性归 `tests/llm_test.ta` 的 request-encoding 向量，scenarios 只断言事件序列；不得删除事件来让向量变绿。 |
| `agent/llm-request-trace` | 用户 R3 硬要求 | R3 附加项 A/B 验收（system prompt 逐字可证；`/skill:<name>` 技能全文进上下文）；原版 `llm_request_json` 观测形状 | `drop:ts`, `sort:fields` | `tests/vectors/agent/llm-request-trace.json` | agent 在每次 LLM stream 前发出 `llm_request_json` trace 事件，`fields.body` 是 providers 编码后的请求 JSON；断言逐字含 system 与技能全文；#469 起字段名改为原版 `json`/`bytes`（`actor_pid` 保留 ai6 扩展）。 |
| `deps/model-info` | 原版实测金标准 + R5 任务 5 | `/tmp/a10-orig-golden.txt`（`/model` 行形如 `N: provider/id - Name [current]`）；`/Users/genius/project/ai/pkg/config/models.go` 的 `name` 字段、`pkg/app/render.go:596-600`；R5 任务 5 要求显示 `name`，缺失回落 id（原向量断言 id 是 config.Model 未保留 name 时的旧行为） | — | `tests/deps_test.ta` | `cmd_model_info` 生成的 `ref` 必须是 `provider/id`，显示名用 models.json 的 `name`，缺失回落 id。 |
| `commands/discovery-readonly` | 原源码 + 原版实测金标准 | `/Users/genius/project/ai/pkg/app/rpc_help_handlers.go:88-125`；`rpc_config_handlers.go:549-613`；`rpc_session_handlers.go:441-465`；`rpc_message_handlers.go:158-170`；`pkg/app/render.go:433-466,556-604,706-733`；`rpc_app.go:358-390`；`/tmp/a10-orig-golden.txt`（原版实测 6 条命令完整输出） | `trim:trailing` | `tests/vectors/commands/discovery-readonly.json` | 命令目录含完整 21 条 slash 命令描述；`/help` 只列 slash 命令，`/skills` 是完整 availableCommands：先每条技能 `[slash] /skill:<name> - <desc>`，后 21 条真实命令；`/session` 18 字段按金标准顺序；`/context` 含 Context Usage/Session Stats/Cost/Context window/Session total；breakdown 行一位小数，messagesTokens 从 active window 派生（`pkg/app/render.go:305-341`）；实测未知 `/xxx`、裸 `/` 落回普通 prompt（LLM）；命令 handler 失败文案 `/<name> failed: <err>`。 |
| `commands/state-changes` | 原源码 | `/Users/genius/project/ai/pkg/app/rpc_config_handlers.go:403-480,482-518,519-545`（`/set` 子键面、`/model`、`/toggle`、`/show`）；`rpc_session_handlers.go:441-465`（`/new`、`/resume`）；`rpc_message_handlers.go:162`（`/compact`）；`pkg/app/render.go:487-545`（设置/模型输出）；W6-F3c 三态锚点 `rpc_message_handlers.go:17-30,37-111`、`docs/design/context-management.md` §7 | `trim:trailing` | `tests/vectors/commands/state-changes.json` | 状态变更命令只经 `Effects` 闭包执行；Ok→Reply、Err→Fail，错误文案逐字对齐原版（如 `model index out of range`、`unknown setting: ...`）；真实实现只在 `src/deps.ta` 注入。本向量自身只断言 `catalog_names`/`available_last`；W6-F3c 的 `/compact` 三态具体回包/trace 在 `ctl/r5-slash-guards.json` 与 `deps_test.ta#f3c_*` 内联断言中。 |
| `commands/plan-branch` | 原源码 + 明确偏离 | `/Users/genius/project/ai/pkg/app/rpc_message_handlers.go:158-170`（`/export_html`）；`rpc_session_handlers.go:441-465`（`/rewind`、`/fork`）；`rpc_concurrency_handlers.go`（steer/follow-up/abort）；`rpc_app.go:358-390`（quit 关闭 run） | `trim:trailing` | `tests/vectors/commands/plan-branch.json` | 三模式与导出经 Effects 注入；ai6 会话模型无分支树，`/rewind`、`/fork` 明确报「不支持」而非静默成功（有意偏离，已记理由）。 |


## R4 技能发现 parity 与 /model 列对齐

| 向量ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `config/skill-discovery-nested` | 原源码 + 用户验收 | `/Users/genius/project/ai/pkg/skill/loader.go:165-235` `loadFromDir`（递归；隐藏/`node_modules` 跳过；顶层任意 `*.md`，嵌套仅 `SKILL.md`）；用户 R4 验收 4/6 | `sort:fields`, `trim:trailing` | `tests/vectors/config/skill-discovery-nested.json` | 同时断言嵌套两层技能 `patent-reader` 可发现、顶层 `flat.md` 算技能、隐藏与 `node_modules` 不算、嵌套 `notes.md` 不算。 |
| `config/skill-discovery-sources` | 原源码 + 用户验收 | `/Users/genius/project/ai/pkg/app/rpc_setup.go:440-445`（生产 SkillPaths 恒为 nil）+ `pkg/skill/loader.go:94-110`（user → project；legacy `.ai/skills` 诊断）；用户 R4 验收 3；#470 | `sort:fields`, `trim:trailing` | `tests/vectors/config/skill-discovery-sources.json` | `AI_CWD/.agents/skills` 生效；旧 `AI_CWD/.ai/skills` 不加载（fixture `/work/.ai/skills/legacy-one` 仍在，断言它不出现在 skills.names）；`AI_SKILL_PATHS` 指向的目录不再加载（原版生产不传 SkillPaths）。**偏离（登记）**：原版 loader.go:94-110 的 legacy `.ai/skills` WARN 在 ai6 删除——`cwd == $HOME` 时它是假阳性（`$HOME/.ai/skills` 正是 user 技能根），且每条命令都刷一行 stderr / 进 `<agent:skills>` 前缀；`warnings` 期望随之为空，`AI_LEGACY_SKILLS` env 键与 `deps.skill_warning` 前缀过滤一并移除（重名诊断仍只走 CLI stderr，见 `config/skill-discovery-collision`）。 |
| `config/skill-discovery-collision` | 原源码 + 用户验收 | `/Users/genius/project/ai/pkg/skill/loader.go:60-90`（同名冲突先到胜，后者产出 collision 诊断）；用户 R4 验收 5 | `sort:fields`, `trim:trailing` | `tests/vectors/config/skill-discovery-collision.json` | 断言 winner 来自优先来源且 loser 产生一条 `WARN skill ... duplicate name ...`；路径进入 `skills.paths` 以便区分来源。 |
| `config/skill-discovery-symlink` | 原源码 + 用户验收 | `/Users/genius/project/ai/pkg/skill/loader.go:60-90`（`EvalSymlinks` 去重，重复静默跳过）；用户 R4 验收 5 | `sort:fields`, `trim:trailing` | `tests/vectors/config/skill-discovery-symlink.json` | 通过注入的别名表模拟同一真实文件；重复项静默跳过，不产生 collision warning。 |
| `config/skill-discovery-explicit-path-ignored` | 原源码 + 有意删除 | `/Users/genius/project/ai/pkg/app/rpc_setup.go:440-445`（生产装配不传 SkillPaths）+ `pkg/skill/loader.go:94-110`（只有 user/project 两个来源）；#470 删除 ai6 自造的 `AI_SKILL_PATHS` | `sort:fields`, `trim:trailing` | `tests/vectors/config/skill-discovery-explicit-path-ignored.json` | 原 `config/skill-discovery-explicit-file` 向量（显式 `.md` 直接加载）撤销：该行为只在手工传 `SkillPaths` 时存在，原版生产不可达；现在断言即使设了 `AI_SKILL_PATHS`，单文件也不加载、无 warning。 |
| `commands/model-align` | 原源码 + 用户验收 | `/Users/genius/project/ai/pkg/app/render.go:585-604`（`fmt.Sprintf("%d: %-*s - %s%s", ...)`，`maxID` = 最长 `provider/id`，空 name 用 ID，current 行尾标记）；用户 R4 任务 2 | `trim:trailing` | `tests/vectors/commands/model-align.json` | 短 ref 与长 ref 的 fixture 断言 `-` 同列（`%-*s` 填充 15 空格 + 1 字面空格）；不改既有命令面断言。 |
## AI-HISTORY — `ai history` 已实现（W8 交付；原「deferred-by-design」登记解除）

| 项 | 内容 |
|---|---|
| 对应面 | 原版 `ai history <windows\|list\|read\|search>` 的会话检索 CLI |
| 原状态 | P0 deferred（原登记：不提供子命令、无等价实现；理由：session 新格式与旧历史不兼容）。原始登记见 git 历史（本节由 W8-5 改写）。 |
| 现状态 | **已实现**：W8-3a/W8-3b 读侧（windows 枚举、entry/window 寻址、归档页与快照读取、损坏快照 warn-跳过、发布门 G8.5）+ W8-4a/W8-4b CLI（四 action、flag 矩阵、列头/有界输出、JSON 形状，G8.4）。向量见下方 W8-1..W8-4 各节。 |
| 数据面 | ai6 自有 WAL：`messages.jsonl` + compaction 快照 + `compactions/archived_*.jsonl` 归档页。原版 CLI 只读前两者、**不索引归档页**（`pkg/session/history.go:214-288`）；「归档召回」是契约 I7 对 ai6 的规格要求，**不是原版等价能力**，不得写成与原版逐字等价。 |
| 保留的逐字不等价项 | ① H5 文案由 CLI 层拼装（数据层给结构化 `kind/hint`），文案为 ai6 措辞、语义同原版非逐字；② `ai history` 无/未知 action：stderr + usage 退出 2（对齐 ai6 CLI unknown 语义），原版缺 action 行为未逐字对齐；③ `ai history help`/`-h` 打印 usage 退出 0（来自共享 skill 口径，D5）；④ 寻址只读扫描 `runs/*/run.json`，不经 `registry.load()`（保 H1 只读导航）；⑤ `ai <badcmd>` 顶层 usage（`modules/ctl/flags.ta`）未加 history 行。明细见 W8-4a/W8-4b 节「有意偏离」。 |
| skill 兼容（D5 / G8.7） | 共享 `~/.ai/skills/session-history`（symlink → 原版仓库）**未做任何改动**；其 SKILL.md flag 矩阵与 ai6 CLI 逐字一致（windows/list/read/search 各自 flag + 全局 `--id/--session/--json`），既有 skill 无需改共享副本即可驱动 ai6；无接口差异需偏离登记（向量 `history-cli/flag-matrix`）。 |
| 验收影响 | PLAN A11 缺口闭合；契约 I7「压缩后旧消息可由 ai6 `ai history` 召回」闭环（`compact.ta` 的 summary 前指引不再指向不存在的命令）；W6-D8 澄清的两义保持：`context/compact/history-not-recalled` 只约束 LLM 请求体，与 CLI 召回不得混写。 |

## R5 — steering 三模式、/show 真实值、codex OAuth 与显示名

| 向量ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `auth/codex-access` | 原源码 + R5 原版实测 | `/Users/genius/project/ai/pkg/config/auth.go:43-46` → `pkg/config/auth_codex.go:11-16` → `pkg/auth/codex_oauth.go:393-460`（openai-codex 取 `entry.Access`）；F-GS9-3 | `sort:fields`, `trim:trailing` | `tests/vectors/auth/codex-access.json` | 未过期 OAuth 条目提供可用 API key。 |
| `auth/codex-no-access` | 原源码 + R5 原版实测 | 同上（无 `access` 时无法解析 key）；F-GS9-3 | `sort:fields`, `trim:trailing` | `tests/vectors/auth/codex-no-access.json` | 缺 `access` 与缺其他字段同等报错，不静默丢模型。 |
| `auth/codex-expired` | 用户验收场景 + 有意偏离 | R5 任务 4「过期 token 至少明确错误」；原版自动 refresh（同源码）本轮不实现 | `sort:fields`, `trim:trailing` | `tests/vectors/auth/codex-expired.json` | 有意偏离：只报错不自动 refresh；`AI6_NOW_MS` 是 ai6 注入式时钟，用于 L1 可重复断言。 |
| `config/model-display-name` | 原源码 + R5 原版实测 | `/Users/genius/project/ai/pkg/config/models.go`（`name` 字段）；`pkg/app/render.go:596-600`；F-GS9-2 | `sort:fields`, `trim:trailing` | `tests/vectors/config/model-display-name.json` | `Model.name` 来自 models.json，缺失回落 id。 |
| `commands/r5-slash-guards` | R5 原版实测 | F-GS11-3 逐字文案 + exit；`pkg/app/rpc_help_handlers.go:14-40,42-68,70-83`；`rpc_config_handlers.go:200-230` | `trim:trailing` | `tests/vectors/commands/r5-slash-guards.json` | commands 层只负责 Effect→Reply/Fail 形态；真实 busy/pending 守卫在 ctl server 向量中覆盖。 |
| `deps/show-set-same-source` | 原源码 + R5 原版实测 | `pkg/app/rpc_settings.go:29-68` `BuildSettingsResponse`、`pkg/app/rpc_format.go:12-46`、`pkg/app/render.go:469-483` `settingsDisplayKeys`；F-GS11-2 | `trim:trailing` | `tests/vectors/deps/show-set-same-source.json` | 12 键真实值来自同一 settings actor；`/set` 后立即反映；`busy-mode` 非法值错误文案按原版 `usage: /set busy-mode <steer\|follow-up\|reject>`。 |
| `ctl/r5-busy-steer` | 原源码 + R5 原版实测 | `pkg/app/rpc_app.go:350-432`、`pkg/app/rpc_setup.go:258,264`；F-GS11-1 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/r5-busy-steer.json` | busy 默认 steer 与显式 `streamingBehavior=steer` 都以 `source=steer` 入队；agent 外层据此取消 in-flight 工具并写合成 toolResult（向量中用 source 可观察）。 |
| `ctl/r5-busy-one-at-a-time` | 原源码 + R5 原版实测 | `pkg/app/rpc_app.go:366-372`、`pkg/agent/agent.go:481-530`；F-GS11-1 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/r5-busy-one-at-a-time.json` | 第二个 steer 被拒；首个 steer 以 `source=steer` 入队走取消/重启路径。 |
| `ctl/r5-steer-cancel-keeps-pending` | R5 真机实测 + 原源码 | `pkg/agent/agent.go:481-530`（Steer 取消旧 loop 后立即开新 turn）；`/tmp/fix-r5-task.txt` 任务 1.4 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/r5-steer-cancel-keeps-pending.json` | `TurnEnd(cancelled)` 不清除 pendingSteer，新 steer turn 仍 busy。 |

| `ctl/r5-busy-follow-up` | 原源码 | `pkg/app/rpc_app.go:373-381`、`pkg/agent/agent.go:547-555`、`pkg/protocol/acp.go:502` | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/r5-busy-follow-up.json` | `followUp`/`follow_up` 排队；空 `streamingBehavior` 走 busyMode。 |
| `ctl/r5-follow-up-queue-guard` | 原源码 | `pkg/app/rpc_app.go:373-381` | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/r5-follow-up-queue-guard.json` | `follow-up queue already has a pending message`。 |
| `ctl/r5-busy-reject-invalid` | 原源码 | `pkg/app/rpc_app.go:382-387` | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/r5-busy-reject-invalid.json` | reject 与非法值逐字错误。 |
| `ctl/r5-slash-guards` | R5 原版实测 + 原源码 + W6-F3c 设计契约 | F-GS11-3；`pkg/app/rpc_help_handlers.go:14-40,42-68,70-83`；`/Users/genius/project/ai/pkg/app/rpc_message_handlers.go:17-30`；`docs/design/context-management.md` §7；`.pge/eval-W6-F3c.md` P3-1 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/r5-slash-guards.json` | 六条 slash 守卫与返回形态不变；W6-F3c 给 source 补入 `/compact` 三态锚点，queued/source 与原版差异见文末 W6 节，不称逐字等价。 |
| `ctl/send-fire-and-forget` | R5 原版实测 + 原源码 | F-GS11-1 §5；`/Users/genius/project/ai/subcommand/send/send.go:88`（非 `--wait` 成功打印 `message sent to run <id>`，exit 0；失败回 error 帧） | `trim:trailing` | `tests/vectors/ctl/send-fire-and-forget.json` | 非等待 send 只打印入队确认，不回放事件。 |
| `ctl/send-prompt-error` | R5 原版实测 + 原源码 | `/tmp/r5-task.txt` 任务 1.3/1.4（busy reject / `steer already pending` 逐字文案 + exit 1）；`/Users/genius/project/ai/pkg/app/rpc_app.go:350-432` | `trim:trailing` | `tests/vectors/ctl/send-prompt-error.json` | prompt error 帧原文交给 CLI 写 stderr，client 侧不额外打 stdout。 |

| `scenarios/steer-cancel` | R5 原版实测 + 原源码 | F-GS11-1（synthetic toolResult 逐字、顺序）；`pkg/tools/bash.go:489-495`、`pkg/agent/agent.go:481-530` | `drop:ts`, `sort:fields`, `loopback-port`, `fixed:apiKey`, `inline:sse` | `tests/vectors/scenarios/steer-cancel.json` | in-flight 工具取消；WAL 合成 toolResult 带 `toolName=bash` 与原 `toolCallId`；每 turn 恰一个 TurnEnd。 |
## R5b — busy 同源判定与 steer 取消 WAL 配对

| 向量ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `ctl/r5b-busy-source` | 原源码 + 用户验收场景 | `/Users/genius/project/ai/pkg/app/rpc_app.go:350-432` `isStreaming` 与入口无关；F-R5-1 验收 1/3/5（外部入口置忙、turn 结束转闲、空闲 send 新 turn） | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/r5b-busy-source.json` | agent 的 `TurnStart`/`TurnEnd` 事件驱动 ctl server busy；`serve --input-file` 起始 prompt 无 prompt 请求也能正确 steer。 |
| `ctl/r5b-steer-wal-pair` | 原源码 + 用户验收场景 | `/Users/genius/project/ai/pkg/app/rpc_app.go:190-201`（`message_end` 先于工具结束落盘）、`pkg/tools/bash.go:489-495`（取消文案）、F-R5-2 验收 1/2；L2 场景，ID 按任务要求沿用 `ctl/r5b-*` | `drop:ts`, `sort:fields`, `loopback-port`, `fixed:apiKey`, `inline:sse` | `tests/vectors/scenarios/r5b-steer-wal-pair.json` | 断言 assistant(toolCall, `stopReason=tool_calls`) → 合成 toolResult（同 id，无 `isError`）→ steer user；下一次 LLM 请求带 steer 文本与配对消息；trace 断言 `tool.cancel`；仅 `source=steer` 触发该落盘，非 steer 取消既有断言不变。 |
## R5c — 取消路径数据完整性与 trace 配平

| 向量ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `trace/cancel-turn-pair` | 用户验收场景 + 规格推导 | `/tmp/fix-r5c-task.md` D1 验收 1/2/3；`docs/modules/08-trace.md` §5 R8.2/R8.5/R8.9 + §3 不变量 | — | `tests/vectors/trace/cancel-turn-pair.json` | 取消 turn 的 B/E 必须配平且 E 带 `reason=cancelled`；一次取消即 flush，`trace.jsonl` 逐字节可断言。 |
| `agent/r5c-tool-shape` | 原源码 + 用户验收场景 | `/Users/genius/project/ai/pkg/app/rpc_app.go:193-201`（message_end 先落 assistant）；`pkg/session/entries.go`（工具结果字段）；D3 验收 1/3/4；`docs/modules/04-session.md` R4.11 | `drop:ts`, `sort:fields` | `tests/vectors/agent/r5c-tool-shape.json` | 正常工具轮 assistant 恒 `stopReason=tool_calls`、toolResult 恒 `toolName`+`toolCallId`；成功/失败两种 X fields 与键集合逐键相等。 |
| `agent/r5c-abort-tool-wal` | 用户验收场景 + 原源码 | `/tmp/fix-r5c-task.md` D1/D3/D4；`pkg/agent/agent.go:479-535`（取消 ctx）、`pkg/tools/bash.go:489-495`（`Command canceled.\n\nOutput:\n`）；`docs/modules/04-session.md` R4.11/R4.12 | `drop:ts`, `sort:fields` | `tests/vectors/agent/r5c-abort-tool-wal.json` | 非 steer 取消（cancel_inner）也必须写 assistant(toolCall) + cancelled toolResult + 唯一 `TurnEnd(cancelled)`；无 STEP1、无 ToolEnd。 |
| `scenarios/r5c-abort-wal` | 用户验收场景 + 原源码 | `/tmp/fix-r5c-task.md` D1/D3/D4 验收；`pkg/agent/agent.go:479-535`、`pkg/tools/bash.go:489-495`；`docs/modules/08-trace.md` R8.9/R8.10 | `drop:ts`, `sort:fields`, `loopback-port`, `fixed:apiKey`, `inline:sse` | `tests/vectors/scenarios/r5c-abort-wal.json` | L2 真 loop + fake SSE：ToolStart 后 `/abort`；断言 WAL 两条配对、tool.cancel、turn E reason=cancelled 且 trace 立即 flush；工具未跑完（无 STEP1）。 |
| `ctl/r5c-shutdown-cancel` | 原源码 + 用户验收场景 | `/Users/genius/project/ai/subcommand/run/run.go:366-378`（SIGTERM handler 先 cancel）；`/tmp/fix-r5c-task.md` D4 验收 2/3；`docs/modules/07-ctl-subagent.md` R7.17 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/r5c-shutdown-cancel.json` | 忙时 `shutdown` 先发 `CancelAgent`，等 `TurnEnd(cancelled)` 后才 close；agent_calls=`cancel,turn`、close_calls=1；覆盖 ai kill/SIGTERM 等价优雅停止路径。 |

### R5c 既有向量契约更新（非放宽断言）

- D3（R4.11）：既有 `agent/*` 向量的 WAL/请求消息与 `scenarios/*` 向量的 **WAL** 期望中，工具结果从 `role:"tool"` 改为 `role:"toolResult"`；assistant 追加 `stopReason`（`tool_calls` / `stop`）。`scenarios/*` 的 `request_messages` 读的是 OpenAI 线协议请求体，仍为 `role:"tool"`（provider 归一化），不随内部消息形状改变。来源：原版 `~/.ai/sessions/--tmp--/8a2a980b-…/messages.jsonl` 第 5/6 行，任务书 D3 验收 1。键集合逐键相等断言只增不减。
- D1（R8.9）：既有 scenarios 向量的 `turn E` 期望补 `fields.reason`；`ctl/r5b-steer-wal-pair` 补上原本缺失的被取消 turn 的 `turn E(cancelled)`。来源：任务书 D1 验收 1 与 `docs/modules/08-trace.md` R8.9。
- D2（R8.10）：`ctl/r5b-steer-wal-pair` 移除被取消工具开始时误发的 `tool.exec`，仅保留 `tool.cancel`；后续 span id 随之重编号。来源：R8.10「取消路径只发 tool.cancel」。
- D4（R4.12）：`scenarios/steer-cancel` 的 WAL 期望补上 `message_end` 时先落的 assistant(toolCalls)，`wal_tool_names` 同步增加空串。来源：原版 `pkg/app/rpc_app.go:190-201` 与任务书 D4。
- D3 下游兼容：`llm/request/openai.json` 的输入消息 `role` 改为 `toolResult` 以覆盖 providers 兼容分支；期望的请求体仍为 OpenAI 线协议 `role:"tool"`（providers 统一归一化）。来源：R4.11「旧 role 只作为读取兼容输入」。

| `session/format/header-roundtrip` | 原源码 | `/Users/genius/project/ai/pkg/session/entries.go:30-45` `SessionHeader`；`docs/design/session-and-resume.md` §3.1 | `sort: fields` | `tests/vectors/session/format/header-roundtrip.json` | header 固定 version=1；gitCommit/gitVersion 空时省略；未知字段丢弃 |
| `session/format/entry-message` | 原源码 | `/Users/genius/project/ai/pkg/session/entries.go:48-70`；`/Users/genius/project/ai/pkg/context/message.go:10-90`；实测 `~/.ai/sessions/--Users-genius-project-ai6--/02e29e1a-1507-4501-9632-8b502f93e992/messages.jsonl` | `sort: fields` | `tests/vectors/session/format/entry-message.json` | text/thinking/toolCall 三类 block；arguments 为 map；未知字段忽略 |
| `session/format/entry-compaction` | 实测 | `~/.ai/sessions/--Applications-ZCode.app--/06a7bc28-7005-47c9-a82e-ef721af35648/messages.jsonl:70`；原源码 `/Users/genius/project/ai/pkg/session/entries.go:57-68` | `sort: fields` | `tests/vectors/session/format/entry-compaction.json` | snapshotRef/summary 原样保留；tokensBefore/firstKeptEntryId 可解码 |
| `session/format/entry-session-info` | 实测 | `~/.ai/sessions/--Users-genius-project-ai6--/02e29e1a-1507-4501-9632-8b502f93e992/messages.jsonl:2`；原源码 `/Users/genius/project/ai/pkg/session/entries.go:69-70` | `sort: fields` | `tests/vectors/session/format/entry-session-info.json` | name/title 在 entry 顶层 |
| `session/format/entry-branch-summary` | 原源码 | `/Users/genius/project/ai/pkg/session/entries.go:18,68` `FromID`/`Summary`；`docs/design/session-and-resume.md` §3.2 | `sort: fields` | `tests/vectors/session/format/entry-branch-summary.json` | 只读兼容；永不写出 |
| `session/format/header-bad-version` | 原源码 | `/Users/genius/project/ai/pkg/session/entries.go:16,33-38` `CurrentSessionVersion`；`docs/design/session-and-resume.md` §3.1 | `sort: fields` | `tests/vectors/session/format/header-bad-version.json` | version=2 拒绝，不猜测不降级 |
| `session/format/parent-chain` | 规格推导 | `docs/design/session-and-resume.md` §3.2、O3；原源码 `/Users/genius/project/ai/pkg/session/entries.go:48-52` | `sort: fields` | `tests/vectors/session/format/parent-chain.json` | 首条 parentId=null，其后串成单链 |
| `session/format/entry-seq` | 规格推导 | `docs/design/session-and-resume.md` §3.2、§9 A5；原源码 `/Users/genius/project/ai/pkg/session/entries.go:48-70` | `sort: fields` | `tests/vectors/session/format/entry-seq.json` | seq 是 ai6 唯一追加字段；其他未知字段丢弃 |
| `session/format/meta-roundtrip` | 原源码 | `/Users/genius/project/ai/pkg/session/manager.go:14-29,391-405` `SessionMeta`/`saveMeta`；实测 `~/.ai/sessions/--Applications-ZCode.app--/06a7bc28-7005-47c9-a82e-ef721af35648/meta.json` | `sort: fields` | `tests/vectors/session/format/meta-roundtrip.json` | omitempty 只作用于 workspace/currentWorkdir/role；紧凑 JSON 与原版缩进 JSON 等价 |
| `session/format/sanitize` | 原源码 | `/Users/genius/project/ai/pkg/session/session.go:815-824` `sanitizeSessionPath`；`docs/design/session-and-resume.md` §2 | `sort: fields` | `tests/vectors/session/format/sanitize.json` | 五组路径含 worktree 同根与非 git 回退；Windows 盘符按 POSIX 源码语义保留 |
| `session/format/replay-entry-id` | 原源码 | `/Users/genius/project/ai/pkg/session/entries.go:186` `msg.EntryID = entry.ID`；`docs/design/session-and-resume.md` S9 | `sort: fields` | `tests/vectors/session/format/replay-entry-id.json` | entry.id 覆盖消息已有 entryId |
| `session/format/replay-compaction` | 规格推导 | `docs/design/session-and-resume.md` S6、§3.3、O6；原源码 `/Users/genius/project/ai/pkg/session/entries.go:152-166` | `sort: fields` | `tests/vectors/session/format/replay-compaction.json` | 旧消息留在 messages；compaction 只写 lastCompaction 指针，不读快照 |
| `session/wal/paths` | 原源码+规格推导 | `/Users/genius/project/ai/pkg/session/session.go:785-824` `getSessionRoot`/`sanitizeSessionPath`；`docs/design/session-and-resume.md` §1 S3、§2 | `sort: fields` | `tests/vectors/session/wal/paths.json` | 五组路径锁死 `--<sanitized>--`：带点目录、Windows 盘符、非 git 回退；同一 git 根的两个 worktree 共用同一目录；base 为 `~/.ai` |
| `session/wal/meta` | 原源码+实测 | `/Users/genius/project/ai/pkg/session/manager.go:14-29,391-405`；实测 `~/.ai/sessions/--Users-genius-project-ai6--/0138a219-96af-43aa-9ad8-1db411ba9804/meta.json`；`docs/design/session-and-resume.md` §3.4 | `sort: fields` | `tests/vectors/session/wal/meta.json` | 字段集与真实语料一致；`workspace` 有值才写；`currentWorkdir` 来自注入 cwd（A2 的 `change_workspace` 同步在 fake 里直接注入） |
| `session/wal/legacy-load` | 实测+评测反馈+规格推导 | [historical session format](https://github.com/tiancaiamao/ai/blob/048082910b859c8d12e042c1f7e0cf208f27261d/6/docs/upstream/top/session-format.md) §历史语料；`.pge/eval-A1.md` 风险 3/4；`docs/design/session-and-resume.md` §3.3、§9 A2/A3 | `sort: fields` | `tests/vectors/session/wal/legacy-load.json` | 有意偏离：无 `id/parentId/timestamp` 的历史行跳过并 warn（不迁移、不丢整段会话）；快照**读**按 entry 的 `snapshotRef` 拼接，不按 entry ID 拼；ai6 **写**快照按 S7 用 entry ID 命名，与原版历史 `compaction_NNNNN.jsonl` 命名不同但读取兼容 |

| `ctl/a2-meta-cwd-inline` | 原源码 + 规格推导 | `modules/tools/fs.ta` `change_workspace` 成功输出 `Workspace changed to: <path>\\nAll subsequent...`；`docs/design/session-and-resume.md` §3.4「currentWorkdir 是 resume 恢复工作目录的唯一来源」 | 无（内联精确字符串） | `tests/ctl_test.ta#a2_meta_cwd` | A2 新增：只断言注入层能把 change_workspace 成功输出解析为 metaCtx 的 cwd；失败输出回退空串，避免误改已有工作目录。 |

## A3 — entry 落盘格式切换新增条目

| 向量ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `session/wal/unknown-block-warn` | 评测反馈 + 规格推导 | `.pge/eval-A1.md` 风险 4（`decode_block` 静默丢弃未知 block）；`docs/design/session-and-resume.md` §3.5、§8 O13 | — | `tests/vectors/session/wal/unknown-block-warn.json` | 重放路径从**原始行**统计未知 content block，未知 block 本身仍按原版忽略，但至少 warn 一次，不让内容无声消失。 |

### A3 语义入口改造（agent → session）

- `modules/agent/loop.ta` 不再构造 `seq/type/ts/payload` entry：调用 `deps_wal_append` 时只带语义字段
  （`op=message|compaction`、`role`、`content`、`toolCallId`、`toolCalls`、`stopReason`、
  `summary`、`messages`、`timestamp`）；header、entry 公共字段、entry ID、parentId 链、EOF 换行
  全部由 `modules/session/format.ta` 编码。来源：`docs/design/session-and-resume.md` §1 S2/S9/S11、
  §3.2–§3.3；用户对本任务的明确指示「agent 只按语义向 session 追加」。
- `tests/fake_agent.ta` 的 `WalMsg` 从磁盘行改为语义 payload，`tests/agent_test.ta` /
  `tests/scenarios_test.ta` 的 `wal_seq_from` 改为统计追加次数（磁盘 seq 由 session 模块向量断言）；
  `entry_type` 改读 `op`；键集合向量相应增加 `op`/`timestamp` 并去掉旧磁盘字段。
  这是断言位置迁移，不是放宽：磁盘行的字节级断言保留在 `session/wal/bytes`、
  `session/wal/append-order`，语义断言仍逐键相等。
- `session/wal/append-order` 与 `session/wal/explicit-ts` 的 `parent_chain` 更新为
  `["", "e1", "e2", …]`：首条 entry 的 `parentId=null` 按契约 §3.2 读作空链起点。
  来源：`docs/design/session-and-resume.md` §3.2、O3。
- `session/wal/legacy-load` 的 `lastSeq` 从 4 校正为 3：注入快照的 entry 与压缩 entry 合计
  三条真实 entry；来源：`docs/design/session-and-resume.md` §1 S1/S6、§3.3。
- 快照写名按真实 entry ID：`compactions/compaction_<entryID>.jsonl`；读按 entry 的
  `snapshotRef`（不拿 ID 拼名）。来源：`docs/design/session-and-resume.md` §1 S7、§3.3；
  有意偏离原版历史命名，已登记于 `session/wal/legacy-load` 条目。
- 旧 `modules/session/{types,wal,state}.ta` 整体删除；`src/main.ta`、`src/deps.ta`、
  `tests/acp_replay_test.ta`、`tests/acp_wiring_test.ta` 改走 `session_format.replay` 或
  fake 的语义 payload，不存在以类型改名绕过旧路径的情况。

| `deps/session-clock-rfc3339` | 原源码 + 实测 + 契约 | `/Users/genius/project/ai/pkg/session/entries.go:80`、`:112-120`（`timestampToMillis` 只解析 RFC3339Nano）；实测 `~/.ai/sessions/…/messages.jsonl` 首行 `timestamp=2026-10-08T03:35:12.964573Z`（300 份抽样 RFC3339 187 / numeric 0）；`docs/design/session-and-resume.md` §3.1/§3.2 | 无（生产时钟实时值） | `tests/vectors/deps/session-clock-rfc3339.json` | 断言生产注入给 session 的时钟是严格 RFC3339Nano（`YYYY-MM-DDTHH:MM:SS.nnnnnnnnnZ`），且解析回的 epoch 毫秒落在调用前后 `time.now_ms()` 之间；同时断言注入的显式 epoch-ms 戳 `1795804156468` 转成 `2026-11-27T18:29:16.468000000Z`，不是对当前实现自洽的宽松正则。trace 的 epoch-ms 注入保持不变（见 `ORIGIN:467`）。 |

| `session/wal/bad-timestamp-warn` | 原源码 + 实测 + 返工判据 | `/Users/genius/project/ai/pkg/session/entries.go:80,112-120`；`~/.ai/sessions/**` 300 份抽样 numeric=0；`.pge/eval-A3.md` §8/§9 | 无 | `tests/vectors/session/wal/bad-timestamp-warn.json` | 非 RFC3339 的 numeric timestamp 加载时至少 warn 一次且消息不丢；这是异常输入诊断，不改变重放结果。 |

## A4 lazy 加载验收断言（inline，非 golden 向量文件）

| 断言 ID | 来源类型 | 来源 | 说明 |
|---|---|---|---|
| `lazy/bytes` | 原源码 + 规格推导 | `/Users/genius/project/ai/pkg/session/lazy.go:100-273`；`docs/design/session-and-resume.md` §5.1/S12；`docs/design/GAPS.md` G1.5 | 10 万行会话读取字节数 ≪ 文件；可见链与 `EnsureFullyLoaded` 后逐条相等。 |
| `lazy/equivalence/*` | 规格推导 | `docs/design/session-and-resume.md` §5.1 step 3；原项目 `pkg/session/lazy.go` snapshot join | 有快照 / 快照缺失 / 无 compaction 三类文件的 lazy ↔ 全量可见序列等价。 |
| `lazy/doubling` | 原源码 | `/Users/genius/project/ai/pkg/session/lazy.go:100-273` 的 256KB→翻倍循环 | 窗口大小序列 `[262144,524288,1048576]`，且仍不读全文。 |
| `lazy/boundary-*` | 原源码 + 实测 | `pkg/session/lazy.go` 行边界处理；实测 `~/.ai/sessions/**` legacy 行、无 header 老文件 | 行中切分 / legacy 行 / 仅 header / 无 header 四种输入都不崩。 |
| `lazy/ensure-*` | 规格推导 | `docs/design/session-and-resume.md` §5.1 `EnsureFullyLoaded` 边界；`docs/design/GAPS.md` G1.6 | `/messages`、`ai history`、导出三条入口显式升级，同一会话仅一次全量 `read`。 |
| `real-corpus/*` | 实测 | `~/.ai/sessions/**` 24 份会话（numeric 快照名 / legacy 行 / 无 compaction 各 8 份） | lazy 与全量可见链逐条相等；清单由 `AI6_CORPUS_LIST` 提供，测试文件仍经 fake Fs seam 注入。 |

## A5 追加写 + `.lock` + fsync（inline，非 golden 向量文件）

| 断言 ID | 来源类型 | 来源 | 说明 |
|---|---|---|---|
| `append-io` | 原源码 + 用户验收场景 | `/Users/genius/project/ai/pkg/session/session.go:552-585`（`persistEntryLocked`：O_APPEND 写一行后 `file.Sync()`）、`:640-663`（`withFileWriteLock`：`<wal>.lock` + `flock(LOCK_EX)`）、`/tmp/task-A5.md` Acceptance 1/4 | 常规 append 不读全文、不整段重写；写入字节 = 新增行；`fsync` 恰好 1 次；`lock/unlock` 各 1 次。首次落盘改走 `.tmp` + fsync + rename，锚点是原版 `rewriteFileLocked`（`session.go:593-637`）。这里用固定 `.tmp` 名而非原版 `pid+nanos` 后缀，因为 `.lock` 已保证同进程/跨进程写互斥；不覆盖已有 WAL。 |
| `lazy-append` | 规格推导 + 用户验收场景 | `.pge/eval-A4.md`「给 A5 的交接事实」第 2 条（lazy `log_text` 是重建的规范子集，不是磁盘 base）；`/tmp/task-A5.md` Acceptance 5 | lazy 态直接追加新行：旧磁盘字节原样保留，`seq`/`parentId` 连续，周期快照内容来自追加后的完整可见链；绝不把子集回写成 WAL base。 |
| `append/crash-prefix` | 原源码 + 用户验收场景 | `/tmp/task-A5.md` Acceptance 2（允许「截断到半行的文件」模拟 SIGKILL 中途写）；`docs/design/session-and-resume.md` §1 S1/S8；`/Users/genius/project/ai/pkg/session/session.go:574-583` | 尾部半行被跳过，重放只得到此前完整前缀；`EnsureFullyLoaded` 与 lazy 可见链逐条相等，且只做一次全量 `read`。模拟等价性：SIGKILL 在 `write()` 与 `fsync()` 之间只能留下「字节前缀」，O_APPEND 不会生成后半行以外的脏字节，因此把文件截在半行与真实中断后的磁盘形状同构。 |
| `concurrent` | 原源码 + 用户验收场景 | `/Users/genius/project/ai/pkg/session/session.go:640-663`；`/tmp/task-A5.md` Acceptance 3（允许同一 store 的两个 writer） | 两个 writer 并发追加得到 seq 2/3（次序可交换）、4 行合法 JSON、parent 链自洽、旧前缀不变、两次 append 零 rewrite。测试里 `next_id` 用类型化 `receive { EntryIdReplyA5(id) -> id }`：无类型 `recv()` 会让 owner 误消费另一个 writer 的 `AppendMsg`，这是测试夹具的消息路由修正，不是放宽断言。 |
| `lock-conflict` | 原源码 + 用户验收场景 | `/Users/genius/project/ai/pkg/session/session.go:640-663`（`flock(LOCK_EX)` 阻塞；锁文件持久存在，实测 `~/.ai/sessions/**/messages.jsonl.lock` 为 0600 零字节）；`/tmp/task-A5.md` Acceptance 3 | fake Fs 用非阻塞冲突注入返回 `Error("lock", wal_path)`，断言零 append、文件不变；真实 `file.lock` 是阻塞 `flock`，第二个写者等待而不是拿到错误，这与原版一致（两种策略都已覆盖）。 |
| `deps/context-count` | 设计推导 + 用户验收场景 | `.pge/eval-A4.md` 第 10 节「A4 偏差 1」；`docs/design/session-and-resume.md` §5.1；`/tmp/task-A5.md` Acceptance 6 | `/context` 压缩数改为消费 session owner 的可见 WAL 计数，读字节数从整份 WAL 降为 0；计数仍兼容 `"compact"` 与 `"compaction"` 两种历史标记（原版 `GetCompactionCount`）。 |
| TinyActor `file-append-lock` | 原源码 + 用户验收场景 | `/Users/genius/project/ai/pkg/session/session.go:552-585,593-637,640-663`；`/tmp/task-A5.md` Acceptance 4/8 | `lib/file.c` 新增 `append`（O_APPEND+write+fsync）、`write_sync`（`.tmp`+fsync+rename）、`lock/try_lock/unlock`（flock）；只新增原语，不改 `read/write/stat/rename` 既有语义。 |

### A5 有意偏离（非「等价」）

- 临时文件名固定为 `<wal>.tmp`，不是原版 `<wal>.tmp-<pid>-<nanos>`：ai6 在 `<wal>.lock` 内写 tmp，原版也在同一把锁内调用 `rewriteFileLocked`，因此不会并发生成同名 tmp；失败时 `unlink(tmp)` 与原版 defer 一致。
- fake Fs 的锁冲突返回 `Error("lock")` 是测试注入的**非阻塞**语义；真实 deps 的 `file.lock` 与原版一样是**阻塞** `flock(LOCK_EX)`。两者分别覆盖「明确错误」与「等待互斥」两种行为，不互相冒充。

## A6 — 归档分页 / 旧 base 提示 / metadata 形状复查（inline + 向量更新）

| 向量ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `archive/shape` | 原源码 + 真实语料 | `/Users/genius/project/ai/pkg/compact/compact.go:592-635` `saveArchivedMessages`；`~/.ai/sessions/--Users-genius-project-ai6--/*/compactions/archived_00001.jsonl` 真实行；`docs/design/session-and-resume.md` §6、O7 | 无（inline 精确字段） | `tests/session_test.ta#check_archive_paging` | 每行一条原版 `AgentMessage`：无 session header；`entryId` 是原版可选字段（S9 replay 注入），`metadata.kind` 原样保留（`tool_result_archived` / `compaction_hint`）、WAL 只追加。真实语料样本未设置 entryId，ai6 WAL 注入后归档带该字段。 |
| `archive/paging` | 原源码 | `/Users/genius/project/ai/pkg/compact/compact.go:599-618`（数 `archived_` 条目 → `archived_%05d.jsonl`，无页大小上限） | 无（inline 精确行数） | `tests/session_test.ta#check_archive_paging` | 第 1 页 2 行、第 2 页 4 行；页 1 未被覆盖；seq 连续；`archived_zzz` 也计入前缀计数。 |
| `archive/write-fail` | 原源码 + 用户验收场景 | `/Users/genius/project/ai/pkg/compact/compact.go:620-634`（写失败 `slog.Warn` + return，不阻断压缩）；`/tmp/task-A6.md` Acceptance 4 | 无（inline 精确断言） | `tests/session_test.ta#check_archive_paging` | 注入写失败：warn 1 条、无半截页、compaction seq 仍推进，WAL 仍追加完整 compaction entry（3 行：header/message/compaction）。 |
| `archive/mkdir-convention` | TinyActor 原语 + L3 实测 | `/Users/genius/project/tinyactor/lib/file.c:7` `file.mkdir_p` 返回 1 成功、0 失败；L3 `/compact` 首次因误判 `made != 0` 只 warn `archive mkdir failed`、未产出页 | 无（inline 精确断言） | `tests/fake_session.ta#FsMkdirMsg`（fake 与真实返回码对齐）+ `tests/session_test.ta#check_archive_paging` | 归档调用按 `made != 1` 判失败；fake 不再固定返回 0 掩盖错误。 |
| `agent/compaction`（`compact_archived*`） | 原源码 + 规格推导 | `/Users/genius/project/ai/pkg/compact/compact.go:592-635`（oldMessages 作为归档语义）；`docs/design/context-management.md` I7；`docs/design/session-and-resume.md` §6；`.pge/eval-W6-F2.md`、`.pge/eval-W6-F4.md`；`.pge/w6-decisions.md` W6-D2/D4/D5 | `drop:ts`、`sort:fields` | `tests/vectors/agent/compaction.json`；`tests/vectors/agent/compaction.json#failure` / `#cap` | agent 只发语义：`archived` 保留 role/content/toolCallId/toolCalls；落盘编码与序号仍在 session owner。assistant 的 toolCallId 为空、toolCalls 非空是 ai6 既有 WAL 语义。W6-F2 补：压缩后第一次请求前缀指纹为显式 reset `compaction:pre_llm_threshold`（原版生产未置 pending reset，会走 `messages_diverged`，**非等价**）；摘要失败时上下文/llm_requests 原样、无 compact entry、无 reset，turn 仍结束一次；`#cap` 中 128 条 / 262144 字节上限与 `archivedShard` 为 ai6 IPC 缓解（W6-D5，原版无上限，**非等价**）。落盘逐字段保真由 W6-F4 的 `archive/f2-shape`/`archive/f2-cap` 内联向量补证。 |
| `deps/legacy-hint` | 规格推导 + 用户验收场景 | `docs/design/session-and-resume.md` §2（旧 base 只提示不迁移）；`docs/design/GAPS.md` G1.12；`/tmp/task-A6.md` Acceptance 5 | 无（inline 精确字符串） | `tests/deps_test.ta#legacy_hint_vector` | 有旧 `~/.ai6/sessions` 才提示，文案含 `not migrated`；无旧目录静默。 |

### A6 设计事实与有意偏离（非「等价」）

- 原版 `ai history` 的检索面只读 `messages.jsonl` 与 compaction 快照（`pkg/session/history.go:214-288`），**不索引 `archived_*.jsonl`**；因此本轮只能证明归档页按原版 schema 写出且可被历史层直接解析，不能声称原版 CLI 已能命中「只在归档页」的文本。该限制写入 `docs/modules/04-session.md` §3，留待 W8 的 ai6 history CLI。
- `compaction_hint` / summary 前 `ai history` 指引 / 配对修复属于压缩策略（Phase C / W6），A6 本轮未产出；W6-F1 已实现，见文末 W6 节的对应登记。`metadata.kind` 仅在归档时原样保留（`compaction_hint`、`tool_result_archived` 的读侧兼容不受影响）。
- 归档写用 `Fs.write` 一次整页写入，不复用 `<wal>.lock`：原版 `saveArchivedMessages` 在 `AppendCompaction` 的 `s.mu.Lock()` 内调用，ai6 的 session owner 同样是单 actor 串行；不同页由序号区分，不并发写同一文件。

## A9 — real-corpus 空跑修复 / 旧 base 尾款（inline，非 golden 向量文件）

| 断言 ID | 来源类型 | 来源 | 说明 |
|---|---|---|---|
| `real-corpus/*`（A9 加固） | 实测 + 规格推导 | `.pge/phaseA-audit.md` §1 G1.5（旧路径推导导致空链相等）；`/tmp/task-A9.md` Acceptance 1/2/3；`~/.ai/sessions/**` 只读采样 24 份 | 清单项可为会话目录或 `<sid>/messages.jsonl`：统一归一到目录后拆出 home / `--<root>--` / sid，再复用 `actor.messages_path` 取真实 WAL。逐份打印 sid / WAL 字节 / 快照数 / lazy 与全量可见数；总行打印 count/compared/mismatches/min/max。 |
| `real-corpus/guards` | 规格推导（用户硬约束） | `/tmp/task-A9.md` §1「根除空跑」：清单为空、WAL 读不到/为空、快照目录读不到/无快照/快照空文件、可见链为空都必须失败 | 全部用 `inline_*` 断言失败，不是 warn；`lazy-vs-full` 只在两侧非空时才比较。空清单 / 坏路径 / 空 WAL / 空快照四种负向输入实测非零退出（`/tmp/A10-neg/*.log`）。 |
| `real-corpus/compared-min` | 规格推导（用户硬约束） | `.pge/eval-A9.md` C3；A10 用户指令：覆盖不得从 24 缩到 1 而仍 PASS | `compared >= 24` 用 `inline_bool` 硬失败并计入 `real-corpus/total`；one-valid（`compared=1`）EXIT=2 且失败标签为 `real-corpus/compared-min`；默认 24 份与另取 25 份均 EXIT=0，证明是下限而非「恰好 24」。 |
| `real-corpus/sampling` | 实测 | `make test-corpus` 从 `$HOME/.ai/sessions` 只读筛选：有 `compactions/` 且 `messages.jsonl < 2MB`，按路径排序步长 20 取 24 份，清单写 `/tmp/ai6-corpus-list.txt` | 不写入/移动真实会话；`AI6_CORPUS_LIST` 可覆盖清单路径，用于负向证明与既有清单复跑。 |
| `e2e/base` | 用户验收场景 + 规格推导 | `docs/design/GAPS.md` G1.0；`/tmp/task-A9.md` §3 | `tests/e2e/run_cases.py`、`tests/e2e/README.md` 与 `docs/modules/08-trace.md` 的活动路径从 `~/.ai6` 改为 `~/.ai`，与 `src/deps.ta` 的生产 base 一致。配套两处 harness 对齐（不放宽断言）：tmux 启动 serve 时透传 `HOME`；WAL 不变量识别 `~/.ai/sessions/--<root>--/<sid>/` 两层布局，仍逐份检查新建 session 的 WAL 非空且 UTF-8 可解码。实跑用临时 HOME + 本地 fake LLM（`/tmp/A9-e2e-fake2.log`）确认未改坏。 |

### A9 旧 base 引用的有意保留（非「与当前路径等价」）

- `src/deps.ta:324` 的 `.ai6` 是 A6 启动迁移提示，只检测并提示不迁移；不是当前 base。
- `tests/deps_test.ta:372`、`tests/vectors/session/wal/isolation.json` 的 `.ai6/sessions/legacy` 是刻意构造的旧目录 fixture，用来断言 ai6 零访问、零迁移；`tests/vectors/session/wal/isolation.json` 的 `forbidden_prefix` 同属该 fixture。
- `tests/vectors/trace/per-run-isolation.json` 的 source 字段、`docs/archive/e2e-findings.md`、`docs/archive/e2e-plan-inputs/*.md` 中的 `.ai6` 是历史记录：记录 pre-A2 时的被测路径或当时文档原文，不能改写成当前 base，否则证据失真。
- `docs/design/**` 中 `.ai6` 是契约里明确的历史遗留说明；`docs/modules/07-ctl-subagent.md` 的活动 base 已改为 `~/.ai`，仅 line 113 的旧 base fixture 描述仍保留 `~/.ai6`，并注明目录形制（`run.json` + `events.jsonl` + `control.sock`）仍待 W3/G3.1 对齐原版。
- [historical decision log, line 82](https://github.com/tiancaiamao/ai/blob/048082910b859c8d12e042c1f7e0cf208f27261d/6/docs/upstream/DECISIONS.md#L82)、`docs/analysis-acp-context-loss-and-architecture-deviation.md:5,25,37`、`docs/audit-against-original.md:57,145` 中的 `.ai6` 是 pre-A2 会话/旧审计原样证据，按「有意保留」口径登记；不能改写成当前 base，否则证据失真。

## B1 — 真实端点门禁 / stdout 不变量 / id-file 互操作（inline + 向量）

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `ctl/id-file-formats` | 原源码 + 用户验收场景 | `/Users/genius/project/ai/subcommand/run/run.go:515-522`（`waitForRunMeta` 读纯 id 并 TrimSpace）；B1 Bug 3 任务书（读取侧须兼容旧 JSON）；`/tmp/task-B1.md` | `trim:trailing` | `tests/vectors/ctl/id-file-formats.json` | 纯文本 → id 后转内部 `run.json` 取 socket；旧 JSON → id 与 socket 都仍从显式文件取。反例由同向量的 `legacy_socket` 断言守（空 socket 即 FAIL）。 |
| `ctl/serve-idfile`（B1 更新） | 原源码 + 用户验收场景 | `run.go:352-353`；B1 Bug 3 | 同上 | `tests/vectors/ctl/serve-idfile.json` | 公开文件逐字 `id + "\n"`，内部 `run.json` JSON 六字段；不由 `ServeResult` 的 content 断言公开格式。 |
| `e2e/stdout-ndjson-only` | 用户验收场景 + 规格推导 | `src/transport_stdio.ta:1-2,96-98`（fd 1 只写协议 NDJSON）；B1 真实端点复现：`ai6: legacy base ...` 混入 stdout 导致 4 case NDJSON parse FAIL（`/tmp/REAL-e2e.log`） | 无（逐行 `json.loads`） | `tests/e2e/run_cases.py#parse_events` + `tests/real_smoke.sh#check_no_diagnostics` | `send --wait` stdout 每行必须可解析；旧 base 提示必须在 stderr。非恰好一条也不放过（空行被 runner 明确跳过，仅针对输出行）。 |
| `e2e/param-misuse-classifier` | 用户验收场景 | B1 Bug 2：真实模型调用 `find_skill` 返回 `query or name parameter is required`（`modules/tools/skills.ta:131`，原版 `find_skill.go:117-120` 同款）；旧 allowlist 写 `query parameter is required` 导致假 FAIL | 无（结构化正则 + 工具名） | `tests/e2e/run_cases.py#PARAM_MISUSE_RULES` 与 `--self-test` | 按工具名 + 结构模式识别参数误用并降为 WARN；自测含负例（`bash` 工具返回 `permission denied: /etc/passwd` 仍是 unexpected → FAIL），证明不是「永远通过」。 |
| `real/smoke` | 用户验收场景 | `/tmp/task-B1.md` Acceptance 3：真实模型 serve → send（工具调用改文件）→ WAL/meta → watch → compact → 归档 → 原版 history 交叉读 → ls → kill → 清理 | 无（按脚本内断言） | `tests/real_smoke.sh` | 真实 HOME / 真实端点；只新建自己的 run，不删除任何既有会话；每个等待都有超时。 |
## B2 — registry 缓存不再是准入闸门 / 恢复 live+subagent ≤5（B1 round 3）

**撤销来源（仅撤销「以缓存 running 计数」）**：原版 `/Users/genius/project/ai/pkg`、`subcommand`、`cmd` 全量 grep：`max 5 concurrent runs`、`MAX_RUNS`、`concurrent runs`、`acquire_slot`、`limit reached: max` 全部 0 命中（exit=1）。所以 `registry.json` 的历史 running 不能做准入依据；`registry.load()` 仍只读地把 PID 可确认死亡的 running 视图标 stale，不写回缓存。

**真机 red 证据**：`HOME=/Users/genius` 且 `~/.ai/runs/registry.json` 5381 条（stale 5350 / running 29 / stopped 2）时，`/usr/bin/time -p timeout 90 bin/ai serve --id-file /tmp/B1-bug4-red.id --name b1-bug4-red` → exit=2，stderr `limit reached: max 5 concurrent runs`，id-file 未写，real 7.17s。修复后同一路径两次 `make smoke-real` 全绿（见 `/tmp/B1-report2.md`）。

**B1 round 3 契约裁定**：B1-eval E4 判 FAIL 的唯一原因是把设计契约 `docs/design/agent-control.md` C12/O16/A5、`docs/design/GAPS.md` G3.7 单方面删除。本轮恢复契约，准入口径改为「PID 存活 **且** `~/.ai/runs/<id>/subagent` 标记存在」计数 ≤5，第 6 个在写 id-file / 注册前拒绝。真机 5403 条缓存中 PID 存活 run 24 个、带 subagent 标记仅 2 个，故不会挡真实启动；此口径是 ai6 运维超集，原版无等价实现，明确**非等价**。PID 复用未做跨进程 start-time 校验，沿用 `ctl.CtlOps.alive`，作为已知限制记录，不引入 `ps/lstart` 平台探测。


| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `ctl/no-run-limit` | 原源码 + 实测 | 原版 grep 0 命中；真机 5381 条缓存导致启动失败；W12-1 强化 | `sort:fields`, `replace:HOME`, `replace:PID`, `trim:trailing` | `tests/vectors/ctl/no-run-limit.json`、`tests/ctl_test.ta#run_no_run_limit` | W12-1 强化：7 个历史 run 均为 PID 存活且带 `subagent` 标记的 live subagent run，7 个 serve 仍全部 code=0、7 个 id-file 写入、无拒绝文案、历史状态不被改写，且启动调用序中无 runs 目录 `list` 扫描（count_prefix==0）。 |
| `ctl/limit-6*`（7 个向量，已删） | 规格推导 | 原 B1 round 3 契约 C12/O16/A5、G3.7 | —— | —— | 【W12-1 已删除】`tests/vectors/ctl/limit-6*.json` 7 个向量、`run_limit6`/`run_limit_gate` 及其 helpers（`last_prefix_at`/`last_prefix`/`after_prefix`/`no_forbidden_stderr`/`marker_read_checks`）随闸门移除一并删除；规则是整体移除而非 weaken，理由见下方 W12-1 小节。 |
| `ctl/serve-stale-view`（替换旧 `ctl/serve-stale-convergence`） | 实测 | 真机 running 条目 PID 已死；read-only 过滤不写回 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/serve-stale-view.json`、`tests/ctl_test.ta#run_serve_stale` | `registry.load` 视图 stale；status.json/registry.json 对历史项零写入。 |
| `ctl/serve-unknown-pid-view`（替换旧 `ctl/serve-unknown-pid-keeps-slot`） | 实测 | 缺 run.json/pid 时不能确认死亡 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/serve-unknown-pid-view.json`、`tests/ctl_test.ta#run_unknown_pid_slot` | 未知 PID 视图仍 running；只标确认死亡的 stale；新 run 正常启动。 |

`docs/modules/07-ctl-subagent.md` 在 B1 round 3 曾恢复 R7.11、`ctl/limit-6` 向量行与「并发上限 ≤5」的模块 done 判据（当时只数 live+subagent，不读 registry running 计数）；W12-1 再次改写这三处为「已移除」口径（R7.11 条目本身保留在文档中，语义标注为已移除）。R7.12 仅保留 socket 短路径规则，与并发上限无关，未改其语义。`docs/design/**` 现行契约 C12/O16/A5/G3.7 已在 W12-1 同步标注移除。以下 W12-1 小节是当前生效口径。
## W12-1 — 移除 live subagent ≤5 并发闸门 / serve 启动不再全盘 scan_raw（B2 后续）

**用户决定来源**：本次会话（W12-1 任务书）用户明确决定移除 ai6 自加的「live subagent ≤5」并发闸门，并消除 `serve` 启动路径对 `~/.ai/runs/*` 的全盘 `scan_raw`。动机：真机 `~/.ai/runs` ~5952 个历史 run 目录时 `bin/ai serve` 启动 ~3.6s（其中闸门扫描占绝对主体），干净 HOME 仅 ~69ms；且原版无任何并发上限证据。移除后回归原版行为（无上限），`register_run` 改为增量写缓存。

**代码改动**：`modules/ctl/registry.ta` 删除 `MAX_LIVE_SUBAGENTS`/`has_subagent_marker`/`live_subagent`/`live_subagent_count`/`acquire_slot`；`register_run` 改为读既有 `registry.json` → `try_parse` → 非对象/缺失视为空缓存 → `set_status(cached, id, "running")` → `save_cache`，不再 `scan_raw`。`modules/ctl/serve.ta` 的 `start_after_input` 删除 `acquire_slot` 分支，任意数量 live subagent 放行。`scan_raw` 本身保留（仍服务 `ls`/`resolve`/`--since`/`kill` 的列全与对账），`load`/`all_ids`/`reconcile_one`/`mark_status`/`release_slot` 未动。

**实测证据（真实 HOME /Users/genius，~5952 个 run 目录）**：`register_run` 前的启动到 run.json 写出 0.16–0.21s（对照干净 HOME 38–50ms；改动前同一路径 ~3.6s）。合成对照实验：0 与 6000 个空 run 目录的启动耗时完全一致（均 ~38ms），证明启动耗时与历史 run 数量解耦；真实 HOME 剩余 ~120ms 来自 skills/config 等与 runs 无关的加载，不在本任务范围。

**测试面**：删除 `tests/vectors/ctl/limit-6*.json` 7 个向量与 `run_limit6`/`run_limit_gate` 及 helpers；`run_serve_idfile` 改为「no startup run scan」断言；`run_registry_isolation` 改为 `contains_call(...list|runs_root) == false`；`run_no_run_limit` 增加「no startup run scan」count_prefix==0 并把 7 个历史 run 全部强化为 PID 存活 + `subagent` 标记的 live subagent run；PASS 计数 38 → 54 vectors。

B2 附属断言调整（同一撤销）：

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `ctl/kill-stale` | 实测 + 规则推导 | read-only `registry.load()` 不再由 `ls` 收敛缓存 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/kill-stale.json`、`tests/ctl_test.ta#run_kill_stale` | `registry_after_ls` 从 `run-A=stale` 改为保持 `running`；视图仍打印 stale，kill 仍写 stopped。 |
| `ctl/serve-idfile` | 规则推导 + W12-1 | `serve` 启动路径不再读/扫 runs 目录（`register_run` 增量写缓存）；登记本 run 仍在 listen 之后 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/serve-idfile.json`、`tests/ctl_test.ta#run_serve_idfile` | W12-1 断言改为「no startup run scan」：启动调用序中 runs 目录 `list` 出现位置 `pos_prefix(...) < 0`（不出现）。B1 round 3 的「registry read before listen」断言随闸门移除废止。 |
| `real/smoke-session-selection` | B1 eval E4 Risks#2（实测假红） | 旧脚本用「mtime 窗口 + WAL body 含 run id」选中并发 agent 的 session；B1 round 3 改为本仓库 sanitized session 根 + 本轮独占 `mktemp` 目标路径作唯一 marker | 无（候选必须唯一） | `tests/real_smoke.sh#main` | 不删除任何既有会话；run id 不再是判据。 |
| `real/smoke-tmpdir-normalize` | 实测假红（B1 round 3 独立 smoke-real 首跑/复跑） | macOS `TMPDIR=/var/folders/.../T/` 拼接后目标路径含 `T//...`，真模型 `read` 报 `invalid path argument`、文件未改；改为先剥尾部 `/` 再 `mktemp` | 无（路径单斜杠） | `tests/real_smoke.sh#TMP_ROOT` | 与 `real/smoke-session-selection` 同为 harness 脆弱性修复；不改产品路径语义。 |

| `e1/port-occupation-stderr` | B1 eval E4 Risks#6（未单独构造端口占用） | `src/transport_stdio.ta:1-2,96-98` fd 1 只写协议 NDJSON；`modules/ctl/serve.ta#start_after_input` listen 失败 → `err_result(2, "listen failed: ...")` | 无（exit/stdout/stderr/id-file 四断言） | `tests/port_occupation_probe.py` | 临时 listen 占满 36000..45999；异常时释放 socket；不并入每次 `smoke-real`。 |
| `ctl/serve-port-exhausted` | 实测 + 规格推导（本轮新发现） | E1 探针占满端口后 `ai serve` 120s 不退出：`reserve_port` 返回 -1，`net_listen(-1)` 实际绑 65535；端口不可用必须在 listen 前拒绝 | `sort:fields`, `replace:HOME`, `trim:trailing` | `tests/vectors/ctl/serve-port-exhausted.json`、`tests/ctl_test.ta#run_serve_port_exhausted` | exit=2、stderr 固定文案、无 listen 调用、无 id-file / run.json 写入。 |



## B2 — `send --wait` 存活性 / 广播背压红绿向量

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
|---|---|---|---|---|---|
| `cli/backpressure-other-subscriber-still-served`, `cli/backpressure-broadcaster-not-blocked` | 设计推导 + 用户验收场景 + TinyActor VM 实测 | `/tmp/task-B2-sendwait.md` Step 1-3（挂死证据 / 类别 (c) / 红绿向量）；`tinyactor/src/vm.c:145-218`（cfunc yield 重放整条 CALL，EAGAIN 的 nil 不返回 TA）；`lib/net.c:836-858`（EAGAIN → `vm_watch_fd` + yield）；原版锚点 `pkg/protocol/acp.go:772-788` + `subcommand/send/send.go:99-165` | 无（布尔断言） | `tests/cli_test.ta#test_write_backpressure` | 16MiB 行喂给不读的 loopback 订阅者；旧实现让广播方 actor 挂在 `net.write` 的 POLLOUT，另一订阅者永远收不到行。修前 FAIL / 修后 PASS（`/tmp/B2-red.log`、`/tmp/B2-green.log`）。不是「EAGAIN 静默丢行」：VM 会重放 write，实测见 `/tmp/B2-rootcause-corrected.md`。 |
| `ctl/send-wait-timing` | 原版锚点 + 设计推导 | 原版 `pkg/protocol/acp.go:772-788`（`_turn_end` → result）、`subcommand/send/send.go:99-165`；`modules/ctl/send.ta:170-183` 同连接 subscribe-before-prompt | 无（文档契约） | `docs/modules/07-ctl-subagent.md#R7.18` | 写明 `from_seq`/`armed`、被设计排除的订阅前窗口、G2.3 无 replay 缓冲、慢订阅者背压不得阻塞广播；不用客户端超时当主修复。 |
| `real/sendwait-stress-10` | 用户验收场景 | `/tmp/task-B2-sendwait.md` Acceptance 4（N=10 连续 `send --wait`，每次 TurnEnd + exit 0） | 无（逐次硬断言） | `tests/sendwait_stress.sh`、`Makefile#test-sendwait-stress` | 默认不在四门跑；`AI6_SENDWAIT_STRESS=1 make check-real` 可选调用。`N` 可由 `AI6_SENDWAIT_N` 覆盖，但不放宽单次的 TurnEnd 断言。 |
| `e2e/prompt-tool-signature`, `real/smoke-prompt-tool-signature` | B1 eval 附录（输入侧修复） | `.pge/eval-B1.md` Round 3 附录 2；`docs/modules/03-tools.md:50-63` 的真实参数名（`edit` 是 `oldText`/`newText`，不是 `old_string`/`new_string`） | 无（只改 prompt 文本） | `tests/e2e/cases/*.json`、`tests/real_smoke.sh#PROMPT` | 仅输入侧写明签名；`max_tool_calls` 断言原值保持 6/4/10，不放宽也不降级为 WARN。 |
| `real/smoke-wal-nonce` | 实测假红（B1 round 3 复跑） | 固定 `calc.py` 文件名会被并发 agent / 本仓文档回显到别的 WAL，导致「本轮 WAL 不唯一」 | 无（随机 nonce） | `tests/real_smoke.sh#NONCE` | 运行期 8 字节随机 nonce 同时用于目标文件与 WAL 定位、`history search` 关键词；不删改既有会话。 |
| `e1/port-probe-occupancy` | B1 eval 附录（探针自身假红） | `.pge/eval-B1.md` Round 3 附录 3；`tests/port_occupation_probe.py` 旧版只占扫描时空闲端口 | 无（占满断言 + 有限重试） | `tests/port_occupation_probe.py#main` | 占不满明确报 `PORT-PROBE-INCONCLUSIVE`（探针抢跑/外部占用）；占满后 serve 仍失败才报 `PORT-PROBE-FAIL: 产品真没拒绝`。 |

## B3 — writer 停/死显式失败 + 三订阅者真实广播向量

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
|---|---|---|---|---|---|
| `cli/three-subscriber-backpressure` | 用户验收场景 + B2 eval 缺口 | 用户 B3 任务书；`.pge/eval-B2.md` V2 Risks#5（只覆盖两订阅者、无真实 subscribe/replay/TurnEnd）与原版锚点 `pkg/protocol/acp.go:772-788`、`subcommand/send/send.go:99-165` | 无（逐条硬断言） | `tests/cli_test.ta#test_three_subscriber_backpressure` | 真实 `server.ta` + 真 TCP：裸 socket 订阅者先不读，agent 经真 server 广播 16×1MiB TextDelta 填满发送缓冲；watch 与 `send --wait` 后订阅；断言三次事件 ack、watch 看到 TurnEnd、send exit=0/reason=done、write_failures=0。修前同步 `send_line` 让广播 actor 卡在 POLLOUT，15 分钟未出结果（`/tmp/B3-red-three.log`，已手动 kill）；修后 PASS（`/tmp/B3-cli-final2.log`）。 |
| `cli/writer-stop-visible` | B2 eval 风险 + 用户验收场景 | `.pge/eval-B2.md` V3 Risks#1：writer 停/死后 `send_line` 仍返回成功；用户 B3 要求写失败必须显式可感知 | 无（整数/布尔断言） | `tests/cli_test.ta#test_writer_stop_is_visible` | 关闭连接后 `send_line` 必须返回负值，`write_failures` 计数 +1；旧实现返回正长度并静默成功（`/tmp/B3-red-initial.log` 的旧向量 FAIL，修后 `/tmp/B3-debug5.log`）。 |
| `ctl/send-wait-timeout-semantics` | B2 eval 文档缺口 + 原版锚点 | `.pge/eval-B2.md` V5/V6：R7.18「没有收到就不返回」与 CLI `--timeout 4m` 字面冲突；`src/main.ta#deadline_for` 与 `subcommand/send/send.go:99-165` | 无（文档断言） | `docs/modules/07-ctl-subagent.md#R7.18` | 超时=exit 2 的兜底，不作为完成信号；`--timeout 0` 关闭兜底，裸 `recv` 可能无限等；不放宽任何 TurnEnd 断言。 |
| `transport/writer-mailbox-unbounded` | B2 eval 风险（只评估） | `.pge/eval-B2.md` V3 Risks#2：长期不读者 + 高频 update 会线性增长 | 无（文档断言） | `docs/modules/09-test-harness.md#writer-mailbox-unbounded` | B3 只记录已知限制与当前量级，不加高水位/丢行；不把「不丢事件」契约改成丢弃恢复。 |

## B3b — 广播投递失败可观测性（server 消费 send_line 返回值）

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
|---|---|---|---|---|---|
| `cli/delivery-failure-observable` | 用户验收场景 + B3 eval caveat + TA 自愈实测 bug | `.pge/eval-B3.md` caveat W1/W2：`server.ta` 丢弃 `deps_send_line` 返回值恒返回 0、`TWriteFailed/write_failures` 只在 transport 与测试消费，writer 死后广播层静默丢行；用户 B3b 任务书第 1-3 条；真实 serve 日志 378 行 `WARN ctl broadcast write failed` / `failed_total=568` | 无（逐条硬断言） | `tests/cli_test.ta#test_delivery_failure_visible`；`docs/modules/07-ctl-subagent.md#R7.19` | 真 TCP：A 先订阅、B 后订阅，停掉 A 的 writer 后经真 server 广播；断言 B 仍收到该行、A 未送达、累计失败数递增、注入的 `ops.warn` 收到含 session 与失败数的 warn。第二轮广播断言 A 已摘除：失败计数不再增长、不再产生 WARN、B 继续收到（修前 `dead subscriber pruned`/`no second warn` FAIL，修后 `cli: PASS` 连跑 3 轮）。warn 只经注入 sink 走 fd2，stdout NDJSON 不变量不变。**非等价**：Go hub 广播写失败只打 debug log、不摘除订阅者；TA 按自愈语义摘除。 |

## W4-1 — 唯一水合解码器（WAL/快照 → `llm.Message`，纯旁路）

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
|---|---|---|---|---|---|
| `hydrate/text-roundtrip` | 原源码 + 规格推导 | 原版 `/Users/genius/project/ai/pkg/session/entries.go:88-103,163-250`（role/content 形状）；`/Users/genius/project/ai/pkg/context/conversion.go:18-113`（role/toolCallId 映射）；`.pge/w4-decisions.md` D7（先旁路） | 无（逐字段字符串断言） | `tests/vectors/hydrate/text-roundtrip.json`；`tests/hydrate_test.ta#run_signatures` | 纯文本 user/assistant 往返；canonical 必须逐字等于 `format.decode_message` 结果。 |
| `hydrate/tool-pair` | 原源码 | 原版 `/Users/genius/project/ai/pkg/context/message.go:34-42,120-145`（ToolCallContent / NewToolResultMessage）；`/Users/genius/project/ai/pkg/context/conversion.go:18-113`；ai6 写侧 `modules/agent/loop.ta:404-420` | 无（签名 + 配对列表） | `tests/vectors/hydrate/tool-pair.json`；`tests/hydrate_test.ta#run_pairs` | toolCall 的 id/name/argumentsJson、toolResult 的 toolCallId/toolName/isError 不丢；thinking 进 reasoningContent。 |
| `hydrate/multi-call-interleave` | 原源码 + 用户验收场景 | 原版 `/Users/genius/project/ai/pkg/context/conversion.go:135-213`（配对规则）；用户任务「多条工具调用+部分失败+交错顺序」 | 无（顺序敏感） | `tests/vectors/hydrate/multi-call-interleave.json`；`tests/hydrate_test.ta#run_pairs` | 解码器不重排、不配对修复；水合后按 id 对账。 |
| `hydrate/stop-reason-legacy` | 原源码 + 用户验收场景 | 原版 `/Users/genius/project/ai/pkg/session/entries.go:163-250`（stopReason 是 omitempty）；用户任务「缺失 stopReason 的旧数据」 | 无 | `tests/vectors/hydrate/stop-reason-legacy.json` | 缺字段解码为空串，不臆造 stop 值。 |
| `hydrate/summaries` | 原源码 | 原版 `/Users/genius/project/ai/pkg/session/entries.go:28-31,88-103,192-243`（COMPACT_PREFIX / compactionSummaryMessage / branch_summary；`entries.go:88-98` 空摘要返回零消息）；ai6 `modules/session/actor.ta:631-655`（lazy 回退前缀 `[Previous conversation summary]`） | 无 | `tests/vectors/hydrate/summaries.json` | 四种摘要形态：compaction entry、branch_summary entry、原版前缀消息、ai6 lazy 前缀消息；摘要文本必须保留；空 compaction/branch 摘要返回零消息（role 为空），由下游跳过。 |
| `hydrate/history-summary` | 规格推导 | `.pge/w4-decisions.md` D2（水合走 replay 快照 + 近期窗口，摘要必须保留）；原版 `/Users/genius/project/ai/pkg/session/entries.go:201-243`（`GetMessages` 跳过零摘要消息） | 无 | `tests/vectors/hydrate/history-summary.json`；`tests/hydrate_test.ta#run_history` | 快照有摘要而窗口没有时补一条；窗口已有摘要时不重复；快照摘要为空时不补零消息。 |
| `hydrate/reasoning` | 原源码 | 原版 `/Users/genius/project/ai/pkg/context/message.go:44-49`（ThinkingContent）；`/Users/genius/project/ai/pkg/llm/types.go:64-107`（reasoning_content 同层回送）；ai6 `modules/llm/types.ta:41-59` | 无 | `tests/vectors/hydrate/reasoning.json` | thinking 块合入 `llm.Message.reasoningContent`。 |
| `hydrate/unknown-block` | 规格推导 + 实测 | `.pge/state.md` Known Issues「A1 Eval 风险 4」；`modules/session/format.ta:247-249` 静默丢弃；用户任务「未知块不许静默丢弃」 | 无 | `tests/vectors/hydrate/unknown-block.json`；`tests/hydrate_test.ta#run_content_types` | 选择原样透传：unknownCount 增加，canonical.content 保留原块。**相对原版 `UnmarshalJSON` 静默跳过属有意偏离**：未知块若被静默丢弃，下一棒水合后写回会永久丢失用户内容；保留原块并计数才能满足「不静默丢弃」的验收，不声称与原版等价。 |

| `hydrate/bad-entry` | 规格推导 | `modules/session/format.ta:294-318` 的 role/content 校验；`.pge/w4-decisions.md` D8（不扩协议） | 无 | `tests/vectors/hydrate/bad-entry.json`；`tests/hydrate_test.ta#run_errors` | 不支持的 role / entry type 显式返回 `bad-entry`，不静默跳过。 |
| `hydrate/top-level-toolcalls` | 原源码 + 规格推导 | `.pge/w4-audit.md:260-261,312`（压缩路径不处理 WAL JSON 的 toolCalls）；ai6 `modules/agent/loop.ta:776-786,801-829`（argumentsJson 形状） | 无 | `tests/vectors/hydrate/top-level-toolcalls.json`；`tests/hydrate_test.ta#run_content_types` | 顶层 toolCalls 合成 toolCall 块进入 canonical，避免二次写回丢信息。 |
| `hydrate/real-sample` | 实测 | 只读复制 `/Users/genius/.ai/sessions/--Users-genius-project-ai--/f2c43600-6411-4655-864c-65042b127056/messages.jsonl` 的 4/5/69/72 行；原版 `/Users/genius/project/ai/pkg/session/entries.go:88-103,163-250` | 无（4 行原文嵌入向量） | `tests/vectors/hydrate/real-sample.json`；`tests/hydrate_test.ta#run_real_sample` | 真实样本抽样：签名 + entry id + canonical 逐字保持；整段语料另由 `AI6_HYDRATE_CORPUS` 可选检查。 |

## W4-2 — 外层 actor `Hydrate` 入口 + trace `actor_pid`

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
|---|---|---|---|---|---|
| `agent/hydrate-entry` | 用户验收场景 + 规格推导 | `.pge/tasks/task-W4-2-hydrate-entry.md`（sentinel 必须进首个请求体、仍恰好一个 TurnEnd）；`.pge/w4-decisions.md` D7（先旁路）；原版 `/Users/genius/project/ai/pkg/session/entries.go:88-103,163-250`；ai6 `modules/agent/hydrate.ta#decode_entry`（W4-1） | `drop:ts`, `sort:fields` | `tests/vectors/agent/hydrate-entry.json`；`tests/agent_test.ta#run_vector` | 空闲外层 actor 先 `Hydrate` 再 enqueue；断言首个 LLM 请求逐字含 sentinel，WAL 只有真实 prompt 的 user/assistant 两行，TurnEnd 恰好 1 次；`actor_pid_same` 断言 turn B/llm_request_json/turn E 的 pid 非空且一致。 |
| `agent/outer-state-accessors` | 规格推导 | TinyActor 无 record update（`/Users/genius/project/tinyactor/docs/ux-log.md` #2）；`.pge/tasks/task-W4-2-hydrate-entry.md` 的机械保险要求 | 无 | `tests/vectors/agent/outer-state-accessors.json`；`tests/agent_test.ta#run_outer_state_probe` | 一次跑完 `OuterState` 全部 14 个字段的 setter/getter；变异验证见 `/tmp/W4-2-red-accessor.log` 与 `/tmp/W4-2-green-accessor.log`。 |
| `scenarios/actor-pid` | 规格推导 + 用户验收场景 | `.pge/w4-decisions.md` D1（只加 trace 字段，不动 wire 协议）、D5（sid→actor 映射）；`.pge/tasks/task-W4-2-hydrate-entry.md`（同 session 同 pid / 不同 session 不同 pid） | `drop:ts`, `sort:fields` | `tests/vectors/scenarios/actor-pid.json`；`tests/scenarios_test.ta#run_actor_pid_vector` | fake LLM + 真实双层 loop：同 session 两次 prompt 的 `llm_request_json.actor_pid` 相同，另一 session 的 pid 不同；turn B/E 与 llm 请求 pid 一致。 |




## W4-3 — Runtime `sid → actor` 映射与 real 驱动路径复用

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `acp/sid-actor-reuse` | 用户验收场景 + 规格推导 | `.pge/tasks/task-W4-3-sid-actor.md`（同 sid 两次 prompt 的 pid 相同、第二次请求体含第一轮 user+assistant）；`docs/archive/tinyactor-rewrite-design.md` D5/D7；`docs/design/architecture.md` I1（turn 不创建/销毁 agent） | `drop:ts`, `sort:fields` | `tests/vectors/acp/sid-actor-reuse.json`；`tests/acp_wiring_test.ta#run_sid_actor_reuse` | fake LLM + 真实 ACP server/agent loop：两次 `session/prompt` 复用同一外层 actor，第二条 `llm_request_json.body.messages` 含第一条 user/assistant；wire 帧无 `actor_pid`，仍恰好两个 TurnEnd。 |
| `acp/sid-actor-isolation` | 用户验收场景 + 规格推导 | 任务书「两 sid 交替 prompt 互不串」；`.pge/w4-decisions.md` D5（禁止把 A 的 actor 交给 B） | `drop:ts`, `sort:fields` | `tests/vectors/acp/sid-actor-isolation.json`；`tests/acp_wiring_test.ta#run_sid_actor_isolation` | A/B 交替四次 prompt：各自 pid 稳定且互不相同；A 的任何请求体不含 B 的 sentinel，反之亦然。 |
| `acp/try-prompt-busy` | 规格推导 | 任务书「忙时行为、queued prompt、cancel、steer 的外部行为必须与现在一致；忙时回落旧行为」；`.pge/w4-decisions.md` D7（先加不删，`TryPromptAgent` 是附加入口） | `drop:ts`, `sort:fields` | `tests/vectors/acp/try-prompt-busy.json`；`tests/acp_wiring_test.ta#run_try_prompt_busy` | 空闲 `spawn_idle` 接受首个 prompt 后，第二次 `try_prompt_if_idle` 必须返回 `false` 且不入队、不改原 turn；调用方据此回落旧 `run_turn`。 |

## W4-4 — 切换 `start_prompt` / `handle_turn_end` 到复用 actor

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `acp/queued-actor-continuity` | 用户验收场景 + 规格推导 | `.pge/tasks/task-W4-4-switch.md` AC1（三次 prompt 含一次排队 → pid 全同、第三次含第一次 user/assistant、各一个 TurnEnd）；`.pge/w4-decisions.md` D5/D7 | `drop:ts`, `sort:fields` | `tests/vectors/acp/queued-actor-continuity.json`；`tests/acp_wiring_test.ta#run_queued_actor_continuity` | 第二条在上一 turn 未结束前发出，走 server pending 队列；出队也经复用入口，不新建 actor。 |
| `acp/cancel-same-actor` | 用户验收场景 + 规格推导（**2026-12-16 期望更新：`next_body_has_partial:false` → `next_body_has_assistant_text:true`**） | 任务书 AC1「cancel 中断后紧接一次 prompt → 仍同一 actor、无半截助手、工具调用不孤立」；`.pge/w4-decisions.md` D3/D5；**期望更新依据** `pkg/agent/loop.go:246-247`（assistant 消息在 `processToolCalls` **之前**就进 `RecentMessages`，cancel 只是让循环停下）+ `docs/modules/06-agent.md` R6.26（P0-1）。原断言写的是「下一条请求体不含该段文本」，它之所以长期为绿是因为 ta 的 P0-1 bug 恒把 calls 分支的 assistant text 写成 `""`；P0-1 修好后该文本必须留在历史里，故改为断言它**在**请求体里 | `drop:ts`, `sort:fields` | `tests/vectors/acp/cancel-same-actor.json`；`tests/acp_wiring_test.ta#run_cancel_same_actor` | 工具回合中途 cancel（LLM 流已 `done`，不是流被砍），已完成一步的 assistant text 与原 user 延续到下一条请求，toolCall/toolResult 仍成对。 |
| `acp/steer-sid-isolation` | 用户验收场景 + 规格推导 | 任务书 AC1「两 sid 交替 4 次，含一条 steer，pid 各自稳定互不串」；`.pge/w4-decisions.md` D5 | `drop:ts`, `sort:fields` | `tests/vectors/acp/steer-sid-isolation.json`；`tests/acp_wiring_test.ta#run_steer_sid_isolation` | steer = cancel 当前 turn 并把新文本排到**同一个** sid actor；不跨 sid 借用。 |
| `acp/actor-reap` | 规格推导 + 用户验收场景 | 任务书 AC2「10 次 prompt 活 actor 数不增长；reap 后 pid 不再出现」；`docs/modules/10-acp.md` §11 生命周期表；`.pge/w4-decisions.md` D7 | `drop:ts`, `sort:fields` | `tests/vectors/acp/actor-reap.json`；`tests/acp_wiring_test.ta#run_actor_reap` | registry 每 sid 只留一条 Pid；`acp_agent_reap_all` 停 actor 并清条目，monitor 观察 Down(Normal)。 |
| `agent/outer-state-setters` | 规格推导 + `.pge/eval-W4-2.md` Risk 2 | 任务书附录 1(a)：原 `agent/outer-state-accessors` 只看最终 14 字段值，`os_set_queue` 漏传 `seq` 仍绿；本向量逐 setter 构造 base 并快照全字段 | 无 | `tests/vectors/agent/outer-state-setters.json`；`tests/agent_test.ta#run_setter_probe` | 任一 setter 漏改/漏透传都会改变固定顺序快照；把 10.2 的「漏改任一必红」表述降级为有条件的准确描述。 |
| `acp/probe-outcomes` | 用户验收 W4-4 必修 B + 规格推导 | 用户补充要求「超时/异型消息必须被明确识别为拒绝，注入陈旧 `PromptAccepted` 后仍能正确拒绝」；`modules/agent/loop.ta` `try_prompt_if_idle_timed`（专用 probe actor + 1000ms 窗口） | `drop:ts`, `sort:fields` | `tests/vectors/acp/probe-outcomes.json`；`tests/acp_wiring_test.ta#run_probe_outcomes` | 忙 → `ProbeBusy`；无应答 → `ProbeTimeout`；陈旧 `PromptAccepted(true)` 被识别为 `ProbeStale`。三种结果都不等于接受，`try_prompt_if_idle` 对所有拒绝返回 `false`。1000ms 是 probe 等待单次回复的上限；超时后调用方记 stderr 并把 prompt 排到同一 actor，不重试 probe。 |


## W4-5 — `session/load` 水合（lazy 数据源 + 同 sid actor + UI replay 保留）

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `agent/hydrate-metadata` | 任务书 W4-5 元数据对账 + 规格推导 | `/tmp/W4-4-report.md` Risks（`Hydrated` 的 `toolName`/`stopReason`/`isError`/摘要/`unknown` 在旧入口外丢弃）；原版 `/Users/genius/project/ai/pkg/context/message.go:34-42,120-145`；ai6 `modules/agent/hydrate.ta` | `drop:ts`, `sort:fields` | `tests/vectors/agent/hydrate-metadata.json`；`tests/agent_test.ta#run_vector` | 新 `HydrateFullAgent` 把完整 `Hydrated` 存入 `OuterState.meta`；首个 LLM 请求仍由 `llm.Message` 投影编码，元数据只保留在 actor 内供观测/后续消费。 |
| `acp/session-load-hydrate` | 用户验收 W4-5 fake L2 + 规格推导 | 任务书「首个 `llm_request_json.messages` 等于 `replay(store)` 可见集、同 sid 后续 pid 不变、replay 帧顺序不变、重复 load 语义明确」；`.pge/w4-decisions.md` D2/D5/D8；原版 `/Users/genius/project/ai/pkg/protocol/acp.go:325-351`、`/Users/genius/project/ai/pkg/app/rpc_helpers.go:99-147` | 无 | `tests/vectors/acp/session-load-hydrate.json`；`tests/acp_wiring_test.ta#run_session_load_hydrate` | 水合先于 replay；水合目标为 registry 中该 sid 自己的 pid（无则新建），忙时 `-32600` 不变；重复 load = 覆盖，第二次水合把首个请求换成新摘要/sentinel；UI replay 仍跳过 compaction summary。 |

## W4-6 — 真模型 G4.2/4.3/4.5/4.6 与 session 切换/压缩修复

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `w4-g4-2-double-loop-real` | 用户验收场景 + 原源码 | `.pge/tasks/task-W4-6-real-vectors.md` G4.2（`.pge/w4-audit.md:351`）；原版 `pkg/agent/loop.go` 内层工具回合循环 | `drop:ts`（帧时序单独断言）, `filter:traceId` | `tests/e2e/cases/w4-g4-2-double-loop-real.json`；`tests/e2e/run_cases.py#run_acp_case(kind=double_loop)` | 硬断言 `_turn_end=1`、read tool_call=3、tool_call_update=3、`llm_request_json=4`、`trace turn|E=1`；ai6 不落 `events.jsonl`，用前两项作严格等价物并 WARN 说明。模型是否逐行报出三文件内容只 WARN。 |
| `w4-g4-3-max-turns-real` | 用户验收场景 + 原源码 | 同任务书 G4.3；`.pge/w4-decisions.md` D4（进程级 `AI6_MAX_TURNS`，不加 wire 字段）；原版 `pkg/agent/loop.go:66-67` | `drop:ts`, `filter:traceId` | `tests/e2e/cases/w4-g4-3-max-turns-real.json`；`tests/e2e/run_cases.py#run_acp_case(kind=max_turns)` | 硬断言 `llm_request_json=2`、无第三次、`TurnEnd(max_turns)=1`、WAL 含 `max turns reached`。RED 证据：不带 `kind` 时断言未生效（`/tmp/W4-6-red2.log`，`llm_requests=5`）；补 `kind` 后红，实现后绿。 |
| `w4-g4-5-cancel-real` | 用户验收场景 + 原源码 | 同任务书 G4.5（工具执行中 cancel；D3 不新增 turn 级 cancel entry）；原版 `pkg/protocol/acp.go:630-648,760-789` | `drop:ts`（cancel 与 tool_call 的先后用时间值断言）, `filter:traceId` | `tests/e2e/cases/w4-g4-5-cancel-real.json`；`tests/e2e/run_cases.py#run_acp_case(kind=cancel)` | 硬断言 cancel 在 tool_call 之后、`stopReason=cancelled`、`_turn_end=1`、`tool.cancel=1`、WAL `assistant(tool_calls)` + 合成 `Command canceled.`。trace 多进程截断由 before/after/case 三份文件对账。 |
| `w4-g4-6-ordering-real` | 用户验收场景 + 规格推导 | 同任务书 G4.6（并发抓 `send --wait` 输出与 `messages.jsonl`，重复 3 次无翻转）；`docs/modules/10-acp.md` §11 落盘顺序 | `drop:ts`（比较相对先后），`filter:traceId` | `tests/e2e/cases/w4-g4-6-ordering-real.json`；`tests/e2e/run_cases.py#run_acp_case(kind=ordering)` | 硬断言每次 `_turn_end` 时 WAL 已含最终 assistant 文本，且 response 帧时间 ≥ `_turn_end` 帧时间，3/3 全真。 |
| `deps/switch-session-id` | 规格推导 + 用户验收场景 | W4-5 缺口：`/new`、`/resume`、ACP `session/load` 只切 `sid_box` 不改 session actor 的活动 sid；`docs/modules/10-acp.md` §12 | 无 | `tests/deps_test.ta#switch_session_id_vector` | 断言 box 与目标 WAL 同时切换、旧 WAL 不变、后续 append 落到目标。变异（去掉 `session_actor.switch_session`）三条红：`/tmp/W4-6-mut-switch.log`。 |
| `deps/compact-small` | 规格推导 + 用户验收场景 | W4-5 缺口：可见消息 <5 时 `archive_old_messages` 为空、不建目录，`/compact` 快照写 `compactions/` 失败；`modules/session/actor.ta` `CompactMsg` | 无 | `tests/deps_test.ta#compact_small_vector`；`tests/session_test.ta#check_switch_session` | 断言 `/compact` 返回 `Compacted: 1 -> 1 messages`、compaction=1、`mkdir:.../compactions` 至少一次。变异（去掉 `CompactMsg` 的无条件 mkdir）该断言红：`/tmp/W4-6-mut-mkdir.log`。 |
| `transport/framing-split-fake-conn` | 规格推导 + 实测 | `.pge/tasks/task-W2-1-conn.md` 行为 1/2/4(a)；原 `src/acp_io.ta:18-35`；`/tmp/W2-1-baseline-bytes.txt` 真 stdio initialize 原始字节 | 无 | `tests/vectors/transport/framing-split-fake-conn.json` | 同一帧在 fake stdio / fake socket 两份 Conn 下分片聚合；`writes=1` 指每 Conn 写出一帧，逐字节比较，不改 wire。 |
| `transport/framing-tail-eof` | 规格推导 + 实测 | `.pge/tasks/task-W2-1-conn.md` 行为 4(b)；原 `src/acp_io.ta:53-55`；`/tmp/W2-1-baseline-tail.txt` 真 stdio 半帧 EOF 原始输出 | 无 | `tests/vectors/transport/framing-tail-eof.json` | 尾部无换行半帧 EOF 后每 Conn 只产生一个 `-32600`（`writes=1`），不得产生合法 result。 |
| `transport/conn-write-failure` | 规格推导 | `.pge/tasks/task-W2-1-conn.md` 行为 3「写失败可见」；窄 Conn 的 `write_line` 返回 `0/-1` | 无 | `tests/vectors/transport/conn-write-failure.json` | 写失败必须返回 -1；静默成功变异会使本向量变红。 |
| `transport/conn-identity-close` | 规格推导 + 原源码 | `.pge/tasks/task-W2-1-conn.md` 窄 Conn 契约；原 `modules/acp/server.ta` EOF 分支 | 无 | `tests/vectors/transport/conn-identity-close.json` | 两个 fake Conn 身份不同；EOF 后 server 调用 shutdown 与 close，wire 不变。 |

## W2-2 — Hub 多连接路由（fake Conn 驱动）

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `transport/hub-response-routing` | 原版测试 | `/Users/genius/project/ai/pkg/transport/hub_test.go:TestHubResponseRouting` | 无 | `tests/vectors/hub/response-routing.json`；`tests/acp_hub_test.ta#test_response_routing` | 两条连接用相同 `id=1`；Hub 内部 id 必须不同，response 只回原连接且外层 id 恢复为 1；逐字节断言 wire 帧。 |
| `transport/hub-notification-broadcast` | 原版测试 | `/Users/genius/project/ai/pkg/transport/hub_test.go:TestHubBroadcastNotification` | 无 | `tests/vectors/hub/notification-broadcast.json`；`tests/acp_hub_test.ta#test_broadcast_notification` | 无 id 的 `session/update` 广播给所有已连接 Conn，逐字节断言两路帧一致。 |
| `transport/hub-load-routing` | 原版测试 | `/Users/genius/project/ai/pkg/transport/hub_test.go:TestHubLoadRouting` | 无 | `tests/vectors/hub/load-routing.json`；`tests/acp_hub_test.ta#test_load_success` | load 期间 update 缓冲；成功时按原顺序只回放给发起者再回原 id 的 response，另一连接收不到。 |
| `transport/hub-load-failure-broadcast` | 原版测试 | `/Users/genius/project/ai/pkg/transport/hub_test.go:TestHubLoadFailureBroadcastsBufferedUpdates` | 无 | `tests/vectors/hub/load-failure-broadcast.json`；`tests/acp_hub_test.ta#test_load_failure_broadcasts` | load 期间缓冲的 update 在 error response 时必须广播给所有连接；response 只回发起者且恢复原 id。 |
| `transport/hub-load-disconnect-drops` | 原版测试 | `/Users/genius/project/ai/pkg/transport/hub_test.go:TestHubLoadDisconnectDropsReplay` | 无 | `tests/vectors/hub/load-disconnect-drops.json`；`tests/acp_hub_test.ta#test_load_disconnect_drops` | 发起 load 的连接中途 EOF 后，缓冲 update 与 response 都不得重放到其他连接；该连接进入 removed 列表。 |
| `transport/hub-close-unblocks-read` | 原版测试 | `/Users/genius/project/ai/pkg/transport/hub_test.go:TestHubCloseUnblocksRead` | 无 | `tests/vectors/hub/close-unblocks-read.json`；`tests/acp_hub_test.ta#test_close_unblocks_read` | Close 必须让阻塞中的 ReadMessage 收到 eof（原版 io.EOF），且 close 返回 0。 |
| `transport/hub-write-failure-isolation` | 规格推导 + 原源码 | 任务书 W2-2 行为 4；`/Users/genius/project/ai/pkg/transport/hub.go:broadcast/routeResponse/removeConn` | 无 | `tests/vectors/hub/write-failure-isolation.json`；`tests/acp_hub_test.ta#test_write_failure_isolation` | 写失败返回 -1、失败连接被移除且不再收到帧；其他连接仍收广播和后续 response。原版仅 slog 记录，ai6 用 `hub.removed` 暴露同一事实。 |
| `transport/hub-write-stall-bounded` | 规格推导（ai6 健壮性补强，偏离登记） | 2026-02 PID 55423 卡死事故：hub `write` 同步收口无界，`write_once` 卡在对端不读的 socket 时上游 ACP server actor 永久阻塞；原版 Go goroutine + OS 缓冲天然有界，无对应原版行为 | 无 | `tests/vectors/hub/write-stall-bounded.json`；`tests/acp_hub_test.ta#test_write_stall_bounded` | 对端卡死时写在 `WRITE_STALL_MS` 内返回 -1，卡死 slot 被 fail_slot 移除，健康连接不受影响，后续请求仍正常路由。 |
## W2-3 — run 目录 Unix socket 与 `ai acp` 注册

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `transport/unix-control-path` | 原版磁盘形制 + 裁定 | `/Users/genius/project/ai/pkg/transport/unixsocket.go` + `pkg/ctl/run.go`；`.pge/w2-decisions.md` D11 | 无 | `tests/vectors/unix/control-path.json`；`tests/acp_socket_test.ta#case_path` | D11 裁定 `control.sock`；命名已按 D11 统一为 `control.sock`（W2-5）。 |
| `transport/unix-mode-0600` | 原版实现 + T-UDS | `pkg/transport/unixsocket.go:25-41`；`/tmp/T-UDS-report.md` §实现要点（listen 后强制 0600） | 无 | `tests/vectors/unix/mode-0600.json`；`tests/acp_socket_test.ta#case_mode` | 权限由 TinyActor `net.listen_unix` 保证；ai6 不再手写 chmod。 |
| `transport/unix-stale-rebind` | 原版实现 + T-UDS | `unixsocket.go` stale 探测；`/tmp/T-UDS-report.md` §stale 清理 | 无 | `tests/vectors/unix/stale-rebind.json`；`tests/acp_socket_test.ta#case_stale` | 模拟 kill -9：fd 已关但 socket 文件残留；下次 listen 自行清理重建。 |
| `transport/unix-live-in-use` | T-UDS 语义 + 原版 bind 冲突 | `/tmp/T-UDS-report.md` §错误区分（活 socket 探测 → `'in_use`）；`unixsocket.go` | 无 | `tests/vectors/unix/live-in-use.json`；`tests/acp_socket_test.ta#case_live` | 活 socket 不抢占；stale 探测留下的立即 EOF 连接由 accept 循环无害关闭（见下一行）。 |
| `transport/unix-accept-eof-harmless` | T-UDS 副作用 + 任务书目标 | `/tmp/T-UDS-report.md` §活 socket 探测副作用；`task-W2-3-socket.md` 目标 4 | 无 | `tests/vectors/unix/accept-eof-harmless.json`；`tests/acp_socket_test.ta#case_accept_eof` | 立即 EOF 连接只关闭自己，后续连接仍能经 Hub 投递一行。 |
| `transport/unix-close-mailbox` | 实测 + 规格推导 | #547 排查：Hub 的 `fail_slot` 调 `conn.close` 时，裸接收曾取走并发的 `ReadReq` | 无 | `tests/vectors/unix/close-mailbox.json`；`tests/acp_socket_test.ta#case_close_mailbox` | 真实 UDS 关闭前后向同一调用方投递两帧；关闭只取专属确认，其他帧顺序不变。 |
| `transport/unix-close-removes-socket` | 原版退出清理 + 任务书目标 | `pkg/ctl/run.go` 正常退出移除 socket；`task-W2-3-socket.md` 目标 1 | 无 | `tests/vectors/unix/close-removes-socket.json`；`tests/acp_socket_test.ta#case_close_removes` | `Server.close()` 后 `fs.stat` 必须 Err；kill -9 不走此路径，由 stale rebind 覆盖。W2-5 删除从未被 `accept_loop` 接收的 `StopAccept` 声明与发送点；停止仍由 `close(fd)` 唤醒 `net.accept` 返回 -1，本向量与 `make test` 全绿证明删除后行为不变。 |

补充（无独立向量文件，取证见 e2e 与实现）：

- `serve` / `ai acp` 的 `run.json` 多出 `acpSocket` 字段；`ai acp` 的 `socket` 为空（不开 legacy TCP），其余字段与 `serve` 同形制。来源是任务书目标 3 与原版 `pkg/ctl/run.go` 的 run 登记；理由：两个入口必须同形制才让 `ai ls` 看到，但本棒不切换 `send/watch/kill` 的连接方式。
- `src/deps.ta` 的 `stop` actor 在收到 shutdown 后回传 `'stopped` 给 `wait_stop`，使正常退出的 socket 清理路径可达。来源是原版 `pkg/app/kill.go` 的 shutdown → wait 语义 + 任务书目标 1；旧实现靠 killctl 5s 后 SIGKILL 兜底，不会执行 close。

## W2-4 — ACP client seam（send/watch/kill 走 ACP，legacy 只读兼容）

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `acp/client-route` | 原源码 + 规格推导 | `subcommand/send/send.go`、`subcommand/run/watch_model.go`；Q2、R10.26 | 无 | `tests/vectors/acp/client-route.json`；`tests/acp_client_test.ta#case_route` | 非空 `acpSocket` 指定 ACP；在线 `send/watch` 缺 session、文件或握手失败时不转 TCP。与 Go 的偏离：TA 未声明 ACP 的 run 仍兼容 TCP，`kill` 保留原有故障清理分支。`ls` 标记只追加不替换两列。 |
| `acp/client-frames` | 任务书 + 既有 wire 词表 | `.pge/tasks/task-W2-4-acp-client.md` §目标 1；`modules/acp/protocol.ta` 的 envelope/method 构造与 `validate_prompt`/`prompt_text` | 无 | `tests/vectors/acp/client-frames.json`；`tests/acp_client_test.ta#case_frames` | `initialize` → `session/new`（绑定 server 的 session state）→ `session/prompt`；watch 走 `session/load`；`session/cancel` 是 notification。prompt 正文用 ACP `prompt` block 而非 `text`，否则服务端 `prompt_text` 读到空串。W2-5 补 `tests/acp_client_test.ta#no_ctl_frames`：新 run 活动链（watch/send/cancel actor）发往 ACP Conn 的帧里 `subscribe`/`prompt`/`shutdown`/`cancel` 四种 ctl 方法各 0 条；来源是任务书 W2-5 目标 A 与 `.pge/w2-decisions.md` D12（新 run 活动链只用 ACP）。legacy TCP listener 仅服务握手失败降级与旧 run，保留（见 W2-4 补充段）。 |
| `acp/client-compat-map` | 现有消费者断言 + 受限映射推导 + 原源码 | `tests/e2e/run_cases.py`、`tests/real_smoke.sh`、`tests/daily_smoke.sh`、`tests/sendwait_stress.sh` 的 `"type":"TurnStart|TextDelta|ToolStart|ToolEnd|TurnEnd"` 与 `params.event.type`；原版 `/Users/genius/project/ai/pkg/agent/event.go:204-213` 的 `Args map[string]interface{}` 与 `subcommand/run/tui/event_parser.go:465` 的 `formatToolDetail` | 无 | `tests/vectors/acp/client-compat-map.json`；`tests/acp_client_test.ta#case_compat` | 只映射现有消费者依赖的事件；回放里的 user chunk 不可见，live prompt echo 合成 TurnStart；G3.6 完整词表留 W3；#471：`ToolStart` 的 `rawInput` 在 stdout 事件里保持 JSON 对象（不再是 JSON 字符串），TUI 才能显示 `command=...`。 |
| `acp/client-usage-update` | 实测 + 事实更正 + 规格推导 | 原版锚点 `/Users/genius/project/ai/pkg/protocol/acp.go:679-684`：`used=Message.Usage.TotalTokens`、`size=app.ContextWindow()`；ai6 legacy `TokenUsage(input, output)` 的语义来自 LLM token 计数；W2-4b 真实 smoke 三条 `TokenUsage` 均 `input==output==size`（反证）；映射形状锚点 `modules/ctl/protocol.ta#event_to_json:45`（`TokenUsage` 形状在 `:71-74`） | 无 | `tests/vectors/acp/client-usage-update.json`；`tests/acp_client_test.ta#case_compat` | **非等价，仅形状借用**：`used/size` 是上下文窗口用量，不是 token 计数；为避免破坏既有兼容行而塞进 `TokenUsage(input, output)`。W3 引入独立 `ContextUsage{used,size}` 并停止复用；保留期间下游不得把 `output` 当输出 token 读。 |
| `acp/send-nonwait-fire-and-forget` | 原版锚点 + 事实更正 + 实测 | 原版 `/Users/genius/project/ai/subcommand/send/send.go:83-89` 非 `--wait` 调 `PromptAsync` 后立即打印 `message sent to run` 并退出；`/Users/genius/project/ai/pkg/protocol/acp_client.go:280-296#requestAsync` 写完帧即返回、不等 JSON-RPC result。W2-4b 曾错误声称原版也等回执，W2-4c 撤销该行为回归；`/compact` 后的 WAL 竞态改由 `tests/real_smoke.sh` 有界轮询解决 | 无 | `tests/vectors/acp/send-nonwait-fire-and-forget.json`；`tests/acp_client_test.ta#case_send_nonwait_fire_and_forget` | 非 `--wait` 写完 `session/new` + `session/prompt` 帧即 done，不依赖 result / TurnEnd；斜杠命令同样立即返回。legacy ctl 路径仍以 result 收口，属既有差异，保留给 W3 收口，不在此轮改 legacy。变异：把 `send_start` 改回「只等回执才 done」即红。 |
| `acp/send-write-failure` | 原版锚点 + 实测 + 规格推导 | 原版 `/Users/genius/project/ai/subcommand/send/send.go:84-87`：写错误 `fmt.Fprintf(os.Stderr, "error sending message: %v\n", err)` 后 `os.Exit(1)`；`/Users/genius/project/ai/pkg/protocol/acp_client.go:280-296#requestAsync` 写完帧即返回。ai6 窄 Conn 的 `write_line` 返回 `0/-1`（`docs/modules/10-acp.md` R10.13） | 无 | `tests/vectors/acp/send-write-failure.json`；`tests/acp_client_test.ta#case_send_write_failure` | `session/new` / `session/prompt` 写失败时不打印成功 ack，非零退出且 stderr 含 `error sending message: write <stage> failed`；`--wait` 同理。同向量另含 `watch` 的 `session/load` 与 `kill` 的 `session/cancel`：两者也被静默吞过，现按同一原则返回非零 + 可读错误，但不改其它错误处理分支。变异：撤掉 `send_start` / `send_loop` / `watch_loop` / `cancel` 的写结果判断即红（`ctl/kill-acp-write-failure` 另验 `stop_with` 忽略 `cancel_code` 即红）。 |
| `acp/mailbox-rpc-events` | 规格推导 + 实测锚点 | W2-4b「RPC 回复与 agent 事件同时在邮箱里时，两者都不丢、顺序不乱」；`/tmp/T-ADT-indep.md` diag11 `TADT-WRITE-STOLE-TOOLEND×2`、diag8 `WriteReply×3`/`Ack×25` | 无 | `tests/vectors/acp/mailbox-rpc-events.json`；`tests/acp_hub_test.ta#case_mailbox_rpc_events` | 同一 actor 邮箱里先排 RPC 触发再排 `types.TurnEventValue(ToolEnd)`；写 RPC 的同步收口必须只认自己的回复类型，事件留给顶层 receive。变异：把 hub 的 `receive` 改回 `recv()` 即红。 |
| `acp/replay-completed-turn` | 实测 W2-4b L3 smoke + 原源码 + 规格推导 | 真实 WAL `~/.ai/sessions/.../messages.jsonl` 的 assistant.content 含 `{type:toolCall,arguments:{...}}`，旧 ai6 只读 `payload.toolCalls`；原版 `/Users/genius/project/ai/pkg/protocol/acp.go:350-443` replayHistory 从 content 里的 ToolCallContent 发 `tool_call`/`tool_call_update`；`docs/modules/10-acp.md` R10.8/R10.17、`tests/ORIGIN.md` `ctl/watch-follow-exit` | 无 | `tests/vectors/acp/replay-completed-turn.json`；`tests/acp_replay_test.ta#run_completed_turn_replay` | 已完成 turn 的 WAL 回放顺序为 user→tool_call→tool_call_update→agent→`_turn_end`→available_commands；`_turn_end` 是 ai6 从终态 assistant 消息推导的扩展帧（形状沿用 `acp.turn_end_update`），不是原版 replayHistory 行为。未完成的 turn（末条 assistant 仍为 tool_calls）不补，避免 watch 早退。 |

| `acp/client-bounded-wait` | 任务书 + B3.2 有界等待纪律 | `.pge/tasks/task-W2-4-acp-client.md` §目标 5；`tests/harness.ta` 的 `wait_call` | 无 | `tests/vectors/acp/client-bounded-wait.json`；`tests/acp_client_test.ta#case_bounded_wait` | UDS 连上但永不回 initialize 时也必须超时并返回可读错误，禁止静默挂起。 |
| `acp/client-render` | 原源码 + I-3 行为改动登记 | `/Users/genius/project/ai/subcommand/run/watch_model.go:414,561-589,696-760`（`ParseACPUpdate` / `prettyEvent` / `followWatchSummaryWithReason`）；`docs/modules/07-ctl-subagent.md` R7.3；`modules/ctl/render.ta#render_step`/`render_commit`/`render_end`（**#596 起自 `modules/acp/client.ta` 下沉到 ctl 层，两面共用**） | 无 | `tests/acp_client_test.ta#case_render_pretty`/`case_render_summary`/`case_render_turn_error`（向量 `tests/vectors/acp/client-frames.json` 只供 header）；`tests/cli_test.ta#test_legacy_watch_pretty_renders`（**#596**：legacy ctl 面 watch_render 接线真渲染断言）；`tests/cli_test.ta#test_legacy_watch_summary_done_disconnect`（follow 收到 TurnEnd 后 summary 仅输出一次，迟到断连不改变成功退出码） | `--pretty` 渲染成原版同款对话文本（`user:`/`thinking`/`  tool: <name> start|done` 与 `ctl: ai: turn complete` / `ai: turn ended with error: <msg>`）；`--summary` 只吐最终 assistant 文本，取文本优先级对齐原版 `followWatchSummaryWithReason`（未 ended 打 current/`sum`，ended 打 last）；已知偏离：ta 用 `buf` 缓冲、块切换才落盘，原版逐 chunk `fmt.Print`。 |
| `ctl/run-json-session-field` | D15 裁定 + 原版同名字段 | `.pge/tasks/task-W2-4-acp-client.md` §目标 4；原版 `pkg/ctl/run.go` 的 `session` | 无 | `tests/vectors/ctl/run-json-session-field.json`；`tests/ctl_test.ta#case_session_field` | 本棒只补 `session`，其他字段差异逐项登记如下，完整 G3.1 留 W3。 |
| `ctl/kill-acp` | 任务书 + R7.9 收尾语义 | `.pge/tasks/task-W2-4-acp-client.md` §目标 1/2；`docs/modules/07-ctl-subagent.md` §5 R7.9 | 无 | `tests/vectors/ctl/kill-acp.json`；`tests/ctl_test.ta#run_kill_acp` | 新 run 用注入的 `session/cancel` 回调替代 legacy `shutdown`，wait/kill/release/stopped 收尾不变。 |
| `ctl/kill-acp-write-failure` | 原版写失败语义 + R7.9 收尾语义 | `/Users/genius/project/ai/subcommand/send/send.go:84-87` 写失败非零；`.pge/tasks/task-W2-4-acp-client.md` §目标 1/2；`docs/modules/07-ctl-subagent.md` §5 R7.9；ai6 `modules/ctl/kill.ta#stop_with`、`modules/acp/client.ta#cancel` | 无 | `tests/vectors/ctl/kill-acp-write-failure.json`；`tests/ctl_test.ta#run_kill_acp` | `session/cancel` 写失败时 kill 返回 1，但仍执行 wait/kill/release/stopped；legacy shutdown 回调吞掉自身写结果，既有行为不变。变异：把 `stop_with` 改回忽略 `cancel_code` 即红。 |



### W3-1：run.json 形制与 `ai ls` 状态收敛（D20/D21）

| 向量 ID | 来源类型 | 来源（文件:行号 / 符号） | 归一化 | 向量文件 / 用例 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `ctl/run-json-shape-w31` | 原源码 + 已定裁定 | `/Users/genius/project/ai/subcommand/run/tui/meta.go:27-38,300-316`、`subcommand/run/run.go:248-262`；`.pge/w3-decisions.md` D20 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/run-json-shape-w31.json`；`tests/ctl_test.ta#run_run_json_shape_w31` | 原版九字段 + ai6 四别名同写；`createdAt` 与 `started_at` 同源同刻。 |
| `ctl/ls-scan-six-w31` | 原源码 + 验收场景 | `/Users/genius/project/ai/subcommand/ls/ls.go:15-80,122-178`；任务书验收 1/6 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/ls-scan-six-w31.json`；`tests/ctl_test.ta#run_ls_scan_w31` | `ls` 只扫 `runs/*/run.json`，六 run 全列出；无 `registry.json` 也能工作；保留 ` acp`/` legacy`。 |
| `ctl/ls-pid-failed-w31` | 原源码 | `/Users/genius/project/ai/subcommand/ls/ls.go:52-58`、`meta.go:138-173`；D21 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/ls-pid-failed-w31.json`；`tests/ctl_test.ta#run_ls_reconcile_w31` | `running` 且 PID 死 → 写穿 `failed` + `finished_at=now`，不再写 `stale`。 |
| `ctl/ls-pid-reuse-w31` | 原源码 | `/Users/genius/project/ai/subcommand/ls/ls.go:52-58`、`meta.go:138-173,207-220`；D20 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/ls-pid-reuse-w31.json`；`tests/ctl_test.ta#run_ls_reconcile_w31` | PID 存活但 `pid_start_time` 偏差 >1s → 写穿 `failed`；取不到 start time 也不静默判活。 |
| `ctl/ls-output-parity` | 实测（2026-12-10） | `/Users/genius/project/ai/bin/ai ls` 在隔离 HOME 的 5-run fixture 上逐字采集（`subcommand/ls/ls.go:15-178` emitTable/emitJSON + `tui/meta.go:141-173` + `tui/agent_end.go:129-167` FindLastAgentEndFast + `pkg/truncate` truncateStr）；黄金文件 `/tmp/ls-golden-default.{table,json}`、`/tmp/ls-golden-all.{table,json}` | `drop:age`, `trim:trailing` | `tests/vectors/ctl/ls-output-parity.json`；`tests/ls_output_test.ta#main` | F-GS7-1 输出面：表头/列宽（ID 6 截断、STATUS 12、NAME 30）/ANSI 色/truncateStr/formatAge 与 `--json` 的 RunMeta+age+status+end 字段序逐字对齐原版。run 状态派生：running+末条 agent_end(success)→idle；--json 里 success=false→error（表格仍 running）。fixture 全存活 → 无写穿（断言 write 调用数=0）。W8-2 的 session 末列在此输出面按实测移除，本条为权威（见 W8-2 偏离登记的时效注记）。 |
| `ctl/kill-terminal-killed` | 已定裁定 | `.pge/w3-decisions.md` D21/D23；`docs/design/agent-control.md:43` | 无 | `tests/vectors/ctl/kill-*.json`、`tests/daily_smoke.sh`、`tests/real_smoke.sh` | `stopped` / `stale` 不再是落盘状态；kill 终态写 `killed`。 |

改前 → 改后断言（均因对齐原版行为而改）：

| 改前断言 | 改后断言 | 原版来源 / 理由 |
| --- | --- | --- |
| `run.json` 只含 6 字段，内部 meta 计数 6 | 13 字段（原版 9 + ai6 四别名），计数 13 | `meta.go:27-38`；D20「保留别名、同源同步写」 |
| `ls` 把死 PID 的 `running` 标 `stale`，且只读不写 | 写穿 `run.json.status=failed` + `finished_at=now` | `ls.go:52-58`；D21 禁 `stale` 落盘 |
| kill 终态 `stopped` | kill 终态 `killed` | `meta.go:20-25`；`agent-control.md:43`；D21/D23 |
| `registry.json` 与 `status.json` 参与并集，缓存可凭空造出可见 run | 只扫 `runs/*/run.json`，缓存缺席不产生条目 | `ls.go:15-80`；D20「run.json 唯一权威」 |
| 准入前 `read|registry.json` 必须发生 | 准入前 `list|<runs_root>` 必须发生 | `ls.go:15-30`；D20 缓存降级 |
| 旧 ctl fixture 的 `run.json` 无 `status` 字段 | fixture 补 `status`（由同目录 `status.json` / registry 同源回填） | D20 要求每个 run.json 自述状态；不改断言期望值，只补被测事实 |
| `kill-stale` stderr/ls 词 `已清理 stale run` | `已清理 failed run` | D21 落盘词表；消息同步，避免控制台残留臆造态 |
| `serve-idfile` 的 `createdAt` 是 fake `now` 字符串（毫秒或 RFC3339） | `createdAt` 等于 `started_at` 的字符串形式 | D20「别名与规范字段同源同步写」；原版 `meta.go:27-38`；真机 smoke 曾出现秒/毫秒漂移，见下方 RED 日志 |

补充：旧 run.json 缺 `pid_start_time` 时退化为只看 `kill -0`；这是兼容性降级，不是「检测通过」。新 run 必写该字段（`serve` / `ai acp`），并由 `ps -o lstart=` 注入面取值。原版锚点 `meta.go:138-173,207-220`。

补充：真实 `serve` 的 `createdAt` 由 `started_at`（秒）派生，不再用 `now_ms()`（毫秒）字符串；此前真机 run.json 出现 `createdAt=1796054019321` / `started_at=1796054019`，违反 D20「同源同步写」与任务书验收 2。RED 日志 `/tmp/w31-smoke-red2.log`；来源 `meta.go:27-38` + D20。

补充：`tests/daily_smoke.sh` 断言 `pid_start_time > 0`；本机中文 locale 下 `ps -o lstart=` 输出「一 11/30 ...」，旧 seam 解析失败写 0，使 PID 复用检测退化为只查 `kill -0`。修复为 `/usr/bin/env LC_TIME=C ps -o lstart= -p <pid>`，与原版 `getProcessStartTimePS` 强制 C locale 的作法一致（`/Users/genius/project/ai/subcommand/run/tui/meta.go:207-220`）。RED 日志 `/tmp/w31-smoke-red.log`，GREEN 日志 `/tmp/w31-smoke3.log`。

补充：展示派生词 `idle` / `dead` / `error` 的来源为 `/Users/genius/project/ai/subcommand/ls/ls.go:99-109,136-147,160-178`；本棒只派生 `dead`（`running` 且 PID 已死且写穿失败时），`idle` / `error` 需要 `events.jsonl`，属 W3-2 边界，不落盘。


### run.json 字段差异逐项登记（D15 范围，W3-1 已收尾）

| ai6 当前字段 | 原版字段 | 本棒处理 | 来源 / 理由 |
| --- | --- | --- | --- |
| `createdAt` | `started_at` | W3-1 起同源同步写：两者表示同一时刻（别名保留） | 原版 `subcommand/run/tui/meta.go:27-38`；裁定 D20。 |
| 无 | `finished_at` | W3-1 补齐，初始 0，终态由 `ls`/`kill` 写穿 | 原版 `meta.go:27-38,190-202`；裁定 D20/D21。 |
| 无 | `pid_start_time` | W3-1 补齐，由注入的 `ps -o lstart=` seam 写入；取不到按 failed 收敛 | 原版 `meta.go:138-173,207-220`；裁定 D20。 |
| 无 | `cwd` | W3-1 补齐，由注入的 cwd seam 写入 | 原版 `meta.go:27-38,300-316`；裁定 D20。 |
| 无（状态在 `status.json` / `registry.json`） | `status` | W3-1 补齐，`run.json` 为唯一权威；落盘四态 | 原版 `meta.go:20-25`；裁定 D20/D21。 |
| 无（现改为新增） | `session` | **本棒新增**，值 = `session-<id>-<createdAt>`（`serve`）或注册时的活动 sid（`ai acp`） | D15 明确授权；ACP `session/load` 必须拿到 sid。 |
| `socket` | 原版 loopback 控制地址 | 保留 | 握手失败降级路径仍依赖它；daily_smoke 的 cache probe 也依赖它。 |
| `acpSocket` | 原版 UDS 控制地址 | 保留 | W2-3 写入；W2-4 作为 ACP 路径判定依据。 |

补充（无独立向量文件，取证见 L1 actor 用例与 L3 日志）：

- 真实 `Conn.read_line` 每次只投递一帧；ACP actor 每收到 `conn.Line` 必须续读，否则 `send --wait` / `watch --follow` 会在第一帧后永久挂起。来源是 L3 `send --wait` 超时复现与 streaming L1 actor 用例；理由：受限等待纪律（B3.2）要求有界且可收敛。
- ACP `session/update` → ctl 事件行的兼容映射只覆盖 `agent_message_chunk`、`agent_thought_chunk`、`tool_call`、`tool_call_update`、`_turn_end` 与 live `user_message_chunk` 合成的 `TurnStart`。来源是四个现有消费者脚本实际依赖的事件词表；理由：先切 transport 又不破坏 stdout 形状，完整事件词表收敛（G3.6）留 W3。
- `ai ls` 只在有 `status.json` 的真实 run 上追加 ` acp` / ` legacy` 第三列；fake ctl 向量里只有 `registry.json` 与 `run.json`，因此仍保持原有两列。来源是任务书 §目标 4「只做加法，原有两列不动」；理由：不修改既有 ctl 向量的期望值。

### W3-1b：真实端点门禁默认模型切换（测试夹具环境变更，非行为等价性改动）

| 项目 | 内容 |
| --- | --- |
| 来源类型 | 实测（provider 废弃通知 + 候选表实测） |
| 来源 | 2026-12-01 provider 废弃 `opencode/hy4-flash-free`（调用返回 `API error (410): Model hy4-flash-free has been deprecated. Use hy4-flash instead.`）；`opencode/hy4-flash` 亦不可用（401）。候选实测（`ai serve --model ...` + `ai send --wait`，2026-12-01）：`opencode/mimo-v2.6-pro` ✅（coder role + bash 工具调用通过）、`opencode/mimo-v2.6-flash` ✅（纯文本）、`opencode/deepseek-v4.1-flash` ✅（纯文本）、`opencode/minimax-m3.1-flash-free` ❌ 400。裁定 M1（`.pge/w3-1-handoff.md`）。 |
| 改动 | `tests/real_smoke.sh:11`、`tests/sendwait_stress.sh:9`、`Makefile` `E2E_MODEL` 三处默认值 `opencode/hy4-flash-free` → `opencode/mimo-v2.6-pro`；仍保留 `AI6_REAL_MODEL` / `E2E_MODEL` 环境变量覆盖能力。 |
| 性质 | **测试夹具环境变更**：改的是真实端点门禁发起真实调用时用的模型 ID，不改任何被测行为、断言期望或 stdout 形状；与行为等价性无关。 |
| 未动 | `tests/deps_test.ta`、`tests/vectors/**` 里的 `hy4-flash-free` 字符串是配置解析/展示夹具（不发起真实调用），保持不动；`~/.ai/config.json`、`~/.ai/models.json` 为既有工具配置，只读不改。 |
| 降级约定 | 若某门因新模型能力不足（长上下文 / 并行 tool call / `/compact`）而红：先留失败证据，再降级 `opencode/deepseek-v4.1-flash` 并在此表补记理由（截至本条登记时未触发降级）。 |

### W3-2：真实端点门禁默认模型再切换（测试夹具环境变更）

| 项目 | 内容 |
| --- | --- |
| 来源类型 | 实测（provider 403 关闭 + 本地端点可达性） |
| 来源 | 2026-12-02 用户指令：`opencode/mimo-v2.6-pro` 已被 provider 关闭（403）且价格贵、`opencode/hy4-flash-free` 已 410 废弃；验证统一改用本地 ollama 端点模型 `ollama/qwen`（`~/.ai/models.json` ollama 提供者 id `qwen`，baseUrl `http://192.168.0.26:8080/v1`，qwen3.8-27b）。实测 `POST /v1/chat/completions {"model":"qwen"}` 返回 200（reasoning 模型，`/tmp/w32-probe-qwen.log`）。 |
| 改动 | `Makefile:137` `E2E_MODEL`、`tests/real_smoke.sh:11`、`tests/sendwait_stress.sh:9` 三处默认值 `opencode/mimo-v2.6-pro` → `ollama/qwen`；仍保留 `AI6_REAL_MODEL` / `E2E_MODEL` 环境变量覆盖能力。 |
| 性质 | **测试夹具环境变更**：只改真实端点门禁的默认模型 ID，不改被测行为、断言期望或 stdout 形状；与行为等价性无关。 |
| 未动 | `~/.ai/config.json`、`~/.ai/models.json` 只读不改。 |
| 降级约定 | 若某门因 qwen 能力不足（长上下文 / 并行 tool call / `/compact`）而红：先留失败证据再报告，不静默换模型。 |

#### `--model` 传播修复（W3-1b 发现并修复的代码 bug，非模型能力问题）

| 项目 | 内容 |
| --- | --- |
| 来源类型 | 实测（最小实验）+ 原源码 |
| 来源 | 实验 A/C：`bin/ai serve --model opencode/mimo-v2.6-pro` 与不带 `--model` 两种起法的 run，`ai send --wait`（bash 工具 prompt）行为完全相同：trace 请求体 `"model":"hy4-flash-free"`（`~/.ai/config.json` 默认，已 410 废弃）、零 tool call、WAL 无 assistant 消息（`/tmp/w31b-probe-a.log`、`/tmp/w31b-probe-c.log`）；实验 B 对照：原版 `/Users/genius/go/bin/ai serve --model opencode/mimo-v2.6-pro` 同 prompt 有 `tool: bash start/done`（`/tmp/w31b-probe-b.log`）⇒ 模型能力 OK，根因是 `--model` 未传播到 ACP turn 路径。代码锚点：`src/main.ta` `apply_model_flag` 只发 `SetAgentModel` 给 legacy wrapper actor，而 ACP `start_turn` 用 `acp_model_deps_loop` 的 build 时快照（config 默认模型），仅 ACP `set_config_option` 路径 `SetModelDeps` 更新；该 bug 在 `--model == config 默认` 时不可见（W2-4/W4-3 遗留）。 |
| 修复 | `src/deps.ta`：wrapper actor 新增 `AgentDepsAsk` 查询（对齐既有 `AgentBusyAsk` 模式）与 `agent_deps_current(rd)`；`src/main.ta` `acp_runtime` 的初始 `agent_deps` 由 `agent_deps_of`（build 快照）改为 `agent_deps_current`（wrapper 当前值，含 `--model` 应用后的模型）。 |
| 性质 | 行为修复（对齐原版语义：原版 `serve --model` 即全局切活跃模型，`pkg/app/rpc_app.go` ResolveModelOption）；修复后实验 A 复跑：trace 请求体 `mimo-v2.6-pro`、`ToolStart/ToolEnd(bash ok)`、`TurnEnd done`（`/tmp/w31b-probe-a2.log`）。 |
| 测试缝 | **无独立 L1 向量**：wrapper_loop 为私有、tests 无 RealDeps 构造先例；按裁定不做实现改造，取证见 L3 `make smoke-real`（`tests/real_smoke.sh` 的 marker 工具链断言 = 真实模型 tool call 行为向量）+ 上述最小实验日志。项目同类先例：见本文件 W2-3/W3-1 补充段（「取证见 L3 日志」）。 |
| 未修（同根源，登记不修→W13-M 已修） | ① `/model` 斜杠命令切换后已注册的 reuse actor 仍持旧 deps（actor 复用带模型快照）；② ACP `set_config_option` 切模型只影响其后新建 actor；③ `SetModelDeps` 基座用装配期静态 deps（派生字段不随 recompute 更新）。三者均已于 W13-M 兑现修复（见下节「W13-M」与向量 `acp/model-switch-reuse`、`acp/model-switch-derived-deps`），来源 = 原版 GetModel 逐请求语义（pkg/agent/loop.go:32）+ 用户验收场景（切换后 `transport read failed`）。 |
### W13-M：`/model` 切换后常驻 actor 的 deps 快照修复（逐请求 GetModel 语义）

修复机制：外层 agent loop 新增 `DepsSet` 消息与 `os_set_deps`（只换 deps，不动 messages/queue/cancel 语义，TurnEnd/cancel/排队/hydrate 不变）；`src/main.ta` `acp_reuse_start_one` reuse 分支在 probe/enqueue 前投递 `agent_loop.update_deps(pid, 活跃 deps)`；wrapper `SetAgentModel` 臂同步转发 DepsSet 给常驻 actor（serve/TUI 同根源）。后续补修：`acp_runtime` 的 `start_turn` / `hydrate_session` 直接取 `deps.agent_deps_current(rd)`，移除 `depref` 快照与 `SetModelDeps`，使 `/model` 斜杠命令与 `set_config_option` 共用同一活跃 deps 口径（向量 `acp/model-slash-switch-live-deps`）。等价于原版 `GetModel()` 每请求回读：模型在每次 LLM 请求层面生效，连接目标（client.ta `connect` 从 req.model 取 baseUrl）与共享 key_holder 的新 provider key 重新对齐，消除「旧 endpoint + 错配 key」→ `transport read failed`。

| 向量 | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `acp/model-switch-reuse` | 用户验收场景 + 原源码 | 用户报告：`/model` 切换后同 session 下一条消息报 `ai: error: transport read failed`（旧模型 base_url + 新 provider api_key 错配）；原版 `/Users/genius/project/ai/pkg/agent/loop.go:32`（每请求 `GetModel()` 回读，`pkg/agent/agent.go:145,572`）无 actor 级模型快照；本文件 W3-1b「登记不修」①②欠账；任务书 W13-M | drop:ts, sort:fields | `tests/acp_wiring_test.ta#run_model_switch_reuse`；`tests/vectors/acp/model-switch-reuse.json` | 同 sid 常驻 actor 完成第一 turn 后切模型（deps A→B），reuse broker 第二次 start_turn 必须先向常驻 actor 投递新 deps：第二轮请求体 `model` 必须是 B，actor pid 不变（单一常驻 actor，上下文保留），且第二轮请求体仍含第一轮 user+assistant。回退 `modules/agent/loop.ta` 的 DepsSet/os_set_deps 或 `src/main.ta` reuse 分支的 update_deps 投递，此向量红（第二轮 model 仍是 A）。**非等价**：不断言真实网络 RST/key 错配行为；错配链由 deps 联动更新消除，可观察面选请求体 model 与 actor pid 稳定性。 |
| `acp/model-switch-derived-deps` | 实测缺陷 + 原源码 | `src/main.ta` `set_config_option` 路径 `SetModelDeps(with_model(agent_deps_of(rd), m))` 基座是装配期静态 deps；`src/deps.ta` `agent_deps_current` 注释（W3-1b）已指明活跃 deps 应从 wrapper 取（depref 初值即如此） | trim:trailing | `tests/acp_wiring_test.ta#run_model_switch_derived`；`tests/vectors/acp/model-switch-derived-deps.json` | 真 `acp_runtime` + 假 wrapper（持有与静态 deps 不同 system 的活跃 deps）：`set_model("p2/m2")` 后 turn 请求体 `model` 必须是 `m2`，且 system 消息必须来自 wrapper 活跃 deps（recompute 后派生字段），而非装配期静态 deps。回退 `src/main.ta` set_model 基座为 `agent_deps_of` 时此向量红（请求由静态 deps 承载，system 停在静态值）。**非等价**：fake wrapper 用 `with_model` 模拟 recompute，只区分 system 来源；不逐字段断言 tool_specs/budget recompute。 |
| `acp/model-slash-switch-live-deps` | 用户实测缺陷 + 原源码 | `~/.ai/runs/a1796882564277-1487-1` 用户报告 `/model` 切换后下一条 prompt 报 `transport read failed`（trace 请求体 model 仍是旧 `glm-5.3-flash`）；`src/main.ta` `acp_runtime` 的 `depref` 只由 `set_config_option` 的 `SetModelDeps` 更新，而 `/model` 斜杠命令经 `commands.run → SetAgentModel` 只更新 wrapper；reuse broker 下一 turn 仍把旧 deps 投回常驻 actor。原版逐请求 `GetModel()` 语义 `pkg/agent/loop.go:32` | trim:trailing | `tests/acp_wiring_test.ta#run_model_slash_switch_live_deps`；`tests/vectors/acp/model-slash-switch-live-deps.json` | 真 `acp_runtime` + 假 wrapper + 假 commands 的 `set_model` effect：首 turn 后经 `run_command("model", "p2/m2")` 切模型，第二 turn 请求体 `model` 必须是 `m2`，仍为单一常驻 actor、两次真实 LLM 请求。回退 `src/main.ta` 的 `start_turn` 取 `depref` 快照时此向量红（第二轮仍是 `fake-model`）。**非等价**：不模拟真实网络 RST/key 错配；以请求体 model 作为活跃 deps 的可观察面。 |

### W3-3：`send --wait` 完成标准 + `kill` 三层 fallback

| 向量 | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `ctl/kill-layers` | 原源码 + 已定裁定 | `/Users/genius/project/ai/subcommand/kill/kill.go:36-72`（Cancel → SIGTERM → `waitForExit(5s)` → 仍存活才 SIGKILL）；`.pge/w3-decisions.md` D23 | 无 | `tests/ctl_test.ta#run_kill_acp` | ACP 路径调用顺序 `session/cancel → wait(5000) → TERM → wait(1000) → KILL`；PID 存活时两个 wait 后仍存活才 KILL；终态 `killed`，`ls` 显示 `run-A killed`。**非等价**：原版只有 TERM 后的 5s 等待，没有 Cancel 后的收敛等待；ai6 按 D23 把 Cancel 后等待设为 5000ms、TERM 后等待设为 1000ms，理由是 ACP cancel 是 notification 无 result，需要给 turn 收尾留出窗口，同时限制总等待。 |
| `ctl/kill-cancel-converged` | 原源码 + 已定裁定 | `/Users/genius/project/ai/subcommand/kill/kill.go:47-52`（waitForExit 后仍存活才 killRun）+ 任务书 W3-3 目标 2 | 无 | `tests/ctl_test.ta#run_kill_acp` | ACP cancel 后目标已退出（wait_exit 返回 false），只发生一次 wait；不再发 TERM/KILL，终态 `killed`、`ls` 显示 `run-A killed`。与失败语义一致（kill.go 的 else 分支）。 |
| `ctl/kill-force` | 原源码 + 已定裁定 | `kill.go:21`（`--force` 直接 `killRun/SIGKILL`）、`kill.go:74-105`（`SIGKILL` + 仅 PID==PGID 组杀）；D23 | 无 | `tests/ctl_test.ta#run_kill_acp` | `--force` 只发 KILL：无 cancel、无 wait、无 TERM；终态 `killed`、`ls` 不出现 `stopped/stale`。与原版 `--force` 跳过 Cancel/TERM 的语义一致；相对原版额外在 `run.json` 写终态（原版 `killRun` 也写，对齐）。 |
| `deps/kill-signals` | 原源码 + 实测 bug 报告 | `kill.go:21,74-105`；`.pge/w3-decisions.md` D23（旧 `/bin/sh -c kill <pid>` 实发 TERM，导致 `--force` 快杀为假） | `trim:trailing` | `tests/deps_test.ta#kill_signals_vector` | 断言 TERM/KILL/pgid 探测/组杀四组 argv；组杀 argv 使用负 pid（`-54737`），探测命令来自既有 `ps -o lstart=` 的 C-locale 方式。**非等价**：原版用 `syscall.Getpgid` / `syscall.Kill(-pid, SIGKILL)`；ai6 因进程操作只经 `src/deps.ta` 注入，使用 `ps -o pgid=` 读 pgid + `/bin/kill` 命令，判定条件同为 `pid == pgid`。 |
| `acp/send-wait-turn-end` | 原源码 + 设计推导 | `/Users/genius/project/ai/pkg/protocol/acp.go:350-410`（只有 `_turn_end` 清 pending）、`/Users/genius/project/ai/subcommand/send/send.go:99-165`；`modules/acp/client.ta:255-263,433-530`；任务书 W3-3 目标 4 | 无 | `tests/acp_client_test.ta#case_send_wait_turn_end` | prompt 的 JSON-RPC result（含 `stopReason`）先到但 client 仍 pending；只有注入 ACP `_turn_end` update 后 actor 收敛、退出 0；全程无 ctl `subscribe/prompt/shutdown/cancel` 帧。收口证据，不改 wire 协议；legacy run 的 ctl `TurnEnd` 收口见 D18，属于过渡期有意偏离。 |
| `acp/send-wait-cancelled` | 实测 bug：TA `send --wait` cancelled 被当作 done + 原源码语义 | `pkg/protocol/acp.go:760-789`（result `stopReason=cancelled`；`_turn_end` 的 `_meta` 尚不带 reason，TA 有意扩展）；`modules/acp/protocol.ta#turn_end_update_ex`；`modules/acp/client.ta#map_update_value/exit_code_of` | 无 | `tests/vectors/acp/send-wait-cancelled.json`；`tests/acp_test.ta#run_cancel`；`tests/acp_client_test.ta#case_send_wait_turn_end` | Live ACP `_turn_end._meta.reason` 为 `cancelled`/`error`/`end_turn`：取消 turn 在 `_meta.reason` 传播，`send --wait` 输出 `TurnEnd(reason=cancelled)` 并以 exit 1 结束；WAL 回放的 `HistoryTurnEnd` 仍沿用 `done`/`error` 词表（回放层有意不迁移），`turn_end_update(success,error)` 保持兼容封装。`session/cancel` 之外的 `/abort` 斜杠命令只调 `rt_cancel` 不置 state 标志，由 agent 的 `TurnEnd(reason=cancelled)` 兜住同一语义（`tests/acp_server_test.ta#run_abort_turn_end`）。本轮不修改 Go（按用户明确范围；Go `send --wait` 的退出码语义与此 TA 扩展不等价，见 `docs/design/rpc-protocol.md`）。 |

补充：`ctl/kill-layers` 的第二段等待与 `deps/kill-signals` 用 `ps` 取 pgid 都是相对原版的有意偏离，不宣称等价；等待上限的取值来自任务书 D23（目标 2 的「有界等待」）与 ai6 对 ACP notification 无 result 的设计推导，理由见上表。`ls` 终态词表（`running/done/failed/killed`）来自 D21 / `docs/design/agent-control.md:43`，不是原版 `ls` 的展示派生词表。真机证据（非向量）：`tests/real_kill_probe.py` 起忽略 SIGTERM 的 pgid leader + 同组 child + 组外 bystander，`kill --force` 后目标与 child 在 1s 内消失、bystander 存活；来源为 D23 目标 1/3 与 `kill.go:74-105` 的组杀条件。
### W3-4a：事件词表语义（`ContextUsage`）+ P1-1/P1-2 补强

| 向量 | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `ctl/context-usage` | 原源码 + 已定裁定 | `/Users/genius/project/ai/pkg/protocol/acp.go:673-685`（`usage_update.used = Usage.TotalTokens`、`size = ContextWindow()`，assistant + size>0 才发）；`.pge/w3-decisions.md` D19 | 无 | `tests/ctl_test.ta#run_context_usage`；`tests/vectors/ctl/context-usage.json` | 断言 `ContextUsage{used,size}` 的 ACP 帧字节形状为 `{"sessionUpdate":"usage_update","size":...,"used":...}`，解码/回环保持字段；同时断言旧 `TokenUsage` 的 ctl 字面行仍是 `{"input":...,"output":...,"type":"TokenUsage"}`。**非等价**：W3-4a 只在 ADT 与编解码层引入独立语义，生产 stdout 行仍由旧 `TokenUsage` 路径产生，切字面留 W3-4b；此处不宣称已与原版 stdout 等价。 |
| `acp/turn-end-error-visible` | 实测缺陷 + 原源码 | `.pge/eval-W3-1.md` P1-1（LLM 失败 trace `reason=error`，stdout 却 `TurnEnd(done)`、WAL 只有 user）；`/Users/genius/project/ai/pkg/protocol/acp.go:760-789`（`AgentEnd(error)` → `_turn_end.success/error`）；任务书 W3-4a 目标 3 | 无 | `tests/acp_server_test.ta#run_error_visible`、`tests/acp_client_test.ta#case_error_visible`；`tests/vectors/acp/turn-end-error-visible.json` | 假 agent 注入 `Error("rate limit exceeded","rate_limit")` + `TurnEnd("error")`：server 必须发恰好一个 `_error` + 一个 `_turn_end`，后者 `_meta.success=false` 且 `_meta.error` 带原文；client 映射后 stdout 出现 `TurnEnd("error: rate limit exceeded")`，不再是 `done`。**非等价**：原版由 app 层直接结束并写 AgentEnd(error)；ai6 把 agent 的 `TurnEnd(reason)` 与 `Error` 事件翻进 ACP 扩展帧，是设计推导的 wire 映射，不宣称与原版内部路径一致。 |
| `acp/client-error-visible` | 原源码 + 实测缺陷 | `/Users/genius/project/ai/pkg/protocol/acp.go:760-789`（`_turn_end._meta.error`）；`tests/vectors/acp/client-compat-map.json` 既有 failed `_turn_end` 映射；`.pge/eval-W3-1.md` P1-1 | 无 | `tests/acp_client_test.ta#case_error_visible`；`tests/vectors/acp/client-error-visible.json` | server 扩展帧 `_error` 不产生 stdout 行（本棒不新增字面行），携带原文的 `_turn_end` 映射为 `TurnEnd("error: rate limit exceeded")` 并清 pending。**非等价**：原版 UI 直接消费 `AgentEnd(error)`，ai6 经 `_turn_end._meta.error` 中转，是 wire 映射推导；旧 `done` 行在正常路径一字不变。 |
| `acp/watch-exit-code` | 实测（busy run 上 `ai watch --follow` 拿 exit 2 且无输出）+ 原源码 | `/Users/genius/project/ai/subcommand/run/watch_model.go:577-589`（`followWatchExitCode`：timedOut=2、!ended=1、endReason=="error"→3、否则 0）、`:626-633`（`LoadSession` 失败只打 `warning: session replay failed (%v); showing live updates only` 后继续只收 live 更新）、`:553-558` `turnEndReason`；`docs/modules/07-ctl-subagent.md` §5 R7.8 | 无 | `tests/vectors/acp/watch-exit-code.json`；`tests/acp_client_test.ta#case_watch_exit_code` | watch 收到 `_turn_end(reason=error: …)` 后以 **3** 退出（旧实现一律 0，agent 把 error turn 当成功）；`session/load` 失败（busy run 的 `cannot load session while a prompt is in flight`）**不再映射 exit 2**：stderr 打一行与原版同形的 warning 后继续跟 live 更新，`_turn_end` 照常决定退出码。**非等价**：①TA 的 reason 词表多一层，failed turn 在 `map_update_value` 里已归一成 `error: <msg>`，故两者都判 3；#544 后非 `--follow` 与 `--follow` 同生命周期：load 失败同样 warn 后继续收 live 更新（原版 TUI attach 分支语义：回放后持续刷新，见 `watch_model.go` TUI 分支）；③`cancelled` 归 0（原版 `_turn_end` 不带 reason，`followWatch` 对取消同样返回 0）。 |
| `ctl/serve-model-l1-propagation` | 实测缺陷 + 原源码 | `.pge/eval-W3-1.md` P1-2（`--model` 只到 legacy wrapper，ACP turn 用 build 快照的默认模型）；`cmd/ai/usage.go:33,46`；`pkg/app/rpc_app.go:516`；任务书 W3-4a 目标 4 | 无 | `tests/acp_replay_test.ta#run_serve_model_l1`；`tests/vectors/ctl/serve-model-l1-propagation.json` | 假 wrapper 接 `SetAgentModel` 并回答 `AgentDepsAsk`，真实 `main.acp_runtime` 从 wrapper 取当前 deps；假 LLM 的请求体 `"model"` 必须是 `serve --model p2/m2` 指定的模型而不是 build 默认 `m1`。回退 `src/deps.ta` 的 `agent_deps_current`（改用 build 快照）或 `src/main.ta` `acp_runtime` 的取 deps 行时此 L1 变红。**非等价**：原版是真实进程启动 + 网络请求取证；ai6 用 fake LLM + 假 wrapper 在 L1 复现同一条装配链，不断言真实凭据/网络行为。 |
| `acp/context-usage-update` | 原源码 + 已定裁定 | `/Users/genius/project/ai/pkg/protocol/acp.go:673-685`；`.pge/w3-decisions.md` D19 | 无 | `tests/acp_server_test.ta#run_context_usage_update`；`tests/vectors/acp/context-usage-update.json` | 假 agent 注入 `ContextUsage(123,456)`，ACP server 必须写出恰好一条 `session/update`，其 update 字节为 `{"sessionUpdate":"usage_update","size":456,"used":123}`。**非等价**：W3-4a 只在 ADT/server 映射层引入该语义，agent 仍发 `TokenUsage`、stdout 消费者未切；不宣称与原版 stdout 等价。 |

### W3-4b：`send/watch` stdout 切到 `ContextUsage` 字面行

| 向量 | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `acp/client-usage-update`（W3-4b 更新） | 原源码 + 已定裁定 + 原实测反证 | `/Users/genius/project/ai/pkg/protocol/acp.go:673-685`（`usage_update.used = Message.Usage.TotalTokens`、`size = ContextWindow()`，assistant 且 size>0 才发）；`.pge/w3-decisions.md` D19（4a 语义 / 4b stdout 拆棒）；W2-4b 实测 `TokenUsage(input==output==size)` 证明旧形状借用不等价 | 无 | `tests/acp_client_test.ta#case_compat`；`tests/vectors/acp/client-usage-update.json` | `usage_update{used:123,size:456}` 映射为 stdout 字面行 `{"method":"update","params":{"event":{"size":456,"type":"ContextUsage","used":123},"seq":1}}`，字段语义直接沿用原版 wire；切换前同帧输出 `{"method":"update","params":{"event":{"input":123,"output":456,"type":"TokenUsage"},"seq":1}}`（RED 日志 `/tmp/W3-4b-red.log`）。**非等价**：原版 `usage_update` 是给 ACP host 消费的 wire 帧，并无 ai6 这种 CLI JSON-RPC `update` 字面行；ai6 只是把原版 `used/size` 语义落进既有 stdout 信封，不宣称与原版 stdout 等价。旧 `TokenUsage` ADT 与 ctl 编解码继续保留（agent 内部事件仍发它），只是不再由 `usage_update` 产生。 |
| `smoke/usage-consumers` | 任务书 W3-4b 目标 2 + D19 | `.pge/tasks/task-W3-4b-stdout-context-usage.md`；`.pge/w3-decisions.md` D19；原版同一 `usage_update` wire 锚点见上一行 | 无 | `tests/daily_smoke.sh`、`tests/real_smoke.sh`、`tests/sendwait_stress.sh`、`tests/e2e/run_cases.py`（本棒只静态核对，真 E2E 留 phase 边界） | 四个消费者都改为识别 `ContextUsage{used,size}`，并把 ACP stdout 中的 `TokenUsage` 字面行判为回归；其余 stdout 词表（TurnStart/TextDelta/ToolStart/ToolEnd/TurnEnd）断言保持不变。**非等价**：这些脚本断言的是 ai6 自有的 stdout 事件流，不是原版 CLI 输出；原版 host 直接在 ACP 帧上读 `used/size`。 |
| `acp/daily-smoke-usage-frame` | 原源码 + 已定裁定 + 实测回归 | `/Users/genius/project/ai/pkg/protocol/acp.go:673-685`（`usage_update.used=Usage.TotalTokens`、`size=ContextWindow()`，assistant 且 size>0 才发）；`.pge/w3-decisions.md` D19；`tests/vectors/acp/client-usage-update.json` 同帧；`/tmp/w3-full-gates.log:3660`（W3 全量门因 fake 路径硬断言 `ContextUsage` 存在而 exit 2） | 无 | `tests/daily_smoke.sh` STEP 3c；`tests/vectors/acp/daily-smoke-usage-frame.json` | 假 ACP server 经真实 `bin/ai watch` 注入一条 `usage_update(123,456)` + `_turn_end`，stdout 必须恰好一条 `ContextUsage{used:123,size:456}` 且零 `TokenUsage`；把 `modules/acp/client.ta` 的映射改回 `TokenUsage` 时此检查必 FAIL。**非等价**：原版 `usage_update` 是 host 消费的 ACP wire，没有 ai6 的 CLI JSON-RPC `update` 字面行；此处只验证 ai6 自有 stdout 信封中的 `used/size` 语义。 |

### W3-GATE-1：fake smoke 路径的 usage 断言边界

来源：原源码 `/Users/genius/project/ai/pkg/agent/loop.go:207-305`（LLM Done → `Usage.TotalTokens`，agent 发 `TokenUsage`）、`docs/modules/06-agent.md` §5 R6.8、`/Users/genius/project/ai/pkg/protocol/acp.go:673-685`（只有 ACP host 路径有 `usage_update`）；实测 `/tmp/w3-full-gates.log` 中 `tests/tmp/smoke.log` 的 serve 输出 `acp socket disabled: path_too_long`，故 fake smoke 走 legacy ctl 路由，stdout 的 `TokenUsage(input,output)` 是 R6.8 的既有事件，不是 `usage_update` 映射回归。**非等价**：ai6 的 legacy ctl 路由没有原版 `usage_update` wire，不要求它凭空产生 `ContextUsage`；硬存在断言退到上表 `acp/daily-smoke-usage-frame` 的假 ACP 帧上，`watch/send/cold-watch` 三处只校验出现 usage 行时的形状与字段类型。

### W3-4c：`HistoryTurnEnd` stopReason 受限全集

| 向量 | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `acp/replay-stop-reason-set` | 已定裁定 + 实测（第八轮修正） + 原源码反证 | `.pge/w3-decisions.md` D24（**第八轮修正**：终态只有 `stop`/`end_turn`/`length`；`tool_calls`/`toolUse` 即便无悬挂工具调用也不收尾——WAL 里 `assistant(tool_calls)` 后接 `toolResult` 正是在飞快照，旧裁定判成收尾导致 `ai watch --follow` 在 turn 仍在跑时收到合成 `_turn_end`、打印 `ai: turn complete` 并 exit 0，实测 `ai watch --id a1797519069003-63649-1 --follow --pretty` @`__seq:11`）；`/Users/genius/project/ai/pkg/protocol/acp.go:350-410` `replayHistory`（原版从不发 `_turn_end`）；`acp.go:23-29` stopReason 常量 | 无 | `tests/acp_replay_test.ta#run_stop_reason_set`；`tests/vectors/acp/replay-stop-reason-set.json` | 6 条 case 逐条断言完整 `session/update` 变体序列 + `_turn_end` 恰好 1/0；接受时核 `_meta.success=true`、`_meta.error=""`。覆盖 `length` 接受、`tool_calls`/`toolUse`（无悬挂与有悬挂一律）拒绝、最新业务消息为 `user` 拒绝；终态判定只看 `src/main.ta#acp_terminal_reason` 的 stopReason 白名单。**已知残留（未改）**：`stop` 也可能是 loop 写入 WAL 的合成错误文本（`timeout [phase=stream ...]`，`stopReason="stop"`），那种情况回放判收尾是对的（turn 确实结束了），但 `_turn_end` 恒为 `success=true`、watch 退出码 0，与 live 路径的 exit 3 不一致。**【2026-12-22 更新：该残留由 run 2d9bd5 修复】**——失败终态 assistant 落 `stopReason="error"`（见 `agent/llm-error-partial` 与文末 `fix/ta-dogfood-provider-resilience`），`acp_turn_end_rev` 对它判收尾但合成失败 `_turn_end`；本文件新增 `error-terminal` / `error-terminal-partial` 两 case 锁定。**非等价、ai6 推导**：原版 `replayHistory` 不合成 `_turn_end`，此帧是 ai6 为 `watch --follow` 收敛新增的扩展，形状沿用 W3-4a 的 `_turn_end`，不得表述为与原版等价。 |

### W3-GATE-2：real smoke 回放路径的 usage 断言边界

| 向量 | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `smoke/real-replay-usage-shape` | 原源码 + 已定裁定 + 实测回归 | `/Users/genius/project/ai/pkg/protocol/acp.go:350-410`（`replayHistory` 只发 user/assistant/tool 更新，不发 `usage_update`）；`acp.go:673-685`（`usage_update` 只在实时 assistant 路径）；`.pge/w3-decisions.md` D19；`/tmp/w3-full-gates.log:3720,3730`（send 已有 4 条 ContextUsage，但 watch 回放硬断言 exit 2） | 无 | `tests/real_smoke.sh` 的 `check_usage_present`（send）与 `check_usage_shape`（watch 回放） | 存在性与形状分离：send 的新 turn 严格要求至少一条 `ContextUsage{used:int,size:int}` 且零 `TokenUsage`；`watch --follow --session 1` 回放 0 条 usage 合法，但只要出现 `TokenUsage` 或畸形 `ContextUsage` 仍 FAIL。回退敏感：`/tmp/ai6-mut-W3GATE2` 副本把 `modules/acp/client.ta` 映射改回 `TokenUsage` 后 `make smoke-real` exit 2（`TokenUsage=3 ContextUsage=0`），原仓未改。变异副本已删除。**非等价、ai6 推导**：W3-4a 为 `watch --follow` 收敛额外合成 `_turn_end`（原版 replayHistory 不发），但回放不补发 usage 与原版一致；ai6 stdout 字面行仍是自有 CLI 信封，不宣称与原版 CLI 输出等价。 |

### W5-1：AGENTS.md 两级加载纯规则

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `prompt/agents-md-shadow` | 原源码 + 规格推导 + 已定裁定 | `/Users/genius/project/ai/pkg/prompt/builder.go:181-220`（`loadBootstrapFile`：`cwd/.ai/<file>` 命中即返回，再 `cwd/<file>`；`BuildInstructionsMessage`：逐字包裹 `<agent:instructions>\n…\n</agent:instructions>`）；`builder_test.go:241-297`；`docs/design/role-and-instructions.md:147-162` I11/I12/A1；`docs/design/prompt-injection.md:145-164` §5；`.pge/w5-decisions.md` W5-D11 | 无 | `tests/prompt_test.ta`；`tests/vectors/prompt/agents-md-shadow.json` | 四级目录 fixture（`/w5` → `/w5/parent` → `/w5/parent/child` → `cwd=/w5/parent/child/workspace`）：父目录文件不生效、空 `.ai/AGENTS.md` 仍遮蔽根文件且不再读根、只有根文件时逐字包裹（含 `\n` / `\t` / `<` / 非 ASCII）、两者皆无返回 `None`、70000 字符不截断；每次断言注入 read 的完整调用序列，证明最多只读两级。ai6 用 `Option(String)` 表达命中（含 `Some("")`）与未命中，避免下游把空命中误判为缺失；标签包裹是纯函数，与 skills 拼成一条 user 消息的动作留 W5-7。 |

### W5-2：skill stats 衰减与候选集选择（G5.6 前半）

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `tools/skill-stats-selection` | 原源码 + 设计契约 + 设计推导 | `/Users/genius/project/ai/pkg/skill/stats.go:21-28,42,53-56,105-145,180-274`（`sessionDecayFactor=0.5^(1/4)`、`LastDecay` 锚点、`RecordUsage`、`mergeWithDisk` 的逐项 max 与条目并集、temp+rename）；`/Users/genius/project/ai/pkg/skill/formatter.go:14-17,39-45,48-123,145-173`（topN=10、explore=2、最久未展示、必列位、footer 最多 10）；`docs/design/prompt-injection.md:105-128` §4.1/§4.2、P11/P12/A7/A8；`docs/design/prompt-injection.md:174-200`；`.pge/w5-decisions.md` W5-D5/W5-D11；任务书 W5-2 | 无 | `tests/tools_test.ta#run_stats_vector`；`tests/vectors/tools/skill-stats-selection.json` | 11 个 case：冷启动取前 10 且空 entries 的 DecayStep 不落盘、8 利用 + 2 探索（并列分数/并列 LastShown 都按 name tie-break）、pinned/project 越 topN 必列（#470 删除 path 来源后 pathLow 不再必列，其 stats 条目保留以断言不可见 skill 不参与 selection）且 disabled 排除、四 session 半衰期（8→4→2 口径）、usage 记 Count+1/Score+1 并重置 decay clock、Save 前与磁盘单调合并且写临时文件再 rename、全 stale 回退已加载 skill、footer 省略名按分数降序且最多 10、从 SKILL.md frontmatter 与目录解析 source/pinned/disable 字段（#470 后只有 user/project 两个来源）、RecordShown 重置 LastShown/衰减 clock 并落盘、Go 真实输出特征解码（`go-real-file-decode`：小数秒 + 本地时区偏移 RFC3339 字符串、Go 零值 `0001-01-01T00:00:00Z` 折为 0=从未展示、合并 reanchor 重锚 lastDecay）。**非等价、ai6 推导**：原版 `time.Time` 在 ai6 用调用方注入的墙钟 unix 秒整数表达（只比较先后），`LastShown=0` 表示从未展示；并列时按 name 排序是为消除 map 迭代不确定性；持久化 JSON 已与 Go 版对齐（`entries` 为 name→条目对象、`lastUsed`/`lastShown` 为 RFC3339 字符串，decode 兼容旧数组容器与整数时间戳），只返回候选名与省略名，不拼 `<agent:skills>` 文本（W5-7），也不改 `find_skill` 字典序偏离登记（W5-3）。 |

### W5-4：role 目录来源与符号链接（G5.12）

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `config/role-symlink` | 原源码 + 设计契约 + 设计推导 | `/Users/genius/project/ai/subcommand/run/run.go:245-250`（显式 role 的 `agent.yaml` 必检且早于 run 目录）、`/Users/genius/project/ai/pkg/agentconfig/config.go:63-78`（`version != 1` 硬错误）、`pkg/app/rpc_setup.go:127-139`；`docs/design/role-and-instructions.md:18-33` I1/I2/I16、`:39-81` §2.1/§2.2、`:120-131` §3.3；`/tmp/w5-audit.md` §1.4/§2 G5.12；`.pge/w5-decisions.md` W5-D4/W5-D7 | `sort:fields`, `trim:trailing` | `tests/config_test.ta#run_case`；`tests/vectors/config/role-symlink.json` | 5 个 case：①注入 FS 用 `~/.ai/roles/via-link/…` 键模拟符号链接目录被 `list_dir` 跟随后的读取，断言显式 role 名/prompt/白名单取自链接路径；②同名 coder role 存在但显式 role 目录缺失时仍硬错 `role not found: gone`，不回退 coder/default；③`version: 2`、④缺 version、⑤无冒号非法行均硬错，不产生默认 Role。**ai6 简化**：纯 YAML 解析器只识别 `version:` 单行与缺冒号行，错误文案为 `unsupported agent config version: <n>` / `failed to load role config: <name>`，不等价于 Go `yaml.v3` 的完整语法校验；run 目录副作用由 `src/main.ta:229-238` 先于 `modules/ctl/serve.ta:108-109` 的装配顺序保证，L1 只断言配置硬错。不改 run.json 的 `role: "coder"` 默认值（W5-D4）。 |

### W5-5：session meta.role 恢复与 mismatch 告警（G5.11 前半）

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `deps/role-restore` | 原源码 + 设计契约 + 设计推导 | `/Users/genius/project/ai/pkg/app/rpc_setup.go:92-115`（session 存在且无 `--role` 时读 `meta.Role` 恢复；显式 role 与 meta 不同只 `slog.Warn` 并继续用显式值）、`:173-178`（有 role 才写 meta）；`docs/design/role-and-instructions.md:21,29,90-105,106-118,218-240` I2/I6、§3.1 步 3-5、§3.2、O9/O13；`/tmp/w5-audit.md` §1.5、§2 G5.11、§3.4；`.pge/w5-decisions.md` W5-D4/W5-D10；任务书 W5-5 | 无 | `tests/deps_test.ta#role_restore_vector`；`tests/vectors/deps/role-restore.json` | 5 个 case：①`--session s-reviewer` 且无显式 role → `meta.role=reviewer` 恢复；断言 argv 解析出的 sid 与实际读取的 meta 路径一致。②显式 `coder` + meta `reviewer` → 仍用 coder，且恰发一条 `Role mismatch between session and current --role: session_role=reviewer current_role=coder`，不 abort、不改写 meta。③无 role 且 meta 无 role → 选中 role 为空，`session_meta_context` 的 `role` 字段为空串（不写 `default`/`coder`）。④给了 sid 但 meta 文件不存在 → 不恢复、不告警。⑤无 `--session` 即使注入 meta 文件 → 不读、不恢复。**ai6 推导/偏离**：原版 `--session` 是会话路径且 role 恢复在 `rpc_setup` 内；ai6 的 `serve` 尚未选择既有会话，`src/deps.ta` 只把 `--session` 解析为会话 ID 并用于启动期 meta 读取，角色目录校验/配置加载仍复用 W5-4 硬错路径。warning 文案为 ai6 自有文本（原版是结构化 `slog.Warn`），经 `warn_sink` 逐条发出；meta 写入沿用 session actor 的 `omitempty` 语义，空 role 在磁盘上省略该键、读回为空串。`run.json` 的 `role: "coder"` 默认值按 W5-D4 不变；role YAML 的 `model`/`thinking_level` 留 W5-6。 |

### W5-6：role YAML 的 model / thinking_level 覆盖（G5.11 后半）

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `config/role-model-thinking` | 原源码 + 设计契约 + 设计推导 | `/Users/genius/project/ai/pkg/app/rpc_setup.go:124-157`（无 `--model` 时应用 role/agent-config 的 model，thinking_level 覆盖全局，CLI `--model` 最后覆盖）；`pkg/agentconfig/config.go:26-27,35-39,63-86`（YAML 字段、小写化与六档白名单、错误文案）；原版 `roles/orchestrator/agent.yaml` 的 `zai/glm-5.3` 形式；`docs/design/role-and-instructions.md:24,74,110-118` I5/§3.2/§3.3；`/tmp/w5-audit.md` §2 G5.11、§3；`.pge/w5-decisions.md` W5-D10；任务书 W5-6 | `sort:fields`, `trim:trailing` | `tests/config_test.ta#run_case`；`tests/vectors/config/role-model-thinking.json` | 6 个 case：①role 裸 model id 命中 models.json 后覆盖全局 model（含 baseUrl/contextWindow/reasoning）；②原版 role 的 `provider/id` 形式按 provider+id 命中 spec；③同一 role 配置下 CLI `other/cli-model` 仍由 `main.resolve_model_value` 解析为 `cli-model/other`，证明 `--model` 优先级高于 role model；④`thinking_level: xhigh` 覆盖全局 `thinkingLevel=low`；⑤两字段都缺时保留全局 model/thinking；⑥非法 `ultra` 硬错并复刻原版错误文案。**ai6 简化/推导**：纯 YAML 行解析只识别顶层 `model` / `thinking_level` 键；裸 id 复用 ai6 已有的「models.json 全局按 id 取首个匹配」语义（`config.find_model`），provider/id 按 provider+id 精确匹配，命中时整体采用 models.json spec；未命中则保留全局 provider/baseUrl 并只替换 id（与原版 ApplyModelOverride 的 raw-id 回退一致）。CLI 的实际应用是 serve 在 config.load 之后经 `SetAgentModel` 换 wrapper 活跃模型，L1 用与 CLI 同一条纯解析链断言胜出值，不额外起 deps actor；`thinking_level` 只在 Config 层生效，不写 system（W5-9 另做）。 |

### W5-7：真实 ctx_build 与单消息前缀形状（G5.1 + G5.2 + G5.4）

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `prompt/prefix-blocks` | 原源码 + 设计契约 + 设计推导 | `/Users/genius/project/ai/pkg/app/rpc_helpers.go:59-81`（user-role 注入）、`pkg/prompt/builder.go:133-164,207-220`（两块拼接与空值省略）；`docs/design/prompt-injection.md:24,105-113` P1/§4.1；`docs/design/role-and-instructions.md:34,163-168` I10/§4.3；`.pge/w5-decisions.md` W5-D1/D2/D11；`/tmp/w5-audit.md` §1.1/§2 G5.4；任务书 W5-7 | 无 | `tests/prompt_test.ta#run_prefix_case`；`tests/vectors/prompt/prefix-blocks.json` | 4 个 case：两块齐全（逐字节断言 `<agent:skills>` 先于 `<agent:instructions>`、`\\n\\n` 相连，且 prefix 是 `messages[0]` 的 `role=user`）、仅 skills、仅 instructions、两块皆空（整段省略，请求从真实 user 输入开始）。ai6 推导：把原源码的两段文本拼成一条 user 消息，系统顶层不参与；不做冻结/rotation（W5-8）。 |
| `agent/injection-order` | 原源码 + 设计契约 + 设计推导 | 见上方 P4-T1d-a 条目（W5-7 已按契约重写断言） | `drop:ts`, `sort:fields` | `tests/agent_test.ta#injection_prefix_fails`；`tests/vectors/agent/injection-order.json` | 除向量内逐条 `llm_requests` 字节断言外，测试侧显式检查首条 user 消息的精确字节、skills 早于 instructions、`</agent:skills>\\n\\n<agent:instructions>` 相连、system 不含 `<agent:` 标签。旧 instructions→skills 两条消息与「system 记成消息」均为非等价错误，已撤销。 |

补充（非向量断言）：真实 `src/deps.ta` 的 `ctx_build` 不再恒等；内容源在装配期由 `prompt.load_agents_md(cwd, ...)` 与 `skill_stats.select(...)` 经 `ctx_build_from` 注入，skill 告警沿用 `Config.warnings` 的 `WARN skill ...` 原文案放入 skills 块；W5-7 的 `~/.ai/skill-stats.json` 只读取不写入，冻结与 rotation 推进在 W5-8 补齐，统计落盘留 W5-13。`tests/prompt_test.ta#run_real_ctx_probe` 直接调用该包装函数，断言非恒等、单 user 消息、字节与 `prompt.prefix_text` 相同且 system 干净；`make test-module M=prompt` 同时编译 `src/deps.ta`。完整 `build_common` 装配链未在本棒起 actor 验证，记为**未独立验证**。

### W5-8：prefix 按 session+cwd 惰性冻结（G5.5）

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `prompt/prefix-freeze` | 原源码 + 设计契约 + 设计推导 | `/Users/genius/project/ai/pkg/app/rpc_helpers.go:37-56`（prefix 按 sessionID+cwd 冻结）、`:59-81`（每次请求重新注入）、`:115-130`（load 后同步 prefix）、`pkg/skill/formatter.go:125-127`（重建推进 rotation）；`docs/design/prompt-injection.md:26-31,81-103` P2/P3/§3、`:176-184` C1、`:202-220` O2/O3；`.pge/w5-decisions.md` W5-D7/D11；任务书 W5-8 | 无 | `tests/prompt_test.ta#run_freeze_case`；`tests/vectors/prompt/prefix-freeze.json` | 单 case 五步生命周期：①首次冻结读 stats + AGENTS.md 各一次；②同 `(session,cwd)` 再取字节相同且 read 计数/路径不增；③换 model（MODEL-B 显式写进向量）字节与 read 都不变，且 model 名不出现在 prefix；④换 cwd 重建，新字节不同、read +2、AGENTS.md 路径换到新工作区；⑤换 session 重建，旧 session 的 skills 块字节（`alpha` / `beta`）均不出现。注入 read 的完整调用序列断言「命中不重算 skills/stats/AGENTS.md」；rotation 用重建序号建模，真实 deps 在 key 变化时 `record_shown` 推进。**非偏离**：冻结 key 严格 `sessionID + "\x00" + cwd`，model 不进 key；prefix 只重新注入 `messages[0]`，不写 WAL、不进可见历史回放；指纹/miss reason 属 W5-12，本棒不实现。 |

### W5-9：thinking 文本分支与 system 净化（G5.8）

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `llm/request/thinking-system` | 原源码 + 设计契约 + 设计推导 | `/Users/genius/project/ai/pkg/agent/llm_stream.go:52-63`（`!model.Reasoning` 时把 `ThinkingInstruction(level)` 以 `\n\n` 追加 system，`TrimSpace(system)==""` 时直接取指令；reasoning 模型只走 API 参数）、`pkg/prompt/builder.go:265-283`（六档指令逐字文本）、`:285-297`（`NormalizeThinkingLevel`）；`docs/design/prompt-injection.md:28,45-48` P5/§2①、`:87,99` 换 model 口径；`docs/design/role-and-instructions.md:133-146` §4.1、`:32-33` I13/I14；`/tmp/w5-audit.md` §1.6/§1.7、§2 G5.8、§3.3；`.pge/w5-decisions.md` W5-D3；任务书 W5-9 | `sort:fields` | `tests/llm_test.ta#run_thinking_system_vector`；`tests/vectors/llm/request/thinking-system.json` | 5 个 case：①非 reasoning + 非空 system 追加 `\n\n`+high 指令；②reasoning 模型 system 不变但 `reasoning_effort` 仍在（沿用既有 API 参数编码）；③空 system 直接取 xhigh 指令；④空白 system 视同空并取 off 指令；⑤默认 role（假 FS 有 skill 文件）prompt 与原版内嵌 `/Users/genius/project/ai/pkg/prompt/prompt.md` 逐字一致（全文断言 + 字节数 9029；W11-2 前曾错误钉为占位符 `You are a helpful assistant.`），追加 low 指令后无 `Skills:`。每个 case 都断言 system 不含向量给定的 cwd、不含 `Skills:`，并用 `encode_request` 反查 wire 上的 system 字节与期望一致、API thinking 字段与现状一致。**ai6 落点/简化**：原版在 `llm_stream` 每次请求前拼接；ai6 在 `src/deps.ta` 装配期用同一模型能力判定一次算定并交给 `Deps.system`，保证 session 内 system 字节稳定（W5-8 冻结与 W5-12 指纹沿用该值）；`thinking` 空值按原版 `NormalizeThinkingLevel` 回落到 high。默认 prompt 的 `Skills: ...` 摘要按 W5-D3 移除，skill 候选只在 prefix 的 `<agent:skills>` 块出现；CLI `--system-prompt @file` 的 64KB 截断未推广到 role/AGENTS.md（I14）。**W11-2 订正**：expect_default_prompt 由占位符改为内嵌 prompt.md 全文（占位符属超出登记范围的偏离，审计 `ai6/.pge/investigate-W11-systemprompt.md` G1）；无 role / role 缺文件回退现与原版内嵌 prompt 一致，role memory 追加见 `llm/request/role-memory-system`。 |

### W11-2：内嵌默认 prompt 与 role memory 追加（G1/G2/G3 订正）

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `llm/request/role-memory-system` | 原源码 + 审计 | `/Users/genius/project/ai/pkg/agentconfig/config.go:100-118`（role 的 system_prompt 逐字为 system，memory 文件存在时以单个 `\n` 追加到 system 末尾、缺失静默跳过）、`pkg/app/rpc_helpers.go:21-25`（system_prompt 文件缺失时告警并落回内嵌 prompt.md，进程继续）；审计 `ai6/.pge/investigate-W11-systemprompt.md` G1/G2/G3；任务书 W11-2 | `sort:fields` | `tests/llm_test.ta#run_role_memory_system_vector`；`tests/vectors/llm/request/role-memory-system.json` | 3 个 case（reasoning 模型隔离 thinking 追加，只看 role prompt 本身；fake FS → `config.load` → `deps.system_with_thinking` → `providers.encode_request` 反查 wire system 字节）：①role 有 system_prompt.md 无 memory.md → system = sp 逐字且 warnings 为空（memory 缺失静默）；②sp + memory 都在 → system = sp + `"\n"` + memory 逐字（单个换行分隔）；③sp 文件缺失 → system = 内嵌 prompt.md（首行 `You are a pragmatic AI coding assistant.` + 字节数 9029），warnings 恰好一条 `WARN role coder: system_prompt missing, using default`，`config.load` 不返回 Err（进程不失败）。无 role 时内嵌 prompt 全文的 wire 断言由 `llm/request/thinking-system` case ⑤ 覆盖。**ai6 落点/等价说明**：memory 拼接在 `modules/config.ta load_role` 装配期一次算定，`Deps.system` 沿用 `role_prompt`（与 W5-9 装配期落点一致）；warning 文案沿用 ai6 既有 `WARN role <name>: system_prompt missing, using default`（原版为 error 日志 + fall-through，语义等价：仅告警并回退内嵌 prompt，不退出）。

### W5-10：工具定义顺序的 wire 级回归（G5.10）

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `agent/tool-order-hash` | 原源码 + 设计契约 + 设计推导 | `/Users/genius/project/ai/pkg/agent/llm_stream.go:85-88`（tools 顶层数组进请求）、`pkg/tools/registry.go:24-30`（`All()` 遍历 map，单独重建时 schema 顺序可能变）；`docs/design/prompt-injection.md:26,45-49,184`（P4/§2②/C5）、`:202-220`（O5）、`:230`（A3）；`/tmp/w5-audit.md` §1.12/§2 G5.10；`.pge/w5-decisions.md` W5-D7；ai6 `modules/tools/registry.ta:96-101`（`keysort`）、`src/deps.ta:2223-2250`（装配期一次算定）、`modules/agent/loop.ta:918-925`（逐请求复用）；任务书 W5-10 | `drop:ts`, `sort:fields`；wire `tools` 数组按 `json.write` 后逐字比较，不用 `sort:fields` 掩盖顺序 | `tests/agent_test.ta#expect_if_wire_tools`；`tests/vectors/agent/tool-order-hash.json` | 两个请求（第 1 轮工具调用 + 第 2 轮最终文本）的 `llm_request_json` body 各取顶层 `tools`，断言：①数组文本逐字等于 golden 且与另一轮完全相等；②每轮工具名序列按给定非字典序顺序固定（集合与顺序双重钉死）；③请求数为 2。输入顺序故意不成字典序，用来捕获「在工具回合间重排/去重」；真实 registry 的字典序由 `tools/specs-sorted` 单独覆盖，本棒不改任何排序/编码实现。`tools_changed` miss reason（含 `llm_prefix_cache_check` 事件）属 W5-12，本棒只断言 wire 数组本身；若真实请求出现顺序漂移应 BLOCKED 另开实现棒，不得改断言掩盖。 |
### W5-11a：runtimeState kind 的 WAL / hydrate / ACP 通路（G5.7 前件）

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `session/runtime-state-kind` | 设计契约 + 设计推导（W5-11 阻断后拆分） | `docs/design/prompt-injection.md:30` P7、`:156-162` §6（`Kind=runtimeState`，持久化 user 消息）；`docs/design/session-and-resume.md:98`（`metadata.kind` 已知取值含 `runtimeState` / `canary`）；`.pge/w5-decisions.md` W5-D12（不改 `llm.Message`，kind 走语义 payload 的 `meta.kind`）；`/tmp/W5-11-report.md` Stop Condition 1；任务书 W5-11a | 无（逐字比较落盘行） | `tests/session_test.ta#run_append_order`；`tests/vectors/session/runtime-state-kind.json` | 三条 append 的落盘字节逐字钉死：①`meta.kind="runtimeState"` → `message.metadata.kind="runtimeState"`；②canary 既有 `meta.empty_response=true` → `metadata.kind="canary"` 不回退；③无 `meta` 的普通消息无 `metadata` 字段。**ai6 推导**：原版用 `llm.Message.Kind` 字段承载，ai6 因 WAL 兼容按 W5-D12 改用语义 payload 的 `meta.kind`，session owner 统一映射成原版读得到的 `metadata.kind`；不改 WAL 行格式，不改 `llm.Message` 形状。 |
| `hydrate/runtime-state-kind` | 设计契约 + 设计推导 | `docs/design/prompt-injection.md:30` P7、`:166-172` C7/O10（成功水合后 kind 可去重/可识别）；`docs/design/session-and-resume.md:98`；`modules/agent/hydrate.ta:31-40,73-77,341-342`（`Hydrated.kind` 是 llm.Message 放不下的旁路字段）；任务书 W5-11a | 无（内联断言） | `tests/hydrate_test.ta#check_runtime_state_kind` | 解码 `message.metadata.kind="runtimeState"` 的 canonical entry：`hydrate.kind == "runtimeState"`、content/summary 未被 kind 改变、`llm.Message` 的 role 仍是 `user`（形状不变）；`metadata.kind="canary"` 仍归为普通 `"message"`。**ai6 推导**：只新增一个 kind 识别分支，不为之扩 `llm.Message`。 |
| `acp/runtime-state-kind-skip` | 原源码 + 既有契约回归 | `/Users/genius/project/ai/pkg/protocol/acp.go:350-443`（`replayHistory` 跳过非用户可见消息）；`docs/design/prompt-injection.md:156-162,202-208` §6/O10（runtimeState 不展示）；`docs/design/rpc-protocol.md:73,156`（会话回放跳过 compaction summary / runtimeState）；ai6 `src/main.ta:806-811,894,917,947`（`acp_skip_payload` 认两种形状的 kind）；任务书 W5-11a | 无（内联断言） | `tests/acp_replay_test.ta#check_runtime_state_skip` | 一条带 `meta.kind="runtimeState"` 的历史消息在 ACP replay 中不产生任何 update，前后两条普通 user 消息照常回放；断言完整 update 序列与隐藏文本不出现。 |
| `acp/runtime-state-kind-store-shape` | 原源码 + 实测 + 设计推导 | `/Users/genius/project/ai/pkg/protocol/acp.go:350-410`（回放按 Kind 跳过不可见消息）；`docs/design/rpc-protocol.md:73,156`；`docs/design/prompt-injection.md:156-162` §6（真实持久化 Kind 是 `runtimeState`）；`docs/design/session-and-resume.md:98`（store 消息字段为 `metadata.kind`）；`.pge/eval-W5-11a.md` §0（真实路径探针：store 形状未跳过，`meta.kind` 对照跳过）；`src/deps.ta:1353-1356`（`cmd_full_messages` 取 session store 的 `messages` 数组）、`src/main.ta:806-811`（helper 同时识别 `meta.kind` 与 `metadata.kind`）；任务书 W5-11a-fix | 无（内联断言） | `tests/acp_replay_test.ta#check_store_metadata_kind_skip` | 真实 `acp_history_from_messages` 路径回放 store 形状消息：head/tail 无 `metadata`、中间一条普通消息带空 `metadata`，三条可见 user 消息顺序逐字断言；`metadata.kind="runtimeState"` 与 `metadata.kind="compactionSummary"` 两条的隐藏文本均不得出现。**ai6 推导/偏离**：原版用 `llm.Message.Kind` 承载 kind，ai6 经 W5-11a 的 WAL 映射后 kind 落在 `message.metadata.kind`；`acp_skip_payload` 在保留语义 payload `meta.kind` 规则的同时新增 store 侧读取，同一 helper 覆盖 `acp_message_history` / `acp_calls_of` / `acp_turn_complete_rev`；空 `metadata` 仍视为普通消息。 |
| `acp/history-bounded` | 故障取证（run a1796906456169-83728-1 crash:oom）+ 设计推导 | `src/main.ta#acp_history_bounded`（短命 worker + 尾部窗口）；故障模式：handle_load/handle_new 在 acp-server actor（64MiB arena）内全量解析 1.36MB/1109 条历史并物化 HistoryMessage + State.history + protocol.replay 更新帧 → arena OOM；`tests/acp_replay_test.ta#check_history_bounded` | 无（内联断言） | `tests/acp_replay_test.ta#check_history_bounded` | ACP 回放有界化：read_messages 移入短命 worker actor（回包即亡、arena 释放），messages 先截尾部窗口 `ACP_REPLAY_TAIL=400`。断言：窗口 = 手取最后 400 条的全量 `acp_history_from_messages` 转换逐字相等；窗口外更老消息不进入回放。**ai6 偏离（有意）**：原版全量回放，ai6 只回放近期窗口——生产 run 的 64MiB arena 无法承受无界物化，窗口内语义与原版一致。 **I-1 更正（本轮）**：窗口截断仍不够——`handle_load` 在 acp-server actor 里接收 400 条 `HistoryMessage` 又在同一次回调里 `protocol.replay` + `json.write` 整包，四份表示同时驻留（实测 1.5M objects / 65MB，`crash.log: watchdog acp-server exited reason=crash:oom`，堆栈 `buffer.to_string ← json.write ← protocol.frame ← server.write_messages ← server.handle_load`）。改法：`Runtime.history(sid)` 交付的**不再是 `HistoryMessage` 列表而是已编码的帧字符串列表**（`src/main.ta#acp_history_worker` 在短命 worker 内做完 tail → `acp_history_from_messages` → `protocol.replay` → `acp.frames`；`server.ta#write_frames` 直接落盘），`State.history` 字段随之删除（它只被 append、从不被读）。断言改为在帧内容上做：`check_history_bounded` 断 401 帧（400 update + 1 commands）、首帧 `tail-msg-10`、末帧 `available_commands_update`、任一帧都不含 `older-head-`；`acp/session-load` 回放顺序不变；注入假 history 的 4 个测试改用 `acp.frames(acp.replay(sid, ...))`。
### W5-11b：runtime_state 身份快照生成与去重（G5.7 后半）

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `agent/runtime-state` | 原源码 + 设计契约 + 设计推导 | `/Users/genius/project/ai/pkg/agent/runtime_meta.go:83-124`（`runtimeStateTurnMessage` 逐字去重、`runtimeYAMLString=TrimSpace+strconv.Quote`）、`/Users/genius/project/ai/pkg/agent/llm_stream.go:494-517`（模板只含身份字段）、`/Users/genius/project/ai/pkg/agent/loop.go:153-160`（外层 turn 边界冻结）；`docs/design/prompt-injection.md:162-166` §6、`:202-208` C7/O10；`docs/design/GAPS.md` §7；`.pge/w5-decisions.md` W5-D8/D12；任务书 W5-11b | `drop:ts`, `sort:fields` | `tests/agent_test.ta#run_runtime_state_vector`；`tests/vectors/agent/runtime-state.json` | 三个连续外层 turn 逐字钉死：①首轮 `[prefix][runtime₁][q1]`；②身份未变不加消息；③cwd 变化追加 `[runtime₂][q3]`，prefix 恒在 index 0；WAL 仅新快照带 `meta.kind="runtimeState"`，经 `hydrate.decode_entry` 仍为 `hydrate.kind="runtimeState"`；`TurnStart`/`TurnEnd` 三对且内层工具回合不追加（本向量每轮文本终局）。**ai6 偏离**：kind 只在 WAL 语义 payload `meta.kind` → store `message.metadata.kind`，`llm.Message` 仍 5 字段；去重经新增 `Deps.runtime_state_lookup` 提供的 kind-aware 历史视图（fake 从 WAL 语义 payload 提取，真实 deps 读 `session_actor.visible_messages` 的 `metadata.kind`），不是原版 `AgentMessage.Kind` 字段；身份经新增 `Deps.runtime_identity`（含 run_id/role/cwd/startup_path），`startup_path` 用 ai6 的 `session_repo_root`（原版 `GetStartupPath`，不完全等价）。 |
| `agent/runtime-state-tool-round` | 原源码 + 设计契约 + 任务验收 | `/Users/genius/project/ai/pkg/agent/runtime_meta.go:83-102`（外层 turn 边界只计算一次）、`/Users/genius/project/ai/pkg/agent/loop.go:153-160`（内层工具回合不再调 `runtimeStateTurnMessage`）、`docs/design/prompt-injection.md:164-166` §6；任务书 W5-11b 验收⑧ | `drop:ts`, `sort:fields` | `tests/agent_test.ta#run_vector`；`tests/vectors/agent/runtime-state-tool-round.json` | 一个外层 turn + 两次内层 LLM 回合（先工具调用再文本终局）：快照只在第一轮 WAL 出现一次，两次 LLM 请求均可见同一条快照（prefix 后、用户输入前），`TurnStart`/`TurnEnd` 各一条，内层工具回合不追加 `runtimeState`。**ai6 偏离**：身份只经 `Deps.runtime_identity` seam 注入，kind 只落 WAL `meta.kind`，复用 W5-11a 既有通道，不新增第二套 kind 判定。 |
| `agent/runtime-state-snapshot-edge` | 原源码 + 设计契约 + 任务验收 | `/Users/genius/project/ai/pkg/agent/runtime_meta.go:83-124`（`runtimeYAMLString=TrimSpace+strconv.Quote`）、`/Users/genius/project/ai/pkg/agent/llm_stream.go:494-517`（run_id/role 缺省行、cwd/startup_path 必填）；`docs/design/prompt-injection.md:160-166` §6；任务书 W5-11b 验收④⑤与空身份路径 | `drop:ts`, `sort:fields` | `tests/agent_test.ta#run_runtime_state_vector`；`tests/vectors/agent/runtime-state-snapshot-edge.json` | 三轮逐字：①run_id/role 缺失且 cwd 含引号/反斜杠、startup_path 空 → 只输出 cwd 转义行与 `startup_path: "unknown"`；②身份全空/空白 → 不生成消息；③仅 run_id 非空、cwd/startup_path 空白 → 两行均为 `"unknown"`，role 行省略。前一轮快照持续可见，空身份轮不污染去重视图。**ai6 偏离**：`run_id` 原样透传（原版同样不 YAML 化），kind 只写 WAL `meta.kind`；`strconv.Quote` 在 ai6 只覆盖 ASCII 可打印与具名/`\xNN` 转义，非 ASCII 字节原样透传。 |
| `prompt/runtime-state-template` | 原源码 + 设计契约 + 设计推导（内联断言，无独立向量文件） | `/Users/genius/project/ai/pkg/agent/llm_stream.go:494-517`（`<agent:runtime_state/>` + 可选 run_id/role + YAML 化的 cwd/startup_path）、`/Users/genius/project/ai/pkg/agent/runtime_meta.go:121-124`（`TrimSpace` 空值→`unknown`，Go `strconv.Quote`）；`docs/design/prompt-injection.md:161` §6（不含 model/token/message 计数/动作提示）；任务书 W5-11b | 无（逐字比较） | `tests/prompt_test.ta#runtime_state_template_checks` | 逐字断言完整模板、run_id/role 缺省行省略、空白 cwd/startup_path → `"unknown"`、引号与反斜杠按 Go `strconv.Quote` 转义、`TrimSpace`、全空身份返回空串、文本无 model/token/message/动作提示。**ai6 实现**：`modules/prompt.ta` 纯规则内实现 Quote 的 ASCII 可打印 + `\a\b\f\n\r\t\v\"\\` + `\xNN` 分支，非 ASCII 字节原样透传（原版还按 Unicode IsPrint 判断；本棒输入限 ASCII 路径，见风险）。 |
| `acp/runtime-state-injected` | 原源码 + 既有契约 + 设计推导（内联断言，无独立向量文件） | `/Users/genius/project/ai/pkg/protocol/acp.go:350-443`（replay 按 Kind 跳过不可见消息）；`docs/design/prompt-injection.md:162-166` §6、`src/main.ta:806-811`（`acp_skip_payload` 双形状）；任务书 W5-11b 验收⑥ | 无（逐字比较 update 序列） | `tests/acp_replay_test.ta#check_injected_runtime_skip`；`tests/vectors/agent/runtime-state.json#identity` | 用新向量的首轮身份生成快照，再以 `acp_history_from_messages` 的 store 形状（真实 `message.metadata.kind`）回放：快照文本不产生 update、前后普通 user 消息顺序不变。**ai6 偏离**：复用 W5-11a 双形状 skip seam，不为 runtime_state 新增第二套 kind 判定。 |

### W5-11b 已知逐字不等价：快照 tag 后的空行

原版 `/Users/genius/project/ai/pkg/agent/llm_stream.go:494-517` 的 `fmt.Sprintf` 在 `<agent:runtime_state/>` 后**恒有一个空行**（模板字面量 tag 后先换行，随后 `runIDLine` / `roleLine` 各自再以 `\n` 开头；两者都为空时仍留一个空行）。ai6 `modules/prompt.ta:120-135` 按 `.pge/tasks/task-W5-11b.md` 的锁定约束输出 tag 后直接接首个字段（run_id / role / current_workdir），**没有该空行**。这是**已知逐字不等价**，不是「与原版等价」：快照文本字节、因而 LLM 请求中的消息字节与原版不同；身份字段、去重、顺序、ACP 不可见性等语义不受影响。理由：W5-11b 任务书与 `docs/design/prompt-injection.md` §6 的文字模板显式锁定无空行形式，新增向量逐字钉死该形式；按 AGENTS.md「有意的偏离必须写进 ORIGIN.md 并注明非等价」在此登记。若后续要求 byte-level 对齐原版，需单开棒同步改 `modules/prompt.ta`、三个 agent 向量、`tests/prompt_test.ta` 与本条，不得当作等价重构。

### W5-12：前缀指纹 / miss reason / cache_read（G5.9）

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `agent/prefix-cache-fingerprint` | 原源码 + 设计契约 + 设计推导 | `/Users/genius/project/ai/pkg/agent/llm_prefix_cache.go:13-25,50-75,82-134`（原因名逐字、比较顺序、`diverge_index`、check 事件九个字段）、`pkg/agent/llm_stream.go:98-106,195-213`（`llm_call` span B/E 与 `cache_read`）；`docs/design/prompt-injection.md:37,54,92-94,190-197`（C3/C8/指标）；`.pge/w5-decisions.md` W5-D9；`/tmp/task-W5-12.md` A1-A5 | `drop:ts`, `sort:fields` | `tests/agent_test.ta#run_prefix_cache_vector`；`tests/vectors/agent/prefix-cache-fingerprint.json` | 9 个纯规则 case：FNV-1a 64 偏移量、显式 reset 覆盖 `cold_start`、`cold_start`、`model_changed`/`system_prompt_changed`/`tools_changed` 的优先级与三个 changed 标志、`appended`/`truncated` 命中、`messages_diverged` 与 0 基 `diverge_index`；另 4 轮真实 actor 轨迹：冷启动 miss check、追加命中无 check、fake `message_edits.drop_tail` 截断命中、fake `message_edits.set_at_index` 中间消息分歧（check 计数 2/7、`diverge_index=1`）。**非等价项**：①原版对 Go `json.Marshal(LLMMessage/Tools)` 的字节做 FNV-1a，ai6 对 `modules/llm/types.ta` 消息/工具构造的 canonical JSON（`json.write`，dict 按 key 升序）字节做 FNV-1a，序列化字节不同，只保证 ai6 内部同字节同哈希、任一要素变化可检出；②TA Int 为 48 位，FNV-1a 64 的 hash 用 `(hi32,lo32)` 对表示并逐字节实现，不复用原版 `hash/fnv`；③原版 `llm_call` 是 perfetto span 对象，ai6 用 `llm_call` B/E 两个 trace 事件表达，spanId 由 turn span 派生（`id-N-llmM`），不新增 `deps_new_id()` 调用；④ai6 `Usage` 没有 `total_tokens`，E 事件不携带该字段；⑤压缩路径的显式 reset 只在纯规则与 actor 状态入口具备，W5 不接线（W6）。旧 `trace_events` 断言只检查既有事件子序列，新事件由 `prefix_trace_events`/`llm_call_events`/`check_events` 单独钉死。 |
| `llm/sse/cache-usage` | 原源码 + 设计契约 + 设计推导 | `/Users/genius/project/ai/pkg/llm/usage.go`（`PromptTokensDetails.CachedTokens`）、`pkg/agent/llm_stream.go:205-213`（未上报省略 `cache_read`、显式 0 保留）；`docs/design/prompt-injection.md:196`；`/tmp/task-W5-12.md` A6 | `drop:ts`, `sort:fields` | `tests/llm_test.ta#run_vector`（`check_cache_usage`）；`tests/vectors/llm/sse/cache-usage.json` | `usage.prompt_tokens_details.cached_tokens=7` 进入 `Done(usage)`，`input/output` 逐字不变。**非等价**：原版优先 `llama.cpp Timings.CacheN`、回退 `cached_tokens`；ai6 的 SSE 层没有 `timings` 来源，只用单一 `cached_tokens` 值（未上报以 `-1` 哨兵区分显式 0），故不逐字等价于双来源优先级。agent 侧 `done:i:o` 保持旧语义（未上报），`done:i:o:c` 表达显式值；`TokenUsage` TurnEvent 仍只有 `(input, output)`。 |

### W5-13：per-role skill-stats 路径隔离与冻结落盘（G5.13）

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `deps/skill-stats-per-role` | 原源码 + 设计契约 + 设计推导 | `/Users/genius/project/ai/pkg/app/rpc_setup.go:202-218`（role 非空用 `<agentDir>/roles/<role>/skill-stats.json`、缺文件创建、失败只 `slog.Warn`；无 role 用全局文件且不创建）、`pkg/skill/stats.go:53-59`（`LoadStats` 空文件 `version=1/topN=10/entries={}`）、`pkg/skill/formatter.go:125-127`（展示后 `RecordShown` + `Save`）；`docs/design/role-and-instructions.md:21,27,56,64,98-106,115,232`（I2/I8、符号链接透明、步 11、stats 行、O11）；`docs/design/prompt-injection.md:120-127`（stats 路径与记账）；`docs/design/GAPS.md:198`；`.pge/w5-audit.md:47`；`.pge/w5-decisions.md` W5-D4/D7/D16；任务书 W5-13 A1-A7 | 无（假 IO 逐调用/逐字节比较） | `tests/deps_test.ta#skill_stats_per_role_vector`；`tests/vectors/deps/skill-stats-per-role.json` | 路径三例（无 role 全局 / coder / reviewer）与符号链接 role 保留目录名；`resolve_startup_role` 的 meta 恢复与显式覆盖结果喂给同一路径 seam；缺文件恰好创建一次、已存在零写且原字节不变；写失败只告警并返回 role 路径；A/B 分别用假 IO actor，A 的 `record_usage`+`save` 不改 B/全局字节，B 的 `select` 名单不变；冻结 key 变化时 `load→record_shown→save`，同 key 命中无额外 IO，重载可见 `lastShown`/`decayStep`。**非等价项**：①空 stats JSON 字段顺序按 ai6 `json.write` 的字典序（`decayStep,entries,topN,version`），不逐字等价于 Go `encoding/json` 的结构体字段顺序；只保证四字段语义一致且可被 `skill_stats.load` 读回空，故不声称逐字等价。②原版是结构化 `slog.Warn("[SkillStats] failed to create stats file for role", "role", ..., "path", ..., "error", ...)`，ai6 经 `warn_sink` 渲染为含同一消息前缀、role 与路径的单行文本（无 `error` 字段），语义告警但非结构化等价。③`find_skill` 的 Count/LastUsed 生产接线由 #470 补齐（见 `deps/skill-progressive-wiring`），此前延后项已解除；④L3 真 role e2e 本棒未做（会碰真实 `~/.ai`），留 phase review 单独裁定；⑤无 role 缺文件不主动创建，与原版一致。 |

### W5-GATEFIX：Phase E 全量门夹具/向量对齐（2026-12-02）

| 向量 / 观测点 ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `scenarios/tool-round`、`scenarios/queue-second-prompt`、`scenarios/compact-request`、`ctl/r5b-steer-wal-pair`、`scenarios/r5c-abort-wal` 的 `trace_labels` | 原源码 + 设计契约 + 设计推导（对齐已批准行为） | `/Users/genius/project/ai/pkg/agent/llm_prefix_cache.go:13-25,50-75,82-134`（原因名逐字、`diverge_index`、check 事件九字段）、`pkg/agent/llm_stream.go:98-106,195-213`（`llm_call` B/E 与 `cache_read`）；`.pge/w5-decisions.md` W5-D15（`llm_call` B/E 事件化、`prefix_diverge_index`、显式 reset 未在压缩点接线）；`tests/vectors/agent/prefix-cache-fingerprint.json`（`llm_call_events`/`check_events` 权威样本）；`/tmp/w5-phase-gates-test-scenarios.log` 的逐事件 `got` | `drop:ts`, `sort:fields`（沿用向量原归一化） | `tests/scenarios_test.ta#trace_label`（:199-205 投影、:457-458 断言入口）；`make test-scenarios` | W5-12 新增的 `llm_call` B/E 与 `llm_prefix_cache_check` I 事件在 L2 场景向量中漏同步（Evaluator 当时禁止跑全量门），本棒仅按已批准输出补齐 `trace_labels`：冷启动 `cold_start`（miss）、消息追加 `appended`（hit，无 check）。该批中 `scenarios/compact-request` 的「压缩后 `messages_diverged`（0 基 `prefix_diverge_index=0`，不是显式 reset）」是 W5 时点值，已被 W6-F2 改为显式 reset `compaction:pre_llm_threshold`（`diverge_index=-1`），见上文 `scenarios/compact-request` 行与文末 W6 节；其余向量仍沿用 W5 值。原有事件逐字保序保留，其余字段（`llm_calls`/`turn_*`/`wal_*`/`tool_calls`/`cancel_records`/`request_messages`/`forbidden`）未改；**非等价项沿用 W5-4/W5-12 既有登记**，本棒不引入新的等价声称。 |
| `tests/daily_smoke.sh` 的 role 夹具 `~/.ai/roles/coder/agent.yaml` | 原源码 + 设计契约 | `/Users/genius/project/ai/pkg/agentconfig/config.go:63-78`（`version != 1` 硬错误，`version: 1` 为合法值）；`docs/design/role-and-instructions.md` I1/I2/I16；`.pge/w5-decisions.md` W5-D4/W5-D7；`/tmp/w5-phase-gates-smoke.log`、`/tmp/w5-phase-smoke-retry.log`（`serve.log` 为 `unsupported agent config version: 0`） | 无 | `make smoke` | smoke 自建的 role YAML 缺 `version` 导致 serve 早退、id-file timeout；两处夹具补 `version: 1`（主流程与 cold-restart 流程），不改 smoke 流程/端口/断言/`--role` 使用方式，保留 `SMOKE-FAIL workspace kept` 行为。version 硬错误本身属 W5-4 权威行为（`config/role-symlink` case ②③④），未删除或放宽；**非等价项沿用 W5-4/W5-12**，本棒只修夹具。 |
### W6 / Phase F：全量来源登记与非等价（W6-F5，2026-12-02）

本段由 W6-F5 作为 ORIGIN 唯一写入者追加：**只登记来源与偏离，不改任何向量断言或实现**。W6-F1–F4 已分别由 Evaluator 判 PASS（`.pge/eval-W6-F1.md`、`-F2.md`、`-F3a.md`、`-F3b.md`、`-F3c.md`、`-F4.md`）；裁定见 `.pge/w6-decisions.md` W6-D1/D2/D3/D5/D8，审计锚点见 `.pge/w6-audit.md` G6.11/G6.13/G6.14。

#### W6 修改过的 JSON 向量（既有条目已逐条核对/更新备注）

| 向量ID | 来源类型 | 来源 / 锚点 | 归一化 | 对应向量文件 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `context/decide/hard-force` | 原源码 + 设计契约 + 规格推导 | 原版 `pkg/compact/compact.go:649-668,930-949`、`pkg/compact/canary.go:25-42,45-64`；`docs/design/context-management.md` I4；`.pge/w6-decisions.md` W6-D1；`.pge/eval-W6-F1.md` | `sort:fields` | `tests/vectors/context/decide/hard-force.json` | 已更新既有条目备注：除原版硬阈值 >= Force 外，补入 canary 失败 → `canary_forced` → Force；依据更具体的 I4，强制一次、不重试 ask、不二次压缩。`docs/archive/tinyactor-rewrite-design.md` 旧 D10「不通过就不压缩」属文档漂移，F5 已改正，不是另一套行为。 |
| `context/compact/failure` | 原源码 + 设计契约 + 规格推导 | 原版 `pkg/compact/compact_summary.go:96-135`、`compact.go:467-472`；契约 I5/A9；`.pge/w6-decisions.md` W6-D2；`.pge/eval-W6-F1.md` | `sort:fields`、`script:llm=no-network`、`render:llm-message=role|text` | `tests/vectors/context/compact/failure.json` | 已更新既有条目备注：3 次 retryable 摘要失败 + 退避事件 2s/4s，末次 `Error:compact-llm-failed`；`finalExcludes=[]`、全部 20 条原样保留、下一次请求仍是压缩前全文。旧文「保留最近5条」已废止。 |
| `context/compact/history-not-recalled` | 原源码 + 设计契约 + 规格推导 | 原版 `pkg/compact/compact.go:434-500`、`pkg/session/entries.go:28-31,91-103`；契约 I7；`.pge/w6-decisions.md` W6-D8 | 同上 | `tests/vectors/context/compact/history-not-recalled.json` | 已更新既有条目备注：只约束「压缩后 LLM 请求体不含 OLD-*，含 summary + 5 条 recent」；I7 另要求旧消息归档并可被 ai6 `ai history` CLI 召回（命令面 W8），原版 CLI 不读归档页。两种「召回」不得混写。 |
| `agent/compaction` | 原源码 + 规格推导 | 原版 `pkg/agent/loop.go:210-212`、`pkg/compact/compact.go:592-635`；契约 I5/I7/I9/I13/I14/A9；`.pge/eval-W6-F2.md`、`-F4.md`；W6-D2/D4/D5 | `drop:ts`、`sort:fields` | `tests/vectors/agent/compaction.json`（含 `#failure`、`#cap` 内联 case） | 已更新既有条目备注：新增归档字段形状（content block/`entryId`/`metadata.kind`/字符串 `timestamp`/`toolCallId`）、压缩后显式 reset `compaction:pre_llm_threshold`、失败 no-op 与 capped 数组承载；非等价条目见下表。 |
| `scenarios/compact-request` | 原源码 + 规格推导 | 原版 `pkg/agent/loop.go:210-212`、`pkg/compact/compact.go:638-741`；`.pge/eval-W6-F2.md`；`.pge/w5-decisions.md` W5-D15 | `drop:ts`、`sort:fields` | `tests/vectors/scenarios/compact-request.json` | 已更新既有条目备注：压缩后 `llm_prefix_cache_check.reason` 与 `prefix_cache_reason` 均为 `compaction:pre_llm_threshold`（`diverge_index=-1`），不再用 W5 时点的 `messages_diverged`；压缩后请求体仍不含旧消息，turn 边界仍恰好一次。 |
| `commands/state-changes` | 原源码 + 设计契约 | 原版 `pkg/app/rpc_config_handlers.go:403-545`、`rpc_session_handlers.go:441-465`、`rpc_message_handlers.go:17-30,37-111,162`；契约 §7；`.pge/eval-W6-F3c.md` | `trim:trailing` | `tests/vectors/commands/state-changes.json` | 已更新来源：source 补入 `/compact` 三态锚点；本向量自身只断言命令清单（`catalog_names`/`available_last`），三态回包/trace 由 `ctl/r5-slash-guards.json` 与 `deps_test.ta#f3c_*` 承担，未在备注里虚增断言。 |
| `ctl/r5-slash-guards` | R5 原版实测 + 原源码 + 设计契约 | F-GS11-3；原版 `pkg/app/rpc_help_handlers.go:14-83`、`rpc_message_handlers.go:17-30`；契约 §7；`.pge/eval-W6-F3c.md` P3-1 | `sort:fields`、`trim:trailing` | `tests/vectors/ctl/r5-slash-guards.json` | 已更新来源：六条 slash 守卫行为不变；source 补入 `/compact` 三态锚点，queued trace source 与原版差异另列非等价条目。 |
| `ctl/set-config-auto-compaction` | 规格推导 + 生产装配 | `docs/modules/07-ctl-subagent.md` §5 R7.13；契约 §7 idle 调度；`modules/context/idle.ta`；`.pge/eval-W6-F3b.md`、`-F3c.md` | `sort:fields`、`trim:trailing` | `tests/vectors/ctl/set-config-auto-compaction.json`（含 `production.expect` / `production.f3c.expect`） | 已更新来源/备注：同一 JSON 现同时承载 F3b 生产 idle 装配（TTL arm、opt-out cancel、re-arm only after next TurnEnd、deepseek 不 arm）与 F3c `/compact` 三态回包（queued/success/failure）；生产 wrapper 曾吞掉 config 的旧缺口已闭合。 |

#### W6 内联向量与规则来源（无 JSON 文件，写入测试函数/向量 case 名）

| 向量 / 观测点 ID | 来源类型 | 来源 / 锚点 | 归一化 | 测试入口 | 断言与偏离说明 |
| --- | --- | --- | --- | --- | --- |
| `context/W6-F1#w6_template` | 原源码 + 规格推导 | 原版 `pkg/prompt/compact_summarize.md:1-64`；`.pge/eval-W6-F1.md` §4（独立 Python 逐字比对 3453 chars/65 行 identical） | 无（内联逐字断言） | `tests/context_test.ta#w6_template` | 官方摘要模板逐字存在 65 行、Skills Loaded/Behavioral Constraints/`<agent:compact>` 边界齐全；`summary_plan()` = (3 次, 2000ms, 4000ms)，退避只发 `Error:summary-retry:N:ms` 事件不 sleep。 |
| `context/W6-F1#w6_canary` / `#w6_forced_flow` | 原源码 + 设计契约 + 规格推导 | 原版 `pkg/compact/canary.go:25-42,45-64`、`compact.go:834-851,930-949`；契约 I4；W6-D1；`.pge/eval-W6-F1.md` | 无（内联精确事件/次数） | `tests/context_test.ta#w6_canary`、`#w6_forced_flow` | canary 从消息读回、成功后才清理重种；首行报值校验失败 → `canary_forced` 强制压缩恰好一次（ask 仅一次、摘要仅一次），第二次 check 为 `none`、无二次压缩；旧 D10「失败就不压缩」已按 I4 纠正。 |
| `context/W6-F1#w6_split` / `#split/tail-small20` / `#split/tail-cap100` | 原源码 + 设计契约 + 规格推导 | 原版 `pkg/compact/compact.go:102-113,270-297,389-463`、`pkg/context/token_estimation.go:10-20`；契约 I6、§5.1；W6-D3；`.pge/eval-W6-F1.md` P0 修复复核 | 无（可区分 ID 逐条比较） | `tests/context_test.ta#w6_split`、`#w6_split_tail_small20`、`#w6_split_tail_cap100` | `recent` 是最新端后缀且保持原序、`old` 是最旧端前缀、`old∩recent=∅`、最新消息不丢；>50 强制保留约 30%、`minKeep` 回退分支有覆盖。**W6-D3 token floor**：`message_chars/4`、`limit/2`、`threshold*30/100`、`available*75/100` 均为整数除法（floor）；模块文档旧 `ceil` 已由 F5 纠正，实现不动。 |
| `context/W6-F1#w6_request_shape` / `#w6_hint` / `#w6_full_flow` / `#w6_noop_flow` | 原源码 + 设计契约 + 规格推导 | 原版 `pkg/compact/compact.go:743-788,495-521`；契约 I3/I7/I8；`.pge/eval-W6-F1.md` | 无（内联请求体/事件断言） | `tests/context_test.ta#w6_request_shape`、`#w6_hint`、`#w6_full_flow`、`#w6_noop_flow` | ask/summary 复用注入的 system/tools/thinking/prefix/sessionID 同序；summary 前插 `ai history` 指引（archive note），尾部 `compaction_hint` 为 agent-visible/user-hidden；成功路径事件仅 Start/End、失败路径见 `context/compact/failure.json`；≤50 且放得下 → `kind=noop`，零事件/零 entry/零摘要调用。 |
| `agent/compaction#failure` / `#cap` | 原源码 + 规格推导 | 原版 `pkg/context/agent_state.go:36-60`、`pkg/agent/llm_prefix_cache.go:48-64`；契约 I5/A9；W6-D2/D4/D5；`.pge/eval-W6-F2.md`；issue #518 后失败也发 End（见文末 §issue-518） | 无（内联逐字段断言） | `tests/agent_test.ta#run_compaction_failure_case` / `#run_archived_cap_case`（：`1006`、`:1079`） | 摘要失败：events 为 `CompactionStart` + `CompactionEnd`（error 变体，`error=compact-llm-failed`；#518 对齐原版 `pkg/agent/loop_state.go:115-123` 失败发 End）、无 compact entry、两次 LLM 请求均为原文、无 reset check event、`TurnEnd` 仍一次；cap：200 条被截到 ≤128 条且 ≤262144 字节、保留最新端、分片元数据字段齐全。 |
| `deps/F3a#collector` / `#ask-verdict` / `#request-shape` / `#recompute` | 原源码 + 设计契约 + 规格推导 | 原版 `pkg/compact/compact.go:743-788`、`pkg/agent/llm_stream.go:42-83`；契约 I3/I4；`.pge/eval-W6-F3a.md` | 无（fake LLM/WAL 逐调用断言） | `tests/deps_test.ta#f3a_collector_vector`、`#f3a_ask_verdict_vector`、`#f3a_request_shape_vector`、`#f3a_recompute_vector` | 真 ask LLM 的 yes/no 按逐字 canary 判定；ask/summary 请求复用 system/tools/prefix/sessionID；`/model` 与 session 切换触发重算，不回退 F2 reset/no-op。来源非「自洽夹具」：fake 只提供网络边界，断言读真实注入路径的请求/事件。 |
| `deps/F3b#production-idle` | 原源码 + 设计契约 + 规格推导 | 契约 §7 的 5 条 idle 调度；`modules/context/idle.ta`；`src/deps.ta` wrapper；`.pge/eval-W6-F3b.md`；`tests/vectors/ctl/set-config-auto-compaction.json#production.expect` | 无（fake arm/cancel/run 逐事件断言） | `tests/deps_test.ta#f3b_prod_idle_vector`、`#f3b_gates_vector`、`#f3b_prompt_vector`、`#f3b_queued_vector`、`#f3b_real_compact_vector` | provider TTL 295s arm、deepseek=0 不 arm；新 prompt 取消旧 epoch 且排队等 run 完成；fire 四门禁（epoch/busy/auto/threshold）；真压缩 trace `source=idle` 且写 WAL；失败只记 `idle.failed:failed`、不重试不再 arm。 |
| `deps/F3c#tri-state` | 原源码 + 设计契约 + 规格推导 | 原版 `pkg/app/rpc_message_handlers.go:17-30,37-111`；契约 §7；`.pge/eval-W6-F3c.md`；`tests/vectors/ctl/set-config-auto-compaction.json#production.f3c.expect` | 无（回包/trace 逐字断言） | `tests/deps_test.ta#f3c_flag_vector`、`#f3c_auto_off_vector`、`#f3c_manual_compact_vector` | queued → 逐字 `{"status":"queued"}`；idle 成功 → B/E trace `source=manual_command`、`wal|compaction` 且上下文真替换；失败 → `trace|compaction|E|manual_command|compact-llm-failed:llm-error`（A2 kind 透传，run a1796906 修复）、无 WAL、回 `compact failed: failed`；auto=false 时手工 `/compact` 仍可执行。 |
| `archive/f2-shape` | 原源码 + 设计推导 | 原版 `pkg/context/message.go:35-38,79-84,104`（`AgentMessage` 字段）、`pkg/compact/compact.go:592-635`（归档落盘）；`.pge/eval-W6-F4.md` §4 来源 1–5；`/tmp/w6-f4-result.md` §4 | 无（inline 精确逐字段断言，51 条） | `tests/session_test.ta#archive/f2-shape`（：`861-871`） | session owner 把 producer 的 `archived` 数组逐字段落盘：`role/content blocks/entryId/metadata.kind/字符串 timestamp/toolCallId` 全部保真，3 页/3 WAL 行/seq=2；内容块类型 `["text","tool_call","text"]`、kind `["user","assistant","tool_result_archived"]`。`entryId`/`timestamp` 是 producer 注入值，不声称与原版生成来源等价。 |
| `archive/f2-cap` | 原源码 + 设计推导 | 原版字段统计 `.pge/eval-A6.md:40-48`；producer 上限 `modules/agent/loop.ta:1023-1090`；W6-D5；`.pge/eval-W6-F4.md`、`.pge/w6-decisions.md`；`/tmp/w6-f4-result.md` §4 | 无（inline 精确断言，12 条） | `tests/session_test.ta#archive/f2-cap`（：`930-948`） | capped 数组（128 条 / 262144 字节）透传不破坏：页 1 行数=`keptEntries=128`、`first/last entryId=archived-12/archived-139`、页 2 一行、无半截页、WAL seq 1/2/3；`archivedShard` 元数据只留 agent 侧 WAL，归档页不写分片行。上限本身为 ai6 自加、非等价，见下表。 |

#### W6 有意偏离 / 与原版可观察差异（一律不称等价）

| 观测点 ID | ai6 行为 | 原版行为 | 来源 | 非等价理由 |
| --- | --- | --- | --- | --- |
| `agent/compaction` 压缩后 reset reason | 压缩点主动置 `PendingCacheResetReason="compaction:pre_llm_threshold"`，下一次 `llm_prefix_cache_check.reason` 为该值、`diverge_index=-1` | 生产路径未置 pending reset，压缩后按消息差异报 `messages_diverged`（0 基 `diverge_index=0`）；原版只在 `llm_prefix_cache_test.go:234-235` 测过 pending reset 清零 | 原版 `pkg/context/agent_state.go:36-60`、`pkg/agent/llm_prefix_cache.go:48-64`；W6-F2 `.pge/eval-W6-F2.md`；`tests/vectors/agent/compaction.json`、`tests/vectors/scenarios/compact-request.json` | W5-D15 时该接线未做；W6-F2 新增属 ai6 实现选择，trace 字段可观察不同，不得沿用 W5 的 `messages_diverged` 描述。 |
| `deps/F3c#queued-final-turn-deferred` | 用户在最终答案流式输出期间发 `/compact`，ctl 回 `queued`，但本 turn 不再有 `await_llm`；flag 留到下一个 prompt 的工具步边界由 `deps_decide` 消费，trace source 为 `pre_llm_threshold` | 原版在最终响应的 `agent_end` 前执行 queued 手工压缩，传 `manual_command` | 原版 `pkg/agent/loop.go:279-284`；`src/deps.ta#with_manual_compact_flag`（`:1200-1208`）；`modules/agent/loop.ta#finish`（`:921`）、`#await_llm`（`:1291`）；`.pge/eval-W6-F3c.md` P3-1 | ai6 的 flag 消费点只在 `deps_decide`/`await_llm`，`finish` 不检查；本 turn 已无工具步边界，推迟到下一 prompt 属可观察偏离，登记而非称等价。 |
| `deps/F3c#queued-trace-source` | streaming `/compact` 在下一个工具步边界由 `await_llm` 消费 Force，trace `compaction` B/E 的 `source="pre_llm_threshold"` | `pkg/agent/loop.go:279-284` 的 queued 手工压缩传 `"manual_command"` | `.pge/eval-W6-F3c.md` P3-1；`modules/agent/loop.ta:1138`；契约 §7/O16/I12 未规定 queued source | 三态回包与 idle 成功态 source 均对齐，但 queued 态 trace 字段与原版不同，属可观察偏离。 |

| `deps/F3c#failure-reply` | 非 success 的 `manual_compact_reply` 返回裸 kind（`failed`/`noop`），`/compact` 命令回复由 run_effect 统一包成 `/compact failed: <kind>`，实测 `/compact failed: failed` | 原版 handler 原样返回压缩错误，斜杠展示层由 dispatchACPCommand 统一加 `/<name> failed: ` 前缀（`pkg/protocol/acp.go:553-563`） | `.pge/eval-W6-F3c.md` P3-3；`src/deps.ta#manual_compact_reply`；`tests/vectors/ctl/set-config-auto-compaction.json#production.f3c.expect.error_reply` | 修复前 ai6 双层包裹（manual_compact_reply + run_effect）实测叠加成 `/compact failed: /compact failed: compact failed: noop`；现前缀唯一归属命令展示层，与原版形状一致。 |
| `deps/F3c#empty-ask-ctx` | 尚无 LLM 调用时 `ask_ctx` 快照为空，`compact.compact` 走 `split_noop` → `kind=noop` → 命令回复 `/compact failed: noop`（或失败分支 `/compact failed: failed`），不产生真实压缩 | 原版 idle `/compact` 直接对活 `AgentContext` 压缩，不受「是否已有快照」影响 | `.pge/eval-W6-F3c.md` P3-3；`modules/context/compact.ta:688`、`src/deps.ta#manual_compact` | ai6 手工路径依赖已记录快照，空快照时的 no-op/failure 与原版可观察行为不同。 |
| `deps/F3c#tokens-after` | `tokensAfter` 由注入后的消息重新估算，summary + archive note + hint + canary 可能使 `tokensAfter > tokensBefore` | 原版同样报告压缩前后 token 数，但契约/命令回复没有「压缩必降 token」的承诺；此处只登记 ai6 实测口径 | `.pge/eval-W6-F3c.md` P3-3；`modules/context/compact.ta` 的 `CompactResult` 构造；W6-D3 floor | 不把回包中的 token 数当作「必然下降」的等价承诺；floor 估算与注入项叠加会抬升。 |
| `context/compact/failure` 事件形状 | 摘要失败只发 `Error:compact-llm-failed`、无 `CompactionEnd`、不写 compact entry，上下文与下一次请求原样 | 原版 `pkg/agent/loop_state.go:115-147` 失败发 End(error) | `tests/vectors/context/compact/failure.json` 的 `source` 与本段上表；`.pge/eval-W6-F1.md` | 与 I5/A9「上下文不变」一致，但事件形状并非原版逐字等价。 |
| `archive/f2-cap` / `agent/compaction#cap` 体积上限与分片 | `ARCHIVED_MAX_ENTRIES=128`、`ARCHIVED_MAX_BYTES=262144`；从尾部保留最新，超出写 `archivedShard{totalEntries,keptEntries,totalBytes,keptBytes,strategy,truncated}` 到 agent 侧 WAL，session 归档页无分片行 | 原版 `archived` 数组无条数/字节上限，无 `archivedShard` 元数据 | W6-D5、`.pge/w6-decisions.md`；`.pge/eval-A6.md:52,192,267`（真实语料 p95 500 条≈4.85MB、max 162424B/条）；`.pge/eval-W6-F2.md`、`-F4.md`；`modules/agent/loop.ta:1023-1090` | ai6 自加 IPC/编码风险缓解，不是原版行为；128/256KiB 值由 p95 依据选定。向量只证明 capped 数组透传保真，不声称上限等价。 |
| `archive/f2-shape` 字段来源 | `entryId="archived-<n>"` 是 producer 稳定占位；`timestamp` 为注入的 RFC3339 字符串；`metadata.kind` 原样透传 | 原版 `entryId` 来自 session append、`Timestamp` 为毫秒整数（`omitempty` 对空 `toolCallId` 省略） | `.pge/eval-W6-F4.md` Q1/Q4；`.pge/eval-A6.md:48`；原版 `pkg/context/message.go:35-38,79-84` | 向量断言「落盘保真」而非「生成来源/字段形状逐字等价」；A6 已登记的普通消息 metadata 缺失/`timestamp=0` 差异继续有效。 |
| `context/compact/history-not-recalled` vs 归档召回 | 压缩后 LLM 请求体不含旧消息；旧消息写归档页，I7 要求 ai6 `ai history` CLI 可召回（命令面 W8 尚未交付） | 原版 `pkg/session/history.go:214-288` 只读 `messages.jsonl` 与 compaction 快照，不索引 `archived_*.jsonl` | 契约 `docs/design/context-management.md` I7、§7；W6-D8；`.pge/eval-A6.md`；`.pge/w6-audit.md` G6.11 | 两种「召回」语义不同：本轮仅证明归档页形状/分页，CLI 召回是 ai6 规格要求而非原版等价能力；不要写成笼统的 history 不可召回或已可召回。 |
| `deps/W6-REVIEWFIX2#archived-kept-assistant` | 原源码 + 规格推导 | 原版 `pkg/context/message.go:121-128` `NewAssistantMessage` 无顶层 id，assistant 调用 id 只在 tool_use block；ai6 `modules/agent/loop.ta#finish`/`#await_llm`/`#to_llm_message` 构造与往返点；`/tmp/w6-final-review2.json` P2 | 无（生产形状夹具 + archived 内容块逐 id 断言） | `tests/deps_test.ta#w6g_archived_kept_assistant_vector` | 断言夹具 assistant.id="" 与生产一致；60 轮生产形状历史真压缩后，retained assistant call ids 与 archived assistant tool_call ids 零交集，且 archived 仍含旧 assistant。修 `llm_message_key`：忽略 assistant 顶层 id、保留 toolResult 的 toolCallId；ai6 往返把 call id 塞进 assistant.id 是实现缺陷修复，不声称原版逐字等价。 |


#### pure-doc 规则来源补记（W6-F5 文档纠偏，不改实现）

| 规则 / 观测点 ID | 来源类型 | 来源 | 可观察向量 | 纠偏说明 |
| --- | --- | --- | --- | --- |
| `docs/modules/05-context.md#R5.9` 失败 no-op | 原源码 + 设计契约 + 规格推导 | 契约 I5/A9；`pkg/compact/compact.go:467-474`；W6-D2；`.pge/eval-W6-F1.md` | `tests/vectors/context/compact/failure.json`；`tests/agent_test.ta#run_compaction_failure_case` | 旧文「保留最近 N 条」与契约/断言冲突，F5 改为「内存 no-op：下一次请求仍是压缩前全文、turn 继续；无 End/entry/reset」，不改代码或断言。 |
| `docs/modules/05-context.md#estimate_tokens` floor | 原源码 + 设计契约 + 规格推导 | `pkg/context/token_estimation.go:10-20`；契约 `docs/design/context-management.md:79`；W6-D3；`modules/context/budget.ta:71-77` | `tests/context_test.ta#w6_split`（`token rounding floor`） | 模块文档 `:37` 的 `ceil` 与 `:62` 的 `floor` 自相矛盾；按契约与实现统一为 `floor(bytes/4)`。 |
| `docs/design.md#D10` canary 失败口径 | 设计契约 + 规格推导 | 契约 I4（`:21,110-113`）；W6-D1；`.pge/eval-W6-F1.md` | `tests/context_test.ta#w6_forced_flow`；`tests/vectors/context/decide/hard-force.json` | D10 旧句「不通过就不压缩、留待下次触发」过期；F5 改为「以 I4 为准：确认压缩一次，不重试 ask、不二次压缩」。 |
| `docs/modules/05-context.md#R5.4` canary 首行校验 | 原源码 + 设计契约 | 原版 `pkg/compact/canary.go:25-64`、`compact.go:930-949`；契约 I4 | `tests/context_test.ta#w6_canary`、`#w6_forced_flow` | 把「canary 失败视为确认压缩」写进规则行，避免只靠 D10 备注。 |
## W7-1 — S4 公共回复路径 + ACP 命令回复帧形（Phase G）

#### 新增向量

| 规则 / 向量 ID | 来源类型 | 来源 | 可观察向量 | 说明 |
| --- | --- | --- | --- | --- |
| `acp/slash-reply-path` | 设计契约 + 原源码 | 契约 S4（`docs/design/security-and-simplification.md`）与 I3/I8（`docs/design/env-and-slash.md`）；原版 `pkg/protocol/acp.go:545-575`（`dispatchACPCommand`：成功 chunk + `{stopReason:end_turn,_meta:{commandResult}}`、失败 `/<name> failed:` chunk + JSON-RPC error）；W7-D4 帧形裁定 | `tests/vectors/acp/slash-reply-path.json`；`tests/acp_test.ta#run_slash_reply_path`（fake Conn/Runtime 驱动真实 server actor） | 命令（secret 场景 `/env set SECRET_TOKEN abc123`）只回请求方 conn：chunk/result 帧带真实 sessionId；`start_turn` 零调用（故不进 WAL/replay/events）；`session/load` 回放恰 3 帧（fake 历史 + catalog + result）且不含命令文本/输出。**这是修复后的行为，不是与 ai6 旧实现等价**（旧实现 sessionId 为空串、无 `_meta.commandResult`）。 |
| `ctl/s4-command-reply-local` | 设计契约 | 契约 S4 / I8（Q10 收紧：不广播、不进可拉取缓存）；W7-D3（ctl 不删只修 S4） | `tests/ctl_commands_test.ta`（`entries ring empty after subscribe`、`/help does not enter entries ring (S4)`、`/help text not broadcast to other subscribers (S4)`、`handler failure error goes to requester conn only (S4)`） | ctl 命令执行后 `ServerState.entries` ring 长度不变（ServerAck 计数）、订阅者收不到命令回复帧、回复只写请求方连接。**修复既有 S4 违规，非等价改动**：旧实现把回复包成 TextDelta append 进 ring 并广播。 |

#### 帧形改动（R10.18 更新，同步 `docs/modules/10-acp.md`）

- ACP 命令成功帧补 `_meta.commandResult`（handler result 非 nil 时），失败可见文本改为原版 `/<name> failed: <err>`（此前 ai6 是裸 reason 或 `command failed: <name>`）——按原版 `pkg/protocol/acp_test.go:547-690`（测试8/9/10）与 O17（`/env failed:`）对齐；`acp/slash-command` 既有断言已同步更新。
- `slash_messages` 的 `session/update` 帧从空串 sessionId 改为真实会话 id（`modules/acp/server.ta` 传入 `state_session_id`）；原版 `sendUpdate` 走真实 sessionId（`acpSessionUpdateParams.SessionID`），ai6 空串是实现瑕疵修复。
- 有意偏离（沿用 env-and-slash §6 A1）：ai6 命令回复只写请求连接、不经 `session/update` 通知通道广播给 Hub 其他 peer；原版 `sendUpdate` 可能送达其他订阅者。这是 Q10 的收紧，不是等价实现。
- ctl 命令回复 JSON value 形状（`command_reply_value`：handler 返回 JSON object 则透传，否则 `{"queued":true}`）与 `command_failed` error 对象**保持不变**（W7-D3 只修 S4，不改 ctl 帧形）。

## W7-2 — env 注入地基：ExecCtx/ProcCall env 通道 + 覆盖/删除表（Phase G）

#### 新增向量

| 规则 / 向量 ID | 来源类型 | 来源 | 可观察向量 | 说明 |
| --- | --- | --- | --- | --- |
| `tools/env/override` | 设计契约 + 原源码 | 契约 O3（`docs/design/env-and-slash.md` §5）与 I5/I6（同文件 §1）、§4.5 合成表；原版 `pkg/tools/envinject.go:60-95`、`pkg/tools/bash.go:267-268`；W7-D2 裁定；W9-5-fix 修正 | `tests/vectors/tools/env/override.json`（fake Proc 记录 argv 与 `ProcCall.env`） | 覆盖表注入 `K=hello world` 后，bash argv 第三段为 `export K='hello world'; <原命令>`，`ProcCall.env` 覆盖表恰为 `K=hello world`、删除表为空；agent 进程环境未触碰（前缀机制下无任何 Setenv 等价调用，I5 由构造保证）。**机制偏离（W7-D2）：原版经 `cmd.Env = t.env.Environ()` 注入，ai6 经命令前缀由 `/bin/sh` 展开——机制不同；对非 secret 变量，子进程 `$NAME` 可见性等价。对 secret（SUDO_PASSWORD）不成立：W9-5 真进程复现密文经前缀进 `/bin/sh -c` argv（违 I10）；W9-5-fix 后 secret 不走前缀（只走 stdin），child 进程 env 不含该 override（原版 cmd.Env 含）——非等价断言，见 W9-5-fix 节。** |
| `tools/env/delete` | 设计契约 + 原源码 | 契约 O7 + §4.5（`docs/design/env-and-slash.md`）；原版 `pkg/tools/envinject.go:36-43,74-95`；W7-D2 裁定 | `tests/vectors/tools/env/delete.json` | 删除表含 `HOME` 时，前缀为 `unset HOME; <原命令>`（子进程里继承值被 unset，不可见、不是回退继承值）；`ProcCall.env` 删除表恰为 `HOME`、覆盖表为空。机制偏离同上（W7-D2）。 |
| `tools/env/quote` | 设计契约 + 裁定 | 契约 I6 / W7-D1（Go 侧不解析 `$NAME`）+ W7-D2（值经 `export NAME='…'` 单引号字面量传递，`'` 转义为 `'\''`）；原版锚点 `pkg/tools/bash.go:267-268`；W9-5-fix 修正适用范围 | `tests/vectors/tools/env/quote.json` | 值 `he said 'hi' twice`（含空格+单引号）经前缀 `export K='he said '\''hi'\'' twice'; ` 传递，转义逐字节断言；`$K` 由 `/bin/sh` 展开还原原值，ai6 侧不做任何值解析/替换。**argv 风险披露（W9-5-fix 修正适用范围）：值经命令前缀传递会短暂出现在 `ps` 可见的 argv 中；原版经 `cmd.Env` 无此暴露。单用户本地场景对**一般值**接受（契约 S6 已接受 `echo $NAME` 外泄）；**对密钥（SUDO_PASSWORD）不适用**——W9-5 真进程复现密文进 `/bin/sh -c` 命令行违 I10，W9-5-fix 后 secret 不经前缀（只走 stdin），见 W9-5-fix 节。** |
| `tools/env/multi` | 设计契约 + 原源码 | 契约 I13/S3 + §4.5（有效视图 = 继承环境 + overrides − deletions）；原版 `pkg/tools/envinject.go:27-43`（Set/Unset 互斥清理） | `tests/vectors/tools/env/multi.json` | 同一调用同时携带覆盖（`A`、`B`）与删除（`Z`）两表：前缀按名字排序且 export 在前、unset 在后（`export A='1'; export B='two words'; unset Z; `）；`ProcCall.env` 两表内容逐项断言。 |
| `tools/env/mutex`（内联直测） | 设计契约 + 原源码 | 契约 §4.1/S2 互斥语义；原版 `envinject.go:27-43`（`Set` 清 deletion、`Unset` 清 override） | `tests/tools_test.ta#run_env_checks`（`env/mutex set-then-unset *`、`env/mutex unset-then-set *`） | `set A` 后 `unset A`：只剩 deletion（前缀仅 `unset A; `、覆盖表为空）；`unset A` 后 `set A=2`：只剩 override（前缀仅 `export A='2'; `、删除表为空）；两状态不并存、不残留。 |
| `tools/env/interleave`（内联直测） | 设计契约 | 契约 I13（覆盖/删除表并发保护，slash 写与 bash 读不出现半更新视图）；W7-D5（进程级作用域） | `tests/tools_test.ta#run_env_checks`（`env/box interleave snapshots complete`、`env/box final prefix`） | 表挂在 `modules/tools/env.ta` 的单 owner actor（box）里：写方 actor 交错 `set W`/`unset U` 30 次，主 actor 连续取 30 张快照，每张快照托管名字唯一（同名不出现两状态）= 无半更新视图的直接证据；写完后终态确定（`export W='v1'; unset U; `）。actor mailbox 串行化即锁语义，不额外引锁。 |
| `tools/env/valid-name`（内联直测） | 设计契约 + 原源码 | 契约 I11/S3（shell 标识符 `[A-Za-z_][A-Za-z0-9_]*`，非法名只报错不改状态）；原版 `pkg/app/rpc_env_handlers.go:77-88` | `tests/tools_test.ta#run_env_checks`（`env/valid_name *`） | `K`/`_x1` 合法；`9x`/`A-B`/`A B`/空串非法。校验在本模块纯函数层，供 W7-3 的 `/env` 命令面复用（本 task 不实现命令面）。 |

#### 机制偏离登记（W7-D2，非等价断言）

- **通道**：原版 `pkg/tools/bash.go:267-268` 用 `cmd.Env = t.env.Environ()`（execve 自定义 env）；TinyActor 的 `lib/process.c` 用 `execv` 继承父环境、无 env 原语（`lib/process.ta` 无 env 参数），ai6 无法用同一机制。ai6 在 `modules/tools/exec.ta` 构造 bash 命令时把有效视图拼成前缀：覆盖 → `export NAME='…';`（单引号字面量，`'` → `'\''`）、删除 → `unset NAME;`，由 `/bin/sh` 在子进程内执行前缀再跑原命令。
- **等价性口径**：bash 子进程的 `$NAME` 展开、sudo 视图（W7-4 将消费同一快照）与原版看到的同一有效视图一致（继承环境 + overrides − deletions）；agent 进程环境两条机制下都永不改变。**机制不同；对非 secret 变量，子进程 `$NAME` 可见性等价。对 secret（SUDO_PASSWORD）不成立**：命令前缀会把密文带进 `/bin/sh -c` argv（W9-5 真进程复现，违 I10），W9-5-fix 起 prefix 过滤 secret 名（见 W9-5-fix 节），secret 只走 stdin——此信道与原版 `cmd.Env`（child env 含 override）**非等价**；向量来源为契约 O3/O7/O12/O18（O12/O18 的 sudo 与日志向量归 W7-3/W7-4 落地）。
- **已披露风险**：注入值经命令前缀传递，在子进程启动瞬间出现在 `ps` 可见的 argv 中；原版经 `cmd.Env` 无此暴露。**W9-5-fix 修正适用范围**：单用户本地场景对一般值仍接受（契约 S6 已接受 `echo $NAME` 外泄），由短时效凭证缓解；**对密钥（SUDO_PASSWORD）不再适用**——W9-5 真进程复现密文进 `/bin/sh -c` 命令行违 I10，W9-5-fix 后 secret 不经前缀（只走 stdin）。本登记如实披露而非否认。
- **作用域与生命周期**（W7-D5 / I9）：覆盖/删除表只存活于进程内存（`modules/tools/env.ta` box actor，deps 在 `build_common` 挂载），跨 turn 有效、进程退出即失；无 turn/请求级作用域；不落盘、不写 session、不新增协议字段（S13）。
- **范围**：注入只覆盖 bash 工具路径（I6「未来 bash 子进程」）；`modules/tools/fs.ta` 的 find/grep 子进程构造空表、无前缀（scope 收敛，非等价偏离如实声明）。

## W7-3 — `/env` 斜杠命令面：目录 + set/get/list/unset + secret 边界（Phase G）

#### 新增向量

| 规则 / 向量 ID | 来源类型 | 来源 | 可观察向量 | 说明 |
| --- | --- | --- | --- | --- |
| `commands/env` | 原源码 + 设计契约 + 有意偏离 | 原版 `pkg/app/rpc_env_handlers.go`（解析规则与 usage/invalid 文案逐字锚点：首个空格切 action、set 空值/非法名只报错不改表）；契约 `docs/design/env-and-slash.md` §4（O7/O12）与 I4/I7/I9/I11；有效视图合成 `pkg/app/envinject.go` Environ（base + overrides − deletions）；W7-2 box（`modules/tools/env.ta`） | `tests/vectors/commands/env.json`；`tests/commands_test.ta#run_env_vector`、`#env_log_unit`、`#env_view_unit` | set→chunk `set NAME`（值不出现，absent 断言）；get 命中/未命中、unset 后 get 为空（删除优先于 base）；list 完整有效视图按名排序（absent HOME/base 值）；list 忽略多余参数；非法名/缺值/未知 action 逐字 usage 文案；`env_log_line` 只含名字不含值（AC2，原版 slog 同口径）。目录条目 21→22（`commands/env`），`discovery-readonly`/`model-align` 的 catalog_names 同步；旧行中「21 条」为登记时点口径。 |
| `acp/env-command-path` | 设计契约 + 有意偏离 | 契约 I3/I7/I8（`docs/design/env-and-slash.md`）+ S4；原版 `pkg/protocol/acp.go` dispatchACPCommand 帧形（W7-D4，W7-1 已落地 `slash_messages`）；真实 `commands.run` + W7-2 box 串起命令面→表状态全链路 | `tests/vectors/acp/env-command.json`；`tests/acp_test.ta#run_env_command_path` | `/env set SECRET_TOKEN abc123` 经真实命令面写入 box：请求方 chunk 恰为 `set SECRET_TOKEN`（值不在任何帧）；result `_meta.commandResult` = `{"action":"set","name":"SECRET_TOKEN"}`；`/env get` 回读值只在请求方帧；零 `start_turn`（命令不产生 agent turn）；`session/load` 回放不含 `SECRET_TOKEN`/`abc123`。 |

#### 有意偏离（非等价，如实登记）

- **get 未命中回空串且无 chunk、无 error**：原版返回文本 `"NAME is not set"`（`rpc_env_handlers.go`）。按契约 env-and-slash §4.1 收敛为「未命中=空值」，避免把非错误当错误推给 UI；已由 `commands/env` 向量 `MISSING_VAR` 步固定。另：继承底表中 value 为空串的变量（如 `FOO=`）get 同样回空串，与未命中不可区分——原版有 `NAME is set to an empty value` 第三态，ai6 两态口径。
- **list 为完整有效视图**（base + overrides − deletions、按名排序、被 unset 名字不出现）：原版 `ManagedEntries` 输出含 `NAME=<unset>` 的管理条目视图。契约 §4.5 选定有效视图口径；`env_view`/`env_lookup` 为纯函数（`modules/commands.ta`），deps 与测试共用同一合成（测试 fake 与 `src/deps.ta env_effect` 同构）。
- **启动底表经 `/usr/bin/env` 子进程抓取**：TinyActor `os` 库只有 `getenv`，无 environ 枚举原语；`src/deps.ta build_common` 启动时 `raw_run(["/usr/bin/env"])` 一次解析 `NAME=value` 行（子进程继承本进程环境，execv 语义），失败降级为空底表。机制偏离原版 `os.Environ()`；子进程只在启动发生一次，无运行时暴露面。
- **命令日志经 deps `warn_sink` 记 `env set/unset NAME`（只名字不值）**：原版走 slog；ai6 无 slog 等价物，沿用 W7-2 已有 warn 通道。可观察等价（日志文本形态一致），通道不同。
- **重启即失（I9）在命令面不新增保证**：表状态本身就是 W7-2 的进程内存 box（无 fs 路径），`/env` 只是读写入口，重启语义由构造成立，未为此写持久化断言。

## W7-4 — sudo rewrite + shell token 解析（G7.3 + G7.7，Phase G）

#### 新增向量 / 直测

| 规则 / 向量 ID | 来源类型 | 来源 | 可观察向量 | 说明 |
| --- | --- | --- | --- | --- |
| `tools/sudo/password` | 原源码逐字 + 设计契约 | 原版 `pkg/tools/sudo.go:55-82`（transformSudoCommand 决策树：有密码 → `sudo -S -p ''`、passwordLines = password+"\n" × count）+ bash.go:213-219,281-288,335-345（transform 在 guard 后/exec 前；密码经 os.Pipe 写 stdin）+ 契约 I10（密码不进 argv/命令行）；W9-5-fix 修正 | `tests/vectors/tools/sudo/password.json` | argv 恰为 `sudo -S -p '' apt-get update`（无明文密码，且无 env 前缀——W9-5-fix 后 SUDO_PASSWORD 覆盖值不经 export 前缀进 `/bin/sh -c` 命令行）；`ProcCall.stdin` 恰 `pw\n`；输出为空（无密码字样）；`ProcCall.env` 快照仍含 `SUDO_PASSWORD=pw`（仅观察视图：raw_run 不消费，child 进程实际 env 不含该 override——原版 `cmd.Env` 含，非等价处，见 W9-5-fix 节） |
| `tools/sudo/nopassword` | 原源码逐字 + 设计契约 | 原版 `sudo.go:68-82`（无密码 → `sudo -n` 快速失败、不用 `sudo -k`、不清 timestamp cache）+ 契约 I10（不挂非交互 stdin） | `tests/vectors/tools/sudo/nopassword.json` | argv 恰为 `sudo -n apt-get update`；`ProcCall.stdin` 恰空串（deps raw_run 对空 stdin 不写，等价「不写」） |
| `tools/sudo/boundaries` | 原源码逐字（G7.3 边界向量） | 原版 `sudo.go:85-218`：readShellToken（单/双引号、`$()` 嵌套深度、裸词停字符集）与 rewriteSudoInvocations（commandStart / afterPipe / `&&`、`||`、`;;` 组合算符 / `#` 注令吞到串尾 / `(` 后重置） | `tests/vectors/tools/sudo/boundaries.json` | 一条复合命令同时覆盖：词中 `sudo`（echo sudo / xsudo）不动、引号内不动、`|` 后 afterPipe 不动（原版逐字规则：单个 `|` 后的 sudo **不** rewrite）、`(` 与换行后 rewrite、`$()` 内不动、注释吞到串尾；两处 rewrite → `proc_stdin = ["pw\npw\n"]`（AC4） |
| `tools/sudo/failure-hint` | 原源码逐字 | 原版 `sudo.go:224-250`（四个 sudoFailureMarkers + SudoHint 静态文案，`strings.ToLower` 后 contains）+ bash.go:523-528 | `tests/vectors/tools/sudo/failure-hint.json` | stderr 含失败标记 → 输出追加 `💡 Tip: … /env set SUDO_PASSWORD …`（文案逐字一致）；无标记输出不受影响（tools_test `sudo/hint empty on clean output`） |
| `tools_test#run_sudo_checks`（23 条直测） | 原源码逐字 | 同上 sudo.go 语义 + envinject.go Lookup 顺序（set → deleted → os.LookupEnv） | 空命令/无 sudo 不动、`'sudo` 未闭合引号、afterPipe、注释、`$()`、`(`后、换行后、hint 大小写、lookup 三级顺序（删除隐藏 > 覆盖 > 底表） | 纯函数层直测：token 解析/rewrite 不读写文件/网络/时钟/进程环境 |
| `tools_test#run_sudo_runtime_checks`（4 条直测） | 设计契约 + 机制偏离登记 | W7-2 box 快照（I13/I9）+ W7-D2 通道；AC5 运行时生效；W9-5-fix 修正 | 三次连续 bash 调用：box 空 → 回退 envBase `basepw`（`sudo -S`、stdin `basepw\n`）；`/env unset` 等价 box_unset 后 → `sudo -n`、stdin 空；box_set 后 → `sudo -S`、stdin `npw\n`；argv（含第三调用，W9-5-fix 后不再有 `export NAME='…'; ` 前缀；W9-6-fix 起 n3 检查整段 argv，不再剥离前缀）与 ToolResult 输出均不含密码字样（secret 边界；密码值只允许经 ProcCall.stdin 出现） | 每次 bash 调用恰好取一次快照；box actor 串行化保证 unset/set 先于下一次快照 |

#### 有意偏离 / 机制差异（如实登记，不称等价）

- **SudoHint 追加位置**：原版把 hint 拼进 `outputText` 之后、`Command exited with error` 行**之前**（bash.go:523-528 + 结果组装）；ai6 的 `bash_output` 已把 stdout/stderr/exit 行重组（stderr 且经 `stderr_summary` 截断，W7-4 前既有口径），故 hint 统一**追加在末尾**。提示文案与检测对象（stdout+stderr 合并文本）一致；输出行序可观察不同。
- **SUDO_PASSWORD 经 `ExecCtx.envBase` 回退**：原版 `envinject.Lookup` 回退 `os.LookupEnv`（agent 进程继承环境）；ai6 无进程 environ 枚举，底表由 deps 启动时经 `/usr/bin/env` 子进程抓一次（W7-2 已登记的机制偏离），新经 `ExecCtx.envBase` 注入 tools 供 sudo 回退读取——有效视图口径（继承环境 + overrides − deletions）与 W7-2 ORIGIN 登记一致，读取顺序逐字等价，机制不同。
- **密码写入通道**：原版 `os.Pipe` + goroutine 写 stdin；ai6 经 `ProcCall.stdin` 字段由 deps `raw_run`/`raw_run_timed` 既有 stdin 通道写入（先写后关、再读输出）。副作用层级不同（exec/deps vs 纯函数），可观察行为（child stdin 收到 `pw\n` × count；密码不进 argv/命令行/历史/trace/replay）等价。**W9-5 勘误 + W9-5-fix**：「密码不进命令行」在 W7-4 登记时点对 env 前缀信道并不成立（密文随前缀进 `/bin/sh -c` argv，W9-5 真进程复现）；W9-5-fix 起 prefix 过滤 secret 名后本条等价断言才实际成立。

## W8-1 — `/resume` 四步水合（G8.1，Phase H）

#### 新增向量（全部为 `tests/deps_test.ta` 内联向量，无新 vector JSON）

| 规则 / 向量 ID | 来源类型 | 来源 | 可观察向量 | 说明 |
| --- | --- | --- | --- | --- |
| `deps_test#w81_resume_happy_vector` | 设计契约 + 原源码锚点 | 契约 `docs/design/session-and-resume.md` §5 S5 ①②③④⑤、§8 O5、§9 S12；`.pge/w8-audit.md` §1 G8.1；原版 `pkg/app/rpc_helpers.go:99-140`（idle 才水合，`createBaseContext` 先恢复 cwd 再建 system/prefix）；W4-6 `switch_session_id` 唯一切换入口 | sid_box/store/server 同切；`cwd_set` 收到 `meta.currentWorkdir`；replay 读新 session；agent 收到一条 `AgentResumeHydrated(hs, lastSeq+1)` 而非 `AgentSessionSwitch`；灌入历史是新 session 的 `NEXT-W81-SENTINEL`，不含旧 session 的 `OLD-W81-SENTINEL` | S5① + ③ + ④ + ⑤ 的装配缝；fake 工具/LLM/fake fs 均可注入，真实 `meta.json` 用 `/tmp/ai6-w81-*` 隔离 |
| `deps_test#w81_resume_busy_vector` | 施工裁定 + 设计契约（非原版命令逐字） | `.pge/w8-decisions.md` D3（busy 拒绝、不排队不覆盖）；契约 §5「忙时拒绝」与原版 `session/load` 的 `-32600`（O11）；对齐 `/compact` busy 守卫风格 | 返回 `agent is busy; /resume rejected`；sid/cwd box、agent、server 全部未变；旧 turn 继续写入旧 WAL，新 session WAL 无该条 | 原版没有 `/resume` 斜杠命令，本条是按 D3 设计推导的**非逐字等价向量**，不冒称原版文案 |
| `deps_test#w81_resume_cwd_fallback_vector` | 设计契约 + 有意偏离 | 契约 §5 步骤 1「`currentWorkdir` → `workspace` → `header.cwd`」；原版 `pkg/session/manager.go` `GetMeta` 与 `SessionMeta.CurrentWorkdir` | `currentWorkdir` 存在时取它；缺失时取 `workspace`；两者都无时保持当前 cwd（不写回空串） | 第三级 `header.cwd` 有意未实现，见下方偏离登记 |
| `deps_test#w81_resume_tool_cwd_vector` | 原源码 + 设计契约 | 原版 `rpc_helpers.go:105-111` `app.ws.SetCWD(meta.CurrentWorkdir)`；契约 §8 O4「fake 工具记录 cwd」；A2 `modules/tools/fs.ta change_workspace` → `metaCtx.currentWorkdir` | fake 工具通过 recompute 后的 `ExecCtx` 记录到 `/tmp/ai6-w81-toolcwd`，而不是启动目录 `/w`；compactor shape 的 sessionID/dir/prefix 分别为 `w81-next`、`/root/session/w81-next`、`w81-next|/tmp/ai6-w81-toolcwd`；允许根包含恢复后的 cwd | ai6 的 `ExecCtx.cwd` 是值而非可变 workspace，故在 `recompute_deps` 同步 cwd；env/FS/skills 字段原样保留（D8） |
| `deps_test#w81_wrapper_hydrate_full_chain_vector` | 原源码 + 设计契约 + W4 机械件 | 原版 `rpc_helpers.go:113-137`（prefix 重建 + `ctx.RecentMessages = app.sess.GetMessages()`）；契约 §8 O5；W4-5 `hydrate_full` / `decode_history`；`.pge/w8-decisions.md` D4（水合后才放行队列） | active 换成水合 actor；seq=`lastSeq+1`；第一条 LLM 请求同时含旧历史与新 prompt；recompute 跑过且 prefix 记录 `w81-next|/w`；`recompute|resume` 先于 `release|`，证明 prompt 在水合后放行 | wrapper 测试用生产同形 `IdlePromptRelease` 回调（`build_common` 同消息），不是只记日志的 f3b 夹具 |
| `deps_test#w81_wrapper_compacted_vector` | 原语料 + 设计契约 | `tests/vectors/hydrate/history-summary.json`（W4-1 canonical replay 形状）；契约 §5 compaction entry 回放 / §6 快照语义；原版 `pkg/compact/compact.go` summary 重建 | 曾压缩 session 的首请求含 `W81-SUMMARY-INNER`、保留近期 `RECENT-W81`、不含归档早期 sentinel | 复用 G4.4 的「压缩后首请求」向量口径，锚点来源为 W4-1 语料 |

#### 有意偏离 / 非等价登记

- **CWD 回退第三级不读 `header.cwd`**：契约 §5 列出 `currentWorkdir → workspace → header.cwd`，本实现只读 `meta.json` 两个字段，取不到就保留当前 cwd。理由是读 header 要对 `messages.jsonl` 额外预读，与 S12「常见 resume IO 与文件大小基本无关」冲突；**不等价**，当 meta 两个字段都缺失且 header 有 cwd 时行为不同。
- **busy 拒绝文案与错误码**：原版 `session/load` 用 JSON-RPC `-32600`；ai6 `/resume` 斜杠命令返回 `result.Err("agent is busy; /resume rejected")`，没有 `-32600` 协议帧。语义（不打断在途 turn）一致，**协议/文案不等价**。
- **`ExecCtx.allowedRoots` 做加法而非替换**：原版 `ws.SetCWD` 只改 cwd，无 allowedRoots 概念；ai6 recompute 把恢复的 cwd 加入已有允许根并保留启动根，避免恢复后相对路径被安全边界拒绝。可观察差异：原版可访问任意合法新 cwd，ai6 仍受既有根 + 新 cwd 的白名单约束（非等价，按安全边界取舍）。
- **解码失败不回切 sid**：`hydrate.decode_history` 失败时只退化成 `AgentSessionSwitch`（新 sid 重算 deps），不回滚 `sid_box`/store/server，并在回复附 `; hydrate decode failed: <kind>`。来源是 D4「先切再水合」的顺序；原版无对应斜杠命令路径，属设计推导的非等价分支。
- **测试夹具注入了 wrapper 事件 sink**：生产 `build_common` 在 wrapper 启动后发 `SetEventHolder`；W8-1 向量显式发同一消息并公开该类型，仅为让 actor 能发 TurnStart。不改变生产路径。


## W8-2 — `/resume` 列表来源与 `run → session` 映射（G8.2/G8.3）

| 向量 ID | 来源类型 | 来源（文件:行号 / 符号） | 归一化 | 向量文件 / 用例 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `session/resume-list-g82` | 用户验收场景 + 原源码 | 用户验收「resume 列表可读性重排：序号/name/分钟级时间/messages、去 workspace 列」（2026-12-14）；原版 `pkg/session/manager.go` `ListSessions`（扫 `<base>/sessions/--<root>--/`、meta.json 缺失反推 header、按 `updatedAt` 升序）+ `pkg/app/render.go:391-429`（index/usage 布局）+ `pkg/session/helpers.go:53` `ResolveSessionName`（name 缺省回退 id）；`docs/design/session-and-resume.md` §2/§7、G8.2；H2「列表可列全部，选择须显式 sid」 | `sort:rows-by-id` | `tests/vectors/session/resume-list-g82.json`；`tests/session_test.ta#run_resume_list` | 断言每条 row 的 id/name/role/updatedAt/messages 与整段格式化输出（含 index 与 Usage 行）；无 meta 的会话只读 4096 字节 header 窗口（S12），messages 置 -1 渲染 `-`（不数 WAL 行数）。同时间戳用 id 打破平局只为向量确定性。 |
| `deps_test#w82_resume_index_select_vector` | 用户验收场景 + 原源码 | 用户验收「序号选择」；原版 `rpc_session_handlers.go:147-176`（Atoi→index→越界报错；id 匹配 + `s.Name == arg` 二次匹配）；偏离：ai6 目录名匹配优先、越界数字回退按 id（登记本文件「选择语义」条） | 无 | `tests/deps_test.ta#w82_resume_index_select_vector` | index 0/1 按 snapshot 序选中对应 sid 且水合其 meta.currentWorkdir；纯数字目录名 `187` 按 id 直选（非 index 误判）；`meta.name`（zed）二次匹配命中；越界 index 与未知 name 均 `session not found`。 |
| `deps/resume-refresh-w82` | 设计契约 + 原版锚点 | `docs/design/history-cli.md` H3「run→session 调用时解析、`/resume` 刷新」；原版 `subcommand/run/tui/meta.go` `json:"session,omitempty"` 与 `SetRunSession` 就地覆盖；`.pge/w8-decisions.md` D8 | `trim:trailing` | `tests/vectors/deps/resume-refresh-w82.json`；`tests/deps_test.ta#w82_refresh_vector` | 刷新只改 `session`，保留其余字段；无 `run_id` 的调用不改文件。生产接线在 `command_deps` 尾部注入闭包，不动 commands/tools env 区。 |
| `deps_test#w81_resume_happy_vector`（W8-2 加断言） | 设计契约 | H3「切换成功后刷新」；`.pge/w8-decisions.md` D4「先切再水合」 | 无 | `tests/deps_test.ta#w81_resume_happy_vector` | 成功分支的 `session_set` 闭包收到新 sid `w81-next`。原版无对应斜杠命令，属设计推导。 |
| `deps_test#w81_resume_busy_vector`（W8-2 加断言） | 设计裁定 | `.pge/w8-decisions.md` D3「busy 拒绝、不排队不覆盖」；H3「失败不改元数据」 | 无 | `tests/deps_test.ta#w81_resume_busy_vector` | busy 分支 `session_set` 闭包零调用；sid/cwd/agent/server/WAL 全部不动，已有断言不削弱。 |
| `deps_test#w82_unknown_sid_unchanged_vector` | 设计裁定 + 原版锚点 | H3「失败不改元数据」；D3「显式 sid 必须命中」；原版 `/resume` 未命中返回错误不改 run.json | 无 | `tests/deps_test.ta#w82_unknown_sid_unchanged_vector` | 未知 sid 返回 `session not found`，sid_box/cwd/刷新闭包与真实 run.json 全部不变。 |

### 同步既有 `ai ls` 输出契约（增列，非放宽断言）

| 向量 ID | 改前期望 | 改后期望 | 来源 / 理由 |
| --- | --- | --- | --- |
| `ctl/ls-scan-six-w31` | 六个两列行 `<id> <status>` | 六行末列分别为 `session-run-01` … `session-run-06` | G8.3 要求 `ai ls` 显示 session；fixture 原已带 `session` 字段，断言改为逐行精确字符串，状态和 mark 断言未动。 |
| `ctl/ls-pid-failed-w31` | `run-dead failed` | `run-dead failed -` | fixture 无 `session` 字段，末列显式显示 `-`；PID 死→`failed` 与 `finished_at` 断言未动。 |
| `ctl/ls-pid-reuse-w31` | `run-reuse failed` | `run-reuse failed -` | 同上；PID 复用检测断言未动。 |
| `ctl/kill-cancel-converged`、`ctl/kill-layers` | `run-A killed` | `run-A killed session-run-A-t0` | fixture 带 session；kill 分层/cancel 断言未动。 |
| `ctl/kill-force` | `run-A killed` | `run-A killed -` | fixture 无 session；kill 层与 signal 断言未动。 |
| `ctl/kill-stale` | `run-A failed`、`run-B running` | `run-A failed -`、`run-B running -` | 终态词仍为 `failed`/`running`；仅末列增列，stderr 与 registry 断言未动。 |
| `ctl/registry-lost-entry-reachable` | `run-r2-lost running` | `run-r2-lost running -` | 可见性与 kill 断言未动。 |

### 有意偏离 / 非等价登记

- **`ai ls` 新增 session 末列**（已被 `ctl/ls-output-parity` 取代）：原版 `/Users/genius/project/ai/subcommand/ls/ls.go:122-178` 只输出 `<id> <status>`（含传输标记），无 session 列。ai6 曾为 G8.3/H3 在 `listctl.run` 输出末列加 session（无值显示 `-`）。2026-12-10 F-GS7-1 复核实测原版 `ai ls` 表格/JSON 后，该增列在 `ai ls` 输出面移除、改回原版形态（表头 ID/STATUS/NAME/AGE + `--all`/`--json`）；session 仍由 `/session` 与 run.json 承载。本条保留作历史记录，现行为以 `ctl/ls-output-parity` 向量为权威。
- **`/resume` 无参列表格式与原版 UI 不同（2026-12-14 按用户验收重排）**：原版会话列表由 TUI 自行渲染（`Available Sessions` 表格：`<index>: <name> (id: <id>)` + `updated`/`messages` 两行，尾部 `Usage: /resume <index|id|path>`，`pkg/app/render.go:391-429`）；ai6 无 TUI，由服务端输出同构可读文本：`<index>: <name>` + `id/updated/messages/role` 行 + 同形 Usage 提示。对齐项：index 即显示序即选择序（updatedAt 升序）、name 缺省回退 id（`ResolveSessionName`）、messageCount 来自 meta.json（缺失显示 `-`）。偏离项：①时间截到分钟（原版 `TruncateString(updatedAt, 16)` 同为前 16 字符，ai6 相同口径，非偏离）；②ai6 不显示原版的括号内 short id——id 已单列一行；③`role` 列为 ai6 增列（原版列表无）。字段语义取自原版 `ListSessions`，**文案与列布局非逐字等价**。messageCount 为 O(1)：只读 meta.json 字段，不数 WAL 行数（S12）；无 meta 的会话走 header 降级窗口，messages 显示 `-`。
- **`/resume <index>` 选择语义与原版同构、越界数字 id 行为相反**：原版 `handleResume` 先 `strconv.Atoi`，成功即按 index（`rpc_session_handlers.go:147-152`）——会话 id 恰为纯数字时被误判为 index 且越界直接报错，数字 id 永远无法直选；ai6 按目录名精确匹配 → `meta.name` 二次匹配（同原版 `s.Name == arg`，`rpc_session_handlers.go:158-163`）→ 快照序上范围校验的 index 选择三层解析，越界/未命中统一报 `session not found`。效果：序号与 name 用法与原版一致，数字 id（如 `187`）可直选。属**有意偏离**（修复原版缺陷）。index 寻址必须用 `catalog.snapshot` 的排序结果，不能用 `fs list_dir` 序（readdir 顺序不保证）。
- **列表快照同时间按 id 排序**：原版 `ListSessions` 只保证 `updatedAt` 升序；ai6 追加 id 打破平局以获得确定性向量。平局顺序属**有意偏离**，不影响不同时间的排序。
- **`/resume` 成功后刷新 run.json `session`**：原版没有 ai6 的斜杠命令路径，此行为按 H3 与 D3/D4 设计推导；失败（busy / sid 不存在 / 非 serve run）不改元数据，属**非等价设计扩展**，不冒称原版行为。
## W8-3a — history windows 枚举 / entry 寻址 / 发布门（G8.5 读侧前半 + H5）

#### 新增向量 / 直测

| 规则 / 向量 ID | 来源类型 | 来源 | 可观察向量 | 说明 |
| --- | --- | --- | --- | --- |
| `history/windows-linear` | 原源码 + 设计契约 + 裁定 | 原版 `pkg/session/history.go:220-266`（`historyWindowsLocked`：首 window id=`header.ID`，其后按 compaction entry 顺序）与 `:295-320`（window id 不是 message entry）；`docs/design/history-cli.md` H5/§3、`docs/design/session-and-resume.md` §3.1-3.3；`.pge/w8-audit.md` §5 风险6、`.pge/w8-decisions.md` D6 附 | `tests/vectors/history/windows-linear.json`；`tests/history_test.ta#run_windows` | 精确断言 id 序列 `[header, c-1, c-2]`、createdAt/tokensBefore/generation、每个 window 的 `kind_name=window`；末行半截 entry 按 S8 crash-prefix 跳过；调用后 WAL 内容不变、fake Fs 写入/锁记账为 0（H1 只读）。 |
| `history/entry-address` | 原源码 + 设计契约 | 原版 `pkg/app/rpc_session_handlers.go:253-291` `resolveMessageIndex`（`GetMessages` 的 index + `msg.EntryID` 直接解析，越界返回 false）；`docs/design/session-and-resume.md` S9 | `tests/vectors/history/entry-address.json`；`tests/history_test.ta#run_entry_address` | index→entryId 逐项精确；越界 `entry-index-out-of-range`、缺字段 `entry-id-missing` 分开报错；`entry_lookup` 由注入的 entryId 定位消息。 |
| `history/id-kind-misuse` | 原源码 + 设计契约 | 原版 `pkg/session/history.go:295-320` `historyIDErrorLocked` / `isHistoryWindowIDLocked`（header/compaction id 都是 window id，误交 entry 寻址要指出正确 action，不是裸 not found）；`docs/design/history-cli.md` H5、§5 | `tests/vectors/history/id-kind-misuse.json`；`tests/history_test.ta#run_id_kind` | `id_kind` 区分 window/entry/unknown；window id 误交 `entry_lookup` 返回结构化 `kind=window-id-as-entry`、`hint=list --window`、`target_kind=window`；未知 id 为 `entry-not-found`。H5 用户文案留 W8-4。 |
| `history/publication-gate` | 设计推导（非原版逐字） | `docs/design/GAPS.md` G8.5「无归档则命令不发布」；`.pge/w8-audit.md` §1 G8.5；`docs/design/session-and-resume.md` §6 `archived_%05d.jsonl`；原版 `pkg/compact/compact.go:592-635` 只写 archived_* 分页 | `tests/vectors/history/publication-gate.json`；`tests/history_test.ta#run_gate` | 无 compactions 目录/只有快照/名字近似（`archived_notes.jsonl`、`archived_1.jsonl`）均判不发布；有 `archived_00001.jsonl` 判可发布；纯函数与注入 fs 两条入口结果一致。 |
| `history/recovery-snapshots` | 原源码 + 设计契约 | 原版 `pkg/session/history.go:354-370`（`searchItemsLocked`：当前分支消息 + 每个 compaction 快照）、`entries.go:264-282`（`loadSnapshotMessages` 一行坏即整份 err）、`history.go:191-194`（`prepareHistory` → `EnsureFullyLoaded` 先于查询）、`pkg/compact/compact.go:592-635`（`archived_%05d.jsonl` 分页写入序）；契约 `docs/design/history-cli.md` H7/§3、`docs/design/session-and-resume.md` §6/S7、`.pge/w8-decisions.md` D6 附 | `tests/vectors/history/recovery-snapshots.json`；`tests/history_test.ta#run_recovery` | W6 形状归档夹具：压缩后消息从 `compaction_<entryID>.jsonl` 精确补回（`user|snap-1a` 等）、压缩前旧消息从 `archived_00001/2.jsonl` 精确补回；快照按 WAL compaction 序、归档页按页号升序；`notes.txt` 不进结果；ensure seam 每次查询触发一次（计数=2）；整份 WAL 一次 read（每次查询恰好一次 `read:<wal>` 全量读、无 range/size 尾读；不验字节数——fake 的 fs_bytes 跨多次调用累计，逐次字节期望对正确实现恒红）；两次调用序列化结果一致（一致视图）；零写入/锁调用、WAL 内容不变；WAL 缺失 `wal-missing` 整查询错误。 |
| `history/recovery-corrupt` | 原源码 + 设计契约 | 原版 `pkg/session/history.go:417-425`（`snapshotItemsLocked`：缺失/损坏 snapshot 只 `slog.Warn` + 跳过该份，其余结果照常；`SnapshotRef` 为空的 legacy compaction 不 warn）、`entries.go:264-282`（一行坏即整份 err）；契约 `docs/design/history-cli.md` H8/O13/O20 | `tests/vectors/history/recovery-corrupt.json`；`tests/history_test.ta#run_recovery` | 快照一行损坏 → 整份 `snapshot-corrupt` warn+跳过（不返回半份内容）；快照文件缺失 → `snapshot-missing`；无 `snapshotRef` 的 legacy compaction 静默跳过（无 warn，对齐原版）；归档页损坏 → `archive-corrupt` warn+跳过；查询不失败（Ok 返回），其余命中（`user|archived-good`）照常；warn 走返回值列表可观察。 |
| `history/bounded-limit` | 原源码 | 原版 `pkg/session/history.go:14-26`（`HistoryDefaultLimit=20`/`HistoryMaxLimit=100`）与 `:498-506`（`boundedLimit`） | `tests/vectors/history/bounded-limit.json`；`tests/history_test.ta#run_bounded` | `<=0 → 20`、`>100 → 100`、界内原样；截断/摘录归 W8-4 输出层，本层只数值有界化。 |

#### 有意偏离（非等价，如实登记）

- **线性代际取代原版 entry 树**：原版 `pathToLeaf` / `leafID` / `branch_summary` 决定可见代际；本模块只按 WAL 中 compaction entry 的出现顺序枚举（首 id=header.id）。按 `session-and-resume.md` §9 A1、`history-cli.md` §7 A2 与 D6 附裁定，**不等价于原版树语义**，不提供 fork/rewind 窗口。
- **数据层按旧→新顺序返回 window**：原版 `ListWindows` 默认新→旧（`reverseWindows`）；本层按 WAL 顺序返回，反转留给 W8-4 CLI 输出层。向量按旧→新断言，不能当成原版默认顺序等价。
- **H5 只给结构化信息、不产出用户文案**：原版错误信息是一整句含 `list --window <id> --oldest-first`；本层返回 `kind/hint/id/target_kind` 字段，文案与 `--id`/`--session` 复用提示由 W8-4 拼装。此层不等价于原版 stderr 文本。
- **本 task 只实现读侧前半**：归档页/快照内容读取、warn-跳过、`ensure_fully_loaded` 接线与有界化留 W8-3b；因此当前 `history` 数据面**尚不能**宣称 H7/H8 等价，G8.5 也只闭合「发布门判定纯函数」，不是完整读侧。（W8-3b 已闭合后半：见下方 W8-3b 节。）
- **发布门判定是 ai6 新增规则**：原版无「无归档不发布」符号（审计 §1 G8.5 明确缺失）；`gate_names` 只认 `archived_<5位数字>.jsonl`，是按 GAPS G8.5 推导的 ai6 专属规则，非原版行为。
- **WAL 全量读入**：Windows 枚举经注入 `Fs.read` 一次读整份 `messages.jsonl`（与 H7 全量加载口径一致），未走 S12 尾部窗口。原版 history 的 `prepareHistory` 亦全量；但 S12 对普通加载的要求在这里被有意放宽，10MB 级代价按 D6 附接受，非等价优化。

## W8-3b — history 归档页/快照读侧 + warn-跳过 + 全量加载（H7/H8 后半）

**范围**：`modules/session/history.ta` 补 `Recovery`（快照 + 归档页补回 + warns）、`recovered(fs, home, root, sid, ensure)`、`archive_pages`、`bounded_limit`；测试 `tests/history_test.ta#run_recovery`/`#run_bounded`。W8-3a 节的「读侧前半」偏离至此闭合。

#### 向量与来源

| 向量ID | 来源类型 | 来源 | 可观察向量 | 说明 |
| --- | --- | --- | --- | --- |
| （表接 W8-3a 节）`history/recovery-snapshots`、`history/recovery-corrupt`、`history/bounded-limit` | 原源码 + 设计契约 | 见 W8-3a 节表格末三行 | `tests/vectors/history/recovery-*.json`、`tests/vectors/history/bounded-limit.json` | AC1（归档页/快照精确补回）、AC2（ensure 先行 + 每次查询恰好一次全量 WAL read、无 range/size 尾读）、AC3（损坏/缺失只 warn+跳过）、AC4（两次调用一致视图）、AC5（零写入/锁、WAL 不变、无 range/size 尾读）各有对应断言。 |

#### 有意偏离（非等价，如实登记）

- **归档页进检索范围是 ai6 契约扩展**：原版 `searchItemsLocked`（history.go:354-370）只遍历当前分支 message entry + compaction 快照，**不读** `archived_NNNNN.jsonl`（归档页由 `pkg/compact` 写、由 skill 手册引导的考古流程消费）；ai6 `history-cli.md` H7 明确把归档页纳入检索范围（O1：跨 compact 后 search 命中归档内容）。故 `recovered` 的归档页部分是**契约推导，非原版行为等价**；归档项在原版语义里没有 window 归属（页号不携带 entry ID），本层返回原始 message 对象、不标 window id，window 归属策略留 W8-4 且不得宣称与原版等价。
- **warn 走返回值列表而非 stderr**：原版 `slog.Warn`（history.go:421-423）打到进程日志；本层把 warn 收进 `Recovery.warns` 返回值（可注入、可断言），由 W8-4 CLI 层决定是否落到 stderr。语义等价（不静默吞），通道非等价。
- **ensure 是注入 seam，不是 actor 调用**：原版 `prepareHistory()` 直接调 `s.EnsureFullyLoaded()`；本层 `recovered` 先触发注入的 `ensure`（W8-4 接线为 `session_actor.ensure_fully_loaded`），数据层本身不持 actor 锁——「持锁一致视图」以注入 fs 的两次调用序列化一致来观察（AC4），非原版 mutex 等价。
- **快照行只验 JSON 对象，不做 decode_message 全规范化**：原版快照行反序列化为 `AgentMessage`；本层 `parse_message_lines` 只验「每行是合法 JSON 对象」，角色/内容规范化留给消费方（与 `format.snapshot_text` 落盘形状一致，写侧已规范化）。归一化差异登记于此，不宣称字段级等价。
- **归档页损坏降级为 warn+跳过是契约推导**：原版没有读归档页的代码路径，故不存在「归档页损坏」的官方行为；H8/O20（归档页缺失只降级、不整查询失败）作为 ai6 契约推导口径实现，与快照损坏同策略。
- **`bounded_limit` 只是数值有界化**：原版 `boundedLimit` 配套的截断/摘录（`truncateHistoryContent` 等）归 W8-4 输出层，本层不等价于完整输出有界化。

## W8-4b — history CLI 输出契约（G8.4 后半：H4/H6/H9）

**范围**：`src/main.ta` 输出契约层（有界输出、列头/摘要、JSONL/单对象、truncated 标记、search 字面匹配与 query 校验、快照/归档项寻址接线）；`tests/history_cli_test.ta` runner 扩展（stdout/stderr 通道分离、`files` fixture、`out_last`）；向量 `contract.json` / `warns.json`；W8-4a 过渡输出形态由本节契约替换（下方 W8-4a 过渡条目闭合）。

#### 向量与来源

| 向量ID | 来源类型 | 来源 | 可观察向量 | 说明 |
| --- | --- | --- | --- | --- |
| `history-cli/contract` | 原源码 + 设计契约 | 原版 `subcommand/history/output.go`（boundedWriter 40000 上限与 flush 标记、formatHeader 三列头、formatWindow/formatItem/formatSearchResult/formatSummary、`showing x of y+` 下界）、`subcommand/history/actions.go`（runList totalItemCount 100 探测、runRead offset<0/超界、runSearch query 1..1000 与 0 命中 exit 0、`{"history_truncated":true,...}`）、`pkg/session/history.go`（boundedLimit 20/100、truncateHistoryContent `…[truncated, N chars total]`、sliceHistoryContent、historyMatch/matchWindow 摘录 ≤400、HistoryItem/HistoryWindow/HistorySearchResult 字段名）；`docs/design/history-cli.md` H4/H6/H9、§5、O1/O11/O12/O17/O18 | `tests/vectors/history-cli/contract.json`；`tests/history_cli_test.ta#run_windows_cli`（files fixture 支持快照/归档页） | limit 默认 20 + 100+ 下界探测；`--limit 200` 钳制 100 并触发全局 40000（文本标记 / JSON `history_truncated` 末行）；max-chars 默认 400、钳制 2000（`chars=` 报原始长度 + 截断标记）；摘录 ≤400 带省略号（`needle` 案例逐字符精确）；字面子串大小写开关（`AUTH bug` / `auth bug` 命中数变化）、多词整串匹配、query 1000 合法 / 1001 拒绝、0 命中 exit 0（文本 `0 match(s)`、JSON 空 stdout）；`--limit 2` 时 `showing 2 of 120 match(s)`；read `--json` 单对象（键序=字典序）、文本 `key: value` 块、offset 超界空 content、负 offset exit 1、max-chars 默认 20000；`--entry` 祖先链与归档恢复项寻址（fallback id `archived_00001.jsonl:0`）、`--no-tool` 只移除 tool、`--window` 单代（快照∪位置项按 entryId 去重）与未知窗口报错。 |
| `history-cli/warns` | 原源码 + 设计契约 | 原版 `pkg/session/history.go:417-425`（snapshot 缺失/损坏只 warn+跳过）；`docs/design/history-cli.md` H8、O13/O20、H9（诊断走 stderr，stdout 仍是合法输出） | `tests/vectors/history-cli/warns.json`；`tests/history_cli_test.ta#run_windows_cli` | 快照损坏 + 归档页损坏时 `search` 仍返回 WAL 命中且 exit 0；warn（`snapshot-corrupt:` / `archive-corrupt:`）只出现在 stderr（`out_not_contains` 断言）；`windows` 同样 warn 且 item_count 用位置项。 |

#### 有意偏离（非等价，如实登记）

- **窗口归属由线性 WAL 位置推导**（原版是 entry 树 leaf→root 路径）：消息 id 命中 compaction 的 `firstKeptEntryId` 时切到该代窗口，否则遇 compaction 行时切（legacy 无 firstKept 回退行位置）；快照消息按 snapshotRef 归该 compaction 窗口。
- **检索/寻址范围含归档页且按 entryId 去重**（H7 的 ai6 落法）：线性 WAL 保留全量消息，快照/归档页是副本；去重按 entryId 首见（位置序在前）保留，空 entryId 用 fallback id（快照 `<compid>:<i>`、归档页 `<name>:<i>`，原版 snapshotItemsLocked 同口径）。原版分区不相交、无此步。
- **字符数按字节口径**：TinyActor `str.length/substr/index_of` 均为字节语义；ASCII 内容与原版 rune 口径可观察等价，多字节内容计数/摘录可能不同（ux-log 已记语言摩擦，不在 ai6 内 workaround）。
- **毫秒时间戳转秒精度 RFC3339**：原版 `timestampFromMillis` 为 RFC3339Nano；ai6 快照/归档项毫秒时间戳经 civil_from_days 转换，整秒时同形，非整秒少小数部分。WAL 项直接用 entry 的 RFC3339 时间串（原版用 message ms → UTC，观察等价）。
- **JSON 键序为字典序**：dict 排序键序列化；原版 Go struct 固定字段序。字段名逐字一致，键序差异不影响逐行 JSON 解析消费。
- **`--session` 逃生门下快照/归档按 canonical 布局推导**（`session_actor.snapshot_path_ref`/`compactions_dir`），与 W8-3b `recovered` 同口径；逃生门目录非 canonical 布局时快照/归档不可达（缺失 warn，不失败）。**W8-6-fix 更正（Phase H Review finding 1）**：原登记与实现不符——canonical 目录同样不可达（空 root sanitize 后指向 `~/.ai/sessions/----/…`，永远不是用户给的目录）。修正后 `--session` 与 `--id` 统一以解析出的 session 目录（用户给的目录 / canonical `session_dir`）为快照/归档根，canonical 与非 canonical 布局都可达；canonical 布局行为不变（W8-4b 既有向量全绿），剩余非等价项仅「原版 `--session` 直连目录本身、无 canonical 推导这层差异」——见下方「W8-6-fix」节。
- **0 命中时 JSON stdout 为空**：`total_count` 只出现在结果行上（每行自带），0 条即无行；文本模式由 `0 match(s)` 摘要给总数（原版同口径，H6 的「`total_count: 0` + exit 0」以文本 summary + exit 0 为观察）。

## W8-6-fix — Phase H Review P2 修正（`--session` 快照/归档根 + `--id` root 来源）

**范围**：`src/main.ta`（history 寻址/数据面参数收敛为 session 目录 sdir；`--id` root 由 `root_of(run cwd)` 推导）、`src/deps.ta` 增 `git_root_of(cwd)`（进程副作用仍集中适配器）、`modules/session/actor.ta` 的 `archive_name` 转 pub（复用归档页命名）；测试 `tests/history_cli_test.ta`；向量 `tests/vectors/history-cli/session-dir-root.json`、`id-run-cwd.json`，`addressing.json` 增 `run-cwd-root` resolve 级 case。不改 `modules/session/history.ta` 数据面（H-D1 债务保留）、不碰 resume TOCTOU（H-D2）。动机：`.pge/review-phase-H.md` finding 1/2（2×P2）。

#### 向量与来源

| 向量ID | 来源类型 | 来源 | 可观察向量 | 说明 |
| --- | --- | --- | --- | --- |
| `history-cli/session-dir-root` | Review finding + 任务推导 | `.pge/review-phase-H.md` finding 1（--session 下快照/归档以空 root 推导 → 假 `snapshot-missing` warn、归档页不可达）；task W8-6-fix AC1 | `tests/vectors/history-cli/session-dir-root.json`；`tests/history_cli_test.ta#run_fix_vec` | `--session <dir>` 会话含 snapshotRef compaction + 归档页时：windows/list/search 不打 `snapshot-missing`/`archive-missing` warn（`err_not_contains`），list 能读到快照项（`s-1`）与归档恢复项（`archived_00001.jsonl:0`），search 命中快照消息；全程只读、WAL 不变。 |
| `history-cli/id-run-cwd` | Review finding + 原源码锚点 | `.pge/review-phase-H.md` finding 2；原版 `sessionDirForRun`（`ai/subcommand/history/resolve.go:77-103`：run.json 的 `cwd` 推导 sessions dir，`cwd==""` 回退 `os.Getwd()`）；task W8-6-fix AC2 | `tests/vectors/history-cli/id-run-cwd.json`；`tests/history_cli_test.ta#run_fix_vec` | run.json `cwd` 指向的 session 目录（≠ fixture gitRoot）下：`--id <run>` windows 退出 0（不再 `session WAL is missing`）、search 命中快照消息且无 `snapshot-missing`。测试把 cwd 直接当作已解析的根（harness 无真 git），真实接线由 `real_history` 注入 `deps.git_root_of(cwd)`、cwd 缺失回退 `deps.current_git_root()`（等价原版 `os.Getwd()` 回退位）。`addressing.json#run-cwd-root` 在 resolve 级断言 `HistoryTarget.root` 来自 run cwd。 |

#### W8-4a 补登：`--id` root 来源（非等价修正）

- **修正前**：`real_history` 传 `deps.current_git_root()`（CLI 调用时的 git root）给 `history_run`，`--id` 用它与 run.json 的 session 拼 WAL 路径——用户在其他目录执行会误报 `session WAL is missing`（send/ls/kill 经 socket/run.json 均跨目录可用）。该偏差未登记，属遗漏。
- **修正后（与原版同口径）**：`--id` 的 session 根由命中 run.json 的 `cwd` 字段推导（`deps.git_root_of(cwd)`，即从该 cwd 向上查找 `.git`，无匹配回退 cwd，同契约 §1 S3）；run.json 无 `cwd`（旧 run）时回退 CLI 当前 git root（原版同位回退 `os.Getwd()`）。**残余非等价**：原版 `RunMeta.Session` 含路径分隔符时直连该路径（`resolve.go:82-86`），ai6 一律视作 sid 拼 canonical 布局（ai6 的 run.json `session` 恒为 sid，此分支实际不可达，保留原行为不变）。

#### `--session` 快照/归档根的更正（对应上方 W8-4b 更正条目）

- 修正后 canonical 与非 canonical 都以 `tdir`（用户给的目录）为快照/归档/WAL 根，原「非 canonical 布局不可达」偏差消除；canonical 布局（`--id`）解析出的 `sdir = session_dir(home, root_of(cwd), sid)`，路径与修正前逐字节相同，W8-4b 既有契约向量（contract/warns/windows-cli）不变全绿。



## W8-4a — history CLI 命令面与寻址（G8.4 前半：route 白名单 + 四 action + H2/H5）

**范围**：`src/main.ta` 增 `history` 子命令（route 白名单、`CliHandlers`/`CliHandlersAcp` 双变体 dispatch、`history_flags`/`history_resolve`/`history_run`、`real_history` 接线 deps）；测试 `tests/history_cli_test.ta`；向量 `tests/vectors/history-cli/*.json`。输出契约（H4/H6/H9）已由 **W8-4b** 落地，本节以下过渡条目**已闭合**（见上方 W8-4b 节）。

#### 向量与来源

| 向量ID | 来源类型 | 来源 | 可观察向量 | 说明 |
| --- | --- | --- | --- | --- |
| `history-cli/addressing` | 原源码 + 设计契约 | 原版 `internal/cli` history 寻址（helpers.go:91-119 bounded 歧义候选列表：排序后取前若干、超出计数提示、不猜测）；`docs/design/history-cli.md` H2/§5（`--id` 精确优先→唯一前缀→歧义列候选；无 cwd 自动选择、无 `--latest`；`--session` 逃生门优先于 `--id`（O16）；run.json 无 session 字段指向 `--session`）；命中任意状态 run | `tests/vectors/history-cli/addressing.json`；`tests/history_cli_test.ta#run_addressing` | 精确（running）、唯一前缀（done）、精确（failed）三类命中；`ff11` 歧义给排序候选 `[ff1122, ff1129]`（前 5 + "+N more" 口径）；无寻址 flag 报 `--id is required`（不自动选 cwd）；坏 run.json 目录跳过；`--session` 时 sid=目录 basename、查询走 `<dir>/messages.jsonl`。 |
| `history-cli/flag-matrix` | 共享 skill 逐字比对 + 设计契约 | `~/.ai/skills/session-history/SKILL.md` flag 矩阵（D5：不改共享副本，ai6 CLI 侧对齐）；`docs/design/history-cli.md` §2（windows: `--limit/--oldest-first`；list: `--window/--role/--no-tool/--entry/--limit/--max-chars/--oldest-first`；read: `--entry/--offset-chars/--max-chars`；search: `--window/--role/--no-tool/--limit/--case-sensitive`；全局 `--id/--session/--json`）、§5/O10（越界 flag 只列本 action 注册集并指向 `ai history help`）、search 多词 positional 按空格合成整串 query（strings.Join 同口径） | `tests/vectors/history-cli/flag-matrix.json`；`tests/history_cli_test.ta#run_flag_matrix` | 每个 action 的合法 flag 组合逐项解析值/布尔；`windows --max-chars`、`read --window`、`list --bogus` 被拒且错误文案只列本 action + 全局 flag；`--limit` 缺参数值按 flag 错误处理；search 多词合成 `multi word query`、`--case-sensitive` 布尔成立。 |
| `history-cli/misuse` | 原源码 + 设计契约 | 原版 `pkg/session/history.go:295-320`（window id 误交 entry 寻址要指出正确 action）；W8-3a 向量 `history/id-kind-misuse`（结构化 `kind=window-id-as-entry`、`hint=list --window`）；`docs/design/history-cli.md` H5/§5、GAPS §10 G8.4（read 与 list 的 `--entry` 同样拦截） | `tests/vectors/history-cli/misuse.json`；`tests/history_cli_test.ta#run_misuse` | `read --entry <window-id>` 与 `list --entry <window-id>` 都给 H5 文案（含 `list --window` 与保留 `--id/--session` 提示）退出 1；`read` 缺 `--entry`、`search` 缺 query 给指向性错误；未知 entry `entry-not-found: <id>`；越界 flag 只列本 action 集。 |
| `history-cli/windows-cli` | 原源码 + 设计契约 | 原版 `ListWindows` 默认新→旧（`reverseWindows`）、`--oldest-first` 保持旧→新、`--limit` 经 `boundedLimit`（W8-3 向量 `history/bounded-limit`）；`docs/design/history-cli.md` H1/§3；AC1 四 action dispatch + H1 只读负向断言 | `tests/vectors/history-cli/windows-cli.json`；`tests/history_cli_test.ta#run_windows_cli`/`#test_dispatch` | windows 默认输出 `[c-2, c-1, sess-h]`（新→旧）、`--oldest-first` 反转、`--limit 1` 截到 1 行；`read --entry e-3` 打含 `entryId` 的消息 JSON；四 action 均退出 0、WAL 缺失退出 1；全程零 mutation fs 调用、WAL 内容不变；route 白名单在 `CliHandlers` 与 `CliHandlersAcp` 两变体下四 action 与空 rest 都 dispatch 到同一 history handler。 |

#### 有意偏离 / 过渡形态（原为非等价登记；**以下四条已由 W8-4b 闭合**，见上方 W8-4b 节）

- ~~**list/search 输出是过渡单行 summary**~~ → W8-4b 已落列头/祖先链/role 过滤/--window/有界截断/JSON 形状（`contract.json`）。
- ~~**windows 行是过渡格式**~~ → W8-4b 已落 `WINDOW_ID\tCREATED(UTC)\tTOKENS_BEFORE\tITEMS` 列头 + `items=`/`summary:` 契约字段与 `--json` JSONL（`windows-cli.json`）。
- ~~**read/list 寻址只覆盖当前窗口 messages**~~ → W8-4b 已接线快照/归档项寻址（fallback id，`contract.json#read-archive-item`）。
- ~~**query 1..1000 长度校验、0 命中 total_count 契约未实现**~~ → W8-4b 已实现（`contract.json#search-query-*` / `#search-zero-hit-*`）。
- **H5 文案由 CLI 层拼装**：数据层给结构化 `kind/hint`（W8-3a 口径），`window id <id> is not a message entry; use \`list --window <window-id>\` (keep --id/--session as-is)` 是 ai6 文案，语义同原版但非逐字。
- **寻址只读扫描 `runs/*/run.json`，不经 `registry.load()`**：registry 加载会把 dead running 写穿 failed（违反 H1 只读导航），ai6 实现选择；与原版 `--id` 解析的差别是 ai6 不读 registry 索引文件。
- **`ai history` 无/未知 action**：stderr + usage、退出 2（对齐 ai6 CLI unknown 命令语义，如 `real_unknown`）；原版缺 action 行为未逐字对齐。
- **`ai history help`（含 `-h`）打印 usage 退出 0**：来自共享 skill 提示语「see `ai history help`」的口径（D5，不改共享副本）；不建 deps（F-GS1-1）。
- **`ai <badcmd>` 的全局 usage**（`modules/ctl/flags.ta` usage 文本）未加 history 行——该文件不在本 task Write list；`ai history help`、`ai history --help` 与顶层 usage（`src/main.ta`）已含 history。
- **flag 兼容比对结论**：skill flag 矩阵逐字一致（windows/list/read/search 各自 flag 与全局 `--id/--session/--json` 完全对齐），无差异项需要偏离登记。
- **deps 未改动**：接线直接复用 `deps.build()`/`ctl.deps_fs`/`deps.home_of`/`deps.current_git_root`（均 pub），`src/deps.ta` 零改动。

## W9-4 — 真实 `/env` 接线可测化：`env_effect` / `env_base_pairs_run` 直测（Phase G Review P2-1 上半）

来源：`.pge/review-phase-G.md` P2-1（真实接线零自动化测试、fake 分叉盲区）+
`.pge/tasks/task-W9-4.md` + `.pge/w9-decisions.md`（W7-P2-1 上半）；行为锚点原版
`pkg/tools/envinject.go`（Lookup 三级顺序 deletion→override→base、Set/Unset 互斥、
Environ 输出按名排序）与 `pkg/app/rpc_env_handlers.go`（日志只记名字不记值）；
契约 `docs/design/env-and-slash.md` §4.3/§4.5、`docs/design/test-strategy.md` T3/T12。

### 可测化重构（`src/deps.ta`，只暴露不改语义）

- `env_base_pairs()` 拆为 `pub env_base_pairs_run(run)`（run 与 `raw_run` 同形状
  `fn(argv, stdin) -> ctl.ProcOutcome`，注入点）+ 原函数薄封装
  `env_base_pairs_run(raw_run)`。match 体逐字未动。
- `env_effect(box, base, log, op)` 加 `pub`，函数体零改动。

### 测试（tests/env_wiring_test.ta，L1 直测；不新增向量 JSON）

被测对象是**生产同一路径**：`deps.env_effect` 经真 `env_lib.box_new` actor +
受控 base + 收集型日志 actor；合成完全由内部的 `commands.env_lookup`/`env_view`
完成，测试不重写「base + overrides − deletions」逻辑。断言与来源：

| 断言组 | 来源 |
|---|---|
| `env_lookup` 删除>覆盖>底表（重叠表直接构造；box set/unset 互斥使两表同名不可达） + `sudo.lookup_password`（SUDO_PASSWORD）三级顺序同口径 | 原版 `envinject.go` Lookup 顺序；ORIGIN 既有 `tools_test#run_sudo_checks`、`tools/env/override` 口径 |
| EnvSet → Ok(JNull)；EnvGet/EnvList 反映新值（覆盖底表）；日志含 `env set K` 且不含值 | 契约 §4.3（原版 slog 只带 name）；`rpc_env_handlers.go` set/get/list |
| set→unset 后 deletion 隐藏继承同名变量（**不回退底表**，与原版 mutex 一致）；无 override/deletion 名字回退底表 | 原版 `envinject.go:27-43` 互斥 + Lookup 删除隐藏；ORIGIN `tools/env/mutex`。任务书「EnvUnset 后回退底表」按生产语义落在后者——unset 本身产生 deletion、隐藏继承同名变量，**非等价澄清**，不按字面造向量 |
| EnvList keysort（合成后按名排序，两次快照稳定） | 原版 `envinject.go` Environ 输出按名排序；契约 §4.5 |
| `env_base_pairs_run`：正常 `NAME=value`、值含 `=` 只按第一个切分、空名/无 `=`/空行丢弃、fake run 失败降级空底表 | `src/deps.ta` env_base_line 既有实现（W7-3 已登记的 `/usr/bin/env` 机制偏离，非 os.Environ 等价）；注入 fake run，不依赖真 `/usr/bin/env` 内容 |

### 变异验证（硬条件，均字节级还原，`cmp` 校验一致；见 /tmp/W9-4-report.md）

- M1 `modules/commands.ta` `env_lookup` 优先级对调（先 override 后 deletion）→
  `删除 > 覆盖` 断言 FAIL，门 exit 2。
- M2 `src/deps.ta` `env_base_pairs_run` 删除 `_ -> nil` 分支 → typecheck 静态拒绝
  （match 非穷尽），门 exit 2；M2b 行为级变体（降级分支泄漏 `LEAK` 假底表）→
  `失败降级空底表` 断言 FAIL，门 exit 2。

## W9-5 — W7 secret 注入链路真实进程验证（env-injection E2E）+ 缺陷报告

来源：用户验收场景（用户指定观察方式：起 fake LLM serve，`ai send --id <id>
"/env set SUDO_PASSWORD 0101001"`，再 prompt 用 sudo 执行命令，观察注入行为：
密码走 stdin 不进 argv、不泄漏到 watch/trace/WAL/stderr、无密码时 sudo -n +
静态 hint）+ 原版锚点 `/Users/genius/project/ai/pkg/tools/sudo.go:55-82,224-250`、
`pkg/tools/bash.go:211-219,276-290,523-528`（**原版经 `cmd.Env` 传环境，命令行无密文**）+
契约 `docs/design/test-strategy.md` T10/T12 + `.pge/tasks/task-W9-5.md`。

### 向量与 case

- 向量 `tests/vectors/tools/sudo/env-injection-e2e.json`：oracle = sudo argv 形状
  （有密码 `-S -p ''`、无密码 `-n`）、stdin 内容、失败标记、SudoHint 静态文案、
  密文禁入信道清单（sudo argv / `/bin/sh -c` 命令行 / watch / trace / WAL /
  serve stderr / LLM 请求日志 / 文本输出 / hint 文案）。
- case `tests/sudo_env_smoke.sh`：自包含真实进程 E2E——独立临时 HOME +
  脚本化 fake LLM（4 响应脚本）+ 真实 `bin/ai serve` + PATH 前端 fake sudo shim
  （T12 受控 fake：宿主 sudo 需真实 root 口令/TTY，无法无害观察；shim 记录自身
  argv、PPID(/bin/sh) 的 argv（`ps -o command= -p $PPID`）、stdin）。watch 用
  `--session <last_seq+1>` 接续订阅第二个 turn（legacy ctl watch 在 TurnEnd 后退出）。

### **缺陷发现（真实进程证实；→ 已由 W9-5-fix 修复，见下节）**

`/env set SUDO_PASSWORD 0101001` 后执行 `sudo whoami`，shim 观测到的 PPID 命令行为：

```
/bin/sh -c export SUDO_PASSWORD='0101001'; sudo -S -p '' whoami
```

**密文进入 `/bin/sh -c` 命令行（进程 argv，`ps` 可见）**，违背 sudo.ta 头注释与
向量 `tools/sudo/password` source 引用的 I10「密码经 stdin pipe 注入，不进
argv/命令行」，且与原版不等价（原版 `cmd.Env` 传环境，任何命令行无密文）。
根因：W7-D2 env 注入采用命令前缀（`bash_command(table, …)` 导出全部 overrides），
`ProcCall.env` 不被 `src/deps.ta raw_run/raw_run_timed` 消费（child 仅继承父 env）。
修复方向（二选一，待裁决）：① prefix 过滤 secret 类变量名，secret 只走 stdin；
② raw_run 消费 `ProcCall.env`。**本 case 对该信道保持红（contract 断言），
因此未接入 `make smoke` / daily_smoke**；产品修复后接绿。（→ 裁决与修复见下节
W9-5-fix：选①，case 已转绿并接入 daily_smoke STEP 8。）

次级缺口（同报）：`raw_run/raw_run_timed` 不捕获 child stderr（lib/process.ta
stderr 继承），`ProcOutcome.stderr` 恒空 → 真 sudo 的失败标记走 stderr，生产中
SudoHint 永不触发；L1 向量靠 fake proc 注 stderr 才绿。case 内 shim 把失败标记
打 stdout 使 hint 路径可被观察。

其余信道全部实测通过：sudo argv 形状正确、stdin=`0101001\n`、watch/send/serve
stderr/trace/WAL/LLM 请求日志/文本输出均无密文、无密码路径 `-n` + 失败标记 +
静态 hint（文案逐字一致）均正确。

### 变异验证（均字节级还原，`cmp` 校验；见 /tmp/W9-5-report.md）

- M1 `modules/tools/sudo.ta:219` `repeat_lines(password, count)`→`""`（删除
  stdin 注入）→ case FAIL：`pw stdin: got='' want='0101001\n'`，exit 1。
- M2 `modules/tools/exec.ta:229` hint 拼接后追加 `password`（hint 构造点泄漏
  密文）→ case FAIL：`pw send --wait 输出无密文`（ToolEnd 出现
  `FAKE-SUDO-ROOT\n0101001`），exit 1。
- 原辅助开关 `SUDO_ENV_KNOWN_LEAK_SH=1` / `SUDO_ENV_SKIP_UNSET=1` 已于
  W9-6-fix 退役：分支删除且入口非空即 die；变异演练必须直接改被测代码，
  不得用环境开关隔开核心密文断言或 unset 对照路径。

### W9-5-fix — secret 泄漏修复（用户裁决选①：prefix 过滤 secret，secret 只走 stdin）

来源：W9-5 真进程复现（`/bin/sh -c export SUDO_PASSWORD='0101001'; sudo -S -p '' whoami`，
`ps` 可见密文，违契约 I10）+ 原版锚点 `/Users/genius/project/ai/pkg/tools/bash.go:268`
（`cmd.Env = t.env.Environ()`，任何命令行无密文——ai6 前缀机制在该信道非等价）+
`.pge/tasks/task-W9-5-fix.md`（用户裁决：修复方向①）。

**修复机制**：`modules/tools/env.ta` `prefix()` 对 export 段过滤 secret 名
（`SECRET_NAME = "SUDO_PASSWORD"`，只过滤名字、不解析值；删除表不过滤——
`unset NAME` 本身无密文，且删除语义需要隐藏继承底表同名变量）。`/env set
SUDO_PASSWORD <pw>` 后，密文不再出现在任何 bash 命令前缀；sudo 密码仍只经
`ProcCall.stdin` 注入（exec.ta sudo rewrite + deps stdin 通道，均未改动）；
`sudo.lookup_password` 仍读同一张表（覆盖 > 删除隐藏 > envBase 回退，三级顺序
与 hint 文案不变）。非 secret 变量的前缀通道可观察行为逐字节不变。

**非等价处（如实登记，不冒充与原版等价）**：
- 原版 `cmd.Env` 会把 SUDO_PASSWORD override 传给 child 进程 env；ai6 修复后
  child 进程 env **不含**该 override（前缀过滤 + `raw_run` 不消费 `ProcCall.env`）。
  非 sudo 命令在 bash 内读 `$SUDO_PASSWORD` 拿不到运行时覆盖值——W7-D2 的
  「子进程可见性等价」对 secret 信道不成立。启动继承底表的 SUDO_PASSWORD
  （真实进程环境）仍经 execv 传给子进程，`/env unset` 仍经 `unset` 前缀隐藏之
  ——`ExecCtx.envBase` 回退与启动 `/usr/bin/env` 底表抓取两条 W7-2/W7-4 登记
  未受本修复影响，保持不变。
- `ProcCall.env` 快照仍携带完整表（含 SUDO_PASSWORD override）：它只是观察方
  视图，`raw_run`/`raw_run_timed` 不消费。

**case 红转绿与门禁接入**：`tests/sudo_env_smoke.sh` exit 1 → exit 0；向量
`tools/sudo/env-injection-e2e.json` oracle 一条未删未放宽（密文禁入 argv/sh 命令行/
watch/trace/WAL/stderr/输出/hint 全部保持，转绿全靠修产品）。case 接入自动门禁：
`tests/daily_smoke.sh` 新增 STEP 8/8（`make smoke` 自动运行，PASS 计数 8/8）。

**观测形态注记**：修复后 pw turn 命令为单条简单命令，`/bin/sh -c` 走 exec 优化
（shell 直接替换为 sudo），shim 记录的 PPID 是 serve 进程命令行；一旦回归
（secret 重进前缀），命令变复合命令、`/bin/sh` fork 出 sudo，PPID 命令行即
`/bin/sh -c export SUDO_PASSWORD='…'; …`——`check-shim` 的 `secret in ppid0`
检查恰在此命中（变异 A 实证）。sudo 自身 argv（`pw_absent_in_argv`）与
ppid0 双信道共同覆盖 oracle 的「`/bin/sh -c` 命令行」禁入项。

**变异验证（均真实跑 case，均字节级还原，`cmp` 校验）**：
- A（修复点）`modules/tools/env.ta`：`list.filter(exportable, overrides)` →
  `overrides`（secret 重进前缀）→ case exit 1：`LEAK: password appears in
  /bin/sh -c command line (env prefix): /bin/sh -c export SUDO_PASSWORD='0101001'; sudo -S -p '' whoami`。
- B（删 stdin 注入）`modules/tools/sudo.ta`：`repeat_lines(password, count)` →
  `""` → case exit 1：`pw stdin: got='' want='0101001\n'`。
- C（hint 含密码）`modules/tools/exec.ta`：hint 拼接处追加 `password` → case
  exit 1：`ASSERT-NOT-CONTAINS FAIL pw send --wait 输出无密文`（ToolEnd 出现
  `FAKE-SUDO-ROOT\n0101001`）。
- 三者还原后 `cmp` 一致，复跑 case exit 0。

**已知债务（本棒未修，勿当已修）**：`src/deps.ta` `raw_run`/`raw_run_timed`
不捕获 child stderr（lib stderr 继承），`ProcOutcome.stderr` 恒空 → 真 sudo 的
失败标记走 stderr，**生产中 `SudoHint` 永不触发**；L1 向量与 E2E case 均靠
fake proc / shim 把失败标记打 stdout 才观察到 hint 路径。待单独裁决。

**门禁结果**：`make build` / `make origin-check` / `make test` /
`make test-scenarios` / `make smoke`（含 STEP 8 = 本 case）全部 exit 0。

## W9-6-fix — strict Review P2/P3 收口（门禁接入与断言盲区）

来源：`/tmp/review-W9.json`（`patch is correct`，1×P2 + 4×P3）+
`.pge/tasks/task-W9-6-fix.md`。以下全是 ai6 自身门禁/断言的收口，不涉及与原版
ai 的行为等价性；断言只增强不放宽，`modules/`、`src/` 未改（变异演练除外，
且已字节级还原）。

- **P2**：`Makefile` 的 `test` 目标把 `test-e2e-skip-gate` 列为前置——常规
  `make test` 必然执行离线 skip 契约门；`check-real: smoke-real test-e2e`
  链未改，不需要真 provider。
- **P3-1**：`tests/sudo_env_smoke.sh` 删除 ppid0 命中密文时的
  `SUDO_ENV_KNOWN_LEAK_SH` WARN 分支（命中一律 FAIL），并删除
  `SUDO_ENV_SKIP_UNSET` 跳过 unset 对照路径的分支；两个开关入口非空即 die。
- **P3-2**：sweep 前用 daily_smoke 同款 `pick-wal` 定位 WAL，并显式断言
  `trace.jsonl` 与 `messages.jsonl` 存在且非空，缺失即 FAIL，打破
  `SWEEP-OK` 的恒真路径。
- **P3-3**：`tools_test.ta#run_sudo_runtime_checks` 的 n3 对整段 argv 检查
  `basepw`/`npw`，不再用 `sudo_command_body()` 剥掉 `"; "` 前缀（该辅助函数
  随之删除）；注释改为如实描述。
- **P3-4**：规则计数按机器输出校正为 95 条清单 / 160 条 distinct 中 65 条
  debt（ORIGIN 三处 + rule-manifest `_comment`），保持「如实登记 debt、不凑数」。

**变异验证**（均真跑 FAIL + `cmp` 一致还原 + 复跑 PASS；命令/输出见
`/tmp/W9-6-fix-report.md`）：
- M1（P2）`run_cases.py` 的 `SKIP` 标记全部改为 `CONTINUE`（静默 SKIP 回归）→
  `make test` exit 2：`FAIL skip-gate: no SKIP marker in output`。
- M2（P3-2）trace 路径指向不存在文件 → case exit 1：
  `SUDO-ENV-SMOKE-FAIL: 禁入信道断言失效: trace.jsonl 不存在或为空`。
- M3（P3-2）WAL 根指向不存在目录 → case exit 1：
  `SUDO-ENV-SMOKE-FAIL: no WAL found under ...sessions-mutant`。
- M4（P3-3）撤销 W9-5-fix 的 secret 过滤（恢复前缀密文）→
  `make test-module M=tools` exit 2：`FAIL - sudo/runtime no secret in full argv`
  （新断言独立于 n1/golden 命中）。

**门禁结果**：`make build` / `origin-check` / `rule-vector-check` / `test`
（含 skip 门）/ `test-scenarios` / `smoke`（8/8，含 W9-5 case）全部 exit 0。

## W11-3a — trace 核心层修复（事件开关 / log 桥 / B1 / B3 / perfetto 字段）

背景：只读审计 `.pge/investigate-W11-trace.md`（STATUS: DONE）判定
`docs/audit-against-original.md` 对 08-trace「对齐」的结论不成立。本次按
W11-3a 任务书修复核心层 5 项；emit 点层（A3-A8、B4）留给 W11-3b。

### 新增/重生成向量

| 向量 | 来源 | 证据 |
|---|---|---|
| `trace/events-toggle` | 原源码 | `pkg/traceevent/config.go:33-117`（Enable/Disable/IsEnabled/Reset）、`:121-178`（ExpandEventSelectors）、`:272-312`（selector 组）；`pkg/app/rpc_config_handlers.go:304-370`（on/off/all/default/enable/disable、unknown selector 报错、缺 selector 报错）。逐 op 断言 on/off/enable/disable/all/动态 log:* 与 unknown 报错。 |
| `trace/log-bridge` | 原源码 | `pkg/traceevent/slog_bridge.go:26-38,92-125,163-175`（镜像 log:info/warn/error，fields level/source/message，category=log）。锁 log_event 纯函数的 JSONL 字节。 |
| `trace/perfetto-fields` | 原源码 | `pkg/traceevent/perfetto.go:66-108`（cat；X→dur 微秒；I→s:"t"）。 |
| `deps/trace-events-settings` | 原源码 | rpc_config_handlers.go:304-370 语义经 `deps.command_settings_probe` 实测 settings_apply 十步序列（含空值显示当前启用集）。 |
| `trace/perfetto-shape` / `trace/counter` / `trace/phase-x` / `trace/deterministic` / `trace/flush-order`（重生成） | 原源码 | 按 perfetto.go:66-108 新增 cat/dur/s 后的重生成字节（非改弱断言；断言仍为整串逐字节）。 |
| `agent/trace-order` / `agent/llm-request-trace` / `agent/prefix-cache-fingerprint` / `agent/context-limit-recovery` / 6 个 `scenarios/*.json`（重生成） | 原源码 | `pkg/traceevent/client.go:157-163`：llm_request_json=I/category=llm（B1）。标签 `llm_request_json\|C\|` → `llm_request_json\|I\|`。 |
| `tests/deps_test.ta#W6G A4`（重钉） | 原源码 | compaction 即时错误事件 phase 由小写 `"i"` 改为大写 `"I"`（B3：types.ta:6 契约 B/E/X/I/C；原版 PhaseInstant）。 |

### 有意偏离（全部登记，出处见各规则）

1. **T3 结论（二选一）**：`llm_request_json` 改为 **I phase + category=llm**
   （原版 client.go:157-163 是 instant + llm）。fields 保留 ai6 的
   `body`/`actor_pid`（body 对应原版逐字请求体诉求；actor_pid 是 ai6 自有字段，
   见 C3 登记）。
2. **T5 tid 分流不做**：perfetto pid/tid 保持恒 1（ORIGIN 既有 ai6 契约不变，
   原 perfetto-shape 行的登记仍然成立）；tool_call_id/metrics 哈希轨道、
   process_name metadata（ph="M"）事件本次均不实现，留给后续。
3. **X 事件毫秒字段名**：ai6 用 `dur_ms`（R8.10 自有契约）；perfetto 导出时
   优先读 `duration_ms`、回退 `dur_ms`，换算成微秒 `dur`（×1000）。
4. **事件目录按 ai6 生产 emit 裁剪**（原版 44 名 → ai6 11 名：turn、tool.exec、
   tool.cancel、compaction、llm_call、llm_prefix_cache_check、TextDelta、
   llm_request_json、log:info/warn/error）；selector 组 llm/tool/event/log
   保留组名，成员按 ai6 事件集；**不做 lower-case 归一化**（ai6 事件名含大写与
   点号，trim 后精确匹配；`on/off/all/...` 命令字仍大小写不敏感）。
5. **TextDelta 默认启用（已收敛，见「B 批」节 P0-4）**：原版 `text_delta` 默认关
   （高频 delta）；ai6 的 `TextDelta` 当时是粗粒度 C 事件（R8.4 自有契约），
   保持默认启用以不改变既有默认可观测行为。W11-3b 引入原版语义的 `text_delta`
   后仍未改；2026-12-16 B 批（P0-4）已按原版默认关，
   `text_delta`/`thinking_delta`/`tool_call_delta` 三者出厂全关。
6. **log 桥范围**：生产只镜像 warn sink → `log:warn`（fields level/source/message；
   source 固定 `warn_sink`；traceId/spanId 为空；ts 用 epoch-ms 字符串——
   ORIGIN:104 已登记 trace 用 epoch-ms 的偏离）。`log:info`/`log:error` 在目录
   内可开关，但 ai6 尚无 info/error sink，生产 emit 点缺位，留给 W11-3b。
   trace actor 自身内部告警（metrics 降级、flush 失败）不镜像（避免 actor 内
   阻塞查询开关）。debug → 动态 `log:<slug>` 桥本次不做（工作量大，任务书允许
   裁剪）；动态名机制（任意 `log:*` 可单独 enable/disable）已实现并被
   `trace/events-toggle` 向量覆盖。
7. **settings 存储形状**：ai6 settings 值为字符串，`/set trace-events` 存
   启用集 CSV（原版返回 JSON 数组）；空值分支显示 `events: <csv>` 对应原版
   `GetEnabledEvents`。
8. **flush 时机不变**：事件被过滤时 `turn E` 仍触发 flush（R8.5/R8.9 契约，
   原版 flush 由 TurnEnd 驱动同构）。

## W11-3b — trace emit 点层修复（E1-E8）

背景：W11-3a 修复 trace 核心层（开关/桥/perfetto），emit 点层按只读审计
`.pge/investigate-W11-trace.md` A3-A8/B4 留给本次。E-item 决策（FINAL）：
E1=事件镜像（I/event，经 funnel `emit(st,event)`，TurnEnd 镜像在 InnerDone
独立钩子，保留 `turn` B/E span）；E2=`llm_response_json`（consume Error
分支，kind ∈ {api,rate_limit,reasoning_required,context_length}）；
E3=TextDelta→`text_delta` + 新增 `thinking_delta`/`tool_call_delta`（C/llm）；
E4=`tool_call_invalid_args`/`tool_call_unresolved`（I/tool，spanId=call_id，
parent=turnSpan）；E5=仅登记（重试放 modules/llm/client.ta，超出 AC4 范围）；
E6=llm_call B 补 model，E 补 input/output/total_tokens/duration_ms；
E7=`tool.exec`→`tool_execution`、`dur_ms`→`duration_ms`；E8 不动（登记）。

### 新增/重生成向量

| 向量 | 来源 | 证据 |
|---|---|---|
| `trace/event-catalog`（新增） | 原源码 | 事件镜像 `pkg/agent/agent.go:277`（emit_mirror：I/event，fields 事件自有）；delta 三兄弟 `pkg/agent/llm_stream.go:149/167/186`（C/llm：text_delta/thinking_delta/tool_call_delta，fields chars+delta / content_index+tool_call_id+tool_name）；工具诊断 `pkg/agent/tool_exec.go:76/97`（I/tool：tool_call_invalid_args{tool,tool_call_id,raw_args,error}、tool_call_unresolved{raw_name,args,available_tools}）。单 turn 四轮脚本覆盖：合法工具、非法参数、未知名、最终响应；逐事件钉 phase/category 与 fields JSON。规则 R8.2/R8.4/R8.10/R8.16。 |
| `trace/llm-call-fields`（新增） | 原源码 | E6：B 补 `model`（pkg/agent/llm_stream.go:98-108）；E 补 `input_tokens`/`output_tokens`/`total_tokens`/`duration_ms`（:200-233）。llm_call 摘要扩为 phase\|span\|parent\|hit\|reason\|diverge\|cache\|model\|in\|out\|total\|dur。规则 R8.6。 |
| `trace/llm-response-json`（新增） | 原源码 | E2：非 200 落 `llm_response_json`（pkg/llm/client.go:209-213，instant + category=llm + status_code）；ai6 只在 agent 侧拿到分类后的 kind+body（fields error_type/http_error/json），status_code 不可观测（偏离 2）。error 镜像同 turn 验证（agent.go:277）。规则 R8.16。 |
| `agent/trace-order`（重生成） | 原源码 | E1/E3/E4/E7 的 got 序列与设计逐点核对后重钉：turn\|B → turn_start → llm_request_json → tool_call_delta → tool_execution_start/end（镜像）→ tool_execution X → … → text_delta → turn_end → turn\|E（W11-3b-fix 调序，turn_end 先于 flush 触发的 turn E）；新增 text_delta/tool_call_delta/镜像 fields 钉。规则 R8.2/R8.4/R8.10/R8.16。 |
| `agent/llm-request-trace`（重生成） | 原源码 | 同上重钉 shapes（turn_start/turn_end mirror 为 event category；text_delta 为 llm category）+ text_delta fields（chars+delta）。规则 R8.4/R8.16。 |
| `agent/prefix-cache-fingerprint` / `agent/compaction`（重生成） | 原源码 | llm_call 摘要扩 5 列（E6）；E 列 input/output/total/dur 与 done usage 对应（done:in:out[:cached]，total=in+output+cached? ai6 total=出参 usage 直通）。规则 R8.6。 |
| `agent/context-limit-recovery`（重生成） | 原源码 | E1/E2：recover 路径 compaction B/E 之间插 compaction_start/end 镜像（parent=turnSpan）；recover-fail 与 ordinary-error 在第二次请求失败处落 llm_response_json + error 镜像（E2 kind ∈ {api,rate_limit,reasoning_required,context_length}）。规则 R8.2/R8.16。 |
| `agent/r5c-tool-shape`（重钉） | 设计推导 | E7：tool_exec_fields 名 `tool.exec`→`tool_execution`、字段 `dur_ms`→`duration_ms`（R8.10 契约改名，来源用户任务书）。 |
| `tests/agent_test.ta#expect_if_trace_fields`（扩钉） | 原源码 | 新增 11 个 `*_fields` 钉位（text_delta/thinking_delta/tool_call_delta/tool_call_invalid_args/tool_call_unresolved/llm_response_json/tool_execution_start/tool_execution_end/error/turn_start/turn_end），形制同 trace_fields_label（name\|phase\|fields-json，sort:fields）。 |

### 有意偏离（全部登记，出处见各规则）

1. **E2 status_code 不可观测**：原版 `llm_response_json` 由 HTTP 层落
   （含 status_code）；ai6 的 HTTP 细节在 modules/llm（AC4 禁改），agent 侧
   只拿到分类后的 kind + body，故 fields 用 `error_type`/`http_error`/`json`
   替代 `status_code`/`body`。E5 重试同样落在 modules/llm，本次仅登记。
2. **E6 B 侧 attempt/timeout_ms 不做**：原版 B fields 含 attempt/timeout_ms
   （llm_stream.go:98-108）；ai6 请求封装无重试计数与超时参数（E5 未做），
   B fields 仅 model/provider/api（provider/api 由 deps 装配值直通）。
3. **E8 事件常量字符串不统一**：ai6 事件名（types.ta 常量）与目录名保持
   `str.concat("traceevent:", name)` 直通映射，不做二次改写；原版大小写/点号
   差异（TextDelta vs text_delta、tool.exec vs tool_execution）由本次 E3/E7
   统一为目录名本身，残留差异仅 mirror 事件名 == 目录名（无偏离）。
4. **delta 默认集（已对齐原版，见「B 批」节 P0-4）**：原版 `text_delta`/
   `thinking_delta`/`tool_call_delta` 均默认关（高频 delta，
   `pkg/traceevent/config.go:257-260`）。`thinking_delta` 与 `tool_call_delta`
   先按原版默认关（用户反馈 + R8.4「默认关闭」）；`text_delta` 曾因
   W11-3a 偏离 5 的既有 agent/场景向量依赖暂留默认开，2026-12-16 B 批已一并
   关掉，并按原版默认集把 `llm_response_json` 移出（原版关）。三者与
   `llm_response_json` 需 `/set trace-events enable <name>` 显式开启。
5. **error 镜像去重**：原版 error 镜像在 sink Error 事件处（agent.go:277）；
   ai6 dispatch_tool 的 invalid-args 路径同时发 sink Error 事件与
   `tool_call_invalid_args` 诊断事件，error 镜像只挂 sink（不重复挂诊断），
   一个 Error 事件恰好一条 `error` 镜像。
6. **E2 成功路径 emit 点裁剪**：见下「W11-3b-fix」。

## W11-3b 补充任务 — Eval 交接两项覆盖观察

### (1) 三路 compaction 即时事件 phase "I" 钉（`tests/deps_test.ta#w11_compaction_phase_vector`）

来源：设计推导（docs/modules/08-trace.md R8.14：phase 只允许大写 B/E/X/I/C；
B3/W6G A4 既有登记：compaction 即时事件 phase 大写 "I"）。向量不来自原版测试，
是本次 eval 交接要求的变异敏感钉位；生产 phase 值未改。

- **auto 路**（`production_trace_event`，src/deps.ta:1373）：`deps_ctx_compact`
  + 恒 retryable 摘要失败流 → 恰 3 条 I（summary-retry:1/2 + 终局
  compact-llm-failed），kind=failed。变异 I→i：`W11T3B auto instant I count`
  FAIL（W6G A4 同步 FAIL）。
- **idle 路**（`idle_trace_event` `_` 兜底，:1330）：`idle_compact_with` → B
  （StartSource）+ 2 条 I（retry Error 落兜底）+ E（EndSource 带 error），
  kind=compact-llm-failed。变异 I→i：`W11T3B idle instant I count` FAIL。
- **manual 路**（`manual_trace_event` `_` 兜底，:1412）：**生产不可达**，
  如实登记为限制——`compact()`/`full_compact` 对 manual sink 只发
  CompactionStart/CompactionEnd/Error（modules/context/compact.ta:528 的
  CompactionAsk 只经 auto ctx 的 ask_branch），而 manual 的 Error 显式映射为
  E、Start 映射为 B，`_`→I 仅是类型穷尽兜底。故 manual 的 I→i 变异当前
  **不可观测**（实测 `make test-module M=deps` exit 0）；使其可观测必须改
  生产语义（如 Error→I 或给 manual 流接 ask），被任务书「不改生产逻辑凑向量」
  禁止。本向量对 manual 钉当前可观测契约：B=1、E=3（2 retry + 1 终局）、
  I=0、i=0、kind=failed。留待后续任务决定 manual 错误事件的 phase 归属后再钉。

### (2) 生产过滤点 L1 可测入口（`tests/deps_test.ta#w11_prod_filter_vector`）

serve 装配的 `trace_emit_prod` 闭包主体抽到 `deps.prod_emit_step`（pub，
行为逐行同源：allowed 事件落 trace actor、被过滤事件不落、turn E 触发
flush；R8.9/R8.5），生产闭包弃返回值，3a 已验收接口不变。向量用 fake_trace
actor + 过滤 box：turn B 允许不 flush、`disable tool.cancel` 后 tool.cancel
被过滤、turn E 允许且 flush，flush 出的 trace.jsonl 含 turn B/E、不含
tool.cancel。变异敏感性由既有 `trace/events-toggle`（config 层）+ 本向量
（prod_emit_step 层）+ AC3 端到端（装配层）三层覆盖。

## W11-3b-fix — 独立验收两项 FAIL 修复

来源：独立验收 `/tmp/eval-W11-3b.md`（VERDICT: FAIL，FAIL-1 flush 时序回归 +
FAIL-2 未登记偏离）。只增不减：12 个向量只做相邻对调序重钉，无断言删除/放宽。

### FAIL-1：turn_end 镜像移到 turn E（flush 触发点）之前

`modules/agent/loop.ta` InnerDone：emit 顺序由
`turn E → events 镜像 → turn_end 镜像` 改为
`events 镜像 → turn_end 镜像 → turn E`。理由（R8.17 补登记，见
docs/modules/08-trace.md）：`turn E` 是全仓唯一 flush 触发点
（deps.ta `prod_emit_step`），turn_end 落在 flush 之后会导致
① `/set trace-events off` 后滞后的 turn_end 在下一 turn flush 点泄出
（破 3a「off → 零增长」真实进程契约，eval 实测 trace 8→9）；
② 末 turn 无后续 flush 时 turn_end 永不落盘（单 turn 会话 trace.jsonl
缺 turn_end）。镜像语义（I/event、parent=turnSpan、`turn` B/E span 保留）不变；
「镜像先于 flush」与既有「镜像先于 sink 转发」纪律一致。

**向量顺序重钉（12 个，只对调相邻 `turn|E` / `turn_end` 对，按修复后真实 got）**：
`agent/trace-order`、`agent/llm-request-trace`、`agent/llm-response-json`、
`agent/trace-event-catalog`、`agent/prefix-cache-fingerprint`、
`agent/context-limit-recovery`（trace_events / trace_event_shapes），
`scenarios/compact-request`、`scenarios/queue-second-prompt`、
`scenarios/r5b-steer-wal-pair`、`scenarios/r5c-abort-wal`、
`scenarios/steer-prefix-freeze`、`scenarios/tool-round`（trace_labels）。
变异敏感：把 turn_end 镜像挪回 flush 之后即上述向量 FAIL（见
/tmp/w11-3b-fix-report.md 变异表）。

### FAIL-2：E2 成功路径 emit 点裁剪补登记（补偏离 6）

原版 `pkg/llm/client.go:209,270` 有成功 + 非 200 两个 `llm_response_json`
emit 点；ai6 只实现非 200 点（agent consume Error 分支，loop.ta），成功路径
逐 chunk `llm_response_json`（chunk_index+json）缺失。此为 AC3 要求登记的
有意偏离，来源 client.go:270；理由：成功路径的逐 chunk 原文只在 HTTP 流层
可见（modules/llm，AC4 禁改），agent consume 层拿到的是聚合后的
Message/text_delta 事件，chunk 边界与原始 JSON 不可观测。不为此改
modules/llm（AC4 范围外）。

### 顺手观察项（eval 观察 C/D，仅注释与登记，不动逻辑/向量）

- 过时注释清理：`modules/agent/loop.ta`（tool.exec/dur_ms →
  tool_execution/duration_ms）、`modules/trace/perfetto.ta`（同）；只改注释
  文字。trace 模块 L1 合成向量仍用 `tool.exec`+`dur_ms`（测 perfetto 对任意
  事件名容错，R8.6 已登记），不动。
- delta fields `chars` vs 原版 `content_index` 的偏离补显式登记：原版
  text/thinking delta fields 为 `content_index`+`delta`
  （llm_stream.go:149/167），ai6 用 `chars`（本片段长度）+`delta`；理由：
  chunk 索引在 agent consume 层不可观测（原文在 HTTP 流层，AC4 禁改
  modules/llm），R8.4 已钉 `chars` 契约，此处补偏离列表登记。

## W13-R — 移除 ai6 自造的 `registry.json` 中央索引（W12-1 后续）

**用户决定来源**：本会话（W13-R 任务书）用户明确决定去掉 ai6 自造的 `registry.json`。证据链：原版 Go（`/Users/genius/project/ai` 非 `6/` 目录）全量 grep `registry.json` 0 命中——原版 `ls`（`subcommand/ls/ls.go:15-80`）、`FindByPrefix`（`subcommand/run/tui/meta.go:80`）、`ResolveRunID`（`subcommand/helpers/helpers.go:40`）全部扫 `runs/*/run.json` 做前缀匹配与列全，没有中央索引文件；状态存 `run.json` 的 `status` 字段（`tui/meta.go:31`、`run.go:190 writeFinalMeta`），原版也没有 `status.json`。`registry.json` 是 ai6 相对原版凭空增加的中心索引，且是启动慢的根因之一：`register_run` 读+解析+重写整个文件（实测 5785 条、100KB → ~335ms，O(n) 于历史 run 数）。动机：启动性能 + 对齐原版。

**代码改动**：`modules/ctl/registry.ta` 删除 `save_cache`/`set_status`/`empty`；`register_run` 只写自己的 `status.json`（不再读/写 `registry.json`）；`mark_status`/`reconcile_one` 移除 `save_cache` 调用（保留对 `run.json` 的权威写穿与 `status.json` 写入）；`release_slot` 保留为空操作（槽位概念已随 W12-1 移除，kill.ta 调用点不跨文件改）。`paths.registry_path` 保留但生产代码零调用（仅测试用于断言「不触碰」）。磁盘上已存在的 `~/.ai/runs/registry.json` 是用户历史数据，代码不再读写但不删除。`status.json` 不在本次范围：`list.ta` 用它追加 ` acp`/` legacy` 传输标记，有真实消费者。

| 向量 ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 / 断言位置 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `ctl/serve-stale-view` | 实测 + 原版锚点 + 用户决定 | 原版 grep `registry.json` 0 命中（`ls.go`/`meta.go`/`helpers.go` 全扫 `runs/*/run.json`）；W13-R 用户明确决定 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/serve-stale-view.json`、`tests/ctl_test.ta#run_serve_stale` | 断言改为：serve 全程零 `registry.json` 访问（read/write），registry.json 内容与播种一致（历史数据不动）；视图断言 `view_after` 不变（只来自 run.json 扫描）；PID 死写穿 `run.json` 断言不变。删除 `registry_after` 缓存断言。 |
| `ctl/serve-unknown-pid-view` | 实测 + 原版锚点 + 用户决定 | 同上 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/serve-unknown-pid-view.json`、`tests/ctl_test.ta#run_unknown_pid_slot` | 同 `ctl/serve-stale-view`：registry.json 零访问 + 内容不变；`view_after`/写穿断言不变。 |
| `ctl/no-run-limit` | 原源码 + 实测 + 用户决定 | W13-R：registry.json 退役（原版 grep 0 命中） | `sort:fields`, `replace:HOME`, `replace:PID`, `trim:trailing` | `tests/vectors/ctl/no-run-limit.json`、`tests/ctl_test.ta#run_no_run_limit` | 「historical cache status preserved」改为「registry.json untouched by serve」：启动后 registry.json 与播种逐字一致；7 serve 全放行 + 无 runs 目录 `list` 扫描断言不变。 |
| `ctl/serve-idfile` | 原源码 + 用户决定 | W13-R：启动契约 = run.json + status.json，无中央索引 | `sort:fields`, `replace:HOME`, `trim:trailing` | `tests/vectors/ctl/serve-idfile.json`、`tests/ctl_test.ta#run_serve_idfile` | 新增可观察向量断言：serve 启动零 `registry.json` 访问；`status.json` 写入且 `{id,status:running}` 正确；`ls`（走 `scan_raw`）能列出新 run；随后 `mark_stopped` 后 id-file 不变。W12-1 的「no startup run scan」断言保留。 |
| `ctl/registry-isolation` | 规格推导 + 用户决定 | W13-R：新 HOME 启动不再产生 registry.json 写入 | `sort:fields`, `replace:HOME`, `trim:trailing` | `tests/vectors/ctl/registry-isolation.json`、`tests/ctl_test.ta#run_registry_isolation` | 断言反转：「new registry write」→「no registry.json access on serve start」。旧目录零访问断言不变。 |
| `ctl/kill-target` | 规格推导 + 原版锚点 + 用户决定 | 原版 `killRun` 写 run.json 终态（`run.go:190`）；无中央索引可释放 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/kill-target.json`、`tests/ctl_test.ta#run_kill_target` | `registry_after`/`registry_released` 删除，改为：kill 全程 registry.json 与播种一致；目标 `run.json` status=killed、另一 run 不动；顺序断言 kill → run.json 状态写。 |
| `ctl/kill-stale` | 实测 + 用户决定 | W13-R：stale 收敛只写穿 run.json（failed→killed） | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/kill-stale.json`、`tests/ctl_test.ta#run_kill_stale` | `registry_after_ls`→`status_after_ls`（run.json=failed，写穿断言保留）、`registry_after`→`status_after_kill`（run.json=killed）；registry.json 全程不被 ls/kill 修改。 |
| `ctl/kill-acp`、`ctl/kill-acp-write-failure`、`ctl/kill-layers`、`ctl/kill-cancel-converged`、`ctl/kill-force`、`ctl/no-tmux-dependency` | 规格推导 + 用户决定 | 原版 kill 只写 run.json 终态；无中央索引 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/*.json`、`tests/ctl_test.ta#run_kill_acp`/`run_no_tmux` | `registry_after` 删除，改为：registry.json 与播种一致 + 目标 `run.json` status=killed（权威终态断言不弱于旧缓存断言）。 |
| `ctl/registry-lost-entry-reachable` | 用户验收场景（R2 更正） + 用户决定 | 可达性只依赖 `runs/*/run.json` 扫描（原版行为） | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/registry-lost-entry-reachable.json`、`tests/ctl_test.ta#run_registry_lost_entry` | `registry_after` 删除，改为：registry.json 与播种一致 + 目标 run.json=killed；ls/resolve/kill 可达性断言不变。 |
| `ctl/registry-concurrent-merge` | 实测 + 用户决定 | W13-R 后语义：两个并发 serve 各自只写自己的 run.json + status.json，互不覆盖；registry.json 整文件读改写丢条目的旧病灶随索引退役消失 | `sort:fields`, `trim:trailing` | `tests/vectors/ctl/registry-concurrent-merge.json`、`tests/ctl_test.ta#run_registry_concurrent` | 向量文件仅改 `source` 描述；断言（两 run 合并视图 id/status 均 running，来自 `scan_raw`）不变。 |

## W14 — find_skill 接入 skill-index.json（Phase2 检索）

背景：run6 实测 `find_skill` 搜不到 subagent/tmux 技能。根因是原版 Go 的两阶段检索
（Phase1 对已加载技能的 name/description 做 AND 全 token 匹配，rank 0/6/5；Phase2 读
`~/.ai/skill-index.json`，对未被 Phase1 直接命中的条目按 aliases/keywords/categories/
use_when 做 OR 单 token 匹配，rank 1/2/3/4）在 ai6 缺了后半：`6/` 全仓无 skill-index
引用，`rank_of` 的 rank 1-4 数据源恒为空（死代码）。纯 frontmatter 技能（如 subagent，
其 frontmatter description 无 "subagent" 字样）因此永远搜不到。

实现锚点：`find_skill.go:44-49`（默认路径 `$HOME/.ai/skill-index.json`）、`175-244`
（两阶段 + directMatches 跳过）、`384-402`（loadSkillIndex 缺文件/坏 JSON 返回 nil 静默
跳过 Phase2）。

- 新增 `modules/config.ta` 纯函数 `skill_index_path` / `parse_skill_index`（坏 JSON 返回
  nil，不报错；条目映射为 path 为空的 Skill，不进 system prompt 候选集），config 单测
  覆盖坏 JSON / 形状不符 / 字段映射 / 默认路径规则。
- `modules/tools/skills.ta` 的单函数 `rank_of` 撤销，改为 Phase1（`direct_rank`）+
  Phase2（`index_rank`）两层；Phase1 直接命中者不进 Phase2 重排名，与原版一致——任务书
  第 3 点指出的问题（同技能同时可取 rank1 与 rank5 时误取 rank1）由此对齐，非偏离。
- **机制偏离（登记）**：原版在 `NewFindSkillTool` 构造时读一次 index；ai6 无构造 seam，
  改为 search 分支经注入 Fs 惰性读一次，路径与失败降级语义一致（见
  `tools/find-skill/skill-index` 条目内注）。
- 休眠向量 `tools/find-skill/query-load`、`tools/find-skill/search-output` 未执行
  （断言已由 `tools/find-skill/rank` 取代，见既有登记），其 `input.skills` 内的
  aliases/keywords 字段在新语义下不再参与 search，仅存档不再代表可执行期望。

### W14-fix-round1（Evaluator 复审两项违反的修复）

- **A 空转向量**：`tools/find-skill/skill-index` 与 `tools/find-skill/index-missing`
  此前未在 `run_vector` 的 dispatch 路由到 cases 型 runner，落入通用 `run_steps` 分支
  （空 registry 报 `unknown tool`、`expect_bool(false, nil)` 空转通过），7 个 case 一条
  都没跑。修复后统一走 `run_rank_vector`，V1-V6 与新增 V4 等价 case
  （`v4c-direct-desc-kept-over-index-alias`，见 skill-index 条目）真实执行；自证：临时
  改错一条断言确认 FAIL 再还原。首次真实执行暴露 `v4b-load-by-name-unchanged` 的期望
  output 缺 location header（向量数据未经执行验证时写错）；按原版已验证格式
  （rank.json `load-loaded-skill-with-location-header`，`find_skill.go` loadSkill 输出
  `> Skill location: <path>` + `> Replace {baseDir} …` + 空行 + 文件原文）修正期望，
  非改断言迁就实现。config_test 的 `skill_index_path` 断言由长度比较改为
  `expect_str` 完整值。
- **B 文档未更新**：补 `docs/modules/03-tools.md` R3.12（删「按名字字典序」偏离陈述，
  改为双层 relevance rank + index 惰性读语义）、R3.10 向量映射行；
    `docs/modules/01-config.md` 新增 R1.16（skill_index_path / parse_skill_index 静默
  降级）与规则→向量覆盖表行。

## W15-fix4：ACP watch live 事件推送缺口（smoke 侧规避登记）

- **现象**（CI run 47527215229 + 本地 `TMPDIR=/tmp/s6` 短路径复现）：ACP 路由下
  `ai watch --follow` 对**非本连接发起**的 turn 收不到任何 live `session/update`：
  `session/load` 的 replay 是连接时刻已落盘消息的快照（无 TurnEnd），此后 turn 的
  tool_call / agent_message / turn_end 事件只回给发起该 prompt 的连接
  （`acp_server.start_prompt` 的 sink 是 server actor 自身，`emit_events` 只写回
  发起连接），serve 进程内由 legacy ctl 侧发起的 turn（`--input-file` 首轮、
  legacy `send`）完全不进任何 ACP 连接。watch follow 因此只能干等到 `--timeout`。
- **影响面**：外部 ACP 客户端 attach 到运行中 session 时同理收不到 live 事件。
  legacy ctl 路由不受影响（ctl broker 广播）。
- **本轮已修**（实现侧，W15-fix4）：
  1. **事件镜像**（`src/main.ta` `acp_event_mirror_loop` + `deps.ctl_server_pid_of`）：
     ACP 发起 turn 的事件经常驻镜像 actor 双写——转发 acp_server（原语义不变）+
     以 `ServerEvent` 汇入 ctl server（与 legacy turn 同一汇入点
     `holder_loop.deliver_event`），ctl 总线（subscribe/broadcast、cache-second
     探针、legacy watch）恢复可见。`agent/loop.ta` 增 `SinkSet`/`update_sink`：
     常驻 agent 复用（`acp_reuse_start_one` found 分支）不再沿用首轮固化 sink。
     ctl_srv 为 nil（L1 测试装配）时跳过投递，与 `holder_loop` 同纪律。
  2. **空会话可 load**（`src/main.ta` `has_session`）：idle serve 的
     messages.jsonl 惰性落盘前不存在，本 serve 自建 session（deps.session_id）
     直接放行，ACP cold attach 不再立即 load error。
  3. **收尾竞态**（`modules/acp/client.ta`）：finish_watch 的 `conn.close` 后 pump
     投 `'eof`，watch_loop/send_loop 的 receive 无 catch-all，`'eof` 卡队首令主进程
     `client_fetch` 永远收不到 probe 应答（CLI 悬挂被外层强杀，exit=1 假象）——
     两 loop 显式吞 `'eof`。`open()` 握手成功即 `timer.cancel` 撤
     `'acp_handshake_timeout`（裸 recv() 的 client_fetch 对队首残留消息 match
     失败即崩溃，同根因），`client_fetch(_count)` 改扫描式 receive 兜底。
- **smoke 侧对齐**（tests/daily_smoke.sh）：STEP 3 watch 前轮询等待首轮 turn 的
  `agent_end` 落 WAL 再连接，被测语义与 legacy 路由一致（断言的帧来自 replay）。
  断言零改动。tests/sudo_env_smoke.sh 的 watch-nopw 与 send 对调（原顺序依赖
  legacy fromSeq 过滤，ACP 全量回放会把 pw turn 的 TurnEnd 误当完成信号），
  事件流断言逐字不变。
- **已收口**（#544，见下方「fix/watch-live-fanout」条目）：ACP server 侧 live fanout
  已实现——legacy turn 事件由 `holder_loop.forward_acp` 同步转发 acp_server（经 hub
  广播给所有已 attach 连接），smoke 侧「等收口再 watch」规避不再必要。

## FIX-OBSERVED — connect 重试与 trace 落盘时机（运行事故 run a1796471943638 驱动）

事故证据：session `session-a1796458346137…`（run `a1796471943638-73652-1`，trace.jsonl +
events.jsonl 在 `~/.ai/runs/a1796471943638-73652-1/`）。两处故障：① 12:09:51Z 已成功
22 次 LLM 调用 + 24 次工具执行的 turn 在第 23 次 `connect()` 失败（3s 连接上限内未完成）
即整 turn 终态 `Error("transport","connect failed")`，无任何重试，UI 层收到
`ai: error: connect failed` + `ai: turn failed: connect failed`；② trace actor 只在
`turn E` flush 且全量覆盖写（`src/deps.ta prod_emit_step`），进程 12:38 中途死亡时
末 turn 的 24 次 llm_call span 全部丢失（trace.jsonl 止于上一 turn），死因无从取证。

### 修复 1：connect 失败整流重试 + 错误文案带原因（R2.9b）

| 向量 ID | 来源类型 | 来源 | 归一化 | 断言 | 向量文件 |
| --- | --- | --- | --- | --- | --- |
| `llm/transport/connect-retry` | 运行事故 + 原源码 | 运行事故 run a1796471943638（12:09:51Z 单次 connect 抖动杀死 4m19s turn）；原版 agent 层 auto-retry `/Users/genius/project/ai/pkg/agent/agent.go` SetAutoRetry + `pkg/agent/llm_retry.go`（瞬态 LLM 错误自动重试，ta 版此前缺失该容错路径）；错误文案锚原版 `pkg/llm/client.go:197-201`（DNS/连接错误可诊断文案）；规则 `docs/modules/02-llm.md` R2.9b | `trim:trailing` | 首次 connect 注入失败（refused 原因文案）→ 整流重试第二次成功：事件序列完整 `start,h,e,l,done` 无 error 终态；connect 恰好 2 次、HTTP 请求只落 1 条（重试发生在请求体写出之前，对端只见 1 次请求） | `tests/vectors/llm/transport/connect-retry.json` |

实现锚点：`modules/llm/client.ta` attempt_request 的 connect 臂改走 `retry("transport",…)`
（connect 失败时尚无任何 delta 发射，与头阶段超时同属可整流范畴）；`modules/llm/providers.ta`
is_retryable 增加 `transport` 类（上限走默认 1 次）；`src/deps.ta connect_reason` 把
`tcp.NetErr`（`ConnErr('dns_error/'refused/'timeout/'error)` / `IoErr(errno)`，vendor
tcp.ta 三段式非阻塞 connect 的可区分失败符号）映射为带 host:port/errno 的具体文案，
替换原先压扁原因的 `"connect failed"`。读/写中途的 transport 错误不变（已有 delta，
不可整流，仍按 R2.9 终态）。UI 双重播报（`_error` + `_turn_end` 带 error）经核对原版
`pkg/protocol/acp.go:732-781` 同构，**不改**（等价行为）；本修复使其尽量不触达用户。

### 修复 2：trace jsonl 逐条 append 持久（R8.5 修订）

| 向量 ID | 来源类型 | 来源 | 归一化 | 断言 | 向量文件 |
| --- | --- | --- | --- | --- | --- |
| `trace/flush-order` | 规格推导（R8.5 修订）+ 运行事故 | `docs/modules/08-trace.md` §5 R8.5（修订后：jsonl 逐条 append、flush 只整体导出 perfetto）；运行事故 run a1796471943638（turn 边界 flush 下进程中途崩溃丢失整个 turn 的 trace） | `replace:ts=quote` | emit 即 `append:trace.jsonl`；flush 只 `write:trace.perfetto.json`；jsonl 最终内容与旧语义逐字节一致；两次 flush 后两文件可解析 | `tests/vectors/trace/flush-order.json` |
| `trace/write-fail` | 原源码 + 规格推导（失败点移位） | 原 `pkg/traceevent/buffer.go:188-219`（写失败可观察、actor 继续接收）；R8.5 修订后失败点在逐条 append：失败行丢弃、无 buffer 重试语义（trace 尽力而为 §6），**偏离原版「buffer 不清空可重试」**——ai6 无 buffer，append 一次失败该行即失；后续 append 不受影响 | `replace:ts=quote` | 首次 append 失败 → `WARN trace append failed` 恰好 1 条；第二次 append 正常；jsonl 只含成功行；两次 flush 照常导出 perfetto | `tests/vectors/trace/write-fail.json` |
| `trace/per-run-isolation` | 规格推导 + 实测（R8.5 修订重录期望） | 同上既有条目（多 run 各自写自己的 trace.jsonl）；调用序列按新语义重录：emit→append、flush→perfetto 整体写 | — | run 隔离不变；`a_calls`/`b_calls` 为 append×emit + write×flush | `tests/vectors/trace/per-run-isolation.json` |
| `trace/cancel-turn-pair` | 用户验收场景 + 规格推导（R8.5 修订重录期望） | 同上既有条目（取消 turn B/E 配平）；调用序列按新语义重录 | — | B/E 配平、reason=cancelled、jsonl 逐字节不变；calls 为 3 append + 1 perfetto write | `tests/vectors/trace/cancel-turn-pair.json` |

机制变更：`modules/trace/actor.ta` 的 `Fs(write)` 扩为 `Fs(write, append)`；Emit/Begin/End
处理时即 append jsonl（失败 WARN 不中断）；`log_text` O(n²) 累积与 flush 全量覆盖写 jsonl
一并移除；flush 只重导出 perfetto（可由 jsonl 重建，崩溃丢失可接受）。flush 触发点
（`src/deps.ta prod_emit_step`，turn E）不变，R8.17 的 flush 时序契约不受影响。

### FIX-OBSERVED 补充（review #458 记录）

1. **compact summary 请求复用 transport 重试**：`modules/context/compact.ta` 的
   `is_retryable` 转发 `providers.is_retryable`，因此 `transport` 类加入后，摘要
   请求遇到流中 EOF/TLS 错误也会重试（attempt < 3，每次新 stream actor、丢弃已
   收到的部分文本）。这是本次改动的**伴生行为变化**而非原版等价推导，登记于此；
   行为安全（无状态破坏）且方向与原版 auto-retry 一致，暂不加测试向量。
2. **trace 逐条 append 的 fsync 代价（已知，未修）**：vendor `lib/file.c file_append`
   为 `O_APPEND + write + fsync + close`，trace 逐事件 append 意味着每个 delta 一次
   fsync（agent loop 在 span_end/flush 回执处同步等待排空）。本次修复只要求
   **进程级**持久（写缓存即够，机器崩溃丢 trace 可接受），fsync 属超供；根因是
   TinyActor 缺非 fsync 的 append 原语，已记 `tinyactor/docs/ux-log.md`，待补
   原语后切换。
3. **connect-retry 向量的盲区（后续项）**：重试耗尽路径（两次 connect 均败 →
   `Error("transport", <原因>)`、无 `done`）与 `connect_reason` 的 dns/timeout/
   errno 分支无向量覆盖；当前文案分支仅 refused 被测。

## hangfix — 健壮性补强：有界同步收口 + 关键 actor 看门狗（偏离登记）

背景：2026-02 生产卡死事故（PID 55423，run `a1796466830494-55423-1`）。agent loop 正常，
unix control.sock → accept_loop → hub → ACP server 链死透；进程 stderr → /dev/null，
崩溃零取证。根因类：hub `write` 同步往返的 `receive { WriteReply }` 无界阻塞——
实际写由 `spawn(write_once)` 执行，对端不读时 VM 重放 `net.write` 永久挂起，
`WriteDone` 永不到达，上游 ACP server actor 永久卡死，后续所有 inbound 堆积。
原版 Go 不存在此类问题（goroutine 泄漏由 runtime 日志暴露，OS 写缓冲天然有界），
故本次全部为 **ai6 有意偏离（健壮性补强）**，不是与原版等价声明：

- **hub / transport 全部同步往返有界化**：每个往返带唯一 tag（`time.now_ms()`，
  超时消耗保证下一次 tag 严格更大）+ timer 兜底超时 + 类型/tag 双守卫选择性 receive。
  调用方在有限时间内必得回执（成功码或 -1），不再可能永久阻塞。涉及
  `modules/transport/hub.ta`（write/read/close/add_conn/removed + 写路径 watch_loop）、
  `src/transport.ta`（send_line/connect/reserve/listen/stop/write_failures/close_all/conn_count）。
- **写路径 watch_loop**：每次写 spawn 看护 actor（monitor write_once + stall 计时器）；
  写 actor 崩溃（DOWN）或对端卡死（超时）都在 `WRITE_STALL_MS`（默认 10s）内回 -1，
  卡死超时另让 hub fail_slot 关闭涉及连接（fd 已不可用，也解除被卡的 write_once）。
  迟到的 WriteDone/Down 因 watch_loop 已退出而自然丢弃，不留泄漏。
- **unix accept_loop 容错**：`hub.add_conn` 有界收口返回 -1 时只关闭该连接并继续
  accept，accept 循环永不永久阻塞、不退出。
- **watchdog 可观测性**：`modules/ctl/watchdog.ta` monitor serve 装配的关键 actor
  （hub / acp-server / unix-acceptor / ctl-server / agent），任何 DOWN（含 normal 退出）
  追加一行到 `<run_dir>/crash.log`（毫秒时间戳前缀，`file.append`）并写 stderr。
  normal 退出也记录：关闭时 acceptor/server 的 normal DOWN 就是 shutdown 时间线证据。
    事故复盘时 crash.log 是最可靠取证点（trace actor 可能先死、stderr 可能被丢弃）。

新向量：`transport/hub-write-stall-bounded`、`ctl/watchdog-crash-log`（来源均为
事故推导，非原版行为）。测试阈值用 `hub.new_with_timeouts` 注入，生产默认值不变。

## W15-fix5 — transport accept_loop 生命周期 + tinyactor fd 关闭唤醒（CI run 47565419853 驱动）

来源：实测（CI run 47565419853 L1 `make test` cli 模块红点 + ubuntu:24.04/arm64
容器复现与 DBG 时间线取证）。属 ai6 transport 生命周期语义与 tinyactor fd 所有权
语义修复，断言零改动（`cli/writer-stop`、`cli/backpressure`、`cli/delivery-failure`
断言逐字未动）。

- **现象**：CI（x86_64 慢 runner）`cli/writer-stop accept: wait timeout` +
  `listen/accept: got false, want true`，`waited_ms=0`（accept 立即失败）；
  容器复现（快机器多轮）另见 `waited_ms≈3000` 形态（backpressure accept fast、
  delivery-failure warn 超时），失败率 ~17%（批量 12 轮 2 败、40 轮 7+ 败）。
- **根因 1（ai6 侧，waited_ms=0 形态）**：`src/transport.ta` `accept_loop` worker
  在 Err 分支「recv_after(0) 无 stop → sleep(5) → send(self TAccept) → 重试
  accept」。controller 的 TStop 已同步 close listener，迟到的 close/重试路径在
  fd 号被下一个 `tcp.listen` 复用后命中**新 listener**：旧 worker 的挂起 accept
  变成僵尸 accepter，把新 transport 的连接抢走（accept_after 侧 backlog 永空，
  waited_ms≈3000）；或旧 fd 上的迟到 close 误关新 listener（accept EBADF →
  `'eof` → Ok(None)，waited_ms=0）。
  **修复**：accept_loop Err 分支删除「sleep(5)+重试」自旋，改为阻塞
  `receive { TAcceptStop -> 0 }` 后退出（stop 语义保证 TAcceptStop 必达；
  worker 不再 close listener——所有权在 controller，双重 close 也是根因 1 的
  一部分，先已删）。
- **根因 2（tinyactor 侧，僵尸 accepter 的机制载体）**：`lib/net.c` `net_close`
  裸 `close(fd)` **不唤醒挂在该 fd 上的 watcher**。挂起中的 accept/read/write
  持有裸 fd 号，close 后 poller 下一轮快照把同一 fd 号重新上 poll 表；fd 号被
  新 open 复用后，旧 sleeper 被**新 socket** 的事件唤醒并在陌生 fd 上成功
  accept（DBG 时间线铁证：`CLOSE pid=65 fd=5` → `LISTEN pid=0 fd=5` →
  `ACCEPT-OK pid=42 lfd=5`，受害者 accept_after rev=0 挂满 3s）。
  **修复**（tinyactor 主树，`src/scheduler.c` + `ta.h` + `lib/net.c`）：
  新增 `vm_close_fd(vm, fd)`——close 前按 poller 同款纪律（wait_lock 下
  state→RUNNING + unregister + wake）唤醒所有 `wait_fd==fd` 的挂起 proc，
  `net_close` 改用之。被唤醒的 syscall 重入即 EBADF → `'eof`/Err，ta 层所有权
  协议（controller close → send TAcceptStop → worker 退出）自然走完。
  read/write 挂起路径同享此保护。
- **验证**：修复后容器 `make test-module M=cli` 连续 **40/40 全 PASS**
  （修复前同环境 ~17% 失败率）；macOS `make test` rc=0（4613 ok）。
- **pin 说明**：tinyactor 改动在工作区（head=fd49675 之上，未 push）；
  `vendor/` 已用本地补丁文件同步构建。push 后按 `6/tinyactor.deps` /
  `tinyactor.lock` 机制更新 pin ref。

## W15-sse-chunked-local — sse/chunked 流式解码模块回移 ai6 项目内

来源类型：原源码（baseline 线 `fd49675` 的 `lib/sse.ta` / `lib/chunked.ta`，经
tinyactor PR #596 / `884e322a18c6` 合入其 stdlib 后按用户决策 revert——tinyactor
主树 `ba19af3`）。测试迁移自同一提交的 `test/basic/sse-lib.ta` / `chunked-lib.ta`，
断言逐字未动（`cmp` 校验），仅 import 改指 ai6 项目内模块。

- **落点**：`modules/llm/wire/sse.ta`、`modules/llm/wire/chunked.ta`（源码一字不改，
  API 形状不变：`SseState/SseFrame/Decoded`、`ChunkState/Decoded` 与
  `state_new/decode/finish/done/error`）。这是 ai6 对 LLM wire 协议的解码层，
  归属 `modules/llm/wire/` 子层；`modules/llm/sse.ta`（事件映射层）与
  `modules/llm/client.ta`（stream actor）经它取帧切分与 chunked 剥离。
- **用户决策（偏离记录）**：标准库只收最通用内容；单项目使用的模块放项目内，
  不进 tinyactor stdlib。此决策取代 ai6 `AGENTS.md` 架构纪律中「SSE 等基础能力
  放在 TinyActor 仓库」的旧口径（该行待主控统一修订）。
- **变异验证过判别力**（tinyactor #596 提交记录）：改坏 `pc && c != '\n'` 分支 /
  丢 `pendingCr` / 把 `run` 的 done 分支改走 size 解析（并撤 decode 入口 guard）
  → 各有新断言变红；还原全绿。跨 chunk（`pendingCr` 跨分片、chunked 半 chunk
  缓冲）与 done 后 decode 两条真覆盖在 ai6 侧测试中原样保留。
- **测试**：`tests/wire_sse_test.ta`（25 checks）、`tests/wire_chunked_test.ta`
  （27 checks），随 `make test` 的 `tests/*_test.ta` glob 自动进门。
- **vendor 说明**：vendor pin 已刷新（`6/tinyactor.lock` sha `c83b30c42e28`，
  deps ref `main`）；该 pin 的 tinyactor `lib/` 已无 sse/chunked（上游 revert
  生效），本回移后 ai6 对这两个模块零 stdlib 依赖，`make build` / `make test`
  直接验证。CI（PR #464 ta-tests job）checkout `main` 后按 lock sha 精确落位。

## 已知开放项（PR #464 review 登记，2026-12-07）

review verdict = patch is correct（3 findings：#3 文档、#2 登记、#1 缓解+登记）。
以下两条为**登记不修复**的已知开放项，后续另立任务处理。

### accept_loop 瞬态 Err 静默（finding #1，medium）

`src/transport.ta` `accept_loop` 的 `tcp.accept` Err 分支：`lib/net.ta` 的
`net_accept` 把非 EAGAIN 的 errno 全归 `Err(IoErr(errno))`，与 stop 关闭唤醒的
EBADF **不可区分**。fd 耗尽（EMFILE）/ECONNABORTED 等瞬态错误发生时，worker
会误判为 stop 唤醒静默退出（阻塞等 TAcceptStop，stop 不来则 worker 永久失聪），
且此前无任何日志可取证。

- **已做（最小缓解，控制流不变）**：Err 分支补一行 stderr 可观测
  （`ai: transport accept error (errno N)`，格式对齐 `src/main.ta` 的
  `ai: ` 前缀与 `src/deps.ta` 的 `errno N` 风格；Err 变体解构
  `tcp.IoErr(n)` 取 errno 线索）。行为上仍只对 TAcceptStop 唤醒退出。
- **完整修复（另立任务）**：需 tinyactor 侧 errno 语义透传（如
  accept-after-stop 的 EBADF 显式通道或 errno 白名单），ai6 侧才能安全区分
  「stop 唤醒」与「瞬态错误 + 可选重试」。

### MirrorSink 结构性竞态（finding #2，low）

`src/main.ta` `acp_event_mirror_loop`：`cur`（当前 acp_server sink pid）跨
turn 共享、可被 `MirrorSink(sink)` 随时重定。若在旧 turn 事件仍在途时重定
sink，在途事件会按重定后的 `cur` 转发，可能落错连接。当前每 serve 只有单个
sink、重定仅发生在连接重建时序下，**巧合不可触发**；后续若引入每连接独立
sink / 并发多连接，该结构性竞态会被踩。

- **登记不修复**：现有装配下无触发路径；改动方向（per-connection sink +
  事件代际标记）与 transport/acp 连接生命周期重构耦合，另立任务。

## #470：skill progressive disclosure 生产接线

| 向量ID | 来源类型 | 来源 | 归一化规则 | 对应向量文件 | 备注 |
| --- | --- | --- | --- | --- | --- |
| `deps/skill-progressive-wiring` | 原源码 + 有意补齐 | `/Users/genius/project/ai/pkg/app/rpc_setup.go:438-470`（`NewFindSkillTool(..., stats)` 与装配期 decay）、`pkg/skill/formatter.go:148-176`（omitted footer）、`pkg/skill/stats.go:105-126`（session 衰减）；W5-D16 延后项的 #470 解除 | 无（假 StatsIo 逐调用/逐字节比较） | `tests/vectors/deps/skill-progressive-wiring.json`；`tests/deps_test.ta#progressive_wiring_vector` | ①装配层把真实 stats 注入 `find_skill` runner：命中 skill 后 `load→record_returned→save(temp+rename)`，断言 Count=1、LastUsed=注入时钟；②`Selection.omitted` 不再丢弃，按分数降序拼 `*Additional skills are available via \`find_skill\`. Try names: ….*`，断言 12 选 10 后 omitted=skill-k/skill-l 且 shown 记账落盘；③装配期 `decay_session`：有 entries 时 step+1 落盘，空 entries 只返回内存 step+1、零写。**非等价**：ai6 用装配期注入的 `find_skill` runner 覆写 registry 条目（不新增 `ExecCtx` 字段），原版在 `NewFindSkillTool` 构造时持有 stats；`clock` 为注入函数而非 `time.Now`，只比较先后。 |
## #469 — ai6 trace 等价性缺口修复（2026-12-08）

| 向量ID | 来源类型 | 来源锚点 | 归一化 | 向量文件 | 备注 |
|---|---|---|---|---|---|
| `agent/llm-request-trace-oversize` | 原源码 + 用户 issue | `/Users/genius/project/ai/pkg/llm/client.go:157-163`（原版字段 `json`/`bytes`，逐字全存、无截断）；issue #469 问题 1 的回退决定（见 08-trace.md R8.13 修订）；TinyActor `lib/str.c` 字节口径 | `drop:ts`, `sort:fields` | `tests/vectors/agent/llm-request-trace-oversize.json` | 截断口径为 §6 事件级：单事件 fields 序列化 >1MB 才截断到 10000 + `truncated:true`；本向量 fields 总量 <1MB，故 22KB 级 `json` 逐字保留（实测 json-bytes=24199、`truncated=false`），`actor_pid` 保留为 ai6 扩展。 |

### 问题 2 — 工具事件形状对齐

- 来源：issue #469 问题 2；原版 `pkg/agent/tool_exec.go:88/111/147/177/248/261`
  （`tool_start`/`tool_end` 的 I 事件与 `tool_execution` B/E span）、
  `pkg/traceevent/config.go:252-255`（`tool_call_delta` 默认关闭）。
- 生产行为：`tool_start` 带完整参数 JSON 字符串（`args`/`tool`/`tool_call_id`）；
  `tool_execution` 改回 B/E，B fields `raw_name`/`tool`/`tool_call_id`，E fields
  追加 `duration_ms`/`error`（失败另加 `error_message`）；`tool_end` 带
  `duration_ms`/`error`/`raw_name`/`tool`/`tool_call_id`；`tool_call_delta` 保留 selector
  但默认关闭；取消路径在 `tool.cancel X` 后补 `tool_execution E`
  （`error:true`、`error_message:cancelled`），保持 B/E 配平。
- 覆盖向量：`agent/trace-event-catalog`（事件序、category、`tool_start_fields`/
  `tool_end_fields` 与 B/E phase）、`agent/r5c-tool-shape`（成功/失败 `tool_execution`
  B/E fields 逐键相等）、`deps/trace-events-settings`（默认启用集）。规则见
  `docs/modules/08-trace.md` R8.10/R8.16。

### 问题 3 — prompt 层事件

- 来源：issue #469 问题 3；原版 `pkg/agent/agent.go:233-239`
  （`prompt` span + `event_loop` child span、`message` field 与 `turn_count`）、
  `:277`（sink 事件镜像 `I/event`）。
- 生产行为：一次 prompt 发 `prompt B/E`、`agent_start/agent_end I`、
  `event_loop B/E`（`turn_count`）、`message_start/message_end I`（`role`/
  `stop_reason`）；三层 spanId 各由 `new_id` 分配，`parentSpanId` 串成
  `prompt→agent_start→event_loop`；三层 E 在本 turn 的 `turn E` 之后、prompt
  收尾时发出（对齐原版 `defer span.End()`）；jsonl 逐条落盘，perfetto
  要等下一次 flush 才包含末 prompt 的尾部事件（R8.22 登记，文件切分另案）。
- 覆盖向量：`agent/trace-event-catalog`（`prompt_fields`/`agent_start_fields`/
  `agent_end_fields`/`event_loop_fields`/`message_fields` 与完整事件序）及重钉的
  6 个 scenarios 向量。规则见 `docs/modules/06-agent.md` R6.23 与
  `docs/modules/08-trace.md` R8.16。

### 问题 4 — `llm_call` E fields 等价性核对（只登记，不改 emit）

- 来源：issue #469 问题 4；原版 `pkg/agent/llm_stream.go:188-240`
  （`ChunkDone` E fields）、`pkg/agent/llm_prefix_cache.go:27-33`（仅 miss 发
  `llm_prefix_cache_check`，命中留在 `llm_call` fields）、
  `pkg/traceevent/types.go:144`（`Span.End` = B fields + `duration_ms`）。
- 核对结论：ai6 的「仅 miss emit prefix cache check」与原版一致，不是 bug；
  `llm_call E` 仍有字段缺口（原版 `stop_reason`/`attempt`/`first_token_ms`/
  `*_tokens_per_sec`/`prompt_ms`/`prompt_processed_tokens`/`prompt_tokens_per_second`/
  `prefix_diverge_index`，ai6 主要只有 `input_tokens`/`output_tokens`/
  `total_tokens`/`duration_ms`/`cache_read`/`prefix_cache_hit`/
  `prefix_cache_reason`）。本次只登记缺口，不改 emit 时机或补字段，另案排期。
  规则登记见 `docs/modules/08-trace.md` R8.21。
  附带登记：`prompt E.error` / `agent_end.error` 仅取 `reason=="error"`，未把工具失败或
  `types.Error` 折入原版 `hadError`；这是既有行为，不在 #469 范围内。

### 不在本次范围

- issue #469 问题 5 的 trace 文件按 prompt 切分 / 4MB 轮转 / `pid-sess.N`
  命名，以及用户后续问题 4，均不实施；ai6 继续保持单一 `trace.jsonl` +
  flush 导出 `trace.perfetto.json` 的现有契约（R8.5/R8.22）。
- issue #472（trace actor events 无界增长 / heap 耗尽）完全不处理。

## R8.23 — trace actor 有界化（issue #472 根治）

- 来源：issue #472（trace actor 内存 events 列表无界累积 29,965 事件 → 62MB 触顶）；
  设计讨论定稿：jsonl 自 R8.5 起已是每事件即落盘，内存 events 列表是磁盘数据的
  冗余副本，整个砍掉。
- **有意偏离（perfetto 产物格式）**：原版 `perfetto.go` 输出整体
  `{"traceEvents":[...],"displayTimeUnit":"ms"}` JSON 文档且 flush 全量覆盖写；
  ai6 改为 **append-only 的 Chrome trace events jsonl 流**（每行一个事件对象，
  无外层包裹，`displayTimeUnit` 不再输出）。理由：flush 改为从 jsonl 上次转换
  偏移起的增量转换 + append，O(新增事件) 而非 O(全量)；内存态只剩未闭合 span
  记账与转换偏移量（占用 = 未闭合 span 数，与 session 事件总量无关）。
  Perfetto UI 对逐行 JSON trace 原生兼容；B/E 跨段匹配按 (name, tid, spanId)，
  与包裹格式一致。**代价**：jsonl append 失败的事件不再进入 perfetto
  （write-fail 向量相应改为从 jsonl 再生的视角，perfetto 保真度 = jsonl 保真度）。
- **spans prune 语义等价性**：spans dict 只保留未闭合集合，End 即 `dict.remove`；
  double-end 重复 End 走 None 分支丢弃，与旧 `ended != 0` 分支行为一致；
  prune 后晚到子 span 的 `valid_parent` 降级挂根（perfetto 格式容忍孤儿事件）。
  新向量 `trace/span-prune` 钉死这三条语义。
- 涉及向量（expect 字节按新格式重生成，非改弱断言；结构断言 names/phases/ts/
  args 不变）：`trace/perfetto-shape`、`trace/counter`、`trace/phase-x`、
  `trace/deterministic`、`trace/flush-order`、`trace/per-run-isolation`、
  `trace/write-fail`、`trace/perfetto-fields`、`trace/oversize-field`；
  新增 `trace/span-prune`。

## R6.24 — 压缩失败且 context 超硬阈值时明确终止 turn

- 来源：issue #472 复盘遗留项 3（「compact-llm-failed 后 context 无法压缩，应触发
  更早/更激进的策略或明确终止，而不是带着 100k+ tokens 继续循环」）。run
  a1796710384673：`pre_llm_threshold` Force 压缩失败后继续 `llm_call`，input tokens
  从 79,381 涨到 103,872 直至 actor heap 触顶。
- **有意偏离 R5.9（局部）**：R5.9 原语义「压缩失败 → 内存 no-op、turn 继续」在
  context 仍 ≥ 硬阈值时不再适用。理由：压缩是阻止 context 无界增长的唯一机制，
  tokens ≥ 硬阈值意味着每次 LLM 请求前都会 Force 重压再失败（`try_summary` 内部
  已退避重试 3 次，走到 `compact-llm-failed` 时 LLM 已连败 3 次），继续循环只会
  重复失败并让 context 单调增长。低于硬阈值时保留 R5.9 no-op 语义不变（Ask 路径
  用户已通过 Error 事件知情）。
- 行为：失败分支内重新 `decide(tokens, 0)`，仍为 Force 则发
  `Error("compact-llm-failed", "context still over hard limit after failed
  compaction")` 并走 `error_result`（turn 终止，reason=error）；否则维持原
  「check 归零 + send_request 继续」。session WAL 完好，人工 `/compact` 或 LLM
  恢复后可继续。
- 实现层：`modules/agent/loop.ta` 失败分支一个条件（用户应用层）；不改
  context 模块、编译器、VM。
- 新向量 `agent/compaction-fail-hard`：decide_script=[none,force,force]、
  budget hard=1000、注入恒失败的 ctx_compact，断言恰好 1 次 llm 请求、
  `Error` 事件、唯一 `TurnEnd(error)`；既有的 `agent/compaction#failure`
  向量（decide 脚本耗尽 → none）继续钉「低于硬阈值 turn 继续」的 R5.9 语义。

## R8.24 — perfetto 产物必须是 {"traceEvents":[...]} 包装（修正 R8.23 的格式偏离）

- 来源：用户手动验证（ui.perfetto.dev 打开 `trace.perfetto.json`）发现 Empty
  workspace、Duration 0s。干净浏览器会话对照实验（同一批事件两种形态，同一
  trace_processor 引擎）：NDJSON（R8.23 的产物形态）→ 引擎 0 事件；包成
  `{"traceEvents":[...]}` → 正常渲染。结论：trace_processor 的 JSON importer
  只认 JSON 数组或 `{"traceEvents"}` 包装，**不认一行一事件的 NDJSON，且静默
  丢弃**（无报错、Duration 0s）。R8.23 有意偏离时声称「Perfetto UI 对逐行 JSON
  原生兼容」是错误的，该声称已在 docs R8.6 修正。
- **修正（部分回退 R8.23 的偏离）**：产物恢复为与原版 `perfetto.go` 同构的
  `{"traceEvents":[...]}` 包装；`flush` 改为从 jsonl SSOT 全量重建（write 截断
  写头 → 分块流式转换 append → 补 `]}`），内存峰值 ≤ 块大小 + 最长行（保持
  R8.23 的有界内存承诺），任意 flush 点产物均合法、可直接拖入 ui.perfetto.dev。
  不走「增量 append + 定位重写尾巴」：Fs 原语只有 write/append/read_range，
  定位写要动 VM 层（分层原则禁止），全量重建同时删掉了 convOff 偏移量状态
  （净简化）。代价：写放大 O(n)/flush（jsonl 由事件逐条 append 保持 append-only）。
  向量：`trace/perfetto-shape`（字节级钉死包装格式）、`trace/flush-order`
  （重建写序：write + append×2 每次 flush）。

## R8.25 — delta trace 相位 C→I + 截断口径回退到 §6 事件级 1MB（修复 Perfetto 2240 个 json_parser_failure 与 llm_request_json 被截断）

- 来源：用户验收 bug 报告，run `a1796829333808-58064-1`（`ai run6` → ai6 后端）：
  ① `trace.perfetto.json` 导入 ui.perfetto.dev 报 2240 个 trace errors，全部
  `json_parser_failure`；② `llm_request_json` 的 `json` 字段被截断（bytes=22078，
  json 仅 9934 字符，六条全部如此）。
- **归因 ①**：2274 条 delta 事件（thinking_delta 1303 + text_delta 971）全部是
  `C`（counter）相位且 args 带字符串 `delta`。Chrome Trace Event 的 counter 事件
  要求 args 全为数字，Perfetto importer 对带字符串 args 的 C 事件逐条计
  `json_parser_failure`。相位锚点核对原版：`pkg/agent/llm_stream.go:149/167/186`
  的 delta trace 经 `traceevent.Log` 发出，恒为 `PhaseInstant`（`pkg/traceevent/
  trace.go:27`）——`C` 是 ai6 自有偏离（W11-3b E3 引入）。**修正：delta 三兄弟
  相位 C→I**，fields 不变（chars+delta / content_index+tool_call_id+tool_name）。
- **归因 ②**：`normalize_fields` 旧口径「任一字符串字段 >10000 字节即截断到
  10000 + truncated:true」（#469），把 22KB 的 `llm_request_json` 请求体截掉了。
  设计 §6 的边界一直是「单条事件 >1MB 才截断」，且原版 `pkg/llm/client.go:
  157-163` 对 jsonBody 逐字全存、无任何截断——#469 口径既违背 §6 又违背原版。
  **修正：截断触发改为事件级**——fields 序列化字节 >1048576 才把超长字符串剪到
  10000 并加 `truncated:true`，否则逐字保存（types.ta `max_event_bytes`）。
- 向量：`trace/counter`（phases C→I 重钉，期望字节补 `"s":"t"`）、
  `trace/oversize-field`（输入 20000→1100000 字符，触发事件级口径；截后输出
  与旧期望逐字节相同，jsonl_hash 不变）、`trace/field-verbatim`（新增：22000
  字符事件 <1MB，字段逐字保留、无 truncated）、`agent/llm-request-trace-
  oversize`（原为孤儿向量，未接测试调度；本次接入 run_vector 并把期望重钉为
  `bytes>10000|json-bytes=24199|truncated=false`——12000 字节 system 的请求体
  全量 24199 字节逐字保存）。
- 测试基建：`tests/trace_test.ta` 的 `repeat_text` 由 fold 逐字符拼接（O(n²)，
  1MB 输入跑不完）改为倍增拼接。

| `deps/session-ai-cwd` | 原源码/原版锚点 | 原版 `pkg/app/rpc_session_handlers.go:394`（`AIWorkingDir: app.ws.GetCWD()`）、`pkg/tools/workspace.go:36`（`GetCWD` 返回当前 cwd）、`pkg/app/render.go:226`（逐字渲染）；对照 ai6 `src/deps.ta#command_deps` 旧值硬编码 `home` | 无 | `tests/vectors/deps/session-ai-cwd.json`；`tests/deps_test.ta#session_ai_cwd_vector` | `/session` 的 `ai-cwd` 取当前工作目录（原版语义，随 `/resume`、`change_workspace` 变化），不是 HOME；生产装配把已有 `meta_cwd` cell 的 getter 注入 `command_deps`，不引入新状态源。向量断言初始 cwd 与 cell 更新后的 cwd 两次都逐字命中。 |


## R8.26 — perfetto 分段导出（消除 flush 的 O(n) 写放大）

- 来源：规格推导（`docs/modules/08-trace.md` §4/§5：flush 后产物立即可读、jsonl 为 SSOT）+ 设计推导（R8.24 每次 flush 全量重建，写放大 O(n)/flush；按 turn 边界触发时文件与耗时随 run 历史线性增长）。
- **修正**：perfetto 从单文件全量重建改为有界分段：`trace.perfetto.json` 保留为第 0 段，第 n 段写 `trace.perfetto.part-<n>.json`，每段是独立合法的 `{"traceEvents":[...]}`。`trace.perfetto.state` 存 `<段起点字节> <段号>`，仅在切段时写；flush 从段起点流式读到 EOF，整体重写当前段（单段整体 write，不再 append 尾巴），单次读/写 ≤ 段阈值 + 一行。小 run 不切段，字节输出与 R8.24 相同（写序由 write+append×N 变为单次 write）。
- **崩溃恢复**：state 指向当前段起点，重启后从该偏移重放当前段并整体重写；跨段边界的事件不会被跳过（段起点而非 jsonl 总长作游标），历史段只读不改。非 serve 启动截断 jsonl 时同步清空 state。
- **不在范围**：不改 tinyactor 上游 Fs 原语（无 write_at）；段选择只在行边界，不做字节级重写。

| 向量 ID | 来源类型 | 来源 | 归一化 | 断言 | 向量文件 |
| --- | --- | --- | --- | --- | --- |
| `trace/segment-rotation` | 规格推导 | `docs/modules/08-trace.md` R8.5（flush 立即可读）、R8.26（阈值切段、state 游标、part 命名） | 无 | 3 条事件、阈值 200 字节 → 第 2 条触发切段；写序 append×3 + part0 + part1 + state；两段 perfetto 字节与 state `290 1` 逐字节钉死 | `tests/vectors/trace/segment-rotation.json` |
| `trace/segment-restart` | 设计推导 | R8.26 的 state 重放语义（jsonl 为 SSOT，当前段可重写，历史段不可变） | 无 | 同一 fake 上连续启动 3 个 actor 模拟重启：第 1 个切段，第 2/3 个按 state 重写 part-1；写序、jsonl、part0/part1 与 state 全字节钉死 | `tests/vectors/trace/segment-restart.json` |

## R8.27 — acpSocket 只在 UDS listen 成功后登记（修 send --wait unknown sessionId）

- 来源：实测复现（生产 bug，2026-02-19）：同 id 起两个 serve 时，后启动者 UDS
  `unix.listen` 报 `in_use`（活实例占用；kill -9 残留的 stale 文件已由
  `transport/unix-stale-rebind` 自愈，不在本条范围），但 serve 装配在 listen 之前
  就无条件把 `acpSocket` 写进 run.json。`send --wait` 的路由探针因此命中
  **前一个实例**的 ACP server，prompt 携带本实例的 session id →
  `error: session/prompt failed: unknown sessionId`（exit 1）。
- **修正**：登记时序从「listen 前无条件写」改为「listen Ok 后补记」——
  `serve`：`real_serve_started` 的 `record_acp_socket` 移入 `serve_acp_socket`
  的 Ok 分支；`ai acp`：`register_acp_run` 不再带 socket 参数登记，
  由 `acp_register_and_listen` 在 listen Ok 后补记。listen 失败（in_use /
  sun_path 超限）时 run.json 保持 `acpSocket:""`，路由探针失败自动落回
  legacy TCP，与既有语义「只放弃 UDS 入口；legacy loopback 与 agent loop
  照常跑」（serve.ta 头注释）一致；`ai ls` 的 ` acp`/` legacy` 标记随之正确。
- **不在范围**：不改 `unix.listen` 的 stale rebind / in_use 语义；不处理
  同 id 双 serve 互踩 registry 的更广问题（历史行为，另行裁定）。

| 向量 ID | 来源类型 | 来源 | 归一化 | 断言 | 向量文件 |
| --- | --- | --- | --- | --- | --- |
| `ctl/acp-socket-gated` | 实测复现 | 同上生产 bug；`transport/unix-live-in-use` 证明 in_use 仅活实例触发 | `replace:HOME` | `register_acp_run`（listen 前）后 run.json `acpSocket==""`；`record_acp_socket`（listen Ok 补记）后逐字等于 UDS 路径 | `tests/vectors/ctl/acp-socket-gated.json`；`tests/ctl_test.ta#run_acp_socket_gated` |

## F-GS7-3 — `ai ls` 单次解析化（6200+ 历史 run 下 2.15s → 1.4s 的第一步）

- 来源：实测归因（2026-12-11，生产 HOME ~6246 个 run 目录）。`ai ls` 默认模式
  2.15s vs 原版 Go 0.25s。旧实现的成本形状：`registry.load` 的 scan 已对全部
  run.json 各 parse 一次（~790ms），但只保留 (id, status, pid, pid_start_time)；
  `ls.row_of` 为取 started_at/name/cwd **对全部 6188 条再次 read+parse**
  （又一个 ~790ms），`running` 可见性过滤发生在二次解析之后——绝大多数永不
  展示的行也付了全价。
- **修正**：`fields_from_dir` 的 RawRun 扩为 (id, status, pid, pid_start_time,
  started_at, name, cwd)，scan 一次 parse 全带走；`registry.load_raw` 返回
  写穿后的 RawRun 列表（reconcile 语义与 `load` 完全一致，含 dead-running
  写穿 failed）；`ls.run_view` 先过滤可见行再组装 LsRow，`row_of` 只补 running
  行的 events.jsonl 尾窗。`--json` 的 pid/pid_start_time 由 RawRun 直接派生，
  不再保留整棵 meta Json 树。
- **行为面不变**：表格/JSON 输出与改前逐字节一致（同机 6055 行 diff 0 差异，
  仅 age 分钟级漂移）；`ls_output_test` 13 项全绿（fixture 断言零写穿不变）。
- **已知边界**：`--json` 的 `finished_at` 字段旧实现从 meta 读取（本机 run.json
  从不落该字段，恒 0）；新实现恒写 0——展示面等价，若未来 run.json 开始落
  finished_at，此字段需要重新接线。
- **不在范围**：探活 fork 合并、deps 轻量化（见后续小节）；TA json 解析器
  本身的 ~100µs/文件成本（TinyActor 标准库议题）。

## F-GS7-4/5 — `ai ls` 探活合并 + 轻量 deps（1.4s → 0.98s）

### F-GS7-4 探活合并（registry.ta）

- 来源：实测归因（2026-12-11）。TA 无进程内 signal 原语，旧路径对每个
  running 条目 fork 2 次：`/bin/sh -c 'kill -0'`（探活）+ `/usr/bin/env
  LC_TIME=C ps -o lstart=`（取 pid_start_time）。同机 7 个存活 run = 14 次
  fork ~450ms；原版 Go 用进程内 `proc.Signal(syscall.Signal(0))`（0 fork）
  + 仅在 kill-0 通过后 fork 一次 ps，~200ms。
- **修正**：`ps -o lstart=` 对死 PID 必然失败（非零退出 → `ps_line_epoch`
  回 0）——一次 ps 同时完成探活 + 取启动时间。裁决：`current <= 0` 或
  `|recorded - current| > 1` ⇒ dead/reused，等价旧 `(kill-0 ok) && (|Δt|<=1)`。
  旧 run.json 无 `pid_start_time`（recorded = -1）保持 `CtlOps.alive` 退化
  分支（原版 kill-0-only 口径）。`pid_reused_vals` 内联删除。
- **行为面不变**：真机三分支验证——死 PID 写穿 failed、PID 复用（recorded
  漂移 >1s）写穿 failed、存活且时间匹配保持 running；`ls-pid-failed-w31` /
  `ls-pid-reuse-w31` / `ls-scan-six-w31` 向量全绿。

### F-GS7-5 ls 轻量装配（src/deps.ta `build_ls`）

- 来源：实测归因（同日）。`real_ls` 走全量 `deps.build()`，ls 只消费
  `CtlDeps` 的 home/fs/now_sec/pid_start_time/output/ops.alive，却付出
  `git rev-parse` ×2（build_common A2 + RecomputeSpec 的 `session_root`）、
  `/usr/bin/env`、~20 个 actor spawn、tool registry、skill-stats decay
  ~150–200ms。
- **修正**：`build_ls()` 只装配 ls 消费的字段，不读 config、不起 actor、
  不跑 git/env 子进程。
- **stderr 噪声同根修复**：非 git cwd 下 `git rev-parse` 的「致命错误：
  不是 git 仓库」两行经 TA `process.run` 的 inherited stderr（vendor
  `process.c:50`）直落终端；ls 不再跑 git 后消失（`/tmp/nogit` 实测
  stderr 0 行）。全量装配路径（serve/send/watch/acp/history）仍会跑 git，
  噪声根治需要 `process.run` 提供 stderr 捕获/丢弃——TinyActor 标准库
  议题，不在本条范围。
- **不在范围**：TA json 解析 ~100µs/文件的解析器成本；`process.run`
  stderr 原语。二者均属 tinyactor 标准库。

| 向量 ID | 来源类型 | 来源 | 归一化 | 断言 | 向量文件 |
| --- | --- | --- | --- | --- | --- |
| `ctl/ls-output-parity` | 实测（回归确认） | 改后同机实测：默认/`--all` 表格行数与逐字段（id/status/name/age 除外）与改前 diff 0；`--json` 与现行 Go 二进制（`/Users/genius/go/bin/ai`，12-08 构建）9 个存活 run 逐字段 0 差异 | `drop:age`, `trim:trailing` | `tests/vectors/ctl/ls-output-parity.json`；`tests/ls_output_test.ta#main` | 13 项全绿；真机 dead/reused/alive 三分支写穿行为与改前一致 |

## fix/ai6-transport-error-handling — 头阶段传输错误整流重试 + 错误终态落 WAL

背景：运行事故 run `a1797074491309-66686-1`。zai/glm-5.3-flash 网关自 19:42:10Z 起
对 ~213KB 请求体确定性掐 TLS（头阶段非超时读错误，errno 100 EPROTO），同 turn 连续
三次失败（213043/213107/213150 字节）后整个 turn 以 error 终态。事故暴露两处缺陷：

### 修复 1：read_head 非超时读错误整流重试（R2.9b 延伸）

| 向量 ID | 来源类型 | 来源 | 归一化 | 断言 | 向量文件 |
| --- | --- | --- | --- | --- | --- |
| `llm/transport/head-reset-retry` | 运行事故 + 原源码 | 运行事故 run `a1797074491309-66686-1`（头阶段非超时读错误直接终止 turn）；对齐 connect 失败的既有整流重试路径（`llm/transport/connect-retry` 同批登记）；规则 `docs/modules/02-llm.md` R2.9b | `trim:trailing` | fake `reset` 模式（读完请求即断开，不写任何字节）→ 客户端 `read_head` 得 EOF（非超时）→ 整流重试第二次成功：事件序列完整 `start,h,e,l,done` 无 error 终态；connect 恰 2 次、HTTP 请求落 2 条（首连接的请求已被对端读取） | `tests/vectors/llm/transport/head-reset-retry.json` |
| `llm/transport/body-eof-retry` | 运行事故 + 原源码 | 同族事故窗口：响应头已写、body 未开始的 EOF/连接重置（新 run `a1797162935861-51365-1` trace 实证 `socket read failed (errno 100)`）；此刻零 delta，整流重试不产生重复输出，与 connect/头阶段同理；规则 `docs/modules/02-llm.md` R2.9b | `trim:trailing` | fake `body-eof` 模式（写完 `sse_head()` 即断开）→ 客户端 `sse_loop`/`end_body` 得 EOF（非超时、零 delta）→ 整流重试第二次成功：事件序列完整 `start,h,e,l,done` 无 error 终态；connect 恰 2 次、HTTP 请求落 2 条 | `tests/vectors/llm/transport/body-eof-retry.json` |
| `llm/transport/body-eof-retry-exhausted` | 设计推导 + 原源码 | 重试耗尽终态：transport 上限 1（`providers.max_retries`），两次 `body-eof` 后以 `Error("transport", "unexpected eof")` 终止；对齐原版 auto-retry 耗尽后返回 last error（`pkg/agent/llm_retry.go`）；规则 `docs/modules/02-llm.md` R2.9b | `trim:trailing` | modes `[body-eof, body-eof]` → 恰 2 条 HTTP 请求、connect 2 次；事件 `start, error:transport`；`starts=1, terminals=1, has_done=false`（Start 每 stream 一次，重试不重发） | `tests/vectors/llm/transport/body-eof-retry-exhausted.json` |
| `llm/transport/body-silent-timeout-retry` | 设计推导 + 原源码 | R2.9b × R2.11 边界：body 阶段（响应头已写、SSE 帧未开始）读超时同样零 delta，按 R2.9b 整流重试一次；已有 delta 的流中超时才按 R2.11 终态不重试；对齐原版 auto-retry 超时也重试（`pkg/agent/llm_retry.go`）；规则 `docs/modules/02-llm.md` R2.11 | `trim:trailing` | fake `body-silent` 模式（写完 `sse_head()` 后沉默）→ `chunkTimeoutMs=300` 读超时（零 delta）→ 整流重试第二次成功：事件序列完整 `start,h,e,l,done` 无 error 终态；恰 2 条 HTTP 请求 | `tests/vectors/llm/transport/body-silent-timeout-retry.json` |

实现锚点：`modules/llm/client.ta` 三处零 delta 读错误臂统一走 `retry(...)`——
attempt_request 的 read_head 错误臂（#505，头阶段）、sse_loop 的读错误/未知结果臂、
end_body 的提前 EOF/chunked 错误臂（本批，body 阶段）。sse_loop 链路穿入
`req`/`attempt`/`emitted`（feed_sse/decode_sse/finish_sse 逐帧累积「本 attempt 是否
已发射过事件」，经 Step/BodyStep/Finished 携带），`emitted == true`（已有 delta）
仍按 R2.11 终态不重试；重试上限走 `max_retries("transport")`
默认 1。fake_llm 新增 `reset` 脚本模式（`tests/fake_llm.ta` stream_one）。

**语义边界**：已有 delta 的流中（终端帧之前）读错误/读超时仍不重试（`sse_loop` 保持
Error 终态）——整流重试会重复输出；零 delta 覆盖头阶段（`reset`）与 body 阶段
（`body-eof` / `body-silent`）。

### 修复 2：错误终态 assistant 消息携带失败说明并落 WAL（R4.12 延伸）

| 向量 ID | 来源类型 | 来源 | 归一化 | 断言 | 向量文件 |
| --- | --- | --- | --- | --- | --- |
| `scenarios/transport-error-wal` | 运行事故 + 原源码 | 运行事故 run `a1797074491309-66686-1`（三次失败在 session WAL 完全不可见，seq 直接跳过）；对齐原版 `pkg/agent/messages.go` `sanitizeMessageForNonSuccessStopReason`（非成功终止的 assistant 消息必须携带失败说明，UI 与 session 持久化双通道）；规则 `docs/modules/04-session.md` R4.12 | `drop:ts`, `sort:fields`, `loopback-port`, `fixed:apiKey`, `inline:sse` | 两次 `reset` 耗尽 transport 重试 → `TurnEnd(error)`；WAL 恰两条：`user|trigger transport error||` + `assistant|unexpected eof before head [phase=head attempt=2/2 type=transport provider=fake model=fake-model api=openai-completions url=http://127.0.0.1:<PORT>/chat/completions]||`（stopReason=stop）；事件同文本 + `\|transport` 栈；**issue #514 起同一文本必须同时出现在 ACP 面**（`acp_error_details`：`_error` 的 `_meta.error` 与 `_turn_end` 的 `_meta.error`，按 `modules/acp/server.ta` 的 `adapt_event`/`emit_turn_end` 同路径映射）；`<PORT>` 由向量 normalize 的 `loopback-port` 在断言面掩码（`tests/scenarios_test.ta mask_port`）；llm_calls=2 | `tests/vectors/scenarios/transport-error-wal.json` |

实现锚点：`modules/agent/loop.ta` `error_result(st)` → `error_result(st, message)`：
assistant 消息携带错误文本、进 `st_messages`（下一 turn LLM 上下文可见，对齐原版
TurnEnd 无论成败都 AddMessage）并经 `append_wal` 落一条 assistant 行。三个调用点
（consume 的 `llm.Error` 臂、`recover_context` 外层拒绝臂、压缩失败 Force 臂）同步
传入各自 message。外层 InnerDone 对 reason="error" 的既有处理（TurnEnd 镜像、
`os_idle(result_messages)`）不变，WAL seq 由内层 `append_wal` 递增后经
`result_seq` 带出。

**与原版的偏离（登记）**：原版 sanitize 写入的是按 stopReason 查表的通用文案
（如 "[Error] The request failed. Please try again."）；ai6 的错误在 transport 层
已带具体原因（EOF/errno/dns，见 `connect_reason`），故 WAL 行直接落具体错误文本
而非通用文案——事故取证价值更高，且与 live `Error` 事件文本一致。流中错误时
`st_text` 已有部分输出（用户已见）：对齐原版 sanitize 的「保留部分文本、仅空时
替代」语义，WAL 行落部分文本而非错误说明（live Error 事件仍带原因，不丢失）。
stopReason 落
`stop`（`append_wal_payload` 的 assistant 无 calls 分支），非原版的 `error`——
沿用外层 max_turns 分支既有的 WAL 行形状（"max turns reached" 文本行 stopReason
同为 stop），不为此扩 WAL 格式。**【2026-12-22 更新：本段 stopReason=stop 的决定
已被 run 2d9bd5 推翻】**——stop 是成功标记，回放侧无法区分失败 turn 与干净完成；
现在失败终态走 `append_wal_error`：stopReason=`error`、失败说明作为追加文本块
保留（不再丢弃），见文末 `fix/ta-dogfood-provider-resilience` 一节。

场景测试基建：`tests/scenarios_test.ta` `make_scripts` 增加 `sse_modes`（与
`sse_bodies` 一一对应，缺省仍 "json"），复用 fake_llm 的 `reset` 模式。

既有向量期望同步（非凑绿，行为即本修复目标）：`agent/llm-error`、
`agent/compaction-fail-hard`、`agent/llm-response-json`、
`agent/context-limit-recovery`（recover-fail / ordinary-error 两案）的
`wal_messages`/`wal_details`/`wal_types` 补上 error 终态新增的 assistant 行——
旧行为（错误在 WAL 不可见）正是本修复要消除的缺陷。

## R8.28 — LLM 流错误路径补 `llm_call E` span（消除断头 B span，提升错误可调试性）

锚点：原版 `pkg/agent/llm_stream.go` ChunkError 臂的 `llmSpan.AddField`（错误原因
/ 错误类型进 llm span），以及 `llm_retry.go` 的 `llm_retry_exhausted` traceevent。
ai6 此前只有 `finish()`（正常路径）发 `llm_call E`，错误 turn 的 trace 只剩 B——
本次事故（`socket read failed (errno 100)`）定位时无法从 trace 看到错误落在哪次
LLM 调用、错误是什么、耗时多少，正是该缺口。

实现：`modules/agent/loop.ta` 新增 `emit_llm_call_error(st, kind, message)`，
在 `consume` 的 `llm.Error` 臂、终态分支之前发 `llm_call E`，fields
`duration_ms`（口径同 R8.20：`now - llm_start`）/`error`（消息逐字）/
`error_type`（kind）。context_length 恢复路径同样先发 E（该次调用确以错误结束），
恢复成功后的新调用有自己的 B/E 配平，不影响 span 因果。

| 向量 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|
| `trace/llm-response-json`（期望更新） | 原源码（R8.28） | 非排错向量自身语义不变；`trace_event_shapes` 在 `error|I|event` 前补 `llm_call|E|llm`——旧行为（错误路径无 E span）正是本修复要消除的缺陷；另补 `llm_call_error_fields_contains` 断言钉住 E span 的 `error`/`error_type` 字段值（`duration_ms` 随墙钟不可逐字钉，用 contains 同 `trace_request_contains` 先例） | 无 | 错误 turn 的 trace 出现 `llm_call E` 且在 `error` 镜像事件之前；E fields 含 `"error":"upstream boom"` 与 `"error_type":"api"` | `tests/vectors/agent/llm-response-json.json` |

## compaction-consolidate — WAL 压缩触发 / hydrate / ACP 崩溃止损修复

来源：线上 `role invalid` 400、`socket read failed (errno 100)` 与 `crash:oom` 复盘，完整证据与更正见 `docs/archive/COMPACTION_ANALYSIS.md`。role 裸化已由 `465f477`（#510）合入 main，本 PR 不重复。原版没有 ai6 的 64MiB actor arena、WAL lazy 扫描和常驻 sid agent，下面的锚点与止损是 ai6 推导，不声称与原版逐字等价。

| 向量 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|
| `F3a summary wire roles`（inline，上游 #510） | 线上 400 `messages[4].role invalid`；`bare_role` 已由 `465f477` 合入 main，本 PR 仅以该向量作回归基线 | 摘要请求上送前把 `toolResult:<id>` / `assistant:<ids>` 还原成裸 role，并回填原 `tool_call_id` | 无 | role 序列 `user,user,assistant,toolResult,user`；toolResult 的 `tool_call_id=call-1` | `tests/deps_test.ta#f3a_summary_wire_roles_vector` |
| `deps/wal-pressure`（inline） | 事故 trace：1M 窗口 soft 80k/hard 200k 下零压缩、WAL 2.56MB/2029 条；`modules/session/actor.ta:25` TAIL_WINDOW 翻倍回退全量加载 | 与 token 估算解耦的 WAL 压力也能触发一次压缩锚点 | 无 | WAL ≥ 512KiB 且 `compaction_count==0` → pending；有 compaction 行 → 不 pending | `tests/deps_test.ta#wal_pressure_vector` |
| `deps/wal-pressure-latch`（inline） | Review P1：摘要失败时不写 compaction 行，原判定会在每次 append 重新置位 | 请求只消费一次，失败后不重复 Force | 无 | 首次 claim 为 true，第二次为 false | `tests/deps_test.ta#wal_pressure_latch_vector` |
| `actor/wal-size`（inline） | 同上；字节数查询是压力判定的输入 | owner 用 `fs_size` 读 WAL；懒加载/缺失文件不误报 | 无 | 已有文件字节数、append 后增长、缺失为 0 | `tests/session_test.ta#check_wal_size` |
| `hydrate/scale`（inline） | 事故 hydrate O(n²)：`list.append` 复制左表，20k 条 10.5s | `decode_history` fold 用 `cons` + 末尾一次 `reverse`，顺序不变且耗时受控 | 无 | 20k history 首尾为 `msg-0`/`msg-19999`；耗时 < 2000ms（修复前 10.5s） | `tests/hydrate_test.ta#scale_check` |
| `acp/new-busy`（inline） | 原版 `pkg/protocol/acp.go` 只对 load 做 busy 守卫；本 PR 修复 steer 握手时 `ai send` 在 prompt 在途被拒；不重入副作用来自 #512 事故约束 | 忙时 `session/new` 请求幂等回当前 sid + catalog + `available_commands_update`，notification 静默，不建 session/不回 history/hydrate；turn 结束后成功新开 | 无 | 回包 sessionId/catalog/commands、忙时写帧快照、`new_session`/`history` 调用次数、恢复后 sessionId | `tests/acp_server_test.ta#run_new_busy` |
| `acp/actor-reap/crash-reap` | run a1796906 `on_crash` + 本次 `crash:oom` 后孤儿 agent 继续跑约 34 分钟 | watchdog 崩溃回调 fire-and-forget reap 全部 per-sid agent，不等回执 | 无 | monitor 观察 Down(Normal)；GetAgent 返回 None（registry 已清）；对话先正常收敛 | `tests/acp_wiring_test.ta#run_crash_reap` |

**代码改动**：`modules/agent/hydrate.ta` 的 `decode_history` 从 `list.append` 改 `cons`+`reverse`；`modules/session/actor.ta` 新增 `SizeMsg`/`wal_size`（owner 内选择性接收，不吞 `InnerCancel`）；`src/deps.ta` 新增 `WAL_COMPACT_BYTES=524288`/`wal_pressure_pending`，在非 compaction 的 `wal_append` 分支复用 `manual_compact_flag`，并用一次性 latch 保证摘要失败后不重复置位（下一工具步边界由 `ctx_decide` 触发一次 Force）；`modules/acp/server.ta#handle_new` busy 分支改为幂等回当前 sid + catalog + commands 且不重入 WAL；原版 `session/load` busy 拒绝守卫保留（原版见 `pkg/protocol/acp.go`）；`src/main.ta` 把 `acp_runtime` 拆出 `acp_runtime_with_registry`，`core_on_crash` 调用 `acp_agent_reap_no_wait`，registry 共用 `stop_agents`。

## ls-id-column — `ai ls` 表格 ID 列不截断（显示层有意偏离）

来源：真实 `ai run6` 会话中 `ai ls` 把不同 run 显示为同一个 `a17972`；`ai history list --id a17972` 随后报 `run ID prefix "a17972" is ambiguous`。根因是 `subcommand/ls/ls.go:132` 与 `6/modules/ctl/ls.ta:171` 把 ID 截成前 6 字符，而 TA 的 `make_run_id` 形如 `a<毫秒>-<pid>-<n>`，同批 run 共享毫秒时间戳前段。`run.json` 保留完整 ID，`--json` 输出未受影响。

| 向量 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|
| `ctl/ls-output-parity`（期望更新） | 原版输出面实测 + 2026-12-16 显示层修复；原版 `bin/ai ls` 在隔离 HOME 的 5-run fixture 上采集，长 ID 行取自真实 TA run ID `a1797243536717-10419-1` / `a1797243270246-77259-1` / `a1797241108316-36611-1` | ID 列宽 10→24，三条长 ID 完整显示且互不混淆；两条短 ID 行保留（旧 run 兼容）；`--json` 的 id 列表仍为完整 ID | `drop:age`, `trim:trailing` | 表格逐字断言新列宽与三条长 ID 行；JSON id 列表断言长 ID 未变 | `tests/vectors/ctl/ls-output-parity.json`；`tests/ls_output_test.ta#main` |

**代码改动**：Go `subcommand/ls/ls.go` 去掉 `id[:6]` 截断，表头与行 `%-10s`→`%-24s`；`subcommand/ls/ls_test.go` 的 `TestEmitTable` 加两条共享前缀的长 ID 断言。TA `modules/ctl/ls.ta` 去掉 `str.substr(id,0,6)`，`str.pad_end("ID"/id, 10→24)`。两边运行期只改显示，不改 ID 生成、`run.json` 落盘形制、`--json` 字段、`--id` 解析或状态派生。原版前 6 字符截断属于历史实现选择，这里是**有意偏离**，因为按原样显示会让表格输出无法定位 run。R7.22 登记在 `docs/modules/07-ctl-subagent.md`。

## issue #514 — TA LLM transport 重试可观测 + 富错误上下文 + 生产退避（TA-only）

来源：issue #514（macOS `errno 54` 复现 6 次，全部 `model=hy4-flash provider=opencode api=openai-completions`，普通 turn LLM 调用）；实现 commit `46d74ac`（P1 重试可观测）与 `327ae82`（P2 富错误文本），改动范围与「为什么这样改」以这两条 commit 的 message + diff 为准（当时的完整决策记录在不入库的 `.pge/spec.md`，PR 里不可见，故不作锚点）；规则 `docs/modules/02-llm.md` R2.8 / R2.9b / §6、`docs/modules/10-acp.md` R10.15。

**TA-only 是有意范围决定，不是漏做双树**：根 `AGENTS.md` 默认「新功能/改行为两边都做」，issue #514 的处置范围明确只含 TA（commit `46d74ac`/`327ae82` 的 message 均写明 TA-only；当时的决策记录在不入库的 `.pge/spec.md`，PR 里看不到，仅作历史备注）——用户只在 TA 上复现；Go 的错误路径不同（`net/http` 标准库错误 + agent 层 `pkg/agent/llm_retry.go` 收口，已有 `llm_retry_exhausted`/`llm_retry_aborted` trace 与前端 `LLMRetryEvent`），TA 的「裸 errno」文案（`src/deps.ta read_reason`）在 Go 没有对应物；可用证据下也无法在 Go 造 mock 复现。结论：`pkg/**`、根 `docs/`、`pkg/protocol` 零改动，ACP/session/wire 契约不变（`_llm_retry` 扩展两边本来都有）。**不声称与原版 trace 名/字段等价**，下面逐条列出偏离。

| 偏离点 | Go 原版 | TA（issue #514 后） | 依据 / 理由 |
|---|---|---|---|
| 重试 trace 事件形制 | `pkg/traceevent/config.go:232-234` 登记三个名字：`llm_retry_scheduled`（**注册后从未发射**）、`llm_retry_aborted`（`pkg/agent/llm_retry.go:282,318,325`，fields `attempt`/`reason`[+`error_type`/`error_message`]）、`llm_retry_exhausted`（`llm_retry.go:250`，fields `max_retries`/`error_type`/`error_message`[+`error_status_code`]） | 单一个 `llm_retry` instant（`modules/trace/config.ta` 的 `known_events()` 并进 `llm` 选择器组，未登记会被 `prod_emit` 静默丢弃），fields `attempt`/`max_retries`/`backoff_ms`/`emitted`/`outcome`（`scheduled`\|`exhausted`）/`error_type`/`error_message`/`phase`/`provider`/`model`/`api`/`url`；span 复用本次 `llm_call` span | TA 的重试决策在 llm 层（socket actor）而非 agent 层，一次决策同时包含「会再试 / 已放弃」两种结果，用 `outcome` 表达比照搬多个事件名少一个永不发射的死名字。`outcome="exhausted"` **不**对应生成 `llm_retry_exhausted`，解码侧统一按 `llm_retry` 查 |
| 重试进 ACP 的路径 | 原版 `LLMRetryEvent` 由 agent 直接推前端；TUI 消费端 `subcommand/run/tui/event_parser.go:571,667-699` 读 `_llm_retry` 的 `attempt`/`maxRetries`/`delay`(ns)/`errorType`/`error` | TA 此前没有 producer（`_llm_retry` 是死代码）；现在 `modules/agent/types.ta` 新增 `TurnEvent.LlmRetry(meta)` → `acp/server.ta adapt_event` → `protocol.LlmRetry` → `_llm_retry`，`_meta` 原样透传（键名沿用原版，另加 `provider`/`model`/`api`/`url`/`phase`/`emitted`）；**只有 `outcome="scheduled"` 才发**，预算耗尽的终态留给随后的 `_error`/`_turn_end` | 新增 `llm.Retry(RetryInfo)` 变体后两个 stream 消费者必须都处理它：`agent/loop.ta consume` 翻成 trace + ACP，`src/deps.ta llm_collect` 只继续 collect（不得取消 stream / 返回 `Err("protocol")`）。`ctl` 侧 `event_to_json`/`event_from_json` 无损透传 `LlmRetry` 以保证 match 穷尽 |
| errno 符号映射 | Go 不产出 errno 数字文案（`net/http` 给标准库错误串），无对照物 | `src/deps.ta read_reason` 把 `socket read failed (errno N)` 变成 `socket read failed (errno N: SYMBOL)`：`ECONNRESET`（**macOS 54 / Linux 104 同一符号两套编号**）、`EPIPE` 32、`ETIMEDOUT`（60/110）、`ECONNREFUSED`（61/111）；未登记数值保持裸 `(errno N)` 不臆造 | TA 侧无法探测宿主 OS（TinyActor 没有 `runtime.GOOS` 等价物），所以两套编号同表登记，CI 在 ubuntu 与本地 macOS 才能各自验证（向量 `tests/llm_test.ta#run_terminal_error_context` 直接喂 54 与 104，断言都出 `ECONNRESET`）。代价：同号异义（Linux 的 54 是 `EXFULL`，`ENOSYS` 是 38，macOS 的 54 才是 `ECONNRESET`），撞号时显示以本表为准——只影响符号显示，不影响错误分类、重试与终态 kind |
| 富错误文本的三个平面 | 原版终态错误来自 stdlib，不含 provider/model/URL/phase/attempt | `modules/llm/client.ta terminal_error()` 是唯一拼装点，socket 面（`transport`/`timeout`）终态追加 `[phase=… attempt=已用/上限 type=… provider=… model=… api=… url=scheme://host:port/path]`，经既有扇出同时到达 `llm_call E` span 的 `error`（R8.28）、ACP `_error`/`_turn_end` 与 WAL assistant 文本；`cancelled`、`context_length`、非 2xx 分类出的 API 错误与 `malformed sse` 保持原文 | 三平面同文本由场景向量 `scenarios/transport-error-wal` 锁定（该行 issue #514 注已写 ACP 面断言，此处不重复）。`phase` 枚举 `request/connect/write/head/body/stream`；**未做且留作后续**：对端 pid / 日志文件路径（client 层拿不到，issue 建议里的替代物已用 url+provider/model+phase+attempt 顶上）、「重试前已有 delta 的流式去重」（issue 建议 2，明确可选）、`error_loop`（非 2xx + 连接重置）的重试缺口（越出本次范围） |
| 生产退避基值 | `defaultRetryBaseDelay = 1s`（`pkg/agent/llm_retry.go:21`）；`retryDelay`（`:178-199`）用 1 起 attempt、`rate_limit` 固定 3s 基值（`:22`）、30s 上限、`±20%` jitter（`:64-73`） | `src/deps.ta` 生产 `LLMDeps` 的 `baseDelayMs` 由 `0` 改 `1000`（issue #514 前 transport/timeout 唯一一次整流重试等于立即重发，退避不存在）；`providers.backoff_ms(base, n) = base * 2^n`，`n` 是已重试次数（0 起），无 jitter / 无 30s 上限 | 只对齐「非零退避 + 1s 基值」这一条；rate-limit 专用基值、上限与 jitter 保持既有已登记偏离（见本文「P2-T2 有意偏离」与 `llm/error/rate-limit-exhaust` 行），本次不改。重试次数（transport/timeout 上限 1 → 共 2 次尝试）与零 delta 政策（R2.9b，`68d38a6`）不变；测试全部注入自己的 `LLMDeps`（`sleep=0`），无真实 sleep |

**生产常量的验证方式（结构性，不新增测试断言）**：`baseDelayMs` 只活在 `LLMDeps` 值里，生产装配在 `src/deps.ta` 的 actor 工厂闭包内，没有可纯函数化的出口；为它加 `pub` 出口属于本次范围外的重构。因此该常量用 `grep -n 'api_key_get(key_holder), 1000, 120000' 6/src/deps.ta` + `make -C 6 build` 结构性核对，行为侧由注入 `base=1000` 的 `llm/retry-info-fields` 覆盖「基值 → backoff 数值 → 事件字段」这一段（第一条 `scheduled` 的 `backoffMs=1000` 且只 sleep 一次，第二条 `exhausted` 的 `backoffMs=0`）。

实现锚点：`6/modules/llm/client.ta` `retry()`（唯一决策点）/`retry_info()`/`terminal_error()`；`6/modules/llm/types.ta` `RetryInfo` + `LLMEvent.Retry`；`6/modules/agent/loop.ta` `emit_llm_retry_trace`/`emit_llm_retry_event`；`6/modules/acp/server.ta` `adapt_event`；`6/modules/trace/config.ta` `known_events()`；`6/src/deps.ta` `LLMDeps` 接线与 `errno_symbol`。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|
| `llm/error/*`、`llm/transport/*`（期望更新） | 原源码（Go 既有重试向量）+ issue #514 决策点可见化 | 主事件序列只比较 start + delta + 终态（重试不结束本次 stream），重试决策点按向量 `retry_events` 单独列出，退避数值仍走 `expect.delays`；次数/请求数/零 delta 政策不变 | `drop:error_message`, `trim:trailing` | 紧凑文本 `retry:<outcome>/<attempt>/<maxRetries>/<errorType>/<phase>/<emitted>/<backoffMs>`；耗尽型向量多一条 `outcome=exhausted` 且 `backoffMs=0` | `tests/vectors/llm/error/*.json`, `tests/vectors/llm/transport/*.json` |
| `llm/retry-info-fields`（inline） | 规格推导 + 原源码 `pkg/agent/event.go` `LLMRetryInfo` 字段名 | `RetryInfo` 的 12 个字段按声明序逐字相同；`scheduled` 先于 sleep、`exhausted` 先于终态 `Error`；`emitted=false`（R2.9b 零 delta 政策） | 无（内联逐字断言） | 两条事件的字段拼接分别含 `1\|1\|1000\|false\|scheduled\|transport\|connect refused\|connect\|openai\|test-model\|openai-completions\|http://127.0.0.1:18080/v1/chat/completions` 与同形但 `backoffMs=0`+`exhausted` 的一条；注入探针只记录到 1 次 sleep(1000) | `tests/llm_test.ta#run_retry_info_fields` |
| `llm/terminal-error`（inline） | issue #514 事故（`errno 54`）+ 设计推导（`docs/modules/02-llm.md` §6） | 终态文案 = 原始原因 + `(errno N: SYMBOL)` + `[phase/attempt/type/provider/model/api/url]`；多个出口（`retry()` 放弃点与 `end_body` 流中 EOF）共用同一拼装点；`context_length`/`cancelled` 不加富文本 | 无（端口固定 18080 的注入 connect，url 可逐字断言） | errno 54 与 104 都出 `ECONNRESET`；未登记 99 保持裸 `(errno 99)`；`head` 期耗尽的 `attempt=2/2`；`timeout` 类用自身上限；`context_length`/`cancelled` 原文不变 | `tests/llm_test.ta#run_terminal_error_context` |
| `acp/llm-retry-update`（inline） | 规格推导 + 原版 `pkg/protocol/acp.go` 的 `_llm_retry` 扩展 + TUI 消费者键名（`subcommand/run/tui/event_parser.go:667-699`） | 真 server actor 链路上 `TurnEvent.LlmRetry` → `session/update:_llm_retry`，`_meta` 逐字节透传；重试是非终态刷新，随后的 chunk 与 `_turn_end` 照常到达 | 无（fake Conn/Recorder） | 帧序 user echo → `_llm_retry` → `agent_message_chunk` → `_turn_end`；TUI 键 `attempt=1`/`maxRetries=1`/`delay=50000000`(ns)/`errorType=transport`/`error`；扩展变体表含 `_llm_retry` 且不在标准变体表；prompt 仍回 `end_turn` | `tests/acp_test.ta#run_llm_retry_update` |

## llm-error-stack — `llm.Error` 增栈槽 + 源头抓栈（2026-12，有意偏离）

来源：Go `error` 接口允许错误可选携带栈（`Errorf`/`Wrap` 在发生处埋栈），而 ai6 的 `llm.Error` 原先只有 `(kind, message)`，栈信息在跨 actor 边界后无法还原。本次让错误**可选**带栈：`llm.Error` 扩为 `(kind, message, stack)`，`stack` 由上游 TA `vm.backtrace()` 内建（返回当前 proc 的 TA 源码栈，leaf→root，`"at <fn>\n"` 逐帧，上限 64 帧/4KiB，跳过匿名帧）在 **send 点**抓取。

**有意偏离**：原版 Go 无对应字段（Go 用 `errors.WithStack` 由上下文决定是否埋栈）。ai6 在 llm 层本地失败的 send 点统一用 `mkerr` 辅助函数抓栈；provider 直接下发的 SSE error 帧（`frame_to_events` 解出）视为**远端**报错，`stack=""`。捕获只发生在源头 actor，消费方（agent）原样透传，不重抓——跨 actor 栈不同，消费点重抓会指错位置。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|
| `stack-capture`（inline） | 本次特性；Go `errors` 可选带栈语义 | 真实 client 在 mid-stream EOF 终态 transport 错误的 `types.Error` 第三槽非空且形如 `at <fn>` | 无 | `str.length(stack) > 0` 且 `str.index_of(stack,"at ") >= 0` | `tests/llm_test.ta#run_stack_capture` |
| `llm/error/*`、`llm/transport/*` 既有向量 | 原源码 + 规格推导（02-llm.md §5-§7） | 事件序列与请求体不变 | `drop:ts` 等 | 事件 detail 不再拼 `\|stack`（栈非确定性），向量层因此不断言栈内容，真实栈只由 `tests/llm_test.ta#run_stack_capture` 直读原始事件断言 | `tests/vectors/llm/**` |
| `agent/llm-error`、`scenarios/*` 既有向量 | 原源码 + 06-agent.md R6.7 | fake 驱动的 `llm_script` `error:...` 走 `types.Error(message, "")`（脚本无源码栈） | 同上 | detail 渲染 `Error:<msg>`（去 `\|stack`） | `tests/vectors/agent/**`、`tests/vectors/scenarios/**` |

**代码改动**：上游 `vendor/tinyactor` 新增 `vm.backtrace()`（`src/api.c` 注册 + `vm_backtrace_fn`；`src/vm.c do_ccall` 在调 cfunc 前 publish `p->pc/p->base/p->cbase`，否则 walker 读陈旧帧只得到 `at ?`；`lib/vm.ta` 声明）；`modules/llm/types.ta` `Error` 三维；`modules/llm/sse.ta` SSE error 帧 `stack=""`；`modules/llm/client.ta` 引入 `vm`、`mkerr` 封装 + 各本地 send 点改 `mkerr(...)`，HTTP 状态体经 `retry` 耗尽仍本地发出故走 `mkerr`；`modules/agent/loop.ta` `recover_context` 增 `stack` 形参、`llm.Error(kind,message,stack)`→`types.Error(message,stack)` 透传。

**仍借 `stack` 槽承载诊断的两条路径（形状未改，向量锁定）**：`agent/loop.ta` 的 invalid-tool-args（槽里是原始 tool args，`agent/trace-event-catalog.json` 锁定为 `not-json`）与 compact-llm-failed（槽里是 `context still over hard limit after failed compaction`）不是 llm 层错误，不在本次带栈范围内，因此这两处仍把诊断文案写进 `types.Error` 的第二槽——也就是现在的 `stack` 槽，**不是** `""`；这条文案会原样进 trace 的 `error_stack` 与 ACP `protocol.Error(msg, stack)`，把它当 backtrace 读的消费方在这两条路径上会看到诊断文本。后续若要收敛：把两处改成 `stack=""` 并把文案并进 message，同时改向量 `agent/trace-event-catalog.json`、`agent/malformed-tool-args.json`、`agent/compaction-fail-hard.json`。

**依赖（已就位）**：`vm.backtrace()` 由上游 tinyactor PR #654 提供（squash 合并为 `524feec`），本 PR 的 `6/tinyactor.lock` 已钉到该 sha（后续随 #662 前移至 `fcb1ee6`，`vm.backtrace()` 仍在其中）。

## fix/ta-messages-output — `/messages` 生产装配 payload→MessageInfo 适配（TA-only bug fix）

用户实测：TA 版 `/messages` 只显示 `Messages (N):` 头部，逐条摘要全丢。根因在 `src/deps.ta#command_deps`：`commands.Read.messages` 的契约是 `List(commands.MessageInfo)`（`modules/commands.ta:25-26`），渲染器 `render_messages`（`modules/commands.ta:281-292`）对 payload 的 `dict.Entry` 构造名 pattern-match 失败，只剩头部计数；生产装配却把 `cmd_full_messages` 的原始 WAL payload 直接注入。既有 `commands/discovery-readonly` 向量用的是 fake `MessageInfo`，从未覆盖真实装配路径。

Go 版 `pkg/app/rpc_messages.go:10-62` + `pkg/app/rpc_message_handlers.go:123-136` + `pkg/app/render.go:706-737` 的行为是契约锚点；Go 侧行为正确，本次零改动。TA 修复是在生产装配边界补 `cmd_message_infos`：payload → `MessageInfo(index, role, preview)`（复用既有 `cmd_preview`：text block 拼接、取首行、trim），并让 `/session`、`/context` 继续吃 raw payload（各自语义不同）。ACP 回放也从 `commands.Read.messages` 解绑，改从 session store 直接取 `deps.cmd_full_messages`（history 消费 `content`/`metadata`，不能用摘要行）。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|
| `messages output`（inline） | 原源码 + 用户实测 bug | 生产装配经真 session fake FS + `commands.run("/messages")` 后输出 `Messages (N):` + 每条 `[index] role: preview`，多行 content 只展示首行 | 无（内联逐字断言） | 4 条断言：头部 `Messages (2):`、`[0] user: first line`、`[1] user: second line`、不存在 `third line`；临时关闭适配后前两条逐条摘要断言 FAIL（实测），证明回归向量非自洽 | `tests/deps_test.ta#messages_output_vector` |

有意偏离（沿用既有登记，不在本次扩大）：TA 的 `/messages` 仍无 Go 的 `Messages (last x of y)` 尾部窗口（Go 默认 20 条 / preview 200 + 渲染再截 120，见 `pkg/app/render.go:706-737`），TA 当前 `cmd_full_messages` 全量载入并渲染全部消息；摘要取首行而不截断到 120 字符。保持既有渲染口径，仅修「只报条数」的回归；如需逐字 parity 另开任务。

## fix/ta-assistant-text-guard — P0-1（assistant 消息丢掉 text/thinking）+ P0-2（tool loop guard 移植）

Evidence for P0-1 and P0-2: the Go source anchors and vector results recorded below. Original source anchors:
`/Users/genius/project/ai/pkg/agent/tool_guard.go`（`observe` :139-185、`step` :147-178、
`recordSignature`/`observePattern` :188-228、`trigger` :234-274、`buildLoopGuardToolResults`
:279-313、`sanitizeMessageForToolLoopGuard` :315-331、默认值 `loop.go:19` `defaultLoopMaxConsecutiveToolCalls=6`、
`tool_guard.go:66/72/76` 反馈上限 2 / 模式容忍 4 / 窗口 6）与 `pkg/agent/loop_state.go:205-240`
（`tool_loop_guard_triggered` trace + 软反馈/硬中断两分支）、`pkg/agent/loop.go:266-298`
（硬中断后的一次收尾轮）；P0-1 锚点 `pkg/agent/loop.go:207-305`（assistant 消息同时带
text/thinking/toolCalls，下一轮请求原样回灌）。规格：`docs/modules/06-agent.md` R6.25 / R6.26。

| 向量 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|
| `agent/assistant-text-thinking` | 原源码 `pkg/agent/loop.go:207-305` + 规格推导 R6.26 | 一步里同时有 thinking/text/toolCall 时，WAL assistant 的 `content` 按 `thinking` → `text` 落两块且 `toolCalls` 仍在顶层字段；下一轮请求的 assistant 消息同时带 `content` 与 `reasoning` | `drop:ts`, `sort:fields` | `wal_block_summaries`（`thinking:…,text:…`）、`llm_requests_full`（第 2 轮 assistant 行 `assistant|I will read the file||c1:read:{…}|let me look`） | `tests/vectors/agent/assistant-text-thinking.json`；`tests/agent_test.ta#run_vector` |
| `agent/tool-loop-guard-consecutive` | 原源码 `tool_guard.go:139-185/234-274/279-331` + `loop_state.go:205-240` | 连续同签名第 7/8 次各一条软反馈（`Feedback attempt 1/2 of 2`，不发 ToolStart/ToolEnd、工具不执行），第 9 次硬中断（去掉 toolCalls、追加 abort 段、`stopReason=aborted`），收尾轮正常结束 | `drop:ts`, `sort:fields` | `loop_guard_fields`（3 条 `tool_loop_guard_triggered`，`feedback_attempt` 1/2/0、`hard_abort` false/false/true）、`guard_notice_texts`（两条反馈文案 + 一条 abort 文案逐字）、`tool_calls` 仅 6 次、`llm_calls` 10 | `tests/vectors/agent/tool-loop-guard-consecutive.json` |
| `agent/tool-loop-guard-polling` | 原源码 `tool_guard.go:96-126`（`outputChangedSinceBlock`）+ `:234-274` | 输出每轮变化时只软反馈、不硬中断，reason 追加 ` (output is changing - likely polling, not stuck)` | 同上 | `loop_guard_fields` 只有 2 条且 `hard_abort=false`；`guard_notice_texts` 无 abort 文案；第 9 轮文本正常 `TurnEnd(done)` | `tests/vectors/agent/tool-loop-guard-polling.json` |
| `agent/tool-loop-guard-pattern2` | 原源码 `tool_guard.go:188-228`（period=2 看窗口 `len-3`） | `A,B` 交替：第 6/7 次软反馈、第 8 次硬中断，reason `detected repeated tool-call pattern with period 2 (read)` | 同上 | `loop_guard_fields` 三条同 reason；`tool_calls` 5 次；`llm_calls` 9 | `tests/vectors/agent/tool-loop-guard-pattern2.json` |
| `agent/tool-loop-guard-pattern3` | 原源码 `tool_guard.go:188-228`（period=3 看窗口 `len-4`） | `A,B,C` 循环：第 7/8 次软反馈、第 9 次硬中断，reason `… with period 3 (read)` | 同上 | 同上（`tool_calls` 6 次、`llm_calls` 10） | `tests/vectors/agent/tool-loop-guard-pattern3.json` |

训练臂（fake LLM 脚本）说明：守卫判定发生在 `Done` 之后，被拦下的一轮不执行工具，
因此「连续/周期」必须跨 LLM 轮次摆成脚本；`tests/fake_agent.ta` 新增输入键
`tool_outputs`（第 n 次工具调用的输出，缺省回落 `tools[i].output`），用于制造「输出持续变化」；
`tests/agent_test.ta` 新增 `llm_requests_full` / `wal_block_summaries` / `guard_notice_texts` /
`loop_guard_fields` 四个断言键（都在向量 `expect` 里出现才生效）。

**代码改动**：TA 新增 `modules/agent/tool_guard.ta`（纯函数：`sig`/`norm_name`/`new`/`observe`/
`notify_output`/`feedback_text`/`abort_text`/`feedback_limit`/`abort_recovered`/`mark_abort_recovery`）；
`modules/agent/loop.ta` 内层 `St` 末尾加 `guard` / `thinking` 两字段（16 字段，全部 `st_*` 访问器与
`st_update` 同步），`ThinkingDelta` 累积进 `thinking`，`append_wal_*` 链加 `thinking` 参数，
`finish` 的 `calls` 分支先 `tool_guard.observe` 再走 `tool_step` / `guard_soft` / `guard_hard`，
`apply_tools` 每个结果 `notify_output`，换步时清空 `thinking`。**未改** Go 树（`pkg/**` 零改动）、
`modules/trace/**`、`modules/acp/server.ta`、`modules/ctl/send.ta`、`modules/trace/config.ta`。

**偏离登记（有意，非等价）**：

| 偏离点 | Go 原版 | TA（本次后） | 依据 / 理由 |
|---|---|---|---|
| 签名哈希 | `tool_guard.go:145` `name + ":" + hashAny(args)`，`hashAny` 先 `json.Marshal` 重排键序 | `tool_guard.ta#sig` 对模型给出的 raw `argumentsJson` 求 sha256 | 同参数字节不同（如键序不同的等价 JSON）在原版算同一签名，TA 算两个。TA 侧没有「反序列化再规范序列化」这一层（`Call` 直接持 raw args），要比对就得引入 JSON 归一化器；只影响哪一次算「重复」，不改变拦截策略与反馈文案 |
| 输出哈希 | `pkg/context/message.go:172-191` FNV-1a **32** hex | `prefix_cache.hash_text`（FNV-1a **64**） | 只用于相等比较，不进任何载荷/trace/线协议 |
| 阈值可配 | `LoopConfig.MaxConsecutiveToolCalls` / `MaxLoopGuardFeedback` 可调（`loop.go:19`、`tool_guard.go:66` 默认 6 / 2） | 常量 `MAX_CONSECUTIVE_DEFAULT=6` / `MAX_FEEDBACK_DEFAULT=2` | TA 的 `types.Prompt` 无 `LoopConfig` 载体，加字段会波及 `modules/acp/server.ta` 等并行批次的文件；只用原版默认值，行为等价于 Go 默认配置 |
| trace registration | `tool_loop_guard_triggered` emitted in production at `pkg/agent/loop_state.go:256`, but anchor `2868ba89`'s `pkg/traceevent/config.go` **never registered it** (`IsEventEnabled` is always false for unknown names) → Go production filtered it too | TA emits via `emit_trace`; P0-2 left it **unregistered** in `modules/trace/config.ta#known_events()`; **#617 registers it** (default-on, disable by exact name), see the "issue #617" section below | During P0-2 this file belonged to the parallel batches (P0-3/P0-4) and was frozen; the fake sink does not filter, so vectors could assert. The old row wrongly claimed Go's config.go had registered it — the anchor shows both production paths filtered it; #617 makes TA deviate deliberately (visible by default) |
| ACP bridge | the original frontend gets guard hints from `TurnEvent` | TA only emits trace, not `types.TurnEvent` | a new variant would break the exhaustive match in `modules/acp/server.ta adapt_event` (parallel-batch file, frozen); ACP `_loop_guard` bridging logged as follow-up work ([#617](https://github.com/tiancaiamao/ai/issues/617); #617 ruled it stays reserved and unemitted — that is what the RPC design says; see the "issue #617" section below) |
| 硬中断的 WAL 落盘时机 | 先 `appendMessage(assistant+toolCalls)` 再按 `StopReason` 走 `sanitizeMessageForToolLoopGuard` 改写并回写 | TA 在 R4.12 那条 assistant WAL 记录**写入之前**判定，直接落「修正版」单条 assistant（无 toolCalls、`stopReason=aborted`） | 最终持久态与 Go 一致（Go 也把改写后的消息回写进 session），TA 少一次「写后改」，WAL 里不出现带 toolCalls 又被撤销的中间态 |
| 收尾轮的触发条件 | `hasMore == loopContinue`（`loop_state.go:236-244`） | 硬中断时若本 turn 尚未用过收尾轮就再请求一次 LLM，否则直接 `done` | 对齐 `loop.go:294-298` 的 `guardAbortRecovery` 一次性语义；两者在单次 turn 内结果相同 |
| `abortRecovery` 载体 | `loop.go` 内层局部 `bool` | 放进 `Guard` 的末位字段 | TinyActor 无 record update，给 `St` 加第 17 字段要重刷 26 处位置式 pattern；语义相同（随守卫状态透传） |
| 软反馈 toolResult 形状 | `agentctx.NewToolResultMessage(id, name, [text], true)`（`isError=true`） | `append_tool_result(st, norm_name, id, fb)`（`modules/agent/loop.ta:983-1007`） | 同形制：单 text block + 归一化 `toolName` + 原 `toolCallId`。差异仅在 TA 的 toolResult WAL payload 本来就没有 `isError` 字段（既有形制，与 R6.2 工具结果同一条 `append_tool_result`，非本次引入） |

**P0-1 既有向量契约更新（非放宽断言）**：

P0-1 之前 TA 的 `calls` 分支把 assistant 的 `text`/`thinking` 恒写成 `""`（`modules/agent/loop.ta`
的 `append_wal_assistant_calls`），于是所有「text + toolCalls 同一条 assistant」的向量期望里
assistant 的文本字段都是空的。修好后该文本必须留在消息体里（Go `pkg/agent/loop.go:246-247`：
assistant 消息在 `processToolCalls` **之前**就进 `RecentMessages`），故下列既有向量的期望按 P0-1 契约更新，
断言强度不变（每处仍是逐字段全等/子串命中）：

- `acp/cancel-same-actor`：`next_body_has_partial:false` → `next_body_has_assistant_text:true`。
  cancel 发生在 LLM 流已 `done` 之后（不是流被砍），那一步 text+toolCall 是完整一步，必须留在历史里。
- `scenarios/tool-round`、`scenarios/steer-cancel`、`ctl/r5b-steer-wal-pair`、`scenarios/r5c-abort-wal`、
  `scenarios/steer-prefix-freeze`、`scenarios/steer-queue-front`：`wal_details` 与 `request_messages`
  里的 `assistant|||c1:…` 补回该轮 SSE 流出的文本（`PREFIX` / `WORKING`），即
  `assistant|PREFIX||c1:…` / `assistant|WORKING||c1:…`。来源：向量自身 `input.sse_bodies` 的
  `delta.content`，与原版 `loop.go:246-247` 的消息装配一致。
- 未受影响（仍为空）：SSE 没有 `delta.content` 的纯工具调用向量（如 `agent/tool-loop`、
  `agent/tool-call-fragments`、`hydrate/*`），因为它们的 assistant 文本本来就是空串。

## B 批（`fix/ta-trace-request-abort`）—— run-away 施工单 P0-3 / P0-4 / P1-1

Historical incident evidence (`a1797395073998-19230-1` 5.0h/329 步、`a1797336577107-63654-1` 21.2h/OOM、`a1797400602728-98482-1` 3h 卡死). 本批只动 `6/modules/trace/**` 与 `6/modules/acp/**`；agent loop（P0-1/P0-2）属 A 批，不动。取舍登记见 [historical porting decisions](https://github.com/tiancaiamao/ai/blob/048082910b859c8d12e042c1f7e0cf208f27261d/6/docs/upstream/DECISIONS.md)「增补（2026-12-16）」D-1/D-2/D-3。

### P0-3 · 超预算 `llm_request_json` 改发结构化摘要（R8.13 修订）

实测锚点：`~/.ai/runs/a1797400602728-98482-1/trace-*.bin` 解码，每条 `llm_request_json` `bytes=125380`、`json` 长度 9932、`truncated=true` —— 10K clip 让 system prompt 之后的 messages/tools 全丢，相邻两次请求没法 diff（施工单验收要的正事）。

改法（DECISIONS D-1 选 b）：`types.normalize_fields` 在 fields 序列化 >`max_event_bytes`（当时 60000，现 32000，见下「环安全上限」）时，若 `json` 是可解析 JSON 且顶层有 `messages` 数组 → 换成结构化摘要（去掉 `json`，保留 `bytes`/`actor_pid` 等原字段，加 `digest:"llm_request_v1"`/`body_bytes`/`body_sha256`/`model`/`message_count`/`messages`（首 8+尾 8 条，每条 `{index, role, bytes, sha256, head}`）/`messages_omitted`/`tool_count`/`tools`（≤64 个名字）/`head`（请求体前 1024 字符）），**不挂 `truncated`**；摘要本身仍超预算、或 `json` 不是请求体（`raw` 类字段）→ 回落原 clip 路径。`head`/`messages[].head` 按 rune 切（`str.char_slice`），不切半个 UTF-8。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |

|---|---|---|---|---|---|

| `trace/llm-request-digest` | 规格推导 + R8.13 + 实测 run `a1797400602728-98482-1`；`body_sha256` / `messages[0].sha256` / `messages[120].sha256` 由 python `hashlib` 对 `json.dumps(sort_keys=True, separators=(',',':'))` 独立算出（跨实现钉 TA `json.write` 字节口径） | 120 条 1024 字节消息 + 80 工具的请求体（129359 字节）→ 摘要字段（第七轮 v2）：`digest`=`llm_request_v2`、`body_bytes`=129359、`body_sha256`、`model`、`message_count`=120、`tool_count`=80、`tools` 64 个；**没有** `messages` / `messages_omitted` / `head` / `transcript` / `json`；追加一条 message 的相邻请求 `message_count`=121 / `body_bytes`=130412 / `body_sha256` 变；小请求体（2 条 240 字节消息）仍逐字保留 `json`（695 字节） | 无（数值/哈希逐个钉死） | 22 条断言：摘要逐字段比对（版本/body 身份/形状/tools）、`json` 已丢弃、`truncated` 不出现、`messages`/`messages_omitted`/`head`/`transcript` 四种副本都不在、fields 序列化 ≤32000（事件预算）、追加请求 `message_count`/`body_bytes`/`body_sha256` 随新消息变化、小请求体 verbatim（`json` 长度 695 + sha 相符、无 `digest`/`truncated`） | `tests/trace_test.ta#run_request_digest` |

有意偏离/限制：Go 的 `llm_request_snapshot` 只在 `pkg/traceevent/config.go` 声明、无 emit 点（施工单 P0-3 明令别照抄），本摘要字段是 ai6 自有契约；带 120 字符 head 的详细摘要只保留首 8 + 尾 8 条（2640 条全量逐条带 head 会撑破事件预算）。**I-7 补充（本轮）**：中段消息在事件里完全没有痕迹（`messages_omitted:130` 还会让人误以为请求里就 16 条），故新增 `messages_all` 字段——覆盖**全部**消息的单字符串紧凑索引 `index:role:bytes:sha16,...`（单条 ≈ 28 B，512 条 ≈ 14 KB，仍在 `max_event_bytes` 32000 内），sha16 与旁路 blob 文件名同前缀（`blobs/req-<sha16>.json`）可按条回查正文；取单字符串而非对象数组是因为 `json.write` 的平方级拼接在 344 个子对象时就把 arena 打满；`message_count > 512` 时不带该字段（退回只有窗口的旧形态）。断言：`messages_all` 的条目数 = `message_count`、首条逐字等于 `first_index:first_role:first_bytes:first_sha256[:16]`、末条序号 = `last_index`。**第五轮（本轮，取代 I-7 的 `messages_all`）**：`messages_all` 那个 sha16 CSV 人读不了、只能拿去做机器 diff，而 diff 已由窗口的 `sha256` + `delta`/`prefix_shared` 覆盖，故删除；改为两件可读的东西：(1) 窗口每条消息的 `head`（`json.write(msg)` 的 JSON 片段）换成 `preview`——**去转义的可读文字**前 120 字符（`content` 字符串或 Anthropic 块数组里的 `text`；`content` 为空时取 `tool_calls` 缩成的 `->name(args)`；再退 `reasoning_content`/`reasoning`；换行与制表折成空格，一条消息恒为一行）；(2) 新增 `transcript`：覆盖**全部**消息的可读列表，单字符串、一行一条 `#index role 预览`，预览长度按条数自适应（16..120 字符，总量按 `digest_transcript_budget` 11000 字节折算；120 条消息实测 120×75 字符 ≈ 10 KB），`message_count > 512` 或整条摘要会越过 `max_event_bytes` 时不带该字段（退回只有窗口的形态，不让可读列表把摘要挤进 clip 路径）。断言（`tests/trace_test.ta#run_request_digest`）：`transcript` 行数 = `message_count`、首/末行逐字等于 `#0 user <前 75 字符>` / `#119 user <前 75 字符>`、`messages_all` 已不存在、窗口 `preview` 前 120 字符 `m0xxx…`；另加 `run_preview_shapes` 钉四种真实形态（带换行的 user 文本、只有 `tool_calls` 的 assistant、只有 `reasoning_content` 的 assistant、Anthropic 块数组）逐字成行。`trace/field-verbatim`（22KB 逐字）、`trace/near-limit-field`（70KB `raw` 字段剪到 10000 + `truncated:true`）、`trace/oversize-field` 三条既有向量口径不变（它们的超限字段不是 `json` 请求体，走原 clip 路径）。**第七轮（本轮，`llm_request_v2`）**：用户驳回冗余——事件里同时有 `messages` 窗口（16×`{index,role,bytes,sha256,preview}`）、`transcript`（全量可读列表）、`head`（1024 字符）、`messages_omitted`（可由 `message_count` 推出），而正文全文本来就在 `json_blob` 旁路文件里、读侧 `tools/perfetto_view.py` 已把 `messages[i]` 摊成 perfetto args（R8.13c），再存一份就是同一份数据两遍。四种副本全删，只留指针（`body_bytes`/`body_sha256`）+ 形状（`model`/`message_count`/`tool_count`/`tools`）+ 前缀关系（`prefix_*`/`prev_messages`/`dropped_messages`/`delta_messages`）+ `delta`（新增消息 wire JSON，唯一留在事件里的正文）；compact 之类前缀不连续的请求，`delta` 自然就是那一坨新增内容。写侧顺带不再为 16 条窗口消息各算一次 `json.write`+`sha256`：`make test-module M=trace` 的 arena 从 128 MB 贴边降到 8 MB 就过（4 MB 仍 `'oom`）。`run_preview_shapes`（第五轮钉 preview 文字形态）随 `preview`/`transcript` 一起删除，向量从 31 条断言改 22 条（含四条「副本已不在」）。

### 环安全上限：`max_event_bytes` 60000 → 32000（`fix/ta-trace-record-ceiling`）

来源：实测 run `a1797427714702-15327-1`（`~/.ai/runs/.../trace-000001.bin` 经
`vendor/tinyactor/tools/trace_decode` 解码）——17 条 `llm_request_json` 里丢了 3 条，
落盘的 14 条都是摘要路径（~6 KiB），丢失的 3 条是 34/43/53 KiB 的**逐字**请求体，
都还在 `max_payload`（65520）之下，说明 `enqueue` 的 payload 上限不是唯一关口。

原源码：`vendor/tinyactor/src/trace.c` `enqueue()`（`:126-186`）/`TRACE_QUEUE_CAP`
（`:60` = `1u<<16`，每 worker 64 KiB 字节环）/`TRACE_REC_HDR`（`:56` = 16）。
跨环记录 `reserve = total + (cap - off)`，`h - tail + reserve > cap` 即 drop；环排空时
`h - tail == off`，条件退化成 `total > off` —— 也就是**任何 total > 环一半的记录只有
概率存活**（off ≥ total 才装得下），与 payload 是否超 `max_payload` 无关。
`total = 16 + payload`，故 `payload ≤ 32752` 恒不丢。

改法：`types.ta` 的 `max_event_bytes` 60000 → 32000（events 壳
`name/phase/cat/ts/traceId/spanId/parentSpanId` 在 fields 之上实测 < 512 字节，
`32000 + 512 + 16 < 32768`），并新增 `types.max_payload_bytes()` = 32752 作为
payload 绝对上限的单一真源。摘要/逐字/clip 三条路径本身不变（摘要 ~6 KiB、
22 KiB 请求体仍逐字、超大字段仍剪到 10000 + `truncated:true`）。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|
| `trace/ring-safe-payload` | 原源码 `src/trace.c:126-186`（`reserve`/drop 条件）+ 实测 run `a1797427714702-15327-1`（3/17 drop，34–53 KiB）+ 规格推导（`types.max_event_bytes` 的推导式） | fields 序列化恰好 32000 字节的多字段事件（914 个字段，走逐字路径）→ `to_payload` ≤ `max_payload_bytes()`=32752，事件壳 ≤ 512 字节；fields 32001 字节 → 已走 clip 路径（`truncated:true`） | 无（阈值/上限/壳预算逐个钉死） | 7 条断言：`max_payload_bytes()`=32752、`+16`=环一半 32768、恰好吃满预算时 fields 原样且无 `truncated`、payload ≤ 32752、壳字节 ≤ 512、超 1 字节即 `truncated:true` | `tests/trace_test.ta#run_ring_safe_payload` |

限制（如实记）：`clipped` 只剪「超过 `max_field_chars` 的字符串字段」，所以一个字段多而
小的超预算事件（每个字段都 < 10000）剪完仍可能 > 32752 —— 该兜底路径给不出硬上限。
现网唯一会撑大 fields 的 emit 点是 `llm_request_json`（走摘要路径，~6 KiB），
`trace/ring-safe-payload` 只钉「fields ≤ 预算 → payload ≤ 环一半」这条实证不变量。

### P0-4 · 出厂默认事件集对齐 Go（R8.4 / R8.16 / R8.19）

Go 锚点 `pkg/traceevent/config.go:241-283` `defaultEnabledEvents`：`text_delta`/`thinking_delta`/`tool_call_delta` 全注释掉（config.go:257-260）、`llm_request_json` 开、`llm_response_json` 不在默认集。ai6 此前只排除两个 delta，`text_delta` 默认开、`llm_response_json` 默认开（追根是 W11-3a 偏离 5 的「既有向量依赖」）。本次按原版对齐（DECISIONS D-2）：`default_state()` 排除四个名字，其余不变；被排除的事件仍在目录里，`enable`/`all` 可开。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |

|---|---|---|---|---|---|

| `trace/events-toggle`（更新期望） | 原源码 + R8.4/R8.16/R8.19 | `apply on`/`all` 后的 CSV：`on`（= default_state）不再含 `text_delta` 与 `llm_response_json`；`all` 仍含（目录没删）。`check text_delta`（`apply on` 之后）由 `on` 改 `off` | 无 | 同 ID 向量共 42 op：`check tool_call_delta`=off、`apply on` 后 `check text_delta`=off，`apply all` 的 CSV 保持全目录 | `tests/trace_test.ta#run_toggle` |

| `deps/trace-events-settings`（更新期望） | 原源码 + R8.16 | `outcomes[0]`（空值查询当前集 = default_state）与 `outcomes[9]`（`on`）去掉 `text_delta`、`llm_response_json`；`enable llm tool` 组语义（`outcomes[2..4]`）不变 | `trim:trailing` | 10 个 outcome 逐个比对 | `tests/deps_test.ta` |

偏离登记更新：W11-3a 偏离 5（TextDelta 默认启用）与 W11-3b 偏离 4（delta 默认集「部分对齐」）至此**收敛为对齐原版**，见上文两节的修订行。已知行为差：默认集下 `text_delta` 不再进 trace，TUI 侧文本显示不受影响（走 ACP `agent_chunk`，不经 trace）。

### P1-1 · `ai send /abort` 不再骗人（ACP 客户端 slash 短窗）

现状锚点（run `a1797400602728-98482-1` 实测）：`ai send --id X /abort` 打印 `message sent to run <id>`、exit 0，但 server 侧无活动 turn 时回的是 `CommandFail("agent is not streaming")`（`modules/acp/server.ta:293`，帧形 = `/<name> failed: <reason>` chunk + JSON-RPC error，见 `modules/acp/protocol.ta slash_messages`）。ACP 路径的 `send_loop` 非 `--wait` 时 `done=true`（写完帧即收口，W2-4c 的原版 fire-and-forget 语义），于是这个 error 帧被丢弃 → 失败被吞。legacy ctl 路径（`modules/ctl/send.ta`）本来就把同 id 的 error 帧报成 exit 1，只有 ACP 路径漏。

改法（DECISIONS D-3 选 b，`modules/acp/client.ta`）：非 `--wait` 且文本 trim 后首字符为 `/` 时不开 fire-and-forget，而是开 2s 短窗（`SLASH_REPLY_WINDOW_MS`）读回 server 必回的那一帧：result → ack 一次 + exit 0；error → 不打印 ack、`error.message` 逐字带回、exit 1（CLI 走既有 `report_prompt_error` 写 stderr，退出码取 `SendResult.code`）；短窗到期无帧 → 回落 fire-and-forget（ack 一次 + exit 0）。非 slash 文本一字不改（`acp/send-nonwait-fire-and-forget` 的 `done_before_ack:true` / `frames_before_return:2` 仍是契约）。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |

|---|---|---|---|---|---|

| `acp/send-slash-reply` | 规格推导 + 施工单 P1-1 + 原版帧形 `pkg/protocol/acp.go:545-575` + ai6 帧源 `modules/acp/protocol.ta slash_messages` | 三个 case（`slash ok` / `slash fail` / `slash window expired`）：回执到达前 actor 不能 done、stdout 不能有 ack；ok → stdout = `[TextDelta chunk 行, message sent to run run-1]`、exit 0；fail → stdout `[]`（**无假 ack**）、exit 1、reason = `/abort failed: agent is not streaming`；短窗到期 → stdout = `[ack]`、exit 0 | 无（逐行逐码钉死） | 15 条断言/case：`pending before reply`、`no output before reply`、`done`、`exit code`、`reason`、`stdout` 逐行、`ack count` | `tests/acp_client_test.ta#case_send_slash_reply` |

已知限制（本批未改，如实登记）：

- **turn 进行中 `/abort` 是否真停** 取决于 agent 侧 cancel 路径（`rt_cancel` → agent runtime 的 cancel），施工单 B 批禁改 `6/modules/agent/**`，故未动、未验证「1–2 步内出现 `turn_end reason=cancelled`」这条验收；server 侧 `/abort` 已与 `handle_cancel` 同源（`modules/acp/server.ta:280-300`，`State.busy` + `option.Some(pid)`）。

- **`ai send --wait /abort` 命中成功路径后仍会超时**：slash 的 result 帧带 `stopReason:end_turn` 但不是 `_turn_end`，`--wait` 只认 `_turn_end`（`acp/send-wait-turn-end` 的 `pending_after_prompt_result:true`），本次不改（DECISIONS「增补（2026-12-16）」已记）。

- **非 slash 文本在忙时被 busy-mode `reject` 拒绝的 error 帧仍被吞**：fire-and-forget 契约下非 slash 写完帧即退出，读不到该帧；要修得改 `done_before_ack` 契约本身，另开任务。

- 短窗是 hit 后的 2s 固定窗（不重试、不轮询）；server 真要 >2s 才回 slash 帧（当前不会）时，行为退回 fire-and-forget 并打印 ack，即回到修改前的可观测面。

增补（2026-12-29，双显回归）：P1-1 把 `AcpStart` 分支条件从 `if wait` 改成 `if wait || is_slash_text(text)`，意图是给非 `--wait` slash 挂读泵读回执，但该分支同时执行 `prompt_write_error`，把 `send_start` 同步路径已写出的 `session/new` + `session/prompt` 又写一遍 → server 把命令跑两次，hub 对每个 attach 的连接各广播一份 `agent_message_chunk` → TUI/watch 双显 `/session`、`/model`（run `a1798474981573-64327-1` 复现链实测：ACP 面 2 份、send 自身 1 份、ctl ring 0 份）。修法：`AcpStart` 分支只在 `wait==true` 写帧；非 `--wait` slash 只补挂读泵（`modules/transport/unix.ta reader_loop` 的 `queued` 缓冲保证晚挂读泵不丢早到帧）。向量 `acp/send-slash-reply` 新增 `prompt_frames:1` 断言钉死「非 `--wait` slash 恰写一次 `session/prompt`」。

## C 批（`fix/ta-acp-current-sid-steal`）—— ACP steer 取 sid 不再吞邮箱里排队的消息

实测锚点：run `a1797425511300-23178-1`（`ai run6`，opencode `deepseek-v4.1-flash`）。`~/project/tinyactor/tools/trace_decode ~/.ai/runs/a1797425511300-23178-1/trace-000001.bin` 解码（522 行）：第 1–3 个 `prompt` 事件的 `traceId = session-a1797425511300-23178-1-1797425511374`，第 4 个（`~/.ai/runs/...` 那条）`traceId = ""`，其 `llm_response_json` 即 `MissingSessionID`（"Request is missing x-opencode-session and cannot be routed efficiently"）。时间线：第 3 个 prompt 的 turn 在流式输出中被 `turn_end reason=cancelled`（`ts=1797425992`），同一秒第 4 个 prompt 进来 → ACP `busy → steer` 分支（`modules/acp/server.ta handle_prompt`，默认 `streamingBehavior=steer` → `steer_agent → rt_cancel + rt_enqueue`）。

根因：`src/main.ta acp_current_sid` 旧实现是 `send(sids, GetSid(self()))` + 裸 `recv()`。它的调用点是 ACP server actor 的 `enqueue` 闭包（`src/main.ta acp_runtime_with_registry`），steer 时该 actor 邮箱里正排着刚 cancel 的 turn 的 `TurnEventValue`，裸 `recv()` 把队首当 sid 读走 —— 事件丢一条，且 `types.Prompt` 的 `sessionId` 成了非字符串标签值；`modules/llm/client.ta auth_headers` 判 `str.length(session_id) > 0`，而 `str_length` 对非字符串返回 0（`vendor/tinyactor/lib/str.c:127`）→ 请求不带 `x-opencode-session` → MissingSessionID（`traceId` 取同一个 `sessionId`，故同一轮 trace 里显示为空串）。空闲 prompt 走 `handle_prompt → start_prompt`（sid 取 ACP `State`），不经该路径 —— 所以前 3 条 prompt 没事。Go 版 `GetSessionID` 是闭包取变量、不经 actor 邮箱，无此缺陷（TA 独有，非偏离）。

改法（与 `src/deps.ta once_get` 的 W16 同形：带标签回应 + 选择性 receive）：`GetSid` 应答改成 `SidValue(sid)`，`acp_current_sid` 用 `receive { SidValue(sid) -> sid }`；新增 `pub fn acp_sid_cell_new/set/get` 作测试入口（同 `deps.sid_box_new` 形制）。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|

| `acp/sid-cell-selective-recv`（内联，非 JSON 向量） | 实测（run `a1797425511300-23178-1` trace）+ 规格推导（W16 `once_get` 已登记的选择性 receive 契约） | 调用方邮箱里预塞 int + string 两条外来消息，`acp_sid_cell_get` 仍取到 cell 自身的 sid，两条外来消息按原序留在邮箱；`acp_sid_cell_set` 后再取到新值 | 无 | 4 条：sid 等值、外来 int 留在邮箱、外来 string 留在邮箱、SetSid 生效。变异（把 `acp_current_sid` 改回裸 `recv()`）实测 3 条红、exit 2（`/tmp/red_acp_wiring.log`） | `tests/acp_wiring_test.ta#run_sid_cell_steal_guard` |

未在本批处理的同类疑点（裸 `recv()` 在调用方 actor 上下文里等指定应答，邮箱有排队消息时同源可踩；本轮未触发、未验证，列此备案）：`src/deps.ta:287 agent_deps_current`（同样在 ACP server actor 的 `start_turn` 闭包里被调用）、`src/deps.ta:705 api_key_get`、`src/deps.ta:1161`、`src/deps.ta:2632`、`src/deps.ta:2719`、`src/deps.ta:3013`、`src/deps.ta:3365`、`src/deps.ta:3803`、`src/main.ta:2333 acp_history_wait`（有 catch-all 自旋，形式不同）。

## D 批（`fix/ta-trace-record-ceiling`）—— `llm_request_json` 全量可观测（环外旁路 + compaction 请求体）

来源：实测 run `a1797427714702-15327-1`（`~/.ai/runs/.../trace-000001.bin`） +
the request-size and ring behavior recorded below. See [historical porting decisions](https://github.com/tiancaiamao/ai/blob/048082910b859c8d12e042c1f7e0cf208f27261d/6/docs/upstream/DECISIONS.md)「增补（2026-12-17）」D-4/D-5/D-6。

### D-a · 超预算请求体的原文走环外旁路（`6/modules/trace/blob.ta`，新文件）

实测：run `a1797427714702-15327-1` 的 `llm_request_json` 只有两种形态——34–53 KiB
的**逐字**体（3/17 被环丢掉，见上文「环安全上限」）和 ~6 KiB 的 `digest` 摘要。
把 `max_event_bytes` 收到 32000 后逐字体必然走摘要，原文只剩 `body_sha256`，
中段消息无法取证（`messages` 摘要只有首 8 + 尾 8 条）。

改法（DECISIONS D-4 + D-5）：
1. `types.ta` 新增 `pub fn over_budget(fields)`——判据与 `normalize_fields` 同源
   （同一段 `normalize_raw` + `fits_budget`），回答「这份 fields 会不会被换成
   digest/clipped」。`normalize_fields` 拆出私有的 `normalize_raw` 供两者共用。
2. `blob.ta`：`enrich(trace_dir, event)` 只对 `llm_request_json` 且 `over_budget`
   的事件动作——把 `fields.json` 原文写 `<trace_dir>/blobs/req-<sha256 前 16>.json`
   （tmp → rename），给 fields 补 `json_blob`（相对 trace_dir）。同 body 内容寻址、
   天然去重；单 run 总量上限 64 MiB（`prune_to(dir, cap)`，按 mtime 从最旧删）。
3. `src/deps.ta` 唯一生产 emit 闭包 `trace_emit_prod` 包一层
   `trace_blob.enrich(trace_dir, event)`（`trace_dir` 在同一作用域）。

事件语义不变：`to_payload` 依旧把超预算的 `json` 换成 `digest`（`llm_request_v1`），
`json_blob` 经 `digest_fields` 的 `dict.merge(dict.remove(norm, "json"), ...)` 保留下来。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|

| `blob/enrich`（内联，非 JSON 向量） | 规格推导 + 实测 run `a1797427714702-15327-1` + DECISIONS D-4/D-5 | 200 字节请求体（装得进事件）→ 不写文件、不加 `json_blob`、原文留在事件里；40000 字节请求体 → 写 `blobs/req-<sha16>.json`、文件内容与原文逐字节相等、事件补 `json_blob`（与 `body_sha256` 前 16 位一致）、`to_payload` 的 fields 走 `digest:"llm_request_v1"` + `body_sha256` 相符 + `json` 字段消失；同一 body 再 enrich 不写第二份 | 无（文件名/字节/哈希逐个钉死） | 10 条：小体不进旁路、`json_blob` 内容寻址、文件逐字节等于原文、事件走 digest、`body_sha256` 与文件 sha 一致、digest 保留 `json_blob`、digest 丢掉逐字 `json`、enriched 事件 `to_payload` ≤ `max_payload_bytes()`、同 body 只写一份、同 body 复用同名 | `tests/deps_test.ta#trace_blob_vector` |

| `blob/prune`（内联） | 规格推导（单 run 总量上限 64 MiB 的裁剪分支） | 三条 40 KiB 请求体 → 三个 blob（总量 >60000）；`prune_to(dir, 60000)` 后总量 ≤60000 且文件数减少 | 无 | 2 条：三份 blob 各自落盘且总量 >cap、裁剪后总量 ≤cap 且文件数下降 | `tests/deps_test.ta#trace_blob_prune_vector` |

已知限制：`prune_to` 的 `cap` 参数只为让向量不必真写 64 MiB（生产只经
`prune(dir)` 走 `max_blob_bytes`=64 MiB）；`stat_mtime` 是**秒**粒度，同一秒内的
多份 blob 裁剪顺序不定（后果只是留旧不留新，总量仍收敛）；写盘失败不补事件
（事件无 `json_blob`，`body_sha256` 仍在摘要里）；blob 不进 Perfetto。

### D-b · compaction 的 ask/summary 也发 `llm_request_json`（`src/deps.ta`）

实测：`~/.ai/runs/a1797427714702-15327-1/trace-000002.bin` 里压缩只有
`llm_call` 的一对 B/E（span `auto-compaction-<sid>-ask|summary`），请求体
（system prompt / 压缩指令 / 待压消息）在 trace 里完全没有——而压缩是上下文
唯一变化点，最需要取证。

改法（DECISIONS D-6）：`llm_text_once_traced` 开头调 `compact_request_json`，
用 `providers.encode_request(api, req)`（`api` 取 `config.Model` 第 4 槽，与
`modules/agent/loop.ta:1933-1940` 主 turn 同一编码器）编码，发
`llm_request_json` / phase `I` / category `llm` / span `auto-compaction-<sid>-<source>`，
fields = `bytes`/`json`/`source`/`actor_pid`（`actor_pid` 与主 turn 同招：
`str.from_int(car(cons(self(), nil)))`）。
`TraceEvent.ts` 约定为字符串（`modules/trace/types.ta#TraceEvent`）；ask/summary 的
请求事件和 `llm_call` 共用整数毫秒时钟，发事件时转十进制文本。`deps_test.ta` 的
`f3a_ask_request_json_vector` 和 `f3a_compact_usage_vector` 分别验证请求事件和结束事件。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|

| `deps/ask-request-json`（内联） | 规格推导 + 实测（压缩 span 只有一对 B/E）+ 主 turn 形制 `modules/agent/loop.ta:1933-1940` | 一次 `deps_ctx_ask` 调用 → 恰好一条 `llm_request_json`，`source=ask`、span=`auto-compaction-s1-ask`、`category=llm`、phase=`I`、`bytes` 等于 `json` 字段长度、`json` 解析后含非空 `messages`、`to_payload` ≤ `max_payload_bytes()`；随后同一条 deps 跑真压缩 → 新增的 `llm_request_json` 里 `source=summary`，span=`auto-compaction-s1-summary`，`json` 长度 >1000 | 无 | 10 条：ask 只发一条、source/span/category/phase 四元组、`bytes` 与正文一致、正文是带 messages 的请求、事件不超环安全上限、summary 有请求体、summary 的 span 对得上、summary 正文是压缩提示 | `tests/deps_test.ta#f3a_ask_request_json_vector` |

### D-c · compaction 快照改存「压缩后的可见消息」（修 resume 后压缩失效）

实测锚点：run `a1797427714702-15327-1`，session `session-a1797427714702-15327-1-1797427714776`：
WAL `messages.jsonl:200` 有 compaction 条目（`snapshotRef` = `compactions/compaction_a1797434202227-15327-219.jsonl`、
`archived` 长度 0），快照文件 199 行、`[0]` 就是会话第一条 `<agent:runtime_state/>`、**没有摘要消息** →
`session/actor.ta:672 snapshot_join` 在 `snap_text` 非空时不合成摘要消息 → 新进程 resume 后
被压掉的 198 条旧消息整段复活（另一份快照 `compaction_a1797434962450-39423-97.jsonl` 299 行同病）。

根因：`src/deps.ta` 的 `wal_append` 闭包调 `session_actor.append_compaction(store, summary, json.JArr(nil), …)`
——`messages` 恒为空，session 侧于是回落 `state_messages(s)`（压缩**前**的可见消息）。
Go 传的是 post-compaction 消息（`pkg/app/rpc_app.go:186`、`pkg/app/rpc_message_handlers.go:97`），
canary 也随快照持久化（`pkg/compact/canary.go:37-40` + `FindCanaryValue` 的注释）。

改法（DECISIONS D-7/D-8）：
1. `modules/context/compact.ta`：`CompactEntry` 加第 5 字段 `kept : List(types.Message)`；
   `full_compact` 的 entry 构造移到 `output` 之后（传 `output`，含 hint + canary），
   `compact` / `idle_compact` 传同作用域的 `kept`（摘要 + 保留的近期消息）。
2. `modules/agent/loop.ta`：新增 `message_payload(m)`（`llm.Message` → 会话语义 payload，
   与 `append_wal_payload_at` 同形）/`kept_payloads`/`llm_call_json`；
   `append_compact_wal(st, …, archived, kept)` 语义加 `"kept"`（调用点 `:1871`）。
3. `modules/session/actor.ta`：导出 `message_json(payload, ts)`（`message_object` 的壳，
   Err → `JNull`）；`message_object` 的 metadata 组装改成统一收拢，新增
   `meta.agentVisible=false` → `message.metadata.agentVisible=false`。
4. `src/deps.ta`：`idle_wal_semantic` 加 `"kept"`（`compact_kept_json`：
   `agent_loop.to_llm_message` → `message_payload` → `session_actor.message_json`）；
   `wal_append` 闭包改传 `compact_kept_of(semantic)`（缺失/空仍回落 `json.JArr(nil)` = 改动前行为）。

语义里的 `kept` 只被 `wal_append` 读来写快照：**不进 WAL 正文**（`actor.ta:1106` 只写
`seq/snapshotRef/summary/timestamp/tokensBefore/type`）、**不进 trace 镜像**。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|

| `compact-kept`（内联） | 实测 run `a1797427714702-15327-1`（快照 199 行无摘要）+ 原版 `rpc_app.go:186` | 两条旧消息 → `append_compaction(…, kept=[摘要, 保留 1 条, hint, canary], …)` → **按 resume 路径**（同一份 fake FS 新开 actor，走 `visible_from_log → snapshot_join`）可见消息 = 那 4 条（role+text 逐条相等），旧历史不复活 | 无（逐条 role+text 钉死） | 4 条：压缩前可见 2 条、resume 后 4 条、逐条等于 kept、旧消息文本不出现 | `tests/session_test.ta#check_compact_snapshot_kept` |

| `compact kept`（内联） | 规格推导 + 原版 `pkg/compact/canary.go`、`compact_tools.go:59` | `deps.idle_compact_with` 的语义 entry 带 `kept`：首条是摘要（`The conversation history before this point was compacted…`）、倒数第二条是对 `<agent:hint>`、最后一条是 `<agent:canary value="…`；每条都能被 `format.decode_message` 读回；隐藏消息 encode 成裸 role + `metadata.agentVisible=false`、明文消息不带 metadata | 无 | 10 条（见下） | `tests/deps_test.ta#w6g_compact_kept_vector` |

已知限制（如实登记）：**TA 还没有 `metadata.agentVisible` 的读取方**——原版在「会话消息 → LLM 消息」
时按它过滤（`pkg/context/conversion.go:27 if !msg.IsAgentVisible() { continue }`），TA 这一步
（新 run 的旧 session 历史回灌）尚未实现，所以隐藏的 toolResult 目前 resume 后是可见的；
读侧过滤要和回灌一起做。（→ 已在 **D-e** 补齐：读侧 `modules/agent/hydrate.ta#role_of`
还原 `hidden:` 前缀，回灌挂在 ACP turn 入口 `acp_turn_hydrate`。）另一处口径变更：`tests/deps_test.ta` 的 W6-FINAL/F1
（「hidden result not archived」）原本把整条 compaction 语义 `json.write` 当 WAL 文本比对，
`kept` 进语义后改成只比 `archived`（断言的意图——隐藏 result 不进归档页、也不被当新消息重写——不变）。

### D-d · serve / acp 的 stderr 落盘 `<run>/stderr.log`（`6/bin/ai`）

来源：实测（现场 run 的 OOM 复盘 + `TA_ACTOR_HEAP=65536` 探针）。tinyactor 的现场
报告是 `write(2, …)` 直出进程 stderr 的（`vendor/tinyactor/src/scheduler.c`
`crash_report_write` / `gc_heap_report`，pin `49ca8c6`）：`** CRASH pid N: 'oom` + 调用栈、
`tavm: actor heap arena exhausted …`（含 `mailbox N msgs / N KiB`）、`arena walk` 类型直方图与
`largest:` 对象。`ai serve` 多为后台启动，stderr 丢失即第一现场永久丢失（watchdog 只在
`crash.log` 留一行 `actor OOM` 摘要）。改法见 DECISIONS D-9。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|

| `cli_stderr`（内联） | 规格推导 + 实测（DECISIONS D-9） | 假 tavm（`TINYACTOR_HOME` 指向临时目录）往 stderr 打两行（仿启动行 + 仿 `** CRASH …`）、把 stdin 搬 stdout、用**自己的 pid** 写 `run.json`、退出码 3。三次驱动 `bin/ai`：`serve`（run id 形制 `a1-<pid>-1`，走 pid 快路认领）、`acp`（run id `probe-run`，走 `grep run.json` 兜底认领）、`ls`（非拦截子命令） | 无（逐字比 stderr 文本、stdout 文本、退出码） | 13 条：三个子命令退出码都原样传回 `3`；`serve`/`acp` 的 stdout 逐字等于 stdin 的 JSON-RPC 请求（stdin→stdout 协议流未被劫持）；终端 stderr 仍收到那两行；`<run>/stderr.log` 逐字等于 stderr；`runs/` 下只有 run 目录、无 `.ai-stderr-*` 残留；`acp` 的 run 目录是 `probe-run`（与 pid 无关）；`ls` 不建 `runs/`（仍是 exec 直通，没有 tee） | `tests/cli_stderr_test.ta` |

变异验证（反空过）：把 `bin/ai` 换回 `git checkout` 版（无 stderr 捕获）重跑，2 条
`<run>/stderr.log` 断言 FAIL（其余 11 条仍 PASS，说明它们钉的是「不该变的行为」）。

已知限制（见 DECISIONS D-9）：进程**存活期**日志在 `<home>/.ai/runs/.ai-stderr-<run.json pid>.log`，
退出后才搬到 `<run>/stderr.log`（run 目录名是 run id，`bin/ai` 事前不知道，而 TA 侧无
`symlink`/`dup2` 可建软链或重定向）；子进程若留下攥着 stderr 的孙进程，FIFO 不 EOF，
`bin/ai` 等 2s 强制收尾。

### D-e · 新 run 起旧 session 的历史回灌 + `metadata.agentVisible` 读侧（`6/src/main.ta`、`6/modules/agent/hydrate.ta`）

来源：实测（现场 run `a1797434635841-39423-1` —— `run.json` 的
`"session": "session-a1797427714702-15327-1-1797427714776"` 是**旧 run** 的 session，
而 trace 里首个 `llm_request_json` 只有 4 条消息 / 4874 token；该 turn 跑了 7.5 分钟、
64 次 tool，几乎全用在 `ai history` 重建上下文）。改法见 DECISIONS D-10。

根因：历史回灌此前只挂在 ACP `session/load` 上（`handle_load` → `hydrate_session` →
`acp_load_hydrate`）。绕过 load 的路径（新 run 直接在旧 sid 上 `session/prompt` —— `ctl` 侧
`start_after_input` 每 run 造全新的 `session-<run_id>-<ts>`，`deps.set_session_id` 又会把
`run.json` 的 session 字段重写成旧 sid（`src/deps.ta:512 record_session_fs`），即使后续
load 失败也已改）首请求就只剩 system + 新消息；prompt 还会写进旧 session 的 WAL。

改法：
1. `src/main.ta`：新增 `pub fn acp_turn_hydrate(rd, registry, sid, sink) -> Bool` ——
   sid_box 与目标 sid 不等时先 `deps.set_session_id`（W4-6 唯一切换入口），再
   `session_actor.replay(store)`；WAL 无可回灌历史（`wal_has_history`：可见消息非空
   或 `lastCompaction.summary` 非空）返回 false 走原路径，否则 `acp_load_hydrate`
   （与 `/resume` 的 O5 同语义）。`acp_runtime_with_registry` 的 `start_turn` 闭包把它
   作为 hydrate 闭包传给 reuse broker。
2. reuse broker（`acp_reuse_start_one`）：registry **未命中**（= 本进程第一次为该 sid
   起 turn）时才调 hydrate，随后重查 registry 按常驻 actor 复用。水合在一只
   **一次性 actor**（`acp_hydrate_isolated`）里跑：它内部的裸 recv
   （`session_actor.switch_session` 的 `'ready`、`deps.agent_deps_current` 的
   `AgentDepsAsk` 回复）若在 broker 邮箱里跑，会把排队的 `AcpReuseStart` 当头弹掉
   （与 run `a1797425511300-23178-1` 的 steer 偷消息同型）。
3. `modules/agent/hydrate.ta`：`role_of(m)` —— `metadata.agentVisible == false` 时给 role
   还原 `hidden:` 前缀（D-8 读侧；下游 `visible_llm_messages`（`src/deps.ta:2295`、
   `modules/agent/loop.ta:1958`）据此过滤，对齐原版
   `pkg/context/conversion.go:27`）。`hydrate.ta` 不能 import `loop.ta`（循环），故本地
   定义同值常量 `HIDDEN_ROLE_PREFIX` 并注释指向写侧。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|

| `acp-wiring/turn-hydrate-old-session`（内联，非 JSON 向量） | 实测 run `a1797434635841-39423-1` + DECISIONS D-10 | 假 store（假 FS 造 WAL：user `OLD-HYDRATE-USER` / assistant `OLD-HYDRATE-REPLY` / `metadata.agentVisible=false` 的 `OLD-HIDDEN-NOTE`），`sid_box` 持**新 run** 的 sid，`acp_runtime` 的 `start_turn` 直接在旧 sid 上起 turn | 无（文本逐条钉死） | 7 条：turn 收敛、1 次真实 LLM 请求、首请求带旧 user、带旧 assistant、带本次 prompt、隐藏历史不进请求体（agentVisible=false 读侧）、`deps.session_id` 已切到旧 session | `tests/acp_wiring_test.ta#run_turn_hydrates_old_session` |

| `hydrate/agent-visible`（内联） | 规格推导 + 原版 `pkg/context/conversion.go:27` + D-8 | 同一 decode 入口：`metadata.agentVisible=false` → role `hidden:toolResult`；`agentVisible=true` → 裸 `toolResult`；无 metadata → 裸 `user` | 无 | 3 条（role 逐个相等） | `tests/hydrate_test.ta#check_hidden_visibility` |

变异验证（反空过）：把 `start_turn` 里的 hydrate 闭包换成 `fn() { false }` 重跑，
3 条 FAIL（「首请求带旧 user/assistant 历史」「sid_box 已切到旧 session」），
其余 4 条仍 PASS —— 说明那 4 条钉的是「不该变的行为」（turn 仍收敛、prompt 仍进请求、
隐藏消息仍被滤掉）。

已知限制（如实登记）：① 水合只判「本进程 registry 未命中」——同一进程里第二次为某 sid
起 turn 不再水合（常驻 actor 已在，上下文在内存）；② hydrate 在一次性 actor 里跑，多一层
spawn（每 sid 每进程一次）；③ `metadata.agentVisible=false` 之外，原版还有
`userVisible`/`priority`，本仓仍无读取方（隐藏口径只按 `agentVisible`）；④ WAL 全是隐藏
消息（可见 0 条）时 `wal_has_history` 仍为 false，走原路径（维持旧行为，不新起 actor）。

### D-f · watchdog 覆盖面（session owner + 每 sid 常驻 agent）+ 崩溃 live 快照（`6/modules/ctl/watchdog.ta`、`6/src/main.ta`）

来源：实测（现场 run `a1797434635841-39423-1` 的 `crash.log` 只有一行
`watchdog acp-server exited reason=crash:oom`）。`core_watches` 只挂五个核心 actor，
session owner 与每 sid 的常驻 ACP agent actor 都不在 watch 清单里，而两者正是当时的内存
嫌疑面。改法见 DECISIONS D-11。

改法：
1. `6/modules/ctl/watchdog.ta`：新增 `WatchAdd(name, pid, escalate)` + `pub fn add(...)`
   （运行期补挂）；DOWN 时先写退出行，再 `on_down(name, reason, escalate)`（每次 DOWN 都
   回调，含 normal），最后只在「非 normal && escalate」调 `on_crash(name)`；新增
   `start_with_down(on_down, on_crash, log_line, watches)`；`start` / `start_with` 返回
   看门狗自己的 pid。
2. `6/src/main.ta`：`pub fn session_watch(rd)`（D-11a）追加进 `core_watches`；
   `pub fn acp_agent_registry_watch(registry, wd)` + `acp_agent_count(registry)`，registry 在
   `AcpPutAgent` 里 `watchdog.add(wd, "agent/<sid>", pid, false)`（D-11b/c）；
   `pub fn snapshot_line(rd, acp_reg, name)` →
   `watchdog snapshot after=<name> wal_bytes=<n> compactions=<n> agents=<n>`，由
   `core_on_down` 在一次性 actor 里算完交给 `crash_logger(dir)`（D-11d）。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|

| `ctl/watchdog-crash-log`（既有 JSON 向量 + 本轮新增 4 条内联断言） | 实测 run `a1797434635841-39423-1` + DECISIONS D-11 | `watchdog.add(wd, "agent/sid-x", pid, false)` 补挂的 actor 崩溃；静态 watch `q3` 正常退出 | 无（文本逐条钉死） | 4 条：补挂目标崩溃落 crash.log（`watchdog agent/sid-x exited reason=crash:`，wait_log 轮询 + 落盘复读双验）、`on_down` 收到 `["q3|esc", "agent/sid-x|noesc"]`、`escalate=false` 的目标**不**触发 `on_crash`（回调收集器为空） | `tests/watchdog_test.ta#main` |

| `acp/actor-reap/registry-watch`（内联，复用 `actor-reap.json` 输入） | 同上 | 装配序同 serve：先 `watchdog.start`，再 `acp_agent_registry_watch(reg, wd)`，再喂 prompt 让 `AcpPutAgent` 注册常驻 agent，最后 `acp_agent_reap_no_wait` | 无 | 4 条：`acp_agent_count` == 1、registry 内有 agent、**agent 退出经 watchdog 落 crash.log 且名字带 sid**（`watchdog agent/<sid> exited reason=normal`）、turn 收敛 | `tests/acp_wiring_test.ta#run_registry_watch` |

| `acp-wiring/session-watch`（内联） | 同上 | 真 `session_actor.Store` 的 `RealDeps`；另造一个 store 为 nil 的 `RealDeps` | 无 | 5 条：`session_watch` 给出 `Watch("session", store_pid)`、store 为 nil 时不挂空 watch（0 条）、`snapshot_line` 带 `watchdog snapshot after=acp-server wal_bytes=`、带 ` compactions=0 agents=0`、**装配 glue `core_on_down(rd, reg, log)` 被调一次后 log 通道真的多出一行快照**（落盘轮询 100×10ms） | `tests/acp_wiring_test.ta#run_session_watch` |

变异验证（反空过）：
- `watchdog.ta` 里 `_ -> if escalate { on_crash(name) } else { 0 }` 改成 `_ -> on_crash(name)`
  → `FAIL - watchdog: non-escalating watch never calls on_crash: got agent/sid-x, want`
  （escalate 闸门被钉住）。
- `watchdog.ta` 里删掉 `on_down(...)` 调用 → `FAIL - watchdog: on_down names + escalate flags:
  got , want q3|esc|agent/sid-x|noesc`（on_down 通路被钉住）。
- `acp_agent_registry_watch` 改成空操作（不把 wd 交给 registry）→
  `FAIL - acp/actor-reap/registry-watch (agent 退出经 watchdog 落 crash.log（名字带 sid）):
  got false, want true`（补挂接线被钉住）。

已知限制（如实登记）：① **per-actor 的 heap/live 数值拿不到**——pin `49ca8c6` 的 tinyactor
没有把 per-actor heap 暴露给 TA（`vendor/tinyactor/src/builtin.c:240-259` 只有 9 个原语；
`gc_heap_report(Proc*)` / `Proc.mbox_bytes` 只在 C 侧 `ta.h:336/1152`），`vendor/` 不入库、
`make vendor` 会覆盖，所以快照只能记 TA 侧可观测量；逐 actor 的 arena/heap 直方图走 vendor
的 OOM autopsy（写进程 stderr → `<run>/stderr.log`，D-9 已落盘）。② 快照在一次性 actor 里
best-effort 写，真 OOM 时 `spawn` 本身可能失败，那就只剩退出行 + autopsy。③ 快照的
`wal_bytes` 是 WAL 文件字节数（不是 messages.jsonl 条数）。④ `acp_agent_count` 用
`recv_after(1000)`，registry 已死时 1s 内返回 -1，不重试。⑤ 本轮 `tests/acp_wiring_test.ta`
新增的两个场景排在文件末尾，机器负载高（load > 4）时 `feed_sequential` 的 10s 预算
（`fake_agent.wait_events(ff, n, 5000)` × 2）会不够——基线（未改代码）在同一台机器上
8 次里也出现过 1 次同样的 `crash-reap (crash 前对话正常收敛) got false`，属既有 load 敏感
flaky；因此 `run_registry_watch` 只喂 1 条 prompt（不是 10 条）。⑥ 手动起 `ai serve` 探活（隔离 HOME
`/tmp/ai6-wd7`，`acpSocket` 登记成功 = `serve_acp_socket` 的 Ok 分支、watchdog 已起）后
`ai kill`，run 目录里**没有** `crash.log`：干净停机时进程先退，watchdog 未必被调度到（改前改后
同一行为）。快照行只在真有 DOWN 时才落；这条端到端链路目前由单测覆盖（`watchdog_test` 的假
log + `run_session_watch` 的 `core_on_down` + `run_registry_watch` 的 registry 接线）。

### D-g · 恢复水合的上下文 = 压缩口径（`context_state`，DECISIONS D-12）

来源：实测 run `a1797473715452-33138-1`（把 `session-a1797427714702-15327-1` resume 后发一条
prompt）：首个 `llm_request_json` **341 条 / 592060 B**，`head` 里第一条用户消息是压缩前的
「你好」——压缩前的 199 条整段回来了。原版的口径是 `pkg/session/entries.go:163`
`buildSessionContext`：取最近一次 compaction → `resolveSnapshot` 的快照消息（压缩后的可见
消息，含摘要）→ 再追加 compaction 之后的 entry；**压缩前的 message 不进上下文**（S6 只保证
它们留在 WAL 里可读，`ai history` 照旧读得到）。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|

| `R/resume-compacted`（内联） | 实测 run `a1797473715452-33138-1` + 原版 `buildSessionContext` / `lazy.go:102-273` | 两条旧消息 → `append_compaction(summary, kept=[KEPT-RESUME])` → 一条压缩后消息，然后：`context_state` = 「快照 + 压缩后」；再 `ensure_fully_loaded`（模拟 `/messages`、`ai history`、UI history 回放把 store 升级成全量）后视图不变、而 `replay` 仍能读到旧历史（S6 不许改写）；`deps.cmd_resume` 端到端给 agent 的水合上下文含 KEPT/POST/摘要、**不含**旧消息 | 无（`\|` 拼接后逐字比） | 8 条：视图逐字、升级后视图逐字、全量状态仍含旧历史（S6）、resume ok、水合含 KEPT、含 POST、含摘要、不含旧消息 | `tests/deps_test.ta#w81_resume_compacted_vector` |

| `acp-wiring/turn-hydrate-compacted`（内联，非 JSON 向量） | 实测 run `a1797473715452-33138-1` + DECISIONS D-12/D-10 | 假 store 用 session_actor 的写 API 造 WAL：2 条旧消息 → `append_compaction(summary, kept=[用户/助手各一条])` → 1 条压缩后消息；**先 `ensure_fully_loaded`**（模拟 UI history 回放把 store 升成全量），`sid_box` 就持旧 sid（不切，所以 store 的状态就是变量），`acp_runtime` 的 `start_turn` 起 turn | 无（子串查） | 8 条：turn 收敛、1 次 LLM 请求、首请求带压缩后消息、带快照保留的用户消息、带压缩摘要、带本次 prompt、**不含**压缩前旧 user、**不含**压缩前旧 assistant | `tests/acp_wiring_test.ta#run_turn_hydrates_compacted` |

变异验证（反空过）：`main.ta` 的 `acp_turn_hydrate` 换回 `session_actor.replay` 重跑
`make test-module M=acp_wiring` → 3 条 FAIL（带快照里的保留消息、不含压缩前旧 user、
不含压缩前旧 assistant），其余 5 条仍 PASS。deps 侧：把 `src/deps.ta` 的 `context_state` 换回 `ensure_fully_loaded` 重跑
`make test-module M=deps` → 2 条 FAIL（`hydrated has kept recent message`、
`hydrated drops pre-compaction history`），其余 6 条仍 PASS。

| `R/resume-then-reads`（内联，非 JSON 向量） | 规格推导（读侧不裁剪的 S6 口径：读入口显式全量升级，`ai history` 只读 WAL/快照；D-12 水合口径的交点补集）+ 实测（见下变异验证） | writer store 在 fake fs 造已压缩 WAL：2 旧（wr-1/wr-2）→ `append_compaction`（wr-3，快照=摘要+KEPT，真实写侧形状）→ 1 压缩后（wr-4）；懒加载新 store 按字面顺序走 `/resume` → `/messages` → `/stats` → `ai history`：水合仍是压缩口径（不含旧消息）；`cmd_full_messages` 全量升级后逐字含旧 2 条 + POST（读侧不裁剪）；`command_stats` 与 /messages 同一 read_payloads（total==条数、compactions==1）；`main.history_run` read `--entry wr-1`（H2 `--session` 直达）命中旧 entry，list `--json --oldest-first` ids=[wr-1,wr-2,wr-4,wr-3:0,wr-3:1]（WAL 3 条 + 快照副本 2 条）；升级不污染 sid/store：sid_box 仍 w81-next、context_state 仍压缩口径、追加仍落被恢复 WAL | 无（逐字/子串查） | 20 条：resume ok、水合含摘要/POST/不含旧、/messages 逐字+计数、stats total/users/compactions、history read exit+寻址+内容、list exit+ids 逐字、stderr 静默、sid_box、升级后视图逐字+不含旧、追加落 WAL+replay 可见 | `tests/deps_test.ta#w81_resume_then_reads_vector` |

变异验证（反空过）：`src/deps.ta` 的 `cmd_full_messages` 改用 `context_state`（压缩口径
不升级）重跑 `make test-module M=deps` → exit 2，1 条 FAIL（`/messages is full
(S6: pre-compaction back)`）。把 `cmd_resume` 的水合源换回 `ensure_fully_loaded` 重跑 →
exit 2，3 条 FAIL（本向量 `hydrated drops pre-compaction history` + R12 既有 2 条）。

已知限制（见 DECISIONS D-12）：legacy compaction（无 `snapshotRef`）只回落「摘要 + 其后」；
旧版代码写的快照（压缩前消息）照旧复活，那是 `f2e1311` 的写入侧，本项只管读侧。

---

## fix/ta-legacy-snapshot — 旧版压缩快照读侧丢弃 + 尾窗首行 / 摘要回退 / `/compact` 快照摘要（DECISIONS D-13）

来源：PR #533（`bd73611`，D 批 + D-12）合入后的**端到端复验**。隔离 HOME（`/tmp/ai6-verify-00b6f9`）
+ fake LLM（`127.0.0.1:38931`）`/resume session-a1797427714702-15327-1-1797427714776` 再发一条 prompt：
首个 `llm_request_json` 仍是 **347 条 / 555433 B**，`[Previous conversation summary]` 出现 **0 次**，
`messages[1]` 又是 `<agent:skills>` 的压缩前消息 —— D-12 的口径修好了，但那个 session 的
compaction entry（seq 200）指向的 `compactions/compaction_a1797434202227-15327-219.jsonl`
**199 行全是压缩前消息**（首行 `<agent:runtime_state/>`，无摘要）。它是 #530（`5e8ab34`，
2026-12-17 09:37）之前的二进制写的：读侧无条件相信快照，旧格式把整段压缩前历史又灌回来了。
同一次复验还带出三个残留：serve 日志 4 次 `skip legacy WAL line in lazy window`（假警告）、
`hydrate.decode_history` 的摘要回退永不触发、`/compact` 的快照同样缺摘要消息。

| 向量 / 断言 | 来源 | 期望 | 规范化 | 关键断言 | 文件 |
|---|---|---|---|---|---|

| `legacy-snapshot`（内联）×8 | 真实 session `session-a1797427714702-15327-1` 的快照形状 + 语料统计（`~/.ai/sessions/*/*/messages.jsonl`：3656 个 compaction 快照，3547 摘要开头；107 非摘要开头且 entry `summary` 非空，全为 ta 旧版，349KB–936KB；2 非摘要开头且 `summary` 空） | 快照首行 `<agent:runtime_state/>`（非摘要）+ entry `summary` 非空 → 丢弃快照、warn、退化成 `[Previous conversation summary]\n\n` + `summary` + compaction 之后的 entry；同一 WAL 换成 `summary` 空的 legacy entry → 快照照用（无从区分，与原版一致） | 无（`\|` 拼接后逐字比） | 8 条：resumed chain 逐字、warned、old snapshot messages discarded、empty-summary keeps snapshot，以及**多次压缩**变体（快照首条是上一次压缩的摘要 `S-OLD`，当前 entry 带 `S-NEW`）的 stale multi-compaction snapshot dropped / S-OLD 不复活 / OLD-1 不复活 / S-NEW 可见 —— 判据升级为「摘要消息**且**内容包含本次 entry 的 summary 正文」（只判首行是摘要挡不住压缩过 ≥2 次的老会话） | `tests/session_test.ta#check_legacy_snapshot` |
| `lazy/tail-boundary-line`（内联）×3 | `pkg/session/lazy.go:141-147` 读侧事实 | 256KB 尾窗起点**恰好落在整行起点**，该行是该窗口里唯一的 compaction entry → 必须保留（否则窗口翻倍再读一次） | 无 | 3 条：尾窗长度恰好 262144、`read` 区间列表 = `[262144]`、visible chain 逐字 | `tests/session_test.ta#check_tail_boundary_line` |
| `hydrate/history-summary-fallback`（内联）×5 | 实测请求体 + `pkg/context/message.go:151` | `messages` 里有 `metadata.kind=runtimeState` 的消息时，`decode_history` 仍必须把 `lastCompaction.summary` 作为首条 `compactionSummary` 补上；已有摘要消息时不重复补 | 无 | 5 条：count、head kind、head summary、runtimeState 保留、对照组不重复补 | `tests/hydrate_test.ta#check_history_summary_fallback` |
| `deps/compact-small`（内联，扩展）×2 | 原版 `pkg/app/rpc_message_handlers.go:97`（RecentMessages 含摘要） | `/compact` 写出的快照首行是摘要消息（`The conversation history before this point was compacted …`），其后才是保留的近期消息；回复的 `-> M messages` 含摘要 | 无 | 新增 2 条：snapshot head is summary、snapshot keeps recent message（`Compacted: 1 -> 1` → `1 -> 2`） | `tests/deps_test.ta#w81_compact_small_vector` |
| `R/resume-compacted`（内联，`kept` 改真实写侧形状） | 同上 | `kept` 首条改成本就是摘要消息（真实写侧形状），水合视图 = 摘要 + KEPT + POST | 逐字 | 2 条视图断言随之更新 | `tests/deps_test.ta#w81_resume_compacted_vector` |

`tests/vectors/session/wal/legacy-load.json` 的 fixture 快照改成真实写侧形状（摘要消息开头）：
判据接在 `snapshot_join`，而这份无 `seq` 老 WAL 因为文件小于尾窗、由 lazy 尾扫的 `join_canonical`
拼接（不是 `legacy_fold`），原 fixture 里那条裸 `{"role":"user",…"text":"snapshot"}` 谁也不会写出来，
按新判据会被当旧版快照丢掉。改完 `messages` 仍是「快照那条 + after」，只是文本换成摘要消息。

变异验证（反空过，四次单独回滚后重跑对应模块）：

- `snapshot_usable` 恒 true → `make test-module M=session` 4 FAIL（legacy-snapshot 3 条 + 汇总）。
- `hydrate` 的 `has_summary` 换回 `kind(h) != "message"` → `M=hydrate` 4 FAIL。
- `scan_tail` 首行条件换回反的写法 → `M=session` 1 FAIL（`window reads: got 262144|262421`）。
- `/compact` 快照去掉摘要消息 → `M=deps` 2 FAIL（snapshot head is summary、reply 计数）。

端到端复验（修后，同一隔离 HOME + fake LLM）：首个 `llm_request_json` **152 条 / 242592 B**（修前
347 / 555433），`messages[2]` = `[Previous conversation summary]\n\n## Current Task …`，压缩前
`你好` 全消失，serve 日志 `skip legacy WAL line in lazy window` **0 次**（修前 4 次），
只有 5 次 `legacy pre-compaction snapshot ignored`。

## fix/ta-watch-timeout-hang — watch 收尾路径全部有界（B1 follow 不退出 / B2 非 follow 挂死）

根因（实测 + 源码定位）：CLI 收尾路径三处裸 `recv()` 无界阻塞——`client_fetch`/`client_fetch_count`
（src/main.ta，收尾取观察者结果）与 `is_done` 探测（modules/ctl/client.ta）。观察者无应答或主进程
邮箱队首滞留无关消息时，`wait_done` 之后整条收尾永不返回：B1 follow 打印超时 hint 后进程不退出；
B2 非 follow 无输出挂死。原版（Go subcommand/run/watch_model.go:440-454）无此问题：deadline 在
CLI 侧 select 里，超时只结束 watch 会话——hint 打印一次、exit 2，目标 agent 不受影响。

修法（规格推导，Go anchor watch_model.go:440-454）：

- `wait_done` deadline 优先：到期即 2（hint 由此打印一次），再读观察者 done/退出码。
- 探测协议 `ClientDoneReply(done, code)` 携带最终退出码 + `recv_after(100)` 有界（原版无探测
  进程，此为 TA 双进程形态的等价物；done=false 时 code 恒 0）。
- `client_fetch`/`client_fetch_count` 改 `recv_after(200)` + deadline（无 --timeout 时 60s 安全
  网）兜底 0，收尾绝不无界阻塞。

偏差登记（对 Go）：

1. Go `select` 在 done 与 timer.C 同时就绪时随机取分支；TA 取确定性的 deadline 优先（follow
   超时 tick 与 CLI deadline 同源同时长，谁先到都以超时收口）。
2. 非 follow 空闲 agent 实测：回放完成后干净 exit 0（Go 同）。B2 报告里「超时 message」形态只在
   观察者无应答时出现，现被有界收口为 hint 一次 + exit 2，不再挂死。
3. finish 路径 recv 队首无关消息按 catch-all 丢弃（进程即将退出，语义安全；原版邮箱语义不同）。

实测（6/bin/ai 对 serve agent a1797862541855-83062-1，2026-12-22）：

- 非 follow `watch --timeout 6s`：EXIT=0 DUR=2s，stderr `ctl: __seq:0`（修前：挂死无输出）。
- follow `watch --follow --timeout 5s`（turn in flight）：stdout 43 条实时 update，stderr hint
  **一次** `--- timeout after 5s: ...`，EXIT=2 DUR=6s（修前：打印 hint 后永不退出）。
- plain `watch --follow`（turn 完成中）：43 条 update + TurnEnd(seq 86) + `ctl: __seq:86`，
  EXIT=0 DUR=4s。
## fix/ta-dogfood-provider-resilience —— run 2d9bd5 发现 1+2：失败 turn 的回放显形 + 流中一次恢复

Dogfood run 2d9bd5（provider-resilience & error surfacing）的两条 6/ 侧修复。
发现 1 的 live 路径已由 B 批 P1-1 修掉（`_error` + 失败 `_turn_end`、watch exit 3）；
本次修的是**回放/冷 watch 路径**（`ai watch` 冷启动、attach、`--follow` 的 replay 段），
以及发现 2 的流中整流恢复。

| 向量 ID | 来源类型 | 来源 | 归一化 | 断言 | 向量文件 |
| --- | --- | --- | --- | --- | --- |
| `agent/llm-error-partial` | 运行事故 + 原源码 | run 2d9bd5：mid-stream 失败（已有部分 delta）时 `error_result` 只落部分文本且 `stopReason="stop"`（成功标记），失败原文在持久化中不可见，watch 回放把失败 turn 渲染成干净 done；对齐 `sanitizeMessageForNonSuccessStopReason`（`pkg/agent/tool_guard.go:352-396`）——保留已有内容、失败说明追加其后（`\n\n` 前缀）、stopReason 保持非成功值；规则 `docs/modules/04-session.md` R4.12 | `drop:ts`, `sort:fields` | 事件 `TurnStart/TextDelta/Error/TurnEnd(error)`；WAL 恰两条；失败 assistant 的 `wal_block_summaries` = `text:PARTIAL ,text:\n\nconnection reset by peer`（两块：部分文本 + 失败说明）、`wal_stop_reasons` 第二位 = `error`、`wal_meta` 第二位 = `""`（partial 非空 → 无 empty_response） | `tests/vectors/agent/llm-error-partial.json`；`tests/agent_test.ta` run_vector |
| `acp/replay-stop-reason-set`（新增 `error-terminal` / `error-terminal-partial` 两 case） | 原源码 + 规格推导 + 实测反证 | run 2d9bd5 实测：冷 `ai watch` 对失败 turn 回放出 `_turn_end reason="done"`、`--pretty` 打 `ai: turn complete`、exit 0（live 同一 turn exit 1 + 失败原文）；对齐原版 stopReason 成功域（`tool_guard.go:330-343` `isSuccessfulStopReason`：`stop/tool_calls/toolUse/length`）——`error` 属非成功域，回放侧据此合成失败 `_turn_end`；实现锚点 `src/main.ta` `acp_turn_end_rev`（原 `acp_turn_complete_rev` 改返回收尾原因串）+ `acp_error_text_of`（失败原文 = 最后一个非空 text 块剥 `\n\n` 前缀） | 无 | `error-terminal`：单块失败说明 → variants `user_message_chunk, agent_message_chunk, _turn_end, available_commands_update`，`_turn_end` success=false、error=失败原文；`error-terminal-partial`：`[部分文本, "\n\n失败说明"]` 两块 → 两段 `agent_message_chunk` + 失败 `_turn_end`，error 只取追加块（剥 `\n\n`） | `tests/vectors/acp/replay-stop-reason-set.json`；`tests/acp_replay_test.ta#run_stop_reason_set`（接受面扩 `turn_end_success`/`turn_end_error` case 键） |
| `scenarios/transport-error-wal`（期望同步） | 同上 run 2d9bd5 | 失败终态 WAL assistant 的 stopReason 从 `stop` 改为 `error`（同 `agent/llm-error-partial` 的形状规则，head 阶段失败无 partial → 单块失败说明） | 既有 | `wal_stop_reasons` = `["", "error"]`；其余断言不变 | `tests/vectors/scenarios/transport-error-wal.json` |
| `agent/llm-error`（期望同步） | 同上 | 无 partial 的错误终态：文本不变（整条即失败说明），仅 stopReason `stop` → `error` | 既有 | 新增 `wal_stop_reasons` = `["", "error"]` | `tests/vectors/agent/llm-error.json` |

实现锚点（发现 1）：`modules/agent/loop.ta` `error_result` → `append_wal_error`（专用
payload：stopReason=`error`，content = [partial?] + [`\n\n`+失败说明]；内存态
`llm.Message` 文本同形拼接，下一 turn LLM 上下文与原版 sanitize 后的消息一致）；
`src/main.ta` `acp_turn_end_rev`（Bool → 收尾原因串：`""` 未收尾 / `done` / 失败原文）
+ `acp_error_text_of`；`acp_history_from_messages` 末尾按非空原因合成
`HistoryTurnEnd(<原因>)` → `protocol.replay_step` 的既有映射（非 done →
`turn_end_update(false, <原因>)`）→ 客户端既有失败渲染（`ai: turn ended with error: …`
+ exit 3）。**客户端零改动**——live 路径 P1-1 的失败形状在回放侧复用。

**与原版的关系（发现 1）**：原版 `replayHistory` 从不合成 `_turn_end`（只在 live
流里发），ai6 的合成帧是既有扩展（W2-4b）；本次只是把合成帧的成败判定从
「stopReason 白名单」扩成「白名单 ∪ error 终态」，失败时带原文，不新增帧种类。

**events.jsonl 镜像（`mirror_error`）不改**：`ctl` 面 `agent_end` 行的 `error` 字段
仍是常量 `"error"`（W3-2 的 reason→两字段映射，ORIGIN 既有条目）；失败原文的持久化
通道是 session store 的 assistant 消息（本修复），镜像行语义与原版 `run.go mirror`
对齐，不混入原文。

实现锚点（发现 2）：`modules/llm/client.ta` `retry_stream(kind, body, phase, deps, req,
caller, attempt, start)`——流中失败（本次 attempt 已发射过 delta）的唯一恢复入口：
attempt < max_retries(kind) 时发 Retry(outcome="scheduled", emitted=true) +
`types.StreamReset`，退避后以同一 `start` 锚点开新 attempt（总时限共享，预算不延长；
timeout/transport 上限均为 1 → 恰一次恢复；总预算耗尽时 attempt_request 在连接前
直接终态——R2.11-D 既有行为，`llm/transport/total-timeout` 锁定）。接入四个 emitted
失败分支：sse_loop 的读超时 / 读错误 / 未知结果臂、end_body 的 chunked 错误 /
chunked eof / 普通 eof 臂。恢复预算耗尽时 emitted 路径维持「只有终态 Error」形态
（不发 exhausted Retry）。`modules/agent/loop.ta` consume 新增 `llm.StreamReset` 臂：
清 st_text/st_thinking/st_calls（StreamReset 不外发给 Agent 调用方，如 llm.Start）。
fake_llm 新增 `mid-eof` 模式（tests/fake_llm.ta，头 + 两帧 delta 无终止帧即断开），
scenarios_test 的 make_scripts 同步识别。

| 向量 ID | 来源类型 | 来源 | 归一化 | 断言 | 向量文件 |
| --- | --- | --- | --- | --- | --- |
| `llm/transport/mid-stream-reset-retry` | 运行事故 + 原源码 | run 2d9bd5 发现 2 + 原版 auto-retry 意图（`pkg/agent/llm_retry.go`）且消除其重复发射缺陷；docs/modules/02-llm.md R2.11 | `trim:trailing` | 事件 `start,h,e,retry:scheduled/1/1/transport/body/true/0,stream_reset,h,e,l,done`——旧 attempt 的 l 丢弃（断开前只送达 h/e），新 attempt 整段重发 h/e/l；`Start` 是 stream() 入口的一次性事件、不随 attempt 重发（与既有 retry() 路径同构）；requests=2、connects=2、starts=1 | `tests/vectors/llm/transport/mid-stream-reset-retry.json`；`tests/llm_test.ta` run_transport_retry_vector |
| `scenarios/mid-stream-reset-retry` | 运行事故 + 原源码 | 同上的 agent 层语义：最终 WAL assistant 只含新 attempt 文本 `FINAL-ANSWER`（StreamReset 已清 loop 部分状态）；规则 docs/modules/02-llm.md R2.11 × 06-agent.md StreamReset 不外发 | `drop:ts`, `sort:fields`, `loopback-port`, `fixed:apiKey`, `inline:sse` | 事件 `TurnStart,TextDelta:h,TextDelta:e,LlmRetry:1/1/50000000/transport/body/true（场景 deps 退避基数 50000000ms，sleep 注入为 no-op）,TextDelta:FINAL-ANSWER,TokenUsage,TurnEnd(done)`；wal_details 第二条 = `assistant\|FINAL-ANSWER\|\|`（无 h/e 拼接）；wal_stop_reasons `["","stop"]`；llm_calls=2；两次请求 messages 相同（部分输出不进上下文）；turn 恰一次 | `tests/vectors/scenarios/mid-stream-reset-retry.json`；`tests/scenarios_test.ta` make_scripts `mid-eof` 分支 |
| `llm/error/mid-stream-eof`（期望同步） | 规格推导 + 运行事故 | 同上：流中 EOF 先恢复一次；恢复预算耗尽后第二次仍流中 EOF → 终态 Error 保持 phase=body 语义（attempt 2/2，见 run_terminal_error_context 的 2/2 断言）；旧语义（流中 EOF 直接终态）是本修复消除的缺陷 | `drop:error_message`, `trim:trailing` | events `start,h,e,l,retry:scheduled/1/1/transport/body/true/0,stream_reset,h,e,l,error:transport`；starts=1、terminals=1、has_done=false、requests=2 | `tests/vectors/llm/error/mid-stream-eof.json`（modes `["eof","eof"]`，run_scripted_vector 因单连接假设废弃删除，改走 run_transport_retry_vector） |
| `llm/transport/stream-timeout-reset-retry`（原 `total-timeout` 重构） | 运行事故 + 原源码 | 流中 chunk 超时（余量充足的确定性构造）→ retry_stream 恢复 → attempt 2（silent）再次超时且恢复预算耗尽 → Retry(exhausted) + 终态 Error。原 total-timeout 向量（总预算恰好耗尽时恢复的形状）因 budget==0 与 1ms 的 ms 取整竞态不可确定性断言（实测两种形态都出现：直接终态 / 恢复后 exhausted），由本向量取代；budget==0 门本身由 head-timeout-shared-budget（头阶段）锁定 | `trim:trailing` | events `start,h,e,retry:scheduled/1/1/transport/body/true/0,stream_reset,retry:exhausted/1/1/timeout/head/false/0,error:timeout`；requests=2、connects=2、starts=1 | `tests/vectors/llm/transport/mid-stream-reset-exhausted.json`（modes `["mid-eof","silent"]`，chunk 200ms / total 100s；首 attempt 用 mid-eof——断开不占住 fake 的单线程 serve 循环，attempt 2 的请求记录因而在终态断言前落盘） |

`terminal_body_eof_case`（tests/llm_test.ta，终态文本契约）同步：phase=body 的
`unexpected eof [phase=body …]` 终态现在出现在恢复后的 attempt 2 再次流中 EOF 时，
attempt 文本 1/2 → 2/2，其余上下文（provider/model/api/url）不变。

## issue #518：compaction 事件携带 CompactionInfo（2026-12，agent/acp/ctl/deps）

原源码锚点：`pkg/agent/event.go:77-92`（`CompactionInfo` JSON，字段序
type/auto/before/after/error/trigger/summary/tokens_before/tokens_after/truncated_count，
全字段 omitempty）；`pkg/agent/loop_state.go:96-190`（in-loop Start `{auto?,before,trigger}`、
失败 End `{auto?,before,error,trigger}`、nil-result End `{auto?,before,trigger}`、成功 End 全形
`{type,auto?,before,after,trigger,summary,tokens_before?,tokens_after?,truncated_count?}`）；
`pkg/agent/loop.go:207/221/280`（trigger=pre_llm_threshold/context_limit_recovery auto=true、
manual_command auto=false）；`pkg/app/rpc_message_handlers.go:36-56,87,105`（compactNow：
Start 恒发，End 经 defer 恒发——成功补 `after`、失败补 `error`，均为稀疏形状）；
`pkg/app/idle_compact.go:22-26`（idle → `compactNow("idle", auto=true)`）；
`subcommand/run/tui/event_parser.go:639-664`（watch TUI `_compaction` 文案，
`modules/acp/client.ta` `pretty_compaction` 逐字对齐）。

实现口径（`modules/agent/loop.ta` `compact_info_start/compact_info_end/compact_info_end_success`，
`src/deps.ta` idle/manual 路径复用同一组构造）：

- `CompactionStart(info)` / `CompactionEnd(info)` 的 info 为上述形状 JSON；acp/ctl 层无损透传
  （同 LlmRetry 的 meta，不在中间层重拼字段）。ctl wire 事件由 `{type,summary}` 改为
  `{type,info}`（仅进程内 round-trip，无持久化格式变更）。
- in-loop 失败路径现在也发 `CompactionEnd`（此前 ai6 只发 `CompactionStart`+`Error`）——
  这是对原版 `loop_state.go:115-123` 的**对齐**，修正旧登记（上文 `agent/compaction#failure`
  行与 §W6-D2 相关描述以本节为准）。
- **偏离 1（错误文本保真）**：原版失败 End 的 `error=compactErr.Error()`（LLM 错误原文）；
  ai6 `ctx_compact` 只回 kind，`compact_error_text` 把 `failed` 映射为 `compact-llm-failed`、
  其余 kind 原样透传，底层错误原文不透出。
- **偏离 2（手动手/压缩与 ForceManual）**：手工 `/compact` 排队 flag 经 `deps.ta`
  `with_manual_compact_flag` 投出新增决策变体 `context.CompactDecision.ForceManual`
  （原版 `loop.go:280` 直接 `performCompaction("manual_command", false, ...)`；ai6 的 decide
  接缝无 trigger 参数，只能以独立变体区分 trigger/auto）。`ctx.CompactDecision` 新增变体，
  `modules/context/compact.ta#check` 对 ForceManual 兜底同 Force。
- **偏离 3（type/truncated_count 恒缺省）**：ai6 无 mini 压缩，`type` 恒 `"major"`、
  `truncated_count` 恒 0 恒缺省；原版仅在 mini 压缩时取非缺省值。
- 手工/idle 空闲路径（`cmd_compact_manual`/`idle_compact_with`）的事件以
  `TurnEventValue(self())` 回投命令闭包所在 actor：acp server → `_compaction` 帧
  （hub broadcast 到全部 slot，`ai watch` 实时可见）；ctl server → ring + broadcast
  （`ServerEvent` 同路，无 ack）。wrapper actor 转发 TurnEventValue 到 holder。
- 手工/idle 成功 End 为 compactNow 稀疏形状 `{auto?,before,after,trigger}`（无 summary/tokens_*），
  与 in-loop 成功 End 全形不同——两边分别对齐原版 `rpc_message_handlers.go:87` 与
  `loop_state.go:165-186`。

向量更新：`tests/vectors/agent/compaction.json#failure_case`、
`tests/vectors/agent/compaction-fail-hard.json` 增加 `CompactionEnd`（error 变体）；
`tests/vectors/ctl/set-config-auto-compaction.json` `flag_boundary` 由 `force` 改
`force-manual`（decision 名可观察面）；`tests/deps_test.ta#f3c` 两条硬编码期望同步；
`tests/scenarios_test.ta` / `tests/deps_test.ta` / `tests/agent_test.ta` 的事件
label/detail 匹配改为携带 arity 的构造子模式。实机验收（tmux：serve/watch/send，
auto 与 manual 两路）见 PR 描述；trace 镜像 `compaction_start`/`compaction_end`
（`loop.ta` `emit_event_mirror`）不携带 CompactionInfo 字段，与原版
`pkg/agent/agent.go:235-262` 一致（仅 event_at）。
## fix/watch-live-fanout — #544 watch TUI 事件流停摆（legacy turn 事件接入 ACP live 面）

根因（实测冻结现场 run `a1798005012749-32492-1` + 沙箱复现）：watch TUI（非 follow）
对**非本连接发起**的 turn 只拿 replay 快照后即退——两层缺陷叠加：①legacy turn 事件
（`serve --input-file` 首轮、legacy `send`）的唯一汇入点是 `holder_loop` → ctl 总线，
acp_server actor 永远收不到，hub 的 `route_update`/`broadcast_all` 因此没有 live 数据源
（W15-fix4 条目的「仍开放」项）；②`watch_loop` 非 follow 在 load result 即
`watch_finish`（登记过的偏差「回放完即退」，正是停摆表象的代码化）。

修法（原源码 + 规格推导，Go anchor `subcommand/run/watch_model.go` TUI attach 分支
「回放后持续刷新」+ W15-fix4 镜像的对偶面）：

1. **holder → acp_server live fanout**（`src/deps.ta` `forward_acp` + `SetEventAcp` +
   `wire_acp_event_fanout`；`src/main.ta` `serve_acp_socket`/`acp_register_and_listen`
   各一行装配）：holder 每条 legacy 事件在投 ctl 总线（`deliver_event`）的同时转发
   已登记的 acp_server pid；acp_server 走既有 `handle_agent_event` 适配并经 hub 广播
   `session/update` 给所有 slot（无 slot 时零开销）。holder pid 不进 RealDeps（W8-1
   窄值纪律），由 wrapper 新增 `EventHolderAsk/Reply` 一问一答取得。ACP 自身发起的
   turn 不经 holder（W15-fix4 mirror 直投），无双份。
2. **非 follow 与 follow 同生命周期**（`modules/acp/client.ta` `watch_loop`）：load
   result / load error 后不再退出，统一继续收 live update 到 turn 收口（turn_end 分支
   本就与 follow 无关地收口，退出码沿用 followWatchExitCode）。原「回放完即退」偏差
   条目随之解除（`acp/watch-exit-code` 来源与断言已更新）。

思考链 parity（issue 附带项）：已在树——`modules/llm/sse.ta` `reasoning_content` →
`types.ThinkingDelta` → mirror → ctl 广播（legacy watch 原样可见）→ `modules/acp/
protocol.ta` `agent_thought_chunk` → watch 客户端 `ThinkingDelta` + `--pretty` 渲染
thinking 块，无新改动。

模块级回归：`tests/deps_test.ta#holder_fanout_vector`（双投断言：ctl `ServerEvent` 面 +
acp `TurnEventValue` 面；`wire_acp_event_fanout` 登记；未登记 acp pid 时旧行为不回归）；
`tests/vectors/acp/watch-exit-code.json` 新增两条非 follow 用例（load 失败继续 live、
load result 后 live 到 turn 收口，均 exit 0）。

实测（沙箱 `/tmp/ta544`，fake LLM `reasoning_content`+`sleep 25` 工具，2026-12）：
非 follow `ai watch --id ta544c` 先 attach（replay 3 条）再 `ai send` 起 turn——
全程持续刷新：`ThinkingDelta("let me think about this task", seq 4)`、`ToolStart(bash
sleep 25, seq 5)`、`ToolEnd(seq 6)`、`TextDelta("sleep finished", seq 7)`、
`TurnEnd(done, seq 8)`，`ctl: __seq:8`，EXIT=0（修前：mid-turn attach 得 `ctl: __seq:0`
立即退出且无 live 事件）。

## 运行时内窥 socket（TA 专属新增；原版无此项，不称「等价」）

来源：实测（2026-12，feat/ta-inspect-serve 分支）+ 规格推导（tinyactor feat/inspect
`docs/inspect-design.md` §5.5/§5.7；上游 main 尚未合入，vendor pin 到 feat/inspect
@0a00cbe）。

**行为**：`ai serve` 启动成功后在 run 目录开 `inspect.sock`
（`paths.inspect_socket`，与 control.sock 同级），入口 `src/main.ta`
`real_serve_started`：`inspect.serve_unix(...)`，best-effort——开失败不阻塞 serve。
观测入口：`tinyactor attach <run-dir>/inspect.sock ps|where|mem|vm|flame`。
原版（Go）无此通道（Go 侧无对应物），属 TA 专属能力增量，不是行为等价项；
Go 树不受影响。依赖契约：vendor pin 由 `main@49ca8c6` 升至
`feat/inspect@0a00cbe`（inspect 合入上游 main 后应改指 main）。

实测向量：serve 起来后 `ls ~/.ai/runs/<id>/` 可见 `inspect.sock`；
`tinyactor attach ... ps` 列出全部 actor（39 procs，wait_recv 态、mbox 0）；
`vm` 返回 active_procs/nworkers/rq_count；`mem --top 3` 返回 peak RSS +
arena sum + top actors；`where 7` 返回栈帧 `deps.prefix_freeze_loop`（D11
prompt-prefix 冻结 actor 的活体栈——外窥时代只能靠 lsof/trace 反推的路径从此可直视）。
��
Go 树不受影响。依赖契约：vendor pin 由 `main@49ca8c6` 升至
`feat/inspect@0a00cbe`（inspect 合入上游 main 后应改指 main）。

实测向量：serve 起来后 `ls ~/.ai/runs/<id>/` 可见 `inspect.sock`；
`tinyactor attach ... ps` 列出全部 actor（39 procs，wait_recv 态、mbox 0）；
`vm` 返回 active_procs/nworkers/rq_count；`mem --top 3` 返回 peak RSS +
arena sum + top actors；`where 7` 返回栈帧 `deps.prefix_freeze_loop`（D11
prompt-prefix 冻结 actor 的活体栈——外窥时代只能靠 lsof/trace 反推的路径从此可直视）。

## 跨连接 steer / abort 候选向量

来源：规格推导（用户确认 cancel-and-redirect；`docs/design/rpc-protocol.md`）。候选：跨连接 steer 取消活动回合、收尾后优先启动且各请求响应独立；显式 follow-up FIFO 不取消；跨连接 `/abort` 仅取消；取消 `task_wait` 不终止后台任务。实现后以具体向量替换或补充引用。

实际向量（规格推导：`docs/design/rpc-protocol.md`；无归一化）：

- `tests/acp_server_test.ta#run_cross_connection_steer`：两连接分别提交活动 prompt、follow-up 和 steer；非 owner `session/cancel` 无效，steer 取消当前回合并排在 follow-up 前，三个请求 ID 各自得到响应。
- `tests/acp_server_test.ta#run_cross_connection_abort`：另一连接发 `/abort`，断言触发 cancel 并返回该命令的响应。
- `tests/acp_server_test.ta#run_streaming_behavior`：未绑定桥也等待当前回合终结后启动 steer，而非直接向 agent 入队。`run_cancel` 继续覆盖 owner cancel；`run_queue` 覆盖 follow-up 响应。
- `tests/task_control_test.ta` 已覆盖取消 wait 不声称任务完成；尚无此变更下运行中后台任务继续执行的端到端向量。

- 实测 `TMPDIR=/tmp TINYACTOR_HOME=/tmp/tinyactor-c3ae37 make -C 6 test-acp`：`tests/acp_smoke.sh` 两条真实 Unix socket 连接复用请求 ID，覆盖跨连接 steer 取消、followUp 排队顺序、响应归属及三个不同 turn_id；跨连接 /abort 后新 prompt 仍可完成。长 TMPDIR 超出 Unix sun_path 时必须先缩短测试 HOME 路径。
- `tests/task_wait_interrupt_smoke.py`（`make test-acp`）：离线假 LLM 与真实后台 worker 分别验证 cancel 和 steer 打断活动 `task_wait` 后，原任务仍为 running、最终正常退出且只执行一次。

| `config/provider-inheritance` | 原源码 | `pkg/config/models.go` 的 `LoadModelSpecs`、`firstNonEmpty`：模型级非空值优先，否则继承 provider，去除首尾空白。 | `sort:fields`, `trim:trailing` | `tests/vectors/config/provider-inheritance.json` | 覆盖继承、覆盖及空值回退。 |


## Codex 运行时兼容候选

用户要求 Codex 实际可用；对照 `pkg/config/models.go:LoadModelSpecs`、`pkg/auth/netutil.go:NewHTTPClient`、`pkg/llm/codex_request.go` 和 `pkg/llm/openai_responses.go`，待分别补充代理、请求及 SSE 离线向量并验证。OAuth 自动刷新仍未实现。

| `llm/sse/codex-responses` | 原源码 | `pkg/llm/openai_responses.go:responsesParser.handle` | `drop:ts` | `tests/vectors/llm/sse/codex-responses.json` | Responses 文本、工具调用和终止事件。 |

| `llm/transport/codex-path` | 原源码 | `pkg/llm/codex_request.go:responsesEndpoint` | `trim:trailing` | `tests/vectors/llm/transport/codex-path.json` | Codex Responses 端点。 |

### Trace 工具镜像默认降噪

来源：规格推导 `docs/modules/08-trace.md` R8.16–R8.18；实测 `modules/agent/loop.ta#emit_event_mirror`。`tests/trace_test.ta#run_noise_defaults` 断言两个镜像默认关闭、event 组可显式开启，工具 span 和诊断事件仍开启；`trace/events-toggle` 与 `deps/trace-events-settings` 覆盖 default 重置和配置入口。有意偏离旧默认集。`tests/llm_test.ta#run_tool_args_lossless` 按 OpenAI 和 Codex wire 协议断言原始参数中的高精度数值和重复键字节不变，不假设 provider 缓存实现。

- `llm/transport/response-failed` — 规格推导：Responses `response.failed` 是终态错误，保留服务端消息，不因 EOF 重试。
- `context/W6-F1` — 规格推导：压缩 canary 清理只能移除内部标记，不得删除引用标记的普通消息。
- `llm/codex-damaged-history` — 实测 run `a1798524782273-58147-1`：Codex 拒绝无对应调用的工具结果；无配对项以标注文本保留。
- `llm/sse-remote-error` — 实测 run `a1798524782273-58147-1` 的重发响应及 Responses `response.failed`：错误帧为终态并传递消息。

## issue #617 — register `tool_loop_guard_triggered` in the production trace catalog (default-on, suppressible by name)

Source: [#617](https://github.com/tiancaiamao/ai/issues/617); follows the P0-2 deviation row "trace registration".
Spec derivation + anchor check: `git show 2868ba89:pkg/traceevent/config.go` has no
`tool_loop_guard_triggered` (`IsEventEnabled` is always false for unregistered names), so the Go
original emits at `loop_state.go:256` but its production path filtered it as well; TA registering
it is a **deliberate deviation** (diagnostics visible by default). ACP `_loop_guard` stays reserved
and unemitted — that is what the RPC design says.

**Change**: `modules/trace/config.ta#known_events()` registers the event after
`tool_call_unresolved`. Per `modules/trace/config.ta#expand` it is in no selector group
(`group_members` untouched) and not in the default-off list → on by default, covered by
`all`/`default`, and toggled individually only by its exact name (`enable`/`disable
tool_loop_guard_triggered`). Expected CSVs updated in
`tests/vectors/deps/trace-events-settings.json` and `tests/vectors/trace/events-toggle.json`
(group rows correctly still exclude it); `docs/modules/08-trace.md` R8.16 catalog count 32→33;
`docs/modules/06-agent.md` R6.25 tail rewritten to registered.

**Test vectors**:

- `tests/deps_test.ta#w12_guard_prod_filter_vector`: the production filter observation point
  (`deps.prod_emit_step`, the same function the serve assembly closure calls) asserts default-on
  plus disable/enable by exact name flipping exactly this event (3 assertions).
- `tests/daily_smoke.sh` STEP 4a (L3, real `serve` + fake provider): nine consecutive identical
  reads trigger the guard; `check-trace` uses the repo-pinned `trace_decode` to read the real ring
  and asserts exactly 3 `tool_loop_guard_triggered` with reason=7/8/9 consecutive, call_count=1,
  hard_abort=F/F/T, feedback_attempt=1/2/0. In the [failing CI smoke](https://github.com/tiancaiamao/ai/actions/runs/52696522365/job/163085534625),
  no compaction inquiry was sent, so the scripted `reject` intended for that inquiry answered
  the guard recovery request instead. The fixture now uses `contextWindow=20000`, lifting
  the soft threshold to 5000 tokens, above the context measured at the recovery boundary
  on CI and locally. It scripts no compaction reply and asserts exactly 14 base requests
  plus one per extra turn. Dedicated L1 vectors cover compaction inquiries. When
  `EXTRA_TURNS>0` forces a ring wrap, early events may be evicted, so the guard assertion runs
  only in the unwrapped case and prints a skip otherwise.

**Red/green evidence** (`TINYACTOR_HOME=…/ta-root/vendor/tinyactor`, no `TA_LOOSE`): removing only
the config.ta registration line → `make test-module M=deps` exit=2 (`FAIL - #617 guard event on by
default`, disable-by-name unknown), `make smoke` exit=2 (`SMOKE-FAIL: loop guard events (#617):
got=[]`); after restoring → `make test-module M=deps|M=trace|M=agent` exit=0 (8/22/34 vectors
PASS), `make smoke` exit=0 (`GUARD-OK events=3
fields=reason/call_count/hard_abort/feedback_attempt`), `make origin-check` exit=0,
`git diff --check` exit=0.

## fix/acp-observability — #546 `ai acp` 单 Hub 化：stdio 的 turn 能被 `ai watch` 看到

**现象**（用户验收场景，`~/project/ai-benchmark` 的 `make bench` 走 `ai acp`）：`ai ls` 能看到
run，但 `ai watch --id <run>` 只有冷开场——stdio 侧 prompt 的 `session/update` 一条都到不了
UDS 观察者；且该 run 没有 `events.jsonl`，非 follow 的 watch 连回放都没有。

**根因**（原源码推导，`src/main.ta` 修前 `git show HEAD:src/main.ta`）：`real_acp` 先调
`acp_register_and_listen(rd)`，后者 `hub.new_acp()` + `unix.listen(sock, h)` 建**第一个** Hub 与
ACP server（`start_bound_acp(rd, rt, hub.conn_of(h), true)`），`run.json` 用的还是当场
`ctl.deps_new_id(cdep)` 生成的新 id；紧接着 `real_acp` 又 `acp_runtime(rd, self())` +
`start_bound_acp(rd, rt, acp_io.start_conn(), false)` 给 stdio **单独**起第二个 ACP server
（不过 Hub）。两条入口各自一个 server 实例、stdio 连 Hub 都不经过，`route_update` 扇出只覆盖
UDS 那批连接，因此 stdio prompt 的 `session/update`/`_turn_end` 对 `ai watch` 完全不可见。
`deps.build_with_warn("", acp_io.log)` 走 `serve_mode=0`，不建 run 上下文（无 `run_id`、无
`events.jsonl`、trace 落全局目录），且 run 目录名与 `run.json` 的 id 也不是同一个。

**修法**：
1. **单 Hub + 单 ACP server**（`src/main.ta`）：`acp_register_and_listen` 先 `unix.listen(sock, h)`，
   再 `hub.add_conn(h, acp_io.start_conn())` 把 stdio 注册成**同一个 Hub** 的 slot（UDS 连接由
   `unix.accept_loop` 自行 `hub.add_conn`），只 `start_bound_acp` 一次；stdio slot id 交给
   `AcpStdioExit` 轮询 actor（100ms，Hub 无连接移除回调，轮询是必要的），stdio EOF/读失败即宿主
   收尾。UDS 监听失败回落为「仅 stdio 直连一个 ACP server」的 `real_acp_stdio`，可用性不变。
2. **ACP 也建 run 上下文**（`src/deps.ta` 新增 `build_acp`）：`serve_mode=2` → 建 run id、写
   `run.json`、镜像 `events.jsonl`、挂 per-run trace 环（`build_common` 的条件由 `serve_mode == 1`
   放宽为 `!= 0`）；`acp_register_and_listen` 的目录改用 `deps.run_id_of(rd)`，run 目录与
   `run.json`/`events.jsonl` 落点一致。
3. **无 id 响应回发起连接**（`modules/transport/hub.ta`）：parse 失败的 `-32600` 帧 id 为
   `json.JNull`，按修前 `route_out` 的「无 id ⇒ 广播」分支会被丢掉/广播。`Inbound` 对非对象行登记
   哨兵 `Route(0, idx, ...)`（请求 uid 从 1 起编号，0 不冲突），`route_out` 在 `id` 不可路由时查该
   哨兵：只写回发出坏行的那一个连接、随即消费路由，其余连接零帧，响应文本原样不改写。

**Test vectors**：

- `tests/vectors/hub/parse-error-back.json`（id `transport/hub-parse-error-back`）+
  `tests/acp_hub_test.ta#test_parse_error_back_to_sender`：A 发坏行、server 回无 id `-32600` →
  只有 A 收到该帧、B 零帧；同一流再发一条无主错误帧必须被丢弃（哨兵已消费）。
- `tests/acp_smoke.sh`：①「malformed JSON -> -32600」在修前 stdio 收不到响应（`read_frame timeout`）；
  ②UDS 段新增「stdio turn observable on control.sock」——stdio 发 prompt、旁路 UDS observer 收到同一
  turn 的 `agent_message_chunk`（fake 文本 `STDIO-OBSERVED`）与 `_turn_end`；③run 目录 `events.jsonl`
  出现 `agent_end` 行。

**Red/green 证据**：

- Hub 规则：`git checkout modules/transport/hub.ta`（撤哨兵改动）后 `make test TESTS="tests/acp_hub_test.ta"`
  exit=2 → `FAIL - parse error: frame back to sender: got , want {"error":{"code":-32600,...}}` 与
  `FAIL - parse error: ownerless frame dropped: got 0, want 1`；恢复改动后同一命令 exit=0（`acp_hub: PASS`）。
- 单 Hub / run 上下文：撤 `src/main.ta` + `src/deps.ta`（保留 hub 改动以隔离归因）后 `make build` +
  `TMPDIR=/tmp/s bash tests/acp_smoke.sh` exit=1 → `CHECK-FAIL: stdio turn observable on control.sock`
  （observer 侧 `observed=[]`，stdio 的 turn 一帧不达）；恢复后 49/49 checks passed。

**门禁**：`make test-module M=agent` exit=0（34 vectors）、`make test` exit=0（5721 条 ok）、
`make test-scenarios` exit=0（12 executed, 0 failed）、`make smoke` exit=0（8/8 + task wake）、
`make test-acp`（`TMPDIR=/tmp/s`，macOS 默认 TMPDIR 使 sun_path 超限）exit=0（49/49 + task_wait_interrupt）、
`make origin-check` exit=0（rule-vector-check 405 vectors / 112 rules covered）、
`sh scripts/test-install.sh` exit=0、`go test -mod=mod ./...` exit=0。

**实机验证**（`~/project/ai-benchmark`，`make bench-task AGENT=<本 worktree>/bin/ai`）：

- `TASK=001_fix_off_by_one MODEL=ollama/local` → `passed: true` / `verify_exit_code: 0`；
  `TASK=017_indentation_preservation MODEL=ollama/local` → `passed: true`；
  `TASK=001_fix_off_by_one MODEL=zai/glm-5.3-flash` → `passed: true`。
- `TASK=003_refactor_duplicated_code MODEL=zai/glm-5.3-flash`：`ai ls` 全程 `running`；
  `ai watch --id <run> --follow --pretty` 挂上后实时收到用户 prompt 回显、30 条
  `tool: … start/done`（read/bash/write）、最终 assistant 文本与 `ctl: ai: turn complete`，
  以 `_turn_end` 干净收尾（末行 `__seq:1558`，watch exit 0）；bench 结果 `passed: true` /
  `verify_exit_code: 0`。修前同场景 `ai watch` 只有冷开场、看不到任何 turn 内容。
- 附带观察：默认模型（openai-codex）因 `usage_limit_reached` 无法跑（环境配额，与本修复无关）；
  bench 结束后 runner 关闭 stdin，acp 进程退出但 run.json 不写最终状态，`ai ls --all` 收敛为
  `failed`——这是修前就有的行为（`acp_finish` 从不写终态），本次未改。
