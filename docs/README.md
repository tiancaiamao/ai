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

See the [design index](design/README.md), [module contracts](modules/README.md), and [security and compatibility boundaries](design/security-and-simplification.md). Keep behavior and rationale in the contract that owns them, deliberate deviations in [test provenance](../tests/ORIGIN.md), and deferred maintenance in [simplification notes](simplification-notes.md).

## History

[ADRs](adr/) are immutable. The [archive](archive/), [porting design](archive/tinyactor-rewrite-design.md), and [dated gap list](design/GAPS.md) are historical, not a backlog or a second specification.

The Go-to-TinyActor porting study is preserved in the [pre-move Git tree](https://github.com/tiancaiamao/ai/tree/048082910b859c8d12e042c1f7e0cf208f27261d/6/docs/upstream), including the copied Go documents, verification reports, and [migration decision log](https://github.com/tiancaiamao/ai/blob/048082910b859c8d12e042c1f7e0cf208f27261d/6/docs/upstream/DECISIONS.md). The former Go agent receives blocking fixes only on the [`go` branch](https://github.com/tiancaiamao/ai/tree/go); the usual Go source anchor for compatibility tests is [commit `2868ba8`](https://github.com/tiancaiamao/ai/tree/2868ba89ac56a6b334c1285406a5d20c914c814c).
