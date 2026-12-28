package compact

// CompactionState represents compaction thresholds and settings.
type CompactionState struct {
	MaxTokens             int    `json:"maxTokens,omitempty"`
	KeepRecentTokens      int    `json:"keepRecentTokens,omitempty"`
	ReserveTokens         int    `json:"reserveTokens,omitempty"`
	ToolCallCutoff        int    `json:"toolCallCutoff,omitempty"`
	ToolSummaryAutomation string `json:"toolSummaryAutomation,omitempty"`
	ContextWindow         int    `json:"contextWindow,omitempty"`
	TokenLimit            int    `json:"tokenLimit,omitempty"`
	TokenLimitSource      string `json:"tokenLimitSource,omitempty"`
}
