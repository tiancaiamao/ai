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

## How to Get Your Run ID

你的 run ID 在 `<agent:runtime_state>` 的 `run_id` 字段中。例如：

```yaml
context_meta:
  run_id: abc123
  ...
```

如果 `run_id` 为空，说明你是独立运行的（非 `ai serve` 启动），此时不使用本技能的隔离机制。

**在 bash 命令中，用 `$RUN_ID` 引用自己的 run ID**（从 runtime_state 中读取后赋值）：

```bash
RUN_ID=<your run_id from runtime_state>
```

## Agent Lifecycle（完整生命周期）

每个子 agent 必须经历 Spawn → Wait → Cleanup 完整生命周期。根据任务传递方式选择路径：

### 路径 A（推荐）：spawn 时传任务 → watch 等待

```
┌─────────────────┐     ┌───────────────────┐     ┌──────────┐
│ Spawn           │────►│ Watch Loop        │────►│ Cleanup  │
│ (--input-file)  │     │ (watch --follow)  │     │ (kill)   │
└─────────────────┘     └───────────────────┘     └──────────┘
```

spawn 时通过 `--input-file` 传入任务。子 agent 收到后自动开始处理，用多轮有界 watch 循环观察（见阶段 2）。**不需要 `send`。**

### 路径 B：spawn 空壳 → send 发任务 → watch 等待

```
┌─────────────────┐     ┌───────────────────┐     ┌───────────────────┐     ┌──────────┐
│ Spawn           │────►│ Send + Wait       │────►│ Watch Loop        │────►│ Cleanup  │
│ (不带 --input)  │     │ (send --wait)     │     │ (watch --follow)  │     │ (kill)   │
└─────────────────┘     └───────────────────┘     └───────────────────┘     └──────────┘
```

spawn 时不传任务，然后用 `send --wait` 发送任务。`send --wait` 同时起到**原子握手**的作用——确认子 agent 已启动并响应。

> **为什么 `send` 存在？** spawn 和 watch 不是原子操作：spawn 后立即 watch，可能因子 agent 尚未就绪而空返回，主 agent 误判为失败。`send --wait` 内部先订阅事件流再发送消息，保证子 agent 已响应后才返回，消除了这个 race condition。
>
> **但 `send` 会注入新 prompt。** 对路径 A（已通过 `--input-file` 传了任务），用 `send` 会打断正在执行的任务。路径 A 直接用 watch 即可。

### 阶段 1: Spawn

**⚠️ `ai serve` 是阻塞命令，必须用 tmux 后台运行。** 不能用 `&`（bash tool 的 pipe 会卡死）。

**💡 `--input` 建议：** 推荐在 spawn 时通过 `--input-file` 传入任务指令（**不要用 `--input` 传长文本**）。`--input` 内联长文本在 tmux 中极易因 quoting 问题导致 serve 立即退出（session 找不到）。规则：

- **短指令（<100 chars）**：`--input 'Fix the bug in auth.go'` 即可
- **多行/长文本（>100 chars 或含换行/引号/特殊字符）**：⚠️ **必须**先写入 /tmp 文件，再用 `--input-file /tmp/task.md`
- 不带 `--input` spawn 空壳是支持的用法（如预热、条件分发、多轮交互），但务必在流程中安排好后续 `ai send`，避免遗忘导致空跑浪费 token。

**⚠️ 推荐用 `--role`，避免手写 `--system-prompt`：** 大多数场景应使用 `--role coder`（默认值），`ai` 会自动加载对应的 system prompt。仅在需要高度定制化的 role（如 validator with specific checklist）时才用 `--system-prompt`。注意：同时设置两者时，`--system-prompt` 会覆盖 `--role`。
**🩹 防泄漏纪律（2026-09-26 实测）：** `ai serve` 是长驻进程，**不会自动退出**——`agent_end` 只代表当前 prompt 处理完，不代表进程退出；turn 完成后进程仍存活（且仍能接受 `ai send`）。因此：**cleanup 没有捷径，唯一可靠方式是显式 kill**（见下方 Cleanup recipe）；session 命名必须守 `agent-$RUN_ID-*` 约定，否则 recipe 的 grep 匹配不到。泄漏实测案例（2026-09-26 tinyactor PGE run）：~20 个 tmux session + 29 个 `ai serve` 进程，全部源于漏 kill + 命名违约。

```bash
# 从 runtime_state 获取自己的 run ID
RUN_ID=<your run_id from runtime_state>

# 生成唯一的 tmux session 名和 id-file 路径
TMUX_SESSION="agent-$RUN_ID-my-task"
ID_FILE="/tmp/agent-$RUN_ID-my-task.id"

# 清理可能存在的旧 tmux session 和 id 文件
tmux kill-session -t "$TMUX_SESSION" 2>/dev/null
rm -f "$ID_FILE"

# 启动子 agent
tmux new-session -d -s "$TMUX_SESSION" \
  "ai serve --role coder \
   --input 'Fix the bug in auth.go' \
   --name 'fix-auth' \
   --id-file $ID_FILE"

# 等待 id 文件生成（serve 启动后写入；慢启动兜底重试一次）
sleep 2
CHILD_ID=$(cat "$ID_FILE" 2>/dev/null || true)
if [ -z "$CHILD_ID" ]; then sleep 5; CHILD_ID=$(cat "$ID_FILE"); fi

# ⚠️ 重要：记录子 agent ID 到自己的 subagent 文件（用于隔离和 cleanup）
echo "$CHILD_ID" >> ~/.ai/runs/$RUN_ID/subagent
```

**如果任务描述很长**（比如超过 shell ARG_MAX），用 `--input-file`：
```bash
TMUX_SESSION="agent-$RUN_ID-long-task"
ID_FILE="/tmp/agent-$RUN_ID-long-task.id"
tmux kill-session -t "$TMUX_SESSION" 2>/dev/null
rm -f "$ID_FILE"
echo "$LONG_TASK_PROMPT" > /tmp/task-prompt.txt
tmux new-session -d -s "$TMUX_SESSION" \
  "ai serve --role coder \
   --input-file /tmp/task-prompt.txt \
   --name 'long-task' \
   --id-file $ID_FILE"
sleep 2
CHILD_ID=$(cat "$ID_FILE" 2>/dev/null || true)
if [ -z "$CHILD_ID" ]; then sleep 5; CHILD_ID=$(cat "$ID_FILE"); fi
echo "$CHILD_ID" >> ~/.ai/runs/$RUN_ID/subagent
```

**仅在使用 `--system-prompt` 传入 @file 时支持引用 skill 目录下的文件：**

```bash
TMUX_SESSION="agent-$RUN_ID-validator"
ID_FILE="/tmp/agent-$RUN_ID-validator.id"
tmux kill-session -t "$TMUX_SESSION" 2>/dev/null
rm -f "$ID_FILE"
tmux new-session -d -s "$TMUX_SESSION" \
  "ai serve --system-prompt '@$HOME/.ai/skills/debate/references/proposer-system.md' \
   --input 'Argue FOR: ...' \
   --name 'proposer' \
   --id-file $ID_FILE"
sleep 2
CHILD_ID=$(cat "$ID_FILE" 2>/dev/null || true)
if [ -z "$CHILD_ID" ]; then sleep 5; CHILD_ID=$(cat "$ID_FILE"); fi
echo "$CHILD_ID" >> ~/.ai/runs/$RUN_ID/subagent
```

**为什么用 `--id-file` 而不是 `tmux capture-pane`：** `--id-file` 更可靠，不受 tmux pane 内容格式影响。`tmux capture-pane` 依赖第一行输出格式，有时不稳定。

**为什么要 `echo >> subagent`：** 这是子 agent 隔离的关键。写入 `~/.ai/runs/$RUN_ID/subagent` 文件后：
- Cleanup 时你知道该 kill 哪些子 agent
- 你**绝对不会误杀其他 agent**（因为只 kill 文件里记录的 ID）

**⚠️ tmux session 命名规则：** 必须包含 `$RUN_ID` 前缀（如 `agent-$RUN_ID-xxx`），避免与其他 agent 的 tmux session 冲突。

### 阶段 2: 等待子 agent 完成

#### Watch Loop（标准等待方式）

`watch --follow --pretty` 是等待子 agent 的标准方式。它纯观察，不注入 prompt，不打断子 agent。

**默认行为（对齐实现，2026-12 核实）：** `watch --follow` 不加 `--timeout` 时默认 **10m 上限**（源码 `defaultFollowWatchTimeout = 10 * time.Minute`）。到点**优雅退出**（exit 2），stderr 打印两行：

```
--- watch timeout after 10m; agent may still be running ---
--- retry: ai watch --id <id> --follow --pretty --timeout 10m ---
```

**子 agent 没有死，turn 仍在跑**。这两行就是多轮 watch 的设计信号：照 retry 提示重新 watch 即可。`--timeout 0` 才是无上限（不推荐：丧失决策点）。

**标准等待循环 = 有界 watch 轮 + 轮间决策。** 每轮结束时主 agent 获得一次判断机会（子 agent 崩了？在干活只是慢？该 kill 了吗？），判断完再决定下一轮。等待本身事件驱动、零 token 消耗，token 只花在决策点上：

```bash
# ✅ 标准一轮。组合不变式：bash timeout > watch --timeout（留 60~120s margin）
#    watch --timeout 是决策周期（到点优雅退出）；bash timeout 是保险丝，正常永不触发
ai watch --id "$CHILD_ID" --follow --pretty --timeout 10m > /tmp/watch-$CHILD_ID.log 2>&1
#    ↑ 本次 bash 调用传 timeout: 700（秒）
WATCH_EXIT=$?
tail -10 /tmp/watch-$CHILD_ID.log
echo "watch_exit=$WATCH_EXIT"
# 轮间决策：exit code + 输出结尾 + git diff → 继续下一轮 / kill / 收结果
```

**两层 timeout 的分工：**
- `watch --timeout`：决策周期。到点优雅退出（exit 2 + retry 提示）——这是**正常路径**。
- bash tool `timeout` 参数：保险丝。正常永不触发；若触发（`Command timed out after Ns and was terminated`），记住：**被杀的只是 watch 客户端整个进程组，被观察的子 agent 不受影响**（它在独立 tmux/serve 里继续跑），重新 watch 即可。
- ⚠️ 默认组合是坏的：bash 默认 120s < watch 默认 600s → bash 先硬杀，吞掉 watch 的优雅退出消息和 exit code。所以每次 watch 调用必须显式传 bash `timeout`，且大于 `--timeout`。

**⛔ 禁止 sleep 轮询。** `sleep N` + 检查文件/状态的循环（尤其 sleep < 30s）是在用整轮 LLM 调用模拟 wait——实测一次长等待烧掉上千个 turn（2026-12 ai6 session：~1030 次 sleep 轮询）。等待一律走上面的 watch 轮。sleep 只允许出现在单条命令内部的固定延时（如重启后 `sleep 2` 再探测）。

**watch --id 适用于任意 run**，不限于自己 spawn 的子 agent。等待非自己启动的 agent（如编排中兄弟 agent 的产出）时，拿到其 run ID 直接 watch 它的 turn_end 事件即可（`--id` 接 run ID 或前缀，不是 session uuid），不要轮询它的输出文件。

**watch 返回后，判断子 agent 状态：**

| watch 输出特征 | exit code | 含义 | 行动 |
|---|---|---|---|
| 以 `ai: turn complete` 结尾（无 `ai: error:` 行） | 0 | turn 成功完成 | → cleanup |
| 以 `ai: turn ended with error` 结尾 | 3 | turn 以 **error** 结束（网络错误、LLM 报错等） | → 见下方"瞬时错误处理" |
| 以 `--- watch timeout after ...` 结尾 | 2 | 超时，子 agent 可能还在跑 | → git diff 检查产出 |
| 以 `agent process <id> exited` 结尾 | 1 | 进程异常退出 | → 检查产出 + /resume |
| 以 `agent stream closed but process <id> still alive` 结尾 | 1 | 连接断开，进程可能还活着 | → 重新 watch |

> exit code 对照：0 = 成功完成，1 = 流断开/进程退出，2 = watch 超时（子 agent 可能还在跑），3 = turn 以 error 结束。

**`--timeout` 用法：**

| 用法 | 行为 | 适用场景 |
|------|------|---------|
| `--timeout 10m`（默认即是 10m） | 到点优雅退出（exit 2）+ watch timeout/retry 消息 | **标准等待循环的一轮（推荐显式写出）** |
| `--timeout 0` | 无上限，等到 turn 结束才退出 | ⚠️ 不推荐——丧失轮间决策点，且 bash timeout 必须远超任务时长，否则 bash 先硬杀 |

> `ai serve` 是长驻进程，不存在"等到进程退出"的用法。watch 等的是 turn_end 事件。

**关键认知：**
- 每轮 watch 结束 = 一次决策点。判断依据：exit code + 输出结尾 + `git diff`。多轮有界 watch 优于一次无限等待：崩溃（exit 1）两种模式下都会立即返回，但 turn 仍在跑时只有有界轮提供周期性检查点——无限等待中途没有任何判断机会。
- watch 超时 ≠ 子 agent 失败。子 agent 在 tmux 中继续运行：有产出 → 下一轮 watch；无产出且进程已不在 → kill。
- 子 agent 等 LLM 响应时（如 rate limit retry）可能几分钟没输出但不是卡死。结合 `git diff` 判断。
- ⛔ 禁止 pipe：`2>&1 | tail -5` 会 (1) 丢失大量上下文 (2) 让 `$?` 取到 tail 的 exit code (3) bash tool 超时时 partial output 全部丢失。重定向到文件 + `tail` 分开做。

#### send --wait 的正确用途

`send --wait` 会注入新 prompt，**不是标准等待方式**。只在以下场景使用：

1. **路径 B 的原子握手**：spawn 空壳后，用 `send --wait` 发送任务并确认子 agent 已响应
2. **多轮指令**：给正在运行的子 agent 发新指令（如 PGE 中 Evaluator 反馈后让 Generator 修复）

```bash
# 路径 B：发任务 + 确认子 agent 活着
ai send --id "$CHILD_ID" --wait --timeout 5m "Fix the bug in auth.go"

# 多轮：追加反馈
ai send --id "$CHILD_ID" --wait --timeout 10m "Also handle nil input case"
```

**⚠️ 不要用 `send --wait` 收集 `--input-file` 任务的回复。** 那会注入多余 prompt 打断正在执行的任务。用 watch 观察即可。

#### 长输出任务：写文件 + Watch

预期输出很长（review、探索、设计文档）时，在任务 prompt 中要求子 agent 把结果写入文件，避免 `send --wait --summary` 的截断问题：

```bash
# spawn 时在 --input 中指示写文件
ai serve --role coder \
  --input '...Write your complete output to /tmp/result.md...Output DONE when complete.' \
  ...

# watch 观察（多轮有界 watch，bash timeout > --timeout）
ai watch --id "$CHILD_ID" --follow --pretty --timeout 10m   # bash timeout: 700

# 完成后读文件（完整内容，无截断）
cat /tmp/result.md
```

### 阶段 3: 多轮交互（可选）

需要给正在运行的子 agent 发新指令时，用 `send --wait`（参见上方"send --wait 的正确用途"）。

### 阶段 4: Cleanup（⚠️ 必须执行）

**`ai serve` 是长驻进程，不会自动退出。** `agent_end` 只代表当前 prompt 处理完，不代表进程退出。watch 返回后，**必须**显式清理：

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

**为什么会泄漏（真实根因，2026-09-26 实测）：**
1. `ai serve` 是长驻服务，**不会自动退出**——退出只能由调用方显式 kill，没有例外。
2. session 命名偏离 `agent-$RUN_ID-*` 约定（如自定义 `pge5-gen`、`b7t3-eval` 等前缀）会让上面的 cleanup recipe `grep "^agent-$RUN_ID-"` 匹配不到任何东西，整批泄漏。命名规则不是建议，是 cleanup recipe 能工作的前提。
### 生命周期铁律

| 规则 | 违反后果 |
|------|---------|
| **每个 spawn 必须对应一个 kill**（无任何 flag 可替代） | 进程堆积，内存泄漏（每个 ~20MB） |
| **任务确认完成后立即 kill** | 延迟 kill = 忘记 kill。watch 超时不等于完成——先检查再决定 |
| **异常路径也要 kill** | 主 agent 崩溃会留下孤儿进程 |
| **spawn 后必须写入 subagent 文件** | 无法追踪子 agent，可能忘记 cleanup |
| **tmux session 名必须含 `$RUN_ID`** | 与其他 agent 的 session 冲突 |

## ⚠️ Kill Safety（防误杀）

**这是最重要的安全规则。违反会导致其他 agent 被杀。**

### ✅ Safe kill pattern

```bash
# 只 kill subagent 文件中记录的 ID
RUN_ID=<your run_id from runtime_state>
while read -r CHILD_ID; do
  ai kill --id "$CHILD_ID" 2>/dev/null
done < ~/.ai/runs/$RUN_ID/subagent
```

### ⛔ Dangerous patterns (NEVER DO THIS)

```bash
# ❌ 会杀掉所有 agent，包括不属于你的
ai kill --all

# ❌ 会杀掉不属于自己的 agent
ai kill --id <some-id-you-guessed>

# ❌ 会杀掉所有 tmux session，包括其他 agent 的终端
tmux kill-server

# ❌ 会杀掉不属于自己的 tmux session
tmux kill-session -t <session-not-yours>
```

### tmux kill-session 安全模式

只能 kill **session 名匹配 `agent-$RUN_ID-*` 的**：

```bash
# ✅ 安全：按命名前缀过滤
tmux list-sessions -F '#{session_name}' 2>/dev/null | grep "^agent-$RUN_ID-" | while read -r s; do
  tmux kill-session -t "$s" 2>/dev/null
done
```

## Timeout & Watch Loop 策略

**核心原则：多轮有界 watch + 轮间决策。** watch 默认 10m 上限；每轮显式传 `--timeout`，且 bash timeout 大于它（留 margin）。不预估总时长——总时长由轮次决定，每轮结束都有一次判断机会。

### `ai serve --timeout`

设大值（如 `30m`）或不设置。不要用 serve 超时来控制流程——子 agent 被超时杀死会导致工作丢失。

### `ai watch --timeout`

标准一轮、exit code 分类与轮间决策见阶段 2 的 Watch Loop（每轮显式传 `--timeout`，bash timeout > 它 + 60~120s margin）。此处只补两条禁令：

**⚠️ 禁止短轮询（<40s）。** 短轮询会让上下文被大量"无进展"输出填满——每次 watch 的 toolResult 都进 context，是 compaction 次数暴涨和 token 浪费的主因。

**⛔ 禁止 sleep 轮询。** 不要用 `sleep 25`/`sleep 28` + 检查文件的循环模拟等待——那是在用整轮 LLM 调用买 25 秒。等待一律走有界 watch 轮；轮的长度按任务选（5–15m 是常见区间），崩溃检测最坏延迟 = 一个 watch 周期，这是显式 trade-off。

### 卡死判断

有界 watch 每轮结束后都判断；`--timeout 0`（无限等待）模式下只能在 watch 返回后判断：

`git diff` 无变化 **且** `ai ls` 显示进程已消失 → 确认卡死/崩溃，kill 并报告。注意 rate limit retry 期间也会无输出，但不是卡死——watch 中会显示 `llm_retry` 事件。

### 超时恢复（watch 轮超时后）

watch 超时后：
1. ❌ 不要立即 kill
2. ✅ `git diff --stat` 检查子 agent 是否已产出文件
3. ✅ 有产出 → 子 agent 在推进 → 再 watch 一轮
4. ✅ 无产出且无输出 → 可能卡死 → kill
5. ✅ kill 后如果发现有产出 → 在此基础上继续，**不要从零重做**

### agent 崩溃检测

watch 轮结束后，如果输出显示 `agent process <id> exited without completing turn (crash or kill)`，说明 **agent 进程已退出但未正常完成 turn**：
1. 检查是否为自己管理的 agent；结合 `ai ls` 状态确认进程已退出
2. 检查 `git diff` 看有无部分产出
3. 有产出 → 在此基础上继续；无产出 → 报告给用户

如果输出显示 `agent stream closed but process <id> still alive (connection lost, not a crash)`，这是连接断开而非确认崩溃：重新执行 watch 观察，不要据此 kill agent。


## How to List Your Subagents

**只查看自己 spawn 的子 agent**（安全，不会误杀）：

```bash
RUN_ID=<your run_id from runtime_state>
cat ~/.ai/runs/$RUN_ID/subagent
```

**⚠️ 绝对禁止使用 `ai ls` 来决定 kill 目标。** `ai ls` 显示全局所有 agent，包括不属于你的。你只能 kill `~/.ai/runs/$RUN_ID/subagent` 文件中记录的 ID。

## Orphan Cleanup（孤儿清理）

如果主 agent 中断或崩溃，遗留运行中的子 agent：

1. 检查 `~/.ai/runs/$RUN_ID/subagent` 文件中的 ID
2. 逐一 `ai kill --id <id>` 清理
3. 清理对应的 tmux sessions（按 `agent-$RUN_ID-*` 前缀）
4. **报告给用户** 让用户知道清理了哪些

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

**`send --wait` vs `send` + `watch`：** `send --wait` 内部先订阅事件流再发送消息，消除了 send→watch 之间的 race condition。一步到位。

**两个超时消息不同，勿混淆：** `send --wait` 超时（exit 2）打印 `--- timeout after ...: agent's turn is STILL IN FLIGHT, the response above is INCOMPLETE ---`；`watch --follow` 超时打印 `--- watch timeout ...; agent may still be running ---` + retry 提示。

## Edge Cases

### Rate Limit

子 agent 遇到 rate limit 时：
1. 自动重试最多 8 次，指数退避（最长 ~165 秒）
2. 每次重试发出 `llm_retry` 事件 → watch 可见：`ai: LLM retry 3/8 (rate_limit, waiting 12.0s)`
3. 全部重试耗尽后发出 `error` + `agent_end`

**主 agent 应对：** 看到 `llm_retry (rate_limit)` → 等待即可，子 agent 在自动处理。最终失败则报告给用户。

### 瞬时网络错误（connection reset / timeout）

子 agent 的 LLM 请求因网络问题中断时，watch 输出会以 exit 3 结束，包含：
```
ai: error: LLM stream read error: read tcp ...: connection reset by peer
ai: turn ended with error
```

**关键认知：这不是任务失败，是网络抖动。** 子 agent 进程通常还活着，上下文还在。处理流程：

1. 确认进程还活着：`ai ls --all | grep <id>` 或 `ps aux | grep 'ai serve'`
2. 如果活着 → 用 `ai send` 让它从断点继续：
   ```bash
   ai send --id "$CHILD_ID" "网络中断了一次，你的 turn 已结束。请从上次断点继续：先说明当前进度，然后继续推进。"
   ```
3. 再 watch 等待完成（重定向到文件，同上）
4. 如果反复中断（≥3 次）→ 可能是网络环境不稳定，报告给用户

**不要 kill 后重做**——子 agent 的 context 和已做的工作都在，send 续上比重新 spawn 便宜得多。

### 子 agent 完成但进程不退出

这是正常行为。`ai serve` 是后台服务，`agent_end` 不等于进程退出。watch 拿到结果后，**由调用方负责 `ai kill`**。

## Subagent as Context Firewall

每个子 agent 有独立的 context window：
- **隔离任务上下文** — 中间工具输出不污染主 agent 的 context
- **防止 context anxiety** — 每个子 agent 从满 context window 开始
- **专注 prompt** — 只给子 agent 完成任务所需的信息

## Error Handling

**先诊断，再决定动作**——区分"方法错了"（approach wrong）与"环境问题"（env：限流、外部服务、缺凭证）：

- 方法错了 → 带上"上次做了什么、为何失败"的上下文，用修正后的指令重新委派
- 任务太大导致失败 → 拆窄重试
- 明确越界（缺凭证、外部服务挂了）→ 立即上报用户
- 重试不再收敛 → 停下来报告，不要无限重试

通用操作顺序：

1. 用 `ai watch --id "$CHILD_ID" --follow --pretty` 观察子 agent 状态
2. **无论成功或失败，都必须 cleanup** — 失败的 agent 也不会自动退出
3. 报告给用户时说明是哪种失败（方法 / 环境 / 越界），让用户决定下一步

### 发送指令必须确认送达

`ai send` 后**不要只看发送端输出**，必须从对方确认已收到（`--wait` 的回复、对方 stream 中的确认、或 `watch` 对方 session 的输出）。发送端"看起来成功"≠ 对方已收到——错误可能被输出截断掩盖（见 Common Pitfalls）。

## Common Pitfalls

| ❌ Wrong | ✅ Right |
|----------|----------|
| `ai serve ... &` (用 bash `&` 后台) | ⛔ **禁止用 `&`**，bash tool 的 pipe 会卡死；必须用 tmux |
| `ai serve ... \| head -1` (pipe breaks serve) | `--id-file` captures ID without pipe |
| watch 后不 kill | watch 返回后 kill subagent 文件中的所有 ID |
| spawn 空壳不带 `--input` | 推荐带 `--input`；如不带，务必安排后续 `ai send`，避免遗忘空跑 |
| 用 `ai ls` status 判断完成 | `ai serve` status 永远 `running`，用 `watch --follow` 或 `send --wait` 判断 |
| `ai send` + `ai watch` 两步操作 | `ai send --wait` 一步完成发送+等待回复 |
| `ai send --wait` 不带消息参数 | ⛔ **必须带消息**，否则报错 `no message provided`。写 `"请给出结果"` 即可 |
| `ai send --id X --message '...'` | ⛔ **不存在 `--message` flag**；消息是位置参数：`ai send --id X "msg"`（报错会显示 `flag provided but not defined: -message`） |
| 用 `\| tail -1` / `\| head -1` 截断 send/kill/push 等**状态变更命令**的输出 | ⛔ **绝对禁止**。截断会掩盖 stderr 错误（如 flag 拼错），只剩一行无害的 usage 尾行，造成"假成功"。必须看完整错误或退出码：`cmd 2>&1; echo "EXIT=$?"` |
| kill 子 agent 后自己做它的活 | 用 `ai watch --follow` 观察进度，让子 agent 自己完成 |
| `tmux kill-server` 清理环境 | ⛔ **绝对禁止**，会杀掉所有 tmux session |
| `ai ls` 看到就 kill | ⛔ **绝对禁止**，只 kill subagent 文件中记录的 ID |
| tmux session 名不含 `$RUN_ID` | 必须用 `agent-$RUN_ID-xxx` 格式，避免冲突 |
| 忘记写入 subagent 文件 | spawn 后必须 `echo "$CHILD_ID" >> ~/.ai/runs/$RUN_ID/subagent` |
| 用 `ai kill` 杀不属于自己的 agent | ⛔ 只 kill 自己 subagent 文件里的 ID |
| 长输出任务用 `send --wait --summary` 收集 | ⛔ `--summary` 截断长输出；长任务用写文件 + watch |
| 用 `ai send` 查询正在干活的子 agent 进度 | ⛔ `send` 会注入新 prompt **打断**子 agent；用 `watch --follow --pretty` 观察 |
| `ai watch` 不加 `--pretty` | ⛔ 非 TUI 环境（tmux/脚本）不加 `--pretty` 会无输出 |
| watch 超时后立即 kill | ⛔ 超时 ≠ 失败；先 `git diff` 检查产出，有变化就再 watch 一轮 |
| `ai watch` 不传 bash `timeout` 或 bash timeout < `--timeout` | ⛔ bash 会先硬杀 watch，吞掉优雅退出消息和 exit code；bash timeout 必须 > `--timeout` + 60~120s margin（如 `--timeout 10m` 配 bash timeout: 700） |
| `--input` 内联多行长文本 | ⚠️ tmux quoting 会导致 serve 立即退出。长文本（>100 chars）必须用 `--input-file /tmp/task.md` |
| kill 前不确认子 agent 是否在推进 | 连续两轮 watch 无输出且 `git diff` 无变化才考虑 kill |
| kill 后发现有产出却从零重做 | ⛔ 先 `git diff` 检查子 agent 产出，在此基础上继续 |
| 编排多任务时 watch 死等每一个 | ⛔ 用 NOTIFY 回调模式：任务书写明完成时 `ai send --id <父RUN_ID>`，父 agent 事件驱动 |
| 死掉的 agent 用新任务书从头交代 | 用 `/resume <旧 session uuid>` 原位复活（同工作目录 serve 空壳 + send '/resume'；session uuid 取自 run.json 的 `session` 字段，见 Crash Recovery），上下文零损失 |
| 相信 `ai ls` 的 running 状态 | 进程死后 status 可能仍显示 running；用 ps + tmux pane_dead + send 探针三件套确认 |

## Event-Driven Orchestration（NOTIFY 回调模式）

**适用：** 编排多个长任务子 agent 时，父 agent 不应阻塞在 watch 上。让子 agent 完成时**主动唤醒**父 agent：

1. 任务 prompt 中写入 NOTIFY 规则：`完成/失败/GATE 时执行 ai send --id <父RUN_ID> 'NOTIFY <任务名> <状态> <结果文件路径>'`
2. 父 agent 工具调用协议停下也无妨——`ai send` 会作为新消息唤醒它
3. 父 agent 醒来只做：读结果文件首行 STATUS → 记账 → 派下一棒

```bash
# 任务书模板（写入 /tmp/task.md 后 --input-file 传入）
# 完成时必须：ai send --id <父RUN_ID> 'NOTIFY issue-123 MERGED /tmp/result.md'
```

**配套约定：**
- 结果文件首行必须是机器可读的 `STATUS: <STATE>`（SUCCESS/GATE-BLOCKED/MERGED:<sha>/REVIEW_STALLED...）
- 并发上限见上文 Concurrency Limit（限流事故后应进一步收紧）；子 agent 自派的孙 agent 也必须追加登记到 `~/.ai/runs/$RUN_ID/subagent`（kill 安全依赖此文件，任务书中显式要求）
- 重负载任务书写明资源纪律：单次单个构建/测试命令、只跑 scoped 测试、外部集群用完即拆（并行 worktree 各自构建极易挤爆内存/触发 OOM 连环杀死 serve 进程）

## Crash Recovery（/resume 原位复活）

子 agent 进程死了（OOM/限流/宿主重启）但 session 数据还在时，**不必重新交代任务书**：

```bash
# 1. 在与原 agent 相同的工作目录起一个新 serve 空壳
tmux new-session -d -s "agent-$RUN_ID-issue-XXr" \
  "cd <原agent工作目录> && ai serve --name issue-XXr --id-file /tmp/agent-$RUN_ID-issue-XXr.id"
sleep 3
NEW_ID=$(cat /tmp/agent-$RUN_ID-issue-XXr.id 2>/dev/null || true)
if [ -z "$NEW_ID" ]; then sleep 5; NEW_ID=$(cat /tmp/agent-$RUN_ID-issue-XXr.id); fi
echo "$NEW_ID" >> ~/.ai/runs/$RUN_ID/subagent   # 新 id 也要登记

# 2. run id ≠ session id：run.json 的 session 字段才是真正的 session uuid
#    （serve 创建/切换 session 时写入；无该字段 = 早于该字段的旧 run）
SESS_ID=$(jq -r '.session' ~/.ai/runs/<旧RUN_ID>/run.json)   # 也可直接 cat/read 该文件
ai send --id "$NEW_ID" "/resume $SESS_ID"

# 3. 可选：补发一条纪律/上下文更新消息
ai send --id "$NEW_ID" '恢复继续，注意 ...'
```

要求：新 serve 的工作目录必须与原 agent 一致。恢复后子 agent 带全部历史上下文继续，零重复 briefing。

## Health Check（真实探活三件套）

**`ai ls` 的 status 会撒谎**：进程被 OOM 杀死后仍可能显示 `running`。怀疑群体死亡时按序检查：

```bash
# 1. ps 里找 serve 进程（按 --name 或 --input-file 特征过滤）
ps aux | grep 'ai serve' | grep -v grep

# 2. tmux pane 死活（进程退出后 session 会消失，pane_dead 也可查）
tmux list-panes -a -F '#{session_name} dead=#{pane_dead}'

# 3. send 探针：报 "run X is not running" 即死（这条例外允许 send——探活优先于打断风险；
#    但不得截断输出，否则会掩盖真实错误，退出码也被 pipe 吞掉）
ai send --id "$CHILD_ID" 'STATUS CHECK: 一行回报当前阶段' 2>&1; echo "EXIT=$?"
```

**死亡现场的抢救顺序：** 先清点 worktree/结果文件（工作通常都在，零损失）→ 按 /resume 原位复活或用「现场文件+新任务书」接盘 → 复活消息中附带资源纪律。

## Relationship to Other Skills

本技能是子 agent 操作的**单一事实来源**。其他技能引用本技能即可，无需重复定义 spawn/watch/kill 流程。

| Skill | Uses subagent for |
|-------|-------------------|
| `pge` | Generator and Validator agents |
| `explore` | Parallel codebase exploration |
| `debate` | Proposer and opposer agents |
| `review` | Reviewer agent |
| `worker-judge` | Worker and judge agents |
