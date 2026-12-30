# Explorer: ai6 W3-1 — run.json 当前形制与读者/写者盘点

## Overview

只读盘点 ai6 当前 `run.json` 的**精确字段形状**、所有写入点/读取点、`status` 的落盘与读视图路径，以及 W3-1 施工会触及的断言。目标是为规划器提供「改前基线」：哪些字段存在、哪些缺失、谁读谁写、哪些既有断言必须因对齐原版而改变。**未修改任何实现/测试文件。**

## Tech Stack

- 语言：TinyActor（`.ta`，actor 模型、ADT、模式匹配），构建/`make` 封装见 `Makefile`
- 测试：向量驱动（JSON 向量 + `tests/*_test.ta` 断言），`tests/ORIGIN.md` 登记来源
- 副作用：全部经 `CtlDeps` / `CtlOps` / `Proc` / `Fs` 注入（`modules/ctl/types.ta`）
- 行为锚点（只读）：原版 Go `/Users/genius/project/ai/subcommand/...`

## Project Structure（W3-1 相关切片）

```
modules/ctl/
  types.ta     — CtlDeps/CtlOps ADT + 访问器（now/new_pid 注入缝）
  paths.ta     — run_dir / status_path / control_socket / socket_address
  serve.ta     — run.json 唯一写入点（idfile_json + record_acp_socket/record_session）
  registry.ta  — status.json / registry.json 写入；load/stale_view/live 上限
  list.ta      — `ai ls` 输出（<id> <status><mark>）
  resolve.ta   — send/watch/kill 目标解析（读 registry.load）
  kill.ta      — kill 收尾（release_slot + mark_stopped）
  client.ta / protocol.ta / server.ta / send.ta / flags.ta — 本棒不改（D22）
modules/acp/client.ta — run.json 路由读点（acpSocket/socket/session）
src/main.ta          — serve/acp 注册调用点；real_ls；route_of_file
src/deps.ta          — 真实副作用适配器（time.now_ms / ps/kill/current_pid）
tests/ctl_test.ta    — ctl 向量断言主体
tests/cli_test.ta    — CLI dispatch（ls 仅断言转发，无状态词断言）
tests/vectors/ctl/*  — run.json 形状 / stale/stopped / 5 上限 / registry 并集向量
tests/vectors/acp/client-route.json — ` acp`/` legacy` 后缀断言
```

---

## 当前 run.json 精确形状（改前基线）

### 写入点（唯一权威候选）

| 字段 | 写入位置 | 值来源 | 类型 |
| --- | --- | --- | --- |
| `id` | `modules/ctl/serve.ta:23` (`idfile_json`) | 入参 id | JStr |
| `pid` | `modules/ctl/serve.ta:24` | `ctl.deps_new_pid(deps)`（真实=`current_pid()`，`src/deps.ta:1969`/`715-720`） | JInt |
| `socket` | `modules/ctl/serve.ta:25` | serve=`127.0.0.1:<port>`；acp=`""`（`serve.ta:108`） | JStr |
| `role` | `modules/ctl/serve.ta:26` | 入参 role（默认 `coder`，`serve.ta:122`） | JStr |
| `name` | `modules/ctl/serve.ta:27` | 入参 name（默认 id 前 8 位） | JStr |
| `createdAt` | `modules/ctl/serve.ta:28` | `created_at = ctl.deps_now(deps)`（`serve.ta:82`） | JStr |
| `acpSocket` | `modules/ctl/serve.ta:53-55`（`record_acp_socket`→`record_meta_field`） | 真 UDS 路径 | JStr |
| `session` | `modules/ctl/serve.ta:58-60`（`record_session`→`record_meta_field`） | `session-<id>-<createdAt>` 或活动 sid | JStr |

- `idfile_json` 定义：`modules/ctl/serve.ta:21-30`。
- serve 写盘：`modules/ctl/serve.ta:88-92`（`meta = json.write(idfile_json(...))` → `fs_write(dir/run.json, meta)`）。
- `ai acp` 写盘：`modules/ctl/serve.ta:104-113`（`register_acp_run`，socket 传 `""`，随后 `record_acp_socket` at line 111）。
- 追加字段用 `record_meta_field`（`serve.ta:32-50`）：**读-改-写**整份 run.json（读→parse→`dict.insert`→写回），不是 append。

**结论：当前 run.json = `{id, pid, socket, role, name, createdAt, acpSocket, session}`。**
**缺失原版六字段中的：`cwd`、`status`、`started_at`、`finished_at`、`pid_start_time`。**
**别名已存在：`createdAt`（=started_at 的 ai6 名）、`role`、`socket`、`acpSocket`（D20 要保留的四个别名全部已在，只是规范字段没写）。**

### `now` / `createdAt` 的注入缝（D20 要求 `started_at == createdAt` 同源）

- `CtlDeps.now` 字段：`modules/ctl/types.ta:24`（第 4 个函数字段）；访问器 `deps_now`：`types.ta:61-63`（调 `now()` 返回值）。
- 真实注入：`src/deps.ta:1967` → `fn() { str.from_int(time.now_ms()) }`（**epoch-ms 字符串**，非 RFC3339、非 int64）。
- `ai acp` 取同一缝：`src/main.ta:1044` `let created_at = ctl.deps_now(cdep)`。
- 测试 fake：`tests/ctl_test.ta:213` `let now = fn { sync_text(rec, "now", "", "") }`（返回向量里的 `"now"` 字符串，如 `"2026-11-22T01:10:00Z"`）。
- 另有 RFC3339Nano 格式化工具：`src/deps.ta:81-108` `session_timestamp_from_ms()` / `session_now()`（可复用于 `started_at` 格式化；原版 `started_at`/`finished_at` 是 unix int64，`meta.go:33-34`）。

### PID start time 注入缝（D20 要求 `pid_start_time`，原版用 `ps -o lstart=`）

- **当前不存在** `pid_start_time` 写入或读取（grep 全树无命中）。
- 可复用的进程副作用原语（均在 `src/deps.ta`，注入层）：
  - `raw_run(argv, stdin)` `:601-618`、`raw_run_timed` `:641-672`
  - `ctl_proc_run(call)` `:674-678`（把 `ProcCall` 转成 `raw_run`）
  - `build_probe_argv` / `alive_argv` / `alive` `:691-706`（现为 `kill -0`）
  - `wait_exit_loop` `:708-713`、`current_pid` `:715-720`、`build_kill_argv`/`kill_pid` `:722-736`（注意 D23：当前是 `kill -TERM` 伪 KILL）
- `CtlOps` ADT：`modules/ctl/types.ta:29-31`（`CtlOps(set_config, turn_end, alive, wait_exit, kill_pid, cmd_run, get_config, warn)`），真实构造 `src/deps.ta:1975-1988`，fake 构造 `tests/ctl_test.ta:226-227`、`264-268`。
- **扩缝代价**：`CtlDeps` 是 17 字段 ADT（`types.ta:23-26`），每个访问器 `types.ta:49-115` 用 17 个 `_` 逐位匹配；加字段需同步所有访问器、真实构造（`deps.ta:1966-1988`）与 4+ 处 fake（`ctl_test.ta:228-230`、`261-268` 等）。

---

## status 的写入 / 读取路径（当前：双源，run.json 里根本没有 status）

### 写入（落盘）

| 操作 | 位置 | 写到哪 | 值 |
| --- | --- | --- | --- |
| `write_status` | `registry.ta:38-47` | `<dir>/status.json`（经 `atomic_write`，tmp+rename `:25-31`） | `{id, status}` |
| `register_run` | `registry.ta:170-173` | status.json + registry.json 缓存 | `"running"` |
| `mark_stopped` | `registry.ta:175-177` → `mark_status :179-182` | status.json + registry.json | `"stopped"` |
| `mark_status`（通用） | `registry.ta:179-182` | 同上 | 任意 |
| `save_cache` | `registry.ta:33-36` | `registry.json` | id→status 字典 |
| `release_slot` | `registry.ta:185-189` | 仅 registry.json（remove id，**不写 status**） | — |

- serve 登记：`serve.ta:94` 调 `registry.register_run`；`ai acp` 登记：`serve.ta:112`。
- kill 收尾：`modules/ctl/kill.ta:70-71`（先 `release_slot` 再 `mark_stopped`）。

### 读取（视图）

- `fields_from_dir` `registry.ta:63-80`：优先读 status.json（`:66-70`），缺失/坏则 `fields_from_id`（`:50-61`）回退到 run.json 的 `id` + 缓存默认 `"running"`。
- `load_raw` `registry.ta:118-132`：**registry.json 缓存 ∪ 扫描 runs/\***（`:126-131`），同名扫描值覆盖。
- `stale_view` `registry.ta:104-116`：`status=="running"` 且 `pid>0` 且 `kill -0` 失败 → **`"stale"`**（只读，不写回）。
- `load` `registry.ta:134-135` = `stale_view(load_raw())`。
- `list.run` `modules/ctl/list.ta:34-49`：遍历 `registry.load()`，输出 `<id> <status><mark>`（`:29-32`）；`mark_of` `list.ta:19-27` 按 `acpSocket` 是否存在追加 `" acp"`/`" legacy"`，且仅当 `status.json` 存在时追加（`:45` `has_status`）。
- `resolve.candidate` `modules/ctl/resolve.ta:52-75`：**只认 `running`/`stale` 可见**（`:67`），`stopped` 不参与解析；`resolve()` `:78-92` 用 `registry.load()`。
- `acp/client.route_of` `modules/acp/client.ta:60-81`：从 run.json meta 读 `acpSocket`/`socket`/`session`（`:65-67`）；`session` 空 → legacy（`:68`）。
- `acp/client.mark_of` `modules/acp/client.ta:84-92`：读 `acpSocket` 决定后缀。
- `src/main.ta:163-177` `route_of_file`：读 run.json `pid`（`:169`）+ `acpSocket`（`:173`）→ 调 `acpclient.route_of`。
- `src/main.ta:503-507` `real_ls` → `listctl.run(deps.deps_of(rd))`。
- `src/main.ta:148-153` `addr_of`：读 id-file JSON 的 `socket`（遗留路径）。

### 5 条上限（D21/G3.2 要「去除 5 条上限影响」）

- `const MAX_LIVE_SUBAGENTS = 5` `registry.ta:18`。
- `live_subagent` `:143-148`（`running` + pid alive + `<dir>/subagent` 标记）、`live_subagent_count` `:151-154`、`acquire_slot` `:157-163`（第 6 个返回 `limit reached: max 5 concurrent runs`）。
- 调用点：`serve.ta:67`（`start_after_input` 最前端）。
- **注意**：`ls` 本身没有显式「只列 5 条」代码；上限在**准入**（serve 拒绝第 6 个 live+subagent）。D20「run.json 唯一权威」后，`ls` 应直接扫 `runs/*/run.json`，不再把 registry 缓存当真相源。

---

## 模块边界 / 依赖方向 / 集成点

- 依赖方向（单向，无环）：`common ← ctl/types/paths ← ctl/registry ← ctl/{serve,list,resolve,kill} ← src/main`；`acp/client` 依赖 `ctl/{client,protocol,send,types}`，与 `ctl/list` 并列。
- 副作用隔离：`serve`/`registry`/`kill` 只用 `ctl.deps_*` / `ctl.fs_*`；**无 `os.read_file`/`process.run`/`tcp.connect` 直接调用**（符合 AGENTS.md 架构纪律）。真实副作用集中在 `src/deps.ta`。
- 写入链：`main.real_serve_started (main.ta:273-303)` → `servectl.start_with_agent` → `serve.ta:66-99` 写 id-file + run.json → `registry.register_run` 写 status.json/cache → 回 main 后 `record_acp_socket`/`record_session`（`main.ta:295-296`）。
- `ai acp` 写入链：`main.acp_register_and_listen (main.ta:1040-1060)` → `register_acp_run` + `record_session` + `unix.listen`。
- 读取链：`main.real_ls` → `listctl.run` → `registry.load` → (`load_raw` ∪ `stale_view`) → `output(<id> <status><mark>)`。
- 路由链：`main.route_of_file` → `acpclient.route_of`（读 run.json 的 acpSocket/socket/session）。

## Key Patterns

### 读-改-写补字段
**Location:** `modules/ctl/serve.ta:32-60`
`record_meta_field` 先 `fs_read`+`json.try_parse`+`dict.insert`+`fs_write`。D20 要求 `started_at`/`createdAt` 同源同步写 → 应在 `idfile_json`（一次性构造）里同时写，而不是再叠一次读-改-写（避免漂移/竞态）。

### ADT 字段扩展的爆炸半径
**Location:** `modules/ctl/types.ta:23-26,49-115`
`CtlDeps` 17 字段，访问器全部位置匹配；新增 `now_ms`/`pid_start_time` seam 会波及所有 fake 构造（`tests/ctl_test.ta:190-270`）。

## Dependencies

- 外部（只读锚点）：原版 `subcommand/run/tui/meta.go:27-38,138-173,207-220,300-316`、`subcommand/ls/ls.go:15-80,99-109,122-178`、`subcommand/run/run.go:248-262`。
- 内部：`tests/ORIGIN.md:1000-1017`（D15 字段差异逐项登记）、`:1017`（acp/legacy 后缀登记）、`.pge/w3-decisions.md` D20/D21、`.pge/w3-audit.md` §A G3.1/G3.2 与 C-3/C-7、`.pge/tasks/task-W3-1-run-meta-ls.md`。

---

## 哪些既有断言必须改变（改前 → 改后方向；**理由必须是原版对齐**）

> 以下均为「当前断言」定位，供规划器逐条决定改法；本探索不改文件。

### A. run.json 形状断言

1. **`tests/vectors/ctl/serve-idfile.json`** `expect.internal_meta`（6 字段：`id,pid,socket,role,name,createdAt`）与 **`tests/ctl_test.ta:453-464`** `keys = ["id","pid","socket","role","name","createdAt"]`。
   - 改后需含原版六字段 + 四别名；`run_serve_idfile` 目前只逐 key 比对（`field_text`），需把新字段纳入 `keys` 与 `internal_meta`；`started_at == createdAt` 需新增显式断言（验收向量 2）。
2. **`tests/vectors/ctl/run-json-session-field.json`** `expect.kept_fields`（6 项）与 **`tests/ctl_test.ta:2365-2373`** `only session added` 断言 `len(fields) == len(kept)+1`（=7）。
   - 新字段写入后字段总数变化，该**精确计数断言必然失败**，必须按新形制更新（且理由写「D15→D20 字段补齐」）。
3. **`tests/real_smoke.sh:263-267`**：只断言 run.json 含 `"socket"`；可保留（别名面保留），但验收向量 2 要求更细逐字段快照，需补。
4. **`tests/vectors/ctl/id-file-formats.json` / `serve-stale-view.json` / `serve-unknown-pid-view.json` / `limit-6-*` / `kill-*` / `registry-lost-entry-reachable.json`** 里大量 run.json 内联 fixture 只有 6 字段；若新读者要求 `cwd`/`status`/`pid_start_time` 存在才能判定，这些 fixture 需补字段（或明确「旧 run 回退路径」）。

### B. stale / stopped 状态词断言（D21：落盘只用 running/done/failed/killed；stale/stopped 不再落盘）

5. **`tests/vectors/ctl/serve-stale-view.json`** `expect.view_after`（`run-s1..s5 = "stale"`）与 **`tests/ctl_test.ta:591-619`** `run_serve_stale`（`registry.load` 比较 + `forbidden_stale_writes`）。
   - 原版 `ls.go:52-58` 把死 PID 的 `running` **落盘为 `failed`**；改后 `view_after` 应为 `failed`（落盘）或展示层 `dead`（`ls.go:136-147`）。当前「只读不写回、标 stale」语义要反转。
6. **`tests/vectors/ctl/serve-unknown-pid-view.json`** `expect.view_after`（部分 `stale`）与 **`tests/ctl_test.ta:624-649`** `run_unknown_pid_slot`。同上。
7. **`tests/vectors/ctl/kill-stale.json`** `expect.registry_after.run-A = "stopped"`、`ls_lines = ["run-A stale", ...]` 与 **`tests/ctl_test.ta:1725-1760`** `run_kill_stale`。
   - D23：kill 终态写 `killed`；D21：`ls` 不显示 `stale`。两处期望必须改。
8. **`tests/vectors/ctl/kill-target.json:45-47`、`kill-acp.json:32-34`、`kill-acp-write-failure.json:33-35`** `expect.registry_after.run-A = "stopped"` → `killed`（与 `kill.ta:71` `mark_stopped` 对应实现同步改）。
9. **`tests/vectors/ctl/registry-lost-entry-reachable.json`** `ls_lines=["run-r2-lost running"]` 与 `registry_after.run-r2-lost="stopped"`（`tests/ctl_test.ta:2227-2232`）。同上。
10. **`tests/vectors/ctl/limit-6.json:48-60`** 多个 `status.json = {"status":"stopped"}` fixture；随词表收敛改。

### C. 5 条上限 / registry 并集断言

11. **`tests/vectors/ctl/limit-6.json` + `limit-6-live-subagent.json`** 与 **`tests/ctl_test.ta:728-765`** `run_limit_gate`（`listen_count`、`registry_writes`、拒绝文案 `limit reached: max 5 concurrent runs`）。
    - 验收向量 1「6+ run 全列出」要求 `ls` 不受上限影响；若 D20 后 `ls` 直读 run.json，这些 gate 断言的语义来源要重审（准入上限是否仍保留属 W3-5 边界，本棒只保证「列出」不受影响）。
12. **`tests/vectors/ctl/no-run-limit.json`**（7 个 run 全成功）与 `tests/ctl_test.ta:544-570`：此向量与 5 上限并存，说明「历史 running 不算准入」；新实现需保持。
13. **`tests/vectors/ctl/registry-concurrent-merge.json`、`registry-isolation.json`、`registry-lost-entry-reachable.json`** 与 `tests/ctl_test.ta:775-793,2205-2233`：registry.json 并集/隔离断言。D20 把 registry 降为缓存后，这些断言的「真相来源」注释与部分期望需对齐（truth 来自 run.json）。

### D. acp/legacy 后缀（**保留，不要删**）

14. **`tests/vectors/acp/client-route.json:74-76`** `ls_marks`（`" acp"` / `" legacy"` / `""`）与 **`tests/acp_client_test.ta:75`**（`listctl.mark_of`）、**`tests/ctl_test.ta:10,1734,2216`**（`listctl.run` 输出含后缀）。D20 明确「W2 契约保留，本棒不要删」→ 这些断言**不改**，但要确保新 `run.json` 仍写 `acpSocket` 且 `mark_of` 的 `has_status` 触发条件仍成立（否则后缀消失会误 FAIL）。

### E. ORIGIN 登记（每条新规则必须登记，任务书 §C）

15. **`tests/ORIGIN.md:1000-1017`** 的 D15 字段差异表当前写「`createdAt`→`started_at` 保留不改」「`finished_at`/`pid_start_time`/`cwd`/`status` 不补」——与 D20 相反，必须改写并注明原版 `meta.go:27-38` + 裁定 D20/D21。
16. **`tests/ORIGIN.md:1017`** acp/legacy 后缀登记保留；新增「落盘 failed / 展示 dead|idle|error」来源 `ls.go:52-58,99-109,136-147,160-178`。

---

## Gotchas

- **`now` 是字符串不是 int**：真实注入 `str.from_int(time.now_ms())`（`deps.ta:1967`），fake 注入 RFC 字符串（`ctl_test.ta:213`）；原版 `started_at` 是 unix int64（`meta.go:33`）。「`started_at == createdAt`」若要求字面相等，须明确两者同源同值同类型，否则快照向量 2 会失败。
- **`pid`/`new_pid` 不是 serve 进程自身的可靠 pid**：`current_pid()` 用 `printf %s $PPID`（`deps.ta:715-720`），且 `kill_pid` 当前是 TERM（`deps.ta:723`，D23 已知 bug）——PID 复用检测与 `--force` 在此棒边界外但要避免假设其已修。
- **扩 `CtlDeps` 会连锁改 17 位模式匹配**（`types.ta`）与所有 fake；若只改 `CtlOps` 也要同步 8 位匹配与 3 处 fake。这是本棒最大的机械改动面。
- **`status.json` 与 `run.json` 双源**：D20 要求 run.json 唯一权威，但 `record_meta_field` 与 `write_status` 是两套写路径；同一棒内不同步会漂移。
- **`list.mark_of` 依赖 `status.json` 存在**（`list.ta:45`）：若 D20 后不再写 status.json，` acp`/` legacy` 后缀会全部消失，破坏 D20「保留后缀」约束。
- **`resolve.candidate` 只认 `running`/`stale`**（`resolve.ta:67`）：状态词收敛到 `failed`/`killed` 后，kill 老 run 的解析链会断（W3-3 边界，但本棒读者同步要考虑）。
- **原版 `ai ls` 读不到 ai6 run 的根因**：缺 `cwd/status/started_at/finished_at/pid_start_time` 且 `createdAt` 非 `started_at`；验收向量 4 需要用原版 `RunMeta` 结构解析证明。

## Architecture Constraints

- [ ] 一个 session 一个 agent actor；`run.json` 写盘副作用只能在 `src/deps.ta`/注入层，不得进 agent 层
- [ ] 模块依赖单向 `common ← llm/tools/trace ← agent ← ctl ← CLI`，无环；`acp/client` 与 `ctl/list` 并列，不新增反向依赖
- [ ] `run.json` 唯一权威；`status.json`/`registry.json` 降级为缓存（D20），同一棒内改完所有读者避免双源漂移
- [ ] 新增 `now_ms`/PID-start-time seam 走既有 `CtlDeps`/`CtlOps` 注入风格；fake 可替换；不改 TinyActor 主树
- [ ] 落盘状态只用 `running/done/failed/killed`；`idle/dead/error` 仅展示层派生（D21）；不再写 `stale`/`stopped`
- [ ] 保留 `createdAt`/`role`/`socket`/`acpSocket` 别名，与规范字段同源同步写（D20）
- [ ] 保留 ` acp`/` legacy` 后缀（D20）；不删 legacy TCP listener（D22）、不删 `ctl/{protocol,server,client,send,kill}.ta`
- [ ] 不改 ACP wire 帧、不改 stdout 事件行（W3-4a/4b）；不写 `events.jsonl`/`--since`/`__seq`（W3-2）
- [ ] 改断言必须因对齐原版行为，`tests/ORIGIN.md` 登记来源+理由；禁止为变绿放宽期望
- [ ] 本棒串行前置 W3-1，不动 `src/main.ta` 之外其他棒共享改动（D25）

## Completeness Checklist

### Packages / Modules
- [ ] `modules/ctl/types.ta` — CtlDeps/CtlOps ADT + now/new_pid 注入访问器
- [ ] `modules/ctl/paths.ta` — run_dir/status_path/control_socket/socket_address（路径不变，确认无 5 上限）
- [ ] `modules/ctl/serve.ta` — run.json 唯一写入点（idfile_json + record_*）
- [ ] `modules/ctl/registry.ta` — status.json/registry.json 写入与 load/stale_view/live 上限
- [ ] `modules/ctl/list.ta` — `ai ls` 输出与 ` acp`/` legacy` 后缀
- [ ] `modules/ctl/resolve.ta` — 目标解析（读 registry.load，认 running/stale）
- [ ] `modules/ctl/kill.ta` — release_slot + mark_stopped 收尾
- [ ] `modules/ctl/{client,protocol,server,send,flags}.ta` — D22 不改，但确认接口不受影响
- [ ] `modules/acp/client.ta` — route_of 读 acpSocket/socket/session（**无 cwd 读点**；cwd 是新写入字段，若需 cwd 选路属新增）
- [ ] `src/main.ta` — serve/acp 注册调用、real_ls、route_of_file
- [ ] `src/deps.ta` — 真实副作用适配器（now_ms/ps lstart/kill/current_pid）
- [ ] `tests/ctl_test.ta` / `tests/cli_test.ta` / `tests/acp_client_test.ta` / `tests/vectors/{ctl,acp}/*` / `tests/ORIGIN.md`

### Public API Surface
- [ ] `ai serve`（写 run.json 6+2 字段 + status.json/registry.json）
- [ ] `ai acp`（register_acp_run + record_session + acpSocket）
- [ ] `ai ls`（real_ls → listctl.run：`<id> <status><mark>`）
- [ ] `ai send/watch/kill`（resolve → run.json 路由；kill 收尾写 stopped）
- [ ] ACP client `route_of`（acpSocket/socket/session）、`mark_of`（acpSocket）
- [ ] 注入缝：`ctl.deps_now`、`ctl.deps_new_pid`、`ctl.CtlOps.alive/kill_pid`（待加 now_ms/pid_start_time）

### Key Behaviors
- [ ] run.json 写入（serve + acp 两入口）与补字段（record_acp_socket/record_session）
- [ ] status 双写（status.json + registry.json cache）与 load_raw 并集
- [ ] stale_view 只读把 running+dead pid 标 stale（D21 要改为落盘 failed）
- [ ] 5 live+subagent 准入上限（D21/G3.2 要去除对 ls 的影响）
- [ ] ` acp`/` legacy` 后缀派生（保留）
- [ ] PID 复用检测（原版 `IsRunning`，ai6 当前未做 start-time 校验）
- [ ] kill 三层收尾（当前 release_slot + mark_stopped；D23 在后续棒）
- [ ] 路由降级真值表（client-route 向量）

### Cross-cutting Concerns
- [ ] 错误/退出码（serve code 0/2、kill code、resolve code 1/2）
- [ ] 原子写（registry tmp+rename `registry.ta:25-31`）
- [ ] 来源登记（tests/ORIGIN.md）
- [ ] 注入/可测性（CtlDeps/CtlOps fake 替换）
- [ ] 门禁（build/test/test-scenarios/smoke/origin-check/gate-integrity/test-corpus/smoke-real）

## Relevance to Task

本盘点给出 W3-1 的**完整改前基线**：
1. 当前 run.json 只有 8 个字段，缺 5 个原版字段、别名齐全但无规范字段；`status` 完全不在 run.json 而在 status.json/registry.json。
2. 写入集中在 `serve.ta`（`idfile_json` + `record_*`），读取散落在 `registry.ta`/`list.ta`/`resolve.ta`/`acp/client.ta`/`src/main.ta`，全部有精确行号锚点。
3. `now` seam 是 epoch-ms 字符串、`pid_start_time` seam 尚不存在；扩展 `CtlDeps`/`CtlOps` 是主要机械改动面。
4. 必须改的既有断言共 16 组（A–E），其中 ` acp`/` legacy` 后缀断言明确**不能改**；`only session added` 精确计数断言与 stale/stopped 词断言是必然失败的项。
5. 架构边界、依赖方向与集成链已列出，供规划器据此设计「run.json 唯一权威 + 状态词收敛 + 读者同步」的实施方案。