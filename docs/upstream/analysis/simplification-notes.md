# simplification-notes.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- **D1** 该文件是 append-only 日志：条目只增不删，实施后改 `done`（带 PR link）；`deferred` 仅在记录的复查条件满足时重看（`simplification-notes.md:7-9`）。
- **D2** 条目格式固定 5 个字段：`Status` / `Date` / `Surface` / `Evidence` / `Revisit when`（`simplification-notes.md:11-21`）。
- **D3** 条目来自 `reclaim-entropy` audit，用途是避免重复分析同一候选、保留否决证据（`simplification-notes.md:3-5`）。
- **D4** 唯一条目：`auth no-proxy wrappers + llm parseProxyURL — deferred`（`simplification-notes.md:24-32`）。
- **D5** Surface：`pkg/auth/codex_oauth.go` 的 `RefreshCodexToken` / `LoadCodexCredentials` 被 `*WithProxy` 变体遮蔽；`pkg/llm/openai_responses.go` 的 `parseProxyURL` 自述「为兼容 proxy 配置测试保留」（`simplification-notes.md:30`）。
- **D6** Evidence：**zero production consumers found**（deadcode + 全仓 grep）；`pkg/auth/netutil.go` 有自己的 live `parseProxyURL`（`simplification-notes.md:31`）。
- **D7** 延迟理由：跨 auth 信任边界；llm 那份是 test-only，按规则应移到 `_test.go`，但不在当批范围（`simplification-notes.md:31`）。
- **D8** Revisit when：下一次 `pkg/auth` / `pkg/llm` entropy pass，或 proxy 测试被重写（`simplification-notes.md:32`）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 部分准确 | `.agents/skills/reclaim-entropy/SKILL.md:115-120`；`docs/simplification-notes.md:7-9` | 文件与 skill 中「提候选前先查、追加条目、只增不删、done 带 PR」规则一致；但没有代码/测试强制，纯流程约定。 |
| D2 | 准确 | `docs/simplification-notes.md:14-21,26-32` | 唯一实际条目严格按 5 字段模板填写。 |
| D3 | 准确 | `.agents/skills/reclaim-entropy/SKILL.md:39-49,113-120` | skill 明确定义 deadcode 候选流程并规定审核后被否决/暂缓时追加到本文件。 |
| D4 | 准确 | `docs/simplification-notes.md:26`；`pkg/auth/codex_oauth.go:199-206,387-393`；`pkg/llm/openai_responses.go:581-586` | 条目存在且点名的三个符号均在仓库中。 |
| D5 | 准确 | `pkg/auth/codex_oauth.go:199-200,203-206,387-388,391-393`；`pkg/config/auth_codex.go:12` | 两个无 proxy 包装函数只转调 `WithProxy` 版；生产路径 `resolveCodexAPIKey(proxyURL)` 确实调 `LoadCodexCredentialsWithProxy`。 |
| D6 | 部分准确 | `pkg/auth/codex_oauth.go:463-472`；`pkg/config/auth_codex.go:9-16` | `LoadCodexCredentials()` 有一个直接调用者 `ResolveCodexAPIKey()`（`:467`），所以「零消费者」字面上不严谨；但在 `pkg`/`cmd`/`subcommand` 全仓搜索 `ResolveCodexAPIKey()` 只有定义本身、无生产调用点，**传递意义上仍无生产消费者**。`RefreshCodexToken()` 只有自身定义与转调，无调用者。 |
| D7 | 准确 | `pkg/llm/openai_responses.go:581-586`；`pkg/llm/openai_responses_test.go:28-33` | 注释字面为「retained for compatibility with proxy configuration tests」，唯一调用点在同一包的测试表驱动用例。 |
| D8 | 准确 | `pkg/auth/netutil.go:28,52-57,66-74` | `parseProxyURL` 被 `NewHTTPClient` 使用；`NewEnvironmentHTTPClient` 复用该路径；缺 scheme 时补 `http://`。 |

## C. 代码里有、文档没写的重要行为

1. `RefreshCodexTokenWithProxy` 在 `LoadCodexCredentialsWithProxy` 内部被调用（`pkg/auth/codex_oauth.go:441`），所以「WithProxy 变体承载实际刷新」而非仅加载。
2. `pkg/config/auth_codex.go:9-16` 的生产路径 `resolveCodexAPIKey(proxyURL)` 明确传代理 URL；文档只说「被 WithProxy 遮蔽」，未指出生产入口在 config 包。
3. `ResolveCodexAPIKey()` 自身无生产调用点（在 `pkg`/`cmd`/`subcommand` 的非测试代码里只有 `pkg/auth/codex_oauth.go:466` 的定义），这正是「零生产消费者」能成立的真实原因。
4. llm 版 `parseProxyURL` 的测试覆盖是表驱动、仅 3 组输入（`pkg/llm/openai_responses_test.go:28-33`）。
5. `NewEnvironmentHTTPClient()` 从环境变量读取代理后走同一个 `parseProxyURL`（`pkg/auth/netutil.go:53-57`），说明 auth 侧解析确实是 live 路径。
6. 无 proxy 包装函数仍可能作为公开 API 被外部调用者使用，仓库内零调用不等于对外零兼容义务——这也是条目标 `deferred` 而非 `rejected` 的背景（`docs/simplification-notes.md:31`）。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D5/D6 | Codex OAuth 有 refresh + no-proxy / WithProxy 两套包装（`pkg/auth/codex_oauth.go:199-206,387-393`） | ai6 只取 access token，过期只报错、不 refresh（`modules/auth.ta:19,28`）；无 WithProxy 变体 | 行为不同 |
| D7/D8 | llm/auth 各有 `parseProxyURL`（`pkg/llm/openai_responses.go:582`；`pkg/auth/netutil.go:66`） | 未实现：ai6 无等价 proxy URL 解析模块 | 缺失 |
| D1/D2 | append-only 简化笔记 + reclaim-entropy skill 联动（`.agents/skills/reclaim-entropy/SKILL.md:115-120`） | 未实现：ai6 无对应日志或 entropy audit skill | 缺失 |
| D3 | 候选来自 deadcode audit（`.agents/skills/reclaim-entropy/SKILL.md:39-49`） | 未实现 | 缺失 |

## E. 建议

- **D1/D2/D3**：纳入设计 —— 若 ai6 要做熵回收流程，这套 append-only 日志与「复查条件」格式可直接迁移；注意它只是流程，不是代码约束。
- **D5/D6/C1-C3**：修正后纳入 —— 若迁移到 ai6，需把「直接调用者存在但自身无生产调用点」说清楚，不要写成裸的 zero consumers。
- **D7/D8/C4-C5**：待定 —— ai6 目前没有 proxy 解析层，条目对 ai6 无对应物；只有引入 Codex proxy 支持时才有意义。
- **D4/D9**：丢弃（以代码为准）——这是原版某次审计的历史条目与复查条件，不构成 ai6 行为合同。

## F. 需要用户拍板的问题

1. ai6 是否要引入 `docs/simplification-notes.md` 这类 append-only 审计日志与 reclaim-entropy skill？
2. ai6 的 Codex OAuth 是否要补齐 refresh + 代理支持（目前只取 access、过期报错），还是保持有意简化并写入 `tests/ORIGIN.md`？
3. 原版条目中「zero production consumers」应照抄措辞，还是按实测写成「有直接调用者但该调用者无生产调用点」？
4. 是否需要在 ai6 里实现 `parseProxyURL` / 环境代理支持，还是继续完全不处理代理？