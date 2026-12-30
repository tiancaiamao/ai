# v1 断言批次清单（沉淀池附录）

> 来源：测试计划 v1（2026-11-26，已被 v3 取代主导地位）。此文件保留 v1 的 case 断言细节，
> 供观察式测试（v3 §5）发现高价值回归点时按需取用、沉淀为 gate。
> 覆盖矩阵与决策门 G1-G10 已并入 v3，此处不重复。
> 原始调研锚点：`tests/e2e/plan-inputs/`。

## 批次 1：零模型成本（纯 CLI 断言）

| case | 命令 | 断言 |
|---|---|---|
| cli-help | `bin/ai --help` | exit 0；stdout 含 `serve, watch, send, kill, ls, acp` |
| cli-unknown | `bin/ai bogus-cmd` | exit≠0；含 `unknown command` |
| send-no-message | `send --id <活run>`（无消息） | exit 1 + `no message provided`（G1 决策后写死） |
| send-dead-prefix | `send --id zzz --wait "hi"` | exit≠0 + `no running run found matching` |
| kill-lifecycle | serve→kill→再 send | kill 后 run 终态 killed；同 id send 必失败 |
| ls-format | serve→ls→收尾 | 列字段对齐原版 `ID STATUS NAME AGE`（G9 定锚） |
| acp-smoke | acp 冒烟 | 协议握手 + /help 应答 |

## 批次 2：真模型主干（收尾并入 B1/B2/B4 结构断言）

| case | 验证 | 断言要点 |
|---|---|---|
| serve-model-reject | `serve --model <伪造id>` | 失败文案含 `unknown model`（合法 provider/id 用真 models.json） |
| serve-custom-prompt | `--system-prompt @file`「回答以 MARKER-X 开头」 | 回答以 MARKER-X 开头 |
| watch-follow-pretty | serve→send→watch --follow --pretty | exit 0、user: 回显、__seq |
| watch-summary | 同上 --summary | stdout 恰为最终 assistant 文本 |
| send-summary-vs-full | --summary 与非 summary 对比 | summary 无工具行/思考文本 |
| system-prompt-role | 问「system prompt 第一句，逐字」 | 含 roles/coder/system_prompt.md 首句（origin 注明绑定本机 role 文件） |
| agents-md-aware | AGENTS.md 埋唯一数字 | 回答含该数字 |
| trace-structure | 并入现有 5 case 收尾 | B/E 配对、ts 单调、每 turn 恰一个 turn_end、agent_start 在所有 llm_call 前 |
| wal-pairs | 同上 | toolCall↔toolResult 配对、usage==input+output、parentId 链无环 |

## 批次 3：决策门通过后

| case | 前置 | 断言要点 |
|---|---|---|
| llm-request-fidelity | G2 | system 首条 + tools 覆盖本 case 工具 + 用户 prompt 逐字在 messages |
| compact-under-pressure | G3/G6 | 大 fixture 挤压→压缩发生→What's Complete/暗号保留 |
| compact-summary-sections | 同上 | summary 11 节固定结构（L2 逐字兜底） |
| tag-protocol-probe | G3 | hint→先执行；canary→不回显 |
| steer-mid-turn | G4 | 按 steering 决策定断言 |
| subagent-parent-child | — | 父子 run 均终态、子 system 含 run_id、父 trace 未被污染 |

## P1 / P2 备查

- **P1**：serve --name/--role 不存在/SIGTERM、watch 死目标/超时、send stdin/kill 后 send/marker、kill force、ls 边界、acp /help 之外、trace-events 开关、log:error=0、skill-topn-pin、find-skill-off-index、resume-remembers、parentSession 字段级
- **P2**：history 四 action 全套、models CLI、斜杠命令大部队、run（detached+TUI）、/rewind /fork（deferred）、meta.json、events.jsonl 镜像
- 现有 5 case（multi-turn-memory / file-read-answer / bash-utf8-write / file-line-count / skill-discovery-path）保留为回归主干。