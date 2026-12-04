# test-strategy —— 三层验证门与「规则 → 向量」契约（设计契约）

> **来源**：`docs/upstream/top/test-strategy.md`（原版 ai @ `ae5b307`），核实见
> `docs/upstream/analysis/test-strategy.md`；决定依据见 `docs/upstream/DECISIONS.md` §P2
> （「`test-strategy.md` 文件表大面积过时：`make test` 实为 `go test ./pkg/... -timeout 30s`；E2E 默认 provider 与文档写法冲突」）
> 与仓库 `AGENTS.md`「验证纪律」。ai6 现状锚点：`docs/modules/09-test-harness.md`、`Makefile`、`tests/e2e/README.md`。
>
> 本文件是**契约**：写测试分层目标形态、断言来源与门禁语义，不写测试实现。
> 原版文档的文件表、命令表与 CI 阶段大面积过时，只取仍然成立的分层思想、fake 形态、smoke 覆盖项与 flaky 处理原则。
> 有意偏离集中在 §7，并同步登记 `tests/ORIGIN.md`。

---

## 1. 不变量（违反即为 bug）

| # | 不变量 | 原版锚点 |
|---|---|---|
| T1 | **三层门按顺序且逐层收窄**：L1 模块向量 → L2 内核场景（fake LLM/tools）→ L3 真实 smoke / 真模型 case。任一层失败不得被下一层的通过掩盖。 | `Makefile:15-16`（单测入口）、`pkg/e2e/doc.go:1-9`（E2E opt-in）；ai6 `docs/modules/09-test-harness.md:94-102` |
| T2 | **每个向量必须有 `id` / `module` / `source` / `normalize` 四个字段，并在 `tests/ORIGIN.md` 有同 ID 条目**；缺失则加载阶段失败，不运行。 | ai6 `docs/modules/09-test-harness.md:19-62`、`Makefile:23-35`（origin-check） |
| T3 | **断言来自原版行为或明确写进设计文档的推导**，不来自实现现状；「规格推导」必须在备注写清用户/设计约束。 | ai6 `AGENTS.md` 验证纪律、`docs/modules/09-test-harness.md:63-73` |
| T4 | **归一化只消除与被测行为无关的差异**（时间戳、字段顺序、HOME/pid/socket 路径）；不得掩盖事件顺序、载荷内容或副作用次数。 | ai6 `docs/modules/09-test-harness.md:75-85` |
| T5 | **原版 `make test` 作用域是 `./pkg/...` + 30s 超时 + coverage**，不是文档写的 `./...`；照抄文档命令会断言错入口。 | `Makefile:15-16` |
| T6 | **原版合并硬门是 `pkg/` 82% 覆盖率且排除 `pkg/app/`**，不是文档写的「regression 100% 独立阶段」；不要迁移错门槛。 | `Makefile:40-56`；`.github/workflows/ci.yml:36-40` |
| T7 | **E2E 是 opt-in、不进 `make test` / CI**，端点不可达或无模型时 **skip 而不是 fail**；测试进程黑盒驱动真二进制。 | `pkg/e2e/doc.go:1-9`；`pkg/e2e/scenarios_test.go:81-97`；`Makefile:63-64` |
| T8 | **E2E env 契约只有真实读取点**：`E2E_BASE_URL`、`E2E_MODEL`、`E2E_ALLOW_UNREACHABLE`；`E2E_PROVIDER` / `E2E_API` / laguna 偏好是文档幻觉。 | `pkg/e2e/scenarios_test.go:45-97`；`pkg/e2e/README.md:28-32`（`E2E_API_KEY` 只在 README，无代码读取点） |
| T9 | **ACP stdio 与 Unix socket 生命周期是两条独立入口**，都要覆盖；不能只测一条就说协议门通过。 | `pkg/protocol/acp.go:3-6`；`pkg/e2e/acp_lifecycle_test.go:40-41`；ai6 `tests/acp_smoke.sh` |
| T10 | **修 bug 立刻加回归 case**：原版在 bug 修复后写 regression guardrail；ai6 在每次真实使用 bug 修完追加 L1 向量或 L3 case。 | `test-strategy.md:235-245`（When to Write Tests）；ai6 `tests/e2e/README.md:45-50` |
| T11 | **不写「自洽但不等价」的测试**：ai3/ai5 曾有几百个通过的测试，仍无法证明与原版等价；每条断言必须可回溯到锚点。 | ai6 `docs/modules/09-test-harness.md:127-132` |
| T12 | **L1/L2 不执行真实危险命令、不依赖真实 provider 或网络**；进程与文件副作用只能经 fake 记录。 | ai6 `docs/modules/09-test-harness.md:87-92`；`pkg/e2e/e2e_test.go:29-55`（真二进制只属 L3） |

## 2. L1 —— 模块向量（目标形态）

输入是一个向量 JSON + 模块规则；输出是该向量的 `PASS`/`FAIL` 与 diff。L1 的职责是把
「某个模块做对了」变成可重复、可定位、可追溯的机器判定（`docs/modules/09-test-harness.md:3-9`）。

```json
{
  "id": "llm/sse/simple-delta",
  "module": "llm",
  "source": "pkg/llm/types.go GetEventType() + fake server 实测 2026-11-21",
  "normalize": ["drop:ts", "sort:fields", "round:ts=ms"],
  "input": { "api": "openai-completions", "script": "responses/simple-delta.sse" },
  "expect": { "events": ["start", "text_delta:h", "text_delta:e", "done"] }
}
```

`ORIGIN.md` 条目格式（`docs/modules/09-test-harness.md:63-73`）：

```
| 向量 ID | 来源类型 | 来源 | 归一化规则 | 备注 |
```

| 来源类型 | 合法条件 | 例子 |
|---|---|---|
| `原源码` | 原版 `file:line` 或符号，可只读核对 | `pkg/llm/types.go:181-220` 的 `GetEventType()` |
| `实测` | 写明确切命令与注入条件 | 真 `ai acp` + 429 注入脚本 |
| `规格推导` | 备注写明是哪条用户/设计约束 | `KeepRecentTokens=20000`（Q6） |

门禁：

- `make test-module M=<name>`：只跑 `tests/<name>_test.ta`，用于定位单模块回归。
- `make test`：所有模块 + 故意注错的 sanity fixture；失败报告必须含 `vector id` / 观测点 / `got` / `want` / `diff`（`docs/modules/09-test-harness.md:121-124`）。
- `make origin-check`：逐向量检查必填字段与 ORIGIN 同 ID 条目（`Makefile:23-35`）。
- 任一向量缺来源 → 整批失败；**禁止自动重写期望值**，行为变更须先改 source 锚点、再改向量、再在 ORIGIN 备注原因与日期（`docs/modules/09-test-harness.md:121-124`）。

L1 覆盖的是模块文档中的可观测规则（`docs/modules/01..10` 的 R 编号），不是函数覆盖率百分比。
原版文件表（`test-strategy.md:25-65`）多数路径已迁移或不存在，只能当作关注面的提示，不能当断言依据。

| 模块（L1 入口） | 关注面（来自 `docs/modules/*`） | 原版可核对锚点 |
|---|---|---|
| config | 路径优先级、role、skill 索引、warnings | `pkg/config/config.go:183-190`（`ResolveConfigPath`） |
| llm | SSE 分片不变性、tool_call_delta、错误分类 | `pkg/llm/types.go:181-220`；`pkg/llm/client_test.go:348-361` |
| tools | bash argv/timeout、guard、路径、截断 | `pkg/tools/bash.go:254`；`pkg/middlewares/destructive_guard.go:10-47` |
| session | append-only、entry 形状、恢复 | `pkg/session/session.go:552-635`；`pkg/session/entries.go:33-47` |
| context | token 估算、压缩切分 | `pkg/context/token_estimation.go:10-20` |
| agent | 双层循环、cancel、队列 | `pkg/agent/agent.go:481-524`；`pkg/agent/loop.go:207-221` |
| ctl / acp | 控制面、ACP 帧与 Catalog | `pkg/protocol/acp.go:231-252`；`pkg/protocol/acp_test.go:22` |
| trace | 事件字段与顺序 | `pkg/traceevent/config.go:183-238` |

失败报告的最小字段（`docs/modules/09-test-harness.md:121-124`）：`vector id`、观测点
（`events` / `requests` / `file` / `proc_calls`）、`got`、`want`、`diff`。
缺少任一项的报告不算有效失败证据，不能据此「改断言让它变绿」。

sanity 向量是**负例演练**：故意注错的 3 个 fixture 用于证明「失败会被发现且只影响本模块」，
不计入通过率（`docs/modules/09-test-harness.md:125`）。把它们当真实回归会掩盖真正的问题。

## 3. L2 —— 内核场景（fake LLM + tools）

L2 验证**跨模块组合后的时序与状态**：真 agent loop + 脚本化 LLM + fake 工具/WAL/trace，不连真模型。

fake 契约（`docs/modules/09-test-harness.md:87-92`）：

| fake | 行为 | 断言点 |
|---|---|---|
| `fake_llm.ta` | 本地 server 按调用序号返回脚本 SSE；把每次请求完整 body 追加到记录文件；可注入断连/429/延迟 | 请求体逐字（前缀、messages 顺序、tool_result 回喂），事件序列 |
| `fake_proc.ta` | 记录 `{argv,stdin,cwd}`，返回脚本化 `{code,stdout,stderr}`；**绝不执行真实危险命令** | ProcCall 恰好 1 条、cwd 是 `currentWorkdir` |
| `fake_session.ta` | 记录 `wal_append` entry，提供 `replay` | WAL 行数只增、`TurnEnd` 后落盘一次 |
| `fake_clock` / `fake_ids` | 固定时间、按调用序发 ID | 可复现的排序与快照文件名 |

场景必须覆盖的规则（来自 `docs/modules/06-agent.md`，不是自造Case）：

1. 内层工具回合循环：LLM 流 → 聚合 tool_call → 并发执行 → 回喂 → 再次 LLM；内层**不发 `TurnEnd`**。
2. 外层完整 turn：队列 + cancel；内层结束后**恰好一个** `TurnEnd(reason)`，唤醒等待者。
3. `maxTurns` 计内层工具回合数，默认 0 = 不限。
4. steer = cancel 当前回合并把新 prompt 置于队首；follow-up 在 turn 结束后消费。
5. 前缀缓存硬指标：同一 session 的请求前缀逐字相同；压缩 ask 的请求前缀与正常 turn 一致；
   不在 turn 中途重排 system / 前缀内容（DECISIONS 附加约束）。
6. `/resume` 水合后第一条 LLM 请求带旧历史（`architecture.md I5`）。
7. 工具输出截断/守卫：UTF-8 边界安全、marker 与原内容、退出码语义不变。
8. trace 事件顺序与 WAL 落盘顺序（`architecture.md §7` 的三种投影）。

每个 L2 场景用一个脚本化 LLM 序列 + 一个 fixture 工作目录，断言的是**事件序列**而不是
「最后文本对不对」。场景失败时保留 requests 记录与 trace，供定位是哪一轮请求体变了。

| 场景 | 脚本序列 | 关键断言 |
|---|---|---|
| 单次文本 | `text_delta` → `done` | 恰好 1 个 `TurnEnd(done)`，无 `ToolStart` |
| 工具回合 | `tool_call(bash)` → `tool_result` → 文本 | 内层 2 次 LLM，外层 1 个 `TurnEnd` |
| 工具错误 | `tool_call(bash:false)` → 文本 | `ok:false` 被回喂，turn 仍 `done`，退出码未伪装 |
| 并发工具 | 2 个 tool_call 同轮 | `ToolStart` 2 条，回喂按 tool_call id 对齐 |
| cancel | 流中途发 cancel | `TurnEnd(canceled)`，WAL 只追加一次 |
| steer | 流中途发新 prompt | 当前回合取消 + 新 prompt 置队首，后续 turn 只处理一次 |
| follow-up | turn 结束前入队 | 下一 turn 消费，不丢失、不重复 |
| `/resume` | 新会话带上旧 session 水合 | 第一条 LLM 请求含旧历史，前缀逐字一致 |

脚本序列的来源必须是 `docs/modules/06-agent.md` 的规则或原版对应行为（`pkg/agent/agent.go:481-524`），
不能用「我觉得应该这样」补齐。否则会产出 T11 所禁止的自洽测试。

命令：`make test-scenarios`（`Makefile:55-57`）。
通过条件：场景内所有跨模块顺序断言成立；任何「看起来对但请求体不同」的结果都算 FAIL。

## 4. L3 —— 真实 smoke 与真模型 case（目标形态）

L3 分两类，都不能进 L1/L2，也不能互相替代。

### 4.1 本地 smoke（无真模型）

入口：`make smoke`（`tests/daily_smoke.sh`，真 `serve/watch/send/kill` + 临时 git 仓库）与
`make test-acp`（`tests/acp_smoke.sh`，真 fd 进程 + 假 LLM provider）。目标形态（`docs/modules/09-test-harness.md:94-120`）：

1. fake LLM 脚本三轮：第 1 轮 `read` tool_call → 第 2 轮 `edit` tool_call → 第 3 轮文本 `done`。
2. 独立 HOME/配置启动 `ai serve`，断言 id-file 出现且 JSON 合法。
3. `ai watch --follow` 断言包含 `ToolStart(read)`、`ToolStart(edit)`、`TextDelta(done)`、`TurnEnd(done)`，TurnEnd 后退出 0。
4. `ai send --wait` 只在第二/第三轮完成后返回；`ai kill` 先 cancel、等 `_turn_end`，再退出，且不影响其他 run。
5. 断言临时文件被改、WAL 可 replay、trace 每行可解析。
6. stdio ACP 与 Unix socket 两条入口分别覆盖（T9）。

### 4.2 真模型 case 银行

入口：`make test-e2e` / `python3 tests/e2e/run_cases.py`（`Makefile:67-75`）。
判据必须包含**任务结果正确性**，不只是流程完整性（`tests/e2e/README.md:1-9`）：

- case 字段：`id`、`origin`、`prompts`、`answer.must_contain/must_not_contain`、`tool_error_allowlist`、
  `max_tool_calls`、`fixture`、`verify_files`、`cleanup_files`。
- 对所有 case 强制的通用不变量：NDJSON 可解析、每个 prompt 恰一个 `TurnEnd(done)`、
  非白名单 `ok:false` 一律 FAIL、session 目录有非空 UTF-8 WAL、收尾后 run 不再 running。
- 报告落 `tests/e2e/reports/<ts>/<case>.md`，含回答全文与逐条检查结果。

报告最小形状（`tests/e2e/README.md:1-9`）：

```
# <case id>
- origin: <原版锚点 / 用户验收场景>
- model: <provider/id>
- verdict: PASS | FAIL | SKIP
## answer
<回答全文，原样保留>
## checks
- [x] TurnEnd(done) 恰好一次
- [x] must_contain: <fact>
- [ ] verify_files: <path> <失败原因>
```

`verdict` 不能只由「进程退出码 0」推导；答案断言与通用不变量全部成立才算 PASS。

- 每个真实使用暴露的 bug 修完必须新增回归 case（`tests/e2e/README.md:45-50`）。

flaky 处理原则（对齐原版「不可达则 skip」而非「重试到绿」）：

| 情形 | 处理 |
|---|---|
| 模型端点不可达 / 无模型配置 | skip，非零退出不是失败（`pkg/e2e/scenarios_test.go:81-97`） |
| 模型措辞随机变化 | 断言选必含的可验证事实（路径、数字、原样标记串），不放宽成「随便有输出」（`tests/e2e/README.md:51-55`） |
| 真并发导致的时序抖动 | 用 fake 在 L2 复现并断言顺序；L3 只断言最终状态 |
| 断言因实现变更失效 | 先核对来源锚点，再更新 case 与 ORIGIN；**不得直接改断言让它变绿** |

隔离要求：临时 HOME + 独立 `models.json`，避免污染用户配置（`pkg/e2e/acp_lifecycle_test.go:23-35`；`pkg/e2e/README.md:37-41`）。
原版用 `-cover` 构建子进程并以 `GOCOVERDIR` 汇总（`pkg/e2e/e2e_test.go:29-55,81-104`）；这是原版事实，ai6 是否迁移见 §7。

## 5. 断言来源规则与禁止事项

规则 → 向量登记约定（`docs/modules/09-test-harness.md:3-9,19-62`）：

1. 模块文档每条行为规则（R 编号）与本节每条不变量（T 编号）都应能映射到至少一个向量 ID。
2. 向量 `source` 字段与 `tests/ORIGIN.md` 条目必须同 ID、同来源描述；`make origin-check` 是机器门。
3. 有意偏离必须进 ORIGIN 的「有意偏离原版」段，注明理由；**不能把偏离写成「与原版等价」**。
4. 实测类向量写明命令与注入条件；规格推导类向量写明用户/设计约束；原源码类向量写明 `file:line`。
5. 归一化只能删除无关差异；事件顺序与副作用次数属于被测行为，不进归一化清单。

明确禁止：

- **自洽但不等价的测试**：只用自己实现产生的输出当期望值，即使全绿也不能证明对齐原版（T11）。
- **改断言让它变绿**：失败先报告真实命令、退出码与关键输出；行为变更需先改 source 锚点。
- **把过时文档当断言源**：原版 `test-strategy.md` 的文件表、`benchmark/`、`E2E_PROVIDER`/`E2E_API`/laguna 偏好均无代码支撑（analysis §B/D/E）。
- **在 L1/L2 跑真实危险命令或连真 provider**（T12）。

## 6. 可观察行为（验收向量来源）

| # | 可观察行为 | 观察方式 |
|---|---|---|
| O1 | 任一向量缺 `source` 或 ORIGIN 条目 → `make origin-check` 非零退出且不运行该向量 | 删除一条目后运行命令 |
| O2 | 任一模块向量 FAIL → `make test` 非零，失败输出含 id/got/want/diff | 注入错误向量 |
| O3 | `make test-module M=llm` 只跑 llm 入口，不影响其他模块报告 | 命令输出 |
| O4 | fake LLM 每次请求的完整 body 可回放，断言前缀逐字相同 | 读记录文件 |
| O5 | L2 场景里内层工具回合不发 `TurnEnd`，外层每 turn 恰发一个 | 事件序列断言 |
| O6 | smoke 中 `watch --follow` 在 `TurnEnd(done)` 后退出 0，`send --wait` 不被提前唤醒 | CLI 输出与退出码 |
| O7 | `kill` 先 cancel、补 `Command canceled.` / `_turn_end` 后退出，其他 run 不受影响 | 多 run smoke |
| O8 | 真模型 case 的答案断言失败时 case FAIL，且报告含回答全文 | 跑一个必含事实不成立的 case |
| O9 | 端点不可达时 E2E skip（非零退出不算 FAIL；原版开关 `E2E_ALLOW_UNREACHABLE=1`，ai6 尚未接） | 无模型环境跑 runner |
| O10 | `--json` / stdout 只有数据、诊断走 stderr，可被 `jq` 解析 | 管道解析 |
| O11 | 每修一个实战 bug 都有新增回归 case 或向量 | ORIGIN / cases git 历史 |
| O12 | L1/L2 的 fake_proc 记录到 ProcCall，但文件系统无真实副作用 | 检查 `tests/tmp` 以外目录未变 |
| O13 | 顺序断言不会因为归一化而被抹掉：把两条 `ToolStart` 对调必须 FAIL | 注入乱序事件 |
| O14 | 工具请求体在并发回合后仍与 tool_call id 一一对应，不串位 | 2 个 tool_call 的 fake 记录 |
| O15 | cancel/steer/follow-up 场景各自产生唯一的 `TurnEnd(reason)` | trace 事件序列 |
| O16 | 同一 session 的请求前缀在工具回合前后逐字相同（DECISIONS 附加约束） | requests 记录 diff |
| O17 | 报告目录含每个 case 的 markdown，且 `answer` 全文非空 | 检查 `tests/e2e/reports/<ts>/` |
| O18 | 任一失败 case 的退出码非零，但其他 case 仍执行完并各自报告 | 注入一个必失败 case |
| O19 | 临时 HOME / 工作目录在 case 之间不互相污染 | 在 case A 写文件，case B 看不到 |
| O20 | 把某向量的 `source` 字段删掉后 origin-check 与 make test 都失败 | 删除字段后运行 |

## 7. 有意偏离（同步 `tests/ORIGIN.md`）

| # | 偏离 | 理由 |
|---|---|---|
| A1 | 采用 ai6 的三层门与 ORIGIN 追踪，**不迁移**原版独立的 regression 阶段与 `TestRegression001..012` 命名（原版 010 实际不存在） | 原版文档与代码冲突；ai6 以向量 ID + `source` 追踪来源，语义等价但命名不等价，须登记 |
| A2 | 覆盖率硬门**延后补，不是不做**：先以「来源追踪 + 向量通过」为主门，覆盖率门（原版 `pkg/` 82% 且排除 `pkg/app/`，`Makefile:40-56`）作为 P1 跟进项，数值与排除规则按原版 | 覆盖率衡量代码行，不能单独证明与原版等价；先用来源追踪保证断言有效性，等核心场景稳定后再上硬门，避免为了百分比写低价值测试 |
| A3 | 真模型 E2E 采用 ai6 case 银行 + Python runner，不做原版 `-cover` / `GOCOVERDIR` 子进程覆盖汇总 | 目标形态不同；ai6 判据是答案级正确性 + 通用不变量（`tests/e2e/README.md`） |
| A4 | env 只认 `E2E_BASE_URL` / `E2E_MODEL` / `E2E_ALLOW_UNREACHABLE`（ai6 当前只接 `E2E_MODEL`）；不认 `E2E_PROVIDER` / `E2E_API` | 原版代码无这些读取点（`pkg/e2e/scenarios_test.go:45-97`）；代码事实优先于文档 |
| A5 | 不做全量差分、TUI 快照、ACP conformance 一致性套件 | `docs/modules/09-test-harness.md:127-132` 明确排除；只测设计文档定义的可观测点 |
| A6 | 不迁移原版 `benchmark/` 目录与「prefers laguna」默认模型 | 仓库无 `benchmark/`；代码默认 id=`qwen`（`pkg/e2e/scenarios_test.go:49,66-79`） |

## 8. 当前实现缺口（2026-11-27）

| 缺口 | ai6 现状锚点 |
|---|---|
| 无 coverage-check / CI 硬门（A2） | `Makefile:1-75` 只有 origin-check / test / smoke / e2e |
| 规则 ↔ 向量双向检查不完整：有 ORIGIN 交叉检查，但没有「每条 R 编号都有向量」的机器门 | `Makefile:23-35`；`docs/modules/09-test-harness.md:133-137`（done 判据） |
| L3 E2E 未接 `E2E_BASE_URL` / `E2E_ALLOW_UNREACHABLE`（A4） | `Makefile:67-75` 仅 `E2E_MODEL` |
| 无子进程覆盖汇总（A3） | `tests/e2e/run_cases.py`；无 GOCOVERDIR 逻辑 |
| 无独立 regression 命名层（A1） | `tests/vectors/**` + `tests/ORIGIN.md` 的 `source` 字段代替 |
| L2 尚未覆盖本报告列出的全部跨模块规则（例如 steer/follow-up 与前缀冻结的组合断言） | `tests/scenarios_test.ta`；`docs/modules/06-agent.md` 规则表 |

> 缺口只记事实。新增向量必须先写 `source` 与 ORIGIN 条目，不能先写断言后补来源。