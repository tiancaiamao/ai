# Managed shell (Go prototype)

This package is exercised by its test executable only; neither `ai` nor its
`bash` tool dispatches these workers. The [shared design](../../docs/design-bash-task-lifecycle.md)
describes the release contract, not the behavior of this prototype.

A registry reserves a private directory below its session before spawning a
one-shot worker. The worker takes a lifetime file lock, claims the launch
permit and keeps the output and durable result. A separate group leader runs
one `/bin/sh -c` invocation with the original command argument, handles the
hard deadline and observes cancel requests. Only the leader signals its own
process group; the registry never sends signals based on a saved PID. `Wait`
can be interrupted independently of the command. Reopen the same session
registry to read the recorded result. Logs only retain a bounded recent tail.

The prototype does not reconcile a lost worker's group after restart: without
verified closure or a terminal result, the task stays unknown and retains its
slot. It does not implement session log reclamation, model controls, handoff,
or notifications. The Go worker uses private re-entry into the test binary to
exercise the per-invocation process boundary without adding a deployed helper.
Production wiring and the matching TinyActor implementation are follow-ups.

Run `go test -race ./pkg/tasks -count=1 -timeout=30s`; the managed-shell CI job
runs the same tests on macOS and Linux.