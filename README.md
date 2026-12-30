# ai — TinyActor AI coding agent

`ai` is an ACP-first coding agent built on TinyActor ([entry point](src/main.ta), [modules](modules/)). The interactive TUI is `airun`: a launcher script that starts the TinyActor backend and attaches `ai6-tui` (a Go bubbletea client) to it over ACP as a plain control-socket peer, the same role as `watch`/`send`. The `ai` entrypoint forwards all CLI commands to TA; the Go agent implementation is not included in `main`. The former Go implementation remains on the [`go` branch](https://github.com/tiancaiamao/ai/tree/go) for blocking fixes only. For current TinyActor contracts and historical Go porting references, see the [documentation index](docs/README.md).

## Build and install

Install Go, a C toolchain and OpenSSL development libraries, then build the TinyActor toolchain at the exact revision in `tinyactor.lock`:

```sh
git clone https://github.com/tiancaiamao/tinyactor /tmp/tinyactor
git -C /tmp/tinyactor checkout --detach "$(awk '$1 == "tinyactor" {print $4}' tinyactor.lock)"
make -C /tmp/tinyactor all
export TINYACTOR_HOME=/tmp/tinyactor
make build
make install                 # ~/.local/bin/ai
# or: make install PREFIX=/some/prefix
```

Add `~/.local/bin` (or `PREFIX/bin`) to `PATH`. Installation bundles the matching runtime and both application images; older bundles are retained for running processes. `bin/ai` can also run directly after building.

Session roots are discovered in-process by looking for the nearest `.git` directory or worktree file, without running Git. Outside a worktree the current directory is used. Git environment overrides and unusual repository layouts are not supported for this discovery.

## Usage

```sh
ai --help
airun                          # launcher + TUI; starts the TA backend and attaches over ACP
ai serve --id my-run --id-file /tmp/my-run.id --role coder --input-file /tmp/task.md
ai watch --id my-run --follow --pretty
ai send --id my-run --wait 'Continue'
ai kill my-run
ai ls --all --json
ai acp                         # ACP over stdio
ai history help
```

The former Go-agent `run`, `models`, and `login-codex` commands are not part of the TinyActor CLI. Existing workflows using them must migrate or use the `go` branch. See [TA design](docs/design/README.md), [module contracts](docs/modules/README.md), and [test provenance](tests/ORIGIN.md) for details and compatibility limitations.

## Tests

```sh
make test                       # TA unit tests and contract gates
make test-scenarios
make smoke                      # offline fake LLM
make test-module M=agent   # focused test
make coverage-ta          # TA tests and scenario coverage
sh scripts/test-install.sh      # standalone install smoke
go test -mod=mod ./...          # Go frontend tests
```

Root `vendor/` belongs to TinyActor. Use `-mod=mod` for direct Go builds and tests so Go resolves dependencies from `go.mod`.

Tests require GNU `timeout` or `gtimeout`. See [TA coverage](docs/coverage.md) for the report's scope and limitations. Real-model tests are opt-in; see the root `Makefile`. CI runs TA test shards, scenario and offline smoke gates. Historical Go-derived source citations refer to commit [`2868ba8`](https://github.com/tiancaiamao/ai/tree/2868ba89ac56a6b334c1285406a5d20c914c814c).
