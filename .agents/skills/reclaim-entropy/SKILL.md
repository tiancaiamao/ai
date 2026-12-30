---
name: reclaim-entropy
description: 在 ai 仓库回收代码熵：查找、证明并安全删除无当前承重理由的维护面（未消费的 API、镜像事实、投机泛化、生命周期重复、手搓基础设施、加了又删的残留）。Use when asked to 代码化简、熵回收、删代码、清理冗余、收敛抽象、去除过度设计、simplify or remove dead complexity in this repo. audit 模式只读并产出排序候选；apply 模式实施删除并走 feature branch + PR。
---

# Reclaim Code Entropy（ai 仓库专用）

代码熵 = 没有当前承重理由的维护面：多余的表示、状态、API、分支、配置项、测试，产品必须持续维持其一致性。

**核心规则：扫描器只产生候选；只有消费方、所有权、历史、验证四类证据能证明删除。** 宁可少删几个证明过的，不要列一堆猜的。找到没有可安全删除的东西也是合法结果。

**仓库坐标**：主要扫描仓库根目录的 `src/` 和 `modules/`（TinyActor `.ta`）。旧 Go agent 只存在于 `go` 分支（Go TUI 仍在 `main`）（历史参考 commit `2868ba8`，仅修 blocking 问题）；文中出现的 `pkg/...` 路径、deadcode、`go build/test/vet` 等 Go 工具链只在操作该分支时适用。TA 契约文档在 `docs/`（design → DECISIONS → modules → `tests/ORIGIN.md`），行为向量的溯源以 ORIGIN 为准。

## 模式

- **audit**（"查一下"、"找找"、"review"）：只读，产出按 confidence / risk / 净维护面减少排序的候选列表。不改任何文件。
- **apply**（"删掉"、"清理"、"化简"）：实施用户要求的、证据最充分的删除，并完整验证。
- 删除**可达的用户能力、公开协议字段、持久化格式、兼容路径**属于产品决策：先向用户摆出可见的取舍，除非用户已经明确拍板。

## 保护性约束（默认有意设计，不提删）

没有用户明确推翻，以下不作为"低价值清理"候选：

- **ACP 协议面（`modules/acp/protocol.ta`）**——对外契约，wire 字段由 `tests/vectors/acp/` 与 ORIGIN 钉死，不能靠仓库内消费计数判断
- **session JSONL 持久化（`modules/session/format.ta`）**——sanitize/header/entry/`meta.json` 逐字对齐原版，ORIGIN 登记兼容义务
- **行为向量与 `tests/ORIGIN.md`**——每条行为规则的溯源证据；向量是证据不是冗余，不为省行数删（ORIGIN 规则：断言不得自洽但不等价）
- **`docs/adr/`**——不可变。它是本技能的"决策记录"来源：判定 supersession 时以 ADR 为准；TA 侧对应 `docs/upstream/DECISIONS.md`（Q1–Q7，冲突以此为准）
- **role allowlist（`roles/*/agent.yaml`）**——按目录名动态加载（`modules/config.ta`），删条目前必须查 role 消费方
- **trace event（`modules/trace/`）**——读侧是 `tools/trace_decode` / Perfetto 导出等外部工具，不能靠仓库内 grep 判断无消费
- **信任边界上的验证**：auth、权限、数据丢失防护、资源静默（quiescence）清理，一律不动

## 动态可达性清单（grep 会漏的地方，每个候选必须显式查过）

- tools 在 `modules/tools/registry.ta` 注册、`src/deps.ta` 装配，role allowlist（`agent.yaml`）可按名过滤
- skills 按字符串/目录名加载（`~/.ai/skills/` + `.agents/skills/`）
- 配置项可能由 `roles/*/agent.yaml`、flags 或环境变量注入，不只看 config 文件
- CLI 子命令在 `src/main.ta` dispatch；`ai serve` / `ai acp` / `watch` / `send` / `kill` 是独立入口点，消费方不在主循环里
- 事件名、wire 字符串、run/session 元数据键：按字符串全仓搜，不按符号搜

## 候选扫描

TA 树没有 deadcode 类工具，以 grep 产候选：从导出符号（`pub fn`/`pub type`）、配置键、wire 字符串出发全仓搜消费方。`go` 分支的 Go 树可用：

```bash
go run golang.org/x/tools/cmd/deadcode@latest ./... > /tmp/deadcode.txt 2>&1
```

已知误报来源，命中后仍必须走证据链分类：

- **不计测试引用**：仅测试消费的导出 API 会被报"不可达"，但它是真候选（见下文"仅测试消费的 API"）
- 测试专属文件（`tests/fake_*.ta`、`tests/harness.ta`、`tests/vectors/`）是证据面，先排除再评估
- 动态可达性清单里的入口（CLI 子命令、按名注册的 tools）若 grep 没覆盖，单独复核

## 仅测试消费的 API（高频熵源，两种处置）

导出符号（TA 的 `pub`；Go 树的导出函数）全仓唯一消费方是测试时，先区分它是"死功能"还是"测试基础设施"，处置不同：

- **功能本身无生产消费者** → 功能已死，函数 + 对应向量/测试整块删。注意同文件的兄弟符号可能仍活着，逐个查
- **测试基础设施**（便捷构造器、fake/wrapper）→ 生产代码里为测试保留导出面是熵。TA：收进 `tests/harness.ta` 或对应 `fake_*.ta`，或降级为非 `pub`（TA 的非 `pub` 符号仅文件内可见）；Go 树：利用内部测试可见性把它**未导出后移入 `_test.go`**
- **跨文件/跨包测试消费者**不能直接降级 → 删导出符号，调用方改用生产构造器
- 机械重命名用 sed 时警惕（Go 树：`TestXxx(` 形式的测试函数名会被连带改坏，改完先 `go vet ./...`）；TA 树同理警惕向量 JSON 里的字符串引用
- 检查被删符号是否让 import 变孤儿，构建/测试会兜住但别留到验证阶段

## 覆盖率证据（真实场景 > 单元测试）

判断"承重 vs 熵"时，**真实场景/e2e 跑出来的聚合覆盖**是比向量测试更强的证据：

- 真实场景反复打到的路径 = 承重核心路径，化简时优先保留
- 真实场景**打不到**的路径要分析原因，二选一：
  - 功能根本没被用到 → 熵候选（进证据链）
  - 功能有用但 e2e 覆盖不到 → 补真实场景测试，不动代码
- **向量/单测覆盖是弱信号**：可以为覆盖而覆盖，把死代码"测活"。若某代码只有向量覆盖、`test-scenarios`/`smoke` 打不到，它本身就是熵候选；不要为了保住覆盖率去加更多断言

## 候选证据链（每个候选必须走完）

1. 全仓搜：符号名、文件路径、配置键、事件/wire 字符串、字符串形式的调用
2. 分类每个命中：production（运行时源码、shipped 配置、真实入口）/ non-production（测试、文档、快照）/ ambiguous（fixture、反射式注册、外部消费）——ambiguous 必须人工判定后再分类
3. 读 ADR 和 CHANGELOG：这个面当初解决什么问题？问题还在吗？新证据是否压过当初的理由？
4. 说清删掉放弃什么能力/行为，哪怕答案是"无可观察损失"
5. 估算**净减少**：删掉的代码 + 仅为它存在的测试 + 文档 + 配置 + 概念，减去替换胶水与迁移成本
6. 命名"最小决定性检查"：如果这次化简错了，哪个检查会失败

**降级或放弃候选**（任一成立）：存在真实生产/外部消费方；无法排除动态可达或兼容义务；现行 ADR/决策记录支撑且新证据压不过；改动只是把复杂度搬走而没有收缩合同；候选太小、不确定或超出请求范围。

候选证据记录格式：

```text
[confidence / risk] 候选
evidence: 生产消费方；动态/公开/兼容性检查结论；当初的设计理由
cut: 精确删除的代码、制品、依赖、概念
tradeoff: 损失的可观察能力或行为
verify: 最小决定性检查；净减少估算
```

## 实施（apply 模式）

1. **feature branch + PR，永不 commit main**（仓库硬约束）
2. 一次一个所有权边界；修熵的源头，不逐个打补丁
3. 端到端删合同：声明、实现、分支、只为被删行为存在的测试、导出、配置、文档、快照。保留幸存合同自身的测试——测试是证据，不是不可触碰的规格，也不为了行数随便删
4. 镜像状态收敛到承重表示上，不要用"同步包装器"替代两个事实
5. 优先：删除 > 标准库 > 已装依赖。新依赖只有在其删掉的实现和测试负担大于胶水与供应链成本时才引入
6. 无兼容义务就不留 shim；有兼容义务就显式迁移，不静默删

## 验证

每批非平凡改动后（从仓库根跑，先窄后宽）：

```bash
make build                              # 字节码 + wrapper 能重建
make test-module M=<name>          # 先跑被改模块
make test test-scenarios smoke origin-check   # 再全量
git diff --check
```

注意：`TA_LOOSE=1` 绿不算可复现证据（见 `AGENTS.md`）。`go` 分支的 Go 树用 `make fmt` / `go build ./...` / `go test ./...`。

再全仓搜一遍被删的符号、字符串、路径和过期文档。验证失败时判定：候选其实是承重的 / 实施不完整 / 基线本来就是红的——只回滚当前批次或补证据，不削弱有意义的检查来强行通过。

## 笔记沉淀：`docs/simplification-notes.md`

- **提候选前先查这个文件**：已否决/已暂缓的候选不重复分析，引用既有条目
- **audit 产出被否决或暂缓时**：追加条目，写明结论、证据摘要、复查条件（什么新证据出现时值得重看）
- 条目只增不删；已被实施的候选把状态改为 done 并留 PR 链接（未推 PR 前用 `done (PR pending)`，PR 开出后回填链接）
- 格式见文件内模板

## 报告

- **audit**：按 confidence / risk / 净减少排序；高价值但证据不足且缺失证据可操作的候选单独列出
- **apply**：删了什么合同/重复事实、可度量的文件与行数、用户可见或兼容性变化、完整验证命令及结果、有意保留的高价值候选及原因