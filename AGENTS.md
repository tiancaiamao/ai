# AGENTS.md

`ai` is an ACP-first TinyActor agent (`src/`, `modules/`) with a Go TUI (`cmd/ai6-tui`). `airun` owns the interactive serve lifecycle; `ai run6` remains its installed alias. The former Go agent on `go` receives blocking fixes only. New development belongs on `main` via PRs.

Use English for code, comments, commits and new docs; use Chinese for chat and reviews.

## Hard rules

- Never commit to `main`. Branch from `origin/main` in a worktree (`<feat|fix|docs|test|analysis>/<slug>`), push, and open a PR.
- Preserve ACP and session compatibility. Before changing behavior, check the [relevant design and module contracts](docs/README.md) and [test provenance](tests/ORIGIN.md). Record new design decisions in the owning contract and update provenance with the implementation. Each behavior rule needs a test vector backed by source, measurement, or a specification.
- ACP is the public protocol over stdio and Unix sockets; don't add another public wire protocol. `ls/send/watch/kill` are ACP clients too (`~/.ai/runs/<id>/control.sock`) — no separate ctl envelope. Reuse the long-lived agent across turns; hydrate on session load rather than creating a fresh agent for each prompt. Keep one terminal event per turn and preserve the outer turn / inner tool-loop separation.
- Preserve lazy linear JSONL sessions (layout aligned verbatim with the original Go implementation; no fork/rewind/entry trees) and recorded deviations, frozen prompt prefixes, and tested compaction behavior (the full ask-LLM design — canary, official templates, archived paging; no simplified variant). Keep side effects behind narrow dependencies. Don't add generic middleware or hooks.
- Module dependencies stay one-directional and acyclic: `common ← config/llm/tools/trace ← context ← agent ← acp/ctl ← CLI`. Actors hold only `Pid`.
- Verify docs against code. `docs/archive/` and upstream snapshots are historical; `docs/adr/` is immutable. Historical Go citations refer to commit `2868ba89ac56a6b334c1285406a5d20c914c814c` unless a citation specifies another revision. Architecture changes require README, relevant docs, and CHANGELOG updates.

## Validation

Run from the repository root:

```sh
make test-module M=agent
make build test test-scenarios smoke origin-check
sh scripts/test-install.sh
go test -mod=mod ./...
```

Use fake models and isolated sessions for regression tests. Real-model tests are opt-in; `test-corpus` reads real sessions. GNU `timeout` or `gtimeout` is required. Use unique paths under `tests/tmp/` for parallel tests; report failures and skipped gates accurately. A run under `TA_LOOSE=1` is not proof against the pin.

Subset and serial runs: `make test TESTS="tests/agent_test.ta tests/llm_test.ta"`; `TEST_JOBS=1 make test TESTS="..."` reproduces concurrency races in single-worker order. Other gates: `test-acp`, `test-e2e [CASES="..."]`, `check-real`, `trace-decode`. CI (`ta-tests` shards + `ta-gates`) covers unit tests, scenarios, offline smoke and install verification; `smoke-real`/`test-e2e`/`test-corpus` are manual. There is no release process — no tags or version bumps.

## Maintenance

- Dependencies are pinned in `tinyactor.deps` and `tinyactor.lock`; `vendor/` is generated. Use `-mod=mod` for direct Go commands. Refresh the lock with `tinyactor vendor --update`; don't bypass a mismatched toolchain. Record TinyActor language/tooling friction upstream rather than accumulating local workarounds.
- Debug with this worktree's `bin/ai` after `make build`; it resolves its own `build/ai6.tabc` and VM via `TINYACTOR_HOME`, PATH, or `vendor/tinyactor`. Avoid installed binaries or real sessions when comparing branches. Manual loop: `bin/ai serve --id <id> --id-file <path>` → `bin/ai watch --id <id> [--follow --pretty]` / `send --id <id> --wait "text"` / `kill <id>`; `bin/ai acp` speaks stdio NDJSON.
- Use `reclaim-entropy` for audits and append deferred candidates to `docs/simplification-notes.md`. Keep edits attributable — small, no drive-by changes to unrelated code. Run at most five subagents concurrently; register spawns under `~/.ai/runs/$RUN_ID/subagent`, `ai kill` them when done or failed, and clean up only your own runs. Audit-only subagents stay read-only; subagents don't spawn children without explicit approval; long outputs go to a result file.
- Sessions: `~/.ai/sessions/--<cwd>--/`; skills: `~/.ai/skills/` and `.agents/skills/`; runtime trace rings: `~/.ai/runs/<id>/trace-*.bin`.
