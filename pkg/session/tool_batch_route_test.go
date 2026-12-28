package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
)

func TestRecoverManagedTerminalBatch(t *testing.T) {
	dir := t.TempDir()
	s := NewSession(dir)
	m := agentctx.NewAssistantMessage()
	m.Content = []agentctx.ContentBlock{agentctx.ToolCallContent{Type: "toolCall", ID: "call-1", Name: "bash"}}
	if err := s.AddMessages(m); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	taskDir := filepath.Join(dir, "tasks", id)
	if err := os.MkdirAll(taskDir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"meta.json": `{"call_id":"call-1"}`, "result.json": `{"status":"exited","exit_code":0}`, "output.log": "hello"} {
		if err := os.WriteFile(filepath.Join(taskDir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RecoverToolBatch(); err != nil {
		t.Fatal(err)
	}
	msgs := s.GetMessages()
	if len(msgs) != 2 || !strings.Contains(msgs[1].Content[0].(agentctx.TextContent).Text, "hello") || !s.HasToolResult("call-1") {
		t.Fatalf("messages=%+v", msgs)
	}
}

func TestRecoverCommittedHandoffBeforeTerminalDelivery(t *testing.T) {
	dir := t.TempDir()
	s := NewSession(dir)
	m := agentctx.NewAssistantMessage()
	m.Content = []agentctx.ContentBlock{agentctx.ToolCallContent{Type: "toolCall", ID: "call-handoff", Name: "bash"}}
	if err := s.AddMessages(m); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("b", 32)
	taskDir := filepath.Join(dir, "tasks", id)
	if err := os.MkdirAll(taskDir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"meta.json": `{"call_id":"call-handoff"}`, "route.json": `{"route":"handed_off"}`, "result.json": `{"status":"exited","exit_code":0}`, "output.log": "done"} {
		if err := os.WriteFile(filepath.Join(taskDir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RecoverToolBatch(); err != nil {
		t.Fatal(err)
	}
	msgs := s.GetMessages()
	if len(msgs) != 2 || !strings.Contains(msgs[1].Content[0].(agentctx.TextContent).Text, "RUNNING IN BACKGROUND") || !s.HasToolResult("call-handoff") {
		t.Fatalf("messages=%+v", msgs)
	}
	if err := s.RecoverToolBatch(); err != nil {
		t.Fatal(err)
	}
	if len(s.GetMessages()) != 2 {
		t.Fatal("duplicate pairing")
	}
}
