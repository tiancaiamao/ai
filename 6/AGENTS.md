# AGENTS.md — `6/`（TinyActor / `ta`）

适用于 `6/` 子树所有 agent；与根 `AGENTS.md` 冲突时以本文件为准。本子树文档/注释用中文，术语保留英文。
代码：当前 checkout 的 `6/`（相对路径）；Go 历史参考实现：`go` 分支的 commit `2868ba89ac56a6b334c1285406a5d20c914c814c`。

## 现状与过渡

- `docs/design.md` 已 APPROVED，brainstorm hard gate 已过；施工单 `docs/design/GAPS.md`（W1–W9）。
- `main` 的 agent 后端只维护 TA，Go `run6` TUI 前端保留；`go` 分支保留旧 Go agent，仅修复 blocking 问题。新功能与行为变更以 TA 为准，保持 ACP/session 等已有契约，并在 `tests/ORIGIN.md` 保留历史来源和有意偏离。
- 依赖 pin 在 `tinyactor.deps`/`tinyactor.lock`（第 4 列 sha），`vendor/` 生成物不入库；`bin/ai` → `build/ai6.tabc` + `tavm`（`TINYACTOR_HOME` → PATH → `vendor/tinyactor`）。
- TinyActor 语言摩擦记到 `tiancaiamao/tinyactor` 的 `docs/ux-log.md`，不在本目录堆 workaround；通用库上移标准库。
- 复现优先假 LLM / 离线 smoke，不用真实会话和模型做日常回归。

## 必读（按顺序）

`docs/design.md` → `docs/design/README.md` + 相关 `docs/design/*.md` → `docs/upstream/DECISIONS.md`（Q1–Q7，**冲突以此为准**）→ `docs/design/GAPS.md` → `docs/modules/README.md` + 相关模块文档 → `tests/ORIGIN.md`（向量来源/归一化）→ `docs/analysis-acp-context-loss-and-architecture-deviation.md`。

## 架构纪律（旧稿作废）

- 单内核、长寿命 agent：每进程一个 App + 一个共享 Agent（DECISIONS Q1）；不要每 turn/prompt 新建 actor。`session/prompt` 只投递，`session/load` 按上次 compaction 点水合；ACP 路径「每 prompt 新建、messages 空」是已知失忆根因。
- ACP 是唯一控制协议（D8）：`Conn` 抽象 stdio/Unix socket，`ls/send/watch/kill` 也是 ACP client（`~/.ai/runs/<id>/control.sock`）；禁止新增 ctl 自有 JSONL 信封。
- 会话（D9/D11）：`~/.ai` base，sanitize/header/entry/`meta.json` 逐字对齐原版；lazy 加载；不做 fork/rewind/entry 树。
- 压缩（D10）：真 ask-LLM、canary、官方模板、归档分页、`compaction_hint`、按 token 切分；禁止简化版。
- prompt 前缀（D11）：按 session+workspace 冻结，skills 先于 instructions，`runtime_state` 等易变量只在前缀后。
- 不做 hooks/middlewares（D12，含 `destructive_guard`）；`allowedRoots` 收紧是有意偏离，必须登记 `tests/ORIGIN.md`。
- 依赖单向：`common ← config/llm/tools/trace ← context ← agent ← acp/ctl ← CLI`，无环；副作用注入窄接口，actor 只持 `Pid`。
- agent loop 双层：内层工具回合（LLM 流→聚合 tool_call→并发执行→回喂→再 LLM，不发 `TurnEnd`）；外层完整 turn（prompt 队列 + cancel，恰好一个 `TurnEnd`，写最终 WAL，唤醒 `send --wait`）。`--max-turns` 已移除。
- 改契约顺序：契约 → `DECISIONS` → `ORIGIN` 候选 → 实现；不得只改代码。
- Go 版行为是历史参考，不再作为新功能的默认规范；既有契约及其有意偏离见 `tests/ORIGIN.md`。

## 命令（在 `6/` 下）

Targets: `build`, `test`, `test-module M=<name>`, `test-scenarios`, `smoke`, `smoke-real`,
`test-acp`, `test-e2e [CASES="..."]`, `check-real`, `origin-check`, `test-gate-integrity`,
`test-corpus`, `trace-decode`, `vendor`.

`test`/`test-module`/`test-scenarios` 带 watchdog（缺 `timeout`/`gtimeout` 显式失败）；`smoke` 离线 fake LLM，`smoke-real` 需 `~/.ai/auth.json`，`test-corpus` 只读真实 sessions。

部分测试（本地开发默认）：

```bash
make test-module M=agent                                   # tests/agent_test.ta
make test TESTS="tests/agent_test.ta tests/llm_test.ta"    # 覆盖 TESTS
TEST_JOBS=1 make test TESTS="tests/agent_test.ta"          # 单 worker 查并发踩踏
```

仍带 origin-check + E2E skip 门；`TA_LOOSE=1` 绿不算可复现证据。`tests/tmp` 文件加 `monotonic_ms` 后缀或独占名，否则 pool 互踩（`tests/pool.sh`）。

## 验证与交付

每条行为规则必须有向量；来源仅 `原源码`（路径+行号/符号）、`实测`（真实命令）、`规格推导`（依据），收在 `tests/ORIGIN.md`。断言不得自洽但不等价。失败如实报命令/退出码/输出，不改断言求绿。
交付前：`make build test test-scenarios smoke origin-check`；再按需 `smoke-real` / `test-acp` / `test-e2e` / `check-real`。单模块绿 ≠ 交付绿。

## 维护 / Git

根 `AGENTS.md` 的分支/PR/审计规则适用（不提交 `main`，worktree + feature branch，`reclaim-entropy` + append-only `docs/simplification-notes.md`）。
TA 依赖升级 `tinyactor vendor --update` + 提交新 lock；`ta-gate` 漂移按提示重装到 lock sha 或在 vendor 树重解析，不要改目录名蒙混。
CI `ta-tests` 跑 vendor/build/trace-decode/test/test-scenarios/smoke（`AI6_SMOKE_SLOW=8`）；`check-real`/`test-e2e`/`test-corpus` 手工按需要跑。无发布流程，不打 tag/加版本号。
本地闭环：`make build` → `bin/ai --help` → `bin/ai serve --id <id> --id-file <path>`（`--role coder`/`--input-file f`）→ `bin/ai watch --id <id> [--follow --pretty]` / `send --id <id> --wait "text"` / `kill <id>`；`bin/ai acp` 是 stdio NDJSON。

**沙箱现场必须用本工作树的 `bin/ai`**：wrapper exec 的是自身 `$root/build/ai6.tabc`（tavm 解析顺序 TINYACTOR_HOME → PATH → 本树 vendor）。拿主仓 wrapper（或 PATH 上的 tavm）跑场景 = 测主仓 build 的字节码——它可能属于别的分支或陈旧产物，症状会被错归因到当前分支（实例：#543 重开的「f78a25a 40s 确定性复现」实为主仓 scratch1 陈旧 build 的现场；干净 f78a25a 多场景均不可复现）。场景前先 `make build`，并用 `tavm --version` + `build/ai6.tabc` 的 mtime 核对被测产物。

## Subagent / 风格

并发 ≤ 5；`ai serve` 用 tmux 后台，spawn 登记 `~/.ai/runs/$RUN_ID/subagent`，结束/失败都 `ai kill`，只清 `agent-$RUN_ID-*`。长输出指定结果文件路径。审计/核对类只读，可写独立报告，禁改设计/ORIGIN/实现。子 agent 不得自派孙 agent（除非明确授权）。
改动小而可归因；不顺手改无关代码，疑点先报告。