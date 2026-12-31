# Simplification Notes

Rejected or deferred simplification candidates from [reclaim-entropy](../.agents/skills/reclaim-entropy/SKILL.md)
audits. Purpose: don't re-analyze the same candidate twice, and don't lose the
evidence for why a tempting cut was not made.

Append-only. Never delete an entry — mark it `done` (with PR link) once the
cut is implemented. Revisit a `deferred` entry only when the recorded
revisit condition is met.

## Entry format

```markdown
## <candidate name> — <status>

- **Status**: rejected | deferred | done (PR #NNN)
- **Date**: yyyy-mm-dd
- **Surface**: files / symbols / config keys
- **Evidence**: why it was rejected or deferred (consumers found, ADR backing,
  dynamic reachability, compatibility obligation)
- **Revisit when**: what new evidence would make this worth re-examining
```

## Entries

## auth no-proxy wrappers + llm parseProxyURL — deferred

- **Status**: deferred
- **Date**: 2026-09-19
- **Surface**: `pkg/auth/codex_oauth.go` (`RefreshCodexToken`, `LoadCodexCredentials` — the no-proxy variants shadowed by `*WithProxy`), `pkg/llm/openai_responses.go` (`parseProxyURL`, self-documented as "retained for compatibility with proxy configuration tests")
- **Evidence**: zero production consumers found (deadcode + full-repo grep); `pkg/auth/netutil.go` has its own live `parseProxyURL`. Deferred because they cross into auth territory (trust-boundary caution in this skill) and the llm one is test-only — should follow the "test-only API" rule (move to `_test.go`), but was outside the requested batch.
- **Revisit when**: next entropy pass on `pkg/auth`/`pkg/llm`, or when the proxy tests are reworked.

## Duplicate request context assembly for task completion — deferred

- **Status**: deferred ([#614](https://github.com/tiancaiamao/ai/issues/614))
- **Date**: 2026-12-30
- **Surface**: `modules/agent/loop.ta` (`visible_wait_inputs`, `request_messages`, `send_prepared_request`)
- **Evidence**: When a blocking wait produces a candidate input, the loop builds the context to check visibility, then rebuilds it with any pending task event. This is a request and WAL receipt boundary, so a local deletion could acknowledge an input the model did not receive. No production receipt loss was established.
- **Revisit when**: A test can verify that the transmitted input and the persisted assistant response justify each receipt, including when context shaping drops a wait result.

## ACP send waits on a shared turn boundary — deferred

- **Status**: deferred ([#615](https://github.com/tiancaiamao/ai/issues/615))
- **Date**: 2026-12-30
- **Surface**: `modules/acp/client.ta` (`send_loop`), `modules/transport/hub.ta`
- **Evidence**: A waiter completes on the next broadcast `_turn_end`, not necessarily its own. The legacy ctl fix in #595 intentionally did not change this ACP path.
- **Revisit when**: An offline two-prompt test can verify that the waiter follows its own turn on the Unix ACP path without changing the public reply shape.

## serve_acp_socket / acp_register_and_listen lifecycle duplication — deferred

- **Status**: deferred
- **Date**: 2026-12-31
- **Surface**: `src/main.ta` (`serve_acp_socket` ~L1469, `acp_register_and_listen` ~L2649)
- **Evidence**: Both entries now share the same shape from #546: `hub.new_acp` → `unix.listen` (+ identical long-TMPDIR fallback log) → `record_acp_socket` → `acp_runtime_with_registry` → `start_bound_acp(..., true)` → `wire_acp_event_fanout` → watchdog/registry wiring. They differ in the tail: serve blocks on `wait_stop` + `unix.close`; acp returns an `AcpHost` and adds the stdio slot + `acp_watch_stdio_exit` poller. Extracting a shared bind helper would shrink two copies of the assembly sequence, but it crosses two entry-point lifecycles in one change and #624 was already open — moving complexity, not deleting a contract, so it does not belong in that PR.
- **Revisit when**: A third entry point needs the same bind sequence, or either entry gains a behavior the other must mirror again (third copy forces the extraction).

## real_acp_wait `'stopped` branch — deferred (likely unreachable)

- **Status**: deferred
- **Date**: 2026-12-31
- **Surface**: `src/main.ta` `real_acp_wait` (1 receive branch), fed by the `stop` actor in `deps.build_common` (`deps.ta` ~L3963) via `close_line` (~L4347)
- **Evidence**: `'stopped` requires `close_line`, which only the ctl loopback server's `ServerShutdown`/busy-TurnEnd paths call. New `ai acp` runs register no ctl socket (ACP-only control plane), and the acp runtime maps `/quit` to `Closed` directly, so no in-process sender appears to exist. Not cut because: (a) the branch is 1 line of symmetry with serve's `wait_stop`, (b) deleting it changes the failure mode — if the "no ctl client" invariant ever breaks, today the host finishes gracefully, after the cut it would block on a selective receive forever. Net reduction too small against the robustness regression.
- **Revisit when**: The ctl loopback server stops being spawned for `serve_mode=2`, or `wait_stop`/`'stopped` machinery is itself reworked.
