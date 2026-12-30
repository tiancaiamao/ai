# Runtime architecture

- [`src/main.ta`](../src/main.ta) dispatches CLI and ACP entry points; [`src/deps.ta`](../src/deps.ta) assembles runtime dependencies for [`modules/`](../modules/).
- [`scripts/airun`](../scripts/airun) starts and stops `ai serve`. [`ai6-tui`](../cmd/ai6-tui/) attaches as a Go ACP client over the run's Unix control socket. `ai acp` exposes the same public protocol over stdio. See the [ACP contract](design/rpc-protocol.md) and [control commands](design/agent-control.md).
- A long-lived agent serializes turns. The inner loop streams model responses, executes tools, and sends results back to the model. The outer loop owns turn admission and terminal events. The session actor persists and hydrates the JSONL history under `~/.ai`; [session recovery](design/session-and-resume.md) and [task lifecycle](design-bash-task-lifecycle.md) describe the durability boundaries.
- Across actor boundaries, capture only the handles and data the actor needs. Copying a large dependency record into several closures can multiply arena usage; the narrow accessors in [`src/deps.ta`](../src/deps.ta) keep large wiring graphs out of ACP actors.
- The root [Makefile](../Makefile) builds the main and worker bytecode against [the pinned runtime](../tinyactor.lock). [`bin/ai`](../bin/ai) runs the main image. The [installer](../scripts/install.sh) bundles the matching images and runtime, plus the launcher and Go frontend.

For boundary rules see the [architecture contract](design/architecture.md); for internal seams and test vectors see [module contracts](modules/README.md). The [former Go architecture](https://github.com/tiancaiamao/ai/blob/2868ba89ac56a6b334c1285406a5d20c914c814c/docs/architecture.md) is historical.
