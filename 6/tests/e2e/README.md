# tests/e2e — L3 真模型端到端 case 跑器

## 为什么存在

L1 向量 / L2 fake 场景测不出「机器绿灯但用户问题没被回答」类缺陷（实证：
2026-11-26 AionUi 接入 session 中 find_skill 搜索结果缺 Path 行与 load 提示，
三层门禁全绿，用户问题被静默丢弃）。L3 的判据必须包含**任务结果正确性**，
而不只是流程完整性。

## 组成

- `cases/*.json` — case 定义。字段：
  - `id` / `origin`（发现路径：真实使用 / 设计推导，写明依据）
  - `prompts`（数组，多轮 = 同一 serve 多次 send）
  - `answer.must_contain / must_not_contain` — 对**最终 assistant 回答**的断言
  - `tool_error_allowlist` — 允许出现的工具错误子串；**不在白名单且非参数误用类的
    ok:false 一律 FAIL**（防内部错误字符串静默裸露）
  - `max_tool_calls` — 工具回合预算（防病态翻文件系统）
  - `fixture` / `verify_files` / `cleanup_files` — 落盘产物的字节级校验
- `run_cases.py` — 跑器：每 case 独立 serve（tmux 后台）→ `send --wait`
  收 NDJSON → oracle 判定 → 报告。
- `reports/<ts>/<case>.md` — 每 case 的回答全文 + 逐条检查结果。

## 通用不变量（对所有 case 强制，无需在 case 里写）

1. NDJSON 全部可解析；每个 prompt 恰一个 `TurnEnd(reason=end_turn)`
2. 工具错误分类：参数误用类（模型发错参数名/缺参数，工具按原版同款文案拒绝、
   模型自行恢复——`invalid path/pattern/command argument`、`invalid arguments`、
   `X must be a string`、`missing string parameter`、`query parameter is required`）
   降级为 WARN；其余（沙箱拒绝、unknown tool、queue full、内部错误串）必须被
   case 显式预期，否则 FAIL。工具契约本身由 L1 向量守
3. 运行窗口内新建的 `~/.ai/sessions/<id>/` 必须有非空、UTF-8 可解码的
   messages.jsonl（防「空 session 目录」回归）
4. 结束后本 run 的 `run.json` 状态为 killed
5. 每 case 收尾清理：`~/.ai/runs/<rid>` 与该 case 新建的 `~/.ai/sessions/<sid>`
   （e2e 是临时运行，不留用户数据）

## 跑法

```
python3 tests/e2e/run_cases.py                 # 全部 case
python3 tests/e2e/run_cases.py cases/x.json    # 单个 case
python3 tests/e2e/run_cases.py --model <m> ... # 换模型
```

需要 `~/.ai/models.json` 可用的模型与 key（同 L3 smoke 前提）。`E2E_AI_BIN` 可指定替代的 ai 可执行文件，用于运行插桩镜像；默认使用本工作树的 `bin/ai`。

## 纪律

- 每修一个 E2E 暴露的 bug，必须把它变成回归 case（首个例子：
  `skill-discovery-path` 即 AionUi session 失败的重现）。
- case 断言来自「用户验收标准」，不来自实现现状；断言失效（模型随机不命中）
  时先怀疑 case 设计，再怀疑实现，不许反向改断言迁就实现。
- 真模型输出非确定：断言选「答案必含的可验证事实」（路径、数字、原样引用的
  标记串），避免对措辞的脆弱匹配。

## 首轮实跑战果（2026-11-26，5 case，model=opencode/hy4-flash-free）

搭建当天即抓到 3 个 L1/L2 测不出的真缺陷（全部已修 + 回归向量）：

1. **工具输出截断按字节切**，把多字节字符切成两半 → WAL 出现非法 UTF-8
   （悬空 `0xe5`）。修：`rune_backoff` 回退到合法边界（向量
   `tools/output/truncate-utf8`）。E2E skill-discovery-path 的 WAL 不变量即其
   回归门。
2. **bash 非零退出/超时被标 `ok:false`**，ACP status=error；原版为 completed
   （`bash.go:498/483` 返回 `(content, nil)`）。修 + 两个向量 ok 断言翻转。
3. **参数校验错误文案自拟**（`read: missing string parameter 'path'` 类），
   与原版逐字不符 → 已对齐 6 个工具（R3.13）。

另暴露 2 个 harness 自身问题（verify 先于 cleanup 的顺序 bug、stdout 严格
解码崩溃）与 2 个 case 设计问题（/tmp fixture 在 read 沙箱外、断言过脆）。
