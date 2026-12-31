# rpc-protocol —— ACP 协议契约（设计契约）

This contract describes TinyActor’s public ACP wire behavior. See [local control](agent-control.md) for CLI behavior and [ACP module rules](../modules/10-acp.md) for test seams.

---

## 1. 不变量（违反即为 bug）

| # | 不变量 | 原版锚点 |
|---|---|---|
| P1 | **ACP 是唯一 public protocol**；JSON-RPC 2.0 over NDJSON，一行一条消息。不存在第二套 request/update 语义。 | `pkg/protocol/acp.go:169`、`pkg/protocol/acp.go:231-252`、`pkg/transport/transport.go:5-10` |
| P2 | **每个带 `id` 的 request 至多一个响应**，响应必须回显同一 `id`；notification（无 `id`）**永不**产生响应。 | `pkg/protocol/acp.go:72-89`、`pkg/protocol/acp.go:227-229` |
| P3 | **方法面是最小集合**：`initialize` / `session/new` / `session/load` / `session/prompt` / `session/cancel` / `session/set_config_option`（+ 三 alias）；`fs/*`、`terminal/*`、MCP、`session/close` 一律 `-32601`。 | `pkg/protocol/acp.go:231-252` |
| P4 | **`initialize` 忽略客户端 `protocolVersion`**，固定回本地版本 1 与两项 capability：`loadSession=true`、`promptCapabilities.embeddedContext=true`。 | `pkg/protocol/acp.go:55`、`pkg/protocol/acp.go:255-267` |
| P5 | **model catalog 只随 result 返回，不 emit `config_option_update`**；必须同时给 `configOptions`、`config_options`、`_meta.config_options` 三种拼写。 | `pkg/protocol/acp_config.go:59-65`、`pkg/protocol/acp.go:291-300`、`pkg/protocol/acp.go:345-347` |
| P6 | **`session/load` hydrates before replay when idle.** During a turn, it can observe only the current session (replay without hydration); another session is rejected with `-32600`. Replay precedes the result. | `modules/acp/server.ta` (`handle_load`) |
| P7 | **`session/prompt` 的响应延迟到 `EventAgentEnd`**；`_turn_end` 严格先于该响应，且每个 turn 恰发一次；`stopReason` 只有 `end_turn` / `cancelled`。 | `pkg/protocol/acp.go:66-67`、`pkg/protocol/acp.go:760-788` |
| P8 | **`session/cancel` 是 notification**：置 cancelled、Abort 在途 turn，本身无响应；最终 `stopReason=cancelled` 仍由 `session/prompt` response 给出。 | `pkg/protocol/acp.go:625-645`、`pkg/protocol/acp.go:772-788` |
| P9 | **slash 是 allow-list**：仅首 token 命中已注册命令才同步快答（一个 `agent_message_chunk` + `end_turn`，无 agent turn）；未注册的 `/...` 仍按普通 prompt 处理。失败同时回可见 chunk 与 JSON-RPC error。 | `pkg/protocol/acp.go:464-481`、`pkg/protocol/acp.go:532-534`、`pkg/protocol/acp.go:550-575` |
| P10 | **`_` 前缀 update 是 ACP 扩展**：数据放 `_meta`，标准客户端可忽略；`_session_load_end` / `_request_error` 是**客户端内部标记，不是 server 发出的 wire update**。 | `pkg/protocol/acp.go:723-780`、`pkg/protocol/acp_client.go:41-46`、`pkg/protocol/acp_client.go:431-436` |
| P11 | **Hub routing**: responses return only to their request owner; live notifications are broadcast with wake filtering. Successful load replay goes only to the loader. | `modules/transport/hub.ta` (`route_out`) |
| P12 | **`session/new` 的 `cwd` 与 `mcpServers` 接受但忽略**：workspace 在进程启动时绑定，客户端不能靠这两个字段换目录。 | `pkg/protocol/acp.go:272-289` |

---

## 2. 帧与信封

- **帧**：每个 JSON-RPC 消息占一行，以 `\n` 结束；stdout 只承载协议帧，日志走 stderr（`plan-acp-transport.md:5-14`；`architecture.md` §5 定义两种 `Conn`）。
- **request**：`{"jsonrpc":"2.0","id":<number|string>,"method":"...","params":{...}}`；`id` 由客户端分配并原样回显（`pkg/protocol/acp.go:72-89`）。
- **notification**：无 `id`，不产生响应；`session/cancel` 与所有 `session/update` 属于此类（`pkg/protocol/acp.go:227-229`）。
- **response**：`{"jsonrpc":"2.0","id":<同request>,"result":{...}}` 或 `{"jsonrpc":"2.0","id":<同request>,"error":{"code":n,"message":"..."}}`（`pkg/protocol/acp.go:91-104`）。
- **解析失败与版本错误按 `-32600` 处理**，不使用 `-32700`（`pkg/protocol/acp.go:219-225`）；本契约不承诺 JSON Schema 全量校验。
- `prompt` 的 content block 支持 `type=text`（`text`）、`type=resource` / `resource_link`；空 prompt → `-32602`（`pkg/protocol/acp.go:443-460`、`pkg/protocol/acp.go:830-840`）。
- 三个方向的形状（实际字段以 §3/§4 为准）：

```json
{"jsonrpc":"2.0","id":1,"method":"session/prompt","params":{"sessionId":"s","prompt":[{"type":"text","text":"go"}]}}
{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"_turn_end","_meta":{"success":true,"reason":"end_turn"}}}}
{"jsonrpc":"2.0","id":1,"result":{"stopReason":"end_turn"}}
```

> 注意 `_turn_end` 是 `session/update` 的 `update` 判别值，`_meta` 是它的兄弟字段，不是 `params` 的兄弟字段（`pkg/protocol/acp.go:105-132`、`pkg/protocol/acp.go:786-788`）。上面的 `reason` 是 ai6 live 帧的 TA 扩展；原版 `acp.go:776-780` 只发 `success` + 失败时 `error`。

---

## 3. 方法面

### 3.1 方法表

| 方法 | 类别 | 请求要点 | 响应 / 行为 | 原版锚点 |
|---|---|---|---|---|
| `initialize` | request | `protocolVersion`（被忽略） | `protocolVersion=1` + `agentCapabilities.loadSession=true` + `promptCapabilities.embeddedContext=true` | `pkg/protocol/acp.go:255-267` |
| `session/new` | request | `cwd`、`mcpServers`（均忽略） | `sessionId` + catalog 三拼写；随后一条 `available_commands_update` | `pkg/protocol/acp.go:270-303`、`pkg/protocol/acp.go:605-622` |
| `session/load` | request | `sessionId`（必填）、`cwd`、`mcpServers` | Hydration when idle + history replay; result contains `stopReason=end_turn` 与 catalog 三拼写 | `pkg/protocol/acp.go:305-348` |
| `session/prompt` | request | `sessionId`、`prompt:[{type:"text",text}]` | 立即回显 `user_message_chunk`；turn 结束时先 `_turn_end` 再回 `{stopReason}` | `pkg/protocol/acp.go:443-508`、`pkg/protocol/acp.go:760-788` |
| `session/cancel` | notification | `sessionId` | 无响应；Abort 在途 turn | `pkg/protocol/acp.go:625-635` |
| `session/set_config_option` | request | configId / value（支持扁平与嵌套、`model_id`） | 当前值与 catalog 三拼写 | `pkg/protocol/acp.go:243-250`、`pkg/protocol/acp_config.go:59-65` |
| 三个 alias：`session/set_config_options`、`session/set_model`、`config/set_option` | request | 同上 | 与 canonical 方法同一处理 | `pkg/protocol/acp.go:243-248` |
| `session/close` | — | — | **未实现**：按未知方法回 `-32601`；不得写成已实现（原版 dispatch 表无此项） | `pkg/protocol/acp.go:231-252`（缺席） |
| `fs/*`、`terminal/*`、MCP transport、`ping` | — | — | `-32601` method not found | `pkg/protocol/acp.go:34`、`pkg/protocol/acp.go:250-251` |

### 3.2 `session/load` 的可观察流程

1. 校验 `sessionId` 非空、JSON-RPC 版本正确；否则 `-32602`（`pkg/protocol/acp.go:315-321`）。
2. During a turn, reject a different session with `-32600`; the current session can be replayed without hydration.
3. 空闲时用 `sessionId` 定位持久化会话，**换入 agent context / compactor / trace session id**，然后回放历史；存储与 CWD 细节见 `session-and-resume.md` §1 S5 / §7（`pkg/app/rpc_session_handlers.go:25-49`、`pkg/app/rpc_helpers.go:99-140`）。
4. 回放映射（顺序即历史顺序）：`user → user_message_chunk`、`assistant → agent_message_chunk` + 逐 tool call 的 `tool_call`、`toolResult → tool_call_update`；compaction summary / runtimeState 不外发；被中断的孤立 tool call 补发 `completed` 关闭（`pkg/protocol/acp.go:350-410`）。
5. 回放结束后发 `available_commands_update`，再回 result（含三拼写 catalog）；**result 之前客户端必须已收完 replay**（`pkg/protocol/acp.go:340-347`、`pkg/transport/hub.go:172-188`）。

> 这是 attach 与跨重启恢复的唯一入口：不存在单独的 resume / attach 协议（[historical `rpc-protocol.md`](https://github.com/tiancaiamao/ai/blob/048082910b859c8d12e042c1f7e0cf208f27261d/6/docs/upstream/top/rpc-protocol.md#L95)）。

### 3.3 `session/prompt` 与 slash 分流

1. 校验 `sessionId`（非空或与当前绑定的不一致都算 `-32602`）与 content block（`pkg/protocol/acp.go:451-460`）。
2. 首 token 命中已注册 slash → 同步快答，**不注册 pendingPrompt**，不跑 agent turn：
   - `/compact` 在同步 handler 之前额外回显一条 `user_message_chunk`（`pkg/protocol/acp.go:469-478`）；
   - 成功：一个 `agent_message_chunk`（渲染文本）+ result `{stopReason:"end_turn", _meta:{commandResult:...}}`；
   - 失败：同文本 `agent_message_chunk` **与** JSON-RPC error 都发（交互客户端渲染 chunk、丢弃 request error，`pkg/protocol/acp.go:550-575`）。
   - `/skill:<name>` 故意不被拦截，走普通 prompt 路径展开完整 skill block（`pkg/protocol/acp.go:532-534`）。
3. 普通 prompt：注册唯一 `pendingPrompt` 槽位、`cancelled=false`，向所有已连接 peer 回显 `user_message_chunk`（**load-time replay 对已附着客户端不可见**，故需回显），再交给 app（`pkg/protocol/acp.go:481-508`）。
4. turn 结束：`pendingPrompt` 先清空 → 发 `_turn_end` → 回 `stopReason`（`pkg/protocol/acp.go:760-788`）。原版**不**在协议层拒绝第二个并发 prompt；ai6 不新增 busy 错误（见 §9）。

### 3.4 catalog 与 config option 的字段形状

catalog 是**一个 select 类型的 config option**，不是裸字符串列表；三拼写指向同一份数组对象（`pkg/protocol/acp_config.go:14-27`、`pkg/protocol/acp_config.go:56-65`）：

```json
{"id":"model","name":"Model","category":"model","type":"select",
 "currentValue":"provider/id","current_value":"provider/id",
 "options":[{"value":"provider/id","name":"显示名","description":"active model"}]}
```

- `value` 形如 `provider/id`；当前模型不在 registry 中时追加一条 `description:"active model"` 的 option，保证 host 的选择器里始终有当前值（`pkg/protocol/acp_config.go:36-54`）。
- 兼容旧客户端的裸模型 ID：仅在 catalog 中恰有一个对应模型时接受，成功响应使用完整 `provider/id`；多个 provider 同名时拒绝，不得按顺序选取。catalog 在新建、加载和切换后均报告实际活动模型。
- `set_config_option` 的 value 接受扁平与嵌套两种形状；扁平键依次尝试 `value` / `model_id` / `new_value` / `newValue` / `modelId` / `model`（`pkg/protocol/acp_config.go:90-105`）。
- option id 只认 `model`（大小写不敏感、trim 空白）；其他 id → `-32602`；解析或切换模型失败也回 `-32602`，**不**发任何 update（`pkg/protocol/acp_config.go:68-88`）。
- 切换成功的 result 是空对象 + catalog 三拼写；**没有** `config_option_update` 通知（P5）。

---

## 4. 通知面（`session/update`）

### 4.1 envelope

```json
{"jsonrpc":"2.0","method":"session/update",
 "params":{"sessionId":"...","update":{"sessionUpdate":"<kind>", "...": "..."}}}
```

`sessionId` 是当前服务端绑定 id；扩展数据统一放 `update._meta`（`pkg/protocol/acp.go:105-132`）。

### 4.2 标准 update（有 emit 证据）

| `sessionUpdate` | 触发 | 关键字段 | 原版锚点 |
|---|---|---|---|
| `user_message_chunk` | prompt 回显 / 历史回放 / `/compact` 回显 | `content:{type:"text",text}` | `pkg/protocol/acp.go:494-500`、`pkg/protocol/acp.go:358-360` |
| `agent_message_chunk` | 文本 delta / slash 结果 / 历史 assistant | `content:{type:"text",text}` | `pkg/protocol/acp.go:661-666`、`pkg/protocol/acp.go:565-575` |
| `agent_thought_chunk` | thinking delta / 历史 thinking | `content:{type:"text",text}` | `pkg/protocol/acp.go:667-674` |
| `tool_call` | 工具执行开始 / 历史 tool call | `toolCallId`、`title`、`kind`、`status:"pending"`、`rawInput` | `pkg/protocol/acp.go:690-701`、`pkg/protocol/acp.go:371-380` |
| `tool_call_update` | 工具结束或失败 / 历史 tool result | `toolCallId`、`title`、`status:"completed"|"error"`、可选 `content` | `pkg/protocol/acp.go:703-723`、`pkg/protocol/acp.go:382-399` |
| `available_commands_update` | `session/new`、`session/load` 收尾 | `commands:[{name,description}]`，skill 名去掉前导 `/` | `pkg/protocol/acp.go:605-622` |
| `usage_update` | 完整 assistant message 且有 usage / context window | `used`、`size` | `pkg/protocol/acp.go:676-688` |
| ~~`config_option_update`~~ | **无 emit**：文档列过，代码里不存在；catalog 走 result（P5） | — | `pkg/protocol/acp_config.go:59-65`、`analysis/rpc-protocol.md` §B D5 |

内部 bookkeeping 事件（agent start / turn start / message construction）不作为独立 update 外发（`plan-acp-transport.md:54-80`）。

### 4.3 `_` 扩展 update（server 发出）

| `sessionUpdate` | 触发 | `_meta` | 原版锚点 |
|---|---|---|---|
| `_compaction` | compaction start / end | `status:"start"|"end"`、`info`（CompactionInfo 形状 JSON，#518：字段序 type/auto/before/after/error/trigger/summary/tokens_before/tokens_after/truncated_count 全 omitempty，同原版 `pkg/agent/event.go:77-92`；失败带 `error`，in-loop 成功带 `type`/`after`/`summary`/`tokens_*`，手工/idle 成功为稀疏 `{auto?,before,after,trigger}`） | `pkg/protocol/acp.go:723-733` |
| `_error` | `EventError`（流式失败 / 诊断） | `error`、`errorStack` | `pkg/protocol/acp.go:733-740` |
| `_llm_retry` | LLM 重试 | 事件负载 | `pkg/protocol/acp.go:742-745` |
| `_loop_guard` | Reserved; TinyActor does not emit this update | — | [#617](https://github.com/tiancaiamao/ai/issues/617) |
| `_tool_call_recovery` | tool call 恢复 | 事件负载 | `pkg/protocol/acp.go:752-755` |
| `_turn_end` | `EventAgentEnd`，**每个 turn 恰一次，先于 prompt response** | 原版：`success` + 失败时 `error`；ai6 live 额外带 `reason`（`cancelled`/`error`/`end_turn`），回放沿用 `done`/`error` | `pkg/protocol/acp.go:757-790`、`modules/acp/protocol.ta#turn_end_update_ex` |

### 4.4 客户端内部标记（不上线）

| 标记 | 归属 | 语义 | 原版锚点 |
|---|---|---|---|
| `_session_load_end` | `ACPClient` 内部队列 | `session/load` 成功 response 到达后入队，供 `watch --follow` 区分「回放结束」与「live update」；**server 不发送** | `pkg/protocol/acp_client.go:41-44`、`pkg/protocol/acp_client.go:434-437` |
| `_request_error` | `ACPClient` 内部队列 | async request 收到 error response 时入队（`method` / `code` / `message`）；**server 不发送** | `pkg/protocol/acp_client.go:46`、`pkg/protocol/acp_client.go:428-432` |

- 标准 conformance 校验必须显式豁免 `4.3` 的 `_` update 及下文的 `_task_wake_end`；但**不得**因为「schema 通过」就把 schema 里声明、原版未 emit 的变体当成已实现（`analysis/rpc-protocol.md` §E）。
- 顺序约束：同一批 tool call 的 `tool_call` 全部先于对应 `tool_call_update`；`_turn_end` 先于 prompt response（`docs/modules/10-acp.md` R10.17；`pkg/protocol/acp.go:760-788`）。

### 4.5 顺序与落盘关系

- `session/update` 由 agent event emitter 在**状态跟踪与持久化之后**调用；因此客户端看到 `_turn_end` 时，该 turn 的最终消息已写入 WAL（`pkg/protocol/acp.go:647-649`、`architecture.md` §7）。
- `session/load` 的 replay 是**历史投影**：compaction summary / runtimeState 被跳过，只发用户可见内容；孤立的 tool call 以 `status:"completed"` 关闭，避免客户端一直转圈（`pkg/protocol/acp.go:350-410`）。
- 并发 prompt 回显的 `user_message_chunk` 走广播，因此已附着客户端能看到**load 之后**的新消息，而不需要重新 `session/load`（`pkg/protocol/acp.go:491-500`）。
- `_compaction` 的 `status` 是 `"start"` / `"end"` 两个值；只有 end 之后才应在 UI 上显示新的上下文状态（`pkg/protocol/acp.go:723-733`）。
- 工具的 `kind` 由工具名映射（read/write/edit/bash/grep 等），与 `toolCallId` 一起供 host 渲染（`pkg/protocol/acp.go:690-701`、`pkg/protocol/acp.go:860-880`）。

---

## 5. 错误码与失败路径

| code | 含义 | 触发 | 原版锚点 |
|---|---|---|---|
| `-32600` | invalid request | 解析失败、`jsonrpc != "2.0"`、**loading a different session during a turn** | `pkg/protocol/acp.go:219-225`、`pkg/protocol/acp.go:325-333` |
| `-32601` | method not found | 未知方法，含 `fs/*`、`terminal/*`、MCP、`session/close` | `pkg/protocol/acp.go:250-251` |
| `-32602` | invalid params | 缺 `sessionId`、未知 sessionId、空 prompt、坏 config id/value、坏参数 JSON、load 找不到会话 | `pkg/protocol/acp.go:277-278`、`pkg/protocol/acp.go:315-321`、`pkg/protocol/acp.go:337`、`pkg/protocol/acp.go:451-460` |
| `-32700` | parse error | **不使用**；parse 失败按 `-32600` | `pkg/protocol/acp.go:219-220` |

失败路径契约：

- error response 必须回显 request `id`；parse 失败无 id 时按 `id=null` 处理（`pkg/protocol/acp.go:220`）。
- **slash 失败双通道**：同一条文本既做 `agent_message_chunk` 又做 error response，二者缺一即 violate P9（`pkg/protocol/acp.go:550-563`）。
- 流式运行期错误**不**复用 error response（此时 prompt response 已延迟）：走 `_error` update；async 客户端另有内部 `_request_error`（§4.4）。
- A successful load delivers buffered replay before the response. A failed load does not deliver a private replay to the loader; see §6 for the handling of buffered live updates.

---

## 6. 多客户端路由（Hub 语义）

同一 `App`/`Agent` 可接多个 ACP client（stdio 单连接；Unix socket 多连接）。路由规则是协议契约的一部分，不是实现细节（`architecture.md` §5 只列传输形态）：

1. **response 按 id 回原连接**：每条 request 记住来源 conn 与原始 id；server 回的响应只写回该连接（`pkg/transport/hub.go:17-21`、`pkg/transport/hub.go:144-166`、`pkg/transport/hub.go:192-205`）。
2. **Live notifications** are broadcast to attached peers; task wakes are filtered by opt-in.
3. **Load routing**: the Hub buffers updates during a load. On success, only the loader receives the replay, before its response. On failure, buffered updates are broadcast as live updates, subject to wake filtering. If the loader disconnects, the buffer is discarded (`modules/transport/hub.ta`, `route_out`; `tests/acp_hub_test.ta`).
4. 连接断开时清理其 route；若断的是 load 请求方，replay 立即作废（`pkg/transport/hub.go:272-282`）。关闭单条连接不得消费 Hub 的其他消息或阻断后续连接读写。
5. **无 id 的响应只回发起连接**：parse 失败回 `id=null` 的 `-32600`（§5），既不能按 id 路由也不得广播。Hub 在该行进入时登记哨兵 route（内部 uid `0`；真实请求 uid 从 1 起，不冲突），响应写回发出坏行的那一个连接后随即消费，其余连接零帧（`modules/transport/hub.ta` route_out；`tests/vectors/hub/parse-error-back.json`）。

> 结论：两个客户端同时连 `serve` 时，文本/工具/`_turn_end` 两边都看得到；`session/prompt` 的 result 只回发 prompt 的那一边。
>
> #546 起 `ai acp` 也只有一个 Hub：stdio 注册为第一个 slot，`~/.ai/runs/<id>/control.sock` 上的旁路客户端与其共享同一份扇出，因此 stdio 发起的 turn 对 `ai watch` 同样可见（`docs/design/agent-control.md` §9 O18）。

---

## 7. 兼容期：ctl JSONL 退场后的协议面

> Migration target, not a statement that the legacy fallback has been removed. `src/main.ta` still selects between Unix ACP and legacy ctl using run metadata.

Q2 已拍板：ctl JSONL 私有协议删除，`ls/send/watch/kill` 收敛到 ACP 控制面——`send/watch/kill` 是 ACP client，`ls` 是 ACP-aware 的只读发现（原版扫 run.json，见 `agent-control.md` §8）。迁移契约（完整 CLI 语义见 `agent-control.md` §8）：

- **新 run 只有 ACP**：`~/.ai*/runs/<id>/control.sock` 上跑 `4.1`-`6` 定义的 ACP；不再暴露 `prompt/cancel/subscribe/shutdown` 这类 ctl JSONL 方法。
- **CLI 先握手再发方法**：`send/watch/kill` 连接 control socket 后先按 ACP 帧解析；能解析才发 `session/prompt` / `session/cancel` / `session/load`。
- **旧 run 只读兼容**：握手失败的历史 run 只支持只读观察（`ls` 标记 legacy、`watch --since` 读 `events.jsonl`）；`send/kill` 返回明确错误并提示重启 run，不再扩充 ctl 协议。兼容期截止后删除该分支并写 `tests/ORIGIN.md`。
- **`_turn_end` 是唯一 turn 边界**：ctl `TurnEnd` 事件退场，CLI 不再等两套边界（详见 `agent-control.md` §4）。

---

## 8. 可观察行为（验收向量来源）

| # | 可观察行为 | 观察方式 |
|---|---|---|
| O1 | `initialize` 带任意 `protocolVersion` 都回 `protocolVersion=1` 与两项 capability | 原始帧断言（`analysis/rpc-protocol.md` C5） |
| O2 | `session/new` result 的 `configOptions`/`config_options`/`_meta.config_options` 字节一致；下一条是 `available_commands_update` | 原始帧断言 |
| O3 | 全程无 `config_option_update` 通知 | 抓全部 `session/update` 帧 |
| O4 | During a prompt, loading a different session returns `-32600`; observing the current session replays history without hydrating or interrupting the turn. | `tests/acp_server_test.ta` |
| O5 | `session/load` 成功时 replay 帧全部先于 result；assistant thinking / tool call / tool result 顺序与历史一致 | 原始帧顺序断言 |
| O6 | `session/prompt` 期间无 response；`_turn_end` 先到，随后恰一条 `stopReason=end_turn` | 原始帧断言 |
| O7 | `session/cancel` 无响应；随后 `_turn_end` + `stopReason=cancelled` | 原始帧断言 |
| O8 | 命中已注册 slash 时无 agent turn：一个 chunk + `end_turn`；`/compact` 多一条回显 chunk | fake LLM 调用计数 + 帧断言 |
| O9 | 失败 slash 同时有 chunk 与 error response | 原始帧断言 |
| O10 | 未知方法（`fs/read_text_file`、`session/close`）回 `-32601`；坏 JSON 回 `-32600` 且从不出现 `-32700` | 原始帧断言 |
| O11 | 六个 `_` update 的 payload 在 `_meta`，标准客户端可忽略 | schema 校验豁免清单 |
| O12 | `_session_load_end` / `_request_error` 从不出现在 server 发出的帧里 | 抓包断言 |
| O13 | 双客户端：update 两边都收到，`session/prompt` response 只回请求方 | 双连接 Hub 场景 |
| O14 | load 失败时请求方不收到任何 replay，其他连接的 notification 不受影响 | 双连接 + 坏 sessionId |
| O15 | 新 run 的 control socket 上说 ACP，不接受旧 ctl 方法 | 用 `{"method":"prompt"}` 探测得 `-32601` |
| O16 | 坏 JSON 行回 `-32600` 且只回发出该行的连接；同一流上的第二条无主错误帧被丢弃 | `tests/acp_hub_test.ta#test_parse_error_back_to_sender` + `tests/acp_smoke.sh` |
| O17 | `ai acp` 的 run 有 run 上下文：`run.json` + `events.jsonl`（每 turn 一条 `agent_end`）+ per-run trace 环 | `ai ls` 列出该 run；`ai watch --since 0` 能打开 `events.jsonl`；`tests/acp_smoke.sh` |
| O18 | `ai acp` 的 stdio turn 在 `control.sock` 上可见：旁路连接收到同一 turn 的 `session/update` 与 `_turn_end` | `tests/acp_smoke.sh`（fake LLM + UDS 旁路）+ `make bench` 单 case 实测 |

---

## 9. 有意偏离（同步 `tests/ORIGIN.md`）

| # | 偏离 | 理由 |
|---|---|---|
| A1 | 从正式 update 表删除 `config_option_update`，catalog 固定放 result 三拼写 | 原版文档写了但代码无 emit；Q14 确认为契约，避免客户端等不到通知 |
| A2 | 不实现 `session/close`、`fs/*`、`terminal/*`、MCP transport；一律 `-32601` | 原版最小方法面；不把 ACP spec 的其他方法当已实现 |
| A3 | `_session_load_end` / `_request_error` 保留为本地 client 内部标记，不进 wire | 原版事实；`ai6` 无本地 ACP client 时不对外承诺，兼容期 `watch --follow` 如需判别由本地状态机产生 |
| A4 | ctl JSONL 私有协议退场，`send/watch/kill` 改说 ACP、`ls` 变 ACP-aware；旧 run 只读兼容 | Q2 已拍板；兼容期上限见 §7（**默认值，待确认**） |
| A5 | 不新增「并发第二个 prompt → busy 错误」 | 原版协议层只有一个 pending 槽位但不拒绝第二个 prompt；避免自造语义 |
| A6 | 不实现全量 JSON Schema validator，结构化断言以原版 emit 为准 | 原版无 validator；schema 声明但未 emit 的变体不得当契约 |
| A7 | ai6 live `_turn_end._meta` 新增 `reason`（`cancelled`/`error`/`end_turn`），回放仍为 `done`/`error` | 让 `send --wait` 区分取消与完成；Go 不带 `reason`，退出码语义不等价，see the [historical Go protocol notes](../archive/rpc-protocol.md) |
| A8 | busy steer 生效时 ctl prompt 回执 result 带 `steered: true`；`send --wait` 收到 `TurnEnd(cancelled)` 不当完成信号，继续等 steered turn 收尾（`--timeout` 兜底） | steer 打断旧 turn 的收尾事件先于本次完成到达；此前被误当成功、发送方看不到任何反馈（#556） |

---

## Turn correlation and background wakes

Clients opt in with `initialize.params._meta.turn_correlation: true`; the server advertises support in `initialize.result._meta.turn_correlation`. Live user turn ends carry `_meta.turn_id` and `_meta.origin: "user"`. `_task_wake_end` carries `_meta.turn_id`, `_meta.origin: "task_wake"`, and the admitted session ID in `params.sessionId`. Wake events go only to opted-in peers and never settle a `session/prompt` request. Synchronous slash responses do not create a turn. Replay and live end reasons remain distinct (`done`/`error` vs. `end_turn`/`cancelled`/`error`).

On Unix sockets a peer can redirect a busy prompt in steer mode. The server requests cancellation and starts the replacement after the active turn settles, with a fresh turn ID and separate request response. Follow-up waits without cancelling. `/abort` requests cancellation with no replacement. `session/cancel` is restricted to the request owner. Cancellation is cooperative; stopping `task_wait` does not stop its background task.

See [local control](agent-control.md) for CLI wait behavior and [task delivery](../design-bash-task-lifecycle.md#5-dispatch-and-delivery) for wake admission and receipts.
