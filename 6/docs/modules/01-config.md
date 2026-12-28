# 01 — config / skills / roles

## 1. 职责 / 非职责

**职责**：只读加载并归一化 `~/.ai/config.json`、`~/.ai/models.json`、`~/.ai/skills/*/SKILL.md`、`~/.ai/roles/*/agent.yaml`，向上层提供不可变配置对象。

**非职责**：不写这些文件；不做登录/OAuth；不缓存可变状态；不解释工具参数。

## 2. 可观测边界（黑盒视角）

| 观测点 | 形式 | 例子 |
|---|---|---|
| 输入 | 环境变量 + 文件系统 | `AI_CONFIG_PATH`、`HOME`、上述 4 类路径 |
| 返回值 | `Config` 值 | `model.id`, `concurrency.maxConcurrentTools`, `toolOutput.maxChars` |
| 错误输出 |  stderr 警告行（可观测文本） | `WARN skill <name>: bad frontmatter, skipped` |
| 副作用 | **无文件写入、无进程启动** | — |
| 不依赖 | llm / tools / agent / session / ctl | 任何上层模块都不能被本模块 import |

## 3. 契约

```ta
type Config = {
  model: {id: String, provider: String},
  thinking: String,                 // off|minimal|low|medium|high|xhigh
  compactor: {
    maxTokens: Int, keepRecentTokens: Int, reserveTokens: Int,
    toolCallCutoff: Int, toolSummaryAutomation: String,
    gracePeriod: Int, autoCompact: Bool
  },
  concurrency: {maxConcurrentTools: Int, queueTimeout: Int},  // 秒
  toolOutput: {maxChars: Int},
  log: {level: String, file: String},
  models: List(Model>,
  skills: List(Skill>,
  role: Role
}
type Model = {id, provider, baseUrl, api, contextWindow, maxTokens, reasoning, input}
type Skill = {name, description, path, aliases, keywords, useWhen, categories}
type Role = {name, systemPromptFile, memoryFile, tools: Dict(String,Bool), middlewares: List(Middleware)}

fn load(env: Dict(String,String), fs: Fs) -> result.Result(Config, String)
fn find_model(cfg: Config, id: String) -> option.Option(Model)
fn role_prompt(cfg: Config) -> String            // system_prompt.md 内容 + 必要拼接
fn visible_tools(cfg: Config) -> List(String)    // role.tools 中为 true 的名字
```

**不变量**：
- `load` 对同一份文件集合返回结构相等的值（与外部时间无关）。
- 任何字段缺失/损坏都返回默认值或跳过该条目，**不抛异常终止进程**。
- `model.id` 解析失败时保留原字符串，不猜测 provider。

## 4. 状态归属与并发

纯函数模块，无 actor、无可变状态。启动时由 `main.ta` 调用一次，结果注入所有上层模块。测试里直接传假 `Fs`（路径→内容字典），不碰真实 HOME。

## 5. 行为规则

- **R1.1** `AI_CONFIG_PATH` 非空时用它覆盖默认 `~/.ai/config.json`；空字符串视为未设置。
- **R1.2** 默认 config 路径 = `$HOME/.ai/config.json`。
- **R1.3** `config.json` 的 `model.id/provider`、`thinkingLevel` 原样保留。
- **R1.4** `compactor` 对象保留原字段名（`MaxTokens` 等首字母大写形式），缺省时用内置默认。
- **R1.5** `concurrency.maxConcurrentTools` 默认 5、`queueTimeout` 默认 60；`toolOutput.maxChars` 默认 10000。
- **R1.6** `models.json` 形状为 `providers.<name>.models[]`；模型的 `baseUrl` 和 `api` 非空时优先，否则继承 provider 同名字段，去除首尾空白（与 Go `pkg/config/models.go` 一致）。按 `id` 查找时跨 provider 全局唯一；找到后暴露 `baseUrl/api/contextWindow/maxTokens/reasoning/input`。
- **R1.7** 扫描 `$HOME/.ai/skills/*/SKILL.md`，解析 YAML frontmatter 的 `name` 与 `description`；扩展索引字段 `aliases/keywords/use_when/categories` 存在则记录。
- **R1.8** 某个 SKILL.md frontmatter 损坏 → 跳过该 skill，输出一条 `WARN skill <dir>: bad frontmatter, skipped`，继续加载其余。
- **R1.9** `$HOME/.ai/roles/<role>/agent.yaml` 中 `system_prompt` 是相对路径，按 role 目录解析；`tools` 白名单只保留 `enabled:true`；`middlewares` 同规则。
- **R1.10** `--role` 指定的 role 不存在时报错并以非 0 码退出（与原版 `role-design.md` 一致），不回退到默认 role；无 `--role` 时用内建默认 prompt + 全局 skill-stats。

### P8 补充：API key 解析（`modules/auth.ta`）

纯函数 `resolve(env, fs, provider) -> result.Result(String, String)` 与 `env_var(provider)`；`fs` 是路径→内容的注入字典，文件读取只发生在 `src/deps.ta`。

- **R1.11** 默认 auth-first：从 `$HOME/.ai/auth.json` 按 provider 取 key；entry 可以是纯字符串或 `{apiKey,key,token}` 对象，按此顺序取值。
- **R1.12** provider 键与查询 provider 都大小写不敏感；空 provider 等价于原版默认的 `zai`。
- **R1.13** 文件缺失、provider 缺失或 entry 无可用 key 时返回 `Err`：信息只含 provider、provider 专属环境变量名与 auth 路径，绝不含 key 值。
- **R1.14** 无 auth entry 时回退 `<PROVIDER>_API_KEY`，再回退 ai6 既有的 `AI_API_KEY`（fake 测试注入方式）。
- **R1.15** `AI_API_KEY_SOURCE=env` 时 env 优先于 auth.json；auth 为空仍可回退 env。
- **R1.16** `skill_index_path(home)` 返回 `<home>/.ai/skill-index.json`；`parse_skill_index(text)` 在坏 JSON、`entries` 非数组或数组为空时返回 nil（静默降级，对齐原版 `loadSkillIndex` 缺文件/坏 JSON 返回 nil 的语义，find_skill 层降级为无 index，不报错）；条目按 name/description/aliases/keywords/use_when/categories 解析为 `path=""`、`source="index"` 的 Skill，`use_when` 映射为 `useWhen`，保持数组顺序。向量：config_test.ta 单测（parse_skill_index 三分支 + skill_index_path 完整值）+ `tools/find-skill/skill-index`、`tools/find-skill/index-missing`。

对应向量：`auth/string-entry`, `auth/object-entry`, `auth/key-over-token`, `auth/case-insensitive`, `auth/missing-file`, `auth/missing-provider`, `auth/env-source`, `auth/env-fallback`, `auth/ai-api-key-compat`。运行 `make test-module M=auth`。

## 6. 错误与边界

- 文件不存在、权限错误、JSON/YAML 语法错误：全部降级为默认值 + 警告，不阻塞启动。
- 路径含空格、`~` 前缀、相对路径：按原样解析，不额外做 shell 展开。
- 重复 skill 名：以先加载的为准，后者输出警告。
- `models.json` 中 API key 字段不进入 `Config`（避免被 trace 或日志带出）。

## 7. 验证

| 向量 ID | 输入 | 期望（归一化后） | 断言 |
|---|---|---|---|
| `config/override-path` | `AI_CONFIG_PATH=/tmp/c.json`，内容 `model.id=x` | `model.id == "x"` | 返回值字段 |
| `config/default-path` | 无 env，假 FS 中 `~/.ai/config.json` 有 `thinkingLevel=high` | `thinking=="high"` | 返回值字段 |
| `config/defaults` | 空 config `{}` | concurrency=(5,60), maxChars=10000, autoCompact=true | 返回值字段 |
| `config/model-lookup` | 两个 provider，各一个 model | `find_model("zai-glm-4.7").baseUrl` 正确 | option 解包 |
| `config/skill-frontmatter` | 3 个 skill，其中 1 个坏 frontmatter | 返回 2 个；stderr 含 `WARN skill bad:` | 返回值 + stderr 文本 |
| `config/role-whitelist` | role yaml 中 read=true, bash=false | `visible_tools()==["read",...]` | 返回值 |
| `config/missing-all` | 假 FS 空 | 内置默认配置，0 警告或仅缺文件警告 | 不崩溃 |
| `config/role-missing` | `--role nope`，无该目录 | 非 0 退出 + stderr 含 `role not found: nope`；无默认 role 回退 | 返回值 + stderr |

运行：`make test-module M=config`。测试文件 `tests/config_test.ta` 用假 FS，断言失败打印 `vector id / path / got / want`。

### 规则 → 向量覆盖

| 规则 | 向量 |
|---|---|
| R1.1–R1.3 | `config/override-path`, `config/default-path` |
| R1.4–R1.5 | `config/defaults` |
| R1.6 | `config/model-lookup` |
| R1.7–R1.8 | `config/skill-frontmatter` |
| R1.9 | `config/role-whitelist` |
| R1.10 | `config/role-missing` |
| R1.16 | config_test.ta 单测（`parse_skill_index` / `skill_index_path`）+ `tools/find-skill/skill-index`, `tools/find-skill/index-missing` |

## 8. 与原版的锚点

- `pkg/config/config.go`：`ResolveConfigPath`, `GetDefaultConfigPath`, `DefaultConcurrencyConfig`, `DefaultToolOutputConfig`。
- `pkg/config/auth.go`：`GetDefaultAuthPath`, `ResolveAPIKeyWithProxy`, `resolveAPIKeyFromAuth`（P8：auth-first、大小写不敏感、env 覆盖）。
- `~/.ai/config.json` 实测结构（2026-11-21 读取，敏感字段已忽略）。
- `pkg/skill/parser.go` / `loader.go`：SKILL.md frontmatter 解析。
- `~/.ai/roles/coder/agent.yaml` 实测结构。

## 9. 模块 done 判据

8 个 config 向量 + 9 个 auth 向量全部 PASS；`load` 与 `auth.resolve` 是纯函数且不 import 任何上层模块；实现代码不含写文件逻辑。