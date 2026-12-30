# tests/vectors/README.md — golden 向量目录

每个 JSON 文件描述一个可观察行为，字段 `id`、`module`、`source`、`normalize` 必填。

- `id` 格式为 `<module>/<path>`，与 `tests/ORIGIN.md` 表格中的「向量 ID」一一对应。
- `source` 写清证据来源（原项目文件/设计章节/实测命令），与实际证据不一致时必须先更新 ORIGIN 再改期望值。
- `normalize` 使用 `docs/modules/09-test-harness.md` §5 的规则名；只能消除无关差异。
- `input` 是测试输入；`expect` 是归一化后的期望值。禁止实现写完后按输出反填期望值。

当前骨架向量（先于模块实现建立）：

| 模块 | 向量文件 |
|---|---|
| config | `config/override-path.json` |
| llm | `llm/sse/simple-delta.json` |
| tools | `tools/bash/ok.json` |
| session | `session/wal/append-order.json` |
| context | `context/tokens/deterministic.json` |
| agent | `agent/text-only.json` |
| ctl | `ctl/flags.json` |
| trace | `trace/round-trip.json` |
| harness | `harness/fake-llm-deterministic.json` |

新增向量：先加 JSON → 在 `tests/ORIGIN.md` 补来源条目 → `make origin-check`。