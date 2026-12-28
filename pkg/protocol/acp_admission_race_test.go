package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tiancaiamao/ai/pkg/agent"
	"github.com/tiancaiamao/ai/pkg/command"
	"github.com/tiancaiamao/ai/pkg/llm"
	"github.com/tiancaiamao/ai/pkg/session"
	"github.com/tiancaiamao/ai/pkg/transport"
)

type admissionRuntime struct{ *queueRuntime }

func (r *admissionRuntime) HandlePromptTurn(message string, _ bool, _ string, id string) (any, error) {
	return nil, r.ag.PromptTurn(message, id, "user")
}

func TestACPCancelDuringEcho(t *testing.T) {
	for _, action := range []string{"cancel", "steer"} {
		t.Run(action, func(t *testing.T) {
			w := &blockingACPWriter{started: make(chan struct{}), release: make(chan struct{})}
			ag := agent.NewAgent(llm.Model{ID: "fake"}, "test", "test")
			defer func() { ag.Abort(); ag.Wait(); ag.Shutdown() }()
			rt := &admissionRuntime{&queueRuntime{testRuntime: &testRuntime{commands: command.New()}, ag: ag}}
			srv := &acpServer{conn: transport.NewStdio(bytes.NewReader(nil), w), app: rt}
			done := make(chan struct{})
			go func() {
				srv.handlePrompt(acpRequest{ID: json.RawMessage(`1`), Params: json.RawMessage(`{"prompt":[{"type":"text","text":"first"}]}`)})
				close(done)
			}()
			<-w.started
			if action == "cancel" {
				srv.handleCancel(acpRequest{})
			} else {
				srv.handlePrompt(acpRequest{ID: json.RawMessage(`2`), Params: json.RawMessage(`{"prompt":[{"type":"text","text":"next"}]}`)})
			}
			close(w.release)
			<-done
			srv.pendingMu.Lock()
			cancelled := srv.cancelled
			srv.pendingMu.Unlock()
			if !cancelled {
				t.Fatal("cancellation during echo lost")
			}
		})
	}
}

type blockingLoadRuntime struct {
	*queueRuntime
	started, release chan struct{}
}

func (r *blockingLoadRuntime) LoadSession(string) (*session.Session, string, error) {
	close(r.started)
	<-r.release
	return nil, "", errors.New("test load")
}

func TestACPLoadSerializesPromptAdmission(t *testing.T) {
	var buf bytes.Buffer
	ag := agent.NewAgent(llm.Model{ID: "fake"}, "test", "test")
	defer ag.Shutdown()
	rt := &blockingLoadRuntime{queueRuntime: &queueRuntime{testRuntime: &testRuntime{commands: command.New()}, ag: ag}, started: make(chan struct{}), release: make(chan struct{})}
	srv := &acpServer{conn: transport.NewStdio(bytes.NewReader(nil), &buf), app: rt}
	done := make(chan struct{})
	go func() {
		srv.handleSessionLoad(acpRequest{ID: json.RawMessage(`1`), Params: json.RawMessage(`{"sessionId":"s"}`)})
		close(done)
	}()
	<-rt.started
	srv.handlePrompt(acpRequest{ID: json.RawMessage(`2`), Params: json.RawMessage(`{"prompt":[{"type":"text","text":"next"}]}`)})
	if len(rt.ids) != 0 {
		close(rt.release)
		<-done
		t.Fatal("prompt admitted during load")
	}
	close(rt.release)
	<-done
	if len(rt.ids) != 1 {
		t.Fatal("queued prompt not admitted after load")
	}
}

func TestACPLoadRejectedWhileSettling(t *testing.T) {
	w := &blockingACPWriter{started: make(chan struct{}), release: make(chan struct{})}
	ag := agent.NewAgent(llm.Model{ID: "fake"}, "test", "test")
	defer ag.Shutdown()
	rt := &blockingLoadRuntime{queueRuntime: &queueRuntime{testRuntime: &testRuntime{commands: command.New()}, ag: ag}, started: make(chan struct{}), release: make(chan struct{})}
	srv := &acpServer{conn: transport.NewStdio(bytes.NewReader(nil), w), app: rt, pendingPrompt: json.RawMessage(`1`), pendingTurn: "one"}
	end := make(chan struct{})
	go func() {
		srv.emit(agent.AgentEvent{Type: agent.EventAgentEnd, TurnID: "one", TurnOrigin: "user"})
		close(end)
	}()
	<-w.started
	done := make(chan struct{})
	go func() {
		srv.handleSessionLoad(acpRequest{ID: json.RawMessage(`2`), Params: json.RawMessage(`{"sessionId":"s"}`)})
		close(done)
	}()
	select {
	case <-rt.started:
		close(rt.release)
		close(w.release)
		<-end
		<-done
		t.Fatal("load began during settling")
	case <-time.After(100 * time.Millisecond):
	}
	close(w.release)
	<-end
	<-done
}

func TestACPPromptQueueBounded(t *testing.T) {
	var buf bytes.Buffer
	ag := agent.NewAgent(llm.Model{ID: "fake"}, "test", "test")
	defer ag.Shutdown()
	rt := &queueRuntime{testRuntime: &testRuntime{commands: command.New()}, ag: ag}
	srv := &acpServer{conn: transport.NewStdio(bytes.NewReader(nil), &buf), app: rt}
	for i := 0; i < 200; i++ {
		srv.handlePrompt(acpRequest{ID: json.RawMessage(fmt.Sprint(i + 1)), Params: json.RawMessage(`{"streamingBehavior":"followUp","prompt":[{"type":"text","text":"next"}]}`)})
	}
	if len(srv.promptQueue) >= 199 || !strings.Contains(buf.String(), "queue full") {
		t.Fatalf("queue=%d, output=%s", len(srv.promptQueue), buf.String())
	}
}
func TestACPPromptQueueByteLimit(t *testing.T) {
	var buf bytes.Buffer
	ag := agent.NewAgent(llm.Model{ID: "fake"}, "test", "test")
	defer ag.Shutdown()
	rt := &queueRuntime{testRuntime: &testRuntime{commands: command.New()}, ag: ag}
	srv := &acpServer{conn: transport.NewStdio(bytes.NewReader(nil), &buf), app: rt, pendingPrompt: json.RawMessage(`1`), pendingTurn: "active"}
	message := strings.Repeat("a", maxQueuedPromptBytes/2)
	params, _ := json.Marshal(map[string]any{"streamingBehavior": "followUp", "prompt": []any{map[string]string{"type": "text", "text": message}}})
	for _, id := range []string{"2", "3"} {
		srv.handlePrompt(acpRequest{ID: json.RawMessage(id), Params: params})
	}
	if len(srv.promptQueue) != 1 || !strings.Contains(buf.String(), "queue full") {
		t.Fatalf("queue=%d, output=%s", len(srv.promptQueue), buf.String())
	}
}
