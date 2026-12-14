# AGENTS.md

`ai`: Go agent (`go1.24`, module `github.com/tiancaiamao/ai`); ACP over stdio/Unix socket, ZAI OpenAI-compatible API.

`6/` is the in-repo TinyActor (TA) rewrite; `6/AGENTS.md` governs that subtree (Chinese docs/comments). Read it before touching `6/`.

Language: code, comments, commits, `docs/` → English; chat/reviews → 中文. In `6/`, its guide wins.

## Hard rules

- ⛔ Never commit to `main`. Branch from `origin/main` in a worktree (`<feat|fix|docs|test|analysis>/<slug>`), push, open PR.
- Reuse `pkg/protocol` structs; keep `pkg/session` format compatible.
- Go is current production but unmaintained after TA parity: no Go-only features. Until then implement + test changes in **both** trees; sync shared contracts (ACP/session/prompt/compaction) in `docs/` + `6/docs/`; record deviations in `6/tests/ORIGIN.md`; PR must say which trees are covered.
- Verify every path/type/name in docs against code. `docs/archive/` historical, `docs/adr/` immutable.

## Tests (iterate partially)

```bash
go test ./pkg/<pkg>/... -count=1                          # package tree
go test ./pkg/<pkg> -run '<Pattern>' -v -count=1           # test/group; -run regexp, -count=1 skips cache
make -C 6 test-module M=<name>                             # matching TA partial gate
```

`make test` (full `./pkg/...` + coverage) is slow; `make coverage-check` needs its full `coverage.out`. `make e2e` needs a model: opt-in only. `make test-ci` is the CI subset.

Before PR: `make fmt` / `make fmt-check`, `go build ./...`, focused tests, `git diff` + `git diff --cached`. Check copy-paste errors, unused imports/functions in tests, unchecked `err`. Other: `go install ./cmd/ai`.

## Docs

Package details: `pkg/*/README.md`. Architecture changes → `README.md`, `docs/*.md` (`docs/README.md` index), `CHANGELOG.md` (what + why, grouped by topic); package add/remove/rename → also `docs/architecture.md`.

## Maintenance

- Deps: `go mod tidy` + `make deps`; commit `go.mod`/`go.sum` together. TA pins: `6/tinyactor.deps`/`6/tinyactor.lock`.
- CI: build/vet/fmt-check/test/coverage-check + `ta-tests`; all must pass.
- No tag/version-bump process; `pkg/version` derives `GitCommit` from VCS build info.
- Debug: `make build` → `ai acp` (stdio NDJSON) or `ai serve --id <id> --id-file <path>`; `ai watch --id <id>`, `ai send --id <id> --wait "..."`, `ai kill <id>`. Config `~/.ai/config.json`, `~/.ai/models.json`; avoid real sessions.
- Periodic audit: `reclaim-entropy` skill; append deferred candidates to `docs/simplification-notes.md` (append-only, mark `done` with PR). Clean only runs you created.
- Paths: sessions `~/.ai/sessions/--<cwd>--/`, skills `~/.ai/skills/` + `.agents/skills/`, traces `~/.ai/traces/`.