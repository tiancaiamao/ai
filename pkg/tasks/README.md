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

The tagged build routes `bash` through a one-shot worker, but still waits
for a terminal result. The existing hard timeout applies; abort requests
cancellation. The tagged build adds session-scoped `task_wait` and `task_kill`.
A wait timeout or abort does not stop a command; use `task_kill` to request
termination. An empty-ID snapshot (`ids: [], timeout: 0`) pages task records.
Each shell invocation uses the session journal that committed its tool batch and records the
normalized call ID in `<session>/tasks/<id>/meta.json`. There is no retry
when the outcome cannot be confirmed.

The worker owns the launch permit, bounded output tail (up to 64 KiB) and
terminal result. A separate group leader runs one `/bin/sh -c`, handles the
hard deadline and observes cancel requests. Only the leader signals its own
process group; the registry never sends signals based on a saved PID. An
unjoined child in the owned group can be terminated at shell exit. Reopen the
same session's registry to read the recorded result. Cancelling a registry
wait by itself does not stop the task.

An unverified outcome retains its active slot. This build does not implement
session log reclamation, automatic handoff, completion notifications, or TA
parity. Use disposable sessions; the output records remain on disk.

The managed-shell CI job runs the task and integration tests on macOS and
Linux.