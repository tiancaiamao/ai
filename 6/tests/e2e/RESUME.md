# 测试任务恢复说明（RESUME）—— ai6 场景验证循环

> **用途**：本轮「修复 → 场景验证 → 再修复」循环在 R5c 后**主动暂停**（用户要求先做架构对齐，
> 见 `docs/analysis-acp-context-loss-and-architecture-deviation.md`）。本文是恢复该测试任务的完整交接：
> 做了什么、结论是什么、还剩什么、以及踩过的坑（这部分最值钱，别重学一遍）。
>
> 编写时间：2026-11-27 15:40。编写时的基线：**四门全绿**（见 §3）。

---

## 0. 一句话状态

计划（覆盖矩阵）见 `tests/e2e/PLAN.md`，发现见 `tests/e2e/FINDINGS.md`；
已完成 **R1 → R5c 共 8 轮**修复+验证（含我每轮的独立核验）；**尚未做**：上下文压缩链路（原 R6 计划）、
resume/fork/rewind（C6）、trace/日志专项（B3/B7/B8）、孙 agent（B6/G-S2）等；
暂停原因与恢复前提见 §8。

---

## 1. 任务目标与用户要求（原话要点）

- 循环下去：**修复 → 场景验证 → 再修复**，扎扎实实推进 `tests/e2e/PLAN.md` 全部内容，
  交付「用 TinyActor 重写、跟原版 ai 一样扎实」的实现。
- **禁止「自洽但不等价」**：断言必须来自原版行为或明确写进设计文档的推导；测试失败不许改断言凑绿。
- 覆盖要「矩阵 × 观察式真实驱动」：既不能只跑死 smoke，也不能靠运气撞。
- 观察子 agent **不要 sleep 轮询**，用 `ai watch`（见 §6.1）。

## 2. 角色分工与硬约束

| 角色 | 谁 | 能做什么 |
|---|---|---|
| Planner/Evaluator | 我（orchestrator） | 写任务书、跑门、独立核验、写 FINDINGS/PLAN/ORIGIN 之外的文档；**不改生产代码**（`src/`、`modules/`、`tests/*.ta`） |
| Generator | 子 agent run `196eb8`（name `fix-r1`，cwd `/Users/genius/project/ai6`） | 改实现 + 加向量 + 跑门 + 写报告到 `/tmp/fix-rN-report.md` |

- Generator 用**系统 `ai`**（`/Users/genius/go/bin/ai`，即原版 CLI），**不是** ai6 的 `bin/ai`：
  `ai send --id 196eb8 "$(cat /tmp/fix-rN-task.md)"`。
  （踩过的坑：用 ai6 的 `bin/ai send` 会说 `no running run found`——两个 CLI 的 registry 不同源。）
- 一次只派一个任务；子 agent 并发 ≤5；任务书里禁止派孙 agent。
- 禁用：`rm -rf`、`git reset --hard`、`git push --force`、`tmux kill-server`、`ai kill --all`、
  `pkill -f "ai serve"`、bash `while …; do sleep …; done`、`sleep >= 30`。
- 长命令用 tmux 后台；**`tmux_wait.sh` 不认 `-L orch` 自定义 socket**（会误报 "Session ended"），
  门建议前台单次 bash（实测 3-5 分钟跑完）或直接读日志。
- **ai6 目录不是 git 仓库**：动手前先快照，例如
  `tar czf /tmp/ai6-snap-$(date +%H%M)-rN.tgz --exclude=build --exclude=vendor --exclude=.ta-cache .`。

## 3. 门与基线（我的运行，2026-11-27 15:36）

```sh
cd /Users/genius/project/ai6
{ make build && make test && make test-scenarios && make smoke && make origin-check ; } > /tmp/orch-gates-r5c.log 2>&1
# GATES_EXIT=0
```

当前计数（都在绿）：`agent 22` / `context 21` / `ctl 34` / `deps 6` / `session 11` / `tools 23` /
`trace 12` / `auth 12` / `config 14` / `llm 27` / `acp`（多文件）/ `scenarios 7 executed, 0 failed` / `smoke 7/7`。

`make` 目标：`build`（build/ai6.tabc + bin/ai）、`test`、`test-module M=<name>`、`test-scenarios`、
`smoke`、`test-acp`、`origin-check`（校验 `tests/ORIGIN.md` 与向量来源一致）。

## 4. 已完成轮次（每轮 = 我写任务书 → Generator 实现 → 我独立核验 → 更新 FINDINGS/PLAN）

| 轮 | 主题 | 关键结果 |
|---|---|---|
| R1 | 基础/门/registry/端口等一批 | 四门绿；修掉 id 同毫秒碰撞、registry 丢条目、stale stderr 噪声等 |
| R2 | 续 R1 遗留 | 复跑 G-S5-lite 通过 |
| R3 / R3b | `send --wait` liveOnly、slash exit code、ACP 一批 | 四门绿 |
| R4 | 技能发现 + `/model` | 技能名集合与原版金标准 92 条逐一相同；`/model` 列对齐、显示名修好 |
| R5 | **steering 三模式** + `/show` 12 键同源 + codex 凭据 + 斜杠守卫 | 新增 17 向量；我 quick 探针 12/12 PASS |
| R5b | **F-R5-1**（`--input-file` 起 run 时 steer 静默失效）+ **F-R5-2**（steer 取消缺 assistant toolCall 父消息） | 我独立核验通过（哨兵法，见 §6.3）：`--input-file` 路径 steer 真取消、WAL 5 条配对完好 |
| R5c | **D1** cancelled turn 缺 `turn E`（导致整 run 无 trace）/ **D2** `tool.exec dur_ms=0` / **D3** WAL 工具结果 `tool` vs `toolResult` 形状不一 / **D4** 非 steer 取消丢整个工具回合 | Generator 报 `STATUS: DONE`，报告 `/tmp/fix-r5c-report.md`；**我跑了门（绿），但还没做行为级独立核验**（见 §7） |

R5c 顺带把契约补进了模块文档（恢复后请当作现行设计读）：
`docs/modules/08-trace.md` 新增 **R8.9**（每个 turn 恰一个 `turn E`，`fields.reason` 区分 done/cancelled/max_turns/error）、
**R8.10**（`tool.exec` 在工具完成时发，带 `dur_ms`/`ok`；取消只发 `tool.cancel`）；
`docs/modules/04-session.md` 新增 **R4.11**（WAL 唯一形状：`role:"toolResult"`+`toolName`+`toolCallId`，assistant 恒带 `stopReason`）、
**R4.12**（assistant 在 LLM `message_end` 立即落盘；任何已启动工具被取消补 `Command canceled.\n\nOutput:\n`；SIGKILL 例外）；
`docs/modules/07-ctl-subagent.md` 新增 **R7.17**（shutdown 忙时先 cancel 再 stop）。

## 5. 计划中尚未覆盖的面（恢复后按此排序）

1. **压缩链路（原 R6，最大缺口，任务书已写好 `/tmp/fix-r6-task.md`，可直接用）**：
   摘要模板逐字（`pkg/prompt/compact_summarize.md` 64 行）、请求结构不截断（prefix-cache 对齐）、
   重试 3 次/总 5m/chunk 2m、压缩后消息组装（archiveNote + summary + recent + hint）、
   归档 `<sessionDir>/compactions/archived_NNNNN.jsonl`、canary（`<agent:canary value="12hex"/>`）、
   `/compact` 三态（空闲立即 / streaming `{"status":"queued"}`）、auto-compaction 开关接运行时。
2. **C6 resume/fork/rewind**：暗号验证（`--resume`/`--fork`/`rewind` 后 LLM 请求是否含历史）。
3. **B3/B7/B8 专项**：trace 事件计数、trace-events 开关 / `log:error=0` 健康、日志等级。
4. **G-S2 孙 agent（B6）**：subagent spawn/记录/清理（`~/.ai/runs/$RUN_ID/subagent`）。
5. 综合场景复跑：G-S1（debate）、G-S5-lite（生命周期并发），确认回归。
6. 已知未接线：`thinking-level` 未进 LLM 请求体；`auto-compaction` 此前只展示（R6 要接）。

## 6. 核验工具箱（下次别重造）

### 6.1 观察子 agent
```sh
ai watch --id 196eb8 --follow --pretty --timeout 45m 2>&1 | tail -30   # 默认 10m 上限，必须显式大 timeout
```
超时不是失败：watch 会打印 `--- watch timeout after 45m0s ---`，再跑一次接着看即可。

### 6.2 我写的探针（`/tmp`，可直接复用）
| 脚本 | 用途 |
|---|---|
| `/tmp/vfy_steer.py` | R5：steer/`/show`/`/model`/斜杠守卫的 quick 断言（`--quick` 12 项）；**注：`wal_messages` 里 `find_session_by_marker` 未定义，需在文件顶部补该 helper（遍历 `~/.ai6/sessions/*/messages.jsonl` 取含 marker 的最新 mtime）** |
| `/tmp/vfy_r5b.py` | R5b 首版（`--input-file` + steer 端到端；trace 断言部分用了错误的事件名，可读作参考） |
| `/tmp/vfy_r5b4.py` | **推荐模板**：哨兵法触发 + `--input-file` steer + `/abort`，断言 WAL 顺序/配对/文本/`isError`/turn span 配平 |
| `/tmp/ab3.py` | 精确复现 `/abort` 打断在跑的工具（watch 的 `ToolStart` 当信号，测 abort 延迟与 WAL/trace 终态） |
| `/tmp/abort2.sh`、`/tmp/abort-repro.sh` | 早期 bash 版复现（有 race，作参考） |

### 6.3 三个关键技巧（血泪）
1. **「工具正在执行」的可靠信号 = 让任务自己写哨兵文件**：
   任务书用 `bash: touch /tmp/x-sentinel; sleep 25; echo STEP1`，轮询哨兵存在后再发 steer/abort。
   **不要**用 trace（只在 `turn E` 时 flush，运行中读不到）或 WAL 轮询（可能滞后/形状会变）。
   另一条实时信道是 `ai watch --follow` 的事件流（`ToolStart` 实时可见）。
2. **ai6 session 目录 ↔ run 的映射不可靠**：目录名形如 `a<epoch-micro>-<pid>-<n>`，那个 pid
   **不总是** `runs/<id>/id.json` 里的 pid（serve 与 VM 子进程 pid 都可能）。稳妥做法：
   读 `ai send --id <rid> /session` 输出里的 `id:`，或按 mtime 找最新且内容含本次 marker 的目录。
3. **WAL 是外层 `seq/type/ts/payload` 包装**，`type ∈ msg|compact|meta`；`compact` 的 payload 需要
   `summary`(string)/`snapshot`(string)/`messages`(array)（R6 会用到）。

### 6.4 其它坑
- 发给 ai6 的 prompt 里若用 `json.dumps` 做 shell 引号，`\uXXXX` 会**原样**进文本（ai6 不解码），断言时注意。
- 断言「某字符串没出现在 WAL」时，**必须排除第一条 user prompt**——任务书正文里就含那些 marker（我犯过两次）。

## 7. R5c 待办的独立核验（恢复测试时第一件事）

Generator 自报 DONE 且门绿，但我还没做行为级核验。建议按下面四条各跑一次真机（复用 §6.2 的 `/tmp/vfy_r5b4.py` 与 `/tmp/ab3.py` 改 marker）：

1. steer 取消：trace 里 `turn B`/`turn E` 严格配平，`turn E.fields.reason == "cancelled"`，run 有 `trace.jsonl`。
2. `/abort` 打断在跑的 bash：WAL 有 `assistant(toolCall, stopReason=tool_calls)` + `Command canceled.` 的
   `toolResult`（同 id、含 `toolName`、无 `isError`），`TurnEnd(cancelled)` 恰一次，随后 `streaming: off`；abort 响应 <1s。
3. `tool.exec` 的 `dur_ms`：真实 `bash: sleep 5` → 4000-8000ms；失败工具有 `ok:false`。
4. `ai kill` 优雅退出（SIGTERM 经 ctl shutdown）：忙时先 cancel 再 stop，WAL 不丢账（对应 R7.17）。

## 8. 暂停原因与恢复前提

用户发现**架构层偏差**：ai6 目前 `ai serve`(ctl JSONL) 与 `ai acp`(ACP stdio) 是两套内核，
且 `session/load` 只回放 UI、不水合 agent，ACP 每 turn 新建 agent actor → 前端（AionUi）表现为「失忆」。
完整证据与偏差清单 D1-D6 见 `docs/analysis-acp-context-loss-and-architecture-deviation.md`。

**恢复测试的前提**（用户已定的顺序）：
1. 先把原版 `~/ai/docs/` 的设计文档**逐个过**：先对着原版代码核实文档是否准确 → 确认后迁移到 ai6 `docs/` →
   再拿设计去比对 ai6 实现，产出缺口清单。设计文档 = 我们要的行为。
2. 按缺口修架构（单内核 + 可替换 Conn；协议统一 ACP；session 水合；agent 生命周期与 App 同寿）。
3. 然后恢复 §5 的测试循环。
> 注：本文 §5 的测试缺口与架构整改**不冲突**——压缩/resume/trace 那些面在架构改完后仍要测，
> 只是届时每个 turn 的驱动入口可能从 ctl 变成 ACP，任务书里的 CLI 命令要相应换一遍。

## 9. 恢复操作清单（照着做）

```sh
# 1. 读状态
cd /Users/genius/project/ai6
sed -n '1,60p' tests/e2e/PLAN.md            # 覆盖矩阵与场景映射表
tail -120 tests/e2e/FINDINGS.md             # 最近三轮（R5/R5b/R5c）的发现与结论
cat tests/ORIGIN.md                          # 所有有意的与原版偏离（重要！别把偏离当等价）
cat docs/analysis-acp-context-loss-and-architecture-deviation.md

# 2. 确认基线
{ make build && make test && make test-scenarios && make smoke && make origin-check ; } > /tmp/gates-baseline.log 2>&1; echo $?

# 3. 起/复用 Generator（若 196eb8 已死则重开，记住登记 ~/.ai/runs/$RUN_ID/subagent）
ai ls | grep -c 196eb8 || (tmux -L orch new-session -d -s gen "cd /Users/genius/project/ai6 && ai serve --role coder --name fix-r1 --id-file /tmp/agent-fix-r1.id > /tmp/gen.log 2>&1")

# 4. 先做 §7 的 R5c 独立核验，再按 §5 顺序推进（压缩任务书现成：/tmp/fix-r6-task.md）
```

任务书写法（延续本项目习惯）：`write /tmp/fix-rN-task.md` → `ai send --id 196eb8 "$(cat /tmp/fix-rN-task.md)"`
→ `ai watch --id 196eb8 --follow --pretty --timeout 45m` → 我独立核验 → 更新 `FINDINGS.md` / `PLAN.md` 映射表。