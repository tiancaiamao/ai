STATUS: SUCCESS

# 测试面发散：CLI 命令与用户可见输入输出（只规划，不实现）

调研对象：
- 原版锚点：`/Users/genius/project/ai`（cmd/ai/main.go、subcommand/*、pkg/app/render.go）
- ai6 现状：`src/main.ta`（已实现 serve / watch / send / kill / ls / acp / --help / unknown 分发），
  `tests/e2e/run_cases.py + cases/*.json`（serve→send --wait→NDJSON→oracle）
- ai6 范围依据：`docs/design.md`（无 TUI、不做 run；CLI 只提供 serve/watch/send/kill/ls 等；
  acp 已升为 P0 Feature 9）

优先级约定：
- **P0** = ai6 已实现面（serve/watch/send/kill/ls/acp）的主干行为，e2e 可直接落地
- **P1** = ai6 已实现面的错误路径 / 边界 / 退出码契约
- **P2** = 原版有、ai6 本轮明确不做（models/history/run/斜杠命令大部队）——先记录覆盖面，
  实现与否属范围决策，不在本批 case 内

通用不变量（所有 case 强制，写进跑器而非单 case，见 tests/e2e/README.md）：
NDJSON 可解析、每 prompt 恰一个 `TurnEnd(reason=done)`、工具错误白名单、
WAL 非空 UTF-8、结束后 run 非 running、清理 runs/sessions 目录。

---

## 0. 顶层分发（无参数 / help / unknown）

| 项 | 内容 |
|---|---|
| 输入面 | ① 无参数；② `-h` / `--help` / `help`；③ 未知子命令（含拼写错、空串）；④ `acp`/`models` 等在 ai6 的存在性 |
| 可观察输出 | 原版：无参 → usage 到 **stderr** + exit 1（main.go:17-19）；help → usage + exit 0（main.go:23-24）；未知 → `ai: unknown command %q\n\n` + usage + exit 1（main.go:52-55）。ai6：usage 到 stdout + exit 0；unknown → `ai: unknown command: <name>` + exit 2（src/main.ta real_unknown/usage） |
| case 建议 | c1: `bin/ai --help` → exit 0，stdout 含 `commands: serve, watch, send, kill, ls, acp`；c2: `bin/ai bogus-cmd` → exit≠0，stdout/stderr 含 `unknown command`；c3: 无参数 → exit≠0 且有 usage 文本（**先定夺 ai6 的 stderr/exit 对齐策略**，写入 tests/ORIGIN.md） |
| 原版锚点 | cmd/ai/main.go:16-55；cmd/ai/usage.go:6-101 |
| 原版测试 | 无直接 main_test.go（分发薄）；ai6 已有 tests/cli_test.ta（L1 路由向量） |
| 优先级 | **P0**（c1/c2），P1（c3 对齐决策） |

---

## 1. `ai serve`（ai6：后台 daemon）

| 项 | 内容 |
|---|---|
| 输入面 | `--session` `--system-prompt`(含 `@file` 语法) `--max-turns` `--timeout` `--http` `--input` `--input-file` `--name` `--id-file` `--model`(provider/id) `--role`；边界：`--input-file` 不存在、`--system-prompt @不存在的文件`、`@` 后空路径、`--role` 不存在、`--model` 未知/纯 id/`provider/id` 精确、`--system-prompt` 文件 >64KB 截断、同名 flag 重复出现 |
| 可观察输出 | 成功：写 `~/.ai/runs/<id>/`（run.json、events.jsonl、error.log，run.go:269,345）；`--id-file` 在 **ACP server 就绪后**才写 `<id>\n`（run.go:352-357）——调用方读到 id 即可立即连 socket；`--name` 落入 run.json；`--role` 不存在 → `role not found: %s (path %s)`（run.go:248-251）；input-file 读失败 → `error: failed to read input file`（run.go:99-101）；agent fatal → status=failed + exit 1（run.go:108-109）；SIGTERM → status=killed（run.go:338-341）；`--model` 未知 → `unknown model: %s`（ai6 已对齐，src/main.ta resolve_model_value；锚点 pkg/app/rpc_app.go ResolveModelOption） |
| case 建议 | s1: serve --id-file + send --wait 冒烟（已有多 case 覆盖）→ 断言 id 文件内容非空、`~/.ai/runs/<id>/messages`… WAL 不变量（跑器已有）；s2: `--name e2e-名字` → kill 后 run.json 里 name/终态 status；s3: `--role 不存在` → serve 立即退出非 0，无 socket 残留；s4: `--model <未知>` → 失败文案含 `unknown model`（L3 可用真 models.json 里的合法 provider/id + 一个伪造 id）；s5: `--input` 初始 prompt（不经 send）→ TurnEnd 恰一次、WAL 有 user+assistant；s6: `--system-prompt @file` → 回答内容反映自定义 prompt（如"回答必须以 MARKER-X 开头"）；s7: SIGTERM/kill 后 run.json 终态是 killed |
| 原版锚点 | subcommand/run/run.go:49-110（flags 与退出码）、232-360（startServeApp/id-file/error.log）、356-390（mirror → events.jsonl agent_end） |
| 原版测试 | run/meta_session_test.go、run/watch_freeze_test.go（部分） |
| 优先级 | **P0**（s1/s5 已接近现有 case）；P1（s2/s3/s4/s6/s7） |

### run vs serve 的区别（调研结论，ai6 不做 run）
- 原版 `ai run` = fork 一个 detached `ai serve` 子进程（run.go:535-560 startServeProcess）+ bubbletea TUI（runModel，run.go:619-716）。
- `ai serve` = 本进程内跑 ACP server + agent，适合 `&`/tmux 后台。
- ai6 设计明确**无 TUI、不做 run**（design.md「无 TUI」节）→ 该差异只需在 ORIGIN.md 记一句「run 缺席是有意偏离」，不需要 case。**P2**。

---

## 2. `ai watch`

| 项 | 内容 |
|---|---|
| 输入面 | `--id`（缺省按 cwd 自动选）`--since <byte-offset>`（≥0 进入机器模式）`--follow`（+`--pretty`/`--summary`/`--timeout`）；边界：--follow 作用于已结束 run、--id 前缀歧义、cwd 下多实例、--since 越界偏移、--follow --timeout 到期、--summary 无 --pretty 时的组合语义 |
| 可观察输出 | 原版：--follow 作用于非 running → `error: run %s is not running (status: %s), --follow requires a live agent` exit 1（watch_model.go:438）；--follow 正常结束 exit 0、原始 JSONL 模式末尾 stderr 打 `__seq:%d`（652/726/785）；--pretty 流含 `user: ` 前缀回显（send.go:117-124 同款渲染）；--summary 只出最终 assistant 文本；--timeout 到期 → **exit 2** + `--- watch timeout...agent may still be running ---` + retry 提示（449-452, followWatchExitCode 538-546）；--since N → 逐行打印事件 + 末行 `__offset:%d`（531），可对运行中/已完成 run 用；cwd 自动选 0/多实例 → `no running instances found in %s` / `multiple running instances in %s (IDs: ...)`（helpers.go:77,85） |
| case 建议 | w1: serve→send→`watch --id --follow --pretty`（另一 tmux 窗口）→ exit 0、输出含用户消息回显与最终回答片段、stderr 有 `__seq:`；w2: `watch --follow --summary` → stdout 恰为最终 assistant 文本（可对照 send --wait --summary）；w3: run 结束后再 `watch --follow` → exit 1 + `not running`；w4: `--follow --timeout 5s` 对一个长任务 → exit 2 + timeout 文案；w5: 同目录起两个 serve 后裸 `watch` → 歧义错误文案含两个 ID（ai6 是否支持 cwd 自动选需先确认，见 §11 差异清单） |
| 原版锚点 | subcommand/run/watch_model.go:408-465（WatchSubcommand）、490-533（machineWatch/__offset）、538-546（退出码）、559-731（followWatch）、791-812（resolveRunForWatch） |
| 原版测试 | run/watch_test.go、run/watch_freeze_test.go、tui/*_test.go |
| 优先级 | **P0**（w1/w2——watch 是用户日常观察面）；P1（w3/w4）；P2（w5，若 ai6 无 cwd 自动选则记 ORIGIN.md） |

---

## 3. `ai send`

| 项 | 内容 |
|---|---|
| 输入面 | `--id` `--wait` `--summary` `--timeout`（默认 4m，0=不限）+ 消息来源：位置参数 / stdin 管道 / **两者并存时拼接**（stdin 在前，send.go:33-56）；多词参数合并（send.go:44-48）；边界：空消息、只有空白、stdin 为空管道、消息以 `/` 开头（斜杠命令）、目标 run 已死/不存在、id 前缀歧义 |
| 可观察输出 | 空 → `error: no message provided. pass a message as argument or via stdin` exit 1（send.go:54）；fire-and-forget → stdout `message sent to run <id>` exit 0（send.go:88）；--wait → 实时流（非 summary 时含 `user: ` 回显），`_turn_end` → exit 0（send.go:130-133）；流中断无 turn_end → stderr `--- agent stream ended without turn completion...` + **exit 1**（send.go:110-113）；--timeout 到期 → **exit 2** + `STILL IN FLIGHT, the response above is INCOMPLETE` + retry 提示（send.go:146-148）；目标不存在 → `no running run found matching %q`（helpers.go:54）；多实例 → `multiple running instances in %s (IDs: ...), use --id to disambiguate`（helpers.go:85）；已结束 run → `run %s is not running (status: %s)`（helpers.go:59） |
| case 建议 | d1: send --wait 主干（现有 5 case 已覆盖，保留）；d2: 多轮 send --wait（multi-turn-memory 已覆盖）；d3: send 无消息 → exit 1 + `no message provided`；d4: `send --id 不存在前缀 "zzz"` → exit≠0 + `no running run found matching`；d5: `send --summary` 与非 summary 输出对比（summary 版不含工具行/思考文本，只含最终文本）；d6: stdin 管道喂消息（`echo ... | bin/ai send --id X --wait`）→ 等价于参数传递；d7: kill 后再 send 同 id → `not running` 或连接失败文案（按 ai6 实际行为断言）；d8: send --wait 中 agent 回答里原样引用 marker（防截断/编码，与 file-read-answer 同型） |
| 原版锚点 | subcommand/send/send.go:18-24（flags）、33-62（消息拼装/空校验）、78-135（sendAndWait 退出码）、137-152（timeout 文案）；subcommand/helpers/helpers.go:31-89 |
| 原版测试 | subcommand/send/send_test.go、helpers/helpers_test.go |
| 优先级 | **P0**（d3/d4/d5）；P1（d6/d7/d8） |

---

## 4. `ai kill`

| 项 | 内容 |
|---|---|
| 输入面 | `--id`（缺省按 cwd 自动选）`--force`（SIGKILL vs 优雅 cancel+SIGTERM）；边界：无 id 无 cwd 实例、id 不存在、对已完成 run kill、kill 后再 kill、--force 后 run.json 状态 |
| 可观察输出 | 优雅路径 → `run %s stopped`（kill.go:58）；--force → `run %s killed (pid %d)` + run.json 改为 status=killed + FinishedAt（kill.go:78-99）；目标不存在 → `no running run found matching %q`（helpers）；重复 kill → 找不到 running 实例报错 |
| case 建议 | k1: serve→kill（优雅）→ exit 0、stdout `stopped`、run.json 终态、socket 文件清理；k2: serve→kill --force → stdout 含 `killed (pid`、run.json status=`killed`（ai6 run.json 字段名需对齐实际实现）；k3: kill 不存在 id → exit≠0 + 报错文案；k4: kill 后进程确实退出（tmux session `agent-<id>` 消失——AGENTS.md 的清理纪律正好是断言源）；k5: kill 正在跑长任务 → watch --follow 收到流断（exit 1 或 turn abort 语义，先锚定原版行为再写断言） |
| 原版锚点 | subcommand/kill/kill.go:13-17（flags）、24-65（优雅路径）、67-99（killRun+run.json）、kill.go:58/96（文案） |
| 原版测试 | subcommand/kill/kill_test.go |
| 优先级 | **P0**（k1/k2/k3）；P1（k4/k5） |

---

## 5. `ai ls`

| 项 | 内容 |
|---|---|
| 输入面 | `--all`（含已结束）`--json`；边界：runs 目录不存在、目录里有损坏 run.json（应跳过）、status=running 但 PID 已死（陈旧 reconcile → failed/dead）、--json 空集 |
| 可观察输出 | 表格列 **ID STATUS NAME AGE**（ls.go:128），ID 截断到 6 字符（ls.go:143-145），name 空时用 cwd 截断 30 字符（ls.go:150-152），age 格式 `just now/45s/3m/2h/5d`（ls.go:193-212）；状态串：running/idle/done/failed/killed/dead（ls.go:130-141,161-179；idle = running 且最近一次 agent_end success）；--json → MarshalIndent 数组，元素含 age/status/end 字段（ls.go:88-119）；无 runs 目录 → 文本模式**零输出**、json 模式打印 `[]`（ls.go:44-48）；陈旧 running → 就地改写 run.json 为 failed（ls.go:52-58） |
| case 建议 | l1: 无 runs 时 `ls --json` → stdout=`[]`（ai6 行为需先锚定）；l2: 起 1 个 serve → 裸 `ls` 含该 id 前 6 位与 running 状态；l3: `ls --json` → 可解析 JSON 数组、字段含 id/status/name/started_at（以 ai6 实际 schema 为准）；l4: send 完成一轮后 `ls --json` → status 变 idle（原版语义）或等价；l5: kill 后 `ls`（无 --all）→ 不再出现；`ls --all` → 出现且 status=killed/done；l6: NAME 列 = serve --name 传入值 |
| 原版锚点 | subcommand/ls/ls.go:15-88（扫描/reconcile/过滤）、88-119（JSON）、122-159（表格）、161-212（着色/age） |
| 原版测试 | subcommand/ls/ls_test.go（重点参考：列格式、空目录、--all 过滤） |
| 优先级 | **P0**（l2/l3/l5——ls 是 send/kill 定位的用户入口）；P1（l1/l4/l6） |

---

## 6. `ai acp`（stdio 前端，ai6 P0 Feature 9）

| 项 | 内容 |
|---|---|
| 输入面 | stdin NDJSON JSON-RPC：`initialize`、`session/new`、`session/load`、`session/prompt`、`session/cancel`、`session/set_config_option`、`/help` 斜杠命令；边界：未知 method、坏 JSON 帧、prompt 中途 cancel、load 不存在 session |
| 可观察输出 | stdout 只含 JSON-RPC 帧（配置告警改道 stderr，acp_io）；`session/update` 流以 `_turn_end` 收束；未知斜杠命令 → ai6 现为 `unknown command: <name>` CommandFail（src/main.ta run_command）——**与原版差异点**：原版对未注册名有 shape-sniff 渲染与 `invalid slash command` 解析错误（rpc_app.go:382-386） |
| case 建议 | a1: 现有 acp_* 测试已覆盖协议主干（保留）；a2: e2e 化——脚本喂 stdin 帧序列 → 断言每条响应可解析、prompt 后恰一个 turn_end；a3: `session/prompt "/help"` → 返回含 `/help` 帮助文案（ai6 当前仅支持 help，其余斜杠命令见 §9）；a4: cancel 后流终止语义（P1） |
| 原版锚点 | subcommand/acp/acp.go（StdioServe 入口，run.go:122-147）、pkg/app/rpc_app.go:336-386（斜杠拦截） |
| 原版测试 | pkg/app/rpc_app_test.go、rpc_*_test.go 群 |
| 优先级 | **P0**（a2）；P1（a3/a4） |

---

## 7. `ai history`（原版功能，ai6 本轮不做 → P2 记录面）

read-only 会话历史访问：windows（压缩代目）/ list / read / search。输出契约：stdout 纯数据、stderr 诊断、`--json` 走 JSONL、全输出封顶 40000 字符 + 截断标记。

关键输入/输出面（未来实现时逐条成 case）：
- 寻址：`--id`（任意状态 run，含 done/failed/killed；**无 cwd 自动选**）、`--session <dir>` 逃生口；前缀歧义 → 候选列表（封顶 10 个，resolve.go:36-52）；`--id` 缺失 → `--id <run-id> is required`（helpers.go:100-102）
- action 分发：无 action → `error: missing history action` + usage + exit 1（history.go:43）；未知 action → `unknown history action %q`（history.go:56）；`help` → exit 0
- windows：`--limit`(默认 20/max 100) `--oldest-first`；文本头 `WINDOW_ID\tCREATED(UTC)\tTOKENS_BEFORE\tITEMS`（output.go:60）
- list：`--window` `--role` `--no-tool` `--entry`(祖先链) `--limit` `--max-chars`(默认 400/max 2000，截断带 `...[truncated, N chars total]`) `--oldest-first`；头 `ENTRY_ID\tROLE\tTIMESTAMP(UTC)\tCHARS`；尾 summary `N item(s)` / `showing X of Y item(s)` / `100+` 下界形式（output.go:110-118）
- read：`--entry` 必填（actions.go:160）、`--offset-chars` 非负（164）、越界 offset → 空 content 仍 exit 0、输出含 `entry_id:/role:/timestamp:/total_chars:` 头
- search：query 必填（259）、>1000 字符报错（263）、默认大小写不敏感、`--case-sensitive`、`--no-tool`（防搜到上一次搜索输出）、flag 可在位置参数之后（splitPositional）
- 截断帽：>40000 字符 → `…[output truncated at 40000 chars, refine your query]`；json 模式追加独立行 `{"history_truncated":true,...}`（output.go:20-56）
- 原版测试锚点：subcommand/history/history_test.go（549 行，含 missing action、--entry required、1000 字符上限等断言——逐条可搬）
- 原版锚点：history/history.go:31-62（分发）、actions.go（四个 runner）、output.go、resolve.go、helpers.go:91-114（ResolveRunIDForHistory）
- 优先级：**P2**（ai6 WAL 格式自有的情况下需重新设计对等命令；先不写 case，面在此备查）

---

## 8. `ai models`（原版功能，ai6 未实现 CLI → P2 记录面）

- 输入面：`--provider`、位置参数模糊过滤（对 `provider + " " + id` 大小写不敏感 contains）；列表来源 = `~/.ai/models.json`，**再经 API key 过滤**（models.go:40-50 FilterModelSpecsWithKeys）——「models 列表来源」答案：models.json × 已配置 key 的 provider
- 输出面：表格列 `provider model context max-out thinking images`（models.go:104-141）；token 数格式 `200K/1M/1.5M`（151-168）；无可用模型 → `no models available (missing API keys?)`（47）；过滤无命中 → `no models matching %q` / `no models for provider %q`（88-90）
- 原版测试：models/models_test.go
- ai6 关联：ai6 无 `ai models` 子命令，但 `serve --model` / ACP `set_config_option` 用同一 models.json（src/main.ta acp_models）——P1 可先测「合法 provider/id 能被 serve --model 接受、伪造 id 被拒」而不是 models 列表本身
- 优先级：**P2**（CLI 缺席）；P1（--model 解析部分已并入 §1 s4）

---

## 9. 斜杠命令（原版 pkg/app，用户可经 `send "/cmd"` 触达）

原版注册表（pkg/app/rpc_*.go Register）：
`/abort /compact /context /follow-up /fork /help /messages /model /new /quit /resume /rewind /session /sessions /set /show /skills /steer /thinking /toggle /trace-events /tree` + 每个已装 skill 一个 `/skill:<name>` + 隐藏内部命令（get_tree/get_commands/set_trace_events 等）。
渲染器在 render.go:52-91 renderNamedCommand（命名分发优先于 shape 推断）。

逐命令「输入 → 用户可感知输出」面（原版锚点 + 未来 case 思路）：

| 命令 | 输入面 | 可观察输出（原版） | 锚点(render.go) |
|---|---|---|---|
| /context | 无参 | 当前状态+session 统计+可用模型的紧凑文本 | 271 renderContextCompact |
| /fork | entry id/序号 | fork 结果（新 sessionId、分支点反馈） | 625 renderForkResult；rpc_session_handlers.go:453 |
| /rewind | entry id/序号 | rewind 结果（回到分支点重新生成） | 647 renderRewindResult；rpc_session_handlers.go:449 |
| /messages | 无参/--format | 消息摘要列表文本 | 663 renderMessagesText；rpc_message_handlers.go:158 |
| /resume | 无参=list；带 id/name=切换 | 会话表或切换确认 | 363/374；rpc_session_handlers.go:457 |
| /session | 无参 | 当前 session 状态（enriched） | 181 renderSessionStateEnriched |
| /sessions | 无参 | sessions 表 | 390 renderSessionsTable |
| /set | key [value]；缺 value → usage | 设置结果/用法文案 | 510/522；rpc_config_handlers.go:549 |
| /show | 无参 [topic] | 设置表（排序）或 pipeline 信息 | 487；rpc_config_handlers.go:581 |
| /toggle | key | on/off 结果 | 510 复用；rpc_config_handlers.go:577 |
| /trace-events | 子命令式 | trace 事件配置文案 | 768；rpc_config_handlers.go:569 |
| /tree | 无参 | 对话树分支列表 | 782 renderTreeText |
| /help /skills | 无参 | 命令/skill 表 | 433 renderSkillsTable；rpc_help_handlers.go:88,95 |
| /compact | 无参 | 压缩结果统计 | rpc_message_handlers.go:162 |
| /model | 无参=list / id=切换 | 模型信息/切换确认 | 544/556/608 |
| /steer /follow-up /abort | 文本 | 中途引导/排队/中止确认 | rpc_help_handlers.go:14,43,70 |

- 边界输入面：未注册命令名（解析失败 → `invalid slash command: %w`，rpc_app.go:386）、裸 `/` 开头的**普通 prompt 合法性**（rpc_app.go:382 注释：raw prompts may legitimately start with '/'）、`/skill:不存在`、缺参。
- ai6 现状：ACP run_command 只实现 `help`（其余 → `unknown command: <name>`）——**有意缩小**还是有待补，属范围决策；原版 send "/session" 是受支持用法（usage.go Examples 行）。
- 原版测试锚点：pkg/app/format_command_result_test.go、render_test.go、messages_handler_test.go、fork_rewind_*_test.go、traceevent_handler_test.go、rpc_session_handlers_test.go、rpc_settings_test.go。
- case 建议（P2 备查）：每命令一 case：`send --wait "/<cmd>"` → 断言回答不含 `unknown command` 且含该命令的关键字段（如 /context 的 token 数字段、/sessions 的表头）；负路径：`/not-a-cmd` → 明确报错而非当普通 prompt 静默发给 LLM。
- 优先级：**P2**（ai6 面上仅 /help 已实现 → a3 归 P1）

---

## 10. 横切关注点（跨命令不变量，建议做成跑器级检查而非单 case）

1. **退出码三分契约**：0 = turn 正常完成；1 = 流断/目标不存在/用法错；2 = 超时（turn 仍在飞）。send --wait 与 watch --follow --timeout 共用（send.go:135-152、watch_model.go:538-546）。ai6 现为 0/2 + fail→2（main.ta），**1/2 的区分需对齐决策并记 ORIGIN.md**。P0 决策，P1 出 case。
2. **stdout/stderr 分工**：数据走 stdout、诊断/超时/`__seq`/`__offset` 走 stderr（history 契约最严格）。断言：`send --wait` 的回答只从 stdout 收集；错误文案不出现在 stdout。P1。
3. **副作用文件拓扑**：`~/.ai/runs/<id>/{run.json,events.jsonl,error.log}` + socket + id 文件；结束后 events.jsonl 的 agent_end 与 run.json 终态一致。P1。
4. **id 前缀解析语义**（helpers.go:31-89）：精确 id 优先 → 前缀唯一匹配 → 多候选报错 → running 才可用（send/watch/kill）；history 用另一套（任意状态、无 cwd 回退）。同一 case 里测「kill 后用同前缀 send 必须失败」即覆盖分叉。P1。
5. **并发同 cwd 多实例**：send/watch/kill 裸调用必须报歧义而不是猜一个（helpers.go:85）。P1。
6. **空/损坏 run 目录鲁棒性**：ls 跳过坏 run.json、WAL 尾半行被重放忽略（ai6 已有向量）。P1/P2。

---

## 11. ai6 与原版的已知差异清单（case 设计前必须先定夺并记入 tests/ORIGIN.md）

| # | 差异 | 影响 case |
|---|---|---|
| 1 | ai6 无 `run`、`models`、`history` 子命令；usage 只列 serve/watch/send/kill/ls/acp | §7/§8/§9 全部 P2；--help 断言按 ai6 usage 文本 |
| 2 | ai6 id 解析基于 `~/.ai6/runs/<id>/id.json` 的显式 id/id-file，**未见 cwd 自动选**；kill 接受位置参数 | w5/l5/d4 断言以 ai6 实际解析规则为准 |
| 3 | ai6 fail() 统一 exit 2（`ai: <msg>` 到 stdout），原版错误多为 exit 1 且走 stderr | §10.1/10.2；建议先对齐再写死断言 |
| 4 | ai6 ACP 斜杠命令仅 /help | §9 全部 |
| 5 | ai6 `ls` 输出格式尚未确认与原版列对齐（需读 modules/ctl/list.ta 定锚） | l1-l6 断言字段 |
| 6 | 原版 `send` 支持 stdin+参数拼接；ai6 send 只读位置参数（main.ta positional_text） | d6 需先实现或记 ORIGIN.md 偏离 |

---

## 附：优先级汇总（建议落地顺序）

- **P0（主干冒烟，e2e 跑器现框架即可承载）**：§0 c1/c2；§1 s1/s5；§2 w1/w2；§3 d1/d3/d4/d5；§4 k1/k2/k3；§5 l2/l3/l5；§6 a2
- **P1（错误路径/退出码/副作用文件）**：§1 s2/s3/s4/s6/s7；§2 w3/w4；§3 d6/d7/d8；§4 k4/k5；§5 l1/l4/l6；§6 a3/a4；§10 全部；§8 的 --model 部分
- **P2（范围外备查面）**：§7 history 全部；§8 models CLI；§9 斜杠命令大部队；§1 run vs serve 差异记录

其中新增 P0 case 约 10 个（现有 5 个 multi-turn-memory / file-read-answer / bash-utf8-write / file-line-count / skill-discovery-path 继续保留），多数只需直接调用 `bin/ai <子命令>` 断言 stdout/exit/run.json，不需要真模型（c1/c2/d3/d4/k1-k3/l2/l3/l5/a2 可零模型成本跑）。