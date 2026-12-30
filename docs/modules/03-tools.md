# 03 — tools（工具契约层）

## 1. 职责 / 非职责

**职责**：维护工具注册表和 JSON Schema；按 role 白名单过滤；限制并发；调用系统命令执行；对 `bash` 危险命令做执行前阻断；归一输出（退出码、stderr、截断）；对 `bash` 执行结果做危险命令警告（AfterTool）。

**非职责**：不决定何时调用工具（agent 负责）；不解释工具结果语义；不解析 LLM 流；不写 session/trace（只返回事件给调用方）。

## 2. 可观测边界（黑盒视角）

| 观测点 | 形式 | 例子 |
|---|---|---|
| 输入 | `name + args_json + ExecCtx` | `bash`, `{"command":"printf hi"}` |
| 返回值 | `ToolResult{id, ok, output}` | `ok:true, output:"hi"` |
| 外部副作用 | 子进程调用（由注入的 `proc` 记录）+ 临时目录文件变化 | `["/bin/sh","-c","printf hi"]` |
| 事件 | 开始/结束事件发回 caller | `ToolStart(id,name,args)`, `ToolEnd(result)` |
| 错误输出 | `ok:false` + 人类可读原因（不抛异常） | `unknown tool: nope` |
| 不依赖 | llm / agent / context / session / ctl | — |

**关键**：测试只通过 `ToolResult`、**记录到的子进程调用**和**临时目录文件树**判定。不读工具内部实现。

## 3. 契约

```ta
type ToolSpec = {name: String, description: String, schema: Json}
type ExecCtx = {cwd: String, timeoutSec: Int, maxChars: Int, roleTools: List(String)}
type ToolResult = {id: String, ok: Bool, output: String}
type ProcCall = {argv: List(String), stdin: String, cwd: String}
type Proc = {run(c: ProcCall) -> {code: Int, stdout: String, stderr: String}}

fn register(name: String, spec: ToolSpec, run: fn(Json,ExecCtx,Proc)->ToolResult) -> Unit
fn specs() -> List(ToolSpec)
fn execute(name: String, args_json: String, ctx: ExecCtx, deps: Proc) -> ToolResult
fn check_guard(tool_name: String, output: String) -> Bool  // true = 命中危险模式，追加警告
fn truncate(s: String, maxChars: Int) -> String
```

**不变量**：
- `execute` 永不抛异常；所有失败都变成 `ok:false`。
- 同一 `args_json` + 同一临时目录状态 → 同样的 `ToolResult` 和同样的 `ProcCall`（时间戳归一后）。
- `specs()` 的返回顺序按工具名排序，保证 prompt 构造可复现。

## 4. 状态归属与并发

- 注册表是启动时构造的不可变值；`execute` 通过 `ExecCtx` 拿配置。
- 并发上限由一个**单 owner actor**（semaphore actor）持有计数；调用方 send `Acquire/Release`。测试注入一个记录 actor，可观察 acquire/release 次数与峰值。
- 子进程由 `process.run` 启动；每个工具有自己的超时；工具本身不持有跨调用状态（workspace 状态由 `ctl` 层传入 `cwd`）。

## 5. 工具参数（与原版对齐）

| 工具 | 必填参数 | 可选参数 | 实现路径 |
|---|---|---|---|
| `bash` | `command` | `timeout`（秒，默认 120，0=无限，上限 14400） | `/bin/sh -c <command>` |
| `read` | `path` | `offset`（1-indexed）、`limit`（默认 4000） | `file.read` + 行切分 |
| `write` | `path`, `content` | — | `file.write` |
| `edit` | `path`, `oldText`, `newText` | — | 精确匹配，多处匹配时拒绝并列出位置 |
| `multi_edit` | `path`, `edits[{oldText,newText}]` | — | 顺序执行，前一步失败即整体失败 |
| `grep` | `pattern` | `path`, `filePattern`, `ignoreCase`, `literal`, `context`, `limit` | `rg` 调用 + 输出归一 |
| `find_skill` | — | `query`, `load`, `name` | 读 config 的 skill 索引（只读） |
| `change_workspace` | `path` | — | 只返回新 cwd，由 ctl 层持有 |

## 6. 行为规则

- **R3.16（默认托管）** 角色同时允许 `bash`、`task_wait` 和 `task_kill` 时，使用当前 turn 会话 ID 和原始 WAL 调用 ID；独立 worker 认领后，先持久化前台终态或交接，再返回结果，禁止重跑。标准 `make build` 同时生成 worker 映像，`bin/ai` 使用同一个 `tavm`。前台最多等待 120 秒；省略 `timeout` 的硬截止为 14400 秒，显式正值为硬截止（上限 14400 秒），`0` 为无限，硬截止不晚于前台预算时不交接。缺控制权限时保留直接前台执行。`task_wait` 查询或等待本会话任务，`task_kill` 请求取消；空 `cursor` 等同未提供，非空仅用于 `ids=[]`、`timeout=0` 的分页快照。前台硬截止终止后，结果包含已终止任务的 ID，不把它描述成交接。已交接的终态可自动投递给当前会话；ACP 客户端需协商才能收到独立唤醒终态。
- **R3.15（托管预览）** 启动前区分省略 timeout 与显式零：前台预算最多 120 秒；省略时硬截止 14400 秒、显式零无截止，正整数上限 14400 秒。非法值拒绝启动。默认直接执行仍遵循 R3.1。
- **R3.1** `bash`：shell 固定 `/bin/sh`，不是 bash；`timeout` 单位是秒；超时硬杀进程组并返回部分 stdout + 超时说明。
- **R3.2** `bash` 执行完毕后做 AfterTool 守卫（与原版 `destructive_guard.go` 一致）：扫描 output 的 text 内容，命中 `rm -rf` / `rm -fr` / `rm -r` / `kill -9` / `mkfs` / `dd if=` / fork-bomb 模式时，在原文后追加 `\n\n⚠️ WARNING: Destructive command detected in output. Please verify before proceeding.`，原内容与退出码保持不变；不阻止执行。
- **R3.3** 路径解析：`~` 前缀展开为 HOME；相对路径相对 `ExecCtx.cwd`；解析后必须仍在允许根目录内，否则拒绝。
- **R3.4** 输出截断：stdout 与 stderr 合并后按 `maxChars` 截断；截断时在末尾追加原版标记 `…N tokens truncated…`（N 为按 4 chars/token 估算的省略 token 数）；截断点回退到合法 UTF-8 边界，不得把多字节字符切成两半（锚点：原版 splitString 按 rune 迭代保证 boundary safety）。
- **R3.5** 退出码语义（ok 修正，2026-11-26 E2E 实跑发现）：bash 非零退出与超时都是 `ok:true`（工具本身执行成功），退出码/超时说明作为正文；`ok:false` 仅限工具层失败（参数校验、队列满、路径沙箱）。锚点：原版 `pkg/tools/bash.go:498/483` 超时与非零退出均返回 `(content, nil)`，`tool_exec.go:258` 仅 `outcome.err != nil` 才 `IsError` → ACP `tool_call_update` status=completed。output 含 exit code 与 stderr 摘要（最多 500 字符）不变。
- **R3.6** 并发：最多 `concurrency.maxConcurrentTools`（实测默认 5，旧 Go 默认 10，本实现以现有 config 为准）；排队超过 `queueTimeout`（60s）返回 `ok:false` + `tool queue full`。
- **R3.7** `read` 的 `offset/limit` 越界时返回可用范围，不报错；文件不存在 → `ok:false`。
- **R3.8** `edit` 的 `oldText` 在文件中出现多次时拒绝，并列出所有匹配行号；为空时拒绝。
- **R3.9** `grep` 把参数翻译成 `rg` 参数；`literal=true` 时用 `rg -F`；输出归一为 `path:line:text` 行，并按 `limit` 截断。
- **R3.10** `find_skill` 只从 config 提供的 skill 列表匹配（query 分词后对 name/description/aliases/keywords/useWhen/categories 做不区分大小写子串匹配），`load=true` 时返回 SKILL.md 全文。
- **R3.11** 未知工具名 → `ok:false`，output 以 `unknown tool:` 开头；不启动子进程。

## 7. 验证

| 向量 ID | 输入 | 期望可观察结果 |
|---|---|---|
| `tools/bash/ok` | `{"command":"printf hello"}` | `ok:true, output:"hello"`；ProcCall.argv=`/bin/sh -c printf hello` |
| `tools/bash/nonzero` | `{"command":"exit 7"}` | `ok:false`，output 含 `exit code 7` 与 stderr 摘要 |
| `tools/bash/timeout` | `{"command":"sleep 10","timeout":1}` | `ok:false`，output 含 `timeout`；记录到 kill |
| `tools/bash/guard` | `{"command":"printf 'rm -rf /tmp/x'"}` | 子进程照常执行（`ProcCall` 有 1 条）；output 含原文本 + `⚠️ WARNING: Destructive command detected in output.`；退出码仍决定 ok |
| `tools/bash/kill-guard-block` | `tmux kill-server` 的 6 种形式（含 `\|\| true`、注释前缀、分号、`&&`、tab） | 每条 `ok:true`、output 与原版逐字一致；`ProcCall` 为 0 条 |
| `tools/bash/kill-guard-allow` | `xtmux kill-server; tmux kill-session -t gen-001; tmux list-sessions; grep -r 'kill-server' file.txt` | 不阻断；恰好 1 条 `ProcCall`，argv 逐字等于该命令 |
| `tools/read/range` | 10 行文件，offset=3 limit=2 | output 恰为第 3–4 行 |
| `tools/write-then-read` | write `a` → read | 临时目录文件内容为 `a` |
| `tools/edit/ambiguous` | oldText 出现两次 | `ok:false`，output 含两个行号；文件未改 |
| `tools/edit/multiedit-atomic` | 第 2 步失败 | 文件保持原样 |
| `tools/grep/literal` | pattern=`a.b`, literal=true | ProcCall 含 `rg -F`；输出行格式正确 |
| `tools/output/truncate` | 20000 字符输出，maxChars=10000 | output 长度≈10000 + 截断说明，含正确省略数 |
| `tools/concurrency/peak` | 10 个 bash 同时执行，上限 5 | 记录 actor 的峰值并发=5，10 个结果齐全 |
| `tools/concurrency/queue-timeout` | 占满 slot 后第 6 个等待 | `ok:false` 含 `tool queue full` |
| `tools/path/escape` | `path="../../etc/passwd"` | `ok:false`，无文件读调用 |
| `tools/unknown` | name=`nope` | `ok:false`，`unknown tool:`；ProcCall 为空 |
| `tools/find-skill/query-load` | 索引 2 个 skill，query=`tmux`, load=true | 返回匹配 skill 的 SKILL.md 全文；无子进程 |
| `tools/find-skill/search-output` | 索引 7 个 skill，6 个含 `terminal` 关键词，1 个无 path | 排序后限 5 条；每条 `- name: desc` + `Path:` 行；无 path 打 `(from index ...)`；尾部提示 `Use find_skill with name=<skill_name> and load=true ...` |
| `tools/specs-sorted` | 调用 `specs()` | 名字按字典序，schema 与向量一致 |

运行：`make test-module M=tools`。所有测试用假 `Proc` 和临时目录，不调用真实 shell（除 `bash/ok` 用 `/bin/sh` 的受控快照）。

### 规则 → 向量覆盖

| 规则 | 向量 |
|---|---|
| R3.1 | `tools/bash/ok`, `tools/bash/timeout`, `tools/bash/nonzero` |
| R3.2 | `tools/bash/guard` |
| R3.3 | `tools/path/escape` |
| R3.4 | `tools/output/truncate` |
| R3.5 | `tools/bash/nonzero` |
| R3.6 | `tools/concurrency/peak`, `tools/concurrency/queue-timeout` |
| R3.7 | `tools/read/range` |
| R3.8 | `tools/edit/ambiguous`, `tools/edit/multiedit-atomic` |
| R3.9 | `tools/grep/literal` |
| R3.10 | `tools/find-skill/rank`, `tools/find-skill/skill-index`, `tools/find-skill/index-missing`（休眠向量 `query-load`/`search-output` 的字典序期望已被 rank 取代，见 ORIGIN） |
| R3.11 | `tools/unknown`, `tools/specs-sorted` |
| R3.14 | `tools/bash/kill-guard-block`, `tools/bash/kill-guard-allow` |

- **R3.12** `find_skill` 搜索模式输出与原版对齐：每条 `- <name>: <desc>`，有 path 追加 `  Path: <path>` 行，无 path 打 `  (from index — skill may not be currently loaded)`；排序与原版同为双层 relevance rank（旧的「名字字典序」偏离已撤销）：Phase1 对已加载 skill 做 exact=0 / desc 全 token=5 / name 全 token=6 直配，命中者登记 direct 名单、Phase2 不再重排名；Phase2 对未直配条目按 `$HOME/.ai/skill-index.json` 的 aliases=1 / keywords=2 / categories=3 / use_when=4 做 OR 单 token 匹配，index 独有条目以无 path 形式返回且不记 usage；index 在 search 分支经注入 Fs 惰性读一次，读失败 / 坏 JSON 静默降级为无 index（原版在构造时读一次，机制偏离登记于 ORIGIN）；排序后限 5 条，末尾附提示行 `Use find_skill with name=<skill_name> and load=true to read the full skill.`（缺此提示会让模型拿不到加载入口，转向翻文件系统，真实验证见 AionUi 接入 session）。锚点：原版 `pkg/tools/find_skill.go:44-49,175-287,384-402`。
- **R3.13** 参数校验错误文案与原版逐字对齐（2026-11-26 E2E 实跑发现：ai6 自拟 `read: missing string parameter 'path'` 类文案，模型误用参数时收到与原版不同的报错）：read/change_workspace `invalid path argument`（read.go:104 / change_workspace.go:50）、grep `invalid pattern argument`（grep.go:76）、bash `invalid command argument`（bash.go:117-119）、write `invalid arguments`（write.go:55）、edit `path/oldText/newText must be a string`（edit.go:61/66/74）；find_skill `query parameter is required` 已对齐。（ai6 曾有自有 `find` 工具，2026-12-06 移除：原版无同名工具，文件名查找用 bash 即可。）
- **R3.14** `bash` 执行前按原版正则 `\btmux\s+kill-server\b` 阻断 `tmux kill-server`（含 `|| true`、注释前缀、分号/`&&` 拼接等绕过形式；`xtmux` / `kill-session` / `kill-server` 文本提及不命中）：返回 `ok:true` 与原版逐字一致的安全提示文本，**不调用 `Proc`**。这是包在 `exec.ta` 内的执行前硬阻断，与 R3.2 的 AfterTool 输出警告相互独立（后者仍照常执行命令）。锚点：原版 `pkg/tools/bash.go:136-149`、`:704-707`，变体取自 `pkg/tools/bash_timeout_test.go:167-187`。

## 8. 与原版的锚点

- `pkg/tools/registry.go`：`Registry{Register, All}`。
- `pkg/tools/bash.go`：`Name/Description/Parameters`，shell=/bin/sh，timeout 单位秒；`:136-149`、`:704-707` 的 `tmux kill-server` 执行前阻断与提示文案。
- `pkg/tools/read.go`, `write.go`, `edit.go`, `multiedit.go`, `grep.go`, `find_skill.go`, `change_workspace.go`：参数名与 required 列表（2026-11-21 读取源码）。
- `pkg/middlewares/destructive_guard.go`：受保护模式列表与 AfterTool 追加警告语义（ai6 按原版对齐）。
- `pkg/agent/executor.go`：并发默认 10 / 排队 60s（本实现以 config 的 5 为准，差异记录在 ORIGIN）。
- `pkg/truncate/truncate.go`：输出截断语义。

## 9. 模块 done 判据

`tests/vectors/tools/**` 全部向量 PASS；`execute` 的返回值和 ProcCall 都可被假 Proc 完整观察；没有任何工具 import llm/agent/session/ctl。