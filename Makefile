# ai6 最小验证骨架：vendor / build / 测试 / ORIGIN 交叉检查。
#
# TinyActor 工具链解析（W15，契约来源：tinyactor #575「安装根 + vendor 树 pin」）。
# 解析顺序（前者优先，显式覆盖必赢）：
#   1. 命令行 / 环境变量 `TA=/path/to/tinyactor`（显式覆盖，最高优先）；
#   2. `TINYACTOR_HOME`（安装根：含 tinyactor / tavm / lib 的目录）；
#   3. PATH 上的 `tinyactor`（`make install` 或手动放入 PATH）；
#   4. vendor 树内脚本 `vendor/tinyactor/tinyactor`（`make vendor` 落地的 pin 树；
#      build/run 需要它旁边的 tavm —— `toolchain` 目标按需在树内补一次 make）。
# 四者皆缺 → 解析期报错并给出 bootstrap 指引：
#   git clone https://github.com/tiancaiamao/tinyactor && make -C tinyactor
# 然后任选其一：`make install PREFIX=...`（进 PATH）/ export TINYACTOR_HOME=... /
# 一次性 `make vendor TA=/path/to/tinyactor` 让 vendor 树自举。
# 命令行传入的 TINYACTOR_HOME 必须传达到 recipe 子进程（bin/ai、daily_smoke.sh
# 内部同样按此变量解析安装根），否则 fresh 环境 smoke 找不到 tavm。
export TINYACTOR_HOME

ROOT := $(abspath $(dir $(lastword $(MAKEFILE_LIST))))/
TA ?= $(firstword $(foreach c,$(if $(TINYACTOR_HOME),$(TINYACTOR_HOME)/tinyactor) \
        $(shell command -v tinyactor 2>/dev/null) \
        $(ROOT)vendor/tinyactor/tinyactor,$(wildcard $(c))))

ifeq ($(strip $(TA)),)
$(error tinyactor toolchain not found. Bootstrap: git clone https://github.com/tiancaiamao/tinyactor && make -C tinyactor; then either `make install PREFIX=...` so tinyactor is on PATH, or export TINYACTOR_HOME=/path/to/tinyactor, or run `make vendor TA=/path/to/tinyactor` once to self-host from the vendor tree.)
endif

# 工具链门禁（与 adme 仓 ta-gate 同源）：lock 第 4 列是 CI/本地共同钉住的
# tinyactor sha；运行期只信 `tinyactor --version`（不信目录名/stamp）。挂成
# order-only prerequisite：漂移时在真正编译/测试前 fail-closed，又不让 phony
# 依赖把产物判成永远过期。临时对照别的工具链：TA_LOOSE=1 显式降级。
# 漂移报错不改 fail-closed 语义，但按 TA 来源分支给出可照做的修法：
# vendor 树 → build/test 前由 vendor target 自愈重解析到 lock 的 sha；
# 仍漂移说明网络/远端问题；安装根/PATH → 按 sha 重装。
TA_LOCK_SHA := $(shell awk '$$1 == "tinyactor" {print $$4; exit}' $(ROOT)tinyactor.lock 2>/dev/null)
TA_SHA7 := $(word 1,$(shell echo $(TA_LOCK_SHA) | cut -c1-7))
TA_ROOT := $(if $(wildcard $(TA)/tavm),$(TA),$(patsubst %/,%,$(dir $(TA))))
.PHONY: ta-gate
ta-gate: | toolchain
	@if [ -z '$(TA_SHA7)' ]; then echo "make: ERROR tinyactor.lock 无 tinyactor sha" >&2; exit 1; fi; \
	got=$$($(TA_ROOT)/tinyactor --version 2>/dev/null | head -1); \
	if printf '%s\n' "$$got" | grep -q '$(TA_SHA7)'; then \
	  echo "ta-gate: @ $(TA) [PASS] $$got"; exit 0; \
	fi; \
	if [ -n '$(TA_LOOSE)' ]; then \
	  echo "make: WARNING TA_LOOSE=1 —— 工具链 [DRIFT] @ $(TA)（lock 要求 $(TA_SHA7)），这次的绿不构成可复现性证据" >&2; \
	  exit 0; \
	fi; \
	echo "make: ERROR 工具链版本漂移 @ $(TA)（lock 要求 $(TA_SHA7)，实际: $${got:-MISSING}）" >&2; \
	if [ "$(TA)" = "$(ROOT)vendor/tinyactor/tinyactor" ]; then \
	  echo "make:   原因: vendor/ 是生成物不入 git；重解析未达 lock sha（网络/远端问题，或直接跑了 make ta-gate）" >&2; \
	  echo "make:   修法: make build（vendor target 会自愈重解析到 lock 的 sha 并重建 tavm）" >&2; \
	elif printf '%s\n' "$(TA)" | grep -q '/vendor/'; then \
	  echo "make:   原因: TA 指向另一个 checkout 的 vendor 树——它和那棵树自己的 lock 一致（故报「已是最新」），与本仓 lock 不同" >&2; \
	  echo "make:   修法: 让 TA 用本仓的 vendor/tinyactor（unset TINYACTOR_HOME/TA 即可回落到，vendor target 会自愈到 lock sha），或更新那个 checkout 的 pin" >&2; \
	else \
	  echo "make:   修法: 按 tinyactor.lock 钉的 sha 重装工具链（git clone https://github.com/tiancaiamao/tinyactor && git -C tinyactor checkout --detach $(TA_LOCK_SHA) && make -C tinyactor && make -C tinyactor install PREFIX=...，或 export TINYACTOR_HOME=<tinyactor 源码根>）" >&2; \
	fi; \
	echo "make:   临时对照别的版本: TA_LOOSE=1 make ...（绿不构成可复现性证据）" >&2; \
	exit 1

BUILD := build/ai6.tabc
TASK_WORKER := build/task_worker.tabc
# 编译输入全集：src 入口 + modules 全图；tinyactor.lock 也算（工具链升级必须
# 重编，防止旧 tavm 的字节码配新 lib）。build 原是 phony——同一棵树每次调用
# 都全量重编，CI 的 smoke 步因此每次多付一遍 ai6 树编译。改成文件规则后，
# `make build`（及 smoke/test-acp/test-e2e 等）只在输入变化时重编；ta-gate
# 保证 TA 与 lock 同 sha，字节码跨入口复用是安全的。
BUILD_SRCS := src/main.ta tinyactor.lock $(shell find src modules -name '*.ta' 2>/dev/null)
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
AI6_TEST_TIMEOUT ?= 300
# B3.2b: 自动探测 GNU timeout / Homebrew gtimeout；两者都没有时显式失败，
# 不让 shell 以 127 静默退出。可用 make TIMEOUT=/path/to/timeout 覆盖。
TIMEOUT ?= $(shell command -v timeout || command -v gtimeout)

# tinyactor #650 把 CLI worker 池默认从 1 改成机器核数：多 worker 下调度采样不再
# 是单 worker 的 FIFO，本仓库的确定性用例按单 worker 写就（deps_test 的隐藏结果
# 保活、acp_client 的 fake conn 写序）。确定性显式钉死——要跑并行度就覆盖：
# `make test NWORKERS=8`（tinyactor 自身的口径：确定性显式选，并行度是默认值）。
NWORKERS ?= 1

# CI 分片（SHARD=i/n，i 从 1 起）：把 $(TESTS) 按字母序轮转均分成 n 份取第 i 份。
# 空 = 全量（本地默认，行为不变）。轮转而非连续切块：文件增删时各片负载大致
# 均匀，且新文件必然落入某一片——不存在「CI 清单没更新就漏跑」。分片选出
# 0 个文件属配置错误，显式失败而非静默全绿。
SHARD ?=
# tests/pool.sh（test target）的 worker 契约：靠环境传达，不用命令行拼接。
# TEST_JOBS 未定义时 pool.sh 自取核数（封顶 8）；显式 TEST_JOBS=1 退回串行。
# 注意：export 指令会把未定义变量定格成空变量，必须放在上述定义之后。
export TA TIMEOUT AI6_TEST_TIMEOUT TA_TEST_HEAP TEST_JOBS NWORKERS

# 默认目标显式指向构建：ta-gate 定义在前，make 否则会把裸 `make` 当成只校验工具链。
.DEFAULT_GOAL := all


.PHONY: all vendor toolchain install trace-decode build origin-check rule-vector-check test test-module test-gate-integrity test-scenarios smoke smoke-real check-real test-acp test-e2e test-e2e-skip-gate test-corpus test-sendwait-stress


all: vendor build

# Explicit `all`: in the pinned tinyactor Makefile the first target is
# tools/trace_decode, so a bare sub-make would skip tavm/lib entirely.
# TA 落在 vendor 树内时，脚本旁边的 tavm / dylib 需要一次树内构建（自举）；
# TA 来自安装根 / PATH 时这是 no-op。order-only 前置，不做无谓重建。
toolchain:
	@if [ "$(TA)" = "$(ROOT)vendor/tinyactor/tinyactor" ] && [ ! -x vendor/tinyactor/tavm ]; then \
	  echo "toolchain: building pinned toolchain in vendor/tinyactor"; \
	  $(MAKE) --no-print-directory -C vendor/tinyactor all || { echo "FAIL - toolchain: vendor 树内构建失败" >&2; exit 1; }; \
	fi

# trace_decode lives in the pinned vendor tree as source and is not part of
# tinyactor's default `all`. Build it explicitly for gates that decode rings;
# this also works when TA comes from an external TINYACTOR_HOME.
trace-decode: | vendor toolchain ta-gate
	@if [ ! -x vendor/tinyactor/tools/trace_decode ]; then \
	  $(MAKE) --no-print-directory -C vendor/tinyactor tools/trace_decode; \
	fi

# 漂移自愈（鸡生蛋）：ta-gate 只挂 build/test，不挂这里——否则旧树
# 永远过不了 gate。重解析可能抹掉已有 tavm，而 order-only 依赖同一次
# make 调用内只会跑一遍（先于本 recipe），所以 toolchain 自举必须紧跟
# 在重解析后显式补跑一次；外部工具链来源是 no-op。
vendor:
	@$(TA) vendor
	@$(MAKE) --no-print-directory toolchain

	@mkdir -p build
$(BUILD): $(BUILD_SRCS) | vendor toolchain ta-gate
	@mkdir -p build
	@$(TA) build src/main.ta $(BUILD)
	@chmod +x bin/ai
	@echo "build: $(BUILD) + bin/ai"

$(TASK_WORKER): $(BUILD_SRCS) | vendor toolchain ta-gate
	@mkdir -p build
	@$(TA) build src/task_worker_main.ta $@

# 无论哪个入口调用 build，两份映像都必须与当前源码及 pin 配套。
build: $(BUILD) $(TASK_WORKER)

# 每个向量必须有必填字段，并在 ORIGIN.md 中有同 ID 条目；
# 另跑 W9-1 双向门（tests/origin_check.ta，W15 起为 ta 实现）：
# 反向规则覆盖 + G9.6 来源纪律 + 幽灵引用。ORIGIN_MD 可覆盖（负例演练传 /tmp 文件）。
origin-check: | toolchain ta-gate
	@set -e; \
	ORIGIN_MD="$(ORIGIN_MD)" $(TA) run tests/origin_check.ta .; \
	echo "origin-check: PASS ($(ORIGIN_MD))"

# W9-1 G9.1+G9.6：规则↔向量双向门独立入口（origin-check 已内含同一脚本）。
rule-vector-check: | toolchain ta-gate
	@ORIGIN_MD="$(ORIGIN_MD)" $(TA) run tests/origin_check.ta .

# 发现并运行所有已存在的 tests/*_test.ta；没有测试文件时空 glob 不算失败。
# W9-6-fix：把 W9-2 的 skip 契约门并入常规 L1 聚合门（离线可跑），
# 防止 run_cases.py 的 opt-in SKIP 语义回归时常规门仍全绿。
# 并发由 tests/pool.sh 调度（每文件独立进程，输出落盘后按原序重放；
# 语义与串行一致：按序第一个失败即以其 rc 退出。TEST_JOBS 覆盖 worker 数）。
test: vendor origin-check test-e2e-skip-gate | toolchain ta-gate
	@set -e; \
	if [ -z "$(TIMEOUT)" ]; then \
	  echo "FAIL - test watchdog: neither timeout nor gtimeout found" >&2; \
	  exit 1; \
	fi; \
	mkdir -p tests/tmp; \
	files="$(TESTS)"; \
	if [ -n "$(SHARD)" ]; then \
	  files=$$(echo $$files | tr ' ' '\n' | awk -v i="$(word 1,$(subst /, ,$(SHARD)))" -v n="$(word 2,$(subst /, ,$(SHARD)))" 'NF && NR % n == i - 1' | tr '\n' ' '); \
	  [ -n "$$files" ] || { echo "FAIL - test: SHARD=$(SHARD) 选出 0 个文件" >&2; exit 1; }; \
	fi; \
		if [ -z "$$files" ]; then echo "test: 未发现 tests/*_test.ta，跳过"; exit 0; fi; \
	bash tests/pool.sh tests/tmp/pool $$files; \
	echo "test: PASS"

test-module: vendor origin-check | toolchain ta-gate
	@set -e; \
	if [ -z "$(M)" ]; then echo "用法: make test-module M=<name>" >&2; exit 2; fi; \
		f="tests/$(M)_test.ta"; \
	if [ ! -f "$$f" ]; then echo "test-module: 未找到 $$f" >&2; exit 2; fi; \
	mkdir -p tests/tmp; \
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

coverage-ta: vendor | toolchain ta-gate
	@python3 tests/test_coverage_report.py
	@if [ -z "$(TIMEOUT)" ]; then echo "FAIL - test watchdog: neither timeout nor gtimeout found" >&2; exit 1; fi
	@mkdir -p build
	@bash scripts/coverage_ta.sh $(TESTS)

# L2：真实 agent loop + loopback fake LLM/工具/WAL/trace 的组合场景。
test-scenarios: vendor origin-check | toolchain ta-gate
	@set -e; \
	if [ -z "$(TIMEOUT)" ]; then \
	  echo "FAIL - test watchdog: neither timeout nor gtimeout found" >&2; \
	  exit 1; \
	fi; \
	mkdir -p tests/tmp; \
	if $(TIMEOUT) --signal=TERM --kill-after=5s $(AI6_TEST_TIMEOUT) $(TA) run tests/scenarios_test.ta; then :; else \
	  rc=$$?; \
	  if [ "$$rc" -eq 124 ] || [ "$$rc" -eq 137 ]; then \
	    echo "FAIL - tests/scenarios_test.ta: wall-clock timeout after $(AI6_TEST_TIMEOUT)s" >&2; \
	  fi; \
	  exit "$$rc"; \
	fi

# L3-offline：fake LLM 的日常机械回归（网络不可用 / CI 用）；交付门禁以 real 为准。
smoke: build trace-decode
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
	@python3 tests/task_wait_interrupt_smoke.py

# L3：真模型端到端 case（答案级 oracle + 通用不变量），详见 tests/e2e/README.md。
# 用法：make test-e2e [CASES="tests/e2e/cases/x.json ..."] [E2E_MODEL=<m>]
E2E_MODEL ?= ollama/qwen
test-e2e: build trace-decode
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
test-corpus: vendor origin-check | toolchain ta-gate
	@set -e; \
	if [ -z "$(TIMEOUT)" ]; then \
	  echo "FAIL - test watchdog: neither timeout nor gtimeout found" >&2; \
	  exit 1; \
	fi; \
	list="$(AI6_CORPUS_LIST)"; \
	if [ -z "$$list" ]; then \
	  list="$(CORPUS_LIST)"; \
	  $(TA) run tests/corpus_list.ta "$$list"; \
	fi; \
		if $(TIMEOUT) --signal=TERM --kill-after=5s $(AI6_TEST_TIMEOUT) \
	  env AI6_CORPUS_LIST="$$list" $(TA) run tests/session_test.ta; then :; else \
	  rc=$$?; \
	  if [ "$$rc" -eq 124 ] || [ "$$rc" -eq 137 ]; then \
	    echo "FAIL - tests/session_test.ta: wall-clock timeout after $(AI6_TEST_TIMEOUT)s" >&2; \
	  fi; \
	  exit "$$rc"; \
	fi




# Repository-level installation (entrypoint + versioned bundle); unchanged
# from the pre-flatten root Makefile.
install:
	sh scripts/install.sh
