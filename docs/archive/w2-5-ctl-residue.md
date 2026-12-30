# Explorer: ai6 — W2-5 目标 A「ctl JSONL 从新 run 活动链退场」残留调查

> 只读调查。未修改任何 `src/`、`modules/`、`tests/`、`docs/`、`.pge/` 文件。
> 本报告所有引用均来自 `nl -ba <file> | sed -n 'X,Yp'` 的实际输出。

## Overview

**结论先行**：新 run 的 CLI 活动链（`send`/`watch`/`kill`、`ai acp`）已经不发 ctl 请求帧；**唯一有价值的残留不在 CLI 客户端，而在 `serve` 启动链**——新 run 的 `serve` 仍**无条件**调用 `ctl.deps_listen`，因此仍绑定 legacy loopback TCP 端口、保活一个会消费 ctl 帧的 ctl server actor（`RealDeps` 里无条件 `ctl_server.start`）。现有「0 ctl 帧」证据只覆盖 ACP UDS 客户端侧，覆盖不到这条服务端残留链。

## Tech Stack

- TinyActor（`.ta`），actor 模型；消息传递 `send`/`recv`，副作用经 `Deps`/`CtlDeps` 注入
- 双控制面：legacy ctl JSONL over loopback TCP（`modules/ctl/*`）+ ACP JSON-RPC over UDS（`modules/acp/*`、`modules/transport/unix.ta`）
- 测试：TinyActor 直接执行的 `tests/*_test.ta` + JSON 向量 `tests/vectors/**`，`make test-module M=<name>`（Makefile:71-88），`harness.finish` 决定退出码

## Project Structure（与 W2-5 目标 A 相关的子集）

```
src/main.ta              CLI 装配 + route_of_file 选路（新 run ACP / 旧 run legacy）
src/deps.ta              RealDeps：构造 CtlDeps，无条件 ctl_server.start（:1989）
src/transport.ta         legacy TCP transport：listen → TBind → accept_loop(srv)
src/transport_stdio.ta   stdio fd 0/1 适配（ORIGIN:532 文档债务指向这里）
src/acp_io.ta            日志/stdout 出口
modules/ctl/
  protocol.ta            request_json/request_line + update_json + parse_request（帧构造/解码）
  server.ta              ctl server actor：handle_line 消费 prompt/subscribe/cancel/shutdown/set_config；broadcast 发 update
  client.ta              legacy watch：subscribe → 等 TurnEnd（重连再 subscribe）
  send.ta                legacy send：先 subscribe 再 prompt
  kill.ta                legacy kill：注入 cancel 回调；run_file 发 shutdown，run_file_acp 不发
  serve.ta               serve 启动链；start_after_input 里 ctl.deps_listen；register_acp_run 不 listen
  paths.ta / registry.ta / resolve.ta / list.ta / flags.ta / types.ta   legacy 支撑
modules/acp/
  client.ta              ACP client；event_line 复用 ctlprotocol.update_json 造「legacy 形状」stdout 行
  server.ta / protocol.ta / hub        ACP 服务端与 Hub（W2-2）
modules/transport/{conn,framing,hub,unix}.ta  Conn/NDJSON/UDS
tests/
  acp_client_test.ta     新 run fake 断言（含 3 条 "no ctl ... frame"）
  ctl_test.ta            legacy 向量注册（34 vectors）
  cli_test.ta            ctl server 广播/失败隔离；server.start 直连向量
  vectors/acp/*          client-route / client-frames / client-compat-map 等
  vectors/ctl/*          send/watch/kill/protocol/serve 等 legacy 向量
.pge/tasks/task-W2-5-ctl-retire.md   任务书（目标 A/B/C）
.pge/w2-decisions.md      D12/D16 裁定
.pge/w2-audit.md          §B W2-5 棒次 + §C 不抢 W3 的边界
.pge/eval-W2-4.md         W2-4 验收证据（含新 run 抓帧）
```

## Core Components

### `src/main.ta` — CLI 选路与 ACP/legacy 分支（关键锚点）
- **File:** `src/main.ta`
- **Responsibility:** 解析 flags、解析 run id → run.json → `route_of_file` 判定 Acp/Legacy/Unusable，再分别调用 ACP 或 ctl 客户端。
- **Key APIs:** `route_of_file()` :163、`real_serve_started()` :273、`real_watch()` :328、`real_send()` :379、`real_kill()` :460、`acp_register_and_listen()` :1040、`real_acp()` :1062

### `modules/ctl/protocol.ta` — ctl 帧构造器（两种形状）
- **File:** `modules/ctl/protocol.ta`
- **Responsibility:** 构造/解析 ctl JSONL 请求与 update 行。
- **Key APIs:** `request_json()` :119、`request_line()` :127、`update_json()` :164、`parse_request()` :131、`decode_update()` :174

### `modules/ctl/server.ta` — ctl 帧消费者
- **File:** `modules/ctl/server.ta`
- **Responsibility:** 独占 subscriber/事件缓存/agent Pid；`handle_line` 分派 5 种 legacy 方法，`broadcast` 发 update。
- **Key APIs:** `broadcast()` :74、`handle_line()` :197

### `modules/ctl/{client,send,kill}.ta` — legacy 请求帧产生者
- **File:** `modules/ctl/client.ta`、`modules/ctl/send.ta`、`modules/ctl/kill.ta`
- **Responsibility:** 旧 run 的 watch/send/kill 客户端实现（保留，W3 参照）。
- **Key APIs:** `subscribe()` :43、`watch()` :169、`start()` :170、`run_file()` :75、`run_file_acp()` :93

### `modules/acp/client.ta` — 新 run 客户端 + D16 兼容 shim
- **File:** `modules/acp/client.ta`
- **Responsibility:** ACP `session/new|load|prompt|cancel` 帧；把 `session/update` 映射回 legacy stdout 事件形状。
- **Key APIs:** `event_line()` :216、`send_start()`、`watch()`、`cancel()`

### `modules/ctl/serve.ta` + `src/deps.ta` + `src/transport.ta` — 服务端残留链
- **File:** `modules/ctl/serve.ta`（`start_after_input` :66、`register_acp_run` :104、`start_with_agent` :157）、`src/deps.ta`（`listen` 闭包 :1955、`ctl_server.start` :1989）、`src/transport.ta`（`listen` :445、`TBind` :168）
- **Responsibility:** `serve` 的 loopback TCP 控制面；`ai acp` 只注册 run + UDS，不走这条链。

## Key Patterns

### 双前端选路（新 run ACP / 旧 run legacy）
**Location:** `src/main.ta:160-177`
```ta
160  // W2-4：按 run.json 自动选路；legacy JSONL 仍是原路径，ACP 握手失败才降级。
161  const ACP_HANDSHAKE_MS = 1000
163  fn route_of_file(cdep, file) {
164    let text = ctl.fs_read(ctl.deps_fs(cdep), file)
...
173    let acp_path = js(meta, "acpSocket", "")
174    let exists = if str.length(acp_path) > 0 { file.exists(acp_path) > 0 } else { false }
175    acpclient.route_of(text, alive, exists,
176      fn() { acpclient.open(acp_path, ACP_HANDSHAKE_MS) })
177  }
```
**Usage:** 判据完全来自 `run.json`（`acpSocket`/`socket`/`pid`）+ ACP 握手结果；不读写 ctl 帧。

### 注入式窄接口 `CtlDeps`
**Location:** `src/deps.ta:1955-1957`, `src/deps.ta:1966-1989`
```ta
1955              let listen = fn(addr) {
1956                transport.listen(t, addr, current_server(sref))
1957              }
...
1989              let server = ctl_server.start(wrapper, ctl_deps, nil, "")
```
**Usage:** 测试里可用 fake `CtlDeps` 记录 `listen`/`send_line` 调用；这是构造「0 ctl 监听」向量的自然缝。

### D16 兼容 shim（复用 ctl update 形状，但不是 ctl 帧）
**Location:** `modules/acp/client.ta:214-216`
```ta
214  // ---- session/update → 既有 ctl 事件行（受限兼容映射，G3.6 留 W3）----
216  fn event_line(seq, event) { json.write(ctlprotocol.update_json(seq, event)) }
```
**Usage:** 新 run 的 `send --wait`/`watch` 仍向 **stdout** 打 `{"method":"update",...}` 行，供 `tests/e2e/run_cases.py` 等既有消费者判读。这是 stdout 兼容行，**不是发往 ctl socket 的控制帧**；W2-5 不得删除（D16:47-48）。

## Dependencies

- 外部：原版 Go 锚点 `/Users/genius/project/ai`（只读）
- 内部依赖方向：`common ← llm/tools/trace ← agent ← ctl ← CLI`；ACP 与 ctl 同为 CLI 前端，`modules/acp/client.ta` 仅为复用 ADT/JSON 形状而 import `modules/ctl/protocol`、`modules/ctl/types`
- 决策来源：`.pge/w2-decisions.md` D12（:25）、D16（:45-49）；`.pge/w2-audit.md` §B（:152-158）、§C（:168-178）

## Key Findings（逐条回答 5 个调查目标）

### 目标 1 — ctl 帧「产生 / 消费」全量调用点

#### 1a. 请求帧产生（production code）
| 方法 | 位置 | 精确摘录 | 可达性 |
|---|---|---|---|
| `subscribe` | `modules/ctl/client.ta:43-49` | `let _ = ctl.deps_send_line(deps)(ctl.socket_id(socket), protocol.request_line(request_id, "subscribe", params))` | legacy watch（`client.watch` :170）；重连再发（:139） |
| `subscribe` | `modules/ctl/send.ta:178` | `let _ = send_line(deps, addr, protocol.request_line(request_id + 1, "subscribe", subscribe_params))` | legacy send（`sendctl.start`） |
| `prompt` | `modules/ctl/send.ta:179` | `let _ = send_line(deps, addr, protocol.request_line(request_id, "prompt", prompt_params))` | legacy send |
| `shutdown` | `modules/ctl/kill.ta:82-85` | `let _ = send_line(socket, protocol.request_line(SHUTDOWN_REQUEST_ID, "shutdown", json.JObj(dict.str_new())))` | legacy kill（`run_file`） |
| `prompt`/`cancel`/`set_config`/未知方法 | 仅测试经通用 `protocol.request_line` 构造（`tests/ctl_test.ta`，向量 `protocol-prompt.json` / `protocol-cancel.json` / `protocol-unknown.json` / `set-config-auto-compaction.json`） | — | 测试夹具 |
| **production 中的 `cancel` / `set_config` 发帧** | **无** | grep 结果只有 `modules/ctl/server.ta` 的消费分支 | `set_config` 仅 `CtlOps` 回调；`cancel` 经 agent loop 回调 |

底层构造：`modules/ctl/protocol.ta:119-129`
```ta
119  pub fn request_json(id, method, params) {
120    obj([
121      dict.Entry("id", json.JInt(id)),
122      dict.Entry("method", json.JStr(method)),
123      dict.Entry("params", params)
124    ])
125  }
127  pub fn request_line(id, method, params) {
128    json.write(request_json(id, method, params))
129  }
```

#### 1b. 请求帧消费（production code）
`modules/ctl/server.ta:197-319` 的 `handle_line`：
```ta
199    match protocol.parse_request(line) {
208      if method == "prompt" {
252      } else if method == "set_config" {
268      } else if method == "cancel" {
274      } else if method == "subscribe" {
301      } else if method == "shutdown" {
311      } else {
312        reply_line(deps, socket, protocol.error_json(id, "unknown_method", ...))
```
其中 `subscribe` 登记订阅者并回放（`server.ta:274-299`）、`shutdown` 触发 `ServerShutdown`（:301-310）；`prompt` 走斜杠命令或 `apply_prompt`（:208-251）。

#### 1c. update 帧
- 构造：`modules/ctl/protocol.ta:164-172` `update_json(seq, event)` → `{"method":"update","params":{"event":...,"seq":...}}`
- 产生：`modules/ctl/server.ta:74-83` `broadcast()` → `reply_line(deps, socket, line)`；订阅者来自 `subscribe`
- 消费：`modules/ctl/client.ta:79-89` `is_turn_end()`、`modules/ctl/send.ta` 的 wait loop
- 新 run 例外：`modules/acp/client.ta:216` 复用同一 `update_json` 造 **stdout** 兼容行（见 Key Patterns）

#### 1d. 从「新 run」是否可达
- 正常新 run（ACP 握手成功）：`send`/`watch`/`kill` 只走 ACP client，**0 条 ctl 请求帧**。
- 新 run 但握手失败 + run.json 有 legacy `socket`：`route_of_file` 返回 `Legacy(addr)`，会走 ctl 发帧；这是降级分支（`tests/vectors/acp/client-route.json` 的 `handshake failure falls back to legacy TCP` 行，即 row r2），不是 UDS 活动链。
- `ai acp`：不发任何 ctl 帧，也不监听 TCP。
- `serve`：不产生 ctl 请求帧，但**监听并保活消费者**（见目标 5）。

### 目标 2 — `main.ta` 与 ctl 模块的 ACP/legacy 分支

| 命令 | ACP 分支 | Legacy 分支 |
|---|---|---|
| `watch` | `src/main.ta:345-349`：`acpclient.Acp(c, sid, _) -> acpclient.watch(...)` | `src/main.ta:350-358`：`client.watch(addr, from, follow, timeout, cdep)` → `subscribe` 帧 |
| `send` | `src/main.ta:396-401`：`acpclient.send_start(c, sid, text, wait, summary, rid, cdep)` | `src/main.ta:402-413`：`sendctl.start(sid, ..., from, cdep)` → `subscribe`+`prompt` 帧 |
| `kill` | `src/main.ta:478-481`：`let cancel = fn() { acpclient.cancel(c, sid, cdep) }; killctl.run_file_acp(...)` | `src/main.ta:482-489`：`killctl.run_file(...)` → ctl `shutdown` 帧 |
| `serve` | `src/main.ta:292-298`：`record_acp_socket` / `record_session` / `serve_acp_socket(rd, dir)` | `src/main.ta:285`：`servectl.start_with_agent(...)` 内部仍 listen（目标 5） |
| `ai acp` | `src/main.ta:1040-1060`：`register_acp_run` + `unix.listen(sock, h)` + `acp_server.start` | 无 legacy 分支 |

精确摘录（`kill` 的分流最能说明「同一模块内注入不同 cancel 回调」）：
```ta
477                let code = match route_of_file(cdep, file) {
478                  acpclient.Acp(c, sid, _) -> {
479                                                            let cancel = fn() { acpclient.cancel(c, sid, cdep) }
480                    killctl.run_file_acp(cdep, rid, file, flags.bool(f, "force"), cancel)
481                  }
482                  acpclient.Legacy(_) -> {
...
488                    killctl.run_file(cdep, rid, file, flags.bool(f, "force"))
489                  }
```
`modules/ctl/kill.ta:30-32` 注释明确职责划分：
```ta
30  // cancel 是注入的停止请求：legacy 发 ctl shutdown，新 run 发 ACP session/cancel。
31  // 两种路径共用 wait/kill/release/stopped 收尾（R7.9 不变）。
32  fn stop_with(deps, id, ops, pid, force, alive, cancel) {
```
`modules/ctl/kill.ta:92-99` 的 `run_file_acp` 明确不碰 ctl：
```ta
92  // W2-4：新 run 的取消请求经注入回调发出；不碰 ctl shutdown，其余收尾与 legacy 相同。
93  pub fn run_file_acp(deps, id, file, force, cancel) {
94    let text = ctl.fs_read(ctl.deps_fs(deps), file)
95    match json.try_parse(text) {
96      result.Err(_) -> 2
97      result.Ok(v) -> run_parsed(deps, id, v, force, cancel)
98    }
99  }
```

### 目标 3 — 已有的「新 run 0 ctl 帧」fake 向量 / 断言，及最小新增建议

**已有的 fake 断言（3 条，全部在 `tests/acp_client_test.ta`，共享向量 `tests/vectors/acp/client-frames.json`）：**

1. `tests/acp_client_test.ta:370`（watch actor）
```ta
370    harness.expect_bool("no ctl subscribe frame", str.index_of(joined, "\"method\":\"subscribe\"") < 0, true)
```
2. `tests/acp_client_test.ta:388-389`（cancel actor）
```ta
388    harness.expect_bool("no ctl shutdown frame",
389      str.index_of(str.join(harness.value(writes), "\n"), "\"method\":\"shutdown\"") < 0, true)
```
3. `tests/acp_client_test.ta:426`（send actor）
```ta
426    harness.expect_bool("no ctl prompt frame", str.index_of(joined, "\"method\":\"prompt\"") < 0, true)
```
注册点：`tests/acp_client_test.ta:614,615,621`（`case_watch_actor` / `case_send_actor` / `case_cancel_actor`）。这些 case 用 fake peer/conn + fake `CtlDeps`（`fake_deps` :300-307），断言写往 ACP 连接的帧里没有 legacy 方法名。

**真实端点证据（非 fake）：** `.pge/eval-W2-4.md:19`、`:38`：
```
19 | CLI 抓帧探针（新 run 发帧） | 0 | `/tmp/w24-frames-probe4.log`：7 条 `session/update`，`prompt/subscribe/shutdown` ctl 帧 0 条 |
```
`/tmp/w24-frames-probe4.log` 现场仍在（本次只读确认存在），首行 `run_json=` 同时含 `acpSocket`、`session`、`socket`、`pid`，后续只有 `initialize`/`session/new` result 与 7 条 `session/update` + `session/prompt` result，无 ctl 方法名。

**缺口：** 上述断言只覆盖 **CLI 客户端写帧**，没有任何 fake 向量断言「新 run 的 `serve` 不绑定 legacy ctl TCP / 不启动 ctl server」。因此目标 5 的服务端残留不会被现有 0-ctl 帧断言发现。

**最小新增建议（仅建议，未改代码）：**
- 文件：`tests/cli_test.ta`（已有 `server.start`/`transport.listen` 的 fake 基建，:565-578、:650-665）
- case 名：`case_serve_new_run_no_ctl_listen`
- 向量：`tests/vectors/acp/serve-no-ctl-listen.json`（`module: "acp"`，`source` 记任务书目标 A + 本报告）
- 断言：用 fake `CtlDeps` 把 `listen`/`send_line` 换成 recorder，以新 run 形制 argv（run.json 含 `acpSocket`）走 `servectl.start_with_agent`/`start`，断言 `listen_calls == 0` 且 ctl 帧数 0。
- **前置约束（重要）**：现有 legacy 向量 `tests/vectors/ctl/serve-idfile.json:20` 明确期望 `"listen_call": "listen|127.0.0.1:21001"`；`tests/vectors/ctl/serve-stale-view.json:53`、`serve-unknown-pid-view.json:50` 期望 `"listen_count": 1`。任务书 `:37` 禁止改既有断言期望值，所以修复必须是**按新/旧 run 条件化**的（例如让 `start_after_input` 只在非 ACP 注册形态下 listen），不能无条件删 `ctl.deps_listen`，否则这三条 legacy 向量必红。

### 目标 4 — 仍覆盖旧 run `send`/`watch`/`kill` 通过 ctl 的回归向量

主入口：`tests/ctl_test.ta:2433-2453`（`main` 里注册；该文件自报 `ctl: PASS (34 vectors)` :2472）：

```
2433    run_protocol_prompt("tests/vectors/ctl/protocol-prompt.json") +
2434    run_protocol_unknown("tests/vectors/ctl/protocol-unknown.json") +
2435    run_protocol_cancel("tests/vectors/ctl/protocol-cancel.json") +
2436    run_watch_replay("tests/vectors/ctl/watch-replay.json") +
2437    run_watch_cold_start("tests/vectors/ctl/watch-cold-start.json") +
2438    run_watch_follow_exit("tests/vectors/ctl/watch-follow-exit.json") +
2439    run_watch_timeout("tests/vectors/ctl/watch-timeout.json") +
2440    run_serve_input_file("tests/vectors/ctl/serve-input-file.json") +
2442    run_send_wait("tests/vectors/ctl/send-wait.json") +
2443    run_send_wait_output("tests/vectors/ctl/send-wait-output.json") +
2444    run_send_command_replay("tests/vectors/ctl/send-command-replay.json") +
2445    run_send_replayed_turnend("tests/vectors/ctl/send-replayed-turnend.json") +
2446    run_send_command_error("tests/vectors/ctl/send-command-error.json") +
2447    run_send_fire_and_forget("tests/vectors/ctl/send-fire-and-forget.json") +
2448    run_send_prompt_error("tests/vectors/ctl/send-prompt-error.json") +
2449    run_kill_target("tests/vectors/ctl/kill-target.json") +
2450    run_kill_acp("tests/vectors/ctl/kill-acp.json") +
2451    run_kill_acp("tests/vectors/ctl/kill-acp-write-failure.json") +
2452    case_session_field("tests/vectors/ctl/run-json-session-field.json") +
2453    run_kill_stale("tests/vectors/ctl/kill-stale.json") +
```
补充：`tests/ctl_test.ta:2428-2430` `serve-stale-view.json` / `serve-unknown-pid-view.json`（含 `listen_count: 1`）；`tests/ctl_test.ta:2455` `set-config-auto-compaction.json`。

`tests/cli_test.ta` 的 server 侧 legacy 回归：`:571`（`server.start` + `bounded_listen`，三订阅者广播）、`:657`（`server.start` + `bounded_listen`，投递失败隔离）。

新 run/降级选路相关：`tests/vectors/acp/client-route.json` 的 7 个 case，含 `old run stays legacy`（r4）、`handshake failure falls back to legacy TCP`（r2）、`acp path missing socket file falls back to legacy`（r7）、`acp run without session field falls back when legacy exists`（r6）；注册于 `tests/acp_client_test.ta:608` `case_route`。ORIGIN 登记见 `tests/ORIGIN.md:984`（`acp/client-route`）与 `:995`（`ctl/kill-acp`）。

### 目标 5 — `serve` / `ai acp` / CLI 新 run 路径上的残留 ctl 产生

#### 5a. `serve`（新 run）：**确有残留**
完整调用链（每一跳均有行号）：

1. `src/main.ta:285` → `servectl.start_with_agent(deps.agent_of(rd), full_args, cdep)`
```ta
285        match servectl.start_with_agent(deps.agent_of(rd), full_args, cdep) {
```
2. `modules/ctl/serve.ta:157-159` → `start_result(argv, deps)` → `start_after_input`
3. `modules/ctl/serve.ta:66-77`：
```ta
66  fn start_after_input(f, deps, id_file, id, name, role, input_text) {
...
74            let port = ctl.deps_port(deps)
75            let addr = paths.socket_address(port)
76      // reserve_port 耗尽返回 -1；net_listen(-1) 会落到 65535，必须在 listen 前显式失败。
77      let code = if port <= 0 { 2 } else { ctl.deps_listen(deps, addr) }
```
4. `src/deps.ta:1955-1957`：`listen` 闭包 → `transport.listen(t, addr, current_server(sref))`
5. `src/transport.ta:445-449`：`TBind(addr, srv, reply)`
6. `src/transport.ta:168-180`：`TBind` → `bind_addr(addr, srv, ...)` → `spawn(fn { accept_loop(conn, conns, self_pid, srv) })`（:177），其中 `srv` 就是 ctl server
7. `src/deps.ta:1989-1991`：ctl server 无条件存在
```ta
1989              let server = ctl_server.start(wrapper, ctl_deps, nil, "")
1990              let _ = send(sref, SetServer(server))
1991              let _ = send(holder, SetServer(server))
```

**后果**：新 run `serve` 同时拥有 ACP UDS（`src/main.ta:298` `serve_acp_socket`）和 legacy ctl TCP listener。该 listener 后的 ctl server 能正常消费 `prompt`/`subscribe`/`shutdown`/`cancel`/`set_config`（`modules/ctl/server.ta:208/274/301/268/252`）并广播 update（:74-83）。这是「新 run 活动链上仍有 ctl JSONL 消费者」的实质残留。

注意 `RealDeps` 的路径：`deps.build()` / `build_with_warn` / `build_serve_with_prompt` 都经 `build_common`，因此 CLI 客户端进程也会 `ctl_server.start`（`src/deps.ta:1989`），但它们不调用 `ctl.deps_listen`，故**不绑定端口、不产生 ctl 帧**——仅 actor 实例存在，不是帧残留。

#### 5b. `ai acp`：**无残留**
`src/main.ta:1040-1060`：
```ta
1046    let _ = servectl.register_acp_run(cdep, id, sock, "acp", id, created_at)
1047    let _ = servectl.record_session(cdep, id, deps.session_id(rd))
1049    match unix.listen(sock, h) {
```
`modules/ctl/serve.ta:102-113` 明确注释「没有 legacy loopback 监听，所以 `socket` 留空」：
```ta
102  // `ai acp` 的注册副本：与 serve 共用 run.json 形制，但没有 legacy loopback 监听，
103  // 所以 `socket` 留空，`acpSocket` 指向真实 UDS；status.json 仍由 registry 写。
104  pub fn register_acp_run(deps, id, acp_socket, role, name, created_at) {
...
108    let meta = json.write(idfile_json(id, ctl.deps_new_pid(deps), "",
```
`register_acp_run` 完全不调 `ctl.deps_listen`；只有 `unix.listen(sock, h)`（UDS）。

#### 5c. CLI 新 run（send/watch/kill/ls）：**无 ctl 帧产生**
- `send`/`watch`/`kill` 的 Acp 分支见目标 2；均不调用 `send_line`/`deps_connect` 到 legacy 地址。
- `real_ls` (`src/main.ta:503+`) 只读 run.json 与 registry，不发帧。
- 唯一仍产生 legacy **stdout 行形状**的是 `modules/acp/client.ta:216` 的 compat shim；它写 stdout，不写 ctl socket，D16 明确要求保留到 W3。

#### 5d. 最小修复方向（仅建议，不实施）
1. 在 `modules/ctl/serve.ta:66-99` 的 `start_after_input` 中把 `ctl.deps_listen(deps, addr)` 改为**条件化**：仅当本次启动是 legacy 形态（无 ACP 注册意图）时监听；新 run `serve` 的路径由 `src/main.ta:295-298` 的 `record_acp_socket` + UDS 服务承担控制面。
2. 或在 `src/main.ta:273-303` 把 `servectl.start_with_agent` 换成不 listen 的 `register` 变体（仿 `register_acp_run` :104-113），使新 run 从源头不进入 `start_after_input` 的 listen 分支。
3. 两者都必须保留 `modules/ctl/serve.ta` 文件与 legacy 分支，且不得改 `serve-idfile.json`/`serve-stale-view.json`/`serve-unknown-pid-view.json` 的既有期望值（见目标 3 的前置约束）。
4. `src/deps.ta:1989` 的 `ctl_server.start` 是否要条件化，取决于「保留 ctl server actor 但不监听」是否可接受；它本身不发帧，优先级低于 listen 的移除。

## Architecture Constraints

- [ ] 不删 `modules/ctl/{protocol,server,client,send,kill}.ta` 文件（任务书 :17；D12 :25）
- [ ] 不删除 legacy 只读分支；旧 run send/watch/kill 行为不变（任务书 :18；audit :157）
- [ ] 不改既有断言期望值（任务书 :37）——因此 `listen` 的移除必须条件化
- [ ] 不改 `modules/agent/**` 语义、不改 `tests/harness.ta#finish`（任务书 :37）
- [ ] D16：stdout 的 legacy 事件形状兼容 shim 保留到 W3（D16 :47-48）
- [ ] 不抢 W3：`send --wait` 等待语义、`watch --since`、`__seq`、kill 三层 fallback、完整事件词表、`ContextUsage` 都不在本棒（任务书 :38；audit §C :168-178）
- [ ] 向量来源必须登记 `tests/ORIGIN.md`（任务书 :40）

## Key Findings（汇总）

1. **新 run CLI 客户端 0 ctl 请求帧**：`send`/`watch`/`kill` 的 Acp 分支只发 ACP 帧（`src/main.ta:346-348,397-400,478-481`）；已有 3 条 fake 断言 + 真实端点抓帧证明。
2. **残留是服务端监听，不是客户端发帧**：新 run `serve` 无条件 `ctl.deps_listen`（`modules/ctl/serve.ta:66-77`），经 `src/deps.ta:1955-1956` → `src/transport.ta:445-449,168-180` 绑定 TCP 并接上 ctl server；`RealDeps` 无条件 `ctl_server.start`（`src/deps.ta:1989`）。
3. **`ai acp` 干净**：`register_acp_run` 不 listen，只 UDS（`modules/ctl/serve.ta:102-113`；`src/main.ta:1046-1056`）。
4. **legacy 回归向量齐备**：`tests/ctl_test.ta:2433-2453` 覆盖 protocol/watch/send/kill；`tests/cli_test.ta:571,657` 覆盖 server 广播/失败隔离；`client-route.json` r2/r4/r6/r7 覆盖降级与旧 run。
5. **测试缺口**：没有 fake 向量断言「新 run serve 不绑定 ctl TCP」；现有 0-ctl 帧断言只看 ACP 连接写帧。
6. **`serve-idfile` 等三条向量正向断言 `listen`**：无条件移除会破坏它们，修复必须条件化。

## Gotchas

- `modules/acp/client.ta:216` 产出的 `{"method":"update",...}` 与 ctl update 帧**形状相同**但走 stdout；不要把它误判为「新 run 仍发 ctl 帧」，也不要按目标 A 删掉它（D16）。
- `ctl_server.start` 在 CLI 客户端进程也存在（`src/deps.ta:1989`），但不 listen；判断残留要看 `ctl.deps_listen` 是否被调用，不能只看 ctl server actor 是否存在。
- `.pge/eval-W2-4.md:19,38` 的抓帧探针只接 ACP UDS，**看不见**服务端 TCP listener；「0 ctl 帧」与「0 ctl 监听」是两件事。
- `client-route.json` r2（握手失败降级）意味着「从新 run 出发」也可能走到 ctl 发帧；目标 A 的措辞应按「ACP 握手成功的新 run 活动链」理解，与审计 §B「新 run 不再产生/消费 ctl 帧」需按兼容期语义解读。
- 任务书 :24 要改 `docs/design.md:570` 的 `acp.sock` → `control.sock`，但 AGENTS.md 的设计门（DRAFT 未批准不写实现代码）只限制实现文件；本调查未触碰任何文档。

## Relevance to Task

本调查把 W2-5 目标 A 从「核对新 run 是否有 ctl 帧」收敛到一个**具体残留点**：`serve` 启动链的 legacy TCP 监听（`modules/ctl/serve.ta:77`），并给出完整可达链、现有证据边界、legacy 回归向量清单和不得改断言的约束。设计/实现阶段可据此只做一处条件化改动，而不必触碰 ctl 请求帧构造与 legacy 客户端分支。

## Completeness Checklist

### Packages / Modules
<!-- 设计必须对每个模块明确：覆盖 / 延期（带理由）/ 合并（带理由） -->
- [ ] `src/main.ta` — CLI 装配、`route_of_file` 双前端选路；目标 A 的主判定点
- [ ] `src/deps.ta` — `RealDeps`/`CtlDeps` 构造、`listen` 闭包、`ctl_server.start`（:1989）
- [ ] `src/transport.ta` — legacy TCP `listen`/`TBind`/`accept_loop(srv)`，残留链末端
- [ ] `src/transport_stdio.ta` / `src/acp_io.ta` — stdio 出口（目标 B 的 ORIGIN:532 债务）
- [ ] `modules/ctl/protocol.ta` — ctl 请求帧构造（保留，供 legacy 与 shim 复用）
- [ ] `modules/ctl/server.ta` — 5 种方法消费 + update 广播（保留，legacy 消费者）
- [ ] `modules/ctl/client.ta` — legacy watch subscribe（保留）
- [ ] `modules/ctl/send.ta` — legacy send subscribe+prompt（保留）
- [ ] `modules/ctl/kill.ta` — legacy shutdown / 新 run 注入 cancel（保留）
- [ ] `modules/ctl/serve.ta` — **残留点**：`start_after_input` listen（:77）；`register_acp_run` 无 listen（:104-113）
- [ ] `modules/ctl/{paths,registry,resolve,list,flags,types}.ta` — legacy run 发现/解析支撑（保留）
- [ ] `modules/acp/{client,server,protocol}.ta` + `modules/transport/{conn,framing,hub,unix}.ta` — 新 run ACP 面（不在移除范围）
- [ ] `modules/agent/**` — agent loop/actor（明确不动）
- [ ] `modules/{common,auth,commands,config}.ta`、`modules/context/*`、`modules/llm/*`、`modules/session/*`、`modules/tools/*`、`modules/trace/*` — 与 ctl 帧无关，本棒不涉及
- [ ] `tests/{acp_client_test,ctl_test,cli_test}.ta` + `tests/vectors/{acp,ctl}/*` — 证据与回归载体

### Public API Surface
<!-- 所有命令/端点/协议/CLI 子命令 -->
- [ ] CLI `serve` — 新 run 仍起 legacy ctl TCP listener（残留）；同时起 ACP UDS
- [ ] CLI `ai acp` — 只注册 run + UDS，无 ctl listener
- [ ] CLI `send` — Acp: `acpclient.send_start`；Legacy: `sendctl.start`（subscribe+prompt）
- [ ] CLI `watch` — Acp: `acpclient.watch`；Legacy: `client.watch`（subscribe）
- [ ] CLI `kill` — Acp: `run_file_acp` + `acpclient.cancel`；Legacy: `run_file` + ctl shutdown
- [ ] CLI `ls` — 只读 run.json/registry，追加 ` acp`/` legacy` 标记
- [ ] ctl 请求方法：`prompt` / `subscribe` / `shutdown` / `cancel` / `set_config`（`modules/ctl/server.ta:208/274/301/268/252`）
- [ ] ctl update 方法：`"method":"update"`（`modules/ctl/protocol.ta:164-172`；`modules/acp/client.ta:216` 复用为 stdout 兼容行）
- [ ] ACP 方法：`initialize` / `session/new` / `session/load` / `session/prompt` / `session/cancel` / `session/update`
- [ ] `make test-module M=acp|ctl|cli`、Makefile:71-88 的入口契约

### Key Behaviors
<!-- 设计必须保留或明确简化每个关键行为 -->
- [ ] 新 run ACP 握手失败降级 legacy TCP（`client-route.json` r2/r6/r7）
- [ ] 旧 run 走 legacy ctl 的 send/watch/kill 行为不变（`tests/ctl_test.ta:2433-2453`）
- [ ] `send --wait` 的 legacy 等待靠 subscribe+TurnEnd（W3 才改）
- [ ] watch 重连时重新 subscribe（`modules/ctl/client.ta:139`）
- [ ] legacy `shutdown` 忙时先 cancel agent 再延后 close（`modules/ctl/server.ta:301-310`）
- [ ] ctl broadcast 的单订阅者写失败隔离（:65-83；`tests/cli_test.ta:657`）
- [ ] `send` 非 `--wait` fire-and-forget（W2-4c 已修，留 W3 收口）
- [ ] D16 stdout 兼容事件行形状（TurnStart/TextDelta/ToolStart/ToolEnd/TurnEnd）继续可由既有消费者读取
- [ ] 新 run `run.json` 同时有 `socket` 与 `acpSocket`/`session`（`/tmp/w24-frames-probe4.log`）
- [ ] `ai acp` 的 run.json `socket` 为空（`modules/ctl/serve.ta:108`）

### Cross-cutting Concerns
- [ ] 错误处理：写帧失败非零 + `error sending message: ...`（W2-4c，留 W3 收口）
- [ ] 可观测性：`ctl.ops_warn` / stdout 纯 NDJSON（`modules/ctl/server.ta:63-71`）
- [ ] 配置/依赖注入：`CtlDeps`、`Deps` 可替换为 fake（测试缝）
- [ ] 向量来源登记：`tests/ORIGIN.md:980-995`（W2-4 段）；新增向量需补登记
- [ ] 退出门：`make build`/`test`/`test-scenarios`/`smoke`/`origin-check`/`gate-integrity`（任务书 :31-33，本调查未运行）
- [ ] 设计门：DRAFT 未批准前不改实现代码（AGENTS.md 硬门）