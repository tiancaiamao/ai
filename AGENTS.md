# AGENTS.md

Concise project guidance for coding agents.

## Project

- `ai` — Go-based AI coding agent (`go1.24`, module `github.com/tiancaiamao/ai`)
- Interface: ACP over stdio or Unix socket, OpenAI-compatible API (`ZAI` provider)

## TinyActor (`ta`) rewrite

- `6/` is the in-repo TinyActor rewrite of this agent. It has its own `6/AGENTS.md`,
  which governs that subtree (including Chinese docs/comments there) when the two guides differ.
  Read it before working in `6/`; this file describes the Go implementation in the repo root.

## Go ↔ TA transition period

- This Go tree is the current implementation, but it will stop being maintained once the `6/`
  rewrite reaches parity. Do not add Go-only features.
- Until the switch, **implement and test every feature or behavior change in both trees**:
  Go here, TinyActor in `6/`. Run the matching partial test in each tree (see below and
  `6/AGENTS.md`).
- Shared contracts (ACP methods, session format, prompt/skill assembly, compaction) must be
  updated in both `docs/` and `6/docs/`. Intentional deviations belong in `6/tests/ORIGIN.md`.
- In the PR, state which trees are covered. A fix applied to only one tree needs an explicit
  reason why the other is unaffected.

## Language Rules

| Context | Language |
|---------|----------|
| Code, comments, commit messages, docs under `docs/` | English only |
| Chat / explanations / code reviews | Chinese (中文) |

### ⛔ NEVER commit to `main`

Always create a feature branch based on origin/main,
in a git worktree directory,
modify, push, and open a PR. No exceptions.

## Commands

```bash
make fmt              # format — must pass before commit
make test             # all tests (with -timeout 30s -coverprofile)
make test-ci          # CI subset (excludes slow stress/integration tests)
go install ./cmd/ai   # build & install binary
go test ./pkg/<pkg>/...  # focused tests for a single package
```

## Partial tests (default during development)

`make test` runs every `./pkg/...` package with coverage and is slow. Run only what you changed:

```bash
go test ./pkg/<pkg>/... -count=1                          # one package tree
go test ./pkg/<pkg> -run '<TestNamePattern>' -v -count=1  # one test or group
go test ./pkg/llm -run TestStream -v -count=1             # example
```

- `-run` is a regexp; `-count=1` bypasses Go's test cache.
- `make coverage-check` needs a full `coverage.out`: run it in the PR/CI gate, not while iterating.
- `make e2e` is opt-in and needs a reachable model; never part of a quick local check.
- For cross-tree changes, also run the matching TA partial gate (`make -C 6 test-module M=<name>`).

## Pre-PR Checklist ⚠️

**Before pushing / creating PR**, run these checks to avoid CI failures:

```bash
# 1. Format check (must pass)
make fmt

# 2. Build check (catch syntax errors, missing imports)
go build ./...

# 3. Run relevant tests
make test          # full test suite
# OR focused test:
go test ./pkg/<pkg>/...

# 4. Review changes (check for copy-paste errors, dead code, etc.)
git diff           # review unstaged changes
git diff --cached  # review staged changes
```

**Common failure patterns to check manually:**
- Copy-paste errors: duplicate lines, partially deleted blocks (e.g., missing `)`, duplicate log calls)
- Unused imports/functions: `go build ./...` doesn't catch unused code in tests
- Missing error handling: check if `err` is checked after all function calls
- Documentation: README.md and docs/ updated if architecture changed

## Key Packages

Core packages (see `pkg/*/README.md` for details, `pkg/` for full list):

| Package | Role |
|---------|------|
| `cmd/ai/` | Entry point. `main.go` parses flags and dispatches subcommands |
| `pkg/app/` | Application lifecycle, agent/session setup, handlers, and runtime capabilities consumed by ACP |
| `pkg/protocol/` | ACP server/client and protocol message handling |
| `pkg/transport/` | Newline framing, stdio, Unix sockets, and dialing |
| `pkg/agent/` | Agent loop, tool execution, hooks, streaming, checkpoint recovery |
| `pkg/context/` | `AgentContext`, messages, `Tool` interface, `Compactor` interface |
| `pkg/compact/` | LLM-driven compaction (LLMDecide mode) |
| `pkg/session/` | JSONL session persistence, lazy loading, compaction snapshots |
| `pkg/tools/` | Built-in tools (`read`, `write`, `edit`, `bash`, `grep`, `change_workspace`, `find_skill`). Registered in `pkg/app/rpc_setup.go` |
| `pkg/skill/` | Skill loading, parsing, formatting, progressive disclosure ranking |
| `pkg/prompt/` | System prompt builder |
| `pkg/config/` | Config, auth, model specs |
| `pkg/agentconfig/` | `agent.yaml` loading (system prompt, memory, middleware, tool filtering) |
| `pkg/middlewares/` | Hook-based guards (e.g. destructive command detection) |

## Documentation Maintenance

**Before any commit**, check if docs need updating:

1. Modified a package? → check its `pkg/*/README.md`
2. Changed architecture/RPC/session/compaction? → update `docs/*.md` (see `docs/README.md` index)
3. Added/removed/renamed a package? → update root `README.md` + `docs/architecture.md`
4. **Architecture-level change** (new feature, removed feature, design pivot)? → add `CHANGELOG.md` entry explaining **what changed and why**, not just what the commit did. Group by topic, not by date. See existing entries for style.

**Verify every file path, type name, function name in live docs against actual code.**

`docs/archive/` = historical, not maintained. `docs/adr/` = immutable.

## Maintenance

- **Dependencies**: after changing `go.mod`, run `go mod tidy` and `make deps` (`go mod download`
  + `go mod verify`); commit `go.mod` and `go.sum` together. TA dependencies are pinned in
  `6/tinyactor.deps` / `6/tinyactor.lock` — see `6/AGENTS.md`.
- **Branches / PRs**: branch from `origin/main` in a worktree, never commit to `main`. Existing
  convention is `<feat|fix|docs|test|analysis>/<short-slug>`. Keep each PR to one topic; CI
  (`build`, `vet`, `fmt-check`, `test`, `coverage-check`, and the `ta-tests` job) must pass.
- **Releases / versions**: there is no tag or version-bump process. `pkg/version` derives
  `GitCommit` from VCS build info; do not invent a release step or bump a version file.
- **Local debug loop**: `make build` (or `go install ./cmd/ai`), then `ai acp` (stdio NDJSON)
  or `ai serve --id <id> --id-file <path> ...` (Unix socket), with `ai watch --id <id>`,
  `ai send --id <id> --wait "..."`, `ai kill <id>`. Config lives in `~/.ai/config.json` and
  `~/.ai/models.json`; avoid touching real sessions when reproducing.
- **Periodic audit / cleanup**: use the `reclaim-entropy` skill to find dead maintenance surface.
  Append rejected or deferred candidates to `docs/simplification-notes.md` (append-only; mark
  `done` with the PR link, never delete entries). Clean only runs you created. `docs/archive/`
  is historical; `docs/adr/` is immutable.

## Guardrails

- Reuse the shared protocol structs from `pkg/protocol`; don't duplicate types.
- Keep compatible with `pkg/session/` persistence format.

## Runtime Notes

- Sessions: `~/.ai/sessions/--<cwd>--/`
- Skills: `~/.ai/skills/` + `.agents/skills/`
- Traces: `~/.ai/traces/` (Perfetto-compatible, see `pkg/traceevent/config.go`)