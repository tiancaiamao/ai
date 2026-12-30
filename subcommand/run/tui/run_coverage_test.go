package tui

import (
	"encoding/json"
	"strings"
	"testing"

	truncpkg "github.com/tiancaiamao/ai/internal/frontend/truncate"
)

func TestTruncateString(t *testing.T) {
	if got := truncpkg.TruncateString("hello", 10); got != "hello" {
		t.Errorf("expected unchanged, got %q", got)
	}
	if got := truncpkg.TruncateString("hello", 5); got != "hello" {
		t.Errorf("expected unchanged when equal, got %q", got)
	}
	if got := truncpkg.TruncateString("hello world", 8); got != "hello..." {
		t.Errorf("expected 'hello...', got %q", got)
	}
	if got := truncpkg.TruncateString("abc", 3); got != "abc" {
		t.Errorf("expected unchanged for exact match, got %q", got)
	}
	// maxLen <= 3 → just slice
	if got := truncpkg.TruncateString("abcdef", 2); got != "ab" {
		t.Errorf("expected 'ab' for maxLen<=3, got %q", got)
	}
	if got := truncpkg.TruncateString("abcdef", 0); got != "" {
		t.Errorf("expected '' for maxLen=0, got %q", got)
	}
}

func TestIntFromMap(t *testing.T) {
	if intFromMap(nil, "x") != 0 {
		t.Error("expected 0 for nil map")
	}
	if intFromMap(map[string]any{}, "x") != 0 {
		t.Error("expected 0 for missing key")
	}
	if got := intFromMap(map[string]any{"x": float64(42)}, "x"); got != 42 {
		t.Errorf("expected 42, got %d", got)
	}
	if got := intFromMap(map[string]any{"x": 42}, "x"); got != 42 {
		t.Errorf("expected 42, got %d", got)
	}
	if got := intFromMap(map[string]any{"x": json.Number("42")}, "x"); got != 42 {
		t.Errorf("expected 42, got %d", got)
	}
	if got := intFromMap(map[string]any{"x": "not-a-number"}, "x"); got != 0 {
		t.Errorf("expected 0 for non-number, got %d", got)
	}
}

func TestResolveBase(t *testing.T) {
	if got := resolveBase("/foo"); got != "/foo" {
		t.Errorf("expected '/foo', got %q", got)
	}
	// Empty → home or /tmp/.ai fallback
	got := resolveBase("")
	if got == "" {
		t.Error("expected non-empty default")
	}
}

func TestLoadRunMeta_ErrorWrapping(t *testing.T) {
	_, err := LoadRunMeta("/nonexistent/file.json")
	if err == nil {
		t.Error("expected error for nonexistent file")
	}
	if !strings.Contains(err.Error(), "read run meta") {
		t.Errorf("expected wrapped error, got %v", err)
	}
}
