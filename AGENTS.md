# AGENTS.md

`ai` is an ACP-first TinyActor agent with a Go `run6` TUI frontend. The maintained agent implementation is under `6/`; read `6/AGENTS.md` before changing it. The `go` branch preserves the former Go agent and receives blocking fixes only; new development belongs on `main`.

Language: code, comments, commits, `docs/` → English; chat/reviews → 中文. In `6/`, its guide wins.

## Hard rules

- Never commit to `main`. Branch from `origin/main` in a worktree (`<feat|fix|docs|test|analysis>/<slug>`), push, open a PR.
- Preserve ACP and session compatibility; consult `6/docs/` and `6/tests/ORIGIN.md` before changing contracts. Historical Go source citations refer to commit `2868ba89ac56a6b334c1285406a5d20c914c814c` on the `go` branch.
- Verify paths and names in current docs against code. `docs/archive/` is historical; `docs/adr/` is immutable.
- Architecture changes require `README.md`, relevant docs, and `CHANGELOG.md` updates.

## Tests

```sh
make -C 6 test-module M=<name>
make -C 6 build test test-scenarios smoke origin-check
sh scripts/test-install.sh
```

Real-model tests are opt-in. CI runs sharded TA tests, scenarios, offline smoke and installation verification. Run focused tests during iteration; report failures and skipped gates accurately.

## Maintenance

- TinyActor dependencies are pinned in `6/tinyactor.deps` and `6/tinyactor.lock`; vendor output is not committed.
- Debug using this worktree's `6/bin/ai`; avoid real sessions for tests.
- Periodic audit: `reclaim-entropy` skill; append deferred candidates to `docs/simplification-notes.md`. Clean only runs you created.
- Sessions: `~/.ai/sessions/--<cwd>--/`; skills: `~/.ai/skills/` and `.agents/skills/`; traces: `~/.ai/traces/`.
