# 04 — session（原版 JSONL entry 格式）

## 1. 职责 / 非职责

**职责**：把消息、压缩、会话信息按原版 `messages.jsonl` 格式落盘；提供 `replay` 把日志折叠成可见消息与状态；提供快照写入与按 `snapshotRef` 读取；加载时从尾部窗口反向扫描并重建「快照 + 其后的 entry」。

**非职责**：不决定业务内容（agent 只发语义 payload）；不压缩文本；不做 branch/rewind/fork；不做跨进程锁 / fsync / O_APPEND（A5）；不读上层模块。

## 2. 可观测边界（黑盒视角）

| 观测点 | 形式 | 例子 |
|---|---|---|
| 输入 | `append_message(store, message)` / `append_compaction(...)` / `append_info(...)` | agent 只传语义字段，不传磁盘行字段 |
| 输出 | `Appended(seq, entry)` / `Replay(state)` / `Error(kind, detail)` | seq 由 actor 分配，严格递增 |
| 文件副作用 | `messages.jsonl` 首行 header + 后续 entry 行；`meta.json`；`compactions/compaction_<entryID>.jsonl`；`compactions/archived_NNNNN.jsonl`（A6） | 每行以 `\n` 结尾，只追加 |
| 不依赖 | llm / tools / agent / context / ctl / trace | — |

## 3. 契约

```ta
// 纯编码/重放层：modules/session/format.ta
fn encode_header(h) -> result.Result(String, Error)
fn decode_header(line) -> result.Result(Json, Error)
fn encode_entry(e) -> result.Result(String, Error)
fn decode_entry(line) -> result.Result(Json, Error)
fn replay(lines) -> result.Result(Json, Error)   // state = {messages,lastSeq,lastCompaction,...}
fn apply(state, entry) -> result.Result(Json, Error)
fn snapshot_text(messages) -> result.Result(String, Error)

// actor API：modules/session/actor.ta
fn append_message(store, message) -> Reply
fn append_compaction(store, summary, messages, archived, tokensBefore) -> Reply
fn append_info(store, name, title, timestamp) -> Reply
fn replay(store) -> Json
fn visible_messages(store) -> List(json.Json)
fn ensure_fully_loaded(store) -> Json   // 显式全量升级，同一会话只做一次
fn compaction_count(store) -> Int       // A5：/context 压缩计数，不读磁盘全文

// Fs seam（注入，全部 IO 经此，actor 之外无 file.*）
Fs(read, write, mkdir_p, read_range(path, offset, length), size(path),
   write_sync(path, text), append(path, text), lock(path) -> fd, unlock(fd),
   list_dir(path) -> List(String))   // A6：归档页计数，缺目录返回 nil
```

**磁盘格式**（与 `/Users/genius/project/ai/pkg/session/entries.go` 对齐）：

```json
{"type":"session","version":1,"id":"<session>","timestamp":"<now>","cwd":"<git-root>"}
{"type":"message","id":"<entryID>","parentId":null,"timestamp":"<now>","seq":1,"message":{"role":"user","content":[{"type":"text","text":"hi"}],"timestamp":0}}
{"type":"compaction","id":"<entryID>","parentId":"<prev>","timestamp":"<now>","seq":2,"summary":"...","snapshotRef":"compactions/compaction_<entryID>.jsonl"}
{"type":"session_info","id":"<entryID>","parentId":"<prev>","timestamp":"<now>","seq":3,"name":"...","title":"..."}
```

**不变量**：
- header 只在文件为空时写一次；后续 append 只追加，不重写历史（S1/S2）。
- 每条 entry 有真实 `id`、`parentId` 单链、`timestamp` 与 ai6 扩展字段 `seq`；原版忽略未知字段（S9/S11）。
- A5 写入：首次落盘（文件不存在/空）在 `<wal>.lock` 内写 `<wal>.tmp` → `fsync` → `rename`；常规落盘在同一锁内 `O_APPEND` 写一行 → `fsync` → 解锁。任何失败都解锁，错误不改变 state、不消耗 seq（S1/S8）。
- 重放把 entry ID 注入消息对象的 `entryId`；显式 `seq` 必须等于出现次序，无 `seq` 的原版历史行按出现次序兼容。
- 编码（header/entry/id/parentId/timestamp/seq/EOF 换行）全部发生在 session 侧；agent 侧不再出现 `seq/type/ts/payload` entry。
- **A6 归档分页**：`archived` 是 compaction 语义里被切掉的旧消息数组（原版 `AgentMessage` JSONL 形状）。owner 列出 `compactions/` 中以 `archived_` 开头的条目数 N，写 `archived_%05d.jsonl`（N+1，从 00001 起），每行一条消息、无 header、不分页切分；先 `mkdir_p` 再 `write`。归档是新增文件，`messages.jsonl` 不改写（S6）。
- 归档失败（列目录/编码/建目录/写文件）只经注入的 warn 回调记一条并返回；快照与 compaction entry 照常写，压缩不阻断。写失败时没有半截归档页。

## 4. 状态归属与并发

- 一个 session = 一个单 owner actor，独占 `messages` 状态与写序列化；调用方只持有 `Pid`。
- `format.ta` 是无副作用的纯函数；测试可直接喂 lines 校验字节与状态。
- 单 owner actor 串行化同会话写入；跨进程由 `<messages.jsonl>.lock` 上的 `flock(LOCK_EX)` 互斥（原版 `withFileWriteLock` 语义：阻塞等待，fd 关闭/进程退出自动释放）。锁文件持久存在，不是 `messages.jsonl` 的 session 子目录，加载侧不把它当损坏文件。
- 快照写入失败返回 `Error("snapshot-write")` 且不追加 compaction entry；WAL 写失败不改变 state、不消耗 seq。归档写失败不返回错误（原版 `saveArchivedMessages` 只 warn 并返回空路径）。
- **原版检索边界（实测）**：原版 `ai history` 读 `messages.jsonl` 与 `compaction_<id>.jsonl`，**不索引 `archived_*.jsonl`**（`pkg/session/history.go:214-288`）。L3 探针：被压缩的文本仍在 WAL，原版 `ai history search` 能命中；向归档页追加只在归档页出现的唯一 marker 后，同一 CLI 检索输出为空（exit=0）。归档页按原版 schema 写出，已由 W8 交付的 `ai history` CLI（G8.5 发布门）读取；不能声称原版 `ai history search` 已能命中“只在归档页”的文本。

## 5. 行为规则

- **R4.1** 追加先编码再写；成功才发 `Appended(seq)`，失败发 `Error("write"|"too-large"|"bad-entry"|"lock")` 且 actor 继续可用。
- 追加工具批次仍使用普通 assistant 消息记录。`Appended` 是调用方允许启动 worker 的确认；下游不得以通知事件代替确认（S13、R6.8）。
- **R4.2** 尾部半行被跳过，返回此前完整前缀，不报错。
- **R4.3** 显式 `seq` 不连续返回 `Error("seq-gap", want, got)`；没有 `seq` 的历史行按出现次序兼容。
- **R4.4** `message` entry 追加一条 hydrated message；`compaction` 追加 entry 并把快照路径记到 `lastCompaction`。
- **R4.5** `session_info` entry 更新 `name`/`title`，不动 messages。
- **R4.6** 每 N 条 entry（默认 100）写一次快照；文件名用真实 entry ID：`compactions/compaction_<entryID>.jsonl`，绝不覆盖。
- **R4.7** 读取快照按 entry 的 `snapshotRef` 解析，不拿 entry ID 拼名；缺快照时 warn 一次，lazy 加载退化为 `[Previous conversation summary]\n\n<summary>` 前缀重建（不是完整历史回放）。
- **R4.8** 根目录是 `~/.ai/sessions/--<sanitized-git-root>--/<uuid>/`（A2）；session 目录惰性创建，纯客户端命令不留空目录。
- **R4.9** timestamp 由注入的 `now()` 或语义 payload 的显式 `timestamp` 决定；测试固定常量以做字节级断言。
- **R4.10** 同一 lines 列表重放 100 次得到相同状态（确定性）。
- **R4.11** agent 写出的消息形状唯一：工具结果恒 `role:"toolResult"` 且带 `toolName`、`toolCallId`；assistant 消息恒带 `stopReason`。这些是语义 payload 字段，不夹带磁盘行字段。
- **R4.12** 遇到无 `id/parentId/timestamp` 的历史行（`{"type":"message","message":{…}}`）跳过并 warn，不迁移、不崩。
- **R4.13** content block 含未知 `type` 时至少 warn 一次，不静默丢内容。
- **R4.14** 常规加载先单独预读 8KB header，再从文件末尾取 256KB 窗口反向扫描；窗口首行被截断或落在 header 上时丢弃，找不到 compaction 就按 256KB→512KB→1MB…翻倍，覆盖全文件后退化为全量加载。
- **R4.15** 找到最近 compaction 后按它的 `snapshotRef` 读快照，用与全量 replay 相同的合成 entry ID（`<compactionID>:snap:<i>`）和线性 `parentId` 链重建，再拼接窗口内 compaction 之后的 entry；首个 recent entry 的 parent 不在已加载集合时改指 compaction。可见序列的 role/content/entryId/parentId 与全量路径逐条相等。
- **R4.16** 加载 IO 只经注入的 `Fs.read_range/read/size`；real deps 使用 TinyActor `file.read_range/file.stat`，禁止「读全文再切片」或 `tail` 外部命令。A5 后 lazy 态的 `log_text` 只是重建的规范子集，绝不当磁盘 base 回写；写入直接在锁内追加新行，不触发全量读（S12 正交）。
- **R4.17** `EnsureFullyLoaded` 只给需要完整历史的三条入口用：`/messages` 的 index→entryId 解析、`ai history`（ACP `loadSession`）、HTML 导出；同一会话只全扫一次（`fullyLoaded` 标志），后续调用直接返回缓存状态。**压缩不在其中**：压缩只处理当前可见上下文（最近快照 + 其后 entry），与原版 `buildSessionContext`/`compactNow` 一致。
- **R4.18** 边界不崩：窗口切在行中间、切在 legacy 行、文件只有 header、header 缺失（老文件）均有向量；legacy 行跳过并 warn，空文件 / 无 header 返回空 state。
- **R4.19** 常规写只追加一行：不 `read` 全文、不整段 `write`；`fsync` 在 `append` 内、返回调用方之前完成。首次落盘走 `.tmp` + `fsync` + `rename`，与原版 `rewriteFileLocked` 对齐。
- **R4.20** `/context` 的压缩数从 session actor 的可见 WAL 计数取得，不再由 `cmd_wal_text` 全文读取 `messages.jsonl`。

- **R4.21** 归档按 `archived_` 前缀条目数计数，序号 5 位从 00001 起；每次 compaction 写一页，页内行数等于本次 `archived` 数组长度（原版 `saveArchivedMessages` 无页大小上限）。
- **R4.22** 归档每行是原版 `AgentMessage`（`role/content/timestamp`，可选 `toolCallId/toolName/toolCalls/metadata/entryId`），无 session header；`entryId` 由 WAL replay 注入（S9，原版 `AgentMessage.EntryID` 同名字段），真实语料里未设置时自然缺失；`metadata.kind`（如 `compaction_hint`、`tool_result_archived`）原样保留。ai6 普通用户/助手消息仍不主动写 `metadata.kind`（缺失即普通消息），`compaction_hint` 的产出属 Phase C。
- **R4.23** 归档写失败只 warn 一条，compaction 仍成功追加 WAL 与快照；不产生部分页。

## 6. 错误与边界

- 文件不存在或为空 → 空 state，`lastSeq=0`。
- header 缺失或 version 不识别 → 拒绝加载，不猜测。
- 单条 entry 超 4MB → `Error("too-large")`，文件不变。
- `meta.json` 字段按 A2 原版形状写（`workspace`/`currentWorkdir`/`role` 可选）。
- 并发写同一会话由 `.lock` 上的 `flock(LOCK_EX)` 互斥：第二个写者阻塞等待，拿到锁后继续；锁不可用时返回 `Error("lock", wal_path)`（fake seam 的非阻塞冲突语义），不静默截断。

## 7. 验证

17 个 WAL 向量在 `tests/vectors/session/wal/`，由 `tests/session_test.ta` 执行；纯格式向量在 `tests/vectors/session/format/`。覆盖：字节、半行、seq-gap、bad-entry、确定性、compact、快照等价/缺失、meta-only、追加顺序、显式 ts、目录隔离、路径、meta.json、legacy 加载、未知 block warn。另有 A4 inline 验收断言：10 万行只读尾部字节数、三类文件等价、256KB→512KB→1MB 翻倍、四种边界、`EnsureFullyLoaded` 只扫一次，以及 `AI6_CORPUS_LIST` 指定的 24 份真实会话回归。A5 inline 断言：append IO 记账（文件/写入/读取字节、fsync 次数、锁/解锁次数）、lazy 态直接追加、半行截断完整前缀、两个 writer 并发 seq/parent 链、`.lock` 冲突返回 `Error("lock")`。A6 inline 断言：归档行形状 / metadata.kind 原样 / 无 header / 两页连续编号 / 非 `archived_` 文件不计数 / 写失败仍压缩并 warn / WAL 仍追加，以及 `agent/compaction` 向量里的 archived 语义字段。

运行：`make test-module M=session` 与 `make test-module M=session_format`。

### 规则 → 向量覆盖

| 规则 | 向量 |
|---|---|
| R4.1 | `session/wal/append-order`, `session/wal/bytes`, `write-failure`（inline） |
| R4.2 | `session/wal/partial-line` |
| R4.3 | `session/wal/seq-gap` |
| R4.4 | `session/wal/compact-apply` |
| R4.5 | `session/wal/meta-only` |
| R4.6–R4.7 | `session/wal/snapshot-equivalence`, `session/wal/snapshot-missing` |
| R4.8 | `session/wal/isolation`, `session/wal/paths` |
| R4.9 | `session/wal/explicit-ts` |
| R4.10 | `session/wal/replay-deterministic` |
| R4.12 | `session/wal/legacy-load` |
| R4.13 | `session/wal/unknown-block-warn` |
| R4.14–R4.16 | `lazy/bytes`, `lazy/doubling`, `lazy/boundary-*`（inline） |
| R4.17 | `lazy/ensure-*`（inline） |
| R4.18 | `lazy/boundary-*`, `real-corpus/*`（inline） |
| R4.19 | `append-io`, `lazy-append`, `append/crash-prefix`, `concurrent`, `lock-conflict`（inline） |
| R4.20 | `deps/context-count`（inline） |
| R4.21–R4.23 | `archive/*`（inline：`tests/session_test.ta`）、`agent/compaction` |

R5c 补充向量（语义 payload 形状与落盘时机）：`tests/vectors/agent/r5c-tool-shape.json`、`tests/vectors/agent/r5c-abort-tool-wal.json`、`tests/vectors/scenarios/r5c-abort-wal.json`。

## 8. 与原版的锚点

- `pkg/session/entries.go`：header/entry 字段、entry type 常量、`snapshotRef` 解析。
- `pkg/session/session.go`：append-only 写入、快照命名、目录 sanitize；A5 的 `persistEntryLocked` / `rewriteFileLocked` / `withFileWriteLock` 是锁、首次 rename、常规 append+fsync 的锚点。
- `pkg/compact/compact.go:592-635`：归档分页规则与写失败只 warn；本任务只补落盘，不做 `archiveNote` / `compaction_hint` 策略（Phase C）。
- `pkg/session/history.go:214-288`：原版 history 的数据源，不含归档页；ai6 不声称通过原版 CLI 检索归档页。
- 有意偏离（见 `tests/ORIGIN.md`）：追加 `seq` 与线性 `parentId`；快照写入名用真实 entry ID（读取仍按 `snapshotRef`）；不支持 fork/rewind/branch_summary。
- 原版 `pkg/session/lazy.go`：256KB 窗口翻倍、跳过首条不完整行、header 单独预读、按 `snapshotRef` 读快照；ai6 的快照重建采用合成 ID 前缀以保证 lazy 与全量可见链逐条相等。

## 9. 模块 done 判据

17 个 WAL 向量 + 12 个 format 向量 + A4/A5/A6 inline 验收断言 PASS；加载与写入 IO 全部经 Fs seam；agent 侧无 `WalEntry`/磁盘行字段；旧 `modules/session/{types,wal,state}.ta` 已删除；没有 import 任何上层模块。