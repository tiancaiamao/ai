# ai6 最小验证骨架：vendor / build / 测试 / ORIGIN 交叉检查。
TA := /Users/genius/project/tinyactor-ai6-baseline/tinyactor
TAVM := /Users/genius/project/tinyactor-ai6-baseline/tavm
BUILD := build/ai6.tabc
TESTS := $(wildcard tests/*_test.ta)
# 负例演练可覆盖：make origin-check ORIGIN_MD=/tmp/ai6-origin-neg.md
ORIGIN_MD ?= tests/ORIGIN.md
CORPUS_LIST ?= /tmp/ai6-corpus-list.txt
# B2 广播背压向量用 16MiB 行验证 actor 不被慢订阅者卡住，单 actor arena 需相应放大。
TA_TEST_HEAP ?= 134217728
# W4-2 附录：带 compaction 的 163 条语料走常规 hydrate 模块门；文件不存在时测试自动跳过。
AI6_HYDRATE_COMPACTION_CORPUS ?= /tmp/W4-2-compaction-corpus.jsonl
# B3.2：单测文件 wall-clock 上限（秒）。harness 有界等待负责 Diagnose；
# 这个 watchdog 负责兜住任何漏网的裸 receive/poll，超时必然让 make 非零。
AI6_TEST_TIMEOUT ?= 120
# B3.2b: 自动探测 GNU timeout / Homebrew gtimeout；两者都没有时显式失败，
# 不让 shell 以 127 静默退出。可用 make TIMEOUT=/path/to/timeout 覆盖。
TIMEOUT ?= $(shell command -v timeout || command -v gtimeout)


.PHONY: all vendor build origin-check rule-vector-check test test-module test-gate-integrity test-scenarios smoke smoke-real check-real test-acp test-e2e test-e2e-skip-gate test-corpus test-sendwait-stress


all: vendor build

vendor:
	@$(TA) vendor

build: vendor
	@mkdir -p build
	@$(TA) build src/main.ta $(BUILD)
	@chmod +x bin/ai
	@echo "build: $(BUILD) + bin/ai"

# 每个向量必须有必填字段，并在 ORIGIN.md 中有同 ID 条目；
# 另跑 W9-1 双向门（tests/rule_vector_check.py）：反向规则覆盖 + G9.6 来源纪律 + 幽灵引用。
origin-check:
	@set -e; \
	missing=0; \
	for f in $$(find tests/vectors -type f -name '*.json' | sort); do \
	  id=$$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); ks=("id","module","source","normalize"); absent=[k for k in ks if k not in d]; assert not absent, "missing fields: " + ",".join(absent); print(d["id"])' "$$f") || { echo "invalid vector: $$f" >&2; missing=1; continue; }; \
	  if ! grep -Fq "$$id" "$(ORIGIN_MD)"; then \
	    echo "ORIGIN 缺失条目: $$id ($$f)" >&2; \
	    missing=1; \
	  fi; \
	done; \
	if [ "$$missing" -ne 0 ]; then exit 1; fi; \
	python3 tests/rule_vector_check.py .; \
	echo "origin-check: PASS ($(ORIGIN_MD))"

# W9-1 G9.1+G9.6：规则↔向量双向门独立入口（origin-check 已内含同一脚本）。
rule-vector-check:
	@python3 tests/rule_vector_check.py .

# 发现并运行所有已存在的 tests/*_test.ta；没有测试文件时空 glob 不算失败。
# W9-6-fix：把 W9-2 的 skip 契约门并入常规 L1 聚合门（离线可跑），
# 防止 run_cases.py 的 opt-in SKIP 语义回归时常规门仍全绿。
test: vendor origin-check test-e2e-skip-gate
	@set -e; \
	if [ -z "$(TIMEOUT)" ]; then \
	  echo "FAIL - test watchdog: neither timeout nor gtimeout found" >&2; \
	  exit 1; \
	fi; \
	files="$(TESTS)"; \
	if [ -z "$$files" ]; then echo "test: 未发现 tests/*_test.ta，跳过"; exit 0; fi; \
		for f in $$files; do \
	  echo "== $$f =="; \
	  if $(TIMEOUT) --signal=TERM --kill-after=5s $(AI6_TEST_TIMEOUT) \
	    env TA_ACTOR_HEAP=$(TA_TEST_HEAP) $(TA) run "$$f"; then :; else \
	    rc=$$?; \
	    if [ "$$rc" -eq 124 ] || [ "$$rc" -eq 137 ]; then \
	      echo "FAIL - $$f: wall-clock timeout after $(AI6_TEST_TIMEOUT)s" >&2; \
	    fi; \
	    exit "$$rc"; \
	  fi; \
	done; \
	echo "test: PASS"

test-module: vendor origin-check
	@set -e; \
	if [ -z "$(M)" ]; then echo "用法: make test-module M=<name>" >&2; exit 2; fi; \
	f="tests/$(M)_test.ta"; \
	if [ ! -f "$$f" ]; then echo "test-module: 未找到 $$f" >&2; exit 2; fi; \
	if [ -z "$(TIMEOUT)" ]; then \
	  echo "FAIL - test watchdog: neither timeout nor gtimeout found" >&2; \
	  exit 1; \
	fi; \
		if $(TIMEOUT) --signal=TERM --kill-after=5s $(AI6_TEST_TIMEOUT) \
	  env TA_ACTOR_HEAP=$(TA_TEST_HEAP) \
	  AI6_HYDRATE_COMPACTION_CORPUS=$(AI6_HYDRATE_COMPACTION_CORPUS) \
	  $(TA) run "$$f"; then :; else \
	  rc=$$?; \
	  if [ "$$rc" -eq 124 ] || [ "$$rc" -eq 137 ]; then \
	    echo "FAIL - $$f: wall-clock timeout after $(AI6_TEST_TIMEOUT)s" >&2; \
	  fi; \
	  exit "$$rc"; \
	fi

# 门禁诚信：/tmp 副本注入必失败断言，验证 FAIL - 必然伴随非零退出。
test-gate-integrity:
	@./tests/gate-integrity.sh

# L2：真实 agent loop + loopback fake LLM/工具/WAL/trace 的组合场景。
test-scenarios: vendor origin-check
	@set -e; \
	if [ -z "$(TIMEOUT)" ]; then \
	  echo "FAIL - test watchdog: neither timeout nor gtimeout found" >&2; \
	  exit 1; \
	fi; \
	if $(TIMEOUT) --signal=TERM --kill-after=5s $(AI6_TEST_TIMEOUT) $(TA) run tests/scenarios_test.ta; then :; else \
	  rc=$$?; \
	  if [ "$$rc" -eq 124 ] || [ "$$rc" -eq 137 ]; then \
	    echo "FAIL - tests/scenarios_test.ta: wall-clock timeout after $(AI6_TEST_TIMEOUT)s" >&2; \
	  fi; \
	  exit "$$rc"; \
	fi

# L3-offline：fake LLM 的日常机械回归（网络不可用 / CI 用）；交付门禁以 real 为准。
smoke: build
	@./tests/daily_smoke.sh

# L3-real：真实模型 + 真实 HOME 的机械流程门禁（需要网络与 ~/.ai/auth.json）。
# 模型可用 AI6_REAL_MODEL 覆盖；脚本只新建自己的 run，不删除既有会话。
smoke-real: build
	@./tests/real_smoke.sh

# B2：默认不跑（真模型 N 次约数分钟）；check-real 可用 AI6_SENDWAIT_STRESS=1 打开。
test-sendwait-stress: build
	@./tests/sendwait_stress.sh

# 真实端点三件套：真实机械流程 + 真模型 e2e case + 真实语料回归。
# 语料只读真实 ~/.ai/sessions，不受真门的隔离 HOME 影响；可用 AI6_CORPUS_HOME 指定。
AI6_CORPUS_HOME ?= $(HOME)
check-real: smoke-real test-e2e
	@if [ "$(AI6_SENDWAIT_STRESS)" = "1" ]; then $(MAKE) test-sendwait-stress; fi
	@HOME="$(AI6_CORPUS_HOME)" $(MAKE) test-corpus
	@echo "check-real: PASS"

# L3：真实 fd 的 ai acp 进程 + 真实 agent_loop + 假 LLM provider。
test-acp: build
	@./tests/acp_smoke.sh

# L3：真模型端到端 case（答案级 oracle + 通用不变量），详见 tests/e2e/README.md。
# 用法：make test-e2e [CASES="tests/e2e/cases/x.json ..."] [E2E_MODEL=<m>]
E2E_MODEL ?= ollama/qwen
test-e2e: build
	@if [ -n "$(CASES)" ]; then \
		python3 tests/e2e/run_cases.py --model $(E2E_MODEL) $(CASES); \
	else \
		python3 tests/e2e/run_cases.py; \
	fi

# W9-2 G9.2：E2E skip 契约门。不可达端点 + E2E_ALLOW_UNREACHABLE=1 必须 SKIP（exit 0）。
# 离线可跑（不连真实 provider）；变异演练见 tests/ORIGIN.md W9-2 节。
test-e2e-skip-gate:
	@./tests/e2e/skip_gate.sh

# L1：真实语料回归（只读 ~/.ai/sessions；默认采样清单写 /tmp）。
# 用法：make test-corpus [AI6_CORPUS_LIST=/tmp/已有清单] [CORPUS_LIST=/tmp/新清单]
test-corpus: vendor origin-check
	@set -e; \
	if [ -z "$(TIMEOUT)" ]; then \
	  echo "FAIL - test watchdog: neither timeout nor gtimeout found" >&2; \
	  exit 1; \
	fi; \
	list="$(AI6_CORPUS_LIST)"; \
	if [ -z "$$list" ]; then \
	  list="$(CORPUS_LIST)"; \
	  python3 -c 'import pathlib,sys; root=pathlib.Path.home()/".ai"/"sessions"; allp=list(root.glob("*/messages.jsonl"))+list(root.glob("*/*/messages.jsonl")); keep=sorted((p for p in allp if p.is_file() and (p.parent/"compactions").is_dir() and p.stat().st_size < 2*1024*1024), key=str); sel=keep[::20][:24]; pathlib.Path(sys.argv[1]).write_text("".join(str(p.parent)+"\n" for p in sel)); print("corpus-list:", sys.argv[1], "count=", len(sel), "candidates=", len(keep))' "$$list"; \
	fi; \
		if $(TIMEOUT) --signal=TERM --kill-after=5s $(AI6_TEST_TIMEOUT) \
	  env AI6_CORPUS_LIST="$$list" $(TA) run tests/session_test.ta; then :; else \
	  rc=$$?; \
	  if [ "$$rc" -eq 124 ] || [ "$$rc" -eq 137 ]; then \
	    echo "FAIL - tests/session_test.ta: wall-clock timeout after $(AI6_TEST_TIMEOUT)s" >&2; \
	  fi; \
	  exit "$$rc"; \
	fi



