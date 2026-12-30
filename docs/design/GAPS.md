# 设计契约 vs 现有实现 —— 缺口总表（施工单）

> Historical porting checklist. See [current contracts](README.md) and GitHub issues for current work. Numbered decisions refer to the [historical porting decision log](https://github.com/tiancaiamao/ai/blob/048082910b859c8d12e042c1f7e0cf208f27261d/6/docs/upstream/DECISIONS.md).


> 写于 2026-11-27，输入是 `docs/design/*.md` 11 篇契约（已由用户逐条确认）与当前 `modules/` `src/` 代码。
> 用法：这是实现的施工单，不是结论。每条缺口都能追溯到某条契约条款；改完必须回到四门
> （`make build` / `test` / `test-scenarios` / `smoke` / `origin-check`），并同步 `tests/ORIGIN.md`。
>
> 原则：
> 1. **契约优先**。缺口表里写的是「目标行为」，怎么实现由执行者决定；但目标行为不许打折，
>    也不许用「自洽但不等价」的实现替代（`test-strategy.md` §6）。
> 2. **顺序不可随意调换**。§2 给的是依赖序，违反依赖序会出现「命令可用但语义假」的中间态。
> 3. **不做清单见 §5**。缺口 ≠ 待办：明确不做的项也列在里面，避免下一轮重新讨论。

---

## 1. 缺口密度概览

| 契约文档 | 缺口条数 | 性质 |
|---|---|---|
| `architecture.md` | 9 | 结构性（单内核、单协议、Hub） |
| `session-and-resume.md` | 13 | 地基，格式 + lazy 加载 |
| `context-management.md` | 12 | 压缩语义整体缺失 |
| `prompt-injection.md` | 13 | 前缀缓存机制整体缺失 |
| `rpc-protocol.md` | 8 | 与 architecture 重叠，协议面 |
| `agent-control.md` | 10 | 控制面命令实现 |
| `env-and-slash.md` | 9 | 命令面 + `/env` |
| `role-and-instructions.md` | 11 | role 装配 + AGENTS.md |
| `history-cli.md` | 8 | 依赖 session / run 元数据 |
| `test-strategy.md` | 6 | 门禁强度 |
| `security-and-simplification.md` | 8 | 与 `/env` 高度重叠 |

去重合并后得到 **W1–W9 九个工作流、82 条施工项**（下表 G 编号）。重叠项只在主属工作流里出现一次，
其他文档的表述以交叉引用保留在各篇 §缺口表。

---

## 2. 工作流与依赖序

```
W1 会话存储（格式 + lazy）           ← 地基，其他全部依赖
   ↓
W4 agent 单内核 + 双层循环 + 水合    ← 依赖 W1
   ↓
W2 transport + ACP 单协议 + Hub      ← 依赖 W4 的事件面
   ↓
W3 控制面（ls/send/watch/kill）      ← 依赖 W2
   ↓
W5 prompt 前缀（skills/AGENTS/指纹） ← 依赖 W4
   ↓
W6 上下文压缩（真 ask/canary/模板）  ← 依赖 W1 + W5（压缩请求形状复用正常前缀）
   ↓
W7 命令面 + 安全（/env, slash）      ← 依赖 W2（回复走 ACP）
   ↓
W8 /resume 完整水合 + history CLI    ← 依赖 W1 + W3 + W6（归档为前提）
   ↓
W9 测试门禁（覆盖率门、规则↔向量）   ← 贯穿；覆盖率门最后补
```

硬顺序约束（违反即返工）：

1. **W1 的 entry 格式先定**，因为 W6 的压缩 entry、W8 的归档都写在同一批文件里。
2. **W1 的 lazy loader 与格式同时做**：先做格式再补 lazy 会导致长会话跑不动（用户明确要求）。
3. **W4 先于 W2**：单协议只有在「一个 session 一个 actor」成立后才有意义，否则 hub 要照顾 per-turn actor 的生命周期。
4. **W5 先于 W6**：压缩请求必须复用正常 turn 的前缀，否则前缀缓存命中率归零（`prompt-injection.md` §8 C4）。
5. **W7 的 `/env` 必须在 S4 修复之后**：命令回复若仍进 replay entries，secret 会落进历史。

---

## 3. W1 —— 会话存储：原版格式 + lazy 加载

契约：`session-and-resume.md` S1–S12（尤其 S11 双向可读、S12 尾部加载）。

| ID | 施工项 | 目标行为 | 现状锚点 | 验收向量 |
|---|---|---|---|---|
| G1.0 | **base 目录切到 `~/.ai`** | 会话根 / run 根 / skill-stats / skills 根全部用 `~/.ai`（与原版共用）；`src/` `modules/` 与 e2e 里的 `~/.ai6` 引用清零，只保留启动迁移提示 | 已实现（A2 base/paths/flags；A6 启动提示；A9 清理 e2e 与模块文档） | `src/ modules/` 活动路径 grep `~/.ai6` 仅剩 `src/deps.ta:324` 迁移提示一处；历史 fixture 与历史记录（`docs/archive/e2e-findings.md`、the porting study at the pinned revision、`docs/analysis-*` 等）按 `tests/ORIGIN.md` 登记保留。**注：原版 `ai ls` 看到 ai6 run 属控制面形制问题（G3.1 `run.json`），不属 W1** |
| G1.1 | 目录 sanitize | `git rev-parse --show-toplevel` → `Clean` → 去前导 `/` → `/`/`\`/`:` 换 `-` → `--<path>--`；非 git 回退 cwd；linked worktree **各自**目录（原版实测行为，见契约 S3/O1） | 已实现（A2：`modules/session/wal/paths` 向量 + `src/deps.ta` git 根注入） | 向量：多组路径 → 目录名；同一 repo 两个 worktree → **不同**目录 |
| G1.2 | header 行 + entry 形状 | 首行 header（含 version/id/timestamp/cwd），entry 用 `type/id/parentId/timestamp` + payload | 已实现（A3：`modules/session/format.ta` + `actor.ta`） | 原版 fixture 逐字段比对 |
| G1.3 | 五类 entry | `session` / `message` / `compaction` / `branch_summary`（不产出，仅兼容读）/ `session_info` | 已实现（A3：五类 entry，`branch_summary` 仅兼容读） | 读原版会话不报错、写出的 entry 原版可读 |
| G1.4 | `meta.json` | `workspace` / `currentWorkdir` / `role` 等字段落盘，角色与 cwd 可恢复 | 已实现（A2：`modules/session/actor.ta` + `tests/vectors/session/wal/meta.json`） | 写入后原版 `ai ls` 显示正确 workspace |
| G1.5 | **lazy 加载** | 从文件尾部 256KB 窗口反向扫描找最后 `compaction`，只重建「快照 + 其后 entry」；无 compaction 才全量 | 已实现（A4：尾部窗口扫描 + 快照重建 + 翻倍窗口）；向量 `lazy/bytes`、`lazy/doubling`、`lazy/boundary-*`、`real-corpus/*`（A9 修好空跑 bug） | 向量：10 万行伪造会话，加载耗时/读取字节数与文件大小基本无关 |
| G1.6 | `EnsureFullyLoaded` | 仅 `/messages` 索引解析、`ai history`、导出等入口显式升级全量，且只扫一次（**压缩不在其中**：压缩只针对可见上下文，与原版一致） | 已实现（A4：`ensure_fully_loaded`；A6 eval D2 确认压缩路径不加全量加载） | 同 G1.5 的反向断言（全量路径被记录） |
| G1.7 | 快照落盘 | `compactions/compaction_<entryID>.jsonl` 命名与内容 | 已实现（A3：`compactions/compaction_<entryID>.jsonl`） | 命名与内容向量 |
| G1.8 | 追加写 + 锁 + fsync | 每次写只 append，不整段重写；`.lock` 互斥（阻塞等锁） | 已实现（A5：`append` + `flock` + fsync；首次落盘 `.tmp`+rename）。固定 `<wal>.tmp` 为已登记偏离（`tests/ORIGIN.md:767`） | 并发两写者不互相截断（A5/A8 双进程实测阻塞 2.5s） |
| G1.9 | 消息 metadata | `metadata.kind`（含 `compaction_hint`/`tool_result_archived`/`canary`/`runtimeState` 读侧兼容）/ `entryId` 注入 / 结构化 `toolResult` | 读侧与回放已实现（A6 复查表）；**产出**侧 `compaction_hint` 与 agent 侧原版 `toolCalls` 形状归 G6.6/G6.13 | 原版 fixture 往返 |
| G1.10 | 归档分页 | `archived_%05d.jsonl`，按 `archived_` 前缀计数 +1，无页容量上限，写失败只 warn | 已实现（A6：`modules/session/actor.ta`；L3 实测 00001/00003） | 归档页形状与原版逐字段一致；检索由 ai6 history CLI（W8）提供（原版 CLI 不读归档页，A6 eval D1 裁定） |
| G1.11 | `toolout/` 全文 | 长工具输出全文落盘，消息里留 marker + 路径 | `modules/tools/exec.ta:36-47`（仅截断） | marker 可解析 → 文件内容一致 |
| G1.12 | 兼容外壳 | 启动时检测旧 `~/.ai6`，只提示不迁移（全仓**活动**引用仅剩 `src/deps.ta:324`；历史引用见 ORIGIN） | 已实现（A6：`legacy_base_hint` + `legacy-hint` 向量，清单/mtime/sha 实测不变） | 启动日志向量 |

---

## 4. W4 —— agent 单内核 + 双层循环 + `session/load` 水合

> **W4 收口状态（2026-11-30，W4-1…W4-6 六棒全部验收）**：
> - G4.1 **已达成（ACP 与 ctl 两条路径）**：`src/main.ta` 独占 registry（`sid → Pid`）+ broker；同一 sid 连续 prompt（含忙时排队）复用同一常驻 actor，`actor_pid` 只在 trace。证据 `acp/queued-actor-continuity`、`acp/actor-reap`（10 次 prompt pid 集合恒 1）、真实 ACP 三次 prompt 同 pid。
> - G4.2 **已达成并有真模型向量**：`tests/e2e/cases/w4-g4-2-double-loop-real.json`（3 次工具调用 → `llm_requests=4`、`_turn_end=1`、`trace turn|E=1`）。原版 `events.jsonl/agent_end` 在 ai6 无对应落盘，作为 WARN 登记。
> - G4.3 **已达成并有真模型向量**：`w4-g4-3-max-turns-real.json`（`AI6_MAX_TURNS=2` 进程级注入，无 wire 字段，D4）→ `llm_requests=2`、`TurnEnd(max_turns)=1`、WAL `max turns reached`、无第三次请求。
> - G4.4 **已达成**：`session/load` = 水合（lazy `session_actor.replay(store)` → `hydrate.decode_history` → 目标 sid 自己的 actor）+ UI replay（顺序/内容/跳过 summary 不变）。真实预演通过：`/compact` 后重启 `session/load`，首个请求含压缩摘要、不含早期 sentinel，replay 帧完整，`actor_pid` 不变（`/tmp/W45-real5.log`）。
> - G4.5 **已达成（不新增 turn 级 cancel entry，D3）**：真模型 `w4-g4-5-cancel-real.json` → `stopReason=cancelled`、`_turn_end=1`、WAL 尾 `assistant(tool_calls)` + 合成 `Command canceled.` toolResult，`tool_call_t < cancel_t`。
> - G4.6 **已达成并有真模型向量**：`w4-g4-6-ordering-real.json` 三次 prompt，`_turn_end` 时 WAL 已含最终 assistant 文本、response 帧不早于 `_turn_end`（3/3）。
> - idle timer（`modules/context/idle.ta`）真实装配零引用，按 D6 移出 W4，转 W6 债务。
> - 裁定：`.pge/w4-decisions.md`；审计：`.pge/w4-audit.md`；逐棒验收：`.pge/eval-W4-{1..6}.md`；交付说明：`.pge/w4-delivery.md`。



> **现状复核（2026-11-28，W4-AUDIT 逐行核实，锚点已漂移请以此为准）**：
> - G4.1 **双路径分裂**：ctl(`serve`) 路径已跨 turn 复用 actor（`src/deps.ta:869-899` 的 `wrapper_loop` 保留 `active` Pid）；
>   **ACP 路径每次 `session/prompt` 新建 actor**（`modules/acp/server.ta:213-224` → `src/main.ta:423` → `modules/agent/loop.ta:1010 run_turn`，`messages` 回 nil）。原锚点 `src/deps.ta:733-755` 已漂移（现为 `meta_cwd_loop`）。
> - G4.2 **已达成**：内层 `loop.ta:899` 无 TurnEnd，外层 `loop.ta:989-1008` 恰发一个。
> - G4.3 **已达成**：`loop.ta:745-776`，`maxTurns` 计内层工具回合；与原版「MaxTurns=2 → 2 次 LLM 调用」一致。
> - G4.4 **未达成**：`server.ta:159-184` 只向客户端 replay；从不用快照还原 agent `messages`；`src/main.ta:622-655` 丢 compaction summary 块。
> - G4.5 actor 内 cancel **已实现**（`loop.ta:944-951`），WAL/协议一致性未闭合（无 turn 级记录，`_turn_end.success` 恒 true）；按 `.pge/w4-decisions.md` D3 不新增 cancel entry，只补观测。
> - G4.6 **已达成**（ACP 路径）：WAL 同步落盘 → 内部 `TurnEnd` → `_turn_end` → result（`modules/acp/protocol.ta:552-565`）；「现状相反」已过期。
> - idle timer（`modules/context/idle.ta`）真实装配**零引用**，按 D6 移出 W4。
> - 裁定与棒次见 `.pge/w4-decisions.md`，审计全文 `.pge/w4-audit.md`。

契约：`architecture.md` I1/I5、`agent-control.md`、`docs/archive/tinyactor-rewrite-design.md` D7。

| ID | 施工项 | 目标行为 | 现状锚点 | 验收向量 |
|---|---|---|---|---|
| G4.1 | 一个 session 一个 actor | agent actor 跨 turn 存活，独占 `messages` / 队列 / cancel / idle timer | `src/deps.ta:733-755`、`modules/agent/loop.ta:959-963`（每 turn 新建） | 两次 prompt 之间 actor Pid 不变 |
| G4.2 | 双层循环边界 | 内层工具回合不发 `TurnEnd`；外层每 turn 恰好一个 `TurnEnd(reason)` | `modules/agent/loop.ta:959-963` | 向量：3 次工具调用的 turn → 恰好 1 个 `TurnEnd` |
| G4.3 | `maxTurns` 语义 | 计内层工具回合数，0 = 不限 | 待核（`modules/agent/loop.ta`） | 向量：maxTurns=2 时第 3 回合被截断 |
| G4.4 | `session/load` 水合 | 读 header/entries + 快照 → 还原 `messages` 与压缩结果，不把历史当新请求回放给 LLM | `modules/acp/server.ta:151-184`（回放 WAL） | 向量：load 后首次请求的 messages 等于还原结果，且不含原始全史 |
| G4.5 | cancel 语义 | 取消是 actor 内状态；`session/cancel` 后在途 turn 收敛为 `cancelled` | `modules/agent/loop.ta` + ctl 路径 | 向量：cancel 后 stopReason 与 WAL 一致 |
| G4.6 | 落盘顺序 | WAL → 内部 `TurnEnd` → ACP `_turn_end` → `session/prompt` response | 现状相反 | 顺序断言（三篇契约共享此条） |

---

## 5. W2 —— transport + ACP 单协议 + Hub

契约：`rpc-protocol.md` S1–S8、`architecture.md` I2/I3/I6、`docs/archive/tinyactor-rewrite-design.md` D8。

| ID | 施工项 | 目标行为 | 现状锚点 | 验收向量 |
|---|---|---|---|---|
| G2.1 | `Conn` 抽象 | stdio 与 Unix socket 同一套 framing，协议层不碰 fd | `src/acp_io.ta:1-4`（仅 stdio） | 同一组协议向量在两种 transport 下都通过 |
| G2.2 | Unix socket transport | `serve` 在 `~/.ai/runs/<id>/` 下开 socket | 未实现 | 连接成功 + 一帧往返 |
| G2.3 | Hub | 多客户端广播 + response 按 id 路由 + 每连接 replay 缓冲 | `modules/ctl/server.ta:182-260`（seq/subscriber 广播，无按 id 路由） | 两客户端并发 request 各自拿到自己的 response |
| G2.4 | ctl JSONL 退场 | `ls/send/watch/kill` 改 ACP client；旧路径保留只读兼容期 | `modules/ctl/protocol.ta:1-2`、`src/transport.ta:1-3` | 无 JSONL 帧产生；旧 run 目录仍可展示 |
| G2.5 | 方法面收敛 | 恰 6 个可路由方法 + 3 别名；未知方法 `-32601` | `modules/acp/server.ta` | 方法表向量 |
| G2.6 | 错误码 | 只用 `-32600/-32601/-32602`；解析失败不用 `-32700` | 待核 | 错误帧向量 |
| G2.7 | `initialize` 能力 | `protocolVersion:1` + `loadSession`/`embeddedContext`；catalog 三拼写 | 部分实现 | 逐字段比对 |
| G2.8 | `ai acp` 注册 run | `ai acp` 也注册 run.json + socket，`ls` 可见 | `modules/ctl/registry.ta:107` | `ai ls` 输出含 acp 启动的 run |

**交付状态（2026-12-01，W2 全部收口）**

| ID | 状态 | 交付物 | 验收 |
|---|---|---|---|
| G2.1 | ✅ | `modules/transport/{framing,conn}.ta`、`src/transport_stdio.ta` | `.pge/eval-W2-1.md`（PASS_WITH_RISKS） |
| G2.2 | ✅ | `modules/transport/unix.ta`、`modules/ctl/paths.ta#acpSocket` | `.pge/eval-W2-3.md` |
| G2.3 | ✅ | `modules/transport/hub.ta`（按 id 路由 / 广播 / replay） | `.pge/eval-W2-2.md` |
| G2.4 | ✅ | `modules/acp/client.ta`；新 run 0 条 ctl 帧，旧 run 只读兼容 | `.pge/eval-W2-4.md`（PASS）、`.pge/eval-W2-5.md` |
| G2.5 | ✅ | `modules/acp/server.ta` 方法表 | W2-3/W2-5 门禁 |
| G2.6 | ✅ | `modules/acp/protocol.ta` 错误码 | W2-1/W2-5 门禁 |
| G2.7 | ✅ | `initialize` 能力 + catalog 三拼写 | W2-3 验收 |
| G2.8 | ✅ | `ai acp` 注册 run.json + `control.sock` | W2-3 验收（真 kill -9 后 stale 重建） |

真实端点门：`HOME=/Users/genius make smoke-real` exit 0（`tool calls=2 … ToolEnd(ok)=2 TurnEnd=['done']`），`make test-corpus` 24/24 一致。

遗留债务 30 条（含 4 条「待 W3」：legacy TCP listener 保留、legacy `send` 收口语义、`HistoryTurnEnd` stopReason 全集、`TokenUsage` 语义挪用）见 `.pge/eval-W2-5.md`「W2 遗留债务 → W3 输入表」。

---

## 6. W3 —— 控制面

契约：`agent-control.md` S1–S10、A4/A5。

| ID | 施工项 | 目标行为 | 现状锚点 | 验收向量 |
|---|---|---|---|---|
| G3.1 | run 目录形制 | `~/.ai/runs/<id>/{run.json,events.jsonl,control.sock}` | `modules/ctl/paths.ta:10-42`（`id.json`+`status.json`+loopback） | 目录快照比对 |
| G3.2 | `ls` 扫目录 | 扫 `runs/*/run.json`，不依赖索引；状态集收敛（无 `stopped`/`stale` 臆造态） | `modules/ctl/registry.ta:1-13`（registry.json，上限 5） | 6 个 run 也能全列出 |
| G3.3 | `send --wait` | 等 ACP `_turn_end`，不是 ctl `TurnEnd` | `modules/ctl/client.ta:47` | 事件顺序向量 |
| G3.4 | `watch --since` | 走 `events.jsonl` 文件旁路；`--follow` 优先 | `src/main.ta:290-291` | 断线重连不丢事件 |
| G3.5 | `kill` 顺序 | ACP cancel → 等收敛 → SIGTERM → 补偿 | `modules/ctl/kill.ta:30-40` | 三层 fallback 向量 |
| G3.6 | 控制面事件 | 用 ACP `session/update` 取代 ctl `TurnStart/TurnEnd/...` | `modules/ctl/protocol.ta:44-85` | 事件映射表向量 |
| G3.7 | subagent 控制 | 【W12-1 已移除并发上限】id-file、`~/.ai/runs/$RUN_ID/subagent` 登记；无并发 run 上限（原版行为），任意数量 live subagent 放行 | `modules/ctl/registry.ta` | 向量：多 live subagent 并发放行（`ctl/no-run-limit`） |
| G3.8 | `/steer` | skill 展开 + steering-mode pending 检查 | `src/deps.ta:1361-1370` | 向量：pending 时 steer 被拒/排队 |
| G3.9 | watch/events 的 `__seq` | 每条事件带单调 seq 供 `--since` 使用 | 未实现 | seq 单调性向量 |

---

## 7. W5 —— prompt 前缀与注入

契约：`prompt-injection.md` S1–S12、C1–C9；`role-and-instructions.md` S1–S10；`docs/archive/tinyactor-rewrite-design.md` D11。

| ID | 施工项 | 目标行为 | 现状锚点 | 验收向量 |
|---|---|---|---|---|
| G5.1 | 真实 `ctx_build` | 产出 system prompt 前缀（不再恒等） | `src/deps.ta:1655` | 前缀内容向量 |
| G5.2 | 注入顺序 | instructions → skills 之外的顺序按 Q7：**skills 先于 instructions** | `docs/modules/06-agent.md:102`（写反） | 前缀字节序断言 |
| G5.3 | AGENTS.md | 两级查找 `<cwd>/.ai/AGENTS.md` + `<cwd>/AGENTS.md`，不递归、不截断，`.ai/` 遮蔽 | 未实现 | 四级目录 fixture 向量（父目录文件不生效） |
| G5.4 | `<agent:skills>` / `<agent:instructions>` | 两个块按序注入 | 未实现 | 块存在性与顺序 |
| G5.5 | prefix 冻结 | 按 session + cwd 冻结，重建 key 明确 | `src/deps.ta:1555-1558` | 同 session 两次请求前缀相同 |
| G5.6 | skill stats / rank | stats 累积 + 衰减 + rank + topN=10 + pinned + 探索位 | `modules/tools/skills.ta:111-139`（字典序取 5） | 排序向量（含并列与 pinned） |
| G5.7 | runtime_state | 作为消息持久化，只出现在前缀之后；旧 runtime_state 清理 | `modules/context/types.ta:17-20`（仅展示层跳过） | 前缀未被破坏 + 清理断言 |
| G5.8 | thinking 分支 | 非 reasoning 模型把 thinking 指令追加到 system | `modules/llm/providers.ta:92-106` | 两条 provider 路径向量 |
| G5.9 | 指纹与指标 | 逐请求前缀指纹 / miss 原因 / `diverge_index` / `cache_read` 上报 | 未实现（`Usage` 无 cached 字段） | trace 字段断言 |
| G5.10 | 工具定义顺序 | 稳定顺序 + 回归测试固化 | `src/deps.ta:1625-1632`（稳定但无契约） | 顺序哈希向量 |
| G5.11 | role 装配 | `meta.role` 恢复 + mismatch warning；`--role` 不存在报错不回退 | `src/deps.ta:1542-1546` | 向量：错 role 名 → 硬错误 |
| G5.12 | role 目录来源 | 读 `$HOME/.ai/roles/<name>/`（含符号链接），不内建 | `modules/ctl/serve.ta:72-74`（固定 coder） | 符号链接 role 可加载 |
| G5.13 | per-role skill-stats | stats 写 `<role>/skill-stats.json` | 仅全局 | 两个 role 互不影响 |

---

## 8. W6 —— 上下文压缩

契约：`context-management.md` S1–S14、`docs/archive/tinyactor-rewrite-design.md` D10。

| ID | 施工项 | 目标行为 | 现状锚点 | 验收向量 |
|---|---|---|---|---|
| G6.1 | 真 ask-LLM | `ctx_ask` 真发请求（超时 10min / 2min 两档语义） | `src/deps.ta:1669`（`fn(){true}`） | fake LLM 断言收到 ask 请求 |
| G6.2 | 摘要模板 | 官方 64 行模板 + thinking 兜底 | `modules/context/compact.ta:308-325`（固定一句话） | 模板逐行比对 |
| G6.3 | canary | 生成 → 校验 → 清理；**失败不重试、不二次压缩** | 未实现 | 失败路径向量（canary 留在历史） |
| G6.4 | 切分 | token 预算切分 + 30% 强制切；不按固定 `keepRecent=5` | `modules/context/types.ta:27-31` | 切点向量 |
| G6.5 | 压缩请求复用前缀 | 压缩 turn 的请求前缀与正常 turn 一致 | `src/deps.ta:787-793` | 前缀哈希相等 |
| G6.6 | 归档 + hint | 写 `archived_*.jsonl`（**A6 已完成落盘**：`archived_%05d`、无页容量、写失败只 warn），留 `compaction_hint` 与 `ai history` 指引 | 归档：`modules/session/actor.ta`（A6 ✅）；hint/指引：**未实现**（`modules/context/compact.ta:327-346` 只有 ASK_TAIL 文案） | 归档文件 + 提示文案 |
| G6.12 | `/compact` 替换 agent 上下文 | 压缩后 agent 内存上下文换成「摘要 + keepRecent」，后续请求不再携带已被切掉的旧消息（原版 `pkg/app/rpc_message_handlers.go:37-38` 会替换） | 现状只写 WAL compaction entry，agent 内存不变（A6 eval 实测 request#5/#6 仍含旧消息） | 压缩前后请求体：旧消息不再出现，前缀保持稳定 |
| G6.13 | agent 压缩语义保真 | 交给 session owner 归档的消息要保留原版 `AgentMessage` 形状：`entryId`、`metadata`、工具调用在 content block 内（现状 `loop.ta` 顶层 `toolCalls` 非原版字段，Go decoder 忽略可读但不等价） | `modules/agent/loop.ta:441-460,806` | 归档行与原版 fixture 逐字段比对 |
| G6.14 | `archived` 语义体积上限 | 一次压缩携带的被切消息可能 500 条 / p95≈4.85MB（真实语料抽样）；需定条数或字节上限 / 分片策略，避免单条 actor 消息过大 | A6 实测（`.pge/eval-A6.md` §Acceptance 7） | 上限边界向量 |
| G6.7 | 阈值模型 | 按原版阈值决定是否压缩（含 provider 差异） | 待核 | 阈值边界向量 |
| G6.8 | idle 压缩 | timer + epoch 防竞态，接进真实装配；TTL 表按 provider | `modules/context/idle.ta:10-36`（未接线） | 假时钟向量 |
| G6.9 | `/compact` 三态 | 同步 / streaming queued / 拒绝 | `src/deps.ta:1314-1329` | 三态向量 |
| G6.10 | compactor 包装 | 模型 / session 切换时同步 prefix 与 thinking | `src/deps.ta:1636,1655-1669` | 切换后前缀重建断言 |
| G6.11 | 模块文档纠偏 | `docs/modules/05-context.md` 的「history 不可召回」与 I7 冲突，须改 | `docs/modules/05-context.md:7,48,101` | 文档一致性检查（origin-check） |

---

## 9. W7 —— 命令面与安全

契约：`env-and-slash.md` S1–S12、`security-and-simplification.md` S1–S14、DECISIONS §Q10。

| ID | 施工项 | 目标行为 | 现状锚点 | 验收向量 |
|---|---|---|---|---|
| G7.1 | S4 公共回复路径 | 命令回复不再进 replay entries、不再广播 | `modules/ctl/server.ta:120-125,191-195` | 回复后历史不增长 |
| G7.2 | slash catalog 补 `/env` | 命令表 + 参数解析 | `modules/commands.ta:65-87` | catalog 快照 |
| G7.3 | AST 提取注入键 | 只从命令 AST 提取 env 注入（不是正则扫字符串） | 未实现 | 向量：引号/管道/注释边界 |
| G7.4 | `ExecCtx` env 字段 | 工具层可传自定义 env | `modules/tools/types.ta:20-24` | bash 收到 env |
| G7.5 | 回复形状 | `stopReason:end_turn` + `_meta.commandResult` | `modules/ctl/server.ta:112-125`（`{"queued":true}`） | 帧形状向量 |
| G7.6 | allow-list 后回退 | 未注册 `/xxx` 按 prompt 处理 | `modules/ctl/server.ta:128-131` | 向量：`/notacmd` 当普通文本 |
| G7.7 | `SUDO_PASSWORD` | 规范名读取 + sudo rewrite + `sudo -n` | 未实现 | 注入表向量 |
| G7.8 | secret 边界 | 值不入历史、不入 trace、不进 replay | 同 G7.1 | 日志扫描无明文 |
| G7.9 | `/env` 作用域 | 会话级 vs 请求级的生命周期 | 未实现 | 跨 turn 生效范围向量 |

---

## 10. W8 —— `/resume` 与 `history` CLI

契约：`session-and-resume.md` S8/S9、`history-cli.md` H1–H11。

| ID | 施工项 | 目标行为 | 现状锚点 | 验收向量 |
|---|---|---|---|---|
| G8.1 | `/resume` 四步水合 | 切 session → 恢复 CWD → 重建 prefix → 重建 compactor | `src/deps.ta:1406-1419`（只切 id） | 四步各一条断言 |
| G8.2 | resume 列表来源 | 扫会话目录（含 workspace/role/时间） | 已实现（W8-2，`modules/session/catalog.ta`） | 列表快照 |
| G8.3 | `run → session` 映射 | run 元数据带 session id | `modules/ctl/types.ta:46,155-166` | `ai ls` 显示 session |
| G8.4 | `history` 子命令 | 四种 action + 有界输出 + 列头 + truncated 标记 | `src/main.ta:44-45` | CLI 输出契约向量 |
| G8.5 | 归档前提 | 无归档则命令不发布（避免「可用但搜不到」） | 已实现（W8-3a，`modules/session/history.ta` 发布门） | 发布 gate 检查 |
| G8.6 | `run_id:` 注入 | runtime_state 冻结消息带 run_id | 已实现（W5-11b） | 消息存在性 |
| G8.7 | skill 入仓 | 把可复用结论写成 skill（P1） | 已满足（D5：复用共享 pinned `session-history` skill，ai6 CLI 与其 flag 接口逐字兼容，不新写/不改共享副本；W8-5 复核） | 手工验收 |

> G8.4 解禁必须同时具备 G8.5（归档）、G8.3（映射）、G8.7（skill），缺一不可。

---

## 11. W9 —— 测试与门禁

契约：`test-strategy.md` T1–T10。

| ID | 施工项 | 目标行为 | 现状锚点 | 验收向量 |
|---|---|---|---|---|
| G9.1 | 规则 ↔ 向量双向机器门 | 每条 R/不变量编号都能查到向量，反之亦然 | `Makefile:23-35`（仅 ORIGIN 交叉检查） | 反例：删一条向量 → 门失败 |
| G9.2 | L3 E2E env | `E2E_BASE_URL` / `E2E_ALLOW_UNREACHABLE` | `Makefile:67-75` | 无 key 时跳过而非失败 |
| G9.3 | 子进程覆盖汇总 | 汇总子进程覆盖率 | 未实现 | 报告包含子进程文件 |
| G9.4 | 覆盖率硬门（P1） | `pkg/` 82%、排除 `pkg/app/` 等价门 | `Makefile` 无 | 低于阈值非零退出 |
| G9.5 | L2 场景补全 | steer / follow-up / 前缀冻结的组合断言 | `tests/scenarios_test.ta` | 场景通过 |
| G9.6 | 新增向量的来源纪律 | 先有 `source` 与 ORIGIN 条目，再写断言 | 已有约定 | origin-check |

---

## 12. 明确不做（不要当成缺口去补）

| 项 | 依据 |
|---|---|
| hooks / middlewares，含 `destructive_guard` | DECISIONS §Q9；用户 2026-11-27 确认 |
| fork / rewind、entry 树、`branch_summary` 产出、leaf 切换 | 用户明确「没必要支持」 |
| planner / evolve 全族文档 | DECISIONS §P2 |
| Codex OAuth refresh、`parseProxyURL`、环境代理 | DECISIONS §Q12 |
| `ping` / `fs/*` / `terminal/*` / `plan` / `config_option_update` | 原版未实现，不扩面 |
| 覆盖率的「先做门后做功能」 | 覆盖率门排 P1（G9.4），当前主门是来源追踪 |

---

## 13. 每轮的退出条件

一个工作流算完成，必须同时满足：

1. 该工作流的 G 项全部落地，且每项能找到对应向量（新向量已登记 `tests/ORIGIN.md`）。
2. 四门全绿：`make build && make test && make test-scenarios && make smoke && make origin-check`。
3. 受影响的 `docs/modules/*.md` 同步更新（模块文档不得继续描述旧行为）。
4. 有意偏离项已写进 `tests/ORIGIN.md`，并注明「不是与原版等价」。