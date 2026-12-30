# Changelog

## Unreleased

- Documentation drift cleanup after the TinyActor-only cutover: `reclaim-entropy` skill coordinates now target `6/` (TA) with the Go toolchain scoped to the `go` branch; `docs/design-bash-task-lifecycle.md` marks its `pkg/...` paths as `go`-branch coordinates and fixes the dead task-guide link; the dated `COMPACTION_ANALYSIS.md` snapshot moves to `docs/archive/`.

- `make` 在 vendor 工具链漂移时自愈：`ta-gate` 不再挂在 `vendor` target 前面（鸡生蛋死锁——pull 到新 pin 后旧树永远过不了 gate，只能手动 `./vendor/tinyactor/tinyactor vendor`）。现在 `vendor` target 先行重解析到 lock 的 sha，门禁照旧挡在 build/test 前；外部安装根/PATH 工具链的漂移报错语义不变。
- `watch --pretty/--summary` now renders on the legacy ctl face too (issue #596): the renderer moved from `modules/acp/client.ta` to a shared `modules/ctl/render.ta`, and the ctl watch client reshapes ctl update events into ACP session/update frames (tracking tool id → name for `tool: <name> done` lines). On hosts where the ACP socket is unavailable, `ai watch --follow --pretty` no longer dumps raw ctl frames.
- Fix a lost-prompt deadlock: `session_actor.visible_messages` used a bare `recv()` (any-message pop + `_ -> nil`), so a prompt enqueued concurrently with a turn-boundary store lookup — the exact window a steer/cancel creates, when the server launches the next prompt while the agent drains the steered turn — could be silently consumed and never processed, leaving the ACP server's busy flag stuck true so every later prompt hung. It now uses the W16-tagged selective receive; regression test drives the race deterministically.
- `send --wait` no longer mistakes a busy-steer cancellation for its own completion: the `TurnEnd(cancelled)` emitted by the interrupted in-flight turn is ignored (text deltas from the dead turn are discarded), and the client keeps waiting for the steered turn's `TurnEnd`, bounded by `--timeout`. The busy-steer prompt ack now carries `steered: true`, and non-wait `ai send` prints `message sent to run <id> (steered: interrupted the in-flight turn)`. (#556)
- Discover session worktree roots without spawning Git, and initialize `watch` as a lightweight control client without loading agent configuration.
- Emit the contract-mandated `user_message_chunk` echo before the `/compact` handler (O10; the server slash branch skipped it, leaving clients with zero feedback during synchronous compaction), and keep failed slash command text single-prefixed (`/<name> failed: ...`) instead of stacking a second `compact failed: ...` layer from `manual_compact_reply`.
- Make non-`--wait` `ai send` write the slash `session/prompt` exactly once: the P1-1 short reply window re-armed the read pump but re-sent frames `send_start` had already written, so the server ran the command twice and every attached TUI/watch client rendered two copies of slash replies such as `/session` and `/model`.

### TinyActor-only main

- Split the `run6` frontend into independent components: `airun` (shell launcher) owns the serve lifecycle and attaches `ai6-tui`, a pure ACP client TUI on the run's control socket. `ai run6` stays a working alias for `airun`; the bundled-backend ldflags hack is gone — the installer now publishes `ai6/current` and a thin `ai` wrapper.
- Preserve the Go implementation on the `go` branch for blocking fixes only and remove it from `main`; future development targets TinyActor.
- Install the TinyActor CLI and its pinned runtime with the retained Go `run6` TUI frontend. Other former Go-agent commands such as `run`, `models`, and `login-codex` are unavailable on `main`.

Architecture decisions, major feature evolution, and the "why" behind changes.
Not a git log mirror — focus on what changed at the design level, not just what the commit did.

## Busy prompt redirection

A steer requests cancellation of the active turn and starts the new prompt
once the active turn has settled. This lets a correction interrupt a long
`task_wait` without stopping the underlying background task. Follow-up waits
for the current work; `/abort` requests cancellation without a replacement.
Cancellation is cooperative and cannot undo side effects.

## Paired `run6` installation

`make install` now installs the Go frontend with a versioned TinyActor backend,
VM, native modules and worker image. The frontend selects its own bundle instead
of a hardcoded checkout; `--backend` remains available for development. A plain
`go install` frontend requires an explicit backend for `run6`.

## Session-owned shell tasks (#558)

Foreground execution timeouts now identify the terminated task in both runtimes;
managed shell guidance distinguishes execution deadlines from handoff and avoids
suggesting tmux for a terminated command. TinyActor's embedded prompt follows
the active tool contract instead of assuming the direct-mode timeout.


Empty task-wait cursors now work as omitted cursors in both runtimes. Go also
matches TinyActor by not marking an otherwise successful correlated turn as
failed after the model handles a tool error.

Go and TinyActor now hand off long-running `bash` commands by default when
both task controls are allowed. An explicit `timeout` still terminates the
command at its execution deadline; the separate foreground wait never kills
it. Session-scoped controls and durable receipts let the agent use results
without repeating commands. ACP clients can negotiate correlation to distinguish
an internal task wake from their prompts. Existing CI runs exercise the default
paths without a separate workflow.

## Session tool-call durability (#558)

Go and TinyActor persist each complete tool-call batch before dispatch and
repair missing results without running commands again. A shared session lock
prevents recovery or compaction from racing an active turn.

## `ai watch` live fanout: legacy-turn events reach attached ACP clients; TUI (non-follow) watch streams until turn end (#544) (2026-12)

**What changed**: Two TinyActor changes fixing issue #544 (watch TUI event
stream stalls on long tasks). (1) Legacy-turn events (first `serve
--input-file` round, legacy `ai send`) now fan out to the ACP live surface:
`holder_loop` (the single sink for legacy turn events) additionally forwards
each event to the serve-side `acp_server` actor (`deps.ta#forward_acp`, wired
by `deps.wire_acp_event_fanout` from `serve_acp_socket` /
`acp_register_and_listen`), which adapts and broadcasts `session/update` to
every attached ACP connection via the hub. ACP-initiated turns keep their
W15-fix4 mirror path and never pass through the holder, so no event is
delivered twice. (2) `ai watch` without `--follow` no longer exits right
after the replay snapshot: it keeps streaming live updates until the turn
ends, sharing the follow-mode exit-code contract
(`modules/acp/client.ta#watch_loop`) — aligning with the Go TUI attach branch
(attach, replay, keep refreshing).

**Why**: A watch attached mid-turn got only the frozen replay snapshot (`__seq:0`,
no live events, exit 0) while the agent kept producing events for hours — the
freeze reported in #544 (frozen TUI at seq 527 on run `a1798005012749-32492-1`
while the server trace kept growing). The previously registered deviation
("non-follow exits after replay", `tests/ORIGIN.md`) was the bug's codification;
issue acceptance requires continuous refresh, so the deviation is now resolved:
W15-fix4's "third-party attach live fanout open item" is closed, and the
smoke workaround (wait for `agent_end` before watching) is no longer needed.

**Contracts**: `6/docs/modules/07-ctl-subagent.md` R7.8 (rewritten),
`6/tests/ORIGIN.md` new `fix/watch-live-fanout` entry + updated
`acp/watch-exit-code` source/assertions (two new non-follow cases).
Module-level regression: `tests/deps_test.ta#holder_fanout_vector`.
Thinking-delta parity (issue rider) verified already-present end-to-end:
`reasoning_content` → `ThinkingDelta` → ctl bus + ACP `agent_thought_chunk` →
watch output / `--pretty` thinking block.

## Trace: default event set aligned with Go, oversized `llm_request_json` becomes a structured digest (2026-12)

**What changed**: Two TinyActor trace changes. (1) The factory default event set
(`trace/config.ta#default_state`) now excludes `text_delta`, `thinking_delta`,
`tool_call_delta` and `llm_response_json`, matching Go's `defaultEnabledEvents`
(`pkg/traceevent/config.go:241-283`); the excluded events stay in the event
catalogue and can still be turned on with `enable`/`all`. (2) When a trace
event would exceed the per-event byte budget (60000), `llm_request_json` no
longer degrades to a 10 KB clip of the request body: `trace/types.ta` now
emits a structured digest instead — `digest:"llm_request_v1"`,
`body_bytes`/`body_sha256`, `model`, `message_count`, first 8 + last 8 messages
(`index`, `role`, `bytes`, `sha256`, 120-rune `head`), `messages_omitted`,
`tool_count`, up to 64 tool names, and a 1024-rune body `head` — dropping the
raw `json` field and *not* setting `truncated`. Fields that are not a request
body (e.g. a `raw` payload) still take the old clip path. Contracts:
`6/docs/modules/08-trace.md` R8.4/R8.13/R8.16/R8.19, trade-offs in
`6/docs/upstream/DECISIONS.md` (D-1, D-2), new vector
`tests/vectors/trace/llm-request-digest.json`, updated
`tests/vectors/trace/events-toggle.json` and
`tests/vectors/deps/trace-events-settings.json`.

**Why**: A runaway run's trace recorded every LLM request as a 10 KB prefix
(`bytes=125380`, `json` length 9932, `truncated=true`), so everything after the
system prompt was lost and two adjacent requests could not be diffed at all.
The tinyactor sink caps a payload at ~64 KiB, so raising the limit or writing
the body to a side file could not work; per-message `sha256` digests keep the
event inside the budget while still pinpointing which message was added or
changed. The default set was the other half of the noise problem: the three
high-frequency deltas and `llm_response_json` filled the ring with data Go
never records by default.

## `ai send /abort`: report the failure instead of printing a false ack (2026-12)

**What changed**: In TinyActor, a non-`--wait` `ai send` whose text is a slash
command (first non-blank character `/`) no longer returns immediately after
writing its frames. It now waits up to 2s for the one frame the server always
answers a command with: a JSON-RPC result prints `message sent to run <id>` and
exits 0, a JSON-RPC error prints nothing on stdout, forwards
`error.message` to stderr and exits 1, and a window that expires with no frame
falls back to the previous fire-and-forget behaviour. Ordinary prompt text is
unchanged (frame written, ack printed, exit 0). Contract: `6/docs/modules/10-acp.md`
R10.32, trade-off in `6/docs/upstream/DECISIONS.md` (D-3), new vector
`tests/vectors/acp/send-slash-reply.json`.

**Why**: `ai send --id <run> /abort` on an idle run printed
`message sent to run <id>` and exited 0 while the server had answered
`CommandFail("agent is not streaming")`. The ACP send path marked itself done as
soon as the frames were written, so the error frame was dropped — the CLI
claimed success for a command that did nothing. The legacy ctl path already
reported the same frame as exit 1. Known limits: whether `/abort` actually
stops a running turn still depends on the agent-side cancel path (unchanged),
and `--wait /abort` still hits the timeout because a command result is not a
`_turn_end`.

## TA `watch --follow` exit code and `session/load` failure (2026-12)

**What changed**: TinyActor `watch --follow` now derives its exit code from the
`TurnEnd` reason the way the Go watcher does: 3 when the turn ended in `error`,
0 for a normal or cancelled turn, 2 on the `--timeout` deadline, 1 when the
stream closed before the turn ended. A failing `session/load` (the server
rejects the replay while a prompt is in flight) is no longer mapped to exit 2 —
the client prints `warning: session replay failed (session/load failed: …);
showing live updates only` and keeps consuming live updates; only a non-follow
watch, whose sole output is the replay, exits 1. Shared ACP contract notes and
the TA ctl/ACP docs and origin vectors were updated.

**Why**: Watching a busy run returned exit 2 with no output within about a
second regardless of `--timeout`, because the `session/load` error was rendered
as the timeout exit code. Go's `followWatch` instead warns and follows live
updates. At the same time a failed turn exited 0, so automation reading the
exit code counted an error turn as success — the Go watcher distinguishes it
with exit 3. Go is unchanged (its watcher already behaves this way); the two
trees now agree apart from the documented non-follow divergence.

## Busy ACP session/new handshake fix (2026-12)

**What changed**: In TinyActor, `session/new` while a prompt is in flight now returns the current session id plus the model catalog and `available_commands_update` instead of `-32600`; notifications remain silent. The busy branch does not call `new_session`/`history`, so it cannot re-enter `switch_session`/WAL replay. `session/load` still rejects during a busy turn, and `session/prompt` behaviour is unchanged. Shared ACP contract docs and the TA origin vectors were updated accordingly.

**Why**: External `ai send`/`ai kill` clients open a fresh process and must complete the `session/new` handshake before their `session/prompt`/`session/cancel` reaches the server. Rejecting that handshake made steering fail with `session/new failed: cannot create session while a prompt is in flight`. The Go implementation already treats `session/new` as an idempotent handshake; the TA fix restores that behaviour while preserving the no-re-entry guard added for the earlier busy-turn incident.

## Observability loop fixes and corrected findings (2026-12)

**What changed**: Two TinyActor-only fixes came out of observing a real `ai` run. ACP
live `_turn_end._meta.reason` now carries `cancelled`/`error`/`end_turn`, and `send --wait`
exits non-zero on `cancelled` or `error`. The ctl server removes a subscriber when a broadcast write fails,
so stopped watchers no longer accumulate WARNs and failure counts on every later event. A new
observability appendix records the corrected flamegraph capture path, the real ai6 serve flamegraph
artifact and hotspots, the Go/TA `watch --session` divergence, and the limits of short clean traces.

**Why**: The first fix stops automation from treating a cancelled turn as a completed turn. The second
stops a dead ctl subscriber from producing unbounded log noise and repeated writes; this is a TA-only
behaviour because the Go tree was explicitly out of scope in this round. Go `send --wait` returns 0 on
any `_turn_end` and Go hub does not prune dead subscribers, so the two trees are not equivalent here.
The earlier flamegraph note was wrong about `TA_PROF=1`/`--profile`; the correct workflow
uses `TA_PROF_REQ` plus two `SIGUSR2` signals, which produced
`/tmp/ai6-flame/attachdir/ai6-serve-flame.svg`. The SSE/JSON hot path shown there is recorded as a
future performance candidate, not bundled into these fixes.

## `ai ls` ID 列宽与可寻址性（2026-12）

**What changed**: 表格 ID 列不再把 run ID 截成前 6 字符；Go 与 TinyActor 两侧都改为完整展示，列宽从 10 增加到 24。`--json`、run ID 生成和 `run.json` 落盘字段均未改变。

**Why**: TA run ID 形如 `a<毫秒>-<pid>-<n>`，同批 run 共享时间戳前段；前 6 字符截断会把不同 run 显示成同一个 `a17972`，使得表格里看到的 ID 无法传给 `ai history --id`、`ai watch`、`ai send` 或 `ai kill` 定位目标。列宽 24 覆盖当前 ID 形制并保留短 ID 的原有显示。


**What changed**: Compaction can now be triggered by WAL pressure independently of
the context-token estimate: at 512 KiB with no compaction anchor yet, a pending
flag is set during `wal_append` and forced once at the next tool-step boundary.
The request is claimed once, so a failed summary cannot re-arm on every append.
The session actor exposes `wal_size` so the check stays in the owner's context.
`decode_history` folds with `cons` plus one `reverse` instead of `list.append`,
which copied the growing left list on every message. `session/new` is rejected
while a turn is busy, and the watchdog crash callback fire-and-forget reaps
every per-session ACP agent instead of only cancelling the wrapper. The summary
wire-role fix is already upstream (#510) and is not repeated here.

**Why**: A 2.56 MiB / 2029-entry WAL produced zero compaction events because the
token estimate was not the real pressure signal; `scan_tail` then doubled its
window up to 2 MiB and fell back to full replay, and the quadratic hydrate made
that path ~10.5 s for 20k messages. The second lazy full hydration during an
in-flight turn ended in `crash:oom`, while the crash path left resident agents
running for ~34 minutes. An unguarded `session/new` could re-enter
`switch_session` during a busy turn. The transport retry split between the two
branches was re-audited rather than merged: main already carries head- and
body-phase retries and the summary role fix, so this change targets the
compaction anchoring and lifecycle gaps.

## Unified process-level trace stream (2026-12)

**What changed**: ai6 no longer owns a trace pipeline. `modules/trace` is a
stateless library (`types`, `sink`, `config`) that serializes business events into
an opaque JSON payload and hands them to tinyactor's process-wide trace sink;
the `actor`, `spans` table, jsonl writer, and Perfetto segment/exporter actors
are gone. Runtime (`sched`/`gc`) and business events share one binary file ring
and one decoder. `/set trace-events` is now a two-layer gate: business selectors
are filtered in the TA emit closure, runtime groups in the C sink, and runtime
groups stay factory-off so `all`/`default` cannot enable them implicitly. Span
handles carry their own name/category/parent, so no lookup state is needed for
end events. `flush()` is only called before test assertions, at ctl shutdown, and on
`ai acp` stdio EOF; turn boundaries no longer flush. Fields over 60 KiB are
clipped before the sink's ~64 KiB payload cap so large request bodies are
recorded as truncated instead of silently dropped, and non-zero `dropped()`
counts are reported at shutdown. Assertions now decode `trace-*.bin` with
`tools/trace_decode`, which also produces the Perfetto wrapper offline.

**Why**: The old flush path rebuilt Perfetto from the jsonl on every turn, and
its segmented export needed a state cursor and a separate exporter actor to
avoid blocking the sink during multi-minute exports. Moving durability to a
single-writer runtime sink removes that write amplification and the
owner/exporter split by construction, and gives runtime and business events one
ordered stream instead of a post-hoc join. The decoder becomes the single
format boundary, so format changes fail loudly instead of silently changing
byte contracts.

## ai6 trace parity with the Go agent (2026-12)

**What changed**: ai6's trace stream now matches the Go agent's observable shape
for request bodies, tool calls, and prompt-level spans. `llm_request_json` uses
the original `json`/`bytes` fields and oversized string fields are clipped by
bytes with an explicit `truncated` marker; tool execution is a `tool_execution`
B/E span surrounded by `tool_start`/`tool_end` I events, and
`tool_call_delta` is off by default again, with production filtering checked by
golden vectors. Canceled tool calls now close their `tool_execution` span with
an error end event, keeping B/E pairing intact. Each prompt emits `prompt`,
`agent_start`/`agent_end`, `event_loop`, and message I events at prompt
completion (after the turn's end, as in the Go agent). Golden vectors and the origin registry were re-pinned to the
actual emit order. The remaining `llm_call` end-field gap was audited and
recorded, not changed.

**Why**: Trace is the forensic record for long agent runs. Silent byte
truncation made request bodies unusable, the X-only tool event lost the call
arguments and error state present in the Go trace, and without prompt-level
spans there was no way to tell which turns belonged to one user prompt. File
rotation, prompt-based file naming, and the trace actor's unbounded event
retention were deliberately left out of the event-shape change (segmented
perfetto export is covered in the next section); they need a
storage/lifecycle design rather than an event-shape change.

## Bounded perfetto export via segmented parts (2026-12)

**What changed**: ai6's `flush` no longer rebuilds `trace.perfetto.json` from
the first byte of `trace.jsonl` on every turn boundary. `trace.jsonl` remains
the single source of truth; the derived Perfetto view is now split into
independently valid `{"traceEvents":[...]}` files — `trace.perfetto.json` is
segment 0 and later segments are `trace.perfetto.part-<n>.json`. A small
`trace.perfetto.state` cursor records the byte offset where the current segment
starts and its index, and is written only when a segment seals. Each flush
streams from that offset to EOF, rewrites only the current segment in a single
write, and stops at a line boundary once the configured size is reached; work
per flush is bounded by the segment size rather than by total run history.
Restarting the process replays the current segment from the state cursor, so
recovery is idempotent and earlier segments are never rewritten. The segment
size is injected through `TraceDeps` (4 MB in production, small in golden
vectors), and non-serve startup clears the cursor along with the jsonl.

**Why**: The full rebuild made flush cost and written bytes grow linearly with
session length, so long runs spent increasing time rewriting history that
never changes. Incremental appends were rejected because the Fs primitive has
no positional write and a completion marker would have to be rewritten across
segment boundaries; a state cursor plus whole-segment rewrite fits the existing
primitives while keeping every exported file valid at any flush point. Going
through tinyactor's Fs layer rather than adding `write_at` upstream keeps the
VM boundary unchanged.



## Removal of the `--max-turns` turn limit (2026-11)

**What changed**: Removed `--max-turns` from `run`, `serve` and `acp`, along with
the whole parameter chain behind it: `AppSetupParams.MaxTurns`, the `RunACP*`
signatures, `App.SetupAgent`, `LoopConfig.MaxTurns`, the loop's turn counter and
stop branch, and the `testutil.WithMaxTurns` harness option. Tests and docs that
only exercised the turn limit were removed; the tool-loop guard, timeouts and
`--timeout` are unchanged.

**Why**: The flag did not actually exit the process when the limit was reached.
That bug went unreported and unnoticed for a long time, which the owner took as
evidence that nobody uses the feature. Fixing it would preserve unused surface,
so the feature was deleted instead of repaired.


## Runtime secret injection via `/env` (2026-11)

**What changed**: Added an operator-only `/env` slash command with `set`, `get`, `list`, and
`unset`. It maintains an in-memory environment view used only when the bash tool starts a child
shell; the agent process environment is never modified. The command is dispatched outside the
agent turn, so its text and output go only to the human client and are never appended to the
conversation. Shell children receive the effective view and expand `$NAME` themselves; no custom
parsing was added to the bash tool. `/env list` reports only operator-introduced entries — set
values and `NAME=<unset>` markers — rather than the whole inherited process environment.
`SUDO_PASSWORD` can now be supplied or revoked mid-session. The design rationale is recorded in
`docs/design-env-slash-command.md`.

**Why**: Credentials such as a Jenkins password or a sudo password could previously only be
provided before the agent started, or placed in a file or prompt that the agent might read —
both routes can carry the plaintext value into model context. Keeping the value in an operator-
owned bash view, separate from the agent's own environment, narrows the scope to the shell that
actually needs it and still follows the standard "decide/do" separation: the model decides to
use `$JENKINS_PASSWORD`, deterministic code performs the expansion. The accepted residual risk is
that a compromised agent can still expand a secret into command output; for local use the
practical mitigation is a short-lived token and a narrowly scoped passwordless sudo rule, not
more agent-side machinery.


## Idle compaction ahead of prompt-cache expiry (2026-11)

**What changed**: `pkg/app` now arms a per-session timer when a turn ends
(`agent_end` → `scheduleIdleCompaction`). If no user input arrives before it
fires, `runIdleCompaction` compacts the conversation outside the agent loop via
the same detached path as `/compact` (`compactNow(trigger, auto)`, trigger
`idle`, `Auto: true`). Four guards: a hardcoded per-provider delay
`compact.IdleCompactDelay` (provider TTL − 5s: `anthropic`/`openai`/`zai` 4m55s,
`deepseek` and unknown providers disabled), a token gate
`Compactor.IdleCompactThreshold()` (the LLMDecide soft threshold, so a short
conversation is never compacted), the user's auto-compaction opt-out
(`autoCompactionEnabled`, so `/set auto_compaction false` also stops the idle
trigger), and an epoch counter that any user input bumps so a stale timer can
never fire. `handlePrompt` cancels the pending timer and
then blocks on `idleCompactMu` until an in-flight idle compaction finishes, so a
prompt queues behind it instead of racing on `AgentContext` — the wait is
synchronous in the ACP read loop, exactly like `/compact`, so a request arriving
mid-compaction (including `session/cancel`) is handled once it finishes. Failures are
reported through the existing `compaction_end` event (`CompactionInfo.Error`)
and a `compaction` trace span with `source=idle`; nothing is retried.

**Why**: Provider prefix caches expire after a few idle minutes, so the first
turn back re-reads the entire conversation at full price — on a long session
that is the single most expensive request of the day. Compacting *after* the
expiry looks like the fix but is a net loss: the compaction call itself is then a
full-price miss on the old context, and it only pays off after many later turns.
Compacting just *before* expiry makes the compaction a cache read (≈0.1×) and
shrinks the miss the next turn pays. That timing is why the feature keys off the
provider TTL rather than a fixed idle duration, and why providers with
long-lived caches are excluded instead of being compacted needlessly. The token
gate exists because the same eviction happens on conversations too small to
matter; the epoch/queueing exists because a background compaction mutating
`AgentContext` under a live turn would corrupt the next request.



## Assistant messages carry `reasoning_content` for models that require it (2026-10)

**What changed**: Requests now include `"reasoning_content"` on *every* assistant
message for models flagged `RequireReasoning` — an empty string when the turn
produced no thinking. New per-model `llm.Model.RequireReasoning`, resolved in
`models.json` by a new `"requireReasoning"` key and defaulted to true by
`config.requireReasoningFor` for DeepSeek-family model ids (id contains
`deepseek`) — via `config.requireReasoningDefault`, which also covers the
config.json-only fallback spec (`ModelSpecFromConfig`), where no per-model
setting exists. `config.ApplyModelLimitsFromSpec` propagates the flag, and the
`model.set` path applies it alongside the other spec fields.
`LLMMessage.MarshalJSON` serializes `reasoning_content` through a `*string` so an
explicitly empty value survives `omitempty`, gated by the new
`LLMMessage.ForceReasoningContent`; `StreamLLM` sets that flag on assistant
messages for `RequireReasoning` models, on a copy so the caller's message slice
is never mutated.

**Why**: The client omitted `reasoning_content` whenever a round produced no
thinking, so a conversation reached the upstream with the field present on
thinking rounds and absent on tool-call rounds. Our original failure was a
`400 ... [invalid_request_error] The reasoning_content in the thinking mode must
be passed back to the API.` on `opencode/deepseek-v4.1-flash`; the upstream
enforces this intermittently (we could not reproduce the 400 on demand, including
with the mixed shape), but the omission is the one thing our requests did
differently from opencode, which never omits the field. opencode models this as
the same compatibility flag — `requireReasoning`, defaulted true for ids
containing `deepseek`, asserted in its tests as `reasoning_content: ""` on an
empty-reasoning assistant message. Keeping the default to the model id rather
than the provider name is deliberate: it mirrors the existing
`ReasoningContext` capability, and renaming a provider must not change behavior.
The flag is gated on `Model.RequireReasoning` rather than the broader
`Model.Reasoning`, since only the DeepSeek family is known to require the field.

## Steering keeps the aborted turn's partial thinking (2026-10)

**What changed**: `processPrompt` no longer abandons the event queue when the
run's context is canceled. After `stream.Iterator(ctx)` returns it waits up to
`eventDrainTimeout` (500ms) for the loop to finish, then processes
`stream.DrainQueued()` through `handleEvent` (context writeback *and*
subscriber emission), skipping drained `agent_end`. Backed by two new
`EventStream` methods: `WaitDone(timeout)` and `DrainQueued()`. The `Iterator`
now also keeps the queue lossless across cancellation: exiting via
`ctx.Done()` deregisters its waiter and rescues an already-delivered event
back into the queue (`abandonWaiter`), and an event received after
cancellation is parked for the drain instead of delivered (`parkResult`).
Without those, the first push after cancel vanished into the orphaned waiter
and was invisible to `DrainQueued` (3/3 reviewer reproductions).

**Why**: Steering (issuing a new prompt mid-run) cancels the old run's
context. The loop salvages the partial thinking into an `aborted` assistant
message and pushes `message_end`/`turn_end`/`agent_end`, but the consumer
exited on `ctx.Done()` without draining the queue — so the writeback to
`AgentContext` never happened and session persistence never saw the events.
The steering request went out with no assistant round and no
`reasoning_content`, deterministically losing the aborted turn's thinking
(10/10 reproductions). A favorable-timing race could already deliver these
events when the consumer happened to be mid-receive at cancellation; the
drain makes that the guaranteed path instead of a coin flip. The drained
`agent_end` is skipped on purpose: `abortCurrentStream` already emits its
synthetic copy directly for subscribers (re-emitting would duplicate the ACP
`_turn_end`), and its snapshot may predate the same-drain salvage —
reprocessing the overwrite would wipe the just-written-back aborted message.
Steer's old run therefore keeps baseline parity (no `agent_end` for the
aborted run); loop-side compaction still syncs via `EventCompactionEnd`. The
500ms bound keeps `Steer` responsive when a producer is wedged in a
ctx-unaware tool — `Steer` blocks on `a.mu` until the old `processPrompt`
returns. Known limitation: `Abort()` still replaces the context with a
pre-salvage snapshot (`abortCurrentStream`), so `/abort` does not gain this
writeback.

**Also**: `RunLoop` builds `currentCtx.RecentMessages` on a fresh backing
array instead of appending in place onto the shared history array.
`processPrompt`'s event writebacks append to that array from another
goroutine, so the in-place append raced (caught by `-race` in
`TestSteerMidThinking_NextRequestCarriesPartialThinking`; CI runs
`make test` with `-race`).

## `ai history` output names its own columns and points at the next command (2026-09)

**What changed**: Three output-level changes to the `ai history` CLI, all
driven by a review of real agent sessions (478 session files, 110 `ai history`
invocations, of which 11 sessions loaded the skill and 9 actually used it).


- Text mode for `windows` / `list` / `search` now begins with a column legend
  (`WINDOW_ID` / `ENTRY_ID`, timestamps marked `(UTC)`). `--json` is unchanged.
- Reading a window id as an entry (`read --entry` / `list --entry`) reports
  that it is a window id and prints the `list --window <id> --oldest-first`
  command to expand it, instead of a bare `not found`.
- An undefined flag reports the flags that action actually accepts, plus a
  pointer to `ai history help`, instead of dumping the whole 30-line usage.

**Why**: `windows` reports the session header id for the first window and a
compaction entry id for each generation after it, and neither a header nor a
compaction entry is a message — compaction entries only contribute their
snapshot's messages. So addressing any window id as a message entry can never
succeed. Agents did not know that and burned ~6 tool calls per occurrence: two
not-found retries, a guess at a full-UUID entry shape, then a `--help` probe. A
window id and an entry id sat in the same column in the same bare form, so
nothing in the output said which was which. Timestamps had the same problem in
a milder form: the UTC warning lived in a later section of SKILL.md, so it was
invisible at the point of use and an 8-hour offset got read as missing records —
the legend marks the zone where the timestamps are actually printed.

The flag-error change follows the same logic. The CLI's reader is a model
(design D1: the skill is a trigger, the CLI is the stable surface), and
`flag provided but not defined: -max-chars` reads like a typo rather than
"this action does not accept it" — while dumping the full usage makes the
caller diff the rejected name against four action sections to conclude the
same. The valid list is read back off the `FlagSet`, so it cannot drift from
what is registered. `ai history help` still carries the full reference.

Deliberately not changed: `search` stays a literal substring match (design D4,
aligned with Codex), and a zero-match search still exits 0 — it is a normal
result in the `search --json | jq` pipelines the skill recommends, and making
it an error would break them. The literal-match trap is addressed in SKILL.md
instead, including the case where metacharacters are the intended query.


## Skill score decay is measured in agent sessions, not wall-clock (2026-09)

**What changed**: `SkillStatsFile` no longer computes
`Score = Count * 0.5^(hours_since_last_use / 168)` at ranking time. Instead,
`DecayForNewSession()` multiplies every entry's stored score by `0.5^(1/4)`
(half-life = 4 agent sessions), and `RecordUsage` adds +1 on top of the
decayed score. `pkg/app` calls the decay step exactly once per session start
(right after `LoadStats`), and `TopSkills`/`SortByScore` rank by the stored
score directly.

The top-N prompt selection now also reserves 2 exploration slots: the
exploitation slots take the highest decayed scores, and the remaining slots
are filled by the least recently *shown* skills (`LastShown`, recorded via
`RecordShown` on every prompt build). Pinned skills and project-local skills
(`.agents/skills/` source `project`, explicit `path`) are always listed and
no longer compete in the ranking.

**Why**: The wall-clock formula only decayed against `LastUsed` on a
cumulative `Count`, so a single 50-use burst dominated the top-N for months,
and long idle gaps made every previously used skill decay to ~0 — while the
agent sat unused, the ranking kept drifting away from reality. Decay that only
counts agent sessions matches how the ranking is actually consumed: the
top-N prompt injection happens per session, so one decay step per session
start is the natural clock. Idle time is now a no-op, and burst usage fades in
a bounded number of sessions.

Pure exploitation also starved long-tail skills: a skill that lost the
top-N once would never re-enter the prompt (no exposure → no usage → no
score). The exploration slots rotate the least recently shown skills through,
so every skill keeps a chance to be picked up again. And project skills were
explicitly placed for this project (or passed via an explicit path), so
hiding them behind a global usage ranking contradicted their intent — they
are now always visible.

Because `Save` now runs on every prompt build (to persist `LastShown`) and
the stats file is shared by all agent processes, concurrent saves no longer
overwrite each other: `Save` first merges the on-disk copy monotonically —
effective scores compared at the larger of the two files' decay steps,
per-entry max of Count/LastUsed/LastShown, union of entries — before the
atomic temp+rename write. An entry's effective value therefore never
decreases across saves, and the merge stays correct even when the two sides
are at different decay steps. This also fixes a subtle bug in the original
implementation, where the in-place decay mutated stored scores and the
per-entry max merge then restored the pre-decay value from disk on every
save, nullifying decay entirely.
## Truncated tool output is offloaded to a file (2026-09)

**What changed**: When a tool's text output exceeds the 10,000-char truncation
limit, the full original output is now written to
`<session-dir>/toolout/<tool-call-id>.txt` (content-hash name when no tool
call id is available, `-N` suffix for additional truncated text blocks in the
same result; `/tmp/ai-toolout-<runid>-<name>.txt` when the session
dir is unreachable; skipped entirely above a hardcoded 16MB cap). The
truncation marker now embeds the absolute path —
`…N tokens truncated, full output: /abs/path…` — implemented via
`truncate.TruncateWithMarkerSuffix`, which keeps the existing ≤ maxChars size
guarantee. The `tool_output_truncated` trace event gained an `offload_path`
field (or an `offload_skipped` reason).

**Why**: Previously the truncated middle was permanently lost; the only
recovery was re-running the command, which can be expensive or non-deterministic.
The existing mitigation was a prompt-level rule telling the model to redirect
long output to a temp file itself — self-discipline, not infrastructure.
Offloading makes recovery a guarantee: the model can page through the full
output with the `read` tool (offset/limit). Files are named by tool call id so
re-truncating the same result doesn't rewrite identical content, and the
prompt rule stays in place as the cheaper first line of defense.

## Compaction snapshots are named by entry id (2026-09)

**What changed**: Snapshot files are now `compactions/compaction_<entry-id>.jsonl`
(named after the compaction entry's id) instead of sequential
`compaction_%05d.jsonl` numbering.

**Why**: The sequence number was derived from the in-memory compaction entry
count. A lazy-load resume keeps only the *last* compaction entry in memory, so
after a restart the count is lower than the number of snapshot files on disk —
the next compaction reused an earlier file name and silently replaced its
snapshot. In the wild this made `ai history` report a stale window's content
for the older compaction and would load the wrong context for a rewind to that
point. Entry ids are unique, so the file name is stable across resumes. Old
sessions keep working: readers follow the `snapshotRef` stored in each entry,
never the file name.

## Compacted history is steered to `ai history`; skills can pin themselves (2026-09)

**What changed**: After a compaction, the `<critical>` note appended to the
summary no longer tells the agent to `read`/`grep` the raw
`compactions/archived_*.jsonl` files. It now inlines copy-paste-ready
`ai history windows/search/read --id <run-id>` commands (run id wired into
the compactor via `SetRunID` at setup, falling back to `--session <dir>` when
unknown) and explicitly forbids direct raw-file access. The
`compact_hint.md` system-prompt item 3 was rewritten to match, so the note
and the standing hint no longer contradict each other.

The skill system gained two visibility mechanisms: (1) a `pinned: true`
frontmatter flag that always lists a skill in the `<agent:skills>` injection
regardless of usage ranking or the topN cutoff (`session-history` is pinned),
and (2) the omitted-skills footer now names up to 10 actually-omitted skills
(ranked by decayed usage via new `SortByScore`) instead of a static keyword
list. `ai history` CLI help was expanded to describe each action's role in
the recover-lost-context workflow, and top-level `ai` usage now lists
`history` as a subcommand with a `--id` description matching the subcommand's
actual no-cwd-autoselect behavior.

**Why**: Session analysis of a long-running agent showed the post-compaction
note directing the model to raw JSONL files (single lines up to 3.5 MB)
while the `ai history` CLI — which bounds output to 40 KB and offers
pagination/search — was used zero times; the `session-history` skill that
documents the CLI ranked below the topN cutoff (10 uses) and was therefore
never shown, and hand-editing `skill-stats.json` to boost it was silently
overwritten on the next `Save()`. Pinning is the durable fix for
"this skill must always be discoverable"; the derived footer names replace
guessable keywords with real skill names even in the cold-start case.


## Slash-command failures are visible to clients (2026-09)

**What changed**: A slash command that fails now emits its reason as an
`agent_message_chunk` session update (rendered as text), in addition to the
JSON-RPC error response it already returned. `/fork` and `/rewind` also
produce rendered confirmations instead of raw JSON: `/fork` reports the
session it switched to (`sessionName` / `sessionId` in `ForkResult` plus the
user message the new branch starts from), and `/rewind` names its target.
Rejections identify the target that failed (index, resolved entry id, role)
instead of the generic `invalid entryId`, and index targets distinguish
"out of range" from "in range but not backed by a session entry"
(pre-compaction summary).

**Why**: Only JSON-RPC errors carried the failure, and interactive clients
(the `ai run` TUI, AionUi) render `agent_message_chunk` updates but drop
request errors. A failed `/fork 115` therefore produced no output at all and
no visible session change, which read as the command being ignored. The
`/fork` result also had no field naming the new session, so even a successful
fork was indistinguishable from a no-op in those clients.

**Follow-up hardening**: entry ids are 8 hex characters, so roughly 2% of them
are decimal digits only, and `/fork`/`/rewind` read a numeric target as an
index first. A target that exactly matches a session entry id now wins over
the index reading (and a numeric id no longer fails with "index out of
range"). Telling `/fork` from `/new` in the renderers now keys on the
`sessionName` that `/fork` always sets, not on the optional `text` field,
which is absent when the fork point is a message without text blocks. A
session without a compaction entry is read in full by the lazy loader, so
`EnsureFullyLoaded` no longer re-reads such files.


## Project skills move from `.ai/skills/` to `.agents/skills/` (2026-09)

**What changed**: The project-local skill directory is now `.agents/skills/`
under the working directory; `.ai/skills/` is no longer loaded. If a legacy
`.ai/skills/` exists, the loader emits a warning diagnostic pointing to the
new location; the warning is also surfaced in the per-turn
`<agent:skills>` injection so the agent sees it and can prompt the user to
migrate (not just the server log). `find_skill`
discovery needed no changes — it searches the loader's loaded skills, and
loaded skills feed both the `<agent:skills>` prompt injection and
`find_skill` search/load.

**Why**: `.agents/` is the cross-tool convention for repo-local agent
configuration (used by the Claude Code ecosystem and other agent harnesses),
so repo-specific skills placed there are visible to other tools without a
per-tool path. Keeping a private `.ai/skills/` convention meant
repo-scoped skills were invisible everywhere else and duplicated a directory
that only the `~/.ai/` home layout needed. The skill system also gained a
repo-scoped workflow: the `reclaim-entropy` skill (in
`.agents/skills/`) plus an append-only `docs/simplification-notes.md` log for
rejected/deferred simplification candidates.

## Frozen runtime_state snapshots: append-only requests for prefix caching (2026-09)

**What changed**: `runtime_state` is no longer re-injected as an ephemeral
message before the last user message on every LLM call
(`streamAssistantResponse`). Instead, `RunLoop` freezes the snapshot at the
turn boundary as a persisted user-role message (`Metadata.Kind =
"runtimeState"`, via `runtimeStateTurnMessage`). A new snapshot message is
appended only when the snapshot content actually changes (workdir /
startup path / role / run id moved); unchanged snapshots produce no new
history entry. `updateRuntimeMetaSnapshot` now refreshes immediately on
identity change instead of waiting for the band/heartbeat cycle (the snapshot
content is identity-only, so heartbeats regenerate byte-identical payloads
and no longer cause new messages). Display layers skip the internal message:
`pkg/protocol` replay omits it from session re-injection and the TUI event
parser does not render it.

**Why**: The provider implicit prompt cache (GLM/DeepSeek-style) matches
strict prefix chains, not longest-common-prefix blocks. The ephemeral
re-injection occupied a slot before the last user message; on the next turn
that slot was replaced by real history, so every new user prompt's first
request diverged mid-history (`messages_diverged` at the runtime_state slot,
`cache_read: 0`) and also polluted the provider's chain for subsequent
appended calls. Codex-style freeze-at-turn-boundary + delta-append keeps
every request a pure tail append of the previous one, restoring near-full
cache hits on the first LLM call of each turn (verified in traces: appended
calls hit ~21.6k/24.1k tokens, diverged ones hit 0).

## `ai acp` registers as a first-class run (2026-08)

**What changed**: `ai acp` (the stdio ACP agent used by Zed / agent-shell) now
goes through the same serve infrastructure as `ai serve`: it creates a run
(`~/.ai/runs/<id>/run.json`), mirrors turn ends into `events.jsonl`, records
the active session via the run→session link, and listens on a control socket
in addition to stdio. Concretely, `subcommand/run` exports `ServeConfig` and a
new `StdioServe` entry point that attaches the stdio peer to the transport
`Hub` alongside the unix-socket peers; the process shuts down (status `done`)
when the stdio client disconnects.

**Why**: Every external tool (`ai ls`, `ai send`, `ai watch`, `ai history`)
addresses agents by run id, but `ai acp` runs were invisible — an agent driven
from an editor could not be inspected, followed, or continued from the CLI.
Reusing the hub also means multiple UIs can now attach to the same acp-hosted
agent: the editor drives it over stdio while `ai watch` observes and `ai send`
injects follow-up prompts over the socket.

## Read-Only Session History CLI: `ai history` (2026-08)

**What changed**: Added a read-only query layer over persisted sessions and a
new `ai history` subcommand (`windows` / `list` / `read` / `search`) for
inspecting history across compaction boundaries. `pkg/session` gained bounded
history queries (`ListWindows`, `ListItems`, `ReadItem`, `Search`) with hard
output caps, and runs are now linked to their session via `RunMeta.Session` +
`ResolveRunIDForHistory`, so `--id <run>` (or a unique prefix) addresses the
session a run produced. Text output follows a navigation protocol (paging +
totals + explicit truncation markers) and `--json` emits clean JSONL for
piping. A session-history skill teaches the model to use the same commands for
recovery ("what did we say before the compaction?") without a live window.

**Why**: After compaction, earlier conversation content is invisible to both
the user and the model, and there was no way to audit what an agent actually
did in a past run. Exposing history as a separate read-only CLI keeps the
write path untouched (compaction semantics unchanged) while giving humans and
the model a budgeted, pipe-friendly window into prior generations. Run→session
linking removes the need to know internal session directory paths.

Hardening pass: addressing is run-id only — `--id` (or `--session`) is
required and cwd-based auto-select was removed, because an agent's working
directory can change mid-run and no longer identifies the run. `findByFilter`
skips run dirs whose `run.json` ID mismatches the directory name (corrupt
data instead of duplicate candidates), ambiguity errors are bounded (candidate
lists capped at 10; cwd conflicts report count + most recent instead of
dumping every ID), and `search --no-tool` suppresses self-matches from the
agent's own earlier search output. Truncation is uniformly `--max-chars`.

## `config.json` Model Section Is a Reference into `models.json` (2026-09)

**What changed**: At startup the model is now resolved via `config.ResolveModel`:
when `config.json`'s `model.provider` + `model.id` match an entry in
`models.json`, the spec is authoritative and the config's own `baseUrl`, `api`,
`proxy`, and `maxTokens` are ignored (a warning is logged). Only models absent
from `models.json` keep using their config-declared endpoint fields (custom
endpoints). Previously `ApplyModelLimitsFromSpec` only filled zero-valued
fields, so a stale `baseUrl`/`api` in `config.json` silently overrode the
matching `models.json` entry.

**Why**: The same model had two sources of truth with the non-obvious one
(config.json) winning. This caused a real outage: a hand-edited `config.json`
left `glm-5.3-flash` (provider `zai`) pointing at the ChatGPT codex backend
with `api: openai-codex-responses`, and the Z.AI API key was sent as a Bearer
token to a server that could not parse it — every request failed with
`401: Could not parse your authentication token`, classified as non-retryable.
With reference semantics the mixed state is structurally impossible: a
reference adopts the full definition, or an unmatched model declares its own
complete one. This also aligns the startup path with the runtime model-switch
handler and `--model` override, which already copied the full spec.

## ACP-Only Public Control Surface (2026-08)

**What changed**: Retired the public `ai rpc` command and its flat command/event
protocol. `ai acp` is now the only public protocol entry point. Application
lifecycle and runtime capabilities live in `pkg/app`; ACP request handling and
client/server code live in `pkg/protocol`; and `pkg/transport` owns stdio and
Unix-socket framing and connections. The planner and test helpers now use ACP,
including explicit `--agent-config` support for the planner's existing tool,
middleware, and model configuration semantics.

**Why**: A single public protocol avoids maintaining parallel request and event
models. Separating ACP handling from transport lets local TUI, daemon clients,
and external ACP hosts share the same agent lifecycle and persistence behavior.






## Model-Declared `reasoningContext` Capability (2026-08)

**What changed**: Gateways that wrap requests in Codex Responses Lite (e.g. the
`crs` provider) reject requests whose `reasoning.context` is not `all_turns`.
This is now a per-model capability in `models.json`
(`"reasoningContext": "all_turns"`) honored on both the Chat Completions and
OpenAI Responses request paths. An earlier fix hard-coded it to the provider
name (`Provider == "work"`), which broke the moment the provider was renamed in
`models.json`.

**Why**: The provider key is a user-defined routing label; protocol and
capability requirements belong to the model entry, not to specific provider
names. Declaring the requirement in the model config keeps behavior stable
across renames and lets other gateways opt in without code changes.

## Role-Bound Subagent Skills (2026-08)

**What changed**: The `review` and `explore` skills now distinguish between a
parent agent that delegates work and the corresponding `reviewer` or
`explorer` subagent that performs the work. Those subagent prompts explicitly
prohibit invoking the same skill or creating another subagent.

**Why**: Prevent recursive delegation at the prompt boundary for the two
skills that create subagents, without relying on a shell environment marker
that can be unset or rewritten.

## Model-Scoped Proxy Routing (2026-08)

**What changed**: Added an optional provider-level `proxy` setting in
`models.json`. Model API requests use that configured proxy. The existing OpenAI
Responses path retains its environment-based proxy fallback when no model
proxy is configured; other model paths otherwise make direct connections. The
standalone `ai login-codex` OAuth flow continues to use standard proxy
environment variables so authentication can be bootstrapped independently.

**Why**: A global proxy environment affects tool subprocesses and unrelated
network operations. Keeping proxy selection in the model provider config makes
runtime routing explicit while preserving a convenient proxy mechanism for the
interactive login flow.

## Edit Tool: Progressive Matching + Structural Sentinel (2026-08)

**Problem**: Session analysis of a real weak-model run (tinyactor, 10 edits all "successful", 7 whole-file `write` rewrites) showed the failure chain that destroys codebases: a weak model writes an imprecise `oldText` (indentation drift in Python/YAML, dropped paren in Lisp) → the old Levenshtein-window matcher silently accepts it or picks the wrong near-duplicate window → the edit lands in the wrong place or produces broken structure → the model sees a confusing distant error (or none), gives up on editing, and falls back to rewriting the whole file — which re-rolls the dice on every previously fixed region. The rewrites, not the failed edits, were the actual disaster.

**What changed** (`pkg/tools/edit.go`, new `pkg/tools/structcheck.go`):

1. **Matching layer** — Levenshtein best-window fuzzy matching removed. Replaced by progressive strictness: exact match → normalized match (trailing whitespace + Unicode variants like smart quotes/NBSP). Leading whitespace is never normalized: indentation is semantics in Python/YAML/Lisp. A drifted `oldText` is now rejected with a clear error instead of silently matching the wrong sibling function.
2. **Structural sentinel** — after computing the edited content (edit) or before overwriting an existing file (write), `structCheck` rejects changes that break language structure: Lisp-family paren balance (`scm/ss/lisp/el/cl/rkt/sld`, aware of char literals like `#\(` and block comments) parsed in-process; Python/YAML via external interpreter when available (silent skip if absent). Errors report the approximate offending line so the model can fix its `newText` locally instead of escalating to a rewrite.
3. **No-op guard**: `oldText == newText` is rejected up front.
4. **Goose-style error reporting**: ambiguous `oldText` no longer fails with a bare error — every match location is listed with line numbers so the model can add context; not-found errors surface nearby lines resembling the requested text as suggestions.

A companion `multi_edit` tool applies several replacements to one file atomically. All ranges are resolved against the ORIGINAL content (codex-style), so earlier edits can never shift or invalidate later matches — the classic sequential-apply hazard. Overlapping spans are rejected, structural validation runs on the combined result, and nothing is written unless every edit resolves.

**Why not stricter rejection of fuzzy matches only?** Rejecting imprecise matches without addressing broken-but-well-matched replacements leaves half the failure chain open: syntax-breaking `newText` still lands silently and surfaces as a distant runtime error later. The two layers together cut the chain at both entry points; the "write" gate closes the loop because whole-file rewrites of structural files now hit the same validation.

**Validation**: agent-level A/B on benchmark task `020_scm_stress` (10-edit Guile file with deliberately near-duplicate helpers, weak model `ollama/laguna`) reproduced the target behavior with the fixed binary: 7 in-run sentinel rejections with precise line numbers, followed by in-place `newText` correction and recovery via pure edits (zero rewrites) in one PASS run; zero false-positive rejections across both arms. Mechanism-level unit tests pin the behavior deltas (near-duplicate drift rejected, exact/normalized windows hit correctly, indentation drift stays rejected).

## Shared Slash-Command Result Renderers (2026-08)

**Problem**: Slash-command results were rendered twice with diverging output: the TUI shape-sniffed response payloads client-side (`subcommand/run/tui/event_renderer.go`, ~700 lines), while ACP hosts — which have no TUI renderer of their own and just display text — needed server-side formatting (PR #384 added a parallel set of per-command renderers in `acp.go`). Same commands, two code paths, inconsistent formats.

**What changed**: All result rendering now lives in `pkg/rpc/render.go` behind `FormatCommandResult(command, data)`, adopting the TUI's output formats as the single baseline (main-branch display is unchanged). ACP passes the command name (resolving ambiguous shapes like `/resume` switch-vs-list); the TUI event stream keeps shape sniffing as fallback since slash-typed prompts answer with `command: "prompt"`. The TUI dropped its private renderer copies entirely — `event_renderer.go` is now a thin mapping onto the shared renderer.

**Why**: One format decision per command, one place to change it. Client-side sniffing could not be shared downward (import cycle) so the canonical implementation moved into `pkg/rpc`, which both consumers already depend on.

## ACP Agent Mode: `ai acp` (2026-08)

**Problem**: The agent was only reachable through the proprietary `rpc` protocol, which editor integrations must implement by hand. ACP (Agent Client Protocol, agentclientprotocol.com) is an emerging open standard for editor↔agent communication — Emacs agent-shell, Zed, and JetBrains IDEs all speak it as clients. Supporting it makes `ai` a drop-in subprocess agent for any ACP client without writing a per-editor bridge.

**What changed**: Added an `ai acp` subcommand that serves the ACP surface over stdio (JSON-RPC 2.0, newline-delimited — the same framing as `rpc` mode):

- `pkg/rpc/acp.go`: `RunACP()` + `acpServer` implementing `initialize`, `session/new`, `session/prompt`, `session/cancel`, plus `session/update` notifications translated from agent events (`message_update` → `agent_message_chunk`, `tool_execution_start/end` → `tool_call`/`tool_call_update`).
- Refactored `pkg/rpc/rpc_handlers.go`: extracted `setupAgent()` + `registerAllHandlers()` from `RunRPC` so both modes share one assembly path (agent, tools, sessions, slash commands). `initEventEmitter` now takes an emit callback so ACP can translate events instead of forwarding RPC events.
- Single-session model: `session/new` returns the app session id; `session/prompt` waits for the next `agent_end` event to answer with `stopReason` (cancellable via `session/cancel` + `ag.Abort()`).

**Deliberately out of scope**: `fs/*`, `terminal/*`, `session/load`, MCP transports, and embedded resources beyond a plain-text `resource_link` hint. Capabilities are not advertised, so conforming clients treat them as unsupported. `mcpServers` in `session/new` are accepted and ignored.

**Why**: Lightweight first — the minimum ACP surface that agent-shell needs to drive the agent in a live Emacs buffer. The agent's own tools (read/write/bash/grep) already cover file and shell work, so proxy tooling via ACP would duplicate machinery without benefit.

## Queued Manual Compaction at Agent Step Boundaries (2026-08)

**Problem**: `/compact` could compact the shared agent context directly from the RPC handler while the agent loop was running, allowing concurrent mutation of `RecentMessages`.

**What changed**: Running `/compact` requests are now queued atomically on the agent and consumed by the agent loop after `turn_end`, before the next model call or `agent_end`. Manual and automatic compaction use the same loop path and emit correctly marked events; idle requests retain the synchronous path.

**Why**: Serializing context mutation at loop step boundaries prevents concurrent access while preserving the existing compaction event and session persistence flow.



## Session Resume: agent_state.json Removed, CWD via meta.json (2026-08)

**Problem**: #314 deleted the checkpoint manager — the only writer of `agent_state.json` — but kept the reader (`LoadAgentState` → `LoadResumeState`). Since then no binary writes the file, so the resume path always ran its `os.IsNotExist` branch and silently did nothing. The consequence was a regression: the workspace CWD (the only AgentState field that cannot be recomputed from messages) was no longer restored on resume. Meanwhile `AgentState` itself carried 7 fields (`ActiveToolCalls`, `LastCheckpoint`, `LastTriggerTurn`, `TurnsSinceLastTrigger`, `TotalTruncations`, `TotalCompactions`, `LastCompactTurn`) plus `SessionID`/`CreatedAt`/`UpdatedAt` with zero production readers or writers — leftovers from the checkpoint era.

**What changed**:

- Deleted `pkg/context/checkpoint_io.go` (`SaveAgentState`/`LoadAgentState`/`saveAtomic`) and `pkg/agent/resume.go` (`LoadResumeState`) with their tests.
- Slimmed `AgentState` to the fields that are live: workspace/token stats (recomputed each turn by `injectRuntimeMeta`), `ToolCallsSinceLastTrigger` (LLMDecide ask interval), and the runtime-meta snapshot cache. `NewAgentState(cwd)` dropped the dead `sessionID` parameter.
- CWD persistence moved to session `meta.json`: `SessionManager.SetSessionWorkdir` writes `SessionMeta.CurrentWorkdir` on `agent_end`; `createBaseContext` restores it before building the system prompt (which embeds the CWD).
- `ToolCallsSinceLastTrigger` now resets to 0 on resume by design — worst case it delays the next LLM-decide ask; it self-heals.

**Why**: One persistence channel per concern. Messages and session metadata live in the session directory's `messages.jsonl`/`meta.json`; `AgentState` is derived state that should be recomputed, not persisted. Keeping the dead reader around implied a fallback that no longer existed.



## Reverted: Executor-Level ToolTimeout Cap (2026-08)

**Problem**: #361 wired up the previously-dead `Concurrency.ToolTimeout` config as an executor-level hard cap (`NewToolExecutorWithTimeout`), wrapping every tool call in `context.WithTimeout(ctx, toolTimeout)`. The cap is fundamentally incompatible with tools that manage their own timeouts:

- **It overrode bash's per-call `timeout: N`.** Any user with a nonzero `toolTimeout` in config (e.g. a config file written before the default changed to 0) had every command killed at the cap, no matter what the LLM requested — `timeout: 300` was silently capped at 30s.
- **It severed session-abort propagation.** Bash listens on the parent ctx to kill its command on session abort. Once the cap's deadline fired, the wrapped ctx was permanently done, so a *later* real abort could no longer reach a command still running under bash's own longer timeout.
- **It was redundant.** Every current tool either manages its own timeout (bash: 120s default or the LLM's `timeout: N`) or is a local sub-second operation (read/grep/write/edit). No tool needed an executor-level safety net.

**What changed**:

- **Removed the executor cap entirely**: deleted `NewToolExecutorWithTimeout` and the `toolTimeout` field from `concurrentToolExecutor`; `NewToolExecutor` is the only constructor.
- **Removed the `Concurrency.ToolTimeout` config field** (default, ToLoopConfig wiring, README example). Old configs with `"toolTimeout"` load fine — the field is silently ignored by JSON unmarshalling, which also clears the hazard for stale configs.
- **Reverted #363's bash guard** (`ctx.Err() == context.Canceled` check): with no executor deadline, the parent ctx is only ever canceled on a real abort, so bash's original simple listener (`<-ctx.Done(); cancel()`) is correct again.
- **Kept #361's pipe-drain fix** (idle-grace timer) — that was the real bug fix and is unaffected.

**Why**: The cap tried to be a generic safety net but could not distinguish tools with their own timeout handling. Patching around it (making bash ignore the deadline) left the abort-propagation gap above. Removing the cap restores correct semantics: bash's `timeout` parameter is authoritative, session abort always reaches the command, and there is no dead config left to be re-activated later.

## Bash Tool Hang Fix: Idle-Grace Pipe Drain + Wired-Up ToolTimeout (2026-08)

**Problem**: The bash tool could hang indefinitely on commands that background a process. `cmd.Wait()` returns as soon as the main shell exits, but a descendant (e.g. a subshell waiting on a daemon started with `cmd &`) keeps the stdout/stderr pipe write ends open, so EOF never arrives. The tool then blocked forever on `outputWG.Wait()`, and because the timeout check runs *after* the drain, neither the 120s default nor an LLM-set `timeout` could ever fire. In production this hung a tool call for 20.6 hours. Meanwhile `Concurrency.ToolTimeout` (default 30s) was dead config: it was only logged, never enforced.

**What changed**:

- **Bash drain is now bounded by an idle-grace timer** (250ms), mirroring the pi project's `waitForChildProcess` design. After the main process exits, the drain finalizes once the pipes fall idle: every received chunk re-arms the timer, so actively-writing descendants keep the tool reading, while a quiet holder of the pipe (a daemon the user just started) releases it after the grace period. The daemon itself is left running — it is not part of the command, and we do not kill it.
- **`Concurrency.ToolTimeout` is now enforced** as an executor-level hard cap via the new `NewToolExecutorWithTimeout`. Its default changed from 30 to **0 (disabled)**: a 30s cap would break bash's 120s default and the LLM's `timeout: 300` override. 0 = tools manage their own timeouts (pi philosophy); admins can set it explicitly as a safety net.
- Closed-read errors (`os.ErrClosed`) from our own pipe teardown are no longer reported as "stream read error".

**Why**: The old code conflated "main process exited" with "pipe closed". Backgrounding is a legitimate bash pattern (`server &`), so the fix must not kill the background process — it must stop *waiting* for it. The idle-grace approach keeps full output for normal commands, bounds the wait for backgrounding commands, and leaves the timeout path reachable (the deadline check now executes because the drain can no longer block forever).


## Model Capabilities: Bitmask → Single Vision Flag (2026-08)

**Problem**: The capability system introduced for vision filtering was over-engineered for a single boolean question. It added a `Capability` bitmask (`pkg/model`), a `capabilities` field + parser in `models.json`, an `llm.Capability` re-export layer, and a two-function filter API — roughly 870 lines — to answer "does this model support images?". Worse, the value had to propagate through three construction sites (`GetLLMModel`, `ApplyModelLimitsFromSpec`, the RPC model-switch handler); one of them was missed, so `llm.Model.Capabilities` was always 0 and **every model's images were stripped**, silently breaking vision.

**What changed**: Removed the bitmask machinery and followed the pattern used by the pi project (`Model.input.includes("image")`):

- `pkg/model` package deleted (`capability.go`, `capability_test.go`, `README.md`).
- `llm.Model.Capabilities Capability` → `llm.Model.SupportsVision bool` (runtime-derived, `json:"-"`).
- `ModelSpec.Capabilities` → `ModelSpec.SupportsVision`, derived from the existing `input` field (`"image"`/`"vision"`) in `LoadModelSpecs`. The `capabilities` JSON field is removed (it was new in this PR, no compatibility burden).
- `DetectUnsupportedContent` + `FilterMessagesForCapability` merged into one function `FilterUnsupportedContent(messages, supportsVision) ([]LLMMessage, int)`.
- Fixed the propagation bug: `ApplyModelLimitsFromSpec` and the RPC model-switch handler now copy `SupportsVision` from the spec.
- Applied the filter to the compactor's LLM calls (`buildCacheFriendlyLLMContext`, used by `askLLM` and `GenerateSummary`) as well — the agent loop's filtering is local-only, so compaction would otherwise send the same `image_url` parts to a text-only model.

**Why**: A boolean capability needs boolean plumbing. Keeping the value on `ModelSpec` (single derivation point) and copying it at the two construction sites that have a spec eliminates the "forgot to propagate" failure class. Unknown models default to text-only (matching pi's custom-model default), which keeps the resume-with-text-model scenario safe.

## Removed Compaction Ack Requirement (2026-07)

**Problem**: The `<agent:hint>` injected after compaction required the LLM to acknowledge with a `<compaction_ack>` tag before making tool calls. Analysis of real sessions showed this was ineffective — the LLM acknowledged in text while simultaneously calling tools, never actually pausing to reload skills or re-read docs.

**What changed**: Removed the ack enforcement code while keeping the `<agent:hint>` message itself (the 3 behavioral requirements: reload skills, follow constraints, re-read docs). The hint is still present in RecentMessages but no longer requires acknowledgment.

**Removed**: `maxCompactionAckReminders` constant, `compactionAckReminders` field, `checkCompactionHintAcknowledged()`, `newCompactionHintReminder()`, checkpoint check block in `loop.go`, `CompactionAckTag` from `compaction_hint.go` (file deleted, function moved back to `loop_state.go`).

**Why**: The ack pattern asks the LLM to self-enforce a behavioral constraint with no execution-layer verification. The canary mechanism already verifies context retention; forcing ack at the loop level adds complexity for no measurable benefit.

## Canary Context Retention Check for LLMDecide (2026-07)

**Problem**: LLMDecide compaction mode relied solely on token count heuristics to decide when to compact. Token count is an indirect measure — models can suffer "lost in the middle" degradation well before hitting context limits, or function perfectly even near limits depending on content distribution.

**Solution**: Added a canary-based context retention check to the LLMDecide `askLLM` flow:

1. After each successful compaction, an agent-visible `<agent:canary value="..."/>` message is planted once in `RecentMessages`. The expected value is stored in `Compactor.canaryValue`.
2. On each subsequent `askLLM` call, the LLM is asked to report the canary value from the conversation.
3. A correct answer → proceed with normal confirm/reject logic. An incorrect answer → context degraded → **force compaction** (overrides LLM decision).
4. The canary stays in `RecentMessages` until the next compaction, which removes it and resets `canaryValue`, starting a fresh cycle.

The canary is appended (never inserted mid-list), so the provider prefix-cache for earlier messages is unaffected. The canary naturally sinks to the "lost in the middle" zone as tool call/result messages accumulate.

On compaction (`Compact`), all canary messages are removed and `canaryValue` is reset, starting a fresh retention cycle.

**Files**: New `pkg/compact/canary.go` + `canary_test.go`, modified `compact.go` (Compactor struct, Compact, askLLM).

**Design doc**: Updated `docs/context-management.md` and `pkg/compact/README.md`.

## Protocol Simplification: Removed steer/follow_up/abort RPC Commands (2026-07)

**Problem**: Four protocol-level command types (`prompt`, `steer`, `follow_up`, `abort`) were registered in the RPC server, but only `prompt` was ever sent to the subprocess stdin. The other three were dead code:

- `ai send --id` always sent `"prompt"` type to the Unix socket
- The socket handler (`runSocketHandler`) forwarded both `"steer"` and `"prompt"` as `"prompt"` to RPC stdin — the distinction was discarded before reaching the handler
- `"abort"` was handled at the socket layer (SIGTERM), not via RPC protocol
- Nobody sent `"follow_up"` at the protocol level at all

**Changes**:

1. **Removed protocol constants**: `CommandSteer`, `CommandFollowUp`, `CommandAbort` from `pkg/rpc/rpc_types.go`
2. **Removed protocol handlers**: `handleSteer()`, `handleFollowUp()`, `handleAbort()` from `pkg/rpc/rpc_app.go`
3. **Removed dead registration**: Three `app.server.Register(...)` calls in `registerHandlers()`
4. **Simplified socket handler**: Merged `case "steer", "prompt"` → `case "prompt"` in `runSocketHandler()`
5. **Cleaned up tests**: Deleted `handler_steer_followup_test.go`, removed `TestRPCAppAbort`
6. **Updated docs**: `docs/rpc-protocol.md` table, `docs/ai-agent-control.md` references

**Result**: Only `prompt` and `ping` remain as protocol-level commands. `/steer`, `/follow-up`, `/abort` still work as slash commands through the prompt channel — no user-facing functionality was removed.

## Further Simplification: Removed ping, Eliminated Handler Dispatch Map (2026-07)

**Problem**: After removing steer/follow_up/abort, `ping` was the only remaining protocol command besides `prompt`, but nothing in production code ever sent a `ping` command. The `handlers map[string]Handler` dispatch was over-engineered for a single command.

**Changes**:

1. **Removed `CommandPing`** — constant and registration deleted
2. **Removed `handlers` map + `Register()` + `HasHandler()`** from `Server` struct
3. **Added `promptHandler Handler` field + `SetPromptHandler()`** — direct reference instead of map lookup
4. **Simplified `handleCommand()`** — uses `if cmd.Type == "prompt"` directly instead of map dispatch; non-prompt commands fall through to slash command dispatch
5. **Simplified `NewServer()`** — no more ping pre-registration; empty initialization
6. **Removed `TestRPCAppPing`** smoke test
7. **Updated docs**: protocol table and CHANGELOG

**Result**: The entire RPC command dispatch is now a simple if-else ladder, eliminating 30+ lines of infrastructure code for a single protocol command type.

## Architecture: Package Structure Reorganization (2026-06)

**Problem**: Package structure didn't reflect the actual separation of concerns:
- `pkg/app` contained RPC application logic but the name was ambiguous
- `pkg/run` contained TUI-related code but was placed in `pkg/` (should be in `subcommand/`)
- `pkg/agent` contained 368 lines of untested metrics code

**Design principle**: `pkg/` should only contain RPC core logic; TUI and CLI implementations should be in `subcommand/`.

**Changes**:

1. **Deleted metrics (368 lines)**:
   - Removed `pkg/agent/metrics.go` and related files (`metrics_aggregate.go`, `metrics_snapshot.go`, etc.)
   - Removed metrics from `Agent`, `LoopConfig`, and `executeToolCalls`
   - Removed `TokenRateStats` type and token rate handling from RPC types
   - Metrics were untested and not integrated with core functionality

2. **Moved `pkg/app/` → `pkg/rpc/`** (23 files):
   - RPC application, handlers, types, session writer
   - Changed package name from `app` to `rpc` for clarity
   - Updated all import paths across codebase

3. **Moved `pkg/run/` → `subcommand/run/tui/`** (17 files):
   - TUI shared code (event renderer, socket server, metadata)
   - Created `subcommand/helpers/` for shared CLI utilities
   - Updated all import paths from `pkg/run` to `subcommand/run/tui`

**New structure**:
```
pkg/                    - RPC core logic only
  ├── rpc/             - RPC server, handlers, types (from pkg/app)
  ├── agent/           - Agent core logic
  ├── cli/             - CLI subcommand entry points (uses subcommand/run/tui)
  └── ...

subcommand/            - Subcommand implementations
  ├── helpers/         - Shared CLI utilities
  └── run/tui/         - TUI shared code (from pkg/run)
```

**Status**:
- All tests passing
- Binary compiles successfully
- `pkg/cli/` still contains subcommand entry points (uses `subcommand/run/tui`)
- Full `pkg/cli/` split to `subcommand/*` can be done as follow-up

**Benefits**:
- Clearer separation: `pkg/` is pure RPC core, `subcommand/` is CLI/TUI layer
- Better testability: RPC core can be tested independently
- Easier to understand: Package names match their responsibilities

**See also**: [docs/architecture.md](docs/architecture.md)

## Architecture: Code Organization Refactor

### cmd/ai → pkg/app + pkg/cli (2026-05)

**Problem**: All RPC handler logic lived in `package main` (cmd/ai), making it untestable.
cmd/ai had grown to 5700+ lines across 20+ files.

**Changes**:
- Moved all `rpc_*.go`, `session_writer.go`, `helpers.go` to `pkg/app/`
- Moved CLI subcommands (run/serve/ls/send/kill/watch) to `pkg/cli/`
- `cmd/ai/main.go` is now a thin 182-line entry point
- Added smoke tests that exercise the full RunRPC pipeline (coverage 6.8% → 44.5%)

### Checkpoint Manager Removal (2026-05)

**Problem**: The checkpoint system (`AgentContextCheckpointManager`) wrote `agent_state.json`
snapshots after compaction, but this added complexity with minimal benefit.

**Changes**:
- Deleted `pkg/agent/checkpoint_manager.go`
- Removed `EnableCheckpoint` from `LoopConfig`
- Removed `checkpointMgr` field from `rpcApp`, `loopState`
- Removed `updateCheckpointManager`, `saveCheckpointAfterCompaction`, `savePreCompactionCheckpoint`
- Session resume (`resume.go`) remains but is now a no-op (no snapshots written)

## Context Management: Four Generations

The compaction/context-management system went through four major rewrites, each driven by a fundamental shift in constraints.

### v0: Sliding Window + Summary (2026-02)

The original approach. Keep recent N messages, summarize the rest via LLM.
Tool outputs were progressively archived during compaction to save space.

Problem: at long sessions, the summary quality degraded and critical context was lost.

Key commits: `266fc05` optimize compact summary prompt, `b3160ec` archive tool results in compaction, `74caeca` recover from context-length errors via compaction.

### v1: LLM-Autonomous Context Management (2026-03)

**Design**: Let the agent decide its own context management. Provided three tools:
- `truncate_messages` — trim stale tool outputs
- `update_llm_context` — summarize task state into a persistent text injected into context
- `compact` — full summarization

The `llm_context` file acted as "working memory": current task, completed steps, next steps, key file changes, decisions.

**Why it failed**: Instruction compliance. Asking the model to simultaneously do its main task AND manage context split its attention badly. Reward/punishment mechanisms to force compliance made the cognitive burden worse.

Key commits: `4394172` (#1) truncate-compact hint mechanism, `c865673` rename to "LLM Context", `f2b8002` design doc.

Archived design: `docs/archive/` (context management tools no longer exist in code).

### v2: Isolated Context Management Mode (2026-04 — 2026-05)

**Design**: Completely separate normal mode from context-management mode.
Normal mode: standard system prompt, no context-management tools, no metrics injected.
When context usage exceeds threshold (e.g. 20%), switch to context-management mode with dedicated tools and prompt.

Additional improvement: tool-call pairing enforcement (`ensureToolCallPairing`) to prevent orphaned tool calls after compaction.

**Why it was replaced**: The rise of 1M context window models (DeepSeek V4, GLM 5.2). Two problems:
1. **Cache hostility**: Every context-management mode entry rebuilt the entire prefix (truncate modified old messages), destroying prefix cache. At 50x price difference (DeepSeek V4 flash), this was prohibitively expensive.
2. **Trigger thresholds wrong for 1M**: 20% of 1M = 200K tokens before triggering. By then context was already huge, making the context-management mode entry very expensive.
3. **No-op waste**: LLM could decide "do nothing" after the expensive mode switch.

Key commits: `56b26a3` rename mini compact to context management, `f0e29cd` context management document, `0ae4ce2` emit compaction_start before Compact().

Archived: `LLMContext`, `CacheMode`, `ContextManager` all removed in `b28a112` (#305).

### v3: LLMDecide + Cache-Friendly Compaction (2026-06 — current)

**Design**: Two key shifts:
1. **Cache-friendly**: Never modify historical messages. Compaction appends a summary as a new message, preserving prefix cache. The `buildCacheFriendlyLLMContext` function keeps the message stream byte-identical for cached prefixes.
2. **LLM-decides compaction**: Tiered thresholds (SoftThreshold → TierMedium → TierHigh → HardLimit) with LLM yes/no gate at interval boundaries. At hard limit, force compaction without asking.

Session persistence uses Proposal B: post-compaction messages saved to `compactions/compaction_NNNNN.jsonl` snapshot; `messages.jsonl` appends a `compaction` entry with `snapshotRef`. Append-only, never rewrites history.

Key commits: `d3c9162` (#273) cache-friendly message architecture, `017919d` (#300) reuse prefix cache in compaction, `b6545ad` (#299) unify through compactor.Compact(), `6f4623a` (#302) LLMDecideCompactor, `8b8cb75` (#304) append-only compaction, `b28a112` (#305) remove old context management system.

Design doc: `docs/archive/cache-friendly-message-architecture.md` (archived — CacheMode was removed in #305; `buildCacheFriendlyLLMContext` that remains is a simpler internal helper, not the dual-mode design).

### Checkpoint Dead Code Cleanup (2026-07)

**What**: Removed ~1000 lines of dead checkpoint reconstruction code and flattened `agent_state.json` from nested `checkpoints/checkpoint_NNNNN/` directories to the session root.

**Why**: The checkpoint system (checkpoint directories, journal, messages.jsonl duplication, `current` symlink, `checkpoint_index.json`) was a legacy from earlier context-management generations. After v3's compaction architecture, session messages live in `messages.jsonl` with compaction snapshots in `compactions/`. The checkpoint reconstruction path (journal replay) had zero production callers. The only active code was `agent_state.json` persistence (CWD, turn count, compaction counters) used by `LoadResumeState()`.

**Two-step cleanup**:
1. Removed dead reconstruction code: `journal.go`, `journal_io.go`, `reconstruction.go`, `messages.jsonl` duplication in checkpoints, `ContextSnapshot`, `Reconstruct()`, `AppendMessage()`, journal types.
2. Flattened `agent_state.json` to session root. Deleted `checkpoint.go` (checkpoint dir creation, symlink management), `checkpoint_index.go`, `snapshot.go`. `SaveAgentState` / `LoadAgentState` now read/write directly from `agent_state.json` in the session directory.

### Dead Code Cleanup (2026-07)

**What**: Removed ~380 lines of dead or no-op code across the agent, compaction, and CLI layers.

**Why**: Several metrics caches, config fields, and a legacy CLI dispatch path had no live consumers — they were written and persisted but never read to influence behavior.

**Removed**:
- `PromptMetrics` and `ContextMetrics` caches + aggregation: fed by trace events (`prompt_start/end`, `context_update_reminder`, `context_decision_reminder`) that were never emitted.
- 10 ghost trace event definitions in `traceevent/config.go`.
- `LargeContextThreshold` constant (never used).
- 4 unused Agent methods: `GetExecutor`, `AutoRetryEnabled`, `SetLLMRetryConfig`, `SetMaxTurns`.
- `ToolSummaryStrategy` config field: writable via `/set` and RPC, persisted, logged — but never read by the compactor. Removed from Config, RPC types, handler, and all call sites.
- `deprecatedModeDispatch`: legacy `--mode` flag dispatch that only forwarded to `ai rpc`.

## Multi-Agent Orchestration: From `ag` CLI to Skill-Based PGE

### ag CLI — Bridge-per-Agent (2026-04)

A standalone Go binary (`skills/ag/`) for multi-agent orchestration. Features: agent lifecycle (spawn/steer/abort/kill/status), task DAG scheduling, inter-agent channels.

Architecture: bridge-per-agent — each agent runs as a detached process with a Unix socket control plane, stream log, and event reader. No central daemon, no tmux dependency.

**Why removed**: 6k+ lines of Go to maintain. The task DAG abstraction was being replaced by PGE pattern. The core value (spawn/steer/kill) could be done directly via `ai` CLI subcommands.

Key commits: `765bb93` (#151) bridge-per-agent redesign, `c3ccb6e` (#164) observability overhaul, `84368ba` (#248) remove ag dependency from benchmark, `f67c22d` remove deprecated ag/plan/implement skills.

Archived design: `docs/archive/ai-agent-control.md`.

### PGE: Planner-Generator-Evaluator (2026-05)

**Design**: Three-agent orchestration pattern replacing rigid workflows:
- **Planner**: orchestrator, interacts with human, decomposes tasks dynamically
- **Generator**: execution layer, each task gets an independent generator agent
- **Evaluator**: clean-context agent for acceptance testing

Key advantage over workflow: dynamic task decomposition (not static DAG), strong self-healing (worst case: planner falls back to executing/verifying itself).

Inspired by the long-run harness exploration — workflow mode's fundamental dilemma: "the more rigorous the flow, the less flexible; the more flexible, the less reliable."

Key commits: `c90b146` (#242) PGE infrastructure, `6ac6352` (#245) skills for ai CLI subagent pattern, `e819b4b` (#275) slim down orchestrator prompt.

Design doc: `docs/ai-agent-control.md` (live — design still matches current implementation).

## Workflow System: Rise and Fall (2026-03 — 2026-05)

### Workflow Engine (2026-03 — 2026-04)

Code-driven state machine for feature development, bug fixes, etc. Templates for each task type. Skills called CLI scripts which updated real workflow state — a defense against models updating state via text.

**Why abandoned**: "The more rigorous the flow, the less flexible." Frameworks like GSD were too monolithic — couldn't use individual skills independently. Late-stage skills lacked isolated testing. Workflow-ctl state migrations were fragile.

Key commits: `4eb4724` (#146) decompose monolithic workflow, `773c17d` (#187) decompose into composable skills, `821bef2` remove wf skill ("the gate is useless now").

### Plan Format: YAML → Markdown (2026-05)

Migrated plan format from YAML (`tasks.yml`) to single-file Markdown after structured 3-round debate (proposer vs opposer). Key reason: LLM modification pass rate was much higher with Markdown — YAML indentation errors were too frequent.

Key commit: `3dbaf30` (#230) migrate plan format.

Archived: `docs/archive/plan-format-analysis.md`, `docs/archive/tasks.yml`.

## Skill System: Progressive Disclosure (2026-05)

**Problem**: All skills loaded into system prompt — at 20+ skills, this consumed too many tokens.

**Design**: Top-N high-frequency skills are injected into the per-turn agent context prefix; the stable system prompt remains cache-friendly. Remaining skills are discoverable via the `find_skill` tool. Usage tracking with time decay (168-hour half-life) auto-ranks skills. Cold start shows all visible skills capped at topN.

The `find_skill` tool accepts keyword search across name, description, aliases, use-when triggers, and categories.

Key commits: `66b78d4` (#212) progressive disclosure with usage stats, `454d85a` (#286) move skills to user message injection, `e9d94a7` (#287) merge skills+instructions into single prefix user message, `ff65a65` (#290) improve find_skill search.

Design doc: `docs/skill-progressive-disclosure.md` (live, still matches implementation).

## Agent Kernel/Shell Separation (2026-05)

Inspired by "Agentic Harness Engineering" (Fudan, 2025). Key finding: harness (prompt/memory/middleware) impacts performance as much as the model. Middleware value comes from structural defense (pipeline interception), not prompt persuasion.

**Implemented**: Hook system (`pkg/agent/hooks.go`) with three hook types: BeforeModelHook, AfterToolHook, AfterAgentHook. `agent.yaml` config loaded via `pkg/agentconfig/`. Middlewares registered globally in `pkg/middlewares/`.

Built-in middleware: `destructive_guard` — detects rm -rf / kill -9 / mkfs etc. in bash output.

Key commit: `8ac2f42` (#258) Agent Kernel/Shell separation.

Archived designs: `docs/archive/agent-harness-evolution.md`, `docs/archive/agent-harness-evolve-v1.md`, `docs/archive/agent-harness-evolve-step-by-step.md`, `docs/archive/evolve-directions.md`.

## Harness Auto-Evolution (2026-06)

Autonomous prompt-optimization loop. Runs benchmark tasks, analyzes failures, LLM modifies harness (system prompt, context management policy), re-runs. 4 iterations improved pass rate from 57% → 93%.

Planner pipeline with attribution and tool filtering. Agent debugger design for trace-level issue detection.

Key commits: `3ea8baa` (#279) autonomous prompt-optimization loop, `10529ea` (#278) evolve planner pipeline.

Archived designs: `docs/archive/planner-system-prompt.md`, `docs/archive/evolve-output-spec.md`, `docs/archive/agent-debugger-design.md`.

## Daemon Mode & CLI Subcommands (2026-04 — 2026-05)

Evolved from single-process RPC to multi-instance daemon architecture:
- `ai serve` — background daemon mode
- `ai ls` — list running/recent instances (idle/running status)
- `ai watch` — attach to running instance (TUI or --summary mode)
- `ai send` — send message to running instance (--wait for synchronous)
- `ai kill` — stop running instance (graceful or --force)

Subagent isolation via run ID tracking: each agent writes child IDs to `~/.ai/runs/<run_id>/subagent` file for safe cleanup.

Safety feature: block `tmux kill-server` at tool level to prevent agent self-destruction.

Key commits: `54b553f` (#170) daemon mode, `5bbf304` (#183) ai kill, `a75d013` (#276) subagent isolation, `4437d11` (#266) send --wait and /rewind.

## Role System: `--agent-config` → `--role` (2026-07)

**Problem**: `--agent-config` required manually crafting `agent.yaml` paths. There was no
discoverable way to share config across worktrees or define project roles.

**Design**: Replace `--agent-config <path>` with `--role <name>` which loads
`~/.ai/roles/<name>/agent.yaml`. Roles are symlinked from a shared worktree, making
them portable across clones. Session metadata persists the role for automatic recovery
on re-attach.

**Changes**:

1. **Role loading** (previously `--agent-config`): Unified in `newRPCApp` after session
   init, enabling resume recovery from `meta.Role`
2. **Session meta**: Added `SessionMeta.Role` + `GetMeta()` / `SetSessionRole()`
3. **Resume recovery**: Re-attaching to an existing session without `--role` restores
   the previously-used role from session metadata
4. **`--system-prompt` priority**: Now overrides role config's system prompt (was
   reversed: role config always won)
5. **Removed `prompt.TemplateForRole()`**: Orchestrator/validator templates live in
   `~/.ai/roles/` as `system_prompt.md` instead of being embedded
6. **Skill stats**: Per-role `skill-stats.json` auto-created on first use
7. **Validation**: `ai run/serve --role non-exist` exits early with an error (was:
   spawned rpc subprocess silently then TUI started)

Key commits: `c9eb5aa` (#338) --role flag, `fddee39` role validation,
`93e5bdf` auto-create skill-stats.json.

## Removed Features

| Feature | Introduced | Removed | Why |
|---------|-----------|---------|-----|
| `hashline` edit mode | `1c98230` 2026-03 | `f6dd3d5` (#294) 2026-06 | Dead code, unused |
| `win/` directory (editor integration) | `4748839` 2026-02 | `6e02661` (#194) 2026-05 | Extracted to standalone module, then abandoned |
| `ag` CLI (6k+ lines) | `765bb93` (#151) 2026-04 | `f67c22d` 2026-05 | Replaced by skill-based patterns (PGE, subagent) |
| `workflow` skills | `4eb4724` (#146) 2026-04 | `821bef2` 2026-05 | Too rigid, decomposed into composable skills |
| Context management tools (v1/v2) | `4394172` (#1) 2026-03 | `b28a112` (#305) 2026-06 | Cache-unfriendly, cognitive burden, replaced by LLMDecide |
| `PROJECT_CONTEXT` injection | — | `c6a5763` (#284) 2026-06 | Removed, not useful |
| Go MCP implementation | — | `bfcb2cf` 2026-03 | Replaced by mcporter skill |

## Remove classic-mode compaction remnants

**What changed**: Removed the unused message-count settings (`MaxMessages` and
`KeepRecent`) and the obsolete compactor-level `EstimateTokens` API. The
internal dynamic threshold helper is unexported, status/config displays only
report live token-based settings, and `LLMDecide` is no longer exposed through
user configuration. A missing internal LLMDecide config now falls back to
context-window defaults.

**Why**: Compaction decisions now exclusively use LLMDecide, and execution
uses token budgets and `AgentContext` token estimates. Keeping the former
classic-mode options visible implied behaviors that no longer existed, while
LLMDecide settings read from user config were silently overwritten at startup.
