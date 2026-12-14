# AGENTS.md — ai6（TinyActor / `ta`）共同指令

本文件适用于 `6/` 子树，对主 agent 与 subagent 都生效；开始工作前先读完。
与仓库根 `AGENTS.md` 冲突时，**在 `6/` 内以本文件为准**（尤其语言规则：本子树文档与注释用中文）。

## 项目现状

- 目标：用 TinyActor（`ta`）重写 Go 版 `ai`，交付 tmux 下日常可用的
  `serve` / `watch` / `send` / `kill` / `ls` / `acp` / `history`，带 skills、tools、
  subagent、上下文压缩、session WAL 与 trace。
- 代码位置：**当前检出的 `6/`**（例如 `/Users/genius/project/ai/.worktrees/sync/6`）。
  文档里出现的 `/Users/genius/project/ai6` 是独立/历史检出的路径；以你脚下这个 `6/` 为准。
- 参考实现：`/Users/genius/project/ai`（Go 版）——**只读锚点，不修改**。
- 设计状态：`docs/design.md` 已 **APPROVED**（2026-11-21「开工！」，brainstorm hard gate 已通过），
  11 篇主题契约已逐条确认；当前施工单是 `docs/design/GAPS.md`（W1–W9）。实现与门禁持续推进中。
- 工具链：TinyActor；依赖 pin 在 `tinyactor.deps` / `tinyactor.lock`，`vendor/` 是生成物不入库。
  CLI 是 `bin/ai` wrapper → `build/ai6.tabc` + `tavm`；`tavm` 解析顺序：
  `TINYACTOR_HOME` → PATH → `vendor/tinyactor`。
- 遇到 TinyActor 语言摩擦，记到 `/Users/genius/project/tinyactor/docs/ux-log.md`，
  不在 ai6 里堆 workaround；通用基础库上移 TinyActor 标准库，单项目专用模块留在本目录。

## 与 Go 版的过渡期规则

- Go 版（`../`）仍是当前生产实现，但 TA 版达到 parity 后将不再维护；不允许只在一边实现新功能。
- 新增功能 / 改行为：**Go 与 TA 两边都要实现，并各自跑部分测试**；共享契约（ACP 方法、
  session 格式、prompt/skill 装配、压缩语义）两边的 `docs/` 都要同步；有意偏离登记
  `tests/ORIGIN.md`。
- PR 里写明覆盖哪几棵树；只修一边的 bug 必须说明另一棵为什么不受影响。
- 复现问题时优先用假 LLM / 离线 smoke，别拿真实会话和真实模型做日常快速回归。

## 必读文档（按顺序）

1. `docs/design.md` — 目标、取舍、D7–D12、P0 验收场景。
2. `docs/design/README.md` + 任务相关的 `docs/design/*.md` — 11 篇主题契约（可观察行为与不变量）。
3. `docs/upstream/DECISIONS.md` — 用户已拍板的 Q1–Q7 与第二轮问答；**冲突时以此为准**。
4. `docs/design/GAPS.md` — 当前缺口/施工单与依赖序。
5. `docs/modules/README.md` + 任务相关的 `docs/modules/*.md` — 模块边界、规则、验证向量。
6. `tests/ORIGIN.md` — 向量来源与归一化；改行为前先看有没有对应向量。
7. `docs/analysis-acp-context-loss-and-architecture-deviation.md` — 正在修的架构偏差交接。

原版 `/Users/genius/project/ai` 源码只在需要锚点时只读查阅。

## 现行架构纪律（旧稿已作废，别按旧方案实现）

- **单内核、长寿命 agent**：不要每 turn / 每 prompt 新建 agent actor。`session/prompt`
  只投递消息，上下文靠水合（`session/load`）而不是把历史重放给 LLM。
  优先级以 `docs/upstream/DECISIONS.md` Q1（每进程一个 App + 一个长寿命 Agent，客户端共享）
  与偏差分析文档的修复方向为准；ACP 路径「每 prompt 新建、messages 为空」是当前已知失忆根因。
- **ACP 是唯一控制协议**（D8）：`Conn` 抽象 stdio 与 Unix socket；本地 `ls/send/watch/kill`
  也是 ACP client（Unix socket `~/.ai/runs/<id>/control.sock`）。**不要再引入 ctl 自有 JSONL 协议**；
  `modules/ctl/*` 现存文件是 CLI / client 侧实现，不代表可以新增第二套信封。
- **会话**：base 用 `~/.ai`，格式与目录 sanitize、header/entry、`meta.json` 逐字对齐原版（D9）；
  必须按上次 compaction 点 lazy 加载，不得全量读；不做 fork / rewind / entry 树（D11）。
- **压缩严格按原版语义**（D10）：真 ask-LLM、canary、官方模板、归档分页、`compaction_hint`、
  按 token 切分；不做「先简单压一下」的简化版。
- **prompt 前缀是硬不变量**（D11）：按 session + workspace 冻结，skills 先于 instructions，
  `runtime_state` 等易变内容只在前缀之后；相邻请求公共前缀不得被实现细节破坏。
- **不做 hooks / middlewares**（D12，含 `destructive_guard`）；文件工具 `allowedRoots` 收紧是
  有意偏离，必须登记 `tests/ORIGIN.md`，不得说成与原版等价。
- **依赖单向、副作用注入**：`common ← config/llm/tools/trace ← context ← agent ← acp/ctl ← CLI`，
  无环；llm stream / tool exec / trace / session 都是注入的窄接口，actor 只持有 `Pid`。
- **agent loop 双层**：内层工具回合循环（LLM 流 → 聚合 tool_call → 并发执行 → 回喂 → 再 LLM；
  不发 `TurnEnd`），外层完整 turn 循环（prompt 队列与 cancel，结束时恰好发一个 `TurnEnd`，
  写最终 WAL，唤醒 `send --wait`）。`--max-turns` 已移除，不要再实现该限制。
- **改契约的顺序**：改契约 → 改 `DECISIONS` 记录 → 同步 `ORIGIN` 候选 → 改实现；不允许只改代码。

## 默认取舍

- 用户未明确指定且拿不准时，**以原版 ai 的既有行为为准**，以 `/Users/genius/project/ai`
  源码与文档为锚点。
- 任何有意偏离必须写进 `tests/ORIGIN.md`，注明来源与理由；不得把偏离当成「与原版等价」。

## 常用命令（在 `6/` 下）

```bash
make build                    # build/ai6.tabc + bin/ai
make test                     # L1 全部 *_test.ta（含 origin-check 与 E2E skip 契约门）
make test-module M=<name>     # 单模块，如 M=agent / M=llm / M=session
make test-scenarios           # L2：agent loop + fake LLM/tools/WAL/trace
make smoke                    # L3-offline：fake LLM 的日常机械回归，无需网络
make smoke-real               # L3-real：真模型 + 真 HOME（需 ~/.ai/auth.json）
make test-acp                 # L3：真实 fd 的 ai acp 进程 + 假 LLM provider
make test-e2e [CASES="..."]   # 真模型端到端 case
make check-real               # smoke-real + test-e2e (+ 可选 test-corpus/stress)
make origin-check             # 规则 ↔ 向量双向门（已含 rule-vector-check）
make test-gate-integrity      # 门禁诚信：注入必失败断言，验证 FAIL 必非零退出
make test-corpus              # 真实 ~/.ai/sessions 语料回归（只读）
make trace-decode             # 构建 tinyactor 的 trace_decode
make vendor                   # 按 tinyactor.deps/lock 生成 vendor/（不入库）
```

`make test` / `test-module` / `test-scenarios` 自带 wall-clock watchdog；缺 `timeout`/`gtimeout`
会显式失败，不要用 `TEST_JOBS=0` 之类手段绕过。

### 部分测试（本地开发默认）

`make test` 会跑全部 `tests/*_test.ta`（CI 上仅 36 个文件串行就约 20 分钟）；改一处不要全跑：

```bash
make test-module M=<name>      # 只跑 tests/<name>_test.ta，如 M=agent / M=llm / M=session
make test TESTS="tests/agent_test.ta tests/llm_test.ta"   # 显式指定文件列表（覆盖 TESTS 变量）
TEST_JOBS=1 make test TESTS="tests/agent_test.ta"         # 单 worker，定位并发踩踏时
```

- 以上仍会带 `origin-check` 与 E2E skip 契约门；`test-module` 同样有 watchdog。
- `TA_LOOSE=1` 只是临时对照别的工具链，绿不算可复现证据；交付必须回到 pin 的 sha。
- 新增测试往 `tests/tmp` 写文件要带 `monotonic_ms` 后缀或独占文件名，否则并发 pool 互相踩踏
  （`tests/pool.sh` 的纪律）。
- 交付前再跑全量 `build / test / test-scenarios / smoke / origin-check`；单模块绿不等于交付绿。

## 验证纪律

- **先证据后代码**：每条行为规则必须有可观察向量；向量来源只写三种——`原源码`（路径+行号/符号）、
  `实测`（真实命令）、`规格推导`（用户/设计约束，写明依据）——统一收在 `tests/ORIGIN.md`。
- 交付前过门：`make build`、`make test`、`make test-scenarios`、`make smoke`、`make origin-check`；
  smoke 通过再看 `make smoke-real` / `make test-acp`。无对应向量的规则不算实现完成。
- 不写「自洽但不等价」的测试：断言必须来自原项目行为或明确写进契约的推导。
- 测试失败时如实报告命令、退出码、关键输出；**不要改断言让它变绿**。

## Git / 提交

- 仓库根规则适用：**不提交到 `main`**；基于 `origin/main` 建 feature branch / worktree，改完 push 并开 PR。
- 提交前自查：`git diff`、`git diff --cached`；确认没有复制粘贴错误、未用 import / 函数、
  漏检查的 `err`，以及文档中失效的路径 / 类型 / 函数名。
- 改了架构 / RPC / session / compaction → 同步 `docs/design/*.md`、`docs/modules/*.md`、`tests/ORIGIN.md`；
  架构级变化（新功能 / 删除功能 / 设计转向）→ 在仓库根 `CHANGELOG.md` 加一条 **what + why** 的条目。
- `docs/archive/` 是历史不维护；`docs/adr/` 不可变。

## 维护流程

- **依赖与工具链**：TA 版本 pin 在 `tinyactor.deps` / `tinyactor.lock`（第 4 列是 sha），
  `vendor/` 是生成物不入库；升级走 `tinyactor vendor --update` 并提交新 lock。`ta-gate`
  报漂移时按它打印的修法重装到 lock 的 sha，或在 vendor 树里重解析；不要只改目录名蒙混。
  Go 侧 `go.mod` 变更见根 `AGENTS.md`。
- **分支 / PR / CI**：不提交 `main`，基于 `origin/main` 开 worktree + feature branch
  （`<feat|fix|docs|test|analysis>/<short-slug>`），push 后开 PR；CI 的 `ta-tests` job 跑
  `vendor / build / trace-decode / test / test-scenarios / smoke`（`AI6_SMOKE_SLOW=8`）。
  `check-real`、`test-e2e`、`test-corpus` 不进 CI，交付前手工按需要跑。
- **发布 / 版本**：目前没有发布流程，不要自行打 tag 或加版本号；`version` 原版包在 ai6 中
  明确 deferred。
- **本地调试闭环**：`make build` → `bin/ai --help` → `bin/ai serve --id <id> --id-file <path>`
  （可加 `--role coder` / `--input-file f`，走 Unix socket），配合 `bin/ai watch --id <id>`
  （`--follow --pretty`）、`bin/ai send --id <id> --wait "text"`、`bin/ai kill <id>`；`bin/ai acp` 是 stdio
  NDJSON。需要真模型时用 `make smoke-real` / `make test-acp`，别污染真实 run 目录。
- **定期审计 / 清理**：用 `reclaim-entropy` 技能找无当前承重理由的维护面；被否决或延期的候选
  追加到仓库根 `docs/simplification-notes.md`（append-only，标记 `done` 带 PR，不删条目）。
  审计类 agent 只读；只清理自己创建的 run 与 `agent-$RUN_ID-*` session。

## Subagent 纪律

- 同时运行的 subagent ≤ 5（provider 限流）。
- `ai serve` 必须用 tmux 后台；spawn 时登记 `~/.ai/runs/$RUN_ID/subagent`；
  任务结束 / 失败都要 `ai kill`，且只清理 `agent-$RUN_ID-*` session。
- 长输出任务在任务书里指定结果文件路径，回报写文件而不是长 stdout。
- **审计 / 核对类 subagent 只读**：可以写独立报告文件，禁止修改
  `docs/design*.md`、`docs/modules/*.md`、`tests/ORIGIN.md` 或任何实现文件。
- 子 agent 不得自行派出孙 agent，除非任务书明确授权。

## 风格

- 本子树文档与代码注释用中文；术语保留英文原名（如 `TurnEnd`、`Deps`、`Conn`、`ACP`）。
- 改动小而可归因：每个 changed line 都能追溯到某条规则 / 向量 / 用户请求。
- 不擅自「顺手改进」无关代码；发现死代码或疑点先报告。