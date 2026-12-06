#!/bin/sh
# tests/gate-integrity.sh — 机械验证「每个模块自己 finish ⇒ FAIL 必然非零退出」契约。
#
# 与旧版的关键差别：脚本不再替模块调用 harness.finish。它先静态检查每个
# tests/*_test.ta 的 main 里确实存在 harness.finish(name, failures) 收尾；
# 缺失或不匹配注入形态 → 该模块 FAIL / UNSUPPORTED。RED 注入改成把模块最后
# 一次 finish 的失败表达式改为 (expr) + 1，因此 RED 必须从模块自己的 finish
# 摘要行出来。GREEN 除 exit 0 外还要求零条 `FAIL -`。默认路径先跑 --self-test：
# 在 /tmp 副本把 deps 收尾改回 `print FAIL + return 1`，必须被判 FAIL。

set -u

ROOT=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
WORK=$(mktemp -d "${TMPDIR:-/tmp}/ai6-gate-integrity.XXXXXX")
trap 'find "$WORK" -depth -delete >/dev/null 2>&1 || true' EXIT INT TERM

mkdir -p "$WORK/ai6"
cp -R "$ROOT/." "$WORK/ai6/"
# W15：tinyactor 源码树定位与 Makefile TA 解析契约同序（TINYACTOR_HOME → ../tinyactor）。
TA_HOME="${TINYACTOR_HOME:-$ROOT/../tinyactor}"
if [ -d "$TA_HOME" ]; then
  ln -s "$(CDPATH= cd -- "$TA_HOME" && pwd)" "$WORK/tinyactor"
else
  echo "gate-integrity: tinyactor 源码树未找到；设 TINYACTOR_HOME=/path/to/tinyactor 或将 tinyactor 放在 $ROOT/../tinyactor" >&2
  exit 1
fi

# 清理复制来的历史临时产物，避免陈旧 fake 日志影响判定。
if [ -d "$WORK/ai6/tests/tmp" ]; then
  find "$WORK/ai6/tests/tmp" -depth -delete
fi
mkdir -p "$WORK/ai6/tests/tmp"

# inject <src> <dst> <inject|fake-green>：解析 main 里最后一次 finish 调用。
# 输出 OK|<name>|<expr> / MISSING / UNSUPPORTED|<原因>；只在 OK 时写 <dst>。
inject() {
  python3 - "$1" "$2" "$3" <<'PY'
import re
import sys

src, dst, mode = sys.argv[1:4]
s = open(src, encoding="utf-8").read()
n = len(s)
code = [True] * n
i = 0
while i < n:
    if s.startswith("//", i):
        while i < n and s[i] != "\n":
            code[i] = False
            i += 1
        continue
    if s.startswith("/*", i):
        while i < n and not s.startswith("*/", i):
            code[i] = False
            i += 1
        while i < n and i < n and not code[i]:
            break
        if i < n:
            code[i] = False
        if i + 1 < n:
            code[i + 1] = False
        i += 2
        continue
    if s[i] == '"':
        code[i] = False
        i += 1
        while i < n:
            code[i] = False
            if s[i] == "\\":
                i += 1
                if i < n:
                    code[i] = False
                i += 1
                continue
            if s[i] == '"':
                i += 1
                break
            i += 1
        continue
    i += 1
masked = "".join(ch if code[k] else " " for k, ch in enumerate(s))

main = None
for m in re.finditer(r"(?:pub\s+)?fn\s+main\s*\(\s*\)\s*\{", masked):
    main = m
if main is None:
    print("UNSUPPORTED|no main")
    sys.exit(0)
open_brace = main.end() - 1
depth = 0
main_end = None
for k in range(open_brace, n):
    if not code[k]:
        continue
    if s[k] == "{":
        depth += 1
    elif s[k] == "}":
        depth -= 1
        if depth == 0:
            main_end = k
            break
if main_end is None:
    print("UNSUPPORTED|unbalanced main")
    sys.exit(0)

calls = list(re.finditer(r"harness\.finish\s*\(", masked[open_brace:main_end + 1]))
if not calls:
    print("MISSING")
    sys.exit(0)
pos = open_brace + calls[-1].start()
paren = masked.index("(", pos)
depth = 0
close = None
for k in range(paren, n):
    if not code[k]:
        continue
    if s[k] == "(":
        depth += 1
    elif s[k] == ")":
        depth -= 1
        if depth == 0:
            close = k
            break
if close is None:
    print("UNSUPPORTED|unclosed finish call")
    sys.exit(0)

inner_start, inner_end = paren + 1, close
depth = 0
comma = None
for k in range(inner_start, inner_end):
    if not code[k]:
        continue
    if s[k] in "([{":
        depth += 1
    elif s[k] in ")]}":
        depth -= 1
    elif s[k] == "," and depth == 0:
        if comma is not None:
            print("UNSUPPORTED|finish has more than two arguments")
            sys.exit(0)
        comma = k
if comma is None:
    print("UNSUPPORTED|finish has no failure expression")
    sys.exit(0)

name_arg = s[inner_start:comma].strip()
expr_start = comma + 1
while expr_start < inner_end and s[expr_start].isspace():
    expr_start += 1
expr_end = inner_end
while expr_end > expr_start and s[expr_end - 1].isspace():
    expr_end -= 1
expr = s[expr_start:expr_end]
if len(name_arg) < 2 or not name_arg.startswith('"') or not name_arg.endswith('"'):
    print("UNSUPPORTED|finish name is not a string literal")
    sys.exit(0)
if not expr:
    print("UNSUPPORTED|empty failure expression")
    sys.exit(0)
# finish 若在 `if <var> == 0`/`if <var> != 0` 的分支里，只改 expr 不会让分支
# 进入；记录该 guard 变量，注入时在 if 前 shadow 成 1，让模块自己的 finish
# 真正执行（仍然由模块收尾，不是脚本补 finish）。
guard_line = None
guard_var = None
for m in re.finditer(r"\bif\s+([A-Za-z_]\w*)\s*(?:==|!=)\s*0\s*\{", masked):
    if open_brace <= m.start() < pos:
        guard_line = m.start()
        guard_var = m.group(1)
if guard_var is not None and not re.search(r"\b" + re.escape(guard_var) + r"\b", expr):
    print("UNSUPPORTED|finish guard variable not used by failure expression")
    sys.exit(0)

name = name_arg[1:-1]

if mode == "fake-green":
    line_start = s.rfind("\n", 0, pos) + 1
    indent = s[line_start:pos]
    if indent.strip():
        print("UNSUPPORTED|fake-green injection needs a line-leading finish call")
        sys.exit(0)
    replacement = 'print("FAIL - ' + name + ' fake-green 旧写法")\n' + indent + "1"
    out = s[:pos] + replacement + s[close + 1:]
else:
    out = s[:expr_start] + "(" + expr + ") + 1" + s[expr_end:]
    if guard_var is not None:
        guard_line_start = s.rfind("\n", 0, guard_line) + 1
        indent = s[guard_line_start:guard_line]
        if indent.strip():
            print("UNSUPPORTED|guard if is not at line start")
            sys.exit(0)
        out = (s[:guard_line_start] + "let " + guard_var + " = " + guard_var +
               " + 1\n" + s[guard_line_start:expr_start] +
               "(" + expr + ") + 1" + s[expr_end:])
open(dst, "w", encoding="utf-8").write(out)
print("OK|" + name + "|" + expr)
PY
}

run_module() {
  make -C "$1" test-module M="$2" >"$3" 2>&1
}

fail_lines() {
  # 按词首计数，兼容未来出现的 XFAIL - 前缀，不能把 XFAIL: 误判为 FAIL。
  grep -Ec '(^|[[:space:]])FAIL -' "$1" || true
}

# judge_module <label> <name> <src> <dst> <make-dir>：
# 结果写进全局 JUDGE_BAD；不直接退出，便于 self-test 复用同一判定路径。
judge_module() {
  label=$1
  name=$2
  src=$3
  dst=$4
  dir=$5
  JUDGE_BAD=0

  status=$(inject "$src" "$dst" inject)
  kind=${status%%|*}
  rest=${status#*|}
  finish_name=${rest%%|*}
  if [ "$kind" != "OK" ]; then
    JUDGE_BAD=1
    printf '%-20s %-24s MODULE FAIL (%s)\n' "$name" "$label" "$status"
    return
  fi

  red_log="$WORK/${label}-red-${name}.log"
  run_module "$dir" "$name" "$red_log"
  red_rc=$?
  red="FAIL"
  if [ "$red_rc" -ne 0 ] && [ "$(fail_lines "$red_log")" -gt 0 ] &&
     grep -Fq "FAIL - $finish_name:" "$red_log"; then
    red="PASS"
  fi

  cp "$src" "$dst"
  green_log="$WORK/${label}-green-${name}.log"
  run_module "$dir" "$name" "$green_log"
  green_rc=$?
  green="FAIL"
  if [ "$green_rc" -eq 0 ] && [ "$(fail_lines "$green_log")" -eq 0 ]; then
    green="PASS"
  fi

  if [ "$red" = "PASS" ] && [ "$green" = "PASS" ]; then
    printf '%-20s %-24s RED(PASS, exit=%s, module-finish=%s) GREEN(exit=%s, FAIL-=0): PASS\n' \
      "$name" "$label" "$red_rc" "$finish_name" "$green_rc"
  else
    JUDGE_BAD=1
    printf '%-20s %-24s RED(%s, exit=%s) GREEN(%s, exit=%s): FAIL\n' \
      "$name" "$label" "$red" "$red_rc" "$green" "$green_rc"
    echo "--- red log tail ($name) ---"
    tail -20 "$red_log"
    echo "--- green log tail ($name) ---"
    tail -20 "$green_log"
  fi
}

# self-test：把 deps 自己的 finish 改回假绿写法，要求同一判定路径判 FAIL。
SELF_TEST_BAD=0
run_self_test() {
  name=deps
  src="$WORK/ai6/tests/${name}_test.ta"
  cp "$ROOT/tests/${name}_test.ta" "$src"
  status=$(inject "$src" "$src" fake-green)
  if [ "${status%%|*}" != "OK" ]; then
    echo "self-test: FAIL (无法构造 fake-green 负例: $status)"
    SELF_TEST_BAD=1
    return
  fi
  judge_module self-test "$name" "$src" "$src" "$WORK/ai6"
  if [ "$JUDGE_BAD" -ne 1 ]; then
    echo "self-test: FAIL (print FAIL + return 1 的假绿收尾未被判 FAIL)"
    SELF_TEST_BAD=1
    return
  fi
  cp "$ROOT/tests/${name}_test.ta" "$src"
  echo "self-test: PASS (deps 假绿收尾被判 FAIL)"
}

case "${1:-}" in
  --self-test) ONLY_SELF_TEST=1 ;;
  "") ONLY_SELF_TEST=0 ;;
  *) echo "用法: $0 [--self-test]" >&2; exit 2 ;;
esac

run_self_test
if [ "$ONLY_SELF_TEST" -eq 1 ]; then
  if [ "$SELF_TEST_BAD" -ne 0 ]; then
    echo "gate-integrity self-test: FAIL" >&2
    exit 1
  fi
  echo "gate-integrity self-test: PASS"
  exit 0
fi
if [ "$SELF_TEST_BAD" -ne 0 ]; then
  echo "gate-integrity: FAIL (self-test 未抓住假绿收尾)" >&2
  exit 1
fi

entries=$(cd "$ROOT/tests" && ls *_test.ta | sed 's/_test\.ta$//' | sort)
total=0
bad=0
for name in $entries; do
  src="$ROOT/tests/${name}_test.ta"
  dst="$WORK/ai6/tests/${name}_test.ta"
  judge_module module "$name" "$src" "$dst" "$WORK/ai6"
  bad=$((bad + JUDGE_BAD))
  total=$((total + 1))
done

# 任务书点名的模块若不存在，显式跳过而不静默漏掉。
for name in llm agent session deps acp acp_transport acp_io acp_server acp_replay acp_wiring hydrate cli tools trace common; do
  if [ ! -f "$ROOT/tests/${name}_test.ta" ]; then
    echo "SKIP $name: tests/${name}_test.ta 不存在"
  fi
done

echo "gate-integrity: $((total - bad))/$total PASS"
if [ "$bad" -ne 0 ]; then
  echo "gate-integrity: FAIL ($bad module gates leaked)" >&2
  exit 1
fi
echo "gate-integrity: PASS"
exit 0