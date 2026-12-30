# Explorer: W2-5 Goal B 文档/死代码债务勘查

## Overview

只读勘查 `.pge/tasks/task-W2-5-ctl-retire.md` §B 点名的 7 条文档/死代码债务，给出精确 `file:line` 锚点、当前原文引用与最小改动建议（before→after）。**任务书里的三处行号已过期**：`design.md:570`（实际 `:170`）、`ORIGIN.md:532`（行号恰好仍对，但语义已迁）、`harness_test.ta:37`（行号仍对）。以下以实际代码为准。

关键事实源：`.pge/tasks/task-W2-5-ctl-retire.md:21-29`（目标 B 七条原文）、`.pge/w2-audit.md`、`.pge/eval-B3.2b.md`、`.pge/eval-W2-3.md`。

---

## 条目 1 — `docs/modules/10-acp.md` 头部职责/非职责

### 当前原文（锚点）

- `docs/modules/10-acp.md:1` 标题：`# 10 — ACP stdio 前端（JSON-RPC 2.0 / NDJSON）`
- `docs/modules/10-acp.md:5` 职责（只讲 stdio 子进程+管道，未提 UDS 主路径）：
  > **职责**：让 `ai acp` 作为 ACP agent 被外部客户端（AionUi 等）以子进程 + stdio 管道驱动：读 stdin 的 NDJSON 请求，按 JSON-RPC 2.0 路由原版 ai 已实现的 6 个方法，把 agent 事件翻成 `session/update` 推给客户端，并在 stdin EOF 时优雅退出。协议层只持有注入的 `Conn` / `Runtime`。
- `docs/modules/10-acp.md:9` 非职责首条（**核心过期表述**，任务书点名的「ctl JSONL 是兄弟前端，保持原状」）：
  > - stdio 仍是 `ai acp` 的主入口；`serve` 的 run 目录 Unix-socket ACP 见 §16（W2-3），不实现 `ai run` TUI；ctl 的 legacy loopback TCP JSONL 是兄弟前端，保持原状。
- `docs/modules/10-acp.md:10-12` 其余非职责（「不实现 ACPClient / 窄客户端 seam 见 §17」「不实现 ping/fs/*」「不做完整 schema validator」）——其中 `:10` 说「ai6 自身只使用 W2-4 的窄客户端 seam（§17）」，与 §17 已经落地一致，**不算过期**。

### 关联过期表述（同一文件，建议一并处理，但任务书 §B.1 只点名头部）

- `docs/modules/10-acp.md:63`（W2-1 小节历史范围语）：「不开 Unix socket、不做 Hub 路由/广播、不改 CLI 与 ctl」——作为「本棒范围」的历史注记可保留，但读者易误读为现状，建议加「（W2-1 当时范围，后续 W2-3~W2-4 已开）」。
- `docs/modules/10-acp.md:88`：`（D11，非 docs/design.md:570 的 acp.sock）`——**交叉引用行号已过期**，design.md 实际为 `:170`；见条目 3。
- `docs/modules/10-acp.md:208`（done 判据）：「不以实现 `plan` / `config_option_update` / Unix-socket ACP / ACPClient 为 done 条件」——UDS ACP 已实现，此句与 §16/§17 直接矛盾，建议删去「Unix-socket ACP / ACPClient」两项或改为「不以进一步扩展 ACP 方法集为 done 条件」。

### 建议最小改动（before→after）

`:9` 替换（反映 UDS 主路径 + legacy 兼容分支 + W3 语义收口）：

```diff
-- stdio 仍是 `ai acp` 的主入口；`serve` 的 run 目录 Unix-socket ACP 见 §16（W2-3），不实现 `ai run` TUI；ctl 的 legacy loopback TCP JSONL 是兄弟前端，保持原状。
+- `ai acp` 保留 stdio 入口；新 run 的 `send/watch/kill` 默认走 run 目录 `control.sock` 的 UDS ACP（§16/§17，W2-3/W2-4），stdio 与 UDS 是同一协议层下的两条 transport；旧 run / 握手失败仍走 legacy loopback TCP JSONL 的 ctl **兼容分支**，仅保留只读兼容供 W3 收口，不是并列前端；不实现 `ai run` TUI。
```

`:5` 建议小幅补全（把 transport 二元性写进职责）：把「以子进程 + stdio 管道驱动」改为「以 stdio 管道或 run 目录 `control.sock` UDS 驱动（两条 transport 共用同一 framing + Conn + Hub）」，其余不动。

`:208` 建议：删「Unix-socket ACP / ACPClient」两个 done-排除项，避免与已落地的 §16/§17 冲突。

`:88` 交叉引用同步：`docs/design.md:570` → `docs/design.md:170`（与条目 3 联动）。

---

## 条目 2 — `docs/modules/07-ctl-subagent.md`：补两条路径与 legacy 分支现状

### 当前原文（锚点）

- `docs/modules/07-ctl-subagent.md:5` 职责（**已有**两条路径的行文，但非独立成节，且 legacy 分支现状未点明「只读兼容、W3 参照」）：
  > **职责**：提供 `serve/watch/send/kill/ls` 五个命令；新 run 通过 ACP UDS 注入 prompt / 收 update / cancel，旧 run 与握手失败仍通过 legacy loopback 上的 JSONL 控制协议；管理 run registry 与 id-file。生命周期只靠控制面 + PID，不创建/杀 tmux session。
- `docs/modules/07-ctl-subagent.md:7` 非职责（已含 W3 收敛清单）：「CLI 只做 transport/握手切换与受限事件兼容映射（`--since`/`__seq`、SIGTERM fallback、状态词收敛留 W3）」。
- `docs/modules/07-ctl-subagent.md:16` 可观测边界表「输出 3」**只列 legacy ctl JSONL**，缺 ACP UDS 观测点：
  > | 输出 3 | Unix socket 上的 JSONL 消息（由 fake client 记录） | `{"id":7,"method":"prompt","params":{...}}` |
- `docs/modules/07-ctl-subagent.md:26` 契约 `RunId` 仍只有 `socket: String`，未列 `acpSocket` / `session`（D15 增补字段）。
- `docs/modules/07-ctl-subagent.md:65` 注：「本模块的目录形制（`run.json` + `events.jsonl` + `control.sock`）仍待 W3/G3.1 对齐原版」——现状已落地 control.sock，措辞可保留（说的是字段对齐）。
- `docs/modules/07-ctl-subagent.md:168` done 判据：「ACP 控制 socket（`control.sock`）见 §10」。
- `docs/modules/07-ctl-subagent.md:170-175` §10 W2-3；`docs/modules/07-ctl-subagent.md:177-193` §11 W2-4。
- `docs/modules/07-ctl-subagent.md:179`（**legacy 分支现状的关键句**，任务书点名要更新）：
  > `src/main.ta` 解析 run.json 后调用 `acpclient.route_of` 选路；`modules/ctl/kill.ta` 通过注入的 cancel 回调发 `session/cancel`，不反向依赖 ACP。legacy `send/watch/kill` 路径与 `modules/ctl/protocol.ta` 本棒不删（W2-5 才从新 run 活动链移除）。
- 文末止于 `:193`（无 §12）。

### 建议最小改动（before→after）

1. `:179` 括号内更新为现状（legacy 分支已定位）：
```diff
- legacy `send/watch/kill` 路径与 `modules/ctl/protocol.ta` 本棒不删（W2-5 才从新 run 活动链移除）。
+ legacy `send/watch/kill` 路径与 `modules/ctl/{protocol,server,client,send,kill}.ta` 在 W2-5 已从新 run 活动链移除，但**不删文件**：保留供旧 run 只读兼容（W3 的 `watch --since` 与 legacy 收口仍需参照实现）。
```

2. 文末（`:193` 之后）**新增一小节**明确两条路径，最小文本：

```markdown
## 12. W2-5：两条控制路径现状（新 run ACP / 旧 run ctl）

- **新 run 主路径**：`run.json` 有非空 `acpSocket` + `session`、pid 存活、`control.sock` 存在且 `initialize` 成功 → `send/watch/kill` 全走 ACP UDS（`session/new|load|prompt|cancel` + `session/update`）；新 run 活动链 0 条 ctl 帧。
- **旧 run 兼容分支**：缺 `session` / socket 文件、握手失败、仅 legacy `socket` 可用时 → 退回 loopback TCP JSONL ctl（`prompt`/`subscribe`/`shutdown`/`cancel`），行为与原版一致；模块保留只读。
- **legacy 分支状态**：`modules/ctl/*.ta` 不删，仅服务旧 run；完整事件收敛、`--since`、`__seq`、SIGTERM fallback、状态词收敛留 W3。
```

3. `:16` 观测边界表补一行（可选，增强可观测性）：
```markdown
| 输出 3b | UDS 上的 ACP JSON-RPC 帧（由 fake Conn 记录） | `{"jsonrpc":"2.0","method":"session/prompt",...}` |
```

---

## 条目 3 — `docs/design.md` 的 `acp.sock` → `control.sock`

### 精确锚点（任务书写的 `:570` 是过期行号）

- **实际位置：`docs/design.md:170`**（在 D8「ACP 是唯一控制协议，stdio 与 Unix socket 双 transport」内）：
  > 170: 本地 `ls/send/watch/kill` 走 Unix socket（`~/.ai/runs/<id>/acp.sock`）。
- 全仓非历史目录 `docs/ tests/ modules/ src/ Makefile` 里 `acp.sock` 只有这一处实现文档命中（另两处是「指向 design.md:570 的旧表述」的说明文字，见下）。

### 建议改动（one-token）

```diff
-  本地 `ls/send/watch/kill` 走 Unix socket（`~/.ai/runs/<id>/acp.sock`）。
+  本地 `ls/send/watch/kill` 走 Unix socket（`~/.ai/runs/<id>/control.sock`）。
```

只改 `acp.sock` → `control.sock` 一个 token，不动 D8 其它表述（符合任务书「只改这处命名」）。

### 联动的过期交叉引用（改后必须同步，否则文档互相矛盾）

- `docs/modules/10-acp.md:88`：`（D11，非 docs/design.md:570 的 acp.sock）` → 改为 `（D11，命名以 control.sock 为准）`，或直接删掉括号里的旧行号引用。
- `tests/ORIGIN.md:968`：`docs/design.md:570 的 acp.sock 是不一致文档，本棒不改` → 改为「命名已按 D11 统一为 `control.sock`（W2-5）」。这行现在是「本棒不改」的历史声明，design 改后即失效。

---

## 条目 4 — `tests/ORIGIN.md` 的 `src/acp_io.ta` → `src/transport_stdio.ta`

### 事实核验

`src/acp_io.ta:1-3` 已自述为薄兼容委托：
> `// src/acp_io.ta — W2-1：旧 ACP stdio 入口，保留为薄适配（先加后删）。`
> `// 真正的分帧与 stdio 连接实现分别在 modules/transport/framing 与 src/transport_stdio；`
> `// 本文件只为既有调用点保留同名函数/类型，不复制任何 framing 或 fd 逻辑。`

`src/transport_stdio.ta:1-2`：
> `// src/transport_stdio.ta — W2-1：stdio 连接实现（fd 0 读 / fd 1 写 / fd 2 日志）。`
> `// 唯一保留 fd 操作的 ACP 适配层；分帧委托 modules/transport/framing，Conn 形状来自 modules/transport/conn。`

故「fd 0/1 适配位置」事实已迁至 `src/transport_stdio.ta`。

### `tests/ORIGIN.md` 全部 5 处 `acp_io.ta`（行号经核对）

| 行 | 原文摘录 | 性质 | 建议 |
|---|---|---|---|
| **532** | `…一行一条JSON-RPC 2.0；ai6 的fd 0/1 适配只在`src/acp_io.ta` ‖` | **任务书点名的债务**（eval-W2-1 R1 亦点名「ORIGIN:532 文档债务（fd 0/1 适配位置已迁）留 W2-5」） | **必改**，见下 diff |
| 823 | `` `src/acp_io.ta:3`（fd 1 只写协议 NDJSON） ``（向量 `e2e/stdout-ndjson-only` 的来源列） | 行号 3 现在指向「不复制任何 fd 逻辑」，与断言不符 → 事实性过期 | 建议改锚点为 `src/transport_stdio.ta:1-2,96-98` |
| 852 | `` `src/acp_io.ta:3` fd 1 只写协议 NDJSON；`modules/ctl/serve.ta#start_after_input` … ``（向量 `e1/port-occupation-stderr`） | 同上 | 同 823 |
| 948 | `` 原 `src/acp_io.ta:18-35`；`/tmp/W2-1-baseline-bytes.txt` ``（向量 `transport/framing-split-fake-conn`） | **显式「原」= W2-1 当时的历史位置**，是来源锚点 | 保留（历史引用），可选补「现见 transport_stdio.ta」 |
| 949 | `` 原 `src/acp_io.ta:53-55`；`/tmp/W2-1-baseline-tail.txt` ``（向量 `transport/framing-tail-eof`） | 同上 | 保留 |

### 建议最小改动（`:532`，before→after）

```diff
-| `acp/ndjson-frame` | 原项目实测| `pkg/protocol/acp.go:206-229` 读循环、`:814-824` `writeMessage`；`pkg/transport/stdio.go:27-29,47-56`（4MB/16MB 行缓冲、mutex 写、追加`\n`）；`docs/rpc-protocol.md` Framing；枚举见`.pge/explore/acp-tests.md` 测试2/4 | `trim:trailing` | `tests/acp_test.ta` | 一行一条JSON-RPC 2.0；ai6 的fd 0/1 适配只在`src/acp_io.ta` |
+| `acp/ndjson-frame` | 原项目实测| `pkg/protocol/acp.go:206-229` 读循环、`:814-824` `writeMessage`；`pkg/transport/stdio.go:27-29,47-56`（4MB/16MB 行缓冲、mutex 写、追加`\n`）；`docs/rpc-protocol.md` Framing；枚举见`.pge/explore/acp-tests.md` 测试2/4 | `trim:trailing` | `tests/acp_test.ta` | 一行一条JSON-RPC 2.0；ai6 的 fd 0/1 适配在 `src/transport_stdio.ta`（`src/acp_io.ta` 仅为薄兼容委托） |
```

注意：`make origin-check` 校验的是向量 ID/来源结构，不校验来源文本里的文件路径；改后建议仍跑 `make origin-check` 确认无结构破坏。

---

## 条目 5 — `TIMEOUT` 前置条件（GNU timeout / Homebrew gtimeout）

### 关键发现：**该前置条件已写在「对应测试文档」里，债务可能已实际清偿**

- 全仓**没有根目录 `README.md`**（只有 `docs/modules/README.md`、`tests/vectors/README.md`、`tests/e2e/README.md` 等子目录 README）。
- 对应测试文档 `docs/modules/09-test-harness.md:120` **已存在**完整的前置条件说明（原文）：
  > **watchdog 前置条件（B3.2b）**：GNU `timeout` 或 Homebrew `gtimeout` 必须有一个在 `PATH` 中。Makefile 自动探测（`TIMEOUT ?= $(shell command -v timeout || command -v gtimeout)`），可用 `make TIMEOUT=/path/to/timeout` 覆盖；两者都缺时四个 watchdog 门先打印 `FAIL - test watchdog: neither timeout nor gtimeout found` 再非零退出，不会以 shell 127 静默失败。macOS 默认 `/usr/bin:/bin` 没有 `timeout`，需要把 Homebrew bin 目录加入 PATH 或显式指定 `TIMEOUT`。
- 紧邻的 `docs/modules/09-test-harness.md:118` 描述 watchdog 机制（`AI6_TEST_TIMEOUT` 默认 120s，`timeout` 返回 124/137 → `FAIL - <file>: wall-clock timeout`）。
- Makefile 实现层面已对齐：`Makefile:13-18`（`AI6_TEST_TIMEOUT ?= 120`、`TIMEOUT ?= $(shell command -v timeout || command -v gtimeout)`）、`Makefile:52-55/76-79/98-101/149-151`（缺则显式 `FAIL - test watchdog: neither timeout nor gtimeout found` 并 `exit 1`）。`.pge/eval-B3.2b.md:14` 亦确认「watchdog 缺失 GNU timeout 时的静默 127 已变成显式非零诊断」。

### 建议（二选一，优先 A）

**A（推荐，最小）**：确认 `docs/modules/09-test-harness.md:120` 即为任务书「对应测试文档」的落点，**不必再新增**；在报告里给「改前→改后」摘录时可注明「本条债务已在 09-test-harness.md:120 清偿，W2-5 不重复添加」，仅在确需面向 README 读者时做 B。

**B（若坚持要有 README 入口）**：因无根 README，最贴近的是模块索引 `docs/modules/README.md`（当前 `:5-17` 为「阅读约定」、`:35-42` 为「验证层级映射」，均无前置条件）。建议在 `docs/modules/README.md:17` 后新增：

```markdown
## 测试前置条件（watchdog）
`make test` / `make test-module` / `make test-scenarios` / `make test-corpus` 的 wall-clock watchdog 依赖 GNU `timeout`（macOS 可用 Homebrew `gtimeout`）在 `PATH` 中；两者都缺时门禁先打印 `FAIL - test watchdog: neither timeout nor gtimeout found` 并非零退出（不会以 shell 127 静默通过）。可用 `make TIMEOUT=/path/to/timeout` 覆盖。详见 `09-test-harness.md`「watchdog 前置条件（B3.2b）」。
```

（`.pge/progress.md:375` 的待办「TIMEOUT 前置条件写进 README」即指此；但按「对应测试文档」口径，`:120` 已满足。）

---

## 条目 6 — `wait_call_expected` 改名 `wait_call_xfail` + 使用范围注释

### 全部命中（全仓，除 `.git`；已 grep 验证）

**实现/测试/文档（需改，共 6 行）：**

| 文件:行 | 角色 | 原文摘录 |
|---|---|---|
| `tests/harness.ta:118` | 共用实现注释 | `// wait_call_with_fail: wait_call / wait_call_expected 的共用实现；只有超时出口不同。` |
| `tests/harness.ta:138-139` | 定义注释 | `// wait_call_expected: 与 wait_call 完全相同的 token 过滤语义，只把超时出口换成` / `// wait_fail_expected，供断言「第一次必然超时」的向量使用。` |
| `tests/harness.ta:140` | **定义** | `pub fn wait_call_expected(what, ms, peer, last, sentinel, call) -> Bounded {` |
| `tests/harness_test.ta:37` | **唯一调用点** | `    let first = harness.wait_call_expected("harness/wait-call late first", 10,` |
| `docs/modules/09-test-harness.md:114` | 文档说明（长行） | `…「预期必然超时」的负例向量用 `harness.wait_call_expected`，四字段与 `Bounded(sentinel, 1)` 相同，但打印 `EXPECTED-TIMEOUT`…` |

（另有 `tests/harness.ta:103-105` 的 `wait_fail_expected` 注释：语义相同但**不在任务书改名范围**，保留即可；`.pge/eval-B3.2b.md:21,31` 仅为历史记录。）

**`.pge/` 历史文件（共 8 行，建议原样保留，不动）：**
- `.pge/tasks/task-W2-5-ctl-retire.md:27`（任务书原文，本条即出自此）
- `.pge/progress.md:374,375,390`（eval/orchestrator 历史记录）
- `.pge/eval-B3.2b.md:14,21,33,93`（B3.2b 评审原文，其中 `:93` 是提出改名的建议本身）

理由：这些是**历史决策/评审记录**，引用旧名是事实陈述；任务书 `:27` 明确写了「`grep` 旧名 0 命中（**除非文档里明确写「原名 X」**）」，`.pge/` 记录符合例外。**因此「grep 旧名 0 命中」的门必须限定范围**：`grep -rn wait_call_expected tests/ docs/ modules/ src/` 应为 0；全仓 grep 会因 `.pge/` 历史文件残留命中，属预期。

### 命名依据

`.pge/eval-B3.2b.md:93` 与 `.pge/progress.md:374` 都明确建议改名 **`wait_call_xfail`**（「预期必然超时」= xfail 负例向量）。风险原因（`.pge/eval-B3.2b.md:33`）：它返回 `Bounded(sentinel,1)` 却只打印 `EXPECTED-TIMEOUT` 而不打印字面 `FAIL -`，误用会让 gate-integrity 的零 `FAIL -` 不变量失去信号。

### 建议最小改动（before→after）

`tests/harness.ta:118`：
```diff
-// wait_call_with_fail: wait_call / wait_call_expected 的共用实现；只有超时出口不同。
+// wait_call_with_fail: wait_call / wait_call_xfail 的共用实现；只有超时出口不同。
```

`tests/harness.ta:138-140`（定义 + **精确使用范围注释**）：
```diff
-// wait_call_expected: 与 wait_call 完全相同的 token 过滤语义，只把超时出口换成
-// wait_fail_expected，供断言「第一次必然超时」的向量使用。
-pub fn wait_call_expected(what, ms, peer, last, sentinel, call) -> Bounded {
+// wait_call_xfail: 与 wait_call 完全相同的 token 过滤语义，只把超时出口换成
+// wait_fail_expected（打印 EXPECTED-TIMEOUT 而非字面 FAIL -）。
+// 使用范围：仅限「预期必然超时」的负例向量（xfail），且调用方必须显式断言
+// harness.failed(b)==1；禁止用于任何真实等待点——误用会让 gate-integrity 的
+// 「FAIL - 必须为 0」不变量失去信号，把真实超时伪装成 GREEN。
+pub fn wait_call_xfail(what, ms, peer, last, sentinel, call) -> Bounded {
```

`tests/harness_test.ta:37`：
```diff
-    let first = harness.wait_call_expected("harness/wait-call late first", 10,
+    let first = harness.wait_call_xfail("harness/wait-call late first", 10,
```

`docs/modules/09-test-harness.md:114`：把 `harness.wait_call_expected` 改为 `harness.wait_call_xfail`，并把说明补成「仅用于预期超时的负例向量，必须显式断言 `failed==1`」（与注释同口径）。

**不改断言期望值**（`:43-45` 的 `failed(first)==1` / `value(second)==202` 等保持原样），符合任务书约束。

---

## 条目 7 — `modules/transport/unix.ta` 的 `StopAccept` 死消息

### 代码证据（已逐行核验）

1. **类型声明**：`modules/transport/unix.ta:21`
   > `type StopAccept { StopAccept }`
2. **唯一发送点**：`modules/transport/unix.ta:201-209`（`close()`）
   ```
   201 pub fn close(s) {
   202   match s {
   203     Server(_, path, closer, acceptor) -> {
   204       let _ = send(acceptor, StopAccept)
   205       let code = close_fd(closer)
   206       let _ = file.remove(path)
   207       code
   208     }
   209   }
   ```
3. **acceptor 侧完全不接收**：`modules/transport/unix.ta:160-176` 的 `accept_loop(fd, h)` 直接调用 `net.accept(fd)` 并按结果递归；函数体内**没有任何 `receive`**（唯一含「receive」字样的是 `:161` 的注释），因此永不匹配 `StopAccept`。注释本身已写明停止机制：
   > `161 // net.accept 会在无连接时让 VM 挂起本 actor 等 fd；不能套 receive 等消息，`
   > `162 // 否则连接到达时没人调用 accept。停止由 close(fd) 唤醒 accept 返回 -1 完成。`
4. `acceptor` 由 `listen()` 在 `modules/transport/unix.ta:187` spawn；`Server` 在 `:16-18` 持有其 Pid。全仓 `StopAccept` 仅出现在 `:21`、`:204`（加 `.pge/` 历史记录），无第三处消费。

**结论（证明完毕）**：`StopAccept` 是「发了没人收」的死消息，只堆积在 acceptor 邮箱；真正停止靠 `:205` 的 `close_fd(closer)` → `net.close(fd)` 唤醒 `net.accept` 返回 `-1`（`:173 -> 0`）。`.pge/eval-W2-3.md:91,186` 也独立得出同一结论（「已成为死消息……仅堆积在 acceptor 邮箱，W1/W4 未观察到行为影响」）。

### 建议：删除（不是接上）

理由：接上会让 `accept_loop` 必须 `receive`，与 `:161-162` 的设计约束（不能套 receive，否则连接到达时无人 accept）直接冲突；删除声明与发送点是零行为影响的最小解。

```diff
 type CloseNow { CloseNow(reply : Pid) }
-type StopAccept { StopAccept }
 
...
 pub fn close(s) {
   match s {
     Server(_, path, closer, acceptor) -> {
-      let _ = send(acceptor, StopAccept)
       let code = close_fd(closer)
```
注意：删除 `:204` 后 `Server` 解构中的 `acceptor` 绑定在 `close()` 里将变成未使用变量——需一并改为 `Server(_, path, closer, _)`（否则 TinyActor 可能报未使用绑定；这是唯一的多余改动点）。`Server` 类型字段本身保留（`.pge/w2-4-investigation.md:129` 说明 acceptor 字段仍是 spawner 持有的句柄）。

### 可证明「删除后行为不变」的现有测试（无需新增断言）

全部在 `tests/acp_socket_test.ta`（门：`make test-module M=acp_socket` 与全量 `make test`）：

- `tests/acp_socket_test.ta:199-221` `case_close_removes()`：直接 `unix.close(s)`（`:209`）后断言 socket 文件已移除（`:216` `expect_bool("close: socket file removed", gone, true)`）+ 向量 ID。这是 `close()` 路径的最直接证据——删 `send(StopAccept)` 后本测试必须仍 PASS。
- `tests/acp_socket_test.ta:142-168` `case_live()`：第二个 listen 得 `in_use`（`:156-161`），两次 `unix.close`（`:159,163`）后无残留；覆盖 close 与 stale/live 交互。
- `tests/acp_socket_test.ta:113-140` `case_stale()`：close 后重新 listen 自动清理 stale socket（`:131` close）。
- `tests/acp_socket_test.ta:170-197` `case_accept_eof()`：立即 EOF 连接后**后续客户端仍能收到行**（`:186-190`），最后 `unix.close(s)`（`:192`）——证明 acceptor 循环靠 `net.accept` 正常推进，与 StopAccept 无关。
- `tests/acp_client_test.ta:143`：`unix.close(s)` 在 ACP client bounded-wait 用例里再次走同一路径。
- 向量来源：`tests/vectors/unix/close-removes-socket.json`、`stale-rebind.json`、`live-in-use.json`、`accept-eof-harmless.json`；decision 锚点 `tests/ORIGIN.md:968`（transport/unix-control-path）。
- L3 兜底：`make smoke` / `make smoke-real` 的 `ai kill` 路径（shutdown→wait_stop→close→socket 移除）若删除后仍绿，一并佐证。

判据（写入报告）：删除前后分别跑 `make test-module M=acp_socket`、`make test`，exit 均 0 且 `acp_socket: PASS`；可选变异对照——在 `accept_loop` 人为加一个 `receive` 包裹会破坏 `case_accept_eof`（连接到达无人 accept），反证「不接上」是正确选择。

---

## 跨条目 Gotchas

1. **过期行号**：任务书的 `design.md:570` 实际是 `:170`；改 10-acp.md:88 与 ORIGIN.md:968 的交叉引用，否则「570」继续误导。
2. **ORIGIN.md 多处 acp_io.ta**：只有 `:532` 是任务点名必改；`:823/:852` 是事实性过期锚点（建议改），`:948/:949` 显式写「原」属历史来源（保留）。别一刀切全替换。
3. **TIMEOUT 债务可能已清偿**：`09-test-harness.md:120` 已完整覆盖；无根 README，别为凑「README」新建冗余文件——优先在报告里声明已满足。
4. **改名 grep 门的范围**：`wait_call_expected` 在 `.pge/`（8 行）历史记录里必须保留；「0 命中」只能限 `tests/ docs/ modules/ src/`。`harness_test.ta` 断言期望值不可动。
5. **StopAccept 删除的多余绑定**：`close()` 解构里的 `acceptor` 会变成未使用，需改 `_`；这是任务书未明说但必须做的一步。`accept_loop` 的停止不能被「接上 receive」，会破坏连接到达的及时性。

---

## Completeness Checklist

### 目标 B 七条（本报告的覆盖）
- [x] B.1 10-acp.md 头部职责/非职责（条目 1，含 :5/:9/:63/:88/:208）
- [x] B.2 07-ctl-subagent.md 两条路径 + legacy 分支现状（条目 2，:5/:7/:16/:179 + 新增 §12）
- [x] B.3 design.md `acp.sock`→`control.sock`（条目 3，实际 :170 + 交叉引用 :88/:968）
- [x] B.4 ORIGIN.md fd 适配位置（条目 4，:532 必改 + :823/:852 建议 + :948/:949 保留）
- [x] B.5 README/测试文档 TIMEOUT 前置条件（条目 5，09-test-harness.md:120 已存在 + 可选 docs/modules/README.md）
- [x] B.6 `wait_call_expected`→`wait_call_xfail`（条目 6，6 处实现/测试/文档 + 8 处 .pge 历史保留）
- [x] B.7 unix.ta `StopAccept` 死消息（条目 7，:21/:204 删除 + :161-162 停止机制证明 + 现有向量列证）

### 相关但未纳入改动范围（设计/下游决策，供 planner 判度）
- [ ] 10-acp.md:208 done 判据与 §16/§17 矛盾（条目 1 建议一并改，任务书未点名）
- [ ] 07-ctl-subagent.md:26 契约 `RunId` 未含 `acpSocket`/`session`（D15 字段对齐属 W3，本棒不动）
- [ ] W3 语义收敛项：`send --wait` 等待语义、`watch --since`、`__seq`、SIGTERM fallback、完整事件词表、G3.1 run.json 字段对齐（任务书明确禁止本棒做）
- [ ] 目标 A（新 run 0 条 ctl 帧抓帧）与目标 C（六门 + 真实 smoke）——本勘查任务不涉及，交由实现 agent

### 约束对齐
- [ ] 不改断言期望值（条目 6 明确 `harness_test.ta:43-45` 不动）
- [ ] 不改 `tests/harness.ta#finish`（本勘查未涉及）
- [ ] 文档类改动需在 W2-5 报告给「改前→改后」摘录（本报告已提供全部 diff 片段）
- [ ] 审计/只读纪律：本勘查未修改任何 `docs/design.md`、`docs/modules/*.md`、实现文件或向量，仅写本独立报告文件 `explorer/w2-5-doc-debt.md`