# Archive

Historical documents that are no longer active but kept for reference.

These differ from live docs: they capture a snapshot in time or a decision that
has been made and finalized. They will not be updated.

## Documents

| Document | Why Archived |
|----------|-------------|
| `cache-friendly-message-architecture.md` | Design proposed CacheMode dual-mode (cache-first/context-first) + runtime_state persistence + MessageMutationPolicy. CacheMode was removed in `b28a112` (#305) when context management system was replaced by LLMDecide. The `buildCacheFriendlyLLMContext` that exists today is a different, simpler concept — just prefix alignment for compaction LLM calls. |
| `agent-debugger-design.md` | Design for benchmark debugger; `benchmark/` directory was moved out of this repo. The evolve-loop consumers (`scripts/evolve_loop.sh`, `agent/benchmarks/`) were removed with the harness-evolve era. |
| `planner-system-prompt.md` | Evolve-loop planner prompt for the autonomous harness-optimization loop (PRs #278/#279). The loop, its script and `agent/benchmarks/` artifacts are gone; kept because CHANGELOG cites it as archived here. |
| `e2e-findings.md`, `e2e-test-plan-v3.md`, `e2e-plan-v1-batches.md`, `e2e-resume.md`, `e2e-plan-inputs/` | Working docs from the original e2e scenario-validation era (test plan v1/v3, round findings, handoff notes, per-surface research inputs). The plan executed long ago; kept as evidence anchors — `tests/ORIGIN.md` cites them for rule provenance. |
| `plan-format-analysis.md` | Decision record: YAML → Markdown plan format migration. Decision is final, no longer needs active maintenance. |
| `test-analysis.md` | One-time test coverage snapshot (branch `test-infra`). Numbers are long outdated. See `docs/test-strategy.md` for current test guidance. |
| `COMPACTION_ANALYSIS.md` | Dated incident/analysis snapshot pinned to `origin/main` @ `d7b44dc` (compaction failures, OOM chain, branch divergence). Evidence was a local snapshot of runs/traces at review time; not updated as code moves. |