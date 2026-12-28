# Documentation


## Current documentation

- [Project and installation](../README.md)
- [Architecture](architecture.md)
- [TinyActor design contracts](../6/docs/design/README.md)
- [TinyActor module contracts](../6/docs/modules/README.md)
- [Test provenance and deviations](../6/tests/ORIGIN.md)
- [Simplification notes](simplification-notes.md) (append-only)

Other root documents predate the TinyActor-only cutover and may describe Go behavior. They are historical references, not current implementation specifications. The Go source they cite is available at [commit 2868ba8](https://github.com/tiancaiamao/ai/tree/2868ba89ac56a6b334c1285406a5d20c914c814c).

## Design Notes

Behavior and rationale kept separate from implementation details so the design does not go
stale when code moves.

| Document | Topic |
|----------|-------|
| [`design-bash-task-lifecycle.md`](design-bash-task-lifecycle.md) | Shared design for tool-batch durability, managed shell tasks and completion delivery |
| [`design-env-slash-command.md`](design-env-slash-command.md) | Operator-only `/env` slash command for bash environment injection |

## ADRs

Architecture Decision Records — immutable historical decisions.

| ADR | Topic | Status |
|-----|-------|--------|
| [001](adr/001-rpc-first-design.md) | RPC-First Design | Accepted |
| [002](adr/002-code-driven-workflow.md) | Code-Driven Workflow Engine | Superseded — workflow system removed |
| [003](adr/003-tmux-subagent.md) | Tmux for Subagent Isolation | Superseded — bridge-per-agent architecture |
| [004](adr/004-agents-instruction-loading.md) | AGENTS.md Instruction Loading | Accepted |

## Archive

[`archive/`](archive/) contains historical design proposals and completed task specs.
These are not actively maintained — read for context only.