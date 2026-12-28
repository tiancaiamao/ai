---
name: subagent
description: 使用 ai serve/send/watch/kill 控制子 agent 的通用指引。所有需要子 agent 的技能都应参考此技能，而非重复定义 spawn/cleanup 流程。
---

# Subagent Operations Guide

通过 `ai` CLI 的 `serve`/`send`/`watch`/`kill` 控制子 agent，实现任务委派和并行执行。

**本技能是子 agent 操作的唯一权威参考。** 其他技能（pge、review、explore、worker-judge、debate 等）如需使用子 agent，应引用本技能，而非重复定义 spawn/watch/kill 流程。

## When to Use

- 需要将任务委派给独立 agent（探索、实现、审查、验证等）
- 需要并行执行多个独立子任务
- 需要隔离上下文（子 agent 不继承主 agent 的对话历史）

**不要用于：** 简单的 bash 命令（直接执行即可）

## ⚠️ Concurrency Limit

**同时运行的子 agent 不得超过 5 个**（主 agent 不计入）。

原因：LLM 提供商限流——并发稍高即触发 API rate limit，导致子 agent 卡住或失败。

**本技能是并发上限的唯一出处**：`pge`、`explore` 等其他技能只引用此处，不重复给出数字。

## Run ID

你的 run ID 在 `<agent:runtime_state>` 的 `run_id` 字段。bash 命令中：

```bash
RUN_ID=<your run_id from runtime_state>
```

`run_id` 为空 = 独立运行（非 `ai serve` 启动），不使用本技能的隔离机制。

## Agent Lifecycle（完整生命周期）

每个子 agent 必须经历 Spawn → Wait → Cleanup 完整生命周期。根据任务传递方式选择路径：

### 路径 A（推荐）：spawn 时传任务 → watch 等待

spawn 时通过 `--input-file` 传入任务，子 agent 收到后自动开始处理，用多轮有界 watch 循环观察（见阶段 2）。**不需要 `send`。**

### 路径 B：spawn 空壳 → send --wait 发任务 → watch 等待

spawn 时不传任务，用 `send --wait` 发送任务。`send --wait` 内部先订阅事件流再发送，是**原子握手**——消除"spawn 后立即 watch 因子 agent 未就绪而空返回"的 race condition。⚠️ 但 `send` 会注入新 prompt，路径 A（已传任务）用 send 会打断执行中的任务，直接 watch 即可。

### 阶段 1: Spawn

**⚠️ `ai serve` 是阻塞命令，必须用 tmux 后台运行。** 不能用 `&`（bash tool 的 pipe 会卡死）。

**💡 任务传递：** 短指令（<100 chars）用 `--input`；多行/长文本**必须** `--input-file`（`--input` 内联长文本在 tmux 中极易因 quoting 问题导致 serve 立即退出）。spawn 空壳（不带任务）是支持的用法（预热、条件分发、多轮交互），但务必安排后续 `ai send`，避免空跑。
**⚠️ 用 `--role`，别手写 `--system-prompt`**（大多数场景 `--role coder` 是默认值都不用写；两者同设时 `--system-prompt` 覆盖 `--role`）。
**🩹 防泄漏：** `ai serve` 是长驻进程，`agent_end` ≠ 进程退出——**cleanup 没有捷径，唯一方式是显式 kill**（见阶段 4）；session 命名必须守 `agent-$RUN_ID-*` 约定，否则 cleanup recipe 的 grep 匹配不到。

```bash
RUN_ID=<your run_id from runtime_state>

TMUX_SESSION="agent-$RUN_ID-my-task"          # 命名必须含 $RUN_ID（cleanup recipe 依赖）
ID_FILE="/tmp/agent-$RUN_ID-my-task.id"

# 清理可能存在的旧 session 和 id 文件
tmux kill-session -t "$TMUX_SESSION" 2>/dev/null
rm -f "$ID_FILE"

# 启动（--input-file 传任务；长文本/多行绝不用 --input，tmux quoting 会让 serve 立即退出）
echo "$TASK_PROMPT" > /tmp/task-$RUN_ID.md
tmux new-session -d -s "$TMUX_SESSION" \
  "ai serve --role coder --input-file /tmp/task-$RUN_ID.md --name 'my-task' --id-file $ID_FILE"

# 等待 id 文件生成（serve 启动后写入；慢启动兜底重试一次）
sleep 2
CHILD_ID=$(cat "$ID_FILE" 2>/dev/null || true)
if [ -z "$CHILD_ID" ]; then sleep 5; CHILD_ID=$(cat "$ID_FILE"); fi

# ⚠️ 必须登记（kill safety 依赖此文件）
echo "$CHILD_ID" >> ~/.ai/runs/$RUN_ID/subagent
```

**为什么 `--id-file` 而非 `tmux capture-pane`：** 前者不受 pane 内容格式影响。
**为什么 `echo >> subagent`：** cleanup 只 kill 文件里登记的 ID——这是"绝不误杀其他 agent"的保证。

### 阶段 2: 等待子 agent 完成

#### Watch Loop（标准等待方式）

`watch --follow --pretty` 是等待子 agent 的标准方式。它纯观察，不注入 prompt，不打断子 agent。

**默认 10m 上限（对齐实现，2026-12 核实）：** 不加 `--timeout` 时默认 10m（源码 `defaultFollowWatchTimeout`），到点优雅退出（exit 2），stderr 打印：

```
--- watch timeout after 10m; agent may still be running ---
--- retry: ai watch --id <id> --follow --pretty --timeout 10m ---
```

**超时不证明子 agent 已停止或 turn 已结束**。确认 watch 客户端确实以 exit 2 退出后，可按 retry 提示重新 watch；不能因此重发 prompt。`--timeout 0` = 无上限，不推荐（丧失决策点）。

**标准一轮**（`--timeout` 控制客户端的观察窗口；如果 `bash` 有硬执行上限，给客户端留足退出时间）：

```bash
ai watch --id "$CHILD_ID" --follow --pretty --timeout 10m > /tmp/watch-$CHILD_ID.log 2>&1
#    ↑ 若需要设置 bash 硬执行上限，可传 timeout: 700（秒）
WATCH_EXIT=$?; tail -10 /tmp/watch-$CHILD_ID.log
# 轮间决策：exit code + 输出结尾 + git diff → 继续下一轮 / kill / 收结果
```

若 `bash` 返回运行中的 task ID，原来的客户端还在运行。用 `task_wait` 等待该 ID，或在支持自动通知的预览中结束当前轮等待事件；不要因交接重新 watch，更不要重发 `send --wait` 的 prompt。取消该 task 只会停止本地客户端，不会停止被观察的子 agent。客户端真正退出或断线后，可以重新 watch，但不能据此判定远端失败或重发 prompt。Go 和 TinyActor 的 managed `bash` 都是显式预览；普通构建仍是直接执行的硬超时。

**⛔ 禁止 sleep 轮询。** `sleep N` + 检查文件/状态的循环是在用整轮 LLM 调用模拟 wait（实测一个 session 烧掉 ~1030 轮）。等待一律走 watch 轮；sleep 只允许在单条命令内部（如 `sleep 2` 再探测）。
**⛔ 禁止 pipe**：`2>&1 | tail -5` 会丢上下文、让 `$?` 取到 tail 的 exit code，也可能在硬超时后丢失 partial output。重定向到文件 + `tail` 分开做。

**watch --id 适用于任意 run**（如编排中兄弟 agent 的产出）：拿到其 run ID（非 session uuid）直接 watch，不要轮询它的输出文件。

**watch 返回后，判断子 agent 状态：**

| exit code | 输出结尾特征 | 含义 | 行动 |
|---|---|---|---|
| 0 | `ai: turn complete`（无 `ai: error:` 行） | turn 成功完成 | → cleanup |
| 3 | `ai: turn ended with error` | turn 以 error 结束（网络抖动、LLM 报错） | → 见 [references/troubleshooting.md](references/troubleshooting.md) |
| 2 | `--- watch timeout after ...` | 超时，子 agent 可能还在跑 | → `git diff --stat` 检查产出：有产出 → 再 watch 一轮；无产出且进程不在（`ai ls`/ps 确认）→ kill |
| 1 | `agent process <id> exited` | 进程异常退出 | → 检查产出 + /resume（见 [references/troubleshooting.md](references/troubleshooting.md)） |
| 1 | `agent stream closed but process <id> still alive` | 连接断开，进程可能活着 | → 重新 watch，不要据此 kill |

> watch 等的是 turn_end 事件；`ai serve` 是长驻进程，不存在"等到进程退出"。子 agent 等 LLM 响应时（rate limit retry，watch 中可见 `llm_retry` 事件）可能几分钟无输出但不是卡死。

#### send --wait 的正确用途

`send --wait` 注入新 prompt，**不是标准等待方式**。仅两个场景：① 路径 B 的原子握手（spawn 空壳后发任务）；② 多轮指令（如 PGE 中 Evaluator 反馈后让 Generator 修复）：

```bash
ai send --id "$CHILD_ID" --wait --timeout 5m "Fix the bug in auth.go"   # 消息是位置参数，没有 --message flag
```

⛔ 不要用 `send --wait` 收集 `--input-file` 任务的回复——会打断执行中的任务，用 watch。

#### 长输出任务：写文件 + Watch

预期输出很长（review、探索、设计文档）时，在任务 prompt 中要求子 agent 把结果写入 `/tmp/result.md`，watch 等完成后 `cat`——避免 `send --wait --summary` 的截断问题。

### 阶段 3: 多轮交互（可选）

给运行中的子 agent 发新指令 = `send --wait`（见上方"send --wait 的正确用途"）。

### 阶段 4: Cleanup（⚠️ 必须执行）

watch 返回后**必须**显式清理（serve 长驻不退出）：

```bash
# 从 subagent 文件读取所有子 agent ID 并逐一 kill
RUN_ID=<your run_id from runtime_state>
while read -r CHILD_ID; do
  ai kill --id "$CHILD_ID" 2>/dev/null
done < ~/.ai/runs/$RUN_ID/subagent

# 清理 tmux sessions（只清理自己的）
# ⚠️ 只 kill session 名匹配 "agent-$RUN_ID-*" 的 tmux session
tmux list-sessions -F '#{session_name}' 2>/dev/null | grep "^agent-$RUN_ID-" | while read -r s; do
  tmux kill-session -t "$s" 2>/dev/null
done

# ⚠️ tmux kill-session 不保证杀死 ai serve 进程（2026-09-26 实测：杀 8 个 session
# 后 6 个 serve 成孤儿继续存活，最老 3 天）。所以下面是两步，不是一步，
# 且 pkill / pgrep 都限定在 $RUN_ID 前缀上——绝不用 ai kill --all 或 pkill -f "ai serve"，
# 那会杀掉其他 agent 的进程。
pkill -f "id-file /tmp/agent-$RUN_ID-" 2>/dev/null

# 验证：tmux session 数归零不算清理完成，必须确认进程也归零
pgrep -af "id-file /tmp/agent-$RUN_ID-" || echo "no ai serve processes left for $RUN_ID"

# 清理 id 文件
rm -f /tmp/agent-$RUN_ID-*.id

# 清理 subagent 记录
rm -f ~/.ai/runs/$RUN_ID/subagent
```

### 生命周期铁律与 Kill Safety

**只允许两种 kill**：`ai kill --id`（仅限 subagent 文件中登记的 ID）和 `tmux kill-session -t`（仅限 `agent-$RUN_ID-*`）。⛔ 绝对禁止 `ai kill --all`、kill 未登记 ID、`tmux kill-server`。

| 规则 | 违反后果 |
|------|---------|
| **每个 spawn 必须对应一个 kill**（无任何 flag 可替代） | 进程堆积，内存泄漏（每个 ~20MB，2026-09-26 实测泄漏 ~20 session + 29 serve 进程） |
| **任务确认完成后立即 kill** | 延迟 kill = 忘记 kill。watch 超时不等于完成——先检查再决定 |
| **异常路径也要 kill** | 主 agent 崩溃会留下孤儿进程 |
| **spawn 后必须写入 subagent 文件** | 无法追踪子 agent，可能忘记 cleanup |
| **tmux session 名必须含 `$RUN_ID`** | cleanup recipe 的 grep 匹配不到 → 整批泄漏 |

## Timeout 策略

- **核心原则：多轮有界 watch + 轮间决策**（详见阶段 2 Watch Loop）。总时长由轮次决定，轮长按任务选（5–15m 常见）；崩溃检测最坏延迟 = 一个 watch 周期，这是显式 trade-off。
- **`ai serve --timeout`**：设大值（如 `30m`）或不设。不要用 serve 超时控制流程——子 agent 被超时杀死会导致工作丢失。
- **⛔ 禁止短轮询（<40s）**：每次 watch 的 toolResult 都进 context，短轮询是 compaction 次数暴涨和 token 浪费的主因。
- **超时轮结束后**：`git diff --stat` 无变化 且 `ai ls`/ps 显示进程已消失 → 确认卡死/崩溃，kill 并报告（连续两轮无输出且无产出才考虑 kill）。有产出 → 子 agent 在推进，再 watch 一轮；kill 后发现有产出 → 在此基础上继续，**不要从零重做**。rate limit retry 期间也无输出，但不是卡死——watch 中可见 `llm_retry` 事件。
- 网络错误 / 崩溃 / /resume 复活 → 见 [references/troubleshooting.md](references/troubleshooting.md)。

## Listing & Orphan Cleanup

自己的子 agent 列表 = `cat ~/.ai/runs/$RUN_ID/subagent`。⛔ 绝不用 `ai ls` 决定 kill 目标（它显示全局所有 agent）。

主 agent 中断/崩溃遗留的孤儿：按 subagent 文件逐一 `ai kill --id`，清理 `agent-$RUN_ID-*` tmux sessions，**报告给用户**清了哪些。

## ai serve Flags

| Flag | Description |
|------|-------------|
| `--system-prompt <string\|@file>` | Custom system prompt. `@file` reads file content. |
| `--input <string>` | Initial prompt to send after startup |
| `--input-file <path>` | Read initial prompt from file (avoids ARG_MAX) |
| `--name <string>` | Human-readable name |
| `--role <coder\|orchestrator\|validator>` | Agent role (affects system prompt) |
| `--timeout <duration>` | Total execution timeout (e.g., `10m`, `600s`) |
| `--session <path>` | Resume from existing session — **must be the session DIRECTORY path** (containing messages.jsonl), NOT the file path itself |
| `--id-file <path>` | Write run ID to file after startup (for background mode) |

## ai send --wait Flags

| Flag | Description |
|------|-------------|
| `--wait` | 发送消息后阻塞等待 agent 处理完成，实时流式输出回复 |
| `--summary` | 只输出最终文本，不显示 tool calls/thinking |
| `--timeout <duration>` | 最多等待时间（默认 4m；`0` = 无限等待） |
| `--id <string>` | 目标 agent 的 run ID |

**两个超时消息不同，勿混淆：** `send --wait` 超时（exit 2）打印 `--- timeout after ...: agent's turn is STILL IN FLIGHT, the response above is INCOMPLETE ---`；`watch --follow` 超时打印 `--- watch timeout ...; agent may still be running ---` + retry 提示。

## Troubleshooting & Advanced Patterns

网络错误 / 崩溃复活（/resume）/ NOTIFY 回调编排 / 探活三件套 / 常见坑对照表 → **[references/troubleshooting.md](references/troubleshooting.md)**。平时不需要读；遇到 exit 1/3、子 agent 无响应、或要编排多个长任务时再加载。

## Relationship to Other Skills

本技能是子 agent 操作的**单一事实来源**。其他技能（pge / explore / debate / review / worker-judge）引用本技能，不重复定义 spawn/watch/kill 流程。
