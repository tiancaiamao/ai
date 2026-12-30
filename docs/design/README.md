# Design contracts

These references describe behavior, not the old porting schedule. For a code map, start with the [runtime overview](../architecture.md) and [module contracts](../modules/README.md).

- Runtime and control: [architecture](architecture.md), [ACP](rpc-protocol.md), [agent control](agent-control.md), [operator commands and environment](env-and-slash.md).
- Persistence: [sessions and recovery](session-and-resume.md), [managed shell tasks](../design-bash-task-lifecycle.md), [history CLI](history-cli.md).
- Model requests: [context and compaction](context-management.md), [prompt injection](prompt-injection.md), [roles and instructions](role-and-instructions.md).
- Engineering: [observability](observability.md), [compatibility and simplifications](security-and-simplification.md), [test strategy](test-strategy.md).

Use [decisions](../upstream/DECISIONS.md) and [ORIGIN](../../tests/ORIGIN.md) when changing a contract. The [porting design](../archive/tinyactor-rewrite-design.md) and [dated gap list](GAPS.md) are historical, not the current backlog.
