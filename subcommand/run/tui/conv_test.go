package tui

import (
	"strings"
	"testing"

	"github.com/tiancaiamao/ai/internal/frontend/protocol"
)

func TestParseACPUpdate_ToolCallIncludesCommand(t *testing.T) {
	evt := ParseACPUpdate(protocol.ACPUpdate{
		SessionUpdate: "tool_call",
		Title:         "bash",
		Kind:          "execute",
		RawInput:      map[string]any{"command": "printf hello"},
	})
	if evt == nil {
		t.Fatal("expected non-nil event")
	}
	if evt.Tool != "bash" {
		t.Fatalf("expected tool 'bash', got %q", evt.Tool)
	}
	if !strings.Contains(evt.Detail, "command=printf hello") {
		t.Fatalf("expected command detail, got %q", evt.Detail)
	}
	if !strings.Contains(evt.Text, "command=printf hello") {
		t.Fatalf("expected command in rendered text, got %q", evt.Text)
	}
}

func TestParseACPUpdate_TextAndThoughtChunks(t *testing.T) {
	evt := ParseACPUpdate(protocol.ACPUpdate{
		SessionUpdate: "agent_message_chunk",
		Content:       map[string]any{"type": "text", "text": "hello"},
	})
	if evt == nil || evt.Kind != KindText || evt.Role != "assistant" || evt.Text != "hello" {
		t.Fatalf("unexpected event: %#v", evt)
	}

	evt = ParseACPUpdate(protocol.ACPUpdate{
		SessionUpdate: "user_message_chunk",
		Content:       map[string]any{"type": "text", "text": "ping"},
	})
	if evt == nil || evt.Kind != KindText || evt.Role != "user" || evt.Text != "ping" {
		t.Fatalf("unexpected event: %#v", evt)
	}

	evt = ParseACPUpdate(protocol.ACPUpdate{
		SessionUpdate: "agent_thought_chunk",
		Content:       map[string]any{"type": "text", "text": "musing"},
	})
	if evt == nil || evt.Kind != KindThinking || evt.Text != "musing" {
		t.Fatalf("unexpected event: %#v", evt)
	}

	// Empty content yields no event.
	if evt := ParseACPUpdate(protocol.ACPUpdate{SessionUpdate: "agent_message_chunk"}); evt != nil {
		t.Fatalf("expected nil for empty content, got %#v", evt)
	}
}

func TestParseACPUpdate_ToolCallUpdateStatuses(t *testing.T) {
	content := []any{map[string]any{"type": "content", "content": "out"}}
	evt := ParseACPUpdate(protocol.ACPUpdate{SessionUpdate: "tool_call_update", Title: "bash", Status: "completed", Content: content})
	if evt == nil || !strings.Contains(evt.Text, "tool: bash done") {
		t.Fatalf("unexpected event: %#v", evt)
	}
	evt = ParseACPUpdate(protocol.ACPUpdate{SessionUpdate: "tool_call_update", Title: "bash", Status: "failed", Content: content})
	if evt == nil || !strings.Contains(evt.Text, "tool: bash error: out") {
		t.Fatalf("unexpected event: %#v", evt)
	}
	evt = ParseACPUpdate(protocol.ACPUpdate{SessionUpdate: "tool_call_update", Title: "bash"})
	if evt == nil || evt.Text != "tool: bash" {
		t.Fatalf("unexpected event: %#v", evt)
	}
	evt = ParseACPUpdate(protocol.ACPUpdate{SessionUpdate: "tool_call_update", Title: "bash", Status: "in_progress", Content: []any{map[string]any{"content": "out"}}})
	if evt == nil || evt.Text != "tool: bash: out" {
		t.Fatalf("unexpected event: %#v", evt)
	}
}

func TestParseACPUpdate_Compaction(t *testing.T) {
	meta := map[string]any{"status": "start", "info": map[string]any{"before": float64(40), "auto": true}}
	evt := ParseACPUpdate(protocol.ACPUpdate{SessionUpdate: "_compaction", Meta: meta})
	if evt == nil || !strings.Contains(evt.Text, "ai: auto-compaction started (40 messages)") {
		t.Fatalf("unexpected event: %#v", evt)
	}

	meta = map[string]any{"status": "done", "info": map[string]any{"before": float64(40), "after": float64(12)}}
	evt = ParseACPUpdate(protocol.ACPUpdate{SessionUpdate: "_compaction", Meta: meta})
	if evt == nil || !strings.Contains(evt.Text, "ai: compaction done (40 -> 12 messages)") {
		t.Fatalf("unexpected event: %#v", evt)
	}

	meta = map[string]any{"status": "done", "info": map[string]any{"error": "ctx deadline"}}
	evt = ParseACPUpdate(protocol.ACPUpdate{SessionUpdate: "_compaction", Meta: meta})
	if evt == nil || !strings.Contains(evt.Text, "ai: compaction failed: ctx deadline") {
		t.Fatalf("unexpected event: %#v", evt)
	}
}

func TestParseACPUpdate_LLMRetry(t *testing.T) {
	meta := map[string]any{"attempt": float64(2), "maxRetries": float64(5), "errorType": "eof", "delay": float64(1_500_000_000)}
	evt := ParseACPUpdate(protocol.ACPUpdate{SessionUpdate: "_llm_retry", Meta: meta})
	if evt == nil || !strings.Contains(evt.Text, "ai: LLM retry 2/5 (eof, waiting 1.5s)") {
		t.Fatalf("unexpected event: %#v", evt)
	}
	// attempt <= 0 yields no event.
	if evt := ParseACPUpdate(protocol.ACPUpdate{SessionUpdate: "_llm_retry", Meta: map[string]any{"attempt": float64(0)}}); evt != nil {
		t.Fatalf("expected nil, got %#v", evt)
	}
}

func TestParseACPUpdate_MetaKinds(t *testing.T) {
	tests := []struct {
		sessionUpdate string
		meta          any
		want          string
	}{
		{"_error", map[string]any{"error": "boom"}, "ai: error: boom"},
		{"_loop_guard", map[string]any{"reason": "no-progress"}, "ai: loop guard triggered: no-progress"},
		{"_tool_call_recovery", map[string]any{"attempt": float64(2)}, "ai: recovered malformed tool call (attempt 2): malformed tool-call markup"},
		{"_turn_end", nil, "ai: turn complete"},
		{"_turn_end", map[string]any{"error": "oops"}, "ai: turn failed: oops"},
	}
	for _, tt := range tests {
		evt := ParseACPUpdate(protocol.ACPUpdate{SessionUpdate: tt.sessionUpdate, Meta: tt.meta})
		if evt == nil || evt.Kind != KindMeta || evt.Text != tt.want {
			t.Fatalf("%s: event = %#v, want %q", tt.sessionUpdate, evt, tt.want)
		}
	}
}

func TestParseACPUpdate_UnknownKindReturnsNil(t *testing.T) {
	if evt := ParseACPUpdate(protocol.ACPUpdate{SessionUpdate: "future_kind"}); evt != nil {
		t.Fatalf("expected nil for unknown kind, got %#v", evt)
	}
}
