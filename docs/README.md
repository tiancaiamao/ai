# Documentation

Start with [build and usage](../README.md) and the [runtime map](architecture.md). For changes, use the relevant contract rather than the historical Go reference.

| Topic | Contract |
|---|---|
| Wire protocol, turn correlation, and updates | [ACP](design/rpc-protocol.md) |
| Serve, send, watch, and subagents | [Agent control](design/agent-control.md) |
| Session format, recovery, and hydration | [Sessions](design/session-and-resume.md) |
| Managed shell tasks, WAL ordering, and completion delivery | [Task lifecycle](design-bash-task-lifecycle.md) |
| Context and compaction | [Context management](design/context-management.md) |
| Prompt prefixes, skills, and instructions | [Prompt injection](design/prompt-injection.md), [roles and instructions](design/role-and-instructions.md) |
| Operator commands and environment | [Slash commands](design/env-and-slash.md) |
| Read-only session history | [History CLI](design/history-cli.md) |
| Traces | [Observability](design/observability.md) |
| Offline gates and coverage | [Test strategy](design/test-strategy.md), [coverage](coverage.md), [vector provenance](../tests/ORIGIN.md) |

See the [design index](design/README.md) and [module contracts](modules/README.md) for the full contract set. Follow [decisions](upstream/DECISIONS.md) for deliberate deviations and [simplification notes](simplification-notes.md) for deferred maintenance.

[ADRs](adr/) are immutable. The [archive](archive/) and [upstream snapshots](upstream/) preserve prior designs and evidence; they are not implementation guides. The former Go agent is maintained only for blocking fixes on the [`go` branch](https://github.com/tiancaiamao/ai/tree/go); the historical source cited by tests is [commit `2868ba8`](https://github.com/tiancaiamao/ai/tree/2868ba89ac56a6b334c1285406a5d20c914c814c).
