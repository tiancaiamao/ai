# Explorer: W3-1 原版锚点（run.json / `ai ls`）与 ai6 测试约定

## Overview
为 W3-1（G3.1 run 目录形制 + G3.2 `ai ls` 状态收敛）只读取证：原版 Go 的 `RunMeta` 字段/生命周期、`ls` 扫描与状态派生、`serve` 注册顺序，以及 ai6 现有 ctl 向量断言形制与当前偏离点。未修改任何文件。

## Tech Stack
- 原版锚点：Go（`subcommand/run/tui/meta.go`、`subcommand/ls/ls.go`、`subcommand/run/run.go`），只读。
- ai6：TinyActor（`modules/ctl/*.ta`、`src/deps.ta`），golden JSON 向量 + `tests/ctl_test.ta`（`vec_str` / `vec_int` / `vec_bool` / `vec_list`）+ `tests/ORIGIN.md` 来源登记表。

## Project Structure（本次涉及）
```
ai/subcommand/run/tui/meta.go   RunMeta / CreateRun / IsRunning / SaveRunMeta / SetRunSession
ai/subcommand/ls/ls.go          LsSubcommand / emitJSON / emitTable / colorizeStatus
ai/subcommand/run/run.go        startServeApp / writeFinalMeta / RunSubcommand
ai6/modules/ctl/{serve,types,paths,registry,list,resolve}.ta   run.json 读写者
ai6/tests/ctl_test.ta           ctl golden 断言（110KB）
ai6/tests/vectors/ctl/*.json    60 个 ctl 向量
ai6/tests/ORIGIN.md             来源/归一化/偏离登记（251KB）
ai6/.pge/{w3-decisions.md,w3-audit.md,tasks/task-W3-1-run-meta-ls.md}   D20/D21 裁定与任务书
```

---

## Core Components

### 1. `RunMeta` 字段（原版 `meta.go:27-38`）——精确字段名/类型/tag
| Go 字段 | Go 类型 | JSON tag | 含义 / 取值 |
| --- | --- | --- | --- |
| `ID` | `string` | `id` | 6 位小写 hex（`GenerateID`：`crypto/rand` 读 3 字节再 hex，`meta.go:40-45`） |
| `PID` | `int` | `pid` | 进程 ID（`os.Getpid()`） |
| `CWD` | `string` | `cwd` | 调用 `ai run` 时的工作目录 |
| `Status` | `string` | `status` | 仅 `running` / `done` / `failed` / `killed`（常量 `meta.go:20-25`） |
| `StartedAt` | `int64` | `started_at` | unix 秒；排序键 |
| `FinishedAt` | `int64` | `finished_at` | unix 秒；仍在运行时为 `0`（无 omitempty，恒写出） |
| `Name` | `string` | `name` | 可选人名（`--name`），无 omitempty |
| `PidStartTime` | `int64` | `pid_start_time` | 进程启动 epoch 秒，PID 复用检测用；无 omitempty |
| `Session` | `string` | `session,omitempty` | 当前绑定的 session UUID；空则**整字段省略**（旧 run 无此字段） |

**注意**：`session` 是原版唯一带 `omitempty` 的字段；其余 8 个字段永远出现在 run.json。原版**没有** `createdAt` / `role` / `socket` / `acpSocket` / `status.json` 这些 ai6 字段。

### 2. `CreateRun`（`meta.go:300-316`）
顺序固定：`id := GenerateID()` → 构造 `RunMeta{ID,PID,CWD,Status=running,StartedAt=now(),PidStartTime=GetProcessStartTime(pid)}` → `path := RunMetaPath(baseDir,id)` → `SaveRunMeta(meta,path)`。`FinishedAt`/`Name`/`Session` 此时为零值。

### 3. `SaveRunMeta`（`meta.go:116-136`）
`MkdirAll(dir,0755)` → `json.MarshalIndent(meta,"","  ")`（2 空格缩进）→ 写 `path+".tmp"`（0644）→ `os.Rename(tmp,path)`。原子替换，**无 fsync**。
`LoadRunMeta`（`meta.go:105-114`）：`os.ReadFile` + `json.Unmarshal`，未知字段容忍。
`findByFilter`（`meta.go:263-288`）：扫 `<base>/runs/*/`，跳过非目录、跳过读不到的 run.json；**目录名是寻址真相**，`meta.ID != 目录名` 的条目打 warn 并跳过（防重复候选）。

### 4. `IsRunning`（`meta.go:138-173`）——落盘 `failed` 的判据
1. `Status != running` → false；
2. `os.FindProcess(pid)` 失败 → false；
3. `proc.Signal(syscall.Signal(0)) != nil` → false；
4. 若 `PidStartTime > 0`：`cur := GetProcessStartTime(pid)`，`cur==0` → false；`abs(cur-PidStartTime) > 1` → false（**±1 秒容差**，用于吸收 boot-time 取整差异）；
5. 否则 true。
**关键**：`PidStartTime == 0` 时跳过复用校验，只凭 signal-0 判活 → 原版注释承认这是降级路径。

### 5. `GetProcessStartTime` / `getProcessStartTimePS`（`meta.go:175-234`）
- `var GetProcessStartTime = getProcessStartTime` 是**可替换函数变量**（测试注入点）。
- `pid<=0` → 0；Linux → `getProcessStartTimeLinux`；其他 → `getProcessStartTimePS`。
- **Gotcha**：`getProcessStartTimeLinux`（`:197-200`）注释说读 `/proc/<pid>/stat` field 22，但实现只有一行 `return getProcessStartTimePS(pid)`；`getClockTicks()` 恒返回 100 且无人调用。即**所有平台实际都走 `ps`**。
- `getProcessStartTimePS`：`exec.Command("ps","-o","lstart=","-p",strconv.Itoa(pid))`，`cmd.Env = append(os.Environ(),"LC_TIME=C")`；解析 `Mon Jan  2 15:04:05 2006`，失败再试 `Mon Jan 2 15:04:05 2006`；`t.Unix()`；任意失败（含空行）→ 0。

### 6. `SetRunSession`（`meta.go:318-332`）
读-改-写：`LoadRunMeta(path)` → `meta.Session = sessionID` → `SaveRunMeta(meta,path)`。保留其余字段。由 `run.go:257` 的 `app.SetRunSessionUpdater(tui.SetRunSession)` 注册，session 创建与 `/resume` / `session/load` 切换时回调。

### 7. `ls.go`：`LsSubcommand`（`ls.go:15-80`）
- flag：`-all`（默认 false）、`-json`。只读 `~/.ai/runs`（**不读 registry/索引**）。
- **PID 对账（写穿）**：`if meta.Status==running && !IsRunning(meta)` → `Status=failed`，`FinishedAt=time.Now().Unix()`，`SaveRunMeta(...)`（`ls.go:52-58`）。无条件执行，**发生在 `--all` 过滤之前**。
- **default vs `--all`**：`!allFlag` 时 `if !IsRunning(meta) { continue }`（`:60-65`），即默认只显示"落盘 running 且进程确实存活（含 PID 复用校验）"的 run；`--all` 不过滤，显示 done/failed/killed 全量。
- **排序**：`sort.Slice(runs, |i,j| StartedAt_i > StartedAt_j)`（`:70-73`），新→旧；非稳定排序。
- runs 目录不存在：非 json 静默退出，json 打印 `[]`（`:28-39`）。

### 8. `ls.go`：显示层状态派生（**不落盘**）
- `emitJSON`（`:90-120`）：`lsRunEntry` 嵌入 `RunMeta` + `age` + 覆盖的 `status` + `end,omitempty`；仅当 `Status==running && IsRunning` 时读 `events.jsonl`（`FindLastAgentEndFast`）：`endInfo.Success` → `status="idle"`；`endInfo.Error != ""` → `status="error"`（`:99-109`）。
- `emitTable`（`:122-160`）：`status=running && !IsRunning` → 显示 `dead`；`status=running` 且末次 agent_end 成功 → 显示 `idle`（`:136-146`）。
- `colorizeStatus`（`:162-178`）：`running` 绿、`idle` 青、`done` 灰、`failed`/`dead` 红、`killed` 黄、其他原样。
- **落盘状态集 = `running|done|failed|killed`；纯展示词 = `idle|dead|error`（外加列宽截断 id、age 文案 `just now/Ns/Nm/Nh/Nd`）。**

### 9. `run.go`：run.json 注册顺序（`startServeApp`，`:228-356`）
1. `os.UserHomeDir` → `baseDir=~/.ai`（229-234）；解析 system prompt / role 校验（236-246）
2. **`CreateRun` 最先**（248-254）：ID 先固定，之后 socket/id-file 都由它派生
3. `app.SetRunSessionUpdater(tui.SetRunSession)`（257）
4. `MkdirAll(runDir)`（259-262）→ `os.Create(error.log)`（264-268）
5. 若 `--name`：`meta.Name=...` + 第二次 `SaveRunMeta`（270-275）
6. `SocketPath` + `NewUnixSocket`（277-282）→ `NewHub` + accept goroutine（283-292）
7. 构造 `serveApp{metaPath,eventsPath,...}`（294-303）；启动 ACP server goroutine（305-336）
8. `connectACP` 成功后**才**写 id-file `id+"\n"`（338-352，注释：让轮询者一连上即可 dial）
9. mirror goroutine（354-356）→ 信号 handler（358+）

**终态写入** `writeFinalMeta`（`:190-202`）：先 `LoadRunMeta(sp.metaPath)` 重载（避免覆盖 3/5/6 步之后由回调写入的 `session`），再 `Status=sp.status`、`FinishedAt=now`、`SaveRunMeta`。`finish(status)`（178-188）用 mutex + `sync.Once` 语义只写一次。status 缺省推导（325-335）：有 err → `failed`，无 err → `done`。`ai run` 侧 `waitForRunMeta`（499-522）轮询 id-file 并 `TrimSpace`，再按纯 id 读 run.json。

---

## Status Transitions（原版完整状态机）
```
CreateRun                  -> status=running, finished_at=0, pid_start_time=ps(pid)
ls 对账 running && !IsRunning -> status=failed, finished_at=now   [写穿 run.json]
serve 正常退出             -> status=done,    finished_at=now   [writeFinalMeta，重载后写]
serve 失败退出             -> status=failed,  finished_at=now   [进程 exit(1)]
kill/信号收敛             -> status=killed,  finished_at=now   [finish("killed")]
展示层（只读，不落盘）     -> idle / dead / error
```

## ai6 测试约定
- **向量 JSON**：`{id, module, source, normalize, input, expect}`。`id` 必须与 `ORIGIN.md` 表一一对应（`origin-check` 门禁）；`source` 内联写原版 `文件:行号` / 规格推导依据；`normalize` 常用 `sort:fields`、`replace:HOME`、`replace:PID`、`trim:trailing`。
- **`ctl_test.ta`**：每向量一个 `fn run_<name>(path)`，先 `harness.load_vector` 拆 `input`/`expect`，用注入的 `recorder` 记录所有 fs/proc/socket 副作用，`snap(rec)` 得 `calls`(形如 `write|<path>|<detail>`) 与 `files` dict；断言 helper：`vec_str/vec_int/vec_bool/vec_list(v,path,label,got,want)`，`js/ji/jb` 取 expect 字段，`pos_prefix/ordered/count_prefix` 断言**副作用顺序与次数**。
- **run.json 断言模式**（关键三个）：
  - `ctl_test.ta:454` 硬编码 `let keys = ["id","pid","socket","role","name","createdAt"]` + `field_text` 逐字段比对（向量 `serve-idfile.json` 的 `expect.internal_meta`）。
  - `ctl_test.ta:1790` `"internal meta field count"` + 逐 key 存在性（向量 `no-tmux-dependency.json` 的 `expect.meta_keys`，6 个）。
  - `tests/ctl_test.ta#case_session_field`（2349-2377）：`meta` 从 `input.meta` 读入，`record_session` 后断言 `session`，并以 `expect.kept_fields`（6 个）+ `"only session added"`（`len(fields)==kept+1`）钉死字段数=7。
- **`ORIGIN.md` 来源锚点风格**：表格列 `向量ID | 来源类型（原源码/实测/规格推导）| 来源（绝对路径:行号/符号）| 归一化规则 | 向量文件 | 备注`。既有 `W2-4` 段（`:1000-1017`「run.json 字段差异逐项登记（D15 范围）」）明确把 `createdAt↔started_at`、`finished_at`、`pid_start_time`、`cwd`、`status` 的对齐**推迟到 G3.1/W3**——这正是 W3-1 要收的尾。

---

## Key Findings — 当前 ai6 向量与原版的偏离（W3-1 必改）

### 偏离 1：run.json 字段形制（A / D20）
现有 ai6 `idfile_json`（`modules/ctl/serve.ta:21-29`）只写 6 字段 `id,pid,socket,role,name,createdAt`；缺原版 `cwd,status,started_at,finished_at,pid_start_time`；另有 ai6 专有 `role/socket/acpSocket`。受影响向量/断言：
- `ctl/serve-idfile`（`expect.internal_meta` 6 字段 + `ctl_test.ta:454` 硬编码 keys）
- `ctl/no-tmux-dependency`（`expect.meta_keys` 6 字段 + `ctl_test.ta:1790` 字段计数）
- `ctl/id-file-formats`（`meta_files`/`legacy_text` 里的 6 字段 JSON fixture）
- `ctl/run-json-session-field`（`input.meta` 6 字段 + `kept_fields` 6 + `only session added`=7）
- 其他含 `meta_files` fixture 的向量：`kill-*`、`limit-6-*`、`serve-stale-view`、`session-id`、`registry-lost-entry-reachable` 等（fixture 本身是 6 字段样本，是否需改取决于读者是否开始依赖 `cwd`/`status`）。
**为什么偏离**：W2-3/W2-4 有意推迟 G3.1（ORIGIN `:1000-1017`），D20 现裁定原版字段为准 + 保留别名同源同步写。任务要求 `started_at == createdAt`。

### 偏离 2：落盘状态词 `stale`/`stopped` 与展示词混用（B / D21）
原版落盘仅四态，`idle/dead/error` 只在展示层派生，PID 死→写 `failed`。ai6 `registry.ta` 把 `stale`（只读视图，`:104-135`）和 `stopped`（`mark_stopped`，`:175-181`）当状态词写 `status.json`/`registry.json`，`list.ta:29-46` 直接显示 `stale`。受影响向量：
- `ctl/kill-target`（`registry_after.run-A="stopped"`）
- `ctl/kill-stale`（`registry_after="stopped"`、`stderr="已清理 stale run run-A"`、`ls_lines=["run-A stale",...]`）
- `ctl/kill-acp`、`ctl/kill-acp-write-failure`（`registry_after="stopped"`）
- `ctl/no-tmux-dependency`（`registry_after.run-legacy="stopped"`）
- `ctl/registry-lost-entry-reachable`（`registry_after="stopped"`、`ls_lines=["run-r2-lost running"]`）
- `ctl/serve-stale-view`（`view_after` 五项全 `stale` + `forbidden_stale_writes` 禁止写 status.json）
- `ctl/serve-unknown-pid-view`（`view_after` 含 `stale`）
- `ctl/limit-6-stale-plus-live`（20 条 stale 视图语义）
**为什么偏离**：GAPS G3.2 明写「无 `stopped`/`stale` 臆造态」，D21 裁定落盘收敛四态、展示派生 `idle/dead/error`、PID 死→`failed`。注意 `forbidden_stale_writes`（禁止写任何 status.json）与原版 `ls` 会**写穿 run.json 为 failed** 直接冲突——要么改断言允许写 run.json，要么明确只禁止写 registry 缓存；这是本棒最需要"为对齐原版而改断言"的点。

### 偏离 3：`ai ls` 真相来源（B / D20）
原版 `ls` 扫 `runs/*/run.json`，无索引。ai6 `list.ta:35` 用 `registry.load()`（读 `registry.json` + `status.json`）。受影响的 `ls_lines`/`view_after` 断言同上（尤其 `kill-stale`、`registry-lost-entry-reachable`、`serve-stale-view`）。此外 ai6 有 R7.11「≤5 live+subagent」准入门槛，原版无 run 数上限；任务要求 6 个 run 全列出，需新增/调整向量。

### 偏离 4：PID 复用检测（A / D20 + 已知限制）
ai6 沿用 `ctl.CtlOps.alive`（PID 存活探测），**无 `pid_start_time` 校验**，ORIGIN `:832` 与 `docs/modules/07-ctl-subagent.md:66` 已明确登记为"已知限制，不引入 `ps/lstart`"。原版 `IsRunning` 有 ±1s start-time 校验。补齐 `pid_start_time` 后需新增复用向量，且"取不到时可读降级、不许静默写空误判存活"是任务硬要求。

### 偏离 5：注册写盘顺序（A / run.go:248-262）
原版 run.json **最先写**（ID 先固定，之后派生 socket/id-file）。ai6 `serve.ta:64-95` 顺序为：准入 → mkdir → **listen → id-file 写 → run.json 写 → registry.register_run**。`ctl/serve-idfile` 现有顺序断言只有 "registry read before listen" 与 "listen before id-file write"（`ctl_test.ta:472,476`），**没有** run.json-before-listen 断言。若对齐原版，需新增该顺序断言并改实现（注意 serve-port-exhausted 要求端口耗尽时零 run.json 写入，与原版"先写 run.json"存在张力，需裁定）。

---

## Gotchas
- `session` 是原版唯一 `omitempty` 字段：ai6 若恒写 `session:""` 会导致"原版 Go `ai ls` 能读"验收仍通过但与逐字段快照不符。
- 原版 `getProcessStartTimeLinux` 名不副实（实际走 `ps`）；`GetProcessStartTime` 是 `var` 可注入，ai6 应仿 `Deps` 风格加注入点而非硬编码 `process.run`。
- `IsRunning` 的 ±1s 容差与 `PidStartTime==0` 时跳过复用校验，是两条容易在向量里漏掉的分支。
- `ls` 的 PID 对账发生在 `--all` 过滤**之前**，且会写穿 run.json；"只读 stale 视图"的既有 ai6 契约与之语义相反。
- `ORIGIN.md` 中 ctl 段大量"有意偏离/非等价"登记仍指向 W2 结论；本棒改断言必须**新增或改写来源锚点**（原版 `meta.go:27-38,138-173,207-220,300-316`、`ls.go:52-58,99-109,136-147,162-178`、`run.go:248-262`），不能只删旧行。
- `tests/ORIGIN.md:19` 明确"原版元数据文件名同为 run.json，ai6 拆分是有意非等价"——D20 后这句需要更新，否则与新形制自相矛盾。

## Architecture Constraints（W3-1 相关，来自任务书/裁定）
- [ ] run.json 原版六字段 + 四别名同源同步写，`started_at == createdAt`（D20）
- [ ] run.json 为唯一权威；status.json/registry.json 降级缓存，读者同一棒内同步改完
- [ ] 落盘状态仅四态；`idle/dead/error` 展示派生（D21）
- [ ] `ls` 扫目录不依赖缓存；6 run 全列出；PID 死/复用→落盘 failed
- [ ] 副作用经 `Deps` 注入（`now_ms`、`ps -o lstart=`），agent 层不得引入副作用
- [ ] 保留 W2 的 ` acp`/` legacy` 追加标记与 legacy listener（D22）
- [ ] 改断言必须因对齐原版，来源写入 ORIGIN（原版文件:行号），不得为绿放宽

## Completeness Checklist

### Packages / Modules（读者，任务书 §C 点名）
- [ ] `modules/ctl/types.ta` — 元数据结构
- [ ] `modules/ctl/paths.ta` — run_dir / run.json / status.json 路径
- [ ] `modules/ctl/serve.ta` — 写 run.json（6→10 字段 + 顺序）
- [ ] `modules/ctl/registry.ta` — stale_view / mark_stopped / status.json
- [ ] `modules/ctl/list.ta` — ls 扫描与状态显示
- [ ] `modules/ctl/resolve.ta` — 读 cwd/session 选路
- [ ] `modules/ctl/kill.ta` — 终态 killed
- [ ] `modules/acp/client.ta` — 读 cwd/session
- [ ] `src/main.ta`、`src/deps.ta` — read points + 新注入

### Public API Surface（原版可观察面）
- [ ] `RunMeta` 9 个 JSON 字段（含 `session,omitempty`）
- [ ] `CreateRun` / `SaveRunMeta` / `LoadRunMeta` / `SetRunSession`
- [ ] `IsRunning`（signal-0 + ±1s start-time）
- [ ] `GetProcessStartTime`（PS/lstart，函数变量可注入）
- [ ] `ls` 默认 / `--all` / `--json` 三种输出
- [ ] `serve` 注册顺序（run.json 先于 socket/id-file）

### Key Behaviors
- [ ] CreateRun→running；终态 done/failed/killed 写 `finished_at`
- [ ] ls 对账写穿 failed；display idle/dead/error 不落盘
- [ ] StartedAt 降序排序；目录名=ID 一致性校验
- [ ] SetRunSession 读-改-写不覆盖其他字段；writeFinalMeta 重载防 clobber

### Cross-cutting Concerns
- [ ] `tests/ORIGIN.md` 来源锚点/归一化/偏离登记（来源必须是原版文件:行号）
- [ ] golden 向量 `normalize` 规则（sort:fields / replace:HOME / replace:PID / trim:trailing）
- [ ] 副作用注入与 fake recorder 的 `calls` 顺序/次数断言

## Relevance to Task
本报告给出 W3-1 设计阶段需要的原版精确契约（字段名/类型/tag、状态机、展示派生词、注册顺序）与 ai6 当前 5 类偏离的具体向量清单。设计者可据此逐项判定 covered/deferred/merged，并据此改写 `tests/ORIGIN.md` 的来源锚点——所有断言变更都有原版 `文件:行号` 可追溯，符合"先证据后代码"与"不为绿放宽"纪律。

**报告已写入**：`/Users/genius/project/ai6/explorer/w3-1-original-anchor.md`（本文件）。