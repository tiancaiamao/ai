# Context Management Design

This document describes how the agent manages its conversation context to stay within LLM window limits while preserving task continuity.

It is implementation-aligned with the current codebase. If behavior changes, update this document in the same PR.

## 1. Architecture Overview

```
┌─────────────────────────────────────────────────────────────┐
│                        Agent Loop                            │
│  (pkg/agent/loop.go, loop_state.go)                         │
│                                                              │
│  Two in-loop compaction triggers:                            │
│                                                              │
│  ┌───────────────────┐    ┌───────────────────────────┐     │
│  │  Pre-LLM          │    │  Context-Limit Recovery    │     │
│  │  Threshold Check  │    │  (on API error)            │     │
│  │  (every turn)     │    │  (max 1 per session)       │     │
│  └────────┬──────────┘    └──────────┬────────────────┘     │
│           │                           │                       │
│           ▼                           ▼                       │
│  ┌─────────────────────────────────────────────────────────┐ │
│  │         sessionCompactor (thin wrapper)                  │ │
│  │         pkg/app/session_compactor.go                     │ │
│  │         delegates to ↓                                   │ │
│  │                                                          │ │
│  │         compact.Compactor                                │ │
│  │         pkg/compact/compact.go                           │ │
│  │                                                          │ │
│  │         • ShouldCompact: LLMDecide threshold check       │ │
│  │         • Compact: LLM summarization + tool pairing      │ │
│  └─────────────────────────────────────────────────────────┘ │
│                           │                                   │
│                           ▼                                   │
│  ┌─────────────────────────────────────────────────────────┐ │
│  │         AgentContext (in-memory state)                    │ │
│  │         pkg/context/context.go                           │ │
│  │                                                          │ │
│  │  RecentMessages: []AgentMessage                          │ │
│  │  AgentState: *AgentState (system metadata)               │ │
│  │  SystemPrompt, Tools, ...                                │ │
│  └─────────────────────────────────────────────────────────┘ │
└─────────────────────────────────────────────────────────────┘
```

The `sessionCompactor` is a thin thread-safe wrapper holding a `*compact.Compactor` reference, allowing model/session swaps without rebuilding agent config.

## 2. Compaction Decision: LLMDecide Mode

**File:** `pkg/compact/compact.go` — `shouldCompactLLMDecide()`

LLM-decides compaction uses thresholds selected automatically for the current model's context window; they are not user-configurable and are not read from `config.json`.

### Config (`LLMDecideConfig`)

```go
type LLMDecideConfig struct {
    SoftThreshold  int  // Below this: never compact
    HardLimit      int  // At or above: compact immediately (no LLM ask)
    TierMedium     int  // Token count for "medium" tier
    TierHigh       int  // Token count for "high" tier
    IntervalLow    int  // Tool calls between asks (low tier)
    IntervalMedium int  // Tool calls between asks (medium tier)
    IntervalHigh   int  // Tool calls between asks (high tier)
}
```

Thresholds are auto-configured for the selected model context window; values are not user-tunable.

### Decision Flow

```
tokens >= HardLimit?           → YES: compact immediately
tokens < SoftThreshold?         → YES: skip (not enough context pressure)
                                 NO:  enter tiered LLM-ask flow ↓

Determine tier (low/medium/high) from token count
Check interval: enough tool calls elapsed since last ask?
  NO  → skip (don't re-ask too frequently)
  YES → ask LLM: "compact now?" (askLLM)

LLM says YES → compact
LLM says NO  → skip, wait for next interval
LLM error    → compact (safe fallback)
```

### `askLLM` — Lightweight Yes/No Gate

**File:** `pkg/compact/compact.go` — `askLLM()`

The LLM ask is a cache-friendly request that mirrors a normal agent turn:

```
[system_prompt]           (cached)
[contextPrefix as user]   ← skills + AGENTS.md (cached)
[...conversation messages...] (cached)
[trailing question]       ← compaction check with its output format
```

Since all but the trailing question is a prefix of the normal conversation, provider prefix-cache hits are maximized.

#### Context Retention Check (Canary)

The `askLLM` call also runs a context retention check using a canary value:

1. **Planting**: After each successful compaction, a single agent-visible `<agent:canary value="..."/>` message is **appended** to `RecentMessages` (`PlantCanary` → `InsertCanary`). The expected value is stored in `Compactor.canaryValue`. The canary is planted once and lives until the next compaction — it is not re-planted on askLLM calls.
2. **Recall test**: On each `askLLM` call, the LLM is asked to report the canary value from the conversation. The canary message still exists in `RecentMessages`, having naturally sunk toward the middle as new tool call/result messages accumulated.
3. **Result**: With a valid canary and decision, use the confirm/reject decision. Invalid format or a missing/mismatched canary causes conservative **forced compaction**. The trace's `canary_ok` records only whether the first line matches, independently of an invalid or missing decision; `canary_status` records the overall classification. A bare `confirm` or `reject` is a format error only when it is the sole line; a misplaced canary also yields a format error. These observations do not establish why the model responded that way or prove context degradation. The `compact_llm_decide_ask` trace records the response, canary check and diagnostic status; `compact_llm_decide_check` records the resulting reason, including `canary_forced`. A check without a planted canary does not report a canary pass.
4. **Cache impact**: The canary is appended (never inserted mid-list), so provider prefix-cache for earlier messages is unaffected.
5. **Reset**: `Compact()` calls `RemoveAllCanaries()` to clean canary messages and resets `canaryValue`, starting a fresh retention cycle after the next compaction.

### Idempotency

The LLM decision is cached per tool-call counter value (`ToolCallsSinceLastTrigger`). This makes `ShouldCompact` safe to call multiple times per turn. The cache is cleared after a successful `Compact()`.

## 3. Compaction Execution

**File:** `pkg/compact/compact.go` — `Compact()`

### Flow

1. **Split messages**: Divide `RecentMessages` into `oldMessages` (to summarize) and `recentMessages` (to keep intact), using a token budget (`KeepRecentTokens`). If token estimation says all messages fit within the budget despite high message count, a forced split keeps the last 30%.
2. **Generate summary**: LLM summarizes `oldMessages` (which may include the previous compaction summary message)
3. **Fix tool-call pairing**: Ensure `tool_call` / `tool_result` pairs are not split across the boundary
4. **Compact tool results**: If visible tool results exceed `ToolCallCutoff`, hide oldest ones from agent (keep visible to user)
5. **Clean runtime state**: Remove stale `runtime_state` messages (keep only the latest)
6. **Update context**: Replace `RecentMessages` with `[compactionSummary, ...recentMessages]`

### Token Budget Split

**File:** `pkg/compact/compact_summary.go` — `splitMessagesByTokenBudget()`

When `KeepRecentTokens > 0`: walks backwards from the latest message, accumulating token estimates until budget is reached. Compaction summary messages are always included in the "recent" set.

**Force-split fallback**: If token estimation says all messages fit within budget despite a high message count, a forced 30/70 split is applied (estimation is a rough `chars/4` heuristic).

### Tool-Call Pairing

**File:** `pkg/compact/compact_tools.go`

After splitting, some `tool_result` messages in `recentMessages` may have their corresponding `tool_call` in `oldMessages` (or vice versa). Unpaired tool results cause API errors.

- `ensureToolCallPairing`: archive orphaned tool results (set `agentVisible=false`)
- `ensureToolCallPairingWithGrace`: same, but protects the N most recent tool results (grace period) from archiving
- Empty assistant messages (all tool calls stripped) are hidden entirely

### Tool Result Compaction

**File:** `pkg/compact/compact_tools.go` — `compactToolResultsInRecent()`

When visible tool results exceed `ToolCallCutoff` (default 10):
1. Excess tool results are set `agentVisible=false` (archived)
2. Corresponding `tool_call` blocks are removed from assistant messages
3. This keeps the agent's context lean while preserving full history for the user

## 4. Summary Generation

**File:** `pkg/compact/compact_summary.go` — `GenerateSummary()`

Generates an LLM summary of old messages. Cache-friendly request structure (same as `askLLM`):
- System prompt + tools + context prefix + old messages + summarization instruction
- Only the trailing instruction is new; everything else is a prefix of the original conversation
- The previous compaction summary (if any) is included in `oldMessages`, so the LLM can see it without a separate prompt

**Fallback**: If the summary text is empty but `reasoning_content` (thinking) is non-empty, falls back to using thinking output (some models put everything in thinking).

**Retry**: Up to 3 attempts with exponential backoff on retryable errors.

## 5. Token Estimation

**File:** `pkg/context/context.go` — `EstimateTokens()`

```
tokens = lastAPIUsageTotalTokens (if available)
       + heuristicEstimate(trailing messages since last usage)
```

Per-message heuristic: `ceil(visible_chars / 4)`, images ~1200 tokens each.

**File:** `pkg/compact/compact.go` — `EstimateMessageTokens()`

Same `chars/4` heuristic for individual messages, used by the split logic.

## 6. Session Persistence

**File:** `pkg/session/session.go` — `AppendCompaction()`

Compaction is persisted as a session entry (not inline rewrite):

1. Post-compaction messages are saved to `compactions/compaction_NNNNN.jsonl` (snapshot file)
2. A `compaction` entry is appended to `messages.jsonl` with `snapshotRef` pointing to the snapshot file
3. `messages.jsonl` is never rewritten — it's append-only

On session reload, the loader follows `snapshotRef` to restore the post-compaction message set.

See [session-format.md](./session-format.md) for the full session format specification.

In both runtimes, a compaction snapshot does not acknowledge a
task completion. The agent checks original tool-batch pairing and task receipts
before regenerating pending completion context. TinyActor attaches completion
input after the ordinary pre-request compaction boundary; idle compaction and
wake admission use the session turn lock. Tool schema estimation and compaction
use the same permission-filtered schemas as ordinary model requests.

## 7. Compaction Flow in the Agent Loop

**File:** `pkg/agent/loop_state.go` — `performCompaction()`

```
1. Pre-LLM check: ShouldCompact() returns true
   → Call Compact()

2. Context-limit recovery: API returns context-length error
   → Force Compact() (max once per session)
```

After successful compaction:
- `AgentState.ToolCallsSinceLastTrigger` is reset to 0
- `llmDecideAnswer` cache is cleared
- Compaction result is recorded in trace events

A third trigger lives outside the loop: **idle (off-cache) compaction**, driven
by `pkg/app` after a turn ends. See below.

### Idle (off-cache) Compaction

**Files:** `pkg/app/idle_compact.go`, `pkg/compact/idle.go`

A provider's prompt cache expires after a short idle period, so the first turn
back re-reads the whole conversation at full price. Compacting *before* the TTL
elapses (while the prefix cache is still warm) makes that read cheap and leaves
the next turns with a small context instead of a large one.

```
agent_end event
  → scheduleIdleCompaction(): timer = provider TTL − 5s
  → user input (handlePrompt): cancelIdleCompaction() + waitForIdleCompaction()
    → timer fires: runIdleCompaction()
       epoch still current? (no user input since scheduling)
       agent idle (not streaming, not compacting)?
       autoCompactionEnabled? (honors /set auto_compaction false)
       EstimateTokens() >= compactor.IdleCompactThreshold() (LLMDecide soft threshold)
       → compactNow("idle", auto=true)
```

Rules:

- **Once per idle period.** After a successful compaction the context drops below
  the soft threshold, so a later timer finds nothing to do. There is no retry on
  failure; the trace span (`source=idle`) and the `compaction_end` event carry
  the error.
- **Honors the opt-out.** `/set auto_compaction false` stops the idle trigger too
  (gated on `App.autoCompactionEnabled`), so a user who wants the conversation
  kept whole does not get it rewritten after every idle period.
- **Provider TTL table.** `compact.IdleCompactDelay(provider)` returns `TTL − 5s`
  for `anthropic` / `openai` / `zai` (5-minute class caches) and 0 — disabled —
  for providers whose cache clearly survives longer (`deepseek`: hours to days)
  or whose retention is unknown (gateways), where compacting early would burn
  tokens against a still-warm cache.
- **Prompts queue.** An idle compaction holds `idleCompactMu` for its duration;
  user prompts wait on it, so a turn never races with a background compaction on
  `AgentContext`. Stale timers are dropped by comparing an epoch counter that
  every user input bumps. The wait is synchronous inside the ACP read loop (the
  same way `/compact` already runs), so a prompt that arrives mid-compaction is
  processed once the compaction finishes — `session/cancel` is queued behind it
  rather than interrupting the summary call.
- **Failed compactions are in-memory no-ops.** `Compact()` mutates
  `AgentContext` only after the summary has been generated, so the next request
  sends the pre-compaction context.

## 8. Tool Output Management

### Tool Output Normalization

**File:** `pkg/agent/tool_output.go`

Every tool output is normalized before being added to context:
- **Text output**: Truncated to 10,000 chars (head+tail preservation)
- **Error patterns**: Detected and preserved with higher priority
- **Images**: Preserved completely

When truncation occurs, the full original output is offloaded to
`<session-dir>/toolout/<tool-call-id>.txt` (`-N` suffix for additional truncated text blocks in the same result; falling back to a content-hash
name, and to `/tmp/ai-toolout-…` when no session dir is available; skipped for
outputs above a hardcoded 16MB cap). The truncation marker embeds the absolute
path — `…N tokens truncated, full output: /abs/path…` — so the agent can
recover the full output with the `read` tool instead of re-running the
command.

### Tool Call Cutoff

During compaction, when the number of visible tool results exceeds `ToolCallCutoff` (default 10), the oldest tool outputs are archived (hidden from agent, visible to user). This prevents context bloat from accumulated tool results.

## 9. Key File Index

| File | Responsibility |
|------|---------------|
| `pkg/compact/compact.go` | `Compactor` — `ShouldCompact`, `Compact`, `askLLM`, LLMDecide logic |
| `pkg/compact/compact_summary.go` | Summary generation (`GenerateSummary`), message splitting |
| `pkg/compact/compact_tools.go` | Tool-call pairing, tool result compaction |
| `pkg/compact/canary.go` | Canary context retention check — `AppendCanary`, `FindCanaryValue`, `RemoveAllCanaries` |
| `pkg/compact/idle.go` | `IdleCompactDelay` — per-provider cache TTL backing idle compaction |
| `pkg/app/idle_compact.go` | Idle timer, epoch cancellation, prompt queueing, idle compaction run |
| `pkg/context/context.go` | `AgentContext`, `EstimateTokens` |
| `pkg/context/message.go` | `AgentMessage`, `ContentBlock` types |
| `pkg/context/agent_state.go` | `AgentState` tracking metadata |
| `pkg/context/compactor.go` | `Compactor` interface, `CompactionResult` |
| `pkg/agent/loop.go` | Agent loop, compaction trigger orchestration |
| `pkg/agent/loop_state.go` | `performCompaction`, pre-LLM + recovery paths |
| `pkg/agent/tool_output.go` | Tool output normalization |
| `pkg/agent/executor.go` | Tool execution with concurrency control |
| `pkg/agent/checkpoint_manager.go` | AgentState persistence lifecycle |
| `pkg/session/session.go` | Session persistence, `AppendCompaction` |
| `pkg/session/entries.go` | `SessionEntry`, `SessionHeader`, entry types |
| `pkg/app/session_compactor.go` | `sessionCompactor`: thread-safe compactor wrapper |
| `pkg/prompt/builder.go` | System prompt construction |
| `pkg/prompt/compact_check.md` | LLM ask prompt template |
| `pkg/prompt/compact_summarize.md` | Summarization prompt (initial) |
| `pkg/prompt/compact_summarize.md` | Summarization prompt |

## 10. Design Principles

1. **System controls timing, LLM controls decision** — The system decides *when* to ask (tiered thresholds + intervals). The LLM decides *whether* to compact (yes/no gate). This replaces deterministic single-threshold rules with adaptive, context-aware decisions.

2. **Cache-friendly LLM asks** — Both `askLLM` and `GenerateSummary` build requests whose prefix matches a normal agent turn, maximizing provider prefix-cache hits. Only the trailing instruction is new.

3. **Append-only session log** — `messages.jsonl` is never rewritten. Compaction saves post-compaction messages to a snapshot file and appends a `compaction` entry referencing it.

4. **Protected recent messages** — The last N messages (by token budget or count) are always preserved in full. Only older messages are summarized.

5. **Tool-call pairing integrity** — After compaction, `tool_call` / `tool_result` pairs are never split. Orphaned results are archived, empty assistant shells are hidden.

6. **Graceful degradation** — On LLM ask failure, the system compacts as a safe fallback rather than letting context overflow.