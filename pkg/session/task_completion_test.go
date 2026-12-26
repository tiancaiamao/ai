package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
)

func TestTaskCompletionsRequireWholeDurableBatchAndSurviveCompaction(t *testing.T) {
	dir := t.TempDir()
	s := NewSession(dir)
	id := strings.Repeat("c", 32)
	taskDir := filepath.Join(dir, "tasks", id)
	if err := os.MkdirAll(taskDir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"meta.json": `{"call_id":"handoff"}`, "route.json": `{"route":"handed_off"}`, "result.json": `{"status":"exited","exit_code":0}`} {
		if err := os.WriteFile(filepath.Join(taskDir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	batch := agentctx.NewAssistantMessage()
	batch.Content = []agentctx.ContentBlock{
		agentctx.ToolCallContent{Type: "toolCall", ID: "handoff", Name: "bash"},
		agentctx.ToolCallContent{Type: "toolCall", ID: "other", Name: "bash"},
	}
	appendMsg := func(msg agentctx.AgentMessage) string {
		t.Helper()
		id, err := s.AppendMessage(msg)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	appendMsg(batch)
	appendMsg(agentctx.NewToolResultMessage("handoff", "bash", nil, false))
	assertReady := func(n int) {
		t.Helper()
		ready, err := s.TaskCompletions()
		if err != nil || len(ready) != n || (n == 1 && ready[0].ID != id) {
			t.Fatalf("ready = %+v, %v; want %d", ready, err, n)
		}
	}
	assertReady(0)
	appendMsg(agentctx.NewToolResultMessage("other", "bash", nil, false))
	assertReady(1)
	if _, err := s.AppendCompaction("summary", nil); err != nil {
		t.Fatal(err)
	}
	var err error
	s, err = LoadSession(dir)
	if err != nil {
		t.Fatal(err)
	}
	assertReady(1)
	inputID := appendMsg(agentctx.NewUserMessage("completion"))
	if err := s.AcknowledgeTaskCompletions([]string{id}, inputID, "missing"); err == nil {
		t.Fatal("receipt accepted without a persisted response")
	}
	assertReady(1)
	response := agentctx.NewAssistantMessage()
	response.StopReason = "stop"
	responseID := appendMsg(response)
	if err := s.AcknowledgeTaskCompletions([]string{id}, inputID, responseID); err != nil {
		t.Fatal(err)
	}
	assertReady(0)
	s, err = LoadSession(dir)
	if err != nil {
		t.Fatal(err)
	}
	assertReady(0)
}
