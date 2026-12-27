package compact

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tiancaiamao/ai/pkg/llm"
	"github.com/tiancaiamao/ai/pkg/traceevent"
)

func TestCanaryDiagnostics(t *testing.T) {
	tests := []struct {
		name, response, status string
		ok, decision           bool
	}{
		{"confirm", "token123\nconfirm", "ok", true, true},
		{"reject", "token123\nreject", "ok", true, false},
		{"bare reject", "reject", "format_error", false, true},
		{"bare confirm", "confirm", "format_error", false, true},
		{"canary elsewhere", "reject\ntoken123", "format_error", false, true},
		{"malformed decision", "token123\nperhaps", "format_error", true, true},
		{"missing decision", "token123", "format_error", true, true},
		{"wrong canary", "wrong\nreject", "canary_mismatch", false, true},
		{"missing canary", "unknown", "canary_mismatch", false, true},
		{"empty response", "", "canary_mismatch", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				body = string(b)
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, sseTwoLineResponse(tt.response, ""))
			}))
			defer server.Close()
			c := NewCompactor(askTestConfig(), llm.Model{ID: "m", ContextWindow: 200000, BaseURL: server.URL, API: "openai"}, "k", "sys", 0, "")
			tb := traceevent.NewTraceBuf()
			got, err := c.askLLM(traceevent.WithTraceBuf(context.Background(), tb), newAskTestCtxWithCanary("token123"), 1000)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.decision {
				t.Errorf("decision = %v, want %v", got, tt.decision)
			}
			if c.lastAskCanaryForced != (tt.status != "ok") {
				t.Errorf("forced = %v", c.lastAskCanaryForced)
			}
			if strings.Contains(body, "single word on the first line") || strings.Contains(body, "add a second line with a brief reason") {
				t.Error("conflicting response instructions in request")
			}
			if !strings.Contains(body, "Line 1: the canary value") || !strings.Contains(body, "Line 2:") {
				t.Error("missing canary response instructions")
			}
			var event *traceevent.TraceEvent
			for _, ev := range tb.Snapshot() {
				if ev.Name == "compact_llm_decide_ask" {
					e := ev
					event = &e
				}
			}
			if event == nil {
				t.Fatal("ask span missing")
			}
			for key, want := range map[string]any{"canary_ok": tt.ok, "canary_status": tt.status, "decision": tt.decision} {
				got, exists := fieldStringValue(*event, key)
				if !exists || got != want {
					t.Errorf("%s = %v (present %v), want %v", key, got, exists, want)
				}
			}
		})
	}
}

func TestNoCanaryRequestAndTrace(t *testing.T) {
	var body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		body = string(b)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sseTwoLineResponse("reject", "reason"))
	}))
	defer server.Close()
	c := NewCompactor(askTestConfig(), llm.Model{ID: "m", ContextWindow: 200000, BaseURL: server.URL, API: "openai"}, "k", "sys", 0, "")
	tb := traceevent.NewTraceBuf()
	got, err := c.askLLM(traceevent.WithTraceBuf(context.Background(), tb), newAskTestCtx(), 1000)
	if err != nil || got {
		t.Fatalf("decision = %v, error = %v", got, err)
	}
	if !strings.Contains(body, "single word on the first line") || strings.Contains(body, "Line 1: the canary value") {
		t.Error("unexpected no-canary instructions")
	}
	for _, ev := range tb.Snapshot() {
		if ev.Name == "compact_llm_decide_ask" {
			for _, key := range []string{"canary_ok", "canary_status", "canary_expected"} {
				if _, ok := fieldStringValue(ev, key); ok {
					t.Errorf("unexpected field %s", key)
				}
			}
			return
		}
	}
	t.Fatal("ask span missing")
}
