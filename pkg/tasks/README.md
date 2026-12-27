# Managed shell (Go dogfood)

The [shared design](../../docs/design-bash-task-lifecycle.md) describes the
release contract. Normal builds still use direct `bash`. To exercise the
managed runner in real Go sessions without replacing the installed binary:

```sh
dogfood=$(mktemp -d /tmp/ai-dogfood.XXXXXX)
GOTOOLCHAIN=go1.26.0 go build -tags managed_bash_dogfood -o "$dogfood/ai" ./cmd/ai
```

From a scratch workspace, start the server in its own terminal or tmux
session. Use a separate `HOME` for run and session storage. Set
`AI_MODELS_PATH` and `AI_CONFIG_PATH` to the absolute paths of the config
files you want to read, and supply the provider credentials in the environment.
If tool commands run Go, keep `GOTOOLCHAIN` pinned to the CI version as shown:

```sh
HOME="$dogfood" GOTOOLCHAIN=go1.26.0 "$dogfood/ai" serve \
  --name managed-bash-dogfood --id-file "$dogfood/run.id"
```

From another terminal, with `dogfood` set to the same directory:

```sh
HOME="$dogfood" "$dogfood/ai" send --wait --id "$(cat "$dogfood/run.id")" \
  'Use bash to inspect git status in this workspace.'
HOME="$dogfood" "$dogfood/ai" kill --id "$(cat "$dogfood/run.id")"
```

The tagged build runs each `bash` call once in a separate worker. When both
`task_wait` and `task_kill` are permitted and the session is persistent,
`bash` waits up to 120 seconds before returning a task ID. Omitting `timeout`
sets a four-hour execution deadline. An explicit `timeout` is the execution
limit in seconds (capped at four hours); `0` disables that limit. A shorter
execution deadline takes precedence over handoff. If the controls are not
both permitted, `bash` remains foreground-only with a hard deadline.

Do not rerun a handed-off command. Use `task_wait` for a result, continue
other work, or let completion wake the active session. A wait timeout or
abort releases only the wait; use `task_kill` to request termination of the
owned command group. An empty-ID snapshot (`ids: [], timeout: 0`) pages
session task records. An empty `cursor` is equivalent to omitting it, including
for ID-specific waits; a nonempty cursor is valid only for an empty-ID snapshot.
Each invocation records the normalized call ID in
`<session>/tasks/<id>/meta.json`. There is no retry when the outcome cannot
be confirmed.

The worker owns the launch permit, bounded output tail (up to 64 KiB) and
terminal result. A separate group leader runs one `/bin/sh -c`, handles the
hard deadline and observes cancel requests. Only the leader signals its own
process group; the registry never sends signals based on a saved PID. An
unjoined child in the owned group can be terminated at shell exit. Reopen the
same session's registry to read the recorded result. Cancelling a registry
wait by itself does not stop the task.

An unverified outcome retains its active slot. The active session delivers a
handed-off result only after its original tool batch is fully paired. A
successful, durable model response records a receipt; a failed response leaves
the result available on the next valid request. The build does not reclaim
session task logs or provide TinyActor parity. Use disposable sessions; output
records remain on disk.

The managed-shell CI job runs the task and integration tests on macOS and
Linux.