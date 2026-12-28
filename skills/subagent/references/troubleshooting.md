---
name: subagent-troubleshooting
description: subagent 故障排查与高级编排——网络错误恢复、崩溃 /resume 复活、NOTIFY 回调、探活三件套、Common Pitfalls 对照表。遇到 exit 1/3、子 agent 无响应或编排多任务时加载。
---

# Subagent Troubleshooting & Advanced Patterns

主文件（`SKILL.md`）覆盖标准路径：spawn → watch → cleanup。本文件处理**非标准路径**：错误恢复、崩溃复活、事件驱动编排、探活，以及完整踩坑对照表。

## Error Recovery

### Rate Limit

子 agent 遇到 rate limit 时：
1. 自动重试最多 8 次，指数退避（最长 ~165 秒）
2. 每次重试发出 `llm_retry` 事件 → watch 可见：`ai: LLM retry 3/8 (rate_limit, waiting 12.0s)`
3. 全部重试耗尽后发出 `error` + `agent_end`

**主 agent 应对：** 看到 `llm_retry (rate_limit)` → 等待即可，子 agent 在自动处理。最终失败则报告给用户。

### 瞬时网络错误（watch exit 3）

子 agent 的 LLM 请求因网络问题中断时，watch 输出会以 exit 3 结束，包含：
```
ai: error: LLM stream read error: read tcp ...: connection reset by peer
ai: turn ended with error
```

**关键认知：** 确认这是子 agent 的 turn 错误，而不是本地 watch 客户端断线；客户端断线或超时不能证明远端 turn 失败。若 `bash` 交接了运行中的 task ID，先等待原客户端或等完成通知，不要重新 watch 或重发 prompt。确认 turn 因网络中断结束后，子 agent 进程通常还活着，上下文还在。处理流程：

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

`ai send` 后**不要只看发送端输出**，必须从对方确认已收到（`--wait` 的回复、对方 stream 中的确认、或 `watch` 对方 session 的输出）。发送端"看起来成功"≠ 对方已收到——错误可能被输出截断掩盖（见下方 Common Pitfalls）。

## Common Pitfalls

| ❌ Wrong | ✅ Right |
|----------|----------|
| `ai serve ... &` (用 bash `&` 后台) | ⛔ **禁止用 `&`**，bash tool 的 pipe 会卡死；必须用 tmux |
| `ai serve ... \| head -1` (pipe breaks serve) | `--id-file` captures ID without pipe |
| watch 后不 kill | 确认任务结束或决定停止后，cleanup subagent 文件中的自有 ID；watch 超时或交接不等于任务结束 |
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
| `bash` 返回运行中的 task ID | 客户端还在运行；用 `task_wait` 或等完成通知，不要重启 watch 或重发 prompt |
| bash 硬执行上限短于 `ai watch --timeout` | 客户端可能先被杀，拿不到正常退出码。给客户端留足退出时间；这不是远端任务失败的证据 |
| `--input` 内联多行长文本 | ⚠️ tmux quoting 会导致 serve 立即退出。长文本（>100 chars）必须用 `--input-file /tmp/task.md` |
| kill 前不确认子 agent 是否在推进 | 连续两轮 watch 无输出且 `git diff` 无变化才考虑 kill |
| kill 后发现有产出却从零重做 | ⛔ 先 `git diff` 检查子 agent 产出，在此基础上继续 |
| 编排多任务时 watch 死等每一个 | ⛔ 用 NOTIFY 回调模式：任务书写明完成时 `ai send --id <父RUN_ID>`，父 agent 事件驱动 |
| 死掉的 agent 用新任务书从头交代 | 用 `/resume <旧 session uuid>` 原位复活（同工作目录 serve 空壳 + send '/resume'；session uuid 取自 run.json 的 `session` 字段，见下方 Crash Recovery），上下文零损失 |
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
- 并发上限见主文件 Concurrency Limit（限流事故后应进一步收紧）；子 agent 自派的孙 agent 也必须追加登记到 `~/.ai/runs/$RUN_ID/subagent`（kill 安全依赖此文件，任务书中显式要求）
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
