package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/tiancaiamao/ai/internal/frontend/compact"
)

// FormatIntOrUnknown returns the integer as a string, or "unknown" if value <= 0.
func FormatIntOrUnknown(value int) string {
	if value <= 0 {
		return "unknown"
	}
	return strconv.Itoa(value)
}

// FormatLimit returns the integer as a string, or "disabled" if value <= 0.
func FormatLimit(value int) string {
	if value <= 0 {
		return "disabled"
	}
	return strconv.Itoa(value)
}

// FormatTokenLimit renders a compaction state's token limit for display.
func FormatTokenLimit(state *compact.CompactionState) string {
	if state == nil || state.TokenLimit <= 0 {
		return "unknown"
	}
	source := FormatTokenLimitSource(state.TokenLimitSource)
	if source == "" {
		return strconv.Itoa(state.TokenLimit)
	}
	return fmt.Sprintf("%d (%s)", state.TokenLimit, source)
}

// FormatTokenLimitSource normalizes a token-limit source string for display.
func FormatTokenLimitSource(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "context_window":
		return "context-window"
	case "max_tokens":
		return "max-tokens"
	case "none":
		return ""
	default:
		return strings.TrimSpace(value)
	}
}
func formatIntOrUnknown(value int) string                    { return FormatIntOrUnknown(value) }
func formatTokenLimit(state *compact.CompactionState) string { return FormatTokenLimit(state) }
