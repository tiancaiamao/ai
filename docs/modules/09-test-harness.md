# 09 — 验证基础设施（最重要的一篇）

## 1. 职责 / 非职责

**职责**：定义 golden 向量格式、来源追踪、归一化规则、fake 依赖行为和三层验证命令。让「某个模块做对了」变成可重复、可定位、可追溯的机器判定。

**非职责**：不实现业务模块；不自动把 FAIL 改成 PASS（golden 更新必须人工确认并写进 ORIGIN.md）。

## 2. 可观测边界（黑盒视角）

| 观测点 | 形式 | 例子 |
|---|---|---|
| 输入 | `tests/vectors/**/*.json` + fake 脚本 + 被测模块 | `llm/sse/simple-delta` |
| 输出 | 每个向量的 `PASS`/`FAIL` + diff | `FAIL llm/sse/two-lines: got ... want ...` |
| 副作用 | `tests/tmp/**` 下的临时 socket、jsonl、HOME | 测试结束清理 |
| 退出码 | 任一向量 FAIL → 命令非零 | `make test` 非零 |
| 不依赖 | 具体实现细节 | 断言只针对模块文档定义的观测点 |

## 3. 目录与向量格式

```
tests/
├── ORIGIN.md                       # 每个向量 ID 的来源与归一化规则
├── fake_llm.ta                     # 脚本化 SSE server，记录请求体
├── fake_proc.ta                    # 记录 ProcCall，不真的起危险进程
├── fake_session.ta                 # 记录 wal_append / replay
├── helpers/assert.ta               # assert_events / assert_file_bytes / assert_json ...
├── vectors/
│   ├── config/*.json
│   ├── llm/{requests,responses,expected}/*.json|*.sse
│   ├── tools/*.json
│   ├── session/*.json
│   ├── context/*.json
│   ├── agent/*.json
│   ├── ctl/*.json
│   └── trace/*.json
├── *_test.ta                       # 每个模块一个入口
├── scenarios.ta                    # L2 组合场景
├── daily_smoke.sh                  # L3-offline（fake LLM 机械回归）
├── real_smoke.sh                   # L3-real（真模型 + 真 HOME 机械门禁）
└── e2e/                            # L3 真模型 case 银行 + 报告
```

单个向量 JSON：

```json
{
  "id": "llm/sse/simple-delta",
  "module": "llm",
  "source": "pkg/llm/eventstream.go GetEventType() + fake server 实测 2026-11-21",
  "normalize": ["drop:ts", "sort:fields", "round:ts=ms"],
  "input": {
    "api": "openai-completions",
    "script": "responses/simple-delta.sse"
  },
  "expect": {
    "events": ["start", "text_delta:h", "text_delta:e", "done"],
    "requests": ["requests/simple-delta.json"]
  }
}
```

**强制规则**：`id`、`module`、`source`、`normalize` 四个字段缺一不可；`make test` 在加载阶段校验，并交叉检查 `ORIGIN.md` 是否存在同 ID 条目。缺来源 → 直接报错，不运行。

## 4. ORIGIN.md 条目格式

```markdown
| 向量 ID | 来源类型 | 来源 | 归一化规则 | 备注 |
|---|---|---|---|---|
| llm/sse/simple-delta | 原源码 | `pkg/llm/types.go:186-227` | 丢 ts；字段排序 | 事件名以 GetEventType() 为准 |
| llm/error/rate-limit | 实测 | `go run ./cmd/ai acp` + 429 注入脚本 | sleep=0 | 退避只断言次数 |
| tools/bash/timeout | 规格推导 | 用户要求 timeout 单位秒 | 丢 pid | — |
```

来源类型只允许三种：`原源码`、`实测`、`规格推导`。`规格推导` 必须在备注里写清是哪条用户/设计约束。

## 5. 归一化规则（可组合）

| 名字 | 行为 |
|---|---|
| `drop:ts` | 删除所有时间戳字段（保留相对顺序） |
| `round:ts=ms` | 时间戳截断到毫秒，避免纳秒抖动 |
| `sort:fields` | JSON 对象键按字典序重排 |
| `replace:<pattern>` | 把匹配内容替换为固定占位符（如 HOME、pid、socket 路径） |
| `trim:trailing` | 去掉行尾空格与末尾空行 |

**原则**：归一化只能消除**与被测行为无关**的差异；不得掩盖事件顺序、载荷内容、副作用次数。

## 6. Fake 依赖契约

- **`fake_llm.ta`**：用 `http.listen_routes` 起本地 server；按调用序号返回 `responses/*.sse`；把每次请求的完整 body 追加到 `tests/tmp/fake_llm_requests.jsonl`；支持注入断连、429、延迟事件；不依赖真实 provider 或网络。
- **`fake_proc.ta`**：实现 `Proc.run`，把 `{argv,stdin,cwd}` 追加到 `tests/tmp/proc_calls.jsonl`，返回脚本化 `{code,stdout,stderr}`；**绝不执行真实危险命令**。
- **`fake_session.ta`**：实现 `wal_append`，记录 entry 到内存列表 + jsonl；提供 `replay` 给断言用。
- **`fake_clock` / `fake_ids`**：`now()` 返回固定 ISO 串；`new_id()` 按调用序返回 `id-1,id-2,...`。

## 7. 三层验证与命令

| 层 | 命令 | 输入 | 通过条件 |
|---|---|---|---|
| L1 模块 | `make test-module M=<config\|llm\|tools\|session\|context\|agent\|ctl\|trace>` | 该模块的所有向量 | 全部 PASS；ORIGIN 交叉检查通过 |
| L1 全量 | `make test` | 所有模块 + `tests/harness_test.ta`（基础设施自检：向量加载、断言失败检出、fake_llm 确定性） | 全部 PASS；任一模块失败只影响自身报告 |
| L2 场景 | `make test-scenarios` | fake llm + fake tools + fake session 组合 | 06-agent.md 的 17 个向量 + 跨模块顺序断言 |
| L3-offline | `make smoke` | 真 `serve/watch/send/kill` 流程 + **fake LLM** + 临时 HOME/git 仓库 | 离线机械回归；网络不可用/CI 用，**不是交付门禁** |
| L3-real | `make smoke-real` | `tests/real_smoke.sh`：真模型 + 真实 HOME 的 `serve → send --wait（真改文件）→ WAL → watch → /compact → 归档 → 原版 history → ls → kill` | 每步断言 + 每个等待有 timeout；报告 `tests/tmp/real_smoke.log`；**交付门禁** |
| L3 E2E case | `make test-e2e`（或 `python3 tests/e2e/run_cases.py`） | `tests/e2e/cases/*.json` → 真模型实跑 | 每 case：answer 断言 + 通用不变量全过；报告落 `tests/e2e/reports/<ts>/`；**交付门禁** |
| L4 真实语料 | `make test-corpus` | 真实 session/history 语料 | `append-io read=0`、`lazy/bytes load_read=270632`、`lazy/doubling` 三窗、`ORIGINAL-HISTORY-OK`；交付门禁 |
| 聚合真门 | `make check-real` | `smoke-real` + `test-e2e` + `test-corpus` | 三者全绿；需要网络与 `~/.ai/auth.json`，缺凭据明确报错而非跳过；`test-corpus` 用 `AI6_CORPUS_HOME`（默认 `HOME`）读真实语料 |
| 可选慢门 | `make test-sendwait-stress`（或 `AI6_SENDWAIT_STRESS=1 make check-real`） | `tests/sendwait_stress.sh`：N=10 连续 `send --wait` | 每次都必须 TurnEnd + exit 0；默认不进四门/真门，避免拖慢常规回归 |
| 可选诊断门 | `python3 tests/port_occupation_probe.py` | 临时占满 36000..45999 端口后启动 `ai serve` | exit=2、stdout 空、stderr 含 `listen failed:`、未写 id-file；占不满报 `PORT-PROBE-INCONCLUSIVE` 而不是 PASS；不并入 `smoke-real` |
| 门禁诚信 | `make test-gate-integrity`（`bash tests/gate-integrity.sh`；单跑自测 `bash tests/gate-integrity.sh --self-test`） | 先静态检查每个 `tests/*_test.ta` 的 `main` 有 `harness.finish(name, failures)`；再在 `/tmp` 副本把最后那次 `finish` 的失败表达式改成 `(expr) + 1` | 收尾缺失/形态不匹配 → 该模块 FAIL / `UNSUPPORTED`，整门非零；RED 必须输出模块自己的 `FAIL - <name>:` 摘要且非零退出；GREEN 必须 exit 0 **且零 `FAIL -`**；默认路径先跑一次自测：deps 改回 `print FAIL + return 1` 必须被判 FAIL。macOS bash 3.2（`/bin/sh`）下需 `LC_ALL=C` 规避多字节解析缺陷（Linux/CI 无影响，登记 `tests/ORIGIN.md` W15 节） |

**有界等待契约（B3.2）**：测试侧任何「发请求后等回执 / 读 socket / 等 actor 消息」都必须有明确上限，禁止裸 `recv()` / `receive` 直接卡住测试进程。统一用 `tests/harness.ta` 的两个 helper：

- `harness.wait_call(what, ms, peer, last, sentinel, thunk)`：把可能阻塞的调用放进 worker，用一次性 token + `timer.send_after` 限时；超时打印 `WAIT-TIMEOUT what=... / waited_ms=... / last_seen=... / peer=...` 和 `FAIL - <what>: wait timeout`，返回 `Bounded(sentinel, 1)`。调用方必须把 `harness.failed(b)` 累加进 `main` 的失败总数，再交 `harness.finish` → 非零退出。sentinel 要让后续既有断言也失败，不能「超时后假装成功」。worker 回执是 `WaitDone(token, value)`，选择性 receive 用 `when t == token` 过滤：超时后迟到的回执留在邮箱里，但不会命中下一次 `wait_call`（B3.2b 向量 `tests/harness_test.ta#vector_wait_call_late_done`）。「预期必然超时」的负例向量用 `harness.wait_call_xfail`（xfail = expected fail），四字段与 `Bounded(sentinel, 1)` 相同，但打印 `EXPECTED-TIMEOUT` 而非字面 `FAIL -`，以免 GREEN 日志违反 gate-integrity 的「FAIL - 为 0」不变量；真实超时仍只用 `wait_call` / `wait_fail`。`wait_call_xfail` 仅限负例向量，调用方必须显式断言 `harness.failed(b) == 1`；禁止用于任何真实等待点。
- `harness.wait_recv(what, ms, peer, last, sentinel, matcher)`：等当前邮箱里匹配的消息；`matcher` 返回 `option.Some(v)` 才算命中，未命中的消息打 `WAIT-SEE` 后丢弃，故只用于确认没有后续断言依赖该邮箱的场景。
- `Bounded.value/failed`：取值与失败计数。`harness.wait_ok(v)` 给已知有界的分支统一形状。

`transport.*` 中「发请求 + 等回执」的 API（reserve/listen/stop/connect/send_line/write_failures/close_all/conn_count）在测试侧一律经 `wait_call` 包装；`tcp.write` 同样包装；`tcp.accept` 改为直接用 TinyActor 的 `tcp.accept_after(listener, 3000)`（`tests/cli_test.ta#bounded_accept`），超时走同一个 `wait_fail` 出口，但不再产生「超时 worker 残留到进程退出」的风险；长生命周期测试 actor 的收信循环用 `recv_after` 分段限时。外层 `make test` / `make test-module` / `make test-scenarios` / `make test-corpus` 另加 `AI6_TEST_TIMEOUT`（默认 120s）wall-clock watchdog：超时 `timeout` 返回 124/137，Makefile 打印 `FAIL - <file>: wall-clock timeout after ...` 并让 make 非零。`gate-integrity.sh` 通过 `make test-module` 继承同一兜底。watchdog 只在 harness 有界等待漏网时兜底，不替代断言：卡死 ≠ 静默通过。

**watchdog 前置条件（B3.2b）**：GNU `timeout` 或 Homebrew `gtimeout` 必须有一个在 `PATH` 中。Makefile 自动探测（`TIMEOUT ?= $(shell command -v timeout || command -v gtimeout)`），可用 `make TIMEOUT=/path/to/timeout` 覆盖；两者都缺时四个 watchdog 门先打印 `FAIL - test watchdog: neither timeout nor gtimeout found` 再非零退出，不会以 shell 127 静默失败。macOS 默认 `/usr/bin:/bin` 没有 `timeout`，需要把 Homebrew bin 目录加入 PATH 或显式指定 `TIMEOUT`。

**失败信号契约（B2.5 / B2.5b）**：`harness.check/expect_*` 只打印 `FAIL -` 并返回 1（供累加）；每个 `*_test.ta` 的 `main` 必须把累计失败数交给 `harness.finish(name, failures)`。`finish` 在 `failures > 0` 时打印 `FAIL - <name>: N assertions failed` 并调用 `os.exit(1)`，让 `tavm run` / `make` 必然非零。禁止用「`print(FAIL)` + 函数 `return 1`」收尾：TinyActor 不把脚本返回值映射成进程退出码，历史 `deps` / `ctl_commands` / `system_prompt` 因此假绿。`tests/gate-integrity.sh` 会静态检查该收尾确实存在于 `main`，把模块最后一次 `finish` 的失败表达式改成 `(expr) + 1` 来验证「失败计数真的流到 exit 路径」，不再由脚本自己补 `finish`；收尾缺失或形态不匹配时显式报 FAIL / `UNSUPPORTED` 并让整门非零。默认路径先跑 `--self-test`：在 `/tmp` 副本把 deps 收尾改回假绿写法，要求同一判定路径判 FAIL。`vector error:` 由 `harness.load_vector` 直接 `os.exit(1)`；shell 入口用 `set -euo pipefail` + `die`/`exit 1`；Python 入口用 `sys.exit(0 if total_fail == 0 else 1)`。故意触发失败的负例断言用 `harness.expect_xfail_str`，打印 `XFAIL: ...`（刻意不含字面 `FAIL -`，否则 `grep FAIL -` 会把前缀当成命中），因此 GREEN 判定可以无条件 `grep FAIL -`（必须为 0）。`tests/gate-integrity.sh` 每次都在 `/tmp` 副本里改，不碰工作树断言。

**真门 HOME 隔离（并发冲突时）**：live+subagent 上限 5（PID 存活且带 `~/.ai/runs/<id>/subagent` 标记；不是 registry running 数）；若用户/其他 agent 的 live subagent 占满，真门不得 kill 非本任务的 run。此时用隔离 `HOME` 跑 `smoke-real`/`test-e2e`，并把真实 `~/.ai` 的 `auth.json`、`models.json`、`config.json`、`roles/`、`skills/`、`detail/`、`current.json` 以 symlink 接入，把 `~/.ai6` 也 symlink 进去以保留 legacy hint；run/session 写隔离目录。`check-real` 再以 `AI6_CORPUS_HOME=<真实HOME>` 跑只读语料门。真端点与诊断通道仍被覆盖；报告中必须写明此偏离。

**writer mailbox 无界（B3 评估，已知限制）**：`src/transport.ta` 的按连接 writer actor 没有高水位/丢弃策略；慢订阅者不读时，mailbox 长度随本轮 update 行数线性增长（每行一份 NDJSON + 换行）。当前量级：单次 turn 的事件行由 agent 的 TurnStart/TextDelta/Tool*/TurnEnd 决定，常规对话几十到几百行；16MiB 注入向量证明缓冲堆积不会阻塞广播，但也没设上限。若将来出现长跑高频 update，需要加高水位断连/丢行 + `fromSeq` 重放恢复；B3 只评估、不引入背压丢弃，避免把「不丢事件」契约改掉。

**门禁分层结论**：fake 的 `make smoke` 保留为离线机械回归；交付以 `make check-real` 为准。真实端点被限流/不可用时按任务书 `BLOCKED` 报原始错误，不得把真门降级成 fake。

**stdout 不变量（B1 后强制）**：`src/acp_io.ta:3` 规定 fd 1 只允许协议 NDJSON（`send/watch` 的事件/结果）与 CLI 结果输出（`ls/kill` 的 JSON/NDJSON、help/usage）；`legacy_base_hint`、model/config 警告、serve 失败、fail 文案全部是诊断，只能走 fd 2。向量：`tests/e2e/run_cases.py#parse_events` 的逐行 `json.loads` + `stdout NDJSON only (no diagnostics)` + `legacy hint on stderr`，以及 `tests/real_smoke.sh#check_no_diagnostics`。

**L3 E2E case 银行**（2026-11-26 新增，起因：三层门全绿但用户实战连续踩坑）：
L1/L2 的判据是流程完整性，测不出「任务结果答错/被静默丢弃」。E2E 层用真模型
实跑 case 银行并断言**任务结果正确性**：case 定义（prompts/answer 断言/fixture/
预算/错误白名单）见 `tests/e2e/cases/`，oracle 与跑器语义见 `tests/e2e/README.md`。
规则：每个用户实战发现的 bug 修完必须新增回归 case；WAL UTF-8 可解码等结构
不变量对所有 case 强制。首轮实跑即抓到 3 个 L1/L2 盲区缺陷（截断切半字符、
bash ok 语义偏离、参数错误文案自拟），详见 README 战果记录。

**L3 smoke 步骤**（来自 design.md §6.5，细化到可观察断言）：

1. 启动 fake LLM，脚本：第 1 轮返回 `read(tmp/a.txt)` tool_call；第 2 轮返回 `edit(tmp/a.txt, old→new)`；第 3 轮返回文本 `done`。
2. 用独立 HOME/配置启动 `ai serve --role coder --input-file task.md --name smoke --id-file $idfile`，断言 id-file 字节为 `id + "\n"`（与原版 `run.go:352-353` 逐字对齐；控制面元数据在 `<run_dir>/run.json`），并可用 `--id-file` 反向解析。
3. `ai watch --id $id --follow --pretty`：断言输出包含 `ToolStart(read)`、`ToolStart(edit)`、`TextDelta(done)`、`TurnEnd(done)`，并在 TurnEnd 后退出码 0。
4. `ai send --id $id --wait "再做一次"`：断言第二/第三轮完成后才返回。
5. `ai kill --id $id`：断言进程退出、`ls` 显示 stopped；其他 run 不受影响。
6. 断言临时文件内容被改、`replay(messages.jsonl)` 得到最终可见消息；用 `tools/trace_decode` 解码 run 目录的 `trace-*.bin`，业务 payload 键齐全且 Perfetto `traceEvents` 可解析。

**真门两项脆弱性修复（B1 round 3）**：

- WAL 定位不再用「mtime 窗口 + WAL body 含 run id」——真 HOME 里并发 agent 日志回显 run id 会误选别人的 session。现在先限定本仓库的 sanitized session 根，再用本轮独占的 `mktemp` 目标路径（`.../calc.py`）作为唯一 marker，并断言候选恰好 1 个；仍只新建自己的 run，不删除任何既有会话。
- macOSTMPDIR 以 `/` 结尾时原生拼接产生 `T//ai6-real-smoke.*`，真模型把双斜杠判为非法路径、`read` 失败且文件未改。`real_smoke.sh` 先去掉尾部 `/` 再 `mktemp`，使 prompt 里的目标路径为单斜杠；独立 `smoke-real` 首跑/复跑暴露该问题后修复。

- E1「诊断一律 fd 2」增补真端口占用探针 `tests/port_occupation_probe.py`：临时 listen 满 `src/transport.ta` 的 36000..45999 区间，断言 `ai serve` exit=2、stdout 空、stderr 含 `listen failed:`、未写 id-file；socket 在 `finally` 里释放。探针首跑暴露 `reserve_port` 耗尽返回 -1 后 `net_listen(-1)` 实际绑 65535、serve 一直等待的缺陷；`serve` 现于 listen 前显式拒绝非正端口（`ctl/serve-port-exhausted`），探针复跑通过。单独运行，不并入每次 `make smoke-real`，避免短暂占用端口影响并发 serve。



## 8. 失败报告与 golden 更新

- 失败输出必须包含：`vector id`、`观测点`（events/requests/file/proc_calls）、`got`、`want`、`diff`。
- 禁止自动重写期望值。若行为确实变更：改模块的 `source` 锚点 → 更新向量 → 在 ORIGIN.md 备注里写原因和日期 → 跑全量 `make test`。
- 故意注错测试（harness 自检）：`tests/harness_test.ta` 用 `expect_xfail_str` / `wait_call_xfail` 等负例构造验证「失败会被发现且只影响本模块」；xfail 负例不计入 FAIL gate。

## 9. 与原版的锚点 / 反模式

- ai3 `go test ./...` 296 通过、ai5 `pytest` 386 通过，但都是**自洽测试**，不能证明与原版等价；本设计不追求全量差分，只要求每个向量有 `source`。
- 原版 `pkg/traceevent/*_test.go`、`pkg/tools/*_test.go` 的测试结构可参考，但**不复刻断言集合**。
- 明确不做：与原 binary 全量差分、TUI 快照测试、ACP 协议一致性测试。

## 10. done 判据

- 离线四门（`make build/test/test-scenarios/smoke`）+ `make origin-check` 全绿；交付另需 `make check-real`（含 `smoke-real`、`test-e2e`、`test-corpus`）全绿。
- 每篇模块文档的行为规则编号都有对应向量（文档 ↔ `tests/ORIGIN.md` 双向检查脚本）。
- 任一向量缺失 `source` 或 ORIGIN 条目 → 命令失败。
## 11. W4-6 真模型 ACP 向量

入口（一条命令跑四条，任一硬断言失败即非零退出）：

```
python3 tests/e2e/run_cases.py \
  tests/e2e/cases/w4-g4-2-double-loop-real.json \
  tests/e2e/cases/w4-g4-3-max-turns-real.json \
  tests/e2e/cases/w4-g4-5-cancel-real.json \
  tests/e2e/cases/w4-g4-6-ordering-real.json
```

报告写在 `tests/e2e/reports/<时间戳>/<case-id>/`：`report.md`（人读）、`report.json`
（机器读）、`frames.ndjson`（带接收时间的原始 ACP 帧）、`trace.case.jsonl`（按本 case
过滤）、`stderr.log`、`env.json`。判定口径：

| case | 硬断言 | 软告警 |
|---|---|---|
| G4.2 双层循环边界 | `_turn_end`=1、`read` tool_call=3、`tool_call_update`=3、`llm_request_json`=4、`trace turn|E`=1 | 最终回答是否真的包含三个文件内容 |
| G4.3 `maxTurns` | `llm_request_json`=2、无第三次请求、`TurnEnd(max_turns)`=1、WAL 含 `max turns reached` | — |
| G4.5 工具中执行中 cancel | `tool_call` 帧后发 `session/cancel`、`stopReason=cancelled`、`_turn_end`=1、`tool.cancel`=1、WAL 尾部 `assistant(tool_calls)` + 合成 `Command canceled.` | — |
| G4.6 落盘顺序 | 3 次 `_turn_end` 时 WAL 已含最终 assistant 文本；response 帧时间 ≥ `_turn_end` 帧时间 | — |

模型语义（答得对不对）只做 `WARN`，协议/事件/WAL/trace 的事实不做放宽。真实端点
`opencode/hy4-flash-free`；`AI6_MAX_TURNS` 只由进程环境注入（D4），不进 ACP wire；
真模型取证临时抬高 `TA_ACTOR_HEAP`，生产默认不变。

**多进程 trace 约定**：`ai acp` 非 serve 装配写 `~/.ai/traces/trace-*.bin`
（进程级文件环，不再截断 jsonl）。跑器在 case 前后用 `tools/trace_decode` 解码
`trace.before.jsonl` / `trace.after.jsonl`，按新行 + case 的 `trace_sentinels` +
业务 payload `ts` 时间窗过滤出 `trace.case.jsonl`；不同 case 的 trace 不混算，
也不把 sid 数字后缀当作 traceId 依据。ACP 驱动用无缓冲二进制管道读取 stdout：
`select(fd)` 与 `readline()` 不能跨用户态缓冲使用，否则最后一对帧可能被漏读
（W4-6 G4.5 实测：`_turn_end` 到了、`response` 丢失；改成 `bufsize=0` 后连续多跑稳定）。

## 12. W15：门禁去 python3 化与工具链解析契约

### 12.1 TA 安装根解析（Makefile 与 bin/ai 同序）

`Makefile` 的 `TA` 与 `bin/ai` 的安装根解析契约一致（tinyactor #575 布局）：

1. 显式指定：Makefile `make TA=/path/to/tinyactor`；两者都认 `TINYACTOR_HOME`
   环境变量（Makefile `export TINYACTOR_HOME`，保证 recipe 子进程——bin/ai、
   `daily_smoke.sh`——拿到同一解析结果）；
2. PATH 上的 `tinyactor`（Makefile）/ `tavm`（bin/ai），即 `make install PREFIX=...` 落点；
3. vendor 树内自举产物 `vendor/tinyactor/tinyactor` / `vendor/tinyactor/tavm`
   （`toolchain` order-only 目标按需在 vendor 树内 `make`；TA 来自安装根/PATH 时 no-op）。

全缺 → make 解析期 `$(error)` / bin/ai 报错，均附 bootstrap 指引
（clone tinyactor → make → install 或 export TINYACTOR_HOME 或 vendor 自举）。
`tests/gate-integrity.sh` 的 tinyactor 源码树定位同契约：`TINYACTOR_HOME` →
`../tinyactor`，皆缺报错退出。

依赖 pin：`tinyactor.deps` 以 `git+https://` + ref `main` 表达来源，
`tinyactor.lock` 钉死 commit sha 保证两机与 CI 一致（CI checkout `main` 后按
lock sha `git checkout --detach` 精确落位）；`vendor/` 不入 git，lock 入 git。

`ta-gate` 只信 `tinyactor --version`（烙印在 `tavm` 里的 commit），漂移即
fail-closed。常见触发：pull 到新的 lock 但本地 vendor 树还是旧 clone —
报错会按 TA 来源给出修法（不自动修，避免掩盖门禁）：vendor 树执行
`./vendor/tinyactor/tinyactor vendor` 重新解析到 lock 的 sha，再 `make build`
让 `toolchain` 自举重建 `tavm`；注意直接重跑 `make` 仍会被 `ta-gate` 卡在
`vendor` 前面，必须先手动跑一次 vendor 脚本；安装根/PATH 则按 lock 的 sha
重装工具链。`TA_LOOSE=1` 只用于临时对照，不算可复现性证据。

### 12.2 门禁脚本的 python3 迁移

- `make origin-check` / `make rule-vector-check`：`tests/origin_check.ta` 取代
  内联 python3 与 `tests/rule_vector_check.py`；W9-1 门语义逐条等价
  （字段齐全、ORIGIN 条目、反向覆盖、幽灵引用、G9.6 来源纪律），违规文案与
  FAIL 退出码契约不变。`rule_vector_check.py` 降级为差异验证 oracle，
  不再是门禁路径。`ORIGIN_MD=` 可覆盖 ORIGIN 文件做负例演练。
- `make test-corpus` 清单构建：`tests/corpus_list.ta` 取代内联 python3
  （一/两层 glob + `compactions/` 存在性 + <2MiB + 排序 + `[::20][:24]`）；
  `AI6_CORPUS_LIST` 显式指定时跳过生成。
- 遗留 python3（范围裁定保留，非门禁路径）：`tests/e2e/run_cases.py`（L3
  真模型 runner）、`daily_smoke.sh` / `real_smoke.sh` 内嵌 python（L3 harness）、
  `gate-integrity.sh` 的 `inject()` 静态解析。

### 12.3 fresh 环境两处修复

- `make test` / `test-scenarios` 前置 `mkdir -p tests/tmp`：目录被 gitignore，
  测试 socket 路径依赖它存在（fresh clone 首跑 `acp_client` 暴露）。
- CI `ta-tests` job（`.github/workflows/ci.yml`）：checkout tinyactor pinned ref
  → `make -C tinyactor` 构建工具链 → `make -C 6 vendor test test-scenarios
  smoke TINYACTOR_HOME=...`。check-real / test-e2e / test-corpus 不进 CI。
