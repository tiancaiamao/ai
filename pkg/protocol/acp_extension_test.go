package protocol

// Tests for the implementation-specific `_`-prefixed session/update values the
// event translator emits for kernel events that the standard ACP v1 vocabulary
// does not cover (compaction, error, llm_retry, loop_guard, tool_call_recovery).
//
// These are ACP extensions (custom data lives in _meta). They intentionally do
// NOT conform to the official v1 schema, so they are asserted structurally here
// rather than validated in acp_schema_test.go.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/tiancaiamao/ai/pkg/agent"
	"github.com/tiancaiamao/ai/pkg/command"
	"github.com/tiancaiamao/ai/pkg/llm"
	"github.com/tiancaiamao/ai/pkg/session"
	"github.com/tiancaiamao/ai/pkg/transport"
)

// emitExtEvents drives the translator with the 5 custom kernel events and
// returns the parsed session/update notifications in order.
func emitExtEvents(t *testing.T) []map[string]any {
	t.Helper()
	var buf bytes.Buffer
	srv := &acpServer{conn: transport.NewStdio(bytes.NewReader(nil), &buf), sessionID: "sess-ext"}

	srv.emit(agent.NewCompactionStartEvent(agent.CompactionInfo{
		Auto:    true,
		Before:  120,
		Trigger: "token_limit",
	}))
	srv.emit(agent.NewCompactionEndEvent(agent.CompactionInfo{
		Auto:   true,
		Before: 120,
		After:  45,
	}))
	srv.emit(agent.NewErrorEvent(errors.New("boom")))
	srv.emit(agent.NewLLMRetryEvent(agent.LLMRetryInfo{
		Attempt:    1,
		MaxRetries: 3,
		Delay:      time.Second,
		ErrorType:  "rate_limit",
	}))
	srv.emit(agent.NewLoopGuardTriggeredEvent(agent.LoopGuardInfo{Reason: "repeated tool call"}))
	srv.emit(agent.NewToolCallRecoveryEvent(agent.ToolCallRecoveryInfo{
		Reason:  "malformed args",
		Attempt: 1,
	}))

	lines := bytes.Split(bytes.TrimRight(buf.Bytes(), "\n"), []byte("\n"))
	if len(lines) != 6 {
		t.Fatalf("expected 6 notifications, got %d: %s", len(lines), buf.String())
	}
	var out []map[string]any
	for i, line := range lines {
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("notification %d not valid JSON: %v", i, err)
		}
		if m["method"] != "session/update" {
			t.Errorf("notification %d: expected method session/update, got %v", i, m["method"])
		}
		params, ok := m["params"].(map[string]any)
		if !ok {
			t.Fatalf("notification %d: expected params object, got %v", i, m)
		}
		if sid, _ := params["sessionId"].(string); sid != "sess-ext" {
			t.Errorf("notification %d: expected sessionId sess-ext, got %v", i, sid)
		}
		out = append(out, params["update"].(map[string]any))
	}
	return out
}

func TestACPCustomEventNotifications(t *testing.T) {
	upds := emitExtEvents(t)

	// sessionUpdate discriminator per notification.
	wantKind := []string{
		"_compaction", "_compaction", "_error",
		"_llm_retry", "_loop_guard", "_tool_call_recovery",
	}
	for i, want := range wantKind {
		if got, _ := upds[i]["sessionUpdate"].(string); got != want {
			t.Errorf("update %d: expected sessionUpdate %q, got %q", i, want, got)
		}
	}

	// compaction_start / compaction_end: status discriminator in _meta.
	if st, _ := upds[0]["_meta"].(map[string]any)["status"].(string); st != "start" {
		t.Errorf("compaction_start: expected _meta.status start, got %v", upds[0]["_meta"])
	}
	if st, _ := upds[1]["_meta"].(map[string]any)["status"].(string); st != "end" {
		t.Errorf("compaction_end: expected _meta.status end, got %v", upds[1]["_meta"])
	}
	// compaction_end carries the reduced token count.
	if after, _ := upds[1]["_meta"].(map[string]any)["info"].(map[string]any)["after"].(float64); after != 45 {
		t.Errorf("compaction_end: expected _meta.info.after 45, got %v", upds[1]["_meta"])
	}

	// _error carries the message text.
	if err, _ := upds[2]["_meta"].(map[string]any)["error"].(string); err != "boom" {
		t.Errorf("_error: expected _meta.error \"boom\", got %v", upds[2]["_meta"])
	}

	// _llm_retry carries the attempt counter.
	if att, _ := upds[3]["_meta"].(map[string]any)["attempt"].(float64); att != 1 {
		t.Errorf("_llm_retry: expected _meta.attempt 1, got %v", upds[3]["_meta"])
	}

	// _loop_guard carries the reason.
	if r, _ := upds[4]["_meta"].(map[string]any)["reason"].(string); r != "repeated tool call" {
		t.Errorf("_loop_guard: expected _meta.reason, got %v", upds[4]["_meta"])
	}

	// _tool_call_recovery carries reason + attempt.
	trMeta := upds[5]["_meta"].(map[string]any)
	if r, _ := trMeta["reason"].(string); r != "malformed args" {
		t.Errorf("_tool_call_recovery: expected _meta.reason, got %v", trMeta)
	}
	if a, _ := trMeta["attempt"].(float64); a != 1 {
		t.Errorf("_tool_call_recovery: expected _meta.attempt 1, got %v", trMeta)
	}
}

func TestACPTurnEndNotification(t *testing.T) {
	var buf bytes.Buffer
	srv := &acpServer{conn: transport.NewStdio(bytes.NewReader(nil), &buf), sessionID: "sess-turn"}

	// Successful turn end clears the in-flight prompt before publishing the
	// notification, so a concurrent session/load sees the completed turn.
	srv.pendingMu.Lock()
	srv.pendingPrompt = json.RawMessage(`1`)
	srv.pendingMu.Unlock()
	srv.emit(agent.AgentEvent{Type: agent.EventAgentEnd})
	srv.pendingMu.Lock()
	pending := len(srv.pendingPrompt)
	srv.pendingMu.Unlock()
	if pending != 0 {
		t.Fatalf("expected pending prompt to be cleared at turn end")
	}

	line, _ := buf.ReadString('\n')
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	upd := m["params"].(map[string]any)["update"].(map[string]any)
	if upd["sessionUpdate"] != "_turn_end" {
		t.Fatalf("expected sessionUpdate _turn_end, got %v", upd["sessionUpdate"])
	}
	meta := upd["_meta"].(map[string]any)
	if ok, _ := meta["success"].(bool); !ok {
		t.Errorf("expected _meta.success true, got %v", meta)
	}
	if _, has := meta["error"]; has {
		t.Errorf("success: unexpected _meta.error, got %v", meta)
	}

	if _, err := buf.ReadString('\n'); err != nil {
		t.Fatalf("failed to read prompt response: %v", err)
	}

	// Failed turn end carries the error message.
	srv.emit(agent.AgentEvent{Type: agent.EventAgentEnd, Error: "boom"})
	line, _ = buf.ReadString('\n')

	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	upd = m["params"].(map[string]any)["update"].(map[string]any)
	meta = upd["_meta"].(map[string]any)
	if ok, _ := meta["success"].(bool); ok {
		t.Errorf("expected _meta.success false, got %v", meta)
	}
	if e, _ := meta["error"].(string); e != "boom" {
		t.Errorf("expected _meta.error \"boom\", got %v", meta)
	}
}

func TestACPPromptDoesNotOverwritePending(t *testing.T) {
	var buf bytes.Buffer
	srv := &acpServer{conn: transport.NewStdio(bytes.NewReader(nil), &buf), sessionID: "sess", app: &testRuntime{commands: command.New()}}
	srv.pendingPrompt = json.RawMessage(`1`)
	srv.handlePrompt(acpRequest{ID: json.RawMessage(`2`), Params: json.RawMessage(`{"sessionId":"sess","prompt":[{"type":"text","text":"second"}]}`)})
	if string(srv.pendingPrompt) != "1" {
		t.Fatalf("pending prompt overwritten: %s", srv.pendingPrompt)
	}
	if !bytes.Contains(buf.Bytes(), []byte(`"error"`)) {
		t.Fatalf("expected busy error, got %s", buf.String())
	}
}

func TestACPCancelWrongSessionDoesNotMarkPending(t *testing.T) {
	srv := &acpServer{sessionID: "sess", pendingPrompt: json.RawMessage(`1`)}
	srv.handleCancel(acpRequest{Params: json.RawMessage(`{"sessionId":"other"}`)})
	if srv.cancelled {
		t.Fatal("cancel from another session marked pending turn")
	}
}

func TestACPCorrelatedWakeDoesNotSettlePrompt(t *testing.T) {
	var buf bytes.Buffer
	srv := &acpServer{conn: transport.NewStdio(bytes.NewReader(nil), &buf), sessionID: "sess", pendingPrompt: json.RawMessage(`1`), pendingTurn: "user-1"}
	srv.emit(agent.AgentEvent{Type: agent.EventAgentEnd, TurnID: "wake-1", TurnOrigin: "task_wake"})
	if string(srv.pendingPrompt) != "1" {
		t.Fatal("wake cleared external prompt")
	}
	if bytes.Contains(buf.Bytes(), []byte(`"_turn_end"`)) {
		t.Fatalf("wake exposed to legacy waiters: %s", buf.String())
	}
	srv.emit(agent.AgentEvent{Type: agent.EventAgentEnd, TurnID: "user-1", TurnOrigin: "user"})
	if len(srv.pendingPrompt) != 0 {
		t.Fatal("matching turn did not settle prompt")
	}
	if !bytes.Contains(buf.Bytes(), []byte(`"turn_id":"user-1"`)) {
		t.Fatalf("missing correlation metadata: %s", buf.String())
	}
}

func TestACPTaskWakeNegotiation(t *testing.T) {
	var buf bytes.Buffer
	srv := &acpServer{conn: transport.NewStdio(bytes.NewReader(nil), &buf), sessionID: "sess"}
	srv.emit(agent.AgentEvent{Type: agent.EventAgentEnd, TurnID: "w1", TurnOrigin: "task_wake"})
	if buf.Len() != 0 {
		t.Fatalf("unnegotiated wake: %s", buf.String())
	}
	srv.handleInitialize(acpRequest{ID: json.RawMessage(`1`), Params: json.RawMessage(`{"_meta":{"turn_correlation":true}}`)})
	if !bytes.Contains(buf.Bytes(), []byte(`"turn_correlation":true`)) {
		t.Fatalf("missing capability: %s", buf.String())
	}
	buf.Reset()
	srv.emit(agent.AgentEvent{Type: agent.EventAgentEnd, TurnID: "w1", TurnOrigin: "task_wake"})
	if !bytes.Contains(buf.Bytes(), []byte(`"_task_wake_end"`)) {
		t.Fatalf("missing opted-in wake: %s", buf.String())
	}
}

func TestACPCancelStaleHubPromptID(t *testing.T) {
	srv := &acpServer{sessionID: "sess", pendingPrompt: json.RawMessage(`9`)}
	srv.handleCancel(acpRequest{HubPromptID: json.RawMessage(`8`), Params: json.RawMessage(`{"sessionId":"sess"}`)})
	if srv.cancelled {
		t.Fatal("stale cancellation marked a newer prompt")
	}
}

type bindingRuntime struct {
	*testRuntime
	bound   bool
	calls   []bool
	sess    *session.Session
	loadErr error
}

func (r *bindingRuntime) SetTaskWakeBinding(v bool) { r.bound = v; r.calls = append(r.calls, v) }
func (r *bindingRuntime) LoadSession(string) (*session.Session, string, error) {
	if r.bound {
		return nil, "", errors.New("load while bound")
	}
	return r.sess, "", r.loadErr
}

func TestACPLoadWakeBindingRestored(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			var buf bytes.Buffer
			rt := &bindingRuntime{testRuntime: &testRuntime{commands: command.New()}, bound: true, sess: session.NewSession(t.TempDir())}
			if fail {
				rt.loadErr = errors.New("busy")
			}
			srv := &acpServer{conn: transport.NewStdio(bytes.NewReader(nil), &buf), app: rt}
			srv.handleSessionLoad(acpRequest{ID: json.RawMessage(`1`), Params: json.RawMessage(`{"sessionId":"s"}`)})
			if !reflect.DeepEqual(rt.calls, []bool{false, true}) {
				t.Fatalf("binding calls: %v", rt.calls)
			}
		})
	}
}

func TestACPStopDuringLoadDoesNotRebind(t *testing.T) {
	rt := &bindingRuntime{testRuntime: &testRuntime{}, bound: true}
	srv := &acpServer{app: rt}
	srv.setWakeBinding(false)
	srv.stopWakeBinding()
	srv.setWakeBinding(true)
	if rt.bound {
		t.Fatal("shutdown allowed load to rebind wakes")
	}
}

type correlationRuntime struct {
	*testRuntime
	admitted chan string
}

func (r *correlationRuntime) HandlePromptTurn(_ string, _ bool, _ string, id string) (any, error) {
	r.admitted <- id
	return nil, nil
}

type wakeShutdownRuntime struct {
	*testRuntime
	ag *agent.Agent
}

func (r *wakeShutdownRuntime) Agent() *agent.Agent { return r.ag }

func (r *wakeShutdownRuntime) SetTaskWakeBinding(bound bool) {
	if bound {
		_ = r.ag.PromptTurn("wake", "wake", "task_wake")
	}
}

func TestACPEOFStopsActiveWakeBeforeDrainingEmitter(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer close(release)
	ag := agent.NewAgent(llm.Model{ID: "fake", API: "openai-completions", BaseURL: server.URL}, "test", "test")
	defer func() { ag.Wait(); ag.Shutdown() }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	rt := &wakeShutdownRuntime{testRuntime: &testRuntime{commands: command.New()}, ag: ag}
	done := make(chan error, 1)
	go func() { done <- Run(ctx, transport.NewNetConn(a), rt, 0) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("wake did not start")
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("EOF left the wake running")
	}
}

func TestACPHubTwoClientsWakeAndPromptIsolation(t *testing.T) {
	hub := transport.NewHub()
	defer hub.Close()
	as, ac := net.Pipe()
	bs, bc := net.Pipe()
	hub.AddConn(transport.NewNetConn(as))
	hub.AddConn(transport.NewNetConn(bs))
	client := NewACPClient(transport.NewNetConn(ac))
	defer client.Close()
	legacy := transport.NewNetConn(bc)
	defer legacy.Close()
	rt := &correlationRuntime{testRuntime: &testRuntime{commands: command.New(), sessionID: "sess"}, admitted: make(chan string, 1)}
	srv := &acpServer{app: rt, conn: hub, sessionID: "sess"}
	go func() { _ = srv.run() }()
	if err := client.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := legacy.WriteMessage([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.ReadMessage(); err != nil {
		t.Fatal(err)
	}
	legacyUpdates := make(chan []byte, 10)
	go func() {
		for {
			msg, err := legacy.ReadMessage()
			if err != nil {
				return
			}
			legacyUpdates <- msg
		}
	}()
	if err := client.PromptAsyncTracked("sess", "hello"); err != nil {
		t.Fatal(err)
	}
	var id string
	select {
	case id = <-rt.admitted:
	case <-time.After(time.Second):
		t.Fatal("prompt not admitted")
	}
	srv.emit(agent.AgentEvent{Type: agent.EventAgentEnd, TurnID: "wake", TurnOrigin: "task_wake"})
	seenWake := false
	deadline := time.After(time.Second)
	for !seenWake {
		select {
		case u := <-client.Updates():
			if u.SessionUpdate == ACPUpdatePromptResult {
				t.Fatal("wake settled prompt")
			}
			if u.SessionUpdate == "_task_wake_end" {
				seenWake = true
			}
		case <-deadline:
			t.Fatal("opted-in client missed wake")
		}
	}
	select {
	case msg := <-legacyUpdates:
		if bytes.Contains(msg, []byte(`_task_wake_end`)) {
			t.Fatalf("legacy saw wake: %s", msg)
		}
	default:
	}
	srv.emit(agent.AgentEvent{Type: agent.EventAgentEnd, TurnID: id, TurnOrigin: "user"})
	deadline = time.After(time.Second)
	for {
		select {
		case u := <-client.Updates():
			if u.SessionUpdate == ACPUpdatePromptResult {
				return
			}
		case <-deadline:
			t.Fatal("matching prompt did not complete")
		}
	}
}
