# pkg/tools

Tool implementations and registry for agent tool execution.

## Overview

Provides the `Registry` for tool registration and concrete tool implementations. Each tool implements the `context.Tool` interface (`Name`, `Description`, `Parameters`, `Execute`).

## Registry

```go
type Registry struct { ... }

func NewRegistry() *Registry
func (r *Registry) Register(tool context.Tool)
func (r *Registry) Get(name string) (context.Tool, bool)
func (r *Registry) All() []context.Tool
func (r *Registry) ToLLMTools() []map[string]any
```

The registry maps tool names to implementations. `ToLLMTools()` converts all registered tools into the JSON format expected by LLM function-calling APIs.

## Built-in Tools

| Tool | File | Description |
|------|------|-------------|
| `bash` | `bash.go` | Execute shell commands with timeout |
| `read` | `read.go` | Read file contents (supports offset/limit, auto-detects images) |
| `write` | `write.go` | Write content to files (structural sentinel on overwrite) |
| `edit` | `edit.go` | Edit files by replacing text ranges (progressive match + structural sentinel) |
| `multi_edit` | `multiedit.go` | Apply multiple replacements to one file atomically; all ranges resolved against the original content |
| `grep` | `grep.go` | Search file contents with regex |
| `find_skill` | `find_skill.go` | Search and load agent skills |
| `change_workspace` | `change_workspace.go` | Change working directory |

## Managed shell dogfood

In `managed_bash_dogfood` builds, persistent sessions that permit `bash`,
`task_wait` and `task_kill` expose all three to the model. An allowlist is
never widened to enable handoff. The same model-facing tool view is used for
prompt construction, token estimates and compaction. See the
[dogfood guide](../tasks/README.md) for deadlines and control semantics.

## Workspace

```go
type Workspace struct { ... }

func NewWorkspace(initialCwd string) (*Workspace, error)

func (w *Workspace) GetCWD() string
func (w *Workspace) SetCWD(cwd string) error
func (w *Workspace) GetInitialCWD() string
func (w *Workspace) GetGitRoot() string
func (w *Workspace) ResolvePath(path string) string
func (w *Workspace) GetRelativePath(path string) (string, error)
func (w *Workspace) IsGitRepository() bool
```

Tracks the current working directory across tool invocations, with git root detection for session storage that shares sessions across worktrees.

## Tool Output Processing

Tool output is processed through the truncation pipeline before being stored:
- `ToolOutputLimits` controls max character count
- Long outputs are truncated with head/tail preservation

## Key Files

| File | Description |
|------|-------------|
| `registry.go` | `Registry` — tool registration and lookup |
| `workspace.go` | `Workspace` — dynamic working directory with git root detection |
| `bash.go` | Shell command execution |
| `read.go` | File reading |
| `write.go` | File writing |
| `edit.go` | File editing |
| `grep.go` | Content search |
| `find_skill.go` | Skill discovery |
| `change_workspace.go` | Working directory management |