# Session-owned shell tasks

Go and TinyActor use managed `bash` by default when the session's role allows
`bash`, `task_wait`, and `task_kill`. TinyActor's standard `make -C 6 build`
builds the companion worker used by `6/bin/ai`. See the
[shared design](../../docs/design-bash-task-lifecycle.md) for the contract.

| `bash` input | Maximum foreground wait | Hard execution deadline |
|---|---:|---:|
| `timeout` omitted | 120 s | 14,400 s |
| `timeout: 60` | 60 s | 60 s |
| `timeout: 120` | 120 s | 120 s |
| `timeout: 600` | 120 s | 600 s |
| `timeout: 0` | 120 s | None |

A hard deadline at or before the foreground budget ends execution without
handoff. Explicit positive deadlines are capped at four hours. If either
control is unavailable, `bash` remains foreground-only and retains the
previous 120-second default execution limit.

Do not rerun a handed-off command. Use `task_wait` for a result, continue
other work, or let completion wake the active session. A wait timeout or
abort releases only the wait; use `task_kill` to request termination of the
owned command group. An empty-ID snapshot (`ids: [], timeout: 0`) pages
session task records. An empty `cursor` is equivalent to omitting it, including
for ID-specific waits; a nonempty cursor is valid only for an empty-ID snapshot.
Each managed invocation records the original call ID in
`<session>/tasks/<id>/meta.json`. There is no retry when the outcome cannot
be confirmed.

The worker owns the launch permit, bounded output tail and terminal result.
It runs one `/bin/sh -c` and enforces hard deadlines and cancellation on the
owned process group. The registry never sends signals based on a saved PID.
An unjoined child in the owned group can be terminated at shell exit.

An unverified outcome retains its active slot. The active session delivers a
handed-off result only after its original tool batch is fully paired. A
successful, durable model response records a receipt; a failed response leaves
the result available on the next valid request. Task output records remain on
disk; transcript compaction does not reclaim them.

Go tests run in `make test`; TinyActor exercises the default CLI and companion
worker with an offline model in `make -C 6 smoke`.