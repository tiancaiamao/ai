# skill-progressive-disclosure.md 核实（原版 @ ae5b307）

## A. 文档声明清单

- **D1** 渐进披露 = 按衰减分数取 top-N + 2 个「最久未展示」探索位，其余靠 `find_skill` 发现（`skill-progressive-disclosure.md:5`）。
- **D2** pinned 与 project-local skill 无论排名都列入（`skill-progressive-disclosure.md:6`）。
- **D3** 使用频次按 session 衰减，每个 agent session 启动一步，不看 wall-clock（`skill-progressive-disclosure.md:7`）。
- **D4** LLM 生成 `~/.ai/skill-index.json`，含 aliases / use-when / categories，查询时不再调 LLM（`skill-progressive-disclosure.md:8,71-95`）。
- **D5** skill 从 `~/.ai/skills/`（user）+ `.agents/skills/`（project）加载；`Tool` 接口为 `Name/Description/Parameters/Execute`；`/skill:name` 走 `ExpandCommand` 注入全文（`skill-progressive-disclosure.md:23-29`）。
- **D6** `BuildSkillsMessage()` 把选中 skill 摘要作为 per-turn user-role 消息注入 `<agent:skills>`，system prompt 保持稳定以利缓存（`skill-progressive-disclosure.md:26-27,34,133-141`）。
- **D7** `find_skill` 是内建工具，参数 `query`/`name`/`load`；query 匹配 name、description、aliases、use_when、category，返回 top 10 并按 name 去重；index 不存在时只按 name+description 子串并提示 `/skill:index-skills`（`skill-progressive-disclosure.md:48-55,205-243`）。
- **D8** 频次存单一 JSON `~/.ai/skill-stats.json`（`skill-progressive-disclosure.md:57-65`）。
- **D9** top-N = **7**，可通过 stats 文件配置；冷启动 `TopSkills(7)` 为空时显示所有 skill、上限 7（`skill-progressive-disclosure.md:67-69,305-309`）。
- **D10** `stats.go` 条目含 `Count/LastUsed`；`RecordUsage` +1；`DecayForNewSession` 步进；有效分 = `Score × 0.5^(1/4)^step`；半衰期 4 个 session（`skill-progressive-disclosure.md:98-144`）。
- **D11** index schema 为以 skill 名为 key 的 map，值含 `aliases` / `use_when`(字符串) / `category`（`skill-progressive-disclosure.md:146-177`）。
- **D12** index 在「skill 目录内容变化（文件数 + mtime hash）」或 `/skills reindex` 时重生成（`skill-progressive-disclosure.md:79-83`）。
- **D13** `FormatForPrompt`：stats 空时显示全部、上限 24；footer 固定 `*Use the find_skill tool to discover more skills by keyword.*`；删除 `maxPromptSkills`（`skill-progressive-disclosure.md:261-273`）。
- **D14** 实现是超集：top-N 拆成 exploitation + 2 探索位；pinned / project-local 追加，不受 topN 截断（`skill-progressive-disclosure.md:275-278`）。
- **D15** `Save` 在写盘前与磁盘副本做单调合并（按较大 decay step 比较有效值、Count/LastUsed/LastShown 取 max、条目取并集），temp file + rename 原子写（`skill-progressive-disclosure.md:311-314`）。
- **D16** `/skill:name` 展开后调用 `stats.RecordUsage`（`skill-progressive-disclosure.md:280-294`）。
- **D17** 无结果固定文案 `"No skills found matching 'xyz'. Use find_skill with a different keyword."`（`skill-progressive-disclosure.md:316-318`）。
- **D18** stats 中已不在磁盘的 skill 被跳过，不崩（`skill-progressive-disclosure.md:320-322`）。

## B. 逐条判定

| # | 判定 | 代码证据 | 说明 |
|---|---|---|---|
| D1 | 准确 | `pkg/skill/formatter.go:14-17,66-111`；`pkg/tools/find_skill.go:72-74` | 常量 `explorationSlots = 2`，exploit 取 `topN-2`，余下按 `LastShownOf` 最久未展示填充；`find_skill` 确实注册为工具。 |
| D2 | 准确 | `pkg/skill/formatter.go:121-123,184-195` | `ensureAlwaysListed` 追加 `s.Pinned || s.Source == "project" || s.Source == "path"`。 |
| D3 | 准确 | `pkg/skill/stats.go:105-126`；`pkg/app/rpc_setup.go:447-455` | `DecayStep++` 只在 session 启动调用；`sessionDecayFactor = math.Pow(0.5, 1/4)`，惰性按 step 差计算。 |
| D4 | 部分准确 | `pkg/tools/find_skill.go:19-34,199-246`；`~/.ai/skills/index-skills/SKILL.md:10-18` | 有 LLM 生成的 index、查询期无 LLM 调用、含别名/意图/分类；但 schema 与文档不符（见 D11），且 index 还含 `keywords`/`mtime`。 |
| D5 | 准确 | `pkg/skill/loader.go:93-99`；`pkg/context/context.go:31-42`；`pkg/skill/expander.go:25-84` | 两处加载路径、4 方法 Tool 接口、`ExpandCommand` 全文注入均存在。 |
| D6 | 部分准确 | `pkg/prompt/builder.go:133-164`；`pkg/app/rpc_helpers.go:37-56,59-75` | `BuildSkillsMessage` 确实产 `<agent:skills>` user 消息且 system 不含 skills；但实际前缀按 `sessionID+cwd` 缓存，**整段只在 key 变化时重建一次**，不是每轮重排。文档注释自称 frozen， Goals 里的 "per-turn prefix" 已过时。 |
| D7 | 部分准确 | `pkg/tools/find_skill.go:82-100,132-140,170-265` | 参数与字段匹配方向对；但最多返回 **5** 条（不是 10），有 7 级 rank 排序，index 缺失时没有「建议 `/skill:index-skills`」的提示（只返回空结果提示）。 |
| D8 | 准确 | `pkg/app/rpc_setup.go:202-215,447`；`pkg/skill/stats.go:53-59` | 默认 `~/.ai/skill-stats.json`；指定 role 时路径改为 `~/.ai/roles/<role>/skill-stats.json`（文档未提）。 |
| D9 | 与代码冲突 | `pkg/skill/stats.go:42,53-56,89-96`；`pkg/skill/formatter.go:51-54,112-118` | `DefaultTopN = 10`，冷启动上限也是 10；且 `TopN < DefaultTopN` 被强制升级为 10，文档说的 7 与「可降到 7」都不成立。 |
| D10 | 部分准确 | `pkg/skill/stats.go:21-28,40-48,120-145,310-333` | 公式与半衰期正确；结构体是 `SkillUsageEntry{Name,Count,LastUsed,LastShown,Score,LastDecay}`，比文档多 3 个字段，没有文档里的 `SkillStat`。 |
| D11 | 与代码冲突 | `pkg/tools/find_skill.go:19-34`；`~/.ai/skills/index-skills/SKILL.md:66-80,132-146` | 实际是 `{version,generated_at,entry_count,entries:[{name,mtime,description,aliases,keywords,use_when:[],categories:[]}]}` 的**数组**，不是以名字为 key 的 map；`use_when` 是字符串数组、`category` 实为 `categories` 数组。 |
| D12 | 部分准确 | `~/.ai/skills/index-skills/SKILL.md:14-18,22-50` | `/skills reindex`、首次无 index、增删改动 skill 都对；增量判据是逐 skill 的 `mtime` 严格大于存储值，**没有文件数 + mtime hash**。 |
| D13 | 与代码冲突 | `pkg/skill/formatter.go:12-18,51-54,112-118,147-173` | 无 `maxPromptSkills` 常量；冷启动上限 `DefaultTopN=10`；footer 是 `*Additional skills are available via find_skill. Try names: ...*`，按未展示 skill 名（最多 10 个、按分数排序）动态生成，不是固定文案。 |
| D14 | 准确 | `pkg/skill/formatter.go:14-17,66-110,121-123` | Evolution 注记与实现一致。 |
| D15 | 准确 | `pkg/skill/stats.go:180-230,232-274` | `mergeWithDisk` 在 `refStep` 上比较有效值、逐项 max、条目并集；`Save` 用 `CreateTemp` + `os.Rename`。 |
| D16 | 准确 | `pkg/app/rpc_helpers.go:147-159` | `expandSkillCommands` 对 `IsSkillCommand` 调 `RecordUsage` 并 `Save`。 |
| D17 | 部分准确 | `pkg/tools/find_skill.go:248-254` | 实际文案 `"No skills found matching '%s'. Try a different keyword."`，语义同、字面不同。 |
| D18 | 准确 | `pkg/skill/formatter.go:75-78,83-88` | 按 stats 名字查 `skillByName`，未匹配则跳过；全 stale 时回退显示已加载 skill。 |

## C. 代码里有、文档没写的重要行为

1. `find_skill` 的 **search 模式也会记账**：对返回中已加载的 skill 调 `recordUsage`（`pkg/tools/find_skill.go:282-287`）；文档只写了 load 模式记账，实际排名会被「只搜索未加载」改变。
2. `load=true` 时 `name` 缺失会退回用 `query` 当名字（`pkg/tools/find_skill.go:108-115`）；这影响工具调用契约。
3. 返回正文前有 location header，说明 `{baseDir}` 如何解析（`pkg/tools/find_skill.go:312-323,365-367`）；磁盘回退还会尝试 `<skillsDir>/<name>.md`（`:339-343`）。
4. 磁盘回退读到的内容**未剥离 frontmatter**（`pkg/tools/find_skill.go:345-356`），而预加载 skill 的 `Content` 是 frontmatter 之后的 body（`pkg/skill/parser.go:96-99`）——两种来源返回形态不同。
5. 匹配语义：name/description 要求**所有 token 出现在同一字段**，index 字段是**任一 token 命中任一值**；rank 顺序 exact name → alias → keyword → category → use_when → desc → name（`pkg/tools/find_skill.go:132-140,160-196,209-227`）。
6. `DisableModelInvocation=true` 的 skill 不进 prompt，只能显式 `/skill:name`（`pkg/skill/formatter.go:39-45`）。
7. Discovery hint 列出最多 10 个（`maxKeywordNames=13`）被省略的 skill 名，按分数排序（`pkg/skill/formatter.go:151-173`）。
8. prompt 中 description 截到 220 runes；search 结果 description 截到 150 runes（`pkg/skill/formatter.go:12`；`pkg/tools/find_skill.go:271-273`）。
9. skill 加载告警（如遗留 `.ai/skills`）进入 `<agent:skills>` 块，模型可见（`pkg/prompt/builder.go:155-160`；`pkg/skill/loader.go:101-109`）。
10. 有 role 时 stats 文件路径随 role 变化并自动创建空文件（`pkg/app/rpc_setup.go:202-215`）。
11. session 启动时仅在 `len(Entries)>0` 才步进 decay 并保存（`pkg/app/rpc_setup.go:450-455`）。
12. index 的 `entry_count` 与 `entries.length` 必须一致，缺失 `mtime` 视为已修改（`~/.ai/skills/index-skills/SKILL.md:146,180`）。
13. 文档 §2 把 skill 加载入口写成 `cmd/ai/rpc_handlers.go:224`，该文件在当前 HEAD 不存在；真实装配在 `pkg/app/rpc_setup.go:447-456`（含 loader 初始化与 `find_skill` 注册）。
14. `~/.ai/skills/` 的 skill 数量是运行时数据（文档写 21），不是代码常量。

## D. 与 ai6 现状的差异

| # | 原版行为（证据） | ai6 现状（`file:line` 或「未实现」） | 差异类型 |
|---|---|---|---|
| D1/D2 | topN 拆分 + 2 探索位 + pinned/project 常列（`pkg/skill/formatter.go:14-17,121-123`） | 未实现：无 stats / 无排序 / 无 pin 逻辑 | 缺失 |
| D3 | session 衰减 + `~/.ai/skill-stats.json`（`pkg/skill/stats.go:105-126`） | 未实现：ai6 无 skill-stats 读写 | 缺失 |
| D4/D11/D12 | LLM 生成 `skill-index.json`（`~/.ai/skills/index-skills/SKILL.md`） | ai6 用 config 提供的 skill 列表（含 aliases/keywords/useWhen/categories），无 index 生成 skill（`modules/config.ta:22-25,368-389`） | 行为不同 |
| D5 | user + project 扫描，递归、冲突诊断（`pkg/skill/loader.go:93-109`） | 一致：`~/.ai/skills` + `.agents/skills` + 显式路径，legacy 告警（`modules/config.ta:371-388`） | 一致 |
| D6 | `<agent:skills>` / `<agent:instructions>` 注入（`pkg/app/rpc_helpers.go:59-75`） | 设计声明每轮注入、≤7 条（`docs/modules/06-agent.md:102`；`docs/design.md:298`）；真实 deps 的 `ctx_build` 为恒等函数（`src/deps.ta:1655`），只有 fake 产出该前缀（`tests/fake_agent.ta:588-594`） | 行为不同 |
| D7 | rank 排序、top 5、load 记账（`pkg/tools/find_skill.go:132-265`） | `find_skill` 存在，按名字字典序取 5、全字段 token 匹配、`load=true` 经注入 Fs 读全文；无 rank/记账（`modules/tools/skills.ta:111-139`；偏离见 `tests/ORIGIN.md`） | 行为不同 |
| D13 | 动态 omitted-names footer（`pkg/skill/formatter.go:151-173`） | 未实现 | 缺失 |
| D16 | `/skill:name` 记 usage（`pkg/app/rpc_helpers.go:147-159`） | `/skill:<name>` 在 prompt 路径展开全文（`src/main.ta:438-445`），无 usage 记账 | 缺失 |

## E. 建议

- **D1/D2/D14**：纳入设计 —— 探索位与 pinned/project 常列是可观察的 prompt 选择规则，应写进 agent 模块。
- **D3/D10/D15**：修正后纳入 —— 纳入 session 衰减、半衰期 4、单调合并；把默认 topN 改成 10（不是 7）。
- **D4/D11/D12**：修正后纳入 —— 若 ai6 要 index，按实际 schema（entries 数组 + keywords + per-skill mtime）写，不照抄文档里已过时的 map schema。
- **D5/D8**：纳入设计 —— 扫描路径与 stats 路径分 role 的事实可直接迁移。
- **D6**：修正后纳入 —— 原实现是「每 session 冻结前缀」，ai6 设计写成「每轮注入」；需按选定行为统一设计与测试。
- **D7/C2-C5**：修正后纳入 —— `find_skill` 的匹配/排序/返回上限已有 ai6 对应物，但需登记「按 name 排序 vs 按 rank」为有意偏离，并决定是否补 usage 记账。
- **D9/D13/D17**：丢弃（以代码为准）—— 7、上限 24、固定 footer、旧无结果文案均已过时。
- **D16/C6-C12**：纳入设计 —— 这些是真实可观察行为且不冲突，迁移时按代码实现写。

## F. 需要用户拍板的问题

1. ai6 是否要实现 usage 统计与 session 衰减（`skill-stats.json`），还是只保留 `find_skill` 的静态发现？
2. `<agent:skills>` 前缀按原版做成「每 session 冻结一次」（保 prefix cache），还是维持 ai6 设计文档的「每轮重排」？
3. ai6 的 `find_skill` 排序是否要从「按 name 字典序」改成原版 7 级 relevance rank（现有偏离已登记在 `tests/ORIGIN.md`）？
4. topN 取原版当前值 10，还是取文档计划的 7（需要明确同意偏离原版）？
5. 是否要引入 LLM 生成的 `skill-index.json` 与 `index-skills` 生成流程，还是继续用 config 注入的静态 skill 列表？