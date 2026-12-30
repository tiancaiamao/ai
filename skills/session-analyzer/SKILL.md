---
name: session-analyzer
description: 像 senior engineer review 代码一样，分析 AI agent 的运行会话，发现设计问题并提供改进建议。当任务涉及周期性分析最近的 AI 对话、排查 agent 行为、发现 prompt 设计问题或复盘会话时使用。
---

# Session Analyzer - AI Code Review

像 senior engineer review 代码一样，分析 AI agent 的运行会话，发现设计问题并提供改进建议。

## 何时使用

- 周期性分析最近的 AI 对话（通过 /cron 触发）
- 发现 prompt 设计问题
- 识别工具选择错误
- 发现流程设计缺陷
- 找出反模式和可优化点
- 分析上下文管理效率（触发频率、截断/压缩质量、记忆保留）

**目标**：持续优化 ai 项目的代码质量

## 边界（不可妥协）

- **只读**：绝不修改、移动、删除任何 session 文件和 trace 文件
- **本地**：分析产物留在本机，不上传任何 session 内容或摘录
- **证据摘录最小化**：每条问题引用对话原文不超过必要的几行，报告不得整段复制用户对话

## 核心思路：Code Review 范式

**不是**技术指标统计（重试率、token 消耗）
**而是**设计洞察（为什么这里选错了工具？为什么这个 prompt 效果不好？上下文管理是否高效？）

### 分析视角

1. **Prompt 设计**：系统提示词、工具描述是否清晰
2. **工具选择**：agent 是否选对了工具，为什么选错
3. **流程设计**：任务分解是否合理，执行顺序是否最优
4. **错误处理**：失败时的重试、fallback 策略
5. **反模式**：重复失败、无效循环、过度调用
6. **Subagent 协作**：delegation 是否合理，任务描述是否清晰
7. **上下文管理**：触发时机、截断/压缩质量、记忆保留效果

## 数据源和格式识别

同一个技能适用于 Go 和 TinyActor (TA)，**不要按当前 agent 或 PATH 中 `ai` 的版本判断目标 session 的版本**：当前 agent 可以分析另一版本的历史会话。`<agent:runtime_state>` 的 run ID 只是当前 run 的标识，不是运行时版本标记。WAL 共享格式也不能证明生产者是哪一版。

1. 先确定用户指定的目标 run ID 或 session 目录；用户要求分析当前会话时，使用当前 runtime state 的 run ID；要求分析近期会话时，按其指定范围选择。运行 ID 和 session ID 不相同。run 对应 `~/.ai/runs/<run-id>/run.json`；从其中的 `session` 和 `cwd` 定位 session，必要时使用 session-history 技能的 `ai history ... --id <run-id>`。没有足够信息则询问用户，不猜目录。
2. 两版均先按 `messages.jsonl` 的共享 WAL 格式读取：`session`、`session_info`、`message`、`compaction`、`branch_summary`。`compaction.snapshotRef` 指向对应快照；不要假定快照和 `archived_NNNNN.jsonl` 按编号配对。TA 只读兼容 `branch_summary`。
3. trace **按目标文件格式**选择，不需要先确定生产者：Go Perfetto JSON 直接按 JSON 读；TA run 目录下 `trace-*.bin` 用 TA 的 `trace_decode --perfetto` 解码。分别处理所有相关文件；文件格式或归属不清时标记 unknown。不得根据 WAL 格式、当前二进制或 trace 缺失推断运行时。
4. 报告目标 run/session、使用的文件、格式判定证据、缺失和不确定性。trace、状态文件、历史或 diff 不可用时，相关维度标记 `insufficient_evidence`，不是 0 或失败。

### 定位步骤（先小范围、只读）

- **指定 run ID**：读取 `~/.ai/runs/<run-id>/run.json`，例如其中 `"session": "<session-id>"`、`"cwd": "<工作目录>"`。用 `ai history windows --id <run-id>` 和 `ai history list --id <run-id> --oldest-first` 验证目标；需要具体条目时用 `ai history read --id <run-id> --entry <entry-id>`。按 session-history 技能的定位方法解析 session 目录，确认其中 `messages.jsonl` 的 session header；不要假设 `cwd` 直接就是 session 根。字段缺失、ID 歧义或定位失败时请求目标路径。
- **指定 session 目录**：确认 `<session-dir>/messages.jsonl` 存在，使用 `ai history windows --session <session-dir>` / `ai history list --session <session-dir> --oldest-first`。history 用于定位、分页；工具参数仍以原始 message blocks 为准。
- **近期会话**：根据用户给定的项目/工作目录，参照 session-history 的 Cross-Session Archaeology 确定该项目的 session 根，再按 session 目录或 `messages.jsonl` 的修改时间筛选候选；修改时间不等于创建时间，resume 也会更新时间。逐个核对 header、时间和任务，范围不清时先询问，不跨项目盲扫。

**只读且本地**：不修改源 session/trace；临时解码输出仅留在本机，不上传。trace 可能含敏感内容；默认不展开 blob。`agent_state.json`、checkpoint 等仅在实际存在且适用时参考，不是必要输入。

## 工作流程

**评价标准**：`full` 模式按四份 rubric 分别打分；单模式只评有直接证据的相关维度。按维度判定 raw 分 < 0.5 为失败，只有对应失败维度可支持改进建议；不计算含糊的会话总分。未评估或 `insufficient_evidence`（如无代码 diff）不算失败，排除出该维度统计。详见 `references/scoring-rubrics.md`。

### 步骤 0：快速会话概览

用 python3 内联命令快速了解会话结构和统计：

```bash
# 会话入口统计（entry type 分布）
python3 -c "
import json
from collections import Counter
types = Counter()
with open('<path>/messages.jsonl') as f:
    for line in f:
        entry = json.loads(line)
        types[entry.get('type','?')] += 1
for t, c in types.most_common():
    print(f'{t}: {c}')
"

# 可选元数据与状态；缺失不意味着计数为零
if [ -f "<path>/meta.json" ]; then python3 -m json.tool "<path>/meta.json"; else echo "metadata unavailable"; fi
if [ -f "<path>/agent_state.json" ]; then python3 -m json.tool "<path>/agent_state.json"; else echo "agent state unavailable"; fi
```

### 步骤 1：选择分析模式

根据分析目标选择模式：

| 模式 | 目标 | 适用场景 |
|------|------|----------|
| `full` | 全面分析 | 周期性深度 review |
| `tools` | 仅工具选择 | 快速发现工具使用问题 |
| `flow` | 仅流程设计 | 优化执行效率 |
| `prompt` | 仅 prompt 设计 | 调试理解问题 |
| `subagents` | 仅 subagent | 优化 delegation 策略 |
| `context-mgmt` | 上下文管理行为 | **新增**：分析 context 管理效率 |

### 步骤 2：选择多个 session（批处理）

先用用户指定的 run ID、session 路径或工作目录定位目标。需要批处理时，按该工作目录实际 session 根目录选择，而不是硬编码某个用户的路径。单个目标分析也允许；跨 session 结论必须有相应样本证据。

**批处理策略**：
- 周期性批处理可选择 5-10 个 session；用户指定单个时只分析指定目标
- 分析完所有 session 后，生成汇总报告
- 优先分析有 compaction 的 session（上下文管理问题更明显）

### 步骤 3：按模式逐个分析 session

#### 模式 A: 工具选择分析 (`tools`)

```bash
# 提取所有工具调用
python3 -c "
import json
with open('<path>/messages.jsonl') as f:
    for line in f:
        entry = json.loads(line)
        if entry.get('type') != 'message': continue
        msg = entry['message']
        if msg['role'] != 'assistant': continue
        for block in msg.get('content', []):
            if block.get('type') == 'toolCall':
                print(f'Timestamp: {msg.get(\"timestamp\",\"?\")} Tool: {block[\"name\"]} Args: {json.dumps(block.get(\"arguments\",{}), ensure_ascii=False)[:100]}')
"
```

**关注点**：
- Agent 选择了什么工具？
- 是否选错了？（如应该用 read 却用了 bash cat）
- 为什么选错？工具描述不够清楚？
- 是否有更好的工具组合？

#### 模式 B: 流程设计分析 (`flow`)

```bash
# 只看尾部窗口；完整分析还需回看任务开头及相关历史窗口
tail -200 "<path>/messages.jsonl"
```

**关注点**：
- 任务分解是否合理？
- 是否有冗余步骤？
- 执行顺序是否最优？
- 是否可以并行执行？

#### 模式 C: Prompt 设计分析 (`prompt`)

**关注点**：
- Agent 是否正确理解了用户意图？
- 如果误解：系统提示词/工具描述是否不够清晰？
- 如果理解正确但执行错误：工具描述是否有歧义？

#### 模式 D: Subagent 分析 (`subagents`)

从父 run 的 `~/.ai/runs/<parent-run-id>/subagent` 读取已登记的 child run ID，再读各 child 的 `run.json` 映射 session 和 cwd，使用 session-history 定位。登记是协作约定而非完整性保证；缺失、未登记或映射失败均标记关系未知。不要用名称、partial ID 或 `ai ls` 猜测关系（`ai ls` 可能更新 registry）。

**关注点**：
- **任务描述清晰度**：父代理给子代理的指令是否明确？
- **子代理理解**：子代理是否理解了任务？
- **执行偏差**：子代理是否过度拆解/过度执行？
- **结果完整性**：子代理返回的结果是否完整？
- **协作效率**：父子代理间的交互是否合理？

#### 模式 E: 上下文管理分析 (`context-mgmt`) — **新增**

**这是新架构的核心分析维度**。关注 agent 如何管理自身上下文。

##### E1: 压缩与上下文保留

读取 WAL 中 `type=compaction` 的 entry，依据 `snapshotRef` 读取快照；必要时比较 `compactions/archived_*.jsonl` 与压缩前后行为。不要把快照名当作顺序编号。缺失引用、快照或归档时说明证据不完整。截断不是 WAL 中的 `truncate` entry；不可仅凭未找到该类型就断言没有截断。

```bash
python3 -c '
import json
with open("<path>/messages.jsonl", encoding="utf-8") as f:
    for line_no, line in enumerate(f, 1):
        e = json.loads(line)
        if e.get("type") == "compaction":
            print("line", line_no, "id", e.get("id"), "snapshotRef", e.get("snapshotRef", "unavailable"))
'
```

关注压缩触发原因是否有证据、摘要是否保留关键决策、压缩后行为是否退化。状态、token 和截断信息只有实际可用时才能评估；旧 checkpoint 和上下文管理工具名称不是两版的通用契约。

#### 模式 F: Trace 分析（可选）

- Go 的 `~/.ai/traces/` 中 `pid<pid>-sess<session-id>.<N>.perfetto.json` 及同一 basename 的 `-part-<n>.perfetto.json` 是候选；以 session ID 匹配并核对 PID、时间等证据。resume 可能涉及多个 PID；只有 session ID 并不足以确定某次 run，归属不明则标记未知。对候选文件确认内容是带 `traceEvents` 的 JSON，再读取相关事件；命名不是内容格式的充分证明。
- TA 的 `~/.ai/runs/<run-id>/trace-*.bin` 是该 run 的候选。`<repo-root>` 指包含 `tinyactor.lock` 的 ai 仓库根，不是会话工作目录；先确认已构建的 `<repo-root>/vendor/tinyactor/tools/trace_decode` 存在。优先使用与生成 trace 的 TA checkout / pinned TinyActor 对应的 decoder；若无法确认版本兼容，注明不确定，解码失败或格式不符时停止并报告不可用。对每个分片执行 `"<repo-root>/vendor/tinyactor/tools/trace_decode" --perfetto "<trace-file>" > "<local-temp.json>"`，不改源文件。`<repo-root>/tools/perfetto_view.py --run <run-dir> <local-temp.json> <local-view.json>` 会展开可能包含完整请求的 blob，仅在确有必要时本地使用。
- 事件名依实际版本和 trace 内容判断，不将 Go 的 `tool_output_truncated` 等事件名套用于 TA；TA 可观察到的事件包括 `compaction` 和 `compact_llm_decide_check`。trace 可能经过过滤、环形覆盖或缺少 blob；没有事件不等于行为未发生。

---

## 改进建议提案门槛

移植自 Warp skill-doctor 的 skill-improvements 规范。**默认不提案；投机性修改比不修改更糟。**

每条改进建议必须同时满足：

1. 问题由某个具体设计面的缺失/错误/欠明确导致（prompt、工具描述、skill、代码）
2. 能点名归属面，以及它该有的一条可复用规则/设计
3. 如果该规则/设计存在且被遵守，被评分的失败不会发生
4. 同一缺口跨多个 session 出现，或严重到单次即可证明契约缺失

**不提案清单**（命中任何一条就降级为观察，不进"优先修复"）：

- 已有指令/代码已要求了正确行为，是模型没听 → 模型方差，不是设计缺陷
- 唯一能做的修改是重述、加 hedge、从这批 run 里加例子 → 不许
- 真正的修法无法归因到任何具体面 → 列入"下次关注点"而不是修复清单

**没有建议过门槛时，逐条说明为什么不开——这也是一种成功。**

跨 session 建议：先按根因聚类（跨模式、跨 session），按 频率 × 严重度 排序；**优先替换已有指导，不追加段落**（防止 skill/prompt 膨胀）。

## 报告格式（Code Review Style）

```markdown
# Session Analysis - Code Review Style

**Session**: <session-id>
**时间**: <timestamp>
**工作目录**: <cwd>
**分析模式**: <tools/flow/prompt/subagents/context-mgmt>

## 摘要
- 用户意图：<一句话描述>
- agent 执行：<一句话描述结果>
- 发现问题：<数量> 个

---

## 🔴 Critical Issues

### Issue 1: <具体问题>

**位置**：messages.jsonl:23（JSONL 第 23 行；不一定是第 23 轮对话）

**问题描述**：
agent 选择了 bash cat 而不是 read 工具读取文件

**具体证据**：
\```
User: "读取 pkg/agent/loop.go 文件"
Agent: 调用 bash 工具，执行 `cat pkg/agent/loop.go`
\```

**为什么这是个问题**：
- read 工具有路径补全、错误处理更好
- bash cat 可能受 shell 转义影响
- 违反了"优先使用专用工具"原则

**根因分析**：
- tools.md 中 read 工具描述不够清晰
- 没有明确说明"读取文件用 read，执行命令用 bash"

**改进建议**：
\```go
// 在 tools.md 中添加：
- read: 读取文件内容（支持路径补全、自动错误处理）
- bash: 执行 shell 命令（仅当需要 shell 特性时使用）
\```

---

## 🟡 Medium Issues

### Issue N: <具体问题>

（同上格式，包含位置、证据、根因、建议）

---

## 🟢 Suggestions

### Suggestion N: <优化建议>

（同上格式，包含观察、优化方案、收益）

---

## 总结

### 优先修复
1. [Critical] ...

### 可选优化
1. [Suggestion] ...

### 下次关注点
- 检查修复后的效果
- 关注是否有新的反模式
- 监控上下文管理效率
```

## 分析重点

### ✅ 应该关注的

1. **设计问题**：prompt 不清晰、工具描述有歧义
2. **选择错误**：选错工具、执行顺序不合理
3. **反模式**：重复失败、无效循环、过度调用
4. **Subagent 协作**：任务描述不清、过度执行、结果不完整
5. **上下文管理效率**：触发是否合理、截断/压缩质量、记忆保留效果
6. **改进机会**：可以优化的流程、可以复用的模式

### ❌ 不应该关注的

1. **技术指标**：重试率、token 消耗（用脚本统计即可）
2. **性能数据**：P50/P95/P99 响应时间（监控工具负责）
3. **数量统计**：文件数、调用次数（不提供洞察）

## 注意事项

- **慢工出细活**：这是离线分析，要像 code review 一样深入思考
- **⚠️ 批处理策略**：周期性分析可选择 5-10 个 session，然后生成汇总报告
  - 单 session 可以分析；不据此声称跨 session 共性
  - 不要一次分析太多（避免超时和 rate limit）
  - 逐个分析；仅远程模型遇到限流时按实际情况等待，本地读取无需等待
- **必须包含证据**：每个问题都要引用具体对话内容
- **可操作建议**：改进建议要具体到代码/配置修改
- **Code Review 范式**：像 senior engineer review PR 一样思考
- **目标明确**：持续优化 ai 项目的代码质量
- **汇总报告**：分析完一批 session 后，必须生成汇总报告（跨 session 共性问题）
- **上下文管理是新维度**：重点关注新架构下的 context management 行为，这是最大变化

## 参考文档

- **Scoring Rubrics**: `references/scoring-rubrics.md` — 四维度评分标准（效率/合规/产出质量/输出克制）
- **Session Reader**: `references/session-reader.md` — 会话格式和读取方法
- **Analyst**: `references/analyst.md` — 分析角色定义
