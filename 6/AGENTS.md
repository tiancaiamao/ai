# AGENTS.md — ai6 项目共同指令

本文件对所有在本目录工作的 agent（主 agent 与 subagent）生效。开始工作前先读完。

## 项目目标

用 TinyActor 重写 `/Users/genius/project/ai`，交付一个日常可用的 agent：
tmux 下 `serve` / `watch` / `send` / `kill`，带 skills、tools、subagent、
context compaction、session WAL 与 trace。目录：`/Users/genius/project/ai6`。

## 硬门（brainstorm 纪律）

- **`docs/design.md` 标记 DRAFT 且用户未明确批准前，禁止写 ai6 的实现代码**
  （`src/`、`tests/*.ta`、`bin/` 等）。可以写文档、计划、审计、独立基础库。
- 用户已授权在独立仓库 `/Users/genius/project/tinyactor`（及 `tinyactor-pkgs`）
  补基础库；那里的工作不受 ai6 实现门限制。
- 遇到 TinyActor 语言摩擦，记录到
  `/Users/genius/project/tinyactor/docs/ux-log.md`，不在 ai6 里堆 workaround。

## 必读文档（按顺序）

1. `docs/design.md` — 总体架构与 P0 验收场景。
2. `docs/modules/README.md` — 模块索引与「规则 → 向量」约定。
3. 与你任务相关的 `docs/modules/*.md` — 每个模块的可观测边界、契约、规则、向量。
4. `/Users/genius/project/ai` 对应源码只在需要锚点时只读查阅；不修改。

## 默认取舍原则

- 用户未明确指定且我拿不准时，**以原版 ai 的既有行为为准**，以 `/Users/genius/project/ai` 的源码与文档为锚点。
- 任何有意的偏离必须写进 `tests/ORIGIN.md`，注明来源与理由；不得把偏离当成「与原版等价」。

## 架构纪律

- **actor 模型**：一个 session 一个 agent actor，独占 `messages` / queue /
  cancel 状态；llm stream、tool exec、trace、session 都是被注入的窄接口，
  由 deps 创建 actor，agent 只持有 Pid。agent 源码禁止直接出现
  `tcp.connect` / `os.read_file` / `process.run` / 文件句柄操作。
- **agent loop 是双层**：
  - 内层「工具回合循环」：LLM 流 → 聚合 tool_call → 并发执行 → 回喂结果
    → 再次 LLM；直到 LLM 给出无 tool_call 的最终响应。内层**不发 TurnEnd**。
  - 外层「完整 turn 循环」：管 prompt 队列与 cancel，内层结束后**恰好发一个
    `TurnEnd(reason)`**，写最终 WAL，唤醒 `send --wait` 的等待者。
  - `maxTurns`（默认 0 = 不限）计的是内层工具回合数，不是外层 turn 数。
- 模块依赖单向：`common ← llm / tools / trace ← agent ← ctl ← CLI`，无环。
  所有副作用通过 `Deps` 注入，测试里可替换为 fake。
- 通用基础能力（数据结构、json、sse/chunked 帧解析等跨项目复用的）放 TinyActor 仓库标准库，不在 ai6 里手写第二份；仅单个项目使用的模块放项目内（如 `modules/llm/wire/{sse,chunked}.ta`，它们依赖 ai6 的 `types`/`common`，不该上移）。

## 验证纪律

- 先证据后代码：每条行为规则必须有可观察向量；向量来源写入
  `tests/ORIGIN.md`（来源：原项目测试 / 设计推导 / 用户验收场景）。
- 三层门：L1 模块独立测试（`make test-module M=<name>`）、L2 内核场景
  （fake LLM/tools，`make test-scenarios`）、L3 真实 smoke
  （`serve/watch/send/kill` 跑一个读代码→改文件→跑测试的任务）。
- 不写「自洽但不等价」的测试：断言必须来自原项目行为或明确写进设计文档的推导。
- 测试失败时报告真实命令、退出码、关键输出；不要改断言让它变绿。

## Subagent 纪律

- 同时运行的 subagent ≤ 5（provider 限流）。
- `ai serve` 必须用 tmux 后台；spawn 时登记 `~/.ai/runs/$RUN_ID/subagent`；
  任务结束/失败都要 `ai kill` 并只清理 `agent-$RUN_ID-*` session。
- 长输出任务要求在任务书里指定结果文件路径，回报写文件而不是长 stdout。
- **审计/核对类 subagent 只读**：可以写独立报告文件，禁止修改
  `docs/design.md`、`docs/modules/*.md` 或任何实现文件。
- 子 agent 不得自行派出孙 agent，除非任务书明确授权。

## 风格

- 文档用中文，代码注释用中文；术语保留英文原名（如 `TurnEnd`、`Deps`）。
- 改动要小而可归因：每个 changed line 都能追溯到某个规则/向量/用户请求。
- 不擅自「顺手改进」无关代码；发现死代码或疑点先报告。