# 模块级设计索引

Behavior rules and test vectors for internal modules. Use the [design contracts](../design/README.md) for public behavior. Dated implementation notes below the rules record the state at that milestone.

## 阅读约定

每篇模块文档固定包含：

1. **职责 / 非职责**：这个模块做什么、明确不做什么。
2. **可观测边界**：黑盒视角下能看到的输入、返回值、发出的事件、文件/进程副作用、显式不依赖的东西。测试只能通过这些观测点判定，不许读模块内部状态。
3. **契约**：ADT / 函数签名 / 不变量。
4. **状态归属与并发**：状态属于哪个 actor，谁可以写，消息如何串行。
5. **行为规则**：编号的规则，每条都能映射到一个验证向量。
6. **错误与边界**。
7. **验证**：向量 ID、输入、期望、归一化、断言、运行命令。
8. **与原版的锚点**：行为来自原项目哪个文件 / 哪次实测。
9. **模块 done 判据**。

## 模块清单与依赖

| 文档 | 模块 | 依赖 | 向外提供 |
|---|---|---|---|
| [01-config.md](01-config.md) | config / skills / roles | 仅 TA `file/fs/path/json` | 配置对象、model 解析、skill 列表、role prompt |
| [02-llm.md](02-llm.md) | llm（含 SSE、provider 适配、retry 分类） | config 的 model 描述 | `LLMEvent` 流 |
| [03-tools.md](03-tools.md) | tools（registry / guard / exec / builtin） | config 的并发与截断配置 | `ToolResult` 流 |
| [04-session.md](04-session.md) | session（WAL + apply + snapshot） | 仅 `json/file/fs` | WAL entry 流、`SessionState` |
| [05-context.md](05-context.md) | context（消息 / 预算 / compact） | session 的可见消息、llm 的摘要调用 | 发给 LLM 的消息列表、compact 事件 |
| [06-agent.md](06-agent.md) | agent loop（核心状态机） | 注入的 llm/tools/context/session/trace | `TurnEvent` 流 |
| [07-ctl-subagent.md](07-ctl-subagent.md) | CLI + 控制协议 + subagent | agent + process + os | serve/watch/send/kill 可观察行为 |
| [08-trace.md](08-trace.md) | trace | 仅事件输入 | 进程级 `trace-*.bin` 文件环（经 `tools/trace_decode` 解码） |
| [09-test-harness.md](09-test-harness.md) | 验证基础设施 | 全部 | 向量格式、fake LLM、smoke 脚本 |
| [10-acp.md](10-acp.md) | ACP and transport | agent, session, transport | JSON-RPC, replay, and local control |

依赖方向严格单向：`01/02/03/04/08` 不依赖上层；`05` 依赖 `02/04`；`06` 只依赖注入的接口；`07` 在最外层。

## 验证层级映射

| 层 | 覆盖 | 入口 |
|---|---|---|
| L1 模块向量 | 每篇模块文档的「验证」小节 | `make test-module M=<name>` |
| L2 场景 | `06-agent.md` + `09-test-harness.md` | `make test-scenarios` |
| L3 smoke | `07-ctl-subagent.md` | `make smoke` |
| L4 人工 | 用户日常使用 | — |

**总规则**：每篇模块文档末尾都有「规则 → 向量覆盖」表。行为规则编号 `R<n>.<k>` 必须在该表中至少出现一次，且对应向量存在于 `tests/ORIGIN.md`；没有对应向量的规则不算实现完成。