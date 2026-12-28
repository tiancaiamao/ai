package protocol

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tiancaiamao/ai/pkg/agent"
	"github.com/tiancaiamao/ai/pkg/command"
	"github.com/tiancaiamao/ai/pkg/llm"
	"github.com/tiancaiamao/ai/pkg/transport"
)

func TestSteerPrioritizedOverFollowUp(t *testing.T) {
	var buf bytes.Buffer
	ag := agent.NewAgent(llm.Model{ID: "fake"}, "test", "test")
	defer ag.Shutdown()
	rt := &queueRuntime{testRuntime: &testRuntime{commands: command.New()}, ag: ag}
	srv := &acpServer{conn: transport.NewStdio(bytes.NewReader(nil), &buf), app: rt}
	for _, p := range []struct{ id, behavior, text string }{{"1", "followUp", "active"}, {"2", "followUp", "queued"}, {"3", "steer", "redirect"}} {
		params, _ := json.Marshal(map[string]any{"streamingBehavior": p.behavior, "prompt": []any{map[string]string{"type": "text", "text": p.text}}})
		srv.handlePrompt(acpRequest{ID: json.RawMessage(p.id), Params: params})
	}
	srv.emit(agent.AgentEvent{Type: agent.EventAgentEnd, TurnID: rt.ids[0], TurnOrigin: "user"})
	if len(rt.messages) != 2 || rt.messages[1] != "redirect" {
		t.Fatalf("admitted: %v", rt.messages)
	}
	srv.emit(agent.AgentEvent{Type: agent.EventAgentEnd, TurnID: rt.ids[1], TurnOrigin: "user"})
	if len(rt.messages) != 3 || rt.messages[2] != "queued" {
		t.Fatalf("admitted: %v", rt.messages)
	}
}
func TestCancelBusyWakeQueuedPrompt(t *testing.T) {
	var buf bytes.Buffer
	ag := agent.NewAgent(llm.Model{ID: "fake"}, "test", "test")
	defer ag.Shutdown()
	rt := &queueRuntime{testRuntime: &testRuntime{commands: command.New()}, ag: ag, busy: true}
	srv := &acpServer{conn: transport.NewStdio(bytes.NewReader(nil), &buf), app: rt}
	srv.handlePrompt(acpRequest{ID: json.RawMessage(`1`), Params: json.RawMessage(`{"streamingBehavior":"followUp","prompt":[{"type":"text","text":"queued"}]}`)})
	srv.handleCancel(acpRequest{HubPromptID: json.RawMessage(`1`)})
	if len(srv.promptQueue) != 0 || !bytes.Contains(buf.Bytes(), []byte(`"stopReason":"cancelled"`)) {
		t.Fatalf("queued cancellation lost: %+v output=%s", srv.promptQueue, buf.String())
	}
	srv.handleCancel(acpRequest{HubPromptID: json.RawMessage(`2`)})
	if len(srv.promptQueue) != 0 {
		t.Fatal("stale cancellation changed queue")
	}
}

func TestFollowUpCancelDoesNotInterruptWake(t *testing.T) {
	started := make(chan struct{})
	interrupted := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-r.Context().Done():
			close(interrupted)
		case <-release:
		}
	}))
	defer server.Close()
	ag := agent.NewAgent(llm.Model{ID: "fake", API: "openai-completions", BaseURL: server.URL}, "test", "test")
	defer func() { ag.Wait(); ag.Shutdown() }()
	if err := ag.PromptTurn("wake", "wake", "task_wake"); err != nil {
		t.Fatal(err)
	}
	<-started
	var buf bytes.Buffer
	rt := &admissionRuntime{&queueRuntime{testRuntime: &testRuntime{commands: command.New()}, ag: ag}}
	srv := &acpServer{conn: transport.NewStdio(bytes.NewReader(nil), &buf), app: rt}
	srv.handlePrompt(acpRequest{ID: json.RawMessage(`1`), Params: json.RawMessage(`{"streamingBehavior":"followUp","prompt":[{"type":"text","text":"queued"}]}`)})
	srv.handleCancel(acpRequest{HubPromptID: json.RawMessage(`1`)})
	if !bytes.Contains(buf.Bytes(), []byte(`"stopReason":"cancelled"`)) {
		close(release)
		t.Fatal("missing cancellation response")
	}
	select {
	case <-interrupted:
		close(release)
		t.Fatal("wake interrupted")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	ag.Wait()
	srv.emit(agent.AgentEvent{Type: agent.EventAgentEnd, TurnID: "wake", TurnOrigin: "task_wake"})
	if len(srv.promptQueue) != 0 || len(srv.pendingPrompt) != 0 {
		t.Fatal("cancelled prompt survived wake")
	}
}
