# Session Format

Sessions persist the full conversation history for an agent instance as append-only JSONL files. This document describes the file layout, entry types, loading strategies, and crash recovery mechanisms.

## Design Principles

1. **Append-only**: New entries are appended to `messages.jsonl`. Existing entries are never modified in place.
2. **Tree structure**: Entries are linked via `parentId`, forming a conversation tree. The current branch tip is the `leafID`.
3. **Crash-safe**: Append-only writes minimize data loss risk. AgentState is persisted after compaction for fast recovery.
4. **Lazy-loadable**: Large sessions can be restored from compaction snapshots, or loaded with only the recent messages needed.

## File Layout

```
~/.ai/sessions/
└── --<sanitized-path>--/
    ├── <session-uuid-1>/
    │   ├── messages.jsonl               # Append-only entry log
        │   ├── compactions/                 # Compaction snapshot files
        │   │   ├── compaction_ab12cd34.jsonl   # Post-compaction messages (named by entry id)
    │   │   └── compaction_ef56ab78.jsonl
    │   └── meta.json                    # Session metadata incl. current workdir
    ├── <session-uuid-2>/
    │   ├── messages.jsonl
    │   └── ...
    └── ...
```

The top-level directory name is derived from the working directory at session creation:

```
sanitizePath("/Users/genius/project/myapp")  →  "--Users-genius-project-myapp--"
sanitizePath("C:\Users\genius\project")       →  "--Users-genius-project--"
```

Path separators, backslashes, and colons are replaced with `-`.

## Entry Types

Each line in `messages.jsonl` is a JSON object. All entries share common fields:

```json
{
  "type": "<entry-type>",
  "id": "<unique-entry-id>",
  "parentId": "<parent-entry-id | null>",
  "timestamp": "<RFC3339Nano>"
}
```

**Entry type constants** (defined in `pkg/session/entries.go`):

| Type | Constant | Description |
|------|----------|-------------|
| `session` | `EntryTypeSession` | Session header (first line) |
| `message` | `EntryTypeMessage` | User/assistant/tool message |
| `compaction` | `EntryTypeCompaction` | Compaction event |
| `branch_summary` | `EntryTypeBranchSummary` | Summary of a forked branch |
| `session_info` | `EntryTypeSessionInfo` | Session metadata (name, title) |

### session (Header)

First line of every `messages.jsonl`. Exactly one per session.

```json
{
  "type": "session",
  "version": 1,
  "id": "550e8400-e29b-41d4-a716-446655440000",
  "timestamp": "2025-01-15T10:30:00.123456789Z",
  "cwd": "/Users/genius/project/myapp",
  "gitCommit": "3ac71c28aaf41755fbe046570152096e6469f9ff",
  "gitVersion": ""
}
```

| Field | Description |
|-------|-------------|
| `version` | Format version (currently `1`, defined by `CurrentSessionVersion`) |
| `id` | Session UUID |
| `cwd` | Working directory at session creation |
| `parentSession` | Parent session UUID (set when forked; omitted otherwise) |
| `lastCompactionId` | Most recent compaction entry ID (resume optimization; omitted if no compaction) |
| `gitCommit` | Git commit hash of the `ai` binary that created this session |
| `gitVersion` | Git version/tag of the `ai` binary |

### message

A single user, assistant, or tool message.

```json
{
  "type": "message",
  "id": "msg-001",
  "parentId": "msg-000",
  "timestamp": "2025-01-15T10:30:01.000Z",
  "message": {
    "role": "user",
    "content": [
      {"type": "text", "text": "Fix the bug in auth.go"}
    ]
  }
}
```

Assistant messages with tool calls:

```json
{
  "type": "message",
  "id": "msg-002",
  "parentId": "msg-001",
  "timestamp": "2025-01-15T10:30:02.000Z",
  "message": {
    "role": "assistant",
    "content": [
      {"type": "text", "text": "I'll read the file first."}
    ],
    "toolCalls": [
      {
        "id": "call_abc123",
        "type": "function",
        "function": {
          "name": "read",
          "arguments": "{\"path\":\"auth.go\"}"
        }
      }
    ]
  }
}
```

Tool result messages:

```json
{
  "type": "message",
  "id": "msg-003",
  "parentId": "msg-002",
  "timestamp": "2025-01-15T10:30:03.000Z",
  "message": {
    "role": "tool",
    "toolCallId": "call_abc123",
    "content": [
      {"type": "text", "text": "package main\n\nfunc auth() { ... }"}
    ]
  }
}
```

### compaction

Records a compaction event. The post-compaction messages are saved to an external snapshot file (Proposal B approach), keeping `messages.jsonl` append-only.

```json
{
  "type": "compaction",
  "id": "ab12cd34",
  "parentId": "msg-003",
  "timestamp": "2025-01-15T10:35:00.000Z",
  "snapshotRef": "compactions/compaction_ab12cd34.jsonl",
  "summary": "The user asked to fix a bug in auth.go. The assistant read the file and identified an issue with token validation..."
}
```

| Field | Description |
|-------|-------------|
| `snapshotRef` | Relative path (within session dir) to the post-compaction snapshot file. Contains the full `AgentMessage` array after compaction. |
| `summary` | LLM-generated summary of compacted messages |
| `firstKeptEntryId` | *(Legacy)* First message ID after the compaction cut point. Used by old sessions without `snapshotRef`. |
| `tokensBefore` | *(Optional)* Estimated tokens before compaction |

**On replay**, the loader follows `snapshotRef` to load post-compaction messages directly from the snapshot file. If `snapshotRef` is empty (legacy sessions), it falls back to the `summary` text + `firstKeptEntryId` reconstruction path.

The summary is also converted to a synthetic user message at the start of the replayed message set:

```
The conversation history before this point was compacted into the following summary:

<summary>
...summary text...
</summary>
```

### branch_summary

Summary of a forked branch when the conversation returns from it.

```json
{
  "type": "branch_summary",
  "id": "bs-001",
  "parentId": "msg-015",
  "timestamp": "2025-01-15T11:00:00.000Z",
  "summary": "In a branched conversation, the assistant explored an alternative approach..."
}
```

Replayed as a synthetic user message:

```
The following is a summary of a branch that this conversation came back from:

<summary>
...summary text...
</summary>
```

### session_info

Session metadata (name, title).

```json
{
  "type": "session_info",
  "id": "si-001",
  "parentId": "msg-000",
  "timestamp": "2025-01-15T10:30:00.000Z",
  "name": "my-session",
  "title": "Fix auth bug"
}
```

## SessionEntry Struct

**File:** `pkg/session/entries.go`

```go
type SessionEntry struct {
    Type      string                `json:"type"`
    ID        string                `json:"id"`
    ParentID  *string               `json:"parentId"`
    Timestamp string                `json:"timestamp"`

    Message          *AgentMessage  `json:"message,omitempty"`
    SnapshotRef      string         `json:"snapshotRef,omitempty"`
    Summary          string         `json:"summary,omitempty"`
    FirstKeptEntryID string         `json:"firstKeptEntryId,omitempty"`
    TokensBefore     int            `json:"tokensBefore,omitempty"`

    FromID string `json:"fromId,omitempty"`
    Name   string `json:"name,omitempty"`
    Title  string `json:"title,omitempty"`
}
```

## Conversation Tree

Entries form a tree via `parentId` links:

```
session ─→ msg-001(user) ─→ msg-002(assistant) ─→ msg-003(tool)
                │
                └─→ msg-004(assistant) ─→ msg-005(tool) ─→ ...
```

The `leafID` points to the current conversation tip. Forking creates a new branch by setting a different `leafID` and appending new entries from that point.

## Forking

A fork creates a new session directory that copies entries from the source session up to the specified fork point:

1. New session directory created with a fresh UUID
2. All entries from root to the fork `leafID` are copied
3. The `session` header records `parentSession` pointing to the source
4. A new `session_info` entry is appended with the fork's name/title
5. New messages are appended to the fork's own `messages.jsonl`

The original session is never modified.

### Tool dispatch

Persist and acknowledge the complete ordered assistant tool-call batch as one
ordinary message entry before any worker starts. Pass that turn's session ID
and the corresponding persisted call ID to the worker. A write error fails the turn
without dispatching any call or publishing the rejected batch to live context.
Persist tool results in call order. This does not add a transcript entry type.

Go and TinyActor share the non-blocking exclusive `messages.jsonl.turn.lock`.
Keep the file in place even when unlocked. Hold the lock from WAL refresh and
recovery through durable turn writes; detached manual and idle compaction
also hold it from a fresh WAL read through their writes. Publish the compacted
context and report success only after the compaction append is acknowledged.
Activation of a busy session fails without switching to it; a rejected `/new`
keeps the current session. Historical reads do not repair the transcript.
Recovery uses the visible, post-compaction context. It preserves committed
results by call ID and fills missing results in original call order with an
explicit unknown outcome; it never reruns a tool.

## Loading

**File:** `pkg/session/entries.go` — `buildSessionContext()`

Session loading reconstructs the conversation from the entry tree:

1. Read all entries from `messages.jsonl`
2. Walk the tree from `leafID` back to root via `parentId` links
3. Find the most recent `compaction` entry on the path (if any)
4. If compaction exists with `snapshotRef`: load post-compaction messages from the snapshot file
5. If compaction exists with `firstKeptEntryID` (legacy): reconstruct using summary + kept entries
6. Append all entries after the compaction point

### Lazy Loading

For large sessions, lazy loading avoids reading the entire JSONL file. There is
no separate API: `LoadSession` uses lazy loading and falls back to a full load
when there is no compaction entry to start from.

```go
sess, err := session.LoadSession(dir)
```

The loader scans backwards from the end of the file to find the most recent compaction entry, then loads only from that point forward.

**Synthetic entries and stable IDs.** Pre-compaction messages are not read from the
JSONL during a lazy load; instead the compaction snapshot is replayed into the
in-memory entry list with freshly generated IDs (synthetic entries). These IDs are
not persisted and do not survive a full load, so they must never leave the process.
Any handler that exposes entry IDs to a client (`get_tree`, `get_fork_messages`) or
resolves a client-supplied ID (`rewind`, `fork`) calls `Session.EnsureFullyLoaded()`
first; that discards the synthetic entries and replaces them with the real,
persisted ones. `EnsureFullyLoaded` is a no-op once a session is fully loaded
(`fullyLoaded` flag), so the extra disk read happens at most once per resume.

Because a `nil` leaf means "before the first entry" (see `ResetLeaf`), both
`pathToLeaf` (used by `GetMessages`) and `getBranchLocked` (used by `GetBranch`)
return an empty path when the leaf is `nil`.

## AgentState Persistence

`AgentState` is an in-memory struct only; it is not persisted. Token counts and
turn counts are recomputed from messages each turn (`injectRuntimeMeta`). The
workspace CWD — the only state that cannot be derived — is persisted in
`meta.json` (`SessionMeta.CurrentWorkdir`, written on `agent_end` via
`SessionManager.SetSessionWorkdir`).

### Recovery

On crash or restart:

1. Load messages from `sess.GetMessages()` (handles compaction snapshots)
2. Restore the workspace CWD from `meta.json` (`SessionMeta.CurrentWorkdir`)
3. Continue; the remaining AgentState is recomputed from messages

## Managed task completions

The session journal remains the source of tool-call pairing across compaction.
`tasks/<id>/route.json` distinguishes foreground from handed-off results.
Handed-off results on a fully paired branch can be included in a model turn;
completion context uses message metadata kind `taskCompletion`. The registry
writes `tasks/<id>/receipt.json` with `event_id`, `input_entry` and
`response_entry` after a successful durable response. Compaction snapshots are
not receipts, and a failed model response does not acknowledge delivery.

TinyActor uses the same receipt fields and `<task-id>:terminal` event ID. A
valid receipt suppresses delivery, not task inspection. Corrupt receipts fail
candidate scans; a repeat acknowledgement cannot overwrite the first receipt.
The record layer does not verify WAL pairing. TinyActor's session owner reads
`messages.jsonl` only on demand under the matching session turn lock to check
the entire originating batch and validate the event/`task_wait` input and
assistant response on the persisted parent chain. The TinyActor model loop
appends a completion input at the next request boundary, after any compaction
and durable tool-result batch. Only an actionable model response with a real
WAL entry ID can acknowledge that request's completion input. The input's
`metadata.agentVisible: false` excludes it from automatic model history;
the inbox supplies it explicitly to the request whose response can acknowledge
it. Failed wakes pause automatic delivery until a new turn is admitted for the
same session. That turn can rebuild the input without rerunning `bash`.

## Compaction Persistence Flow

When `Compact()` succeeds:

1. **Snapshot save** (`session.AppendCompaction`): Post-compaction messages are written to `compactions/compaction_NNNNN.jsonl`
2. **Entry append**: A `compaction` entry with `snapshotRef` is appended to `messages.jsonl`
3. **Header update**: `lastCompactionId` in the session header is updated

The session JSONL retains all original entries. Compaction only adds new entries — history is never rewritten.

## meta.json

Session metadata stored alongside the JSONL, managed by `SessionManager`:

```json
{
  "id": "550e8400-e29b-41d4-a716-446655440000",
  "name": "my-session",
  "title": "Fix auth bug",
  "createdAt": "2025-01-15T10:30:00Z",
  "updatedAt": "2025-01-15T11:00:00Z",
  "messageCount": 42,
  "workspace": "/Users/genius/project/myapp",
  "currentWorkdir": "/Users/genius/project/myapp"
}
```

## Key File Index

| File | Responsibility |
|------|---------------|
| `pkg/session/session.go` | `Session` struct, `AppendMessage`, `AppendCompaction`, loading |
| `pkg/session/entries.go` | `SessionEntry`, `SessionHeader`, entry type constants, `buildSessionContext` |
| `pkg/session/lazy.go` | Lazy session loading |
| `pkg/session/manager.go` | `SessionManager`, `SessionMeta` persistence (incl. `SetSessionWorkdir`) |