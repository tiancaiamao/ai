# Observability loop findings (2026-12-14)

This note records what a real `ai` run looked like from the outside (trace, flamegraph, session/code)
and which conclusions were later corrected. It is an observation appendix; the fixes live in code and
tests, not here.

## Scope and tree boundary

- Go `cancel` behaviour was checked in the earlier observation round and was left untouched; this
  round makes **no Go changes** by explicit scope decision. The TA-only protocol extension below
  should not be read as a claim that Go `send --wait` has the same exit-code semantics.
- Dead ctl subscriber pruning is a **TinyActor-only** fix. Go hub was not changed.
- `watch --session` is a TA/Go interface divergence: TA exposes a flag that Go does not and TA's ACP
  watch path did not honour it. It is recorded here as a divergence, not added to Go. Shared skills and
  docs must use the common subset (`ai watch --id <id> --follow --pretty`).

## Confirmed user-visible issues

### Cancelled turn reported as success (TA, fixed)

- Observation: a turn emitted `TurnEnd(reason=cancelled)` while `ai send --wait` exited 0.
- Root cause: ACP `_turn_end` did not carry an explicit reason; TA mapped a successful `_turn_end` to
  `done` and only treated `error:` as failure.
- Fix: TA ACP protocol propagates `_turn_end._meta.reason`; CLI maps `cancelled`/`error` to exit 1.
- Evidence: `tests/vectors/acp/send-wait-cancelled.json`, `tests/acp_client_test.ta`,
  `tests/acp_test.ta`, `tests/acp_server_test.ta#run_abort_turn_end`; red and green gates recorded in
  commit `4b8ba0f` and the `/abort` follow-up. Go untouched.

### Dead ctl subscribers were never pruned (TA, fixed)

- Observation: a serve log contained 378 `WARN ctl broadcast write failed` lines with
  `failed_total=568`; stopped watchers stayed in the subscriber list.
- Root cause: `modules/ctl/server.ta#broadcast` counted `reply_line < 0` but kept the socket in the
  subscriber list.
- Fix: broadcast returns the live subscribers together with the failure count; the event loop carries
  the pruned list forward. Replay failure accounting is preserved.
- Evidence: `tests/cli_test.ta#test_delivery_failure_visible` now sends a second event after A dies and
  asserts B still receives it while failure count/WARN do not grow again. Red:
  `FAIL - cli/delivery-failure dead subscriber pruned: got false, want true`; green: `cli: PASS`
  (also 3 repeat runs). Commit `6ad984b`. Go hub untouched.

## Corrected earlier conclusions

### Flame graph capture path

An earlier note claimed:

```text
TA_PROF=1 tavm --profile=...
os.exit prevented prof_finish, so no artifact was produced
```

That path was wrong. The correct workflow with the current tinyactor is:

```bash
TA_PROF_REQ=<dir> ./tavm -q app.tabc ...
kill -USR2 <pid>   # arm
kill -USR2 <pid>   # dump
```

No `--profile` flag and no exit-time flush dependency. Toy programs and real ai6 serve both produced
`prof-1.{json,folded}`.

### Flame graph artifact and hotspots

- SVG: `/tmp/ai6-flame/attachdir/ai6-serve-flame.svg`
- Folded data: `/tmp/ai6-flame/attachdir/prof-1.folded`; JSON: `/tmp/ai6-flame/attachdir/prof-1.json`
- Source: real ai6 serve child process `a1797253932051-84757-1`
- Total samples: `6,803,515` µs
- Hotspots: `client.sse_loop` 6,694,122 (~98%), `json.try_parse` 4,102,677, `sse.scan self`
  2,459,039, `mpc.lit self` 1,247,884, `json.skip_ws self` 1,068,365.
- Code fact: an SSE data frame is parsed at least twice (`modules/llm/sse.ta#classify` and
  `#frame_to_events`); `modules/llm/wire/sse.ta#scan` is character-wise. This is a performance
  candidate, not part of the cancelled/ctl fix.

### Trace sample was not universally clean

Own long-session trace (`vendor/tinyactor/tools/trace_decode` on `trace-*.bin`) contained 15,177
records: `B=1399 E=1394 I=12354`, 1,394 matched spans, 5 still-active B, 0 orphan E. The 5 unmatched B
were in-flight spans. Long turns included `reason=error` and `reason=cancelled`; a confirmed `write
failed` came from `modules/llm/client.ta` (LLM transport error), not ctl broadcast. `events.jsonl`
and `messages.jsonl` did not preserve the transport-specific detail; trace did. Short clean traces
must not be extrapolated to long sessions.

## Not fixed here

- LLM transport `write failed`: observed in trace, root cause identified, but outside this change.
- `watch --session`: TA-only divergence; shared docs/skills avoid the flag.
- SSE/JSON hot path: observed via flamegraph, needs separate design and validation.
