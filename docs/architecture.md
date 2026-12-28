# Architecture

The maintained agent implementation is the TinyActor application under `6/`. The interactive TUI is split into two components: the `airun` launcher script owns the serve lifecycle (start, wait for the control socket, stop on exit), and `ai6-tui` (Go) attaches to the TA backend as a pure ACP client over the run's control socket; the former Go agent is not maintained on `main`. `6/src/main.ta` dispatches CLI and ACP requests and assembles runtime dependencies. The modules under `6/modules/` implement configuration, LLM access, tools, session persistence, context management, the agent loop, ACP and local control clients.

ACP is the public control protocol over stdio or Unix sockets. A long-lived agent processes turns; session and compaction state are persisted under `~/.ai`. See [TinyActor design contracts](../6/docs/design/README.md), [module contracts](../6/docs/modules/README.md), and [upstream decisions](../6/docs/upstream/DECISIONS.md) for authoritative details.

`6/Makefile` builds the main and worker bytecode images against the locked TinyActor toolchain. `6/bin/ai` launches them with the VM. `scripts/install.sh` bundles the matching runtime, libraries and images for standalone installation.

The former Go architecture is preserved in the [`go` branch](https://github.com/tiancaiamao/ai/tree/go) and its [architecture document at the cutover commit](https://github.com/tiancaiamao/ai/blob/2868ba89ac56a6b334c1285406a5d20c914c814c/docs/architecture.md). Go receives blocking fixes only.
