package app

import (
	"github.com/tiancaiamao/ai/internal/frontend/compact"
	"github.com/tiancaiamao/ai/internal/frontend/config"
)

// SessionState represents the current session state.
type SessionState struct {
	Model                 *config.ModelInfo        `json:"model,omitempty"`
	ThinkingLevel         string                   `json:"thinkingLevel"`
	IsStreaming           bool                     `json:"isStreaming"`
	IsCompacting          bool                     `json:"isCompacting"`
	SteeringMode          string                   `json:"steeringMode"`
	FollowUpMode          string                   `json:"followUpMode"`
	SessionFile           string                   `json:"sessionFile,omitempty"`
	SessionID             string                   `json:"sessionId,omitempty"`
	SessionName           string                   `json:"sessionName,omitempty"`
	Role                  string                   `json:"role,omitempty"`
	AIPid                 int                      `json:"aiPid,omitempty"`
	AILogPath             string                   `json:"aiLogPath,omitempty"`
	AIWorkingDir          string                   `json:"aiWorkingDir,omitempty"`  // Current working directory
	AIStartupPath         string                   `json:"aiStartupPath,omitempty"` // Git repository root (where session started)
	AutoCompactionEnabled bool                     `json:"autoCompactionEnabled"`
	MessageCount          int                      `json:"messageCount"`
	PendingMessageCount   int                      `json:"pendingMessageCount"`
	Compaction            *compact.CompactionState `json:"compaction,omitempty"`
}

// SlashCommand represents an available slash command for clients.
type SlashCommand struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Source      string `json:"source"`
	Location    string `json:"location,omitempty"`
	Path        string `json:"path,omitempty"`
}

// SessionTokenStats represents token usage statistics.
type SessionTokenStats struct {
	Input              int `json:"input"`
	Output             int `json:"output"`
	CacheRead          int `json:"cacheRead"`
	CacheWrite         int `json:"cacheWrite"`
	Total              int `json:"total"`
	ActiveWindowTokens int `json:"activeWindowTokens"` // Active turn window tokens (for % calculation)
	SystemPromptTokens int `json:"systemPromptTokens"` // Estimated system prompt tokens
	SystemToolsTokens  int `json:"systemToolsTokens"`  // Estimated system tools tokens
}

// SessionStats represents usage statistics for a session.
type SessionStats struct {
	SessionFile       string            `json:"sessionFile"`
	SessionID         string            `json:"sessionId"`
	UserMessages      int               `json:"userMessages"`
	AssistantMessages int               `json:"assistantMessages"`
	ToolCalls         int               `json:"toolCalls"`
	ToolResults       int               `json:"toolResults"`
	TotalMessages     int               `json:"totalMessages"`
	CompactionCount   int               `json:"compactionCount"`
	Tokens            SessionTokenStats `json:"tokens"`
	Cost              float64           `json:"cost"`
	// Workspace is the git repo root path (the path bound at startup)
	Workspace string `json:"workspace,omitempty"`
	// CurrentWorkdir is the current working directory path
	CurrentWorkdir string `json:"currentWorkdir,omitempty"`
}

// ForkMessage represents a message candidate for forking.
type ForkMessage struct {
	EntryID string `json:"entryId"`
	Text    string `json:"text"`
}

// TreeEntry represents a session entry in tree order for navigation.
type TreeEntry struct {
	EntryID   string  `json:"entryId"`
	ParentID  *string `json:"parentId,omitempty"`
	Type      string  `json:"type"`
	Role      string  `json:"role,omitempty"`
	Text      string  `json:"text,omitempty"`
	Timestamp string  `json:"timestamp,omitempty"`
	Depth     int     `json:"depth"`
	Leaf      bool    `json:"leaf,omitempty"`
}

// ForkResult represents the result of a fork operation. SessionID and
// SessionName identify the newly created session so clients can report (and
// resume) it; Text is the user message the new branch starts from.
type ForkResult struct {
	Cancelled   bool   `json:"cancelled"`
	Text        string `json:"text,omitempty"`
	SessionID   string `json:"sessionId,omitempty"`
	SessionName string `json:"sessionName,omitempty"`
}

// CycleModelResult represents a cycle_model response payload.
type CycleModelResult struct {
	Model          config.ModelInfo `json:"model"`
	ThinkingLevel  string           `json:"thinkingLevel,omitempty"`
	IsScoped       bool             `json:"isScoped,omitempty"`
	ScopedProvider string           `json:"scopedProvider,omitempty"`
}

// FormattedMessage represents a summarized message for display purposes.
type FormattedMessage struct {
	Index     int      `json:"index"`
	Role      string   `json:"role"`
	Preview   string   `json:"preview"`
	ToolCalls []string `json:"toolCalls,omitempty"`
	ToolName  string   `json:"toolName,omitempty"`
	IsError   bool     `json:"isError,omitempty"`
}

// MessagesResult represents the result of the /messages slash command.
type MessagesResult struct {
	Total    int                `json:"total"`
	Showing  int                `json:"showing"`
	Messages []FormattedMessage `json:"messages"`
}

// BashResult represents a shell execution result.
type BashResult struct {
	ExitCode int    `json:"exitCode"`
	Output   string `json:"output"`
	Error    string `json:"error,omitempty"`
}

// CompactResult represents the result of a compaction operation.
type CompactResult struct {
	FirstKeptEntryID string `json:"firstKeptEntryId,omitempty"`
	TokensBefore     int    `json:"tokensBefore,omitempty"`
	TokensAfter      int    `json:"tokensAfter,omitempty"`
}
