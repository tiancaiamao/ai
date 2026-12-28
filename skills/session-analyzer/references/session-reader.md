# Session Format Reference

## Journal 文件：messages.jsonl

Append-only journal，每行一个 JSON entry。主要 entry type 如下；另有 `compaction` 和 `branch_summary`。

### 1. `session` — 头部标记

仅出现一次，在文件开头。

```json
{
  "type": "session",
  "version": 1,
  "id": "0f04fb49-a956-4bee-8cd6-595896fcd225",
  "timestamp": "2026-04-03T03:23:18.053792Z",
  "cwd": "/Users/genius/project/ai"
}
```

### 2. `session_info` — 会话信息

仅出现一次，在 session 之后。

```json
{
  "type": "session_info",
  "id": "7b478a27",
  "parentId": null,
  "timestamp": "2026-04-03T03:23:18.053797Z",
  "name": "default",
  "title": "Default Session"
}
```

### 3. `message` — 标准消息

**最重要的 entry type**，占绝大多数行数。

```json
{
  "type": "message",
  "message": {
    "role": "user | assistant | toolResult",
    "content": [
      {
        "type": "text",
        "text": "消息文本"
      },
      {
        "type": "thinking",
        "thinking": "内部思考内容"
      },
      {
        "type": "toolCall",
        "id": "call_d8c59e3849fb45649a4ea4b1",
        "name": "read",
        "arguments": {"path": "/some/file.go"}
      },
      {
        "type": "image",
        "data": "...",
        "media_type": "image/png"
      }
    ],
    "timestamp": 1775186637,
    "agent_visible": true,
    "user_visible": true
  }
}
```

**关键点**：
- 消息内容在 `entry.message.content`，**不是** `entry.content`
- `content` 是类型化对象数组，一个消息可以有多个 content block
- `role` 取值：`user`（用户输入）、`assistant`（LLM 回复）、`toolResult`（工具返回）
- `thinking` block 仅在 assistant 消息中出现
- `toolCall` block 仅在 assistant 消息中出现，id 用于关联 toolResult
- `toolResult` 消息的 content 通常是 `[{"type": "text", "text": "..."}]`
- `agent_visible` / `user_visible` 控制可见性

### 压缩与可选数据

`compaction` 是 WAL entry，其 `snapshotRef` 指向对应快照；归档文件通常是 `compactions/archived_NNNNN.jsonl`，快照名不保证同序号。`branch_summary` 在 TA 中只读兼容。截断不能靠查找 WAL 的 `truncate` entry 判断。trace 事件随运行时、版本及过滤配置变化，未出现不代表没有发生。

`meta.json`、`agent_state.json`、旧 checkpoint 和 trace 都是可选证据。缺失时标记未知，不推断为零；参见 SKILL.md 的目标识别与 Go/TA trace 分支。history 适合窗口定位和分页，但工具调用名及参数仍须按需读取原始 `message.content` blocks。

## 常用读取命令

### 会话统计

```bash
# Entry type 分布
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
```

### 提取对话内容

```bash
# 用户和 assistant 的文本消息
python3 -c "
import json
with open('<path>/messages.jsonl') as f:
    for line in f:
        entry = json.loads(line)
        if entry.get('type') != 'message': continue
        msg = entry['message']
        role = msg['role']
        for block in msg.get('content', []):
            if block.get('type') == 'text':
                print(f'[{role}] {block[\"text\"][:200]}')
                print()
"
```

### 提取工具调用

```bash
python3 -c "
import json
with open('<path>/messages.jsonl') as f:
    for line in f:
        entry = json.loads(line)
        if entry.get('type') != 'message': continue
        msg = entry['message']
        for block in msg.get('content', []):
            if block.get('type') == 'toolCall':
                print(f'{block[\"name\"]}: {json.dumps(block.get(\"arguments\",{}), ensure_ascii=False)[:120]}')
"
```

### 提取工具结果大小分布

```bash
python3 -c "
import json
from collections import Counter
sizes = []
with open('<path>/messages.jsonl') as f:
    for line in f:
        entry = json.loads(line)
        if entry.get('type') != 'message': continue
        msg = entry['message']
        if msg.get('role') != 'toolResult': continue
        for block in msg.get('content', []):
            if block.get('type') == 'text':
                sizes.append(len(block.get('text', '')))

buckets = Counter()
for s in sizes:
    if s == 0: buckets['0'] += 1
    elif s < 1000: buckets['<1K'] += 1
    elif s < 5000: buckets['1-5K'] += 1
    elif s < 9990: buckets['5-10K'] += 1
    else: buckets['~10K (truncated?)'] += 1

for b, c in sorted(buckets.items()):
    print(f'{b}: {c}')
"
```

## 报告框架（分析时使用）

在分析 session 时，按照以下框架总结：

1. **目标** — 用户意图及会话中后续明确的需求变化
2. **过程** — 关键步骤、工具使用、决策
3. **结果** — 是否成功？最终状态？
4. **问题** — 错误、重试、变通、浪费
5. **成本** — 总花费和 token 使用
6. **上下文管理** — 触发次数、截断/压缩效果、记忆质量