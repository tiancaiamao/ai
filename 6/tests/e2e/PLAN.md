# ai6 测试计划 v3 —— 覆盖矩阵（测什么）× 观察式驱动（怎么测）

> 状态：**DRAFT，待用户批准开跑**。
> v3 = v1 的覆盖骨架 + v2 的执行方式，两者缺一不可：
> - 只有矩阵没观察 → 死 smoke，「屁用没有」；
> - 只有观察没矩阵 → 覆盖靠运气，slash/压缩/history 一漏一堆。
>
> **debate 场景是「综合场景」形态的样板，不是覆盖边界。** 覆盖边界由 §1 矩阵决定；场景库（§3）由「矩阵中尚未被撞到的面」反向生成。

---

## 1. 覆盖矩阵：测什么（骨架，防漏）

三个维度的调研原始报告在 `tests/e2e/plan-inputs/`（含原版锚点 file:line）。每个面标注「观察方式」——综合场景（多面打包，真实驱动）或专项场景（针对该面的定点驱动）。

### A. CLI 命令面（用户直接键入的每个命令及其错误路径）

| # | 面 | 观察方式 | 预期对照要点 |
|---|---|---|---|
| A1 | `--help` / 无参数 / 未知子命令 | 专项 | usage 文本、exit code、stdout/stderr 分工 |
| A2 | `serve` flags（--name/--role/--model/--input/--input-file/--system-prompt @file/--timeout/--session） | 专项+综合 | 未知 role/model 文案；@file 注入行为 |
| A3 | serve 生命周期（id-file 时机、SIGTERM→killed、fatal→failed、socket 残留） | 专项 | run 终态字段 |
| A4 | `watch`（--follow/--pretty/--summary/--timeout/--since、死目标、歧义） | 专项+综合 | user: 回显、__seq、退出码 0/1/2 三分 |
| A5 | `send`（--wait/--summary、空消息、stdin 拼接、死目标、`/` 开头消息） | 专项+综合 | 空消息 exit 1、`no running run found matching` |
| A6 | `kill`（优雅/force/死目标、kill 后再操作） | 综合 | 终态 killed、同 id send 必失败 |
| A7 | `ls`（表格式样、坏目录、running/idle 派生） | 专项 | 列字段对齐原版 |
| A8 | `acp`（协议冒烟、run_command） | 专项 | 握手与命令应答 |
| A9 | 退出码三分契约 + stdout/stderr 分工（横切） | 所有场景收尾 | 0=正常/1=流断·不存在/2=超时 |
| A10 | **斜杠命令**（/context /compact /messages /resume /session /skills /help /model /set /show /toggle /tree /steer …+ /skill:<name>） | 专项群 | 每命令关键输出字段对照原版金标准；**未注册 `/xxx`、裸 `/` 一律落回普通 prompt（原版实测，不是报错）**；仅「已注册命令 + 多行只看最后一行」才走命令；命令 handler 失败 → `/<name> failed: <err>` + exit 1 |
| A11 | `history` 四 action（windows/list/read/search） | 专项 | **deferred-by-design**（`docs/design.md:378/:513`）：不验收执行，只验收「已在 `tests/ORIGIN.md` 登记有意偏离」 |
| A12 | `models` CLI | 专项 | **非 P0**（design.md:79/:162 CLI 面不含）；P2 可选 parity：若实现须与 `provider/id` 过滤语义一致 |

### B. 可观测面（每个场景实跑时必盯的产物）

| # | 面 | 观察方式 | 预期对照要点 |
|---|---|---|---|
| B1 | run registry / run.json 终态 | 所有场景收尾 | status、id==目录、时间序、parent 关联 |
| B2 | trace 结构（B/E 配对、ts 单调、事件计数、agent_start/end 序） | 所有场景收尾 | perfetto 可解析 |
| B3 | llm_request_json（模型实际看到什么） | 所有场景抽查 | system 首条、tools 覆盖、用户 prompt 逐字 |
| B4 | session WAL（entry 结构、role、toolCall↔toolResult 配对、usage） | 所有场景收尾 | 逐行可解析 |
| B5 | compaction 证据链（entry→快照→messages 骤减→暗号保留） | 压缩场景 | S4 专项观察 |
| B6 | subagent 父子关联（run 注册、隔离、子 system 的 run_id/parent） | 综合场景 | 父子均终态、互不污染 |
| B7 | trace-events 开关 / log:error=0 | 专项 | 健康场景无 log:error |
| B8 | session 历史（meta.json、session 目录拓扑、跨 session 检索） | 专项 | resume/load 后可召回 |
| B9 | events.jsonl / NDJSON 事件流 | 所有场景 | 每 prompt 恰一个 TurnEnd |

### C. 上下文生命周期面（行为语义）

| # | 面 | 观察方式 | 预期对照要点 |
|---|---|---|---|
| C1 | system prompt 构成（role 文件、--system-prompt 覆盖、thinking 注入） | 专项+综合 | 首句逐字对照；区分 system 主体与 per-call 注入 |
| C2 | `<agent:xxx>` tag 协议（hint/canary/skills/instructions 语义） | 压缩场景+探针 | hint→先执行强制动作；canary→不回显 |
| C3 | AGENTS.md / skills per-call 注入 | 综合 | 注入内容可答（暗号/唯一数字） |
| C4 | steering（busy 时 steer/followUp/reject 三模式 vs 排队） | 综合（S3） | 中途引导体现在回答 |
| C5 | skills：find_skill 搜索→load→索引注入→增量暴露→pinned/探索轮换 | 综合（debate 类场景天然覆盖） | 技能全文真进上下文 |
| C6 | /resume 跨进程恢复、/rewind、/fork | 专项 | 暗号召回 / deferred 记录 |
| C7 | 上下文压缩触发与 summary 结构（11 节、hint 注入） | 专项（S4） | 行为+结构双断言 |

### 覆盖追踪

> **G-S1（2026-11-27 首轮，28 分钟）已撞**：A1 · A2 · A4 · A5 · A6 · B1 · B2 · B6 · C5（证据与发现见 `FINDINGS.md`；其中 A1/A2/A4/A5/A6/B2/B6 撞出 P0/P1 级缺陷）。**未撞**：A3/A7-A12、B3-B5/B7-B9、C1-C4/C6/C7——按缺口驱动下一场景（建议优先 G-S3 steer 撞 A5/A9/C4+B9，或 A10 斜杠命令专项群）。
>
> **G-S5-lite（R1 修复后重跑，27 分钟）已撞**：A3（serve 生命周期/并发id/registry 终态）· A4（watch --follow 双流）· A6（kill 全链）· A7（ls 与进程一致性）· B1（run 终态）· B2（trace per-run 隔离）· F4 长跟（378s 无腰斩）。撞出 **F-GS5-2 id 同毫秒碰撞 / F-GS5-3 registry 丢条目致失联 / F-GS5-4 stale stderr 噪声**（R2 已修，复跑通过），并**推翻**了一条误判（「进程静默死亡」实为 pgrep 模式没匹配）。
>
> **A10 专项（2026-11-27 03:0x，源码静态核对）**：撞出 **F-GS6-1/F-GS6-2**——斜杠命令面几乎整体缺失。已排 R3。
> **更正（05:4x，原版负路径实测）**：初判「未注册命令会被当普通 prompt 喂给 LLM 属缺陷」是**错的**——原版 ACP 就是 allow-list，未注册 `/xxx`、`/MODEL`、裸 `/` 全部落回普通 prompt（见 FINDINGS 的 F-GS6-1 更正节）。真缺陷收窄为：命令面缺失 + `availableCommands` 缺 `/skill:` 前缀 + `/skill:<name>` 不展开 + 多行只看最后一行的语义不符。

> **A10 专项收尾（R3 + R3b，2026-11-27 07:xx-08:0x，我已独立核验）**：斜杠命令面补齐 21 条 + `/skill:<name>` 展开 +
> 多行只看最后一行；`/help`（无技能行）与 `/skills`（有技能行）分表；`/context` 数值改为真实统计；`/session` 18 字段；
> `/model` 对齐；命令 handler 失败 `/<name> failed: <err>` + exit 1；未注册 `/xxx`、裸 `/` 落回 prompt。
> 同时撞出并修掉 **`send --wait` 回放上一 turn** 的 P1（subscribe 先于 prompt + `liveOnly`）。
> 遗留：**A12 技能发现 92→87（F-GS8-1，R4 中）**、A11 `history` deferred-by-design（待 ORIGIN 登记）。
> 证据：FINDINGS「R3/R3b 收尾：我的独立核验表」；探针 `/tmp/vfy_r3.py`（18/18）、`/tmp/vfy_sendwait.py`（12/12）。

每跑一个场景，在这里追加一行「场景 → 撞到的面」。**矩阵里任何面长期无场景撞到 = 计划本身的缺陷，必须补专项场景**——这是防漏机制，不是可选项。

---

## 2. 执行方式：观察式驱动（怎么测）

orchestrator 本人 = 测试 agent，像人类用户一样使用 ai6：

- **驱动**：tmux spawn subagent（--input-file 任务书）、send（任务/追问/steer/follow-up/`/slash` 命令）、watch --follow、kill。
- **观察**：过程流 + run/WAL/trace/llm_request_json 的实时读取。
- **判据**：不是预写死断言，而是「原版在此场景会怎样」（锚点：原版源码 + 本机原版实测）与实际行为的 diff；矩阵每面的预期对照要点是观察时的检查清单。
- **干预**：中途 steer、追问、kill——模拟真实用户，不预设剧本结局。
- **产出**：`tests/e2e/FINDINGS.md`——每条：场景 / 面（矩阵编号）/ 预期（原版锚点）/ 实际（命令+证据）/ 初判（bug/偏离/设计缺口/范围外）→ 用户定夺。
- **沉淀**：高价值发现才转 L1/L2 向量或 E2E gate（从 v1 批次清单挑对应项），其余不落。

## 3. 场景库

### 综合场景（一次撞多面，debate 是形态样板）

| # | 场景 | 撞到的面 |
|---|---|---|
| G-S1 | **debate 技能**：spawn subagent，任务书=加载 debate 技能、就话题 X 辩论 | A2/A5、B1-B4、B6、C1/C3/**C5** |
| G-S2 | **孙 agent 通信**：授权 subagent 派自己的 subagent 干子任务 | A2/A4/A5/A6、**B6**、B9 |
| G-S3 | **steer/follow-up**：长任务中途发 steer | **A5/A9**、**C4**、B9 |
| G-S4 | **压缩链路**：大 fixture 挤压上下文 | **B5**、**C2/C7**、B3 |
| G-S5 | **多 run 并发**：两个 subagent 并行 | A4/A6/A7、B6 |

### 专项场景（矩阵缺口驱动，跑前按面生成）

凡综合场景撞不到的面，逐一定点驱动：A1/A10（每斜杠命令一跑，含负路径）、A11/A12、A3、A7/A8、B7/B8、C1（探针）、C6（resume 暗号）、压缩 summary 结构探针等。**跑哪个、何时跑，由 §1 覆盖追踪表当前缺口决定。**

### 映射表（跑时维护）

| 场景 | 已撞面 | 日期 | 发现数 |
|---|---|---|---|
| G-S1 debate 综合 | A1 A2 A4 A5 A6 B1 B2 B6 C5 | 11-27 | 7 |
| G-S5-lite 生命周期并发 | A3 A4 A6 A7 B1 B2 | 11-27 | 3 |
| A10 斜杠专项 | A9 A10 B9（+ACP commands/`send --wait`） | 11-27 | F-GS6-1/2、F-GS8-1、F-GS10-1 |
| R4 技能发现+/model | A12（+A10 尾项） | 11-27 | 3（F-GS8-1 修好；新撞 F-GS9-2/9-3） |
| R5 steering+/show+守卫+codex 凭据 | A5 A9 C4 B9（+A10 `/show` `/steer`） | 11-27 | 3（F-GS11-1/2/3）+ F-GS9-2/9-3 |

## 4. 决策门（保留 v1，撞到时带证据定夺）

G1 退出码/stderr 分工；G2 llm_request_json 契约缺口；G3 hint/canary 未实现；G4 steering 语义；G5 skills topN；G6 compaction 命名 seq vs entryId；G7 ACP 斜杠范围；G8 send stdin 拼接；G9 ls 格式定锚；G10 无参数 usage 行为。原版版本漂移两条（parent_run、快照命名过渡形态）引用时注明来源。

## 5. v1 断言批次（沉淀池，不再主导）

v1 的批次 1/2/3 清单完整保留在 `tests/e2e/PLAN-v1-batches.md`（注：ai6 尚非 git 仓库，无历史可查，故落为独立文件）；决策门结论与沉淀项同步 `tests/ORIGIN.md`。

## 6. 开跑条件

- [ ] 用户批准 v3
- [ ] 首场景：G-S1（debate）——debate 技能在 ai6 skills 的存在性开跑核实，缺失即第一条 FINDING
- [ ] 每场景收尾跑覆盖追踪表，缺口驱动下一场景选择