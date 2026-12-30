# test-strategy.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- **D1** 四层测试金字塔：Unit → Integration → Regression(guardrails) → E2E Benchmark，且 E2E 位于 `benchmark/`。（`test-strategy.md:5,9-17`）
- **D2** Layer 1 关键单测文件清单，含 `pkg/agent/loop_test.go`、`result_test.go`、`checkpoint_manager_test.go`、`pkg/compact/context_management_test.go`、`pkg/context/checkpoint_test.go`、`pkg/session/compaction_test.go`、`pkg/tools/hashline_test.go` 等。（`test-strategy.md:25-65`）
- **D3** 运行方式：`go test ./...`、`go test ./pkg/agent -v`、`go test -coverprofile=coverage.out ./...`、`go test -run TestRegression001 ./pkg/agent -v`。（`test-strategy.md:69-81`）
- **D4** Layer 2 集成测试文件清单，其中 CLI/socket 相关位于 `cmd/ai/{integration,session_writer,traceevent_handler,kill,ls,watch}_test.go`，运行元数据位于 `pkg/run/{conv,socket,meta}_test.go`。（`test-strategy.md:90-114`）
- **D5** 集成测试命令：`go test -v ./pkg/agent -run Integration|Stress|Agent`。（`test-strategy.md:118-126`）
- **D6** Regression 集中在 `pkg/agent/regression_test.go`，共 12 个 `TestRegression001..012`。（`test-strategy.md:135-154`）
- **D7** 合并门槛：所有 regression 测试必须 100% 通过。（`test-strategy.md:166`）
- **D8** E2E 在 `pkg/e2e/`，`e2e` build tag，不进 `make test`/CI；**每个**测试 spawn 真实 `ai acp` 二进制并走 stdio ACP JSON-RPC。（`test-strategy.md:177-194`）
- **D9** `TestMain` 用 `-cover` 构建，子进程写 `GOCOVERDIR`，末尾 `go tool covdata` 合并并打印 whole-app 覆盖率。（`test-strategy.md:196-208`）
- **D10** `make e2e` 默认取 `~/.ai/models.json` 第一个 `ollama/*` 模型（prefers `laguna`）。（`test-strategy.md:212-214,227-228`）
- **D11** Env 覆盖优先级：`E2E_BASE_URL` 胜出（连同 `E2E_MODEL`、`E2E_PROVIDER`、`E2E_API`）；无模型/端点不可达时 skip。（`test-strategy.md:216-229`）
- **D12** CI 四阶段：unit / regression / integration / 手工 e2e；pre-commit 两条 `go test`。（`test-strategy.md:268-282`）

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 部分准确 | `Makefile:15-16`；`pkg/e2e/doc.go:1-5` | 四层（unit/integration/regression/opt-in E2E）确实存在；但仓库**没有 `benchmark/` 目录**，E2E 在 `pkg/e2e/`。 |
| D2 | 部分准确 | `pkg/agent/agent_test.go:1`；`pkg/agent/loop_characterization_test.go:1`；`pkg/session/entries_test.go:1` | 表中多数文件存在；`loop_test.go`、`result_test.go`、`checkpoint_manager_test.go`、`context_management_test.go`、`checkpoint_test.go`、`compaction_test.go`、`hashline_test.go` 不存在（对应测试散落在 `*_characterization_test.go`、`entries_test.go` 等）。 |
| D3 | 与代码冲突 | `Makefile:15-16`；`Makefile:37-38` | 实际 `make test` 是 `go test ./pkg/... -timeout 30s -coverprofile=coverage.out -covermode=atomic`，**不是 `./...`**；文档命令本身可在 shell 手动执行，但不是项目测试入口。 |
| D4 | 部分准确 | `pkg/agent/agent_integration_test.go:1`；`pkg/app/session_writer_test.go:1`；`subcommand/kill/kill_test.go:1`；`pkg/transport/hub_test.go:1` | agent 层集成文件准确；`cmd/ai/` 与 `pkg/run/` 不存在，对应测试已迁到 `pkg/app/`、`subcommand/`、`pkg/transport/`。 |
| D5 | 准确 | `pkg/agent/agent_integration_test.go:16`；`pkg/agent/agent_stress_test.go:10`；`pkg/agent/loop_stream_integration_test.go:14` | 三个 `-run` 模式都能匹配到真实存在的测试名。 |
| D6 | 部分准确 | `pkg/agent/regression_test.go:13,41,67,94,121,148,175,203,232,256,285` | 文件与 001-009/011/012 共 11 个函数准确；`TestRegression010_EnableCheckpointConfiguration` **不存在**（全仓 grep 无结果）。 |
| D7 | 部分准确 | `Makefile:15-16`；`.github/workflows/ci.yml:36-40` | `make test` 覆盖 `./pkg/...` 含 regression 包，因此回归失败会挡 CI；但 CI 没有独立 regression 阶段，也没有文档所说的显式 100% gate。 |
| D8 | 部分准确 | `pkg/e2e/e2e_test.go:1`；`pkg/e2e/doc.go:3-5`；`pkg/e2e/acp_lifecycle_test.go:40-41`；`pkg/e2e/scenarios_test.go:682-705` | build tag / opt-in / stdio ACP 正确；但并非“每个测试都 spawn `ai acp`”——`TestE2E_ACPSocketLifecycle` 启动 `ai serve`，`TestE2E_Subcommands` 启动 `ai models`/`serve`。 |
| D9 | 准确 | `pkg/e2e/e2e_test.go:29-55,81-104,232` | `-cover` 构建、`GOCOVERDIR`、`covdata merge/textfmt`、打印 total 全部落实。 |
| D10 | 过时 | `Makefile:58-62`；`pkg/e2e/scenarios_test.go:48-55` | Makefile **注释**仍写 “prefers laguna”，但代码默认 `id="qwen"`、provider 只遍历 `["ollama","qwen"]`，没有 laguna 偏好逻辑。 |
| D11 | 与代码冲突 | `pkg/e2e/scenarios_test.go:46-59`；`pkg/e2e/README.md:30-32` | 代码只读 `E2E_BASE_URL` / `E2E_MODEL`（另有 `E2E_ALLOW_UNREACHABLE`）；`E2E_PROVIDER`、`E2E_API` 无读取点，`E2E_API_KEY` 只在 README 出现。skip 行为准确。 |
| D12 | 部分准确 | `.github/workflows/ci.yml:27-46`；`Makefile:15-20,63-64` | CI 实际步骤是 deps/build/vet/fmt/test/coverage-check，无独立 regression、integration 阶段，e2e 确为手工；仓库无 pre-commit hook 配置。 |

## C. 代码里有、文档没写的重要行为

1. `Makefile:40-56` — CI 真正的硬门是 **82% `pkg/` 覆盖率**（且排除 `pkg/app/`），不是 regression 100%；迁移时别把门槛写错。
2. `Makefile:19-20` — 另有 `test-ci`：`go test -short ./pkg/... -race`，文档完全未提。
3. `pkg/e2e/e2e_test.go:38` — E2E 先构建带 `-cover -covermode=atomic` 的 `./cmd/ai` 二进制，再黑盒驱动；覆盖来源是子进程而非测试进程。
4. `pkg/e2e/scenarios_test.go:57-59` — `E2E_ALLOW_UNREACHABLE=1` 可强制跑不可达端点，是文档遗漏的第三个 env 开关。
5. `pkg/e2e/scenarios_test.go:48-55` — models.json 只查 provider `ollama` 与 `qwen`，默认模型 id 为 `qwen`（不是 laguna）。
6. `pkg/e2e/scenarios_test.go:23-35` — E2E 用临时 HOME + 隔离 `models.json` + `AI_MODELS_PATH`，避免污染用户配置。
7. `pkg/e2e/coverage_scenarios_test.go:128,186` — destructive-guard / skills 场景实际位于此文件，文档表格把它们暗示为 `scenarios_test.go` 内容。
8. `pkg/e2e/scenarios_test.go:463,543` — 还有 `TestE2E_AutoCompaction`、`TestE2E_SteerAndFollowUp` 等文档未列的场景。
9. `subcommand/history/history_test.go:1` — CLI history 有独立测试，文档的分层表未覆盖 `subcommand/` 这一整层。
10. `pkg/protocol/acp_test.go:22` — ACP 测试直接喂 NDJSON JSON-RPC 到 stdin 并从 stdout 读响应，是“公共协议”入口的事实标准。
11. `pkg/e2e/acp_lifecycle_test.go:40-41` — Unix-socket 生命周期走 `ai serve`，与 stdio ACP 测试是两条独立路径（文档 Overview 提到但分层表未体现）。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1 | 四层金字塔（D1，opt-in E2E） | `docs/modules/09-test-harness.md:1-9` L1/L2/L3 + `Makefile:69-76` `test-e2e` | 一致 |
| D3 | `make test` 作用于 `./pkg/...` | `Makefile:35-42` ai6 `make test` 跑 `tests/*_test.ta` + origin-check | 行为不同 |
| D6 | 12 个 `TestRegressionNNN` guardrail | 未实现（无 `TestRegression*` 命名；用 `tests/vectors/**/*.json` + `source` 字段代替） | 行为不同 |
| D7 | 82% 覆盖率硬门 | 未实现（ai6 Makefile 无 coverage-check） | 缺失 |
| D8 | ACP stdio + serve socket 双路径 E2E | `docs/modules/10-acp.md:3-9`、`docs/modules/07-ctl-subagent.md:3-5`、`tests/acp_smoke.sh` | 一致 |
| D9 | 子进程 `-cover` + `GOCOVERDIR` 汇总 | 未实现（ai6 用 Python runner `tests/e2e/run_cases.py`） | 行为不同 |
| D11 | `E2E_BASE_URL`/`E2E_MODEL` + unreachable skip | `Makefile:71-76` 只有 `E2E_MODEL` env | 缺失 |
| C1 | 覆盖率 82%（排除 `pkg/app`）硬门 | 未实现 | 缺失 |
| C3 | 覆盖率来自 instrumented 二进制 | 未实现 | 缺失 |
| C10 | JSON-RPC 2.0 NDJSON 作为公共协议 | `docs/modules/10-acp.md:3-5`、`src/acp_io.ta` | 一致 |
| C11 | ctl Unix-socket 生命周期与 ACP 分开 | `docs/modules/07-ctl-subagent.md:3-5`、`modules/ctl/server.ta` | 一致 |

## E. 建议

- **纳入设计**：L1/L2/L3 三层门 + opt-in 真模型 E2E，且 E2E 在端点不可达时 skip（`pkg/e2e/scenarios_test.go:57-59`）——与 ai6 已有骨架同构。
- **纳入设计**：ACP stdio 与 ctl socket 是两条独立入口，测试要分别覆盖（`pkg/protocol/acp.go:3-6`、`pkg/e2e/acp_lifecycle_test.go:40`）。
- **修正后纳入**：CI 门槛——把“regression 100%”改为实际的 `make test` + 82% `pkg/` 覆盖率门（排除 `pkg/app/`），不要照抄文档阶段划分。
- **修正后纳入**：E2E env 契约——只写 `E2E_BASE_URL`/`E2E_MODEL`/`E2E_ALLOW_UNREACHABLE` 三个真实读取点。
- **只作背景**：文件名清单与 `TestRegression001..012` 的逐项列表（大量路径已迁移，010 不存在）。
- **丢弃**：`benchmark/` 目录、`E2E_PROVIDER`/`E2E_API`/laguna 偏好——代码中无实现。

## F. 需要用户拍板的问题

1. ai6 是否要补一个类似原版 82% 覆盖率的硬门，还是继续用 `ORIGIN.md` 向量来源追踪作为唯一门槛？
2. ai6 `make test-e2e` 是否采用原版的 “端点不可达则 skip（不 fail）” 语义，以及是否补 `E2E_BASE_URL` 覆盖？
3. 原版 11 个真实存在的 `TestRegressionNNN` guardrail（如 maxTurns / tool output limits）是否要逐条转成 ai6 向量，还是只保留设计文档里已有的规则？
4. 原版 regresion 100% 通过的要求是否意味着 ai6 必须新增 CI 配置（当前 ai6 仓库无 `.github/`）？