# ACP Protocol Reference

The `ai` agent exposes the [Agent Client Protocol](https://agentclientprotocol.com/) as its only public programmatic protocol. ACP uses JSON-RPC 2.0 messages framed as newline-delimited JSON (NDJSON).

## Transports

The same ACP protocol is available over two transports:

- **stdio**: `ai acp` reads from stdin and writes to stdout. This is intended for editor and external ACP clients.
- **Unix socket**: `ai serve` listens at `~/.ai/runs/<id>/control.sock`. `ai run`, `ai watch`, and `ai send` connect to this socket as ACP clients.

A live `send` or `watch` must report an ACP connection or initialization failure, not silently switch to a different protocol. In the TinyActor client, a nonempty `acpSocket` in `run.json` selects ACP even if the session or socket file is missing. This does not affect offline `watch --since` replay.

Transport framing is one JSON-RPC message per line. ACP message handling lives
in `pkg/protocol`, application lifecycle and runtime capabilities live in
`pkg/app`, and transport implementations live in `pkg/transport`.


## Methods

The implemented ACP surface is intentionally minimal:

| Method | Direction | Description |
|---|---|---|
| `initialize` | request | Negotiate ACP protocol version and capabilities. |
| `session/new` | request | Establish the process's active session and advertise slash commands. Idempotent while a prompt is in flight (returns the current session). |
| `session/load` | request | Load a persisted session and replay its history as `session/update` notifications. |
| `session/prompt` | request | Submit a text prompt and wait for its `stopReason`. |
| `session/cancel` | notification | Cancel the active turn. |
| `session/set_config_option` | request | Switch the active model; aliases are also accepted. |
| `session/update` | notification | Server-to-client stream of session updates. |

Unsupported ACP methods, including `fs/*`, `terminal/*`, and MCP transports, return JSON-RPC method-not-found. `mcpServers` in `session/new` is accepted and ignored.

## Session prompt

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "session/prompt",
  "params": {
    "sessionId": "session-id",
    "prompt": [{"type": "text", "text": "Fix the bug in auth.go"}]
  }
}
```

The response contains a stop reason, for example:

```json
{"jsonrpc":"2.0","id":1,"result":{"stopReason":"end_turn"}}
```

The supported stop reasons are `end_turn` and `cancelled`.

## Session updates

Updates are JSON-RPC notifications with this envelope:

```json
{
  "jsonrpc": "2.0",
  "method": "session/update",
  "params": {
    "sessionId": "session-id",
    "update": {"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "Hello"}}
  }
}
```

Standard update values currently emitted include:

| `sessionUpdate` | Description |
|---|---|
| `user_message_chunk` | User prompt or replayed user message. |
| `agent_message_chunk` | Streaming assistant text. |
| `agent_thought_chunk` | Streaming assistant reasoning text. |
| `tool_call` | Tool execution started. |
| `tool_call_update` | Tool execution completed or failed. |
| `available_commands_update` | Available slash commands. |
| `config_option_update` | Updated model/configuration catalog. |
| `usage_update` | Context token usage. |

The implementation also emits `_`-prefixed extensions for diagnostics:
`_compaction`, `_error`, `_llm_retry`, `_loop_guard`, `_tool_call_recovery`,
and `_turn_end`. Extension payloads are carried in `_meta`; standard ACP
clients may ignore them.

### Custom update payloads

The five diagnostic updates carry the corresponding agent event data in
`_meta`. `_compaction` additionally includes `status` (`start` or `end`) and
`info`: a CompactionInfo-shaped JSON object (`pkg/agent/event.go:77-92`; fields
`type`/`auto`/`before`/`after`/`error`/`trigger`/`summary`/`tokens_before`/
`tokens_after`/`truncated_count`, all `omitempty`). Failure ends carry `error`;
in-loop successes carry `type`/`after`/`summary`/`tokens_*`; manual/idle
successes use the sparse `{auto?,before,after,trigger}` shape of `compactNow`
(`pkg/app/rpc_message_handlers.go:36-56,87`).
`_turn_end` carries the completed turn metadata used by local clients to know
when a live prompt has finished. Its live `_meta.reason` is `cancelled` for a cancelled turn, `error` for a failed
turn, and `end_turn` for normal completion (TinyActor extension; Go carries no
`reason`: only `success` plus `error` on failure). An individual tool error is
returned to the model and does not by itself fail a successfully completed turn;
prompt errors, failed turn messages, and cancellation retain their failure or
cancellation semantics. Replayed `_turn_end` entries use `done`/`error`. Local
`send --wait` treats `cancelled` and any `error` as non-zero exits in
TinyActor. Go instead waits for the response to its own `session/prompt`
request and exits non-zero on a request or transport error.

`ai watch --follow` reports the same distinction through its exit code: 3 when
the turn ended in `error`, 0 for a normal or cancelled turn, 2 on the
`--timeout` deadline, and 1 when the stream closed before the turn ended. A
failing `session/load` (the server rejects the replay while a prompt is in
flight) is not fatal — the client prints a warning and keeps consuming live
updates, so only the `_turn_end` reason decides the exit code.

### Turn correlation (Go and TinyActor)

Local clients opt in with `initialize.params._meta.turn_correlation: true`.
The server advertises support with `initialize.result._meta.turn_correlation`.
Live correlated `_turn_end` updates carry `_meta.turn_id` and `_meta.origin`
(`user`). Internal completions use `_task_wake_end` with origin `task_wake` and
are sent only to opted-in peers. They never settle a `session/prompt` request.
`send --wait` waits for its JSON-RPC response; `watch` observes turn updates.
Synchronous slash responses do not create a turn.

TinyActor correlates user turns on stdio and Unix sockets. Both transports
share the outer agent with legacy control. A wake uses its admitted session ID
and has no prompt response slot. On Unix, a connected peer can redirect an
active prompt by sending a new prompt in steer mode. The server requests
cancellation of the active turn, retains each request's own response slot, and
starts the replacement with a new turn ID after the active turn settles.
Follow-up waits without cancellation. `/abort` requests cancellation without
submitting a replacement. Cancellation is cooperative and cannot undo side
effects; cancelling `task_wait` does not stop its background task. ACP
`session/cancel` retains its request-owner restriction.

Go accepts `streamingBehavior` values `steer` (the default), `followUp` or
`follow_up`, and `reject`. Its waiting queue rejects requests above 64 entries
or 4 MiB of queued prompt text and request IDs. In Go, `/follow-up` is rejected
during a managed turn; use a prompt with `followUp` instead. If the Go event
consumer cannot keep up, ordinary overflow events can be dropped; terminal
`agent_end` events remain queued until delivery or shutdown.

## Session recovery

`session/load` uses the ACP session ID as the persisted session ID, restores the session, and replays its history before returning. This supports attaching to a running agent and recovering after a serve process restart without a separate attach protocol.

## Slash commands

Operational commands such as `/model`, `/compact`, `/help`, `/resume`, and `/fork` are sent as text through `session/prompt`. See `pkg/command` for the registry.

A command answers with one `agent_message_chunk` carrying its rendered result,
followed by `stopReason` `end_turn`; no agent turn runs. A command that fails
answers with a JSON-RPC error *and* an `agent_message_chunk` carrying the same
reason as text, because interactive clients render chunks but drop request
errors.

Because a command always answers with exactly one of those frames, TinyActor's
`ai send` — even without `--wait` — waits up to 2s for it when the prompt text
is a slash command, so a command failure surfaces as a non-zero exit instead of
a printed acknowledgement; plain prompt text is still fire-and-forget. Go's
`ai send` exits as soon as the frames are written, so it prints the
acknowledgement for a failed command. This is a TinyActor-only improvement
(see `6/docs/modules/10-acp.md` R10.32); the wire frames are identical.

## Error handling

Errors use standard JSON-RPC error responses. Streaming failures and diagnostics are exposed through the `_error` ACP session update.