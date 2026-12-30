# Security and compatibility boundaries

## Operator commands and credentials

- [`/env`](env-and-slash.md) is an operator command, not a model tool. Its in-memory overrides affect future Bash children, not the agent process. Command input and replies stay out of session history and subscriber streams. This is not output redaction: a child can still print or transmit an injected value. Prefer scoped, short-lived credentials.
- Bash passes sudo passwords through stdin, not arguments. Managed tasks also keep that input out of task records and their launch environment. See [task execution](../design-bash-task-lifecycle.md) and the [tool rules](../modules/03-tools.md).
- [Credential resolution](../modules/01-config.md) is auth-file first by default; `AI_API_KEY_SOURCE=env` prefers environment values. Codex uses the Responses protocol and supports a configured provider proxy, including SOCKS5h. Expired OAuth access produces an error rather than an automatic refresh. See the [provider rules](../modules/02-llm.md).

## Tool boundaries

- TinyActor path tools normalize and check paths against allowed roots. This is narrower than the former Go agent’s absolute-path handling. The lexical check in [`modules/tools/fs.ta`](../../modules/tools/fs.ta) is not a filesystem sandbox. Bash is a separate execution surface.
- The [Bash pre-execution guard](../modules/03-tools.md) blocks the tmux server shutdown command to avoid breaking unrelated runs. It is distinct from the post-execution output warning. TinyActor does not expose generalized middleware or hooks.
- Do not infer secret redaction, egress control, or an encrypted secret store from the `/env` interface. [Test provenance](../../tests/ORIGIN.md) records tested guarantees and deliberate deviations. [Simplification notes](../simplification-notes.md) record deferred changes.
