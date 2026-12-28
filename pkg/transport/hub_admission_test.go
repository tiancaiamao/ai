package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/tiancaiamao/ai/pkg/agent"
	"github.com/tiancaiamao/ai/pkg/command"
	"github.com/tiancaiamao/ai/pkg/llm"
	"github.com/tiancaiamao/ai/pkg/protocol"
)

type admissionRuntime struct {
	protocol.Runtime
	ag       *agent.Agent
	admitted chan string
	events   chan agent.AgentEvent
}

func (r *admissionRuntime) Agent() *agent.Agent         { return r.ag }
func (r *admissionRuntime) Commands() *command.Registry { return command.New() }
func (r *admissionRuntime) RegisterAllHandlers()        {}
func (r *admissionRuntime) BuildSkillCommands()         {}
func (r *admissionRuntime) StartDebugServer()           {}
func (r *admissionRuntime) ModelName() (string, string) { return "", "" }
func (r *admissionRuntime) CurrentWorkdir() string      { return "" }
func (r *admissionRuntime) SessionID() string           { return "s" }
func (r *admissionRuntime) HandlePromptTurn(_ string, _ bool, _ string, id string) (any, error) {
	r.admitted <- id
	return nil, nil
}
func (r *admissionRuntime) InitEventEmitter(emit func(agent.AgentEvent)) (chan struct{}, chan struct{}) {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case ev := <-r.events:
				emit(ev)
			case <-stop:
				return
			}
		}
	}()
	return stop, done
}

type observedHub struct {
	*Hub
	cancels chan []byte
}

func (h *observedHub) ReadMessage() ([]byte, error) {
	m, e := h.Hub.ReadMessage()
	if e == nil && requestMethod(m) == "session/cancel" {
		h.cancels <- m
	}
	return m, e
}

func TestHubACPQueuedAdmissionOwnership(t *testing.T) {
	hub := &observedHub{Hub: NewHub(), cancels: make(chan []byte, 10)}
	ctx, cancel := context.WithCancel(context.Background())
	r := &admissionRuntime{ag: agent.NewAgent(llm.Model{ID: "fake"}, "test", "test"), admitted: make(chan string, 3), events: make(chan agent.AgentEvent)}
	done := make(chan error, 1)
	go func() { done <- protocol.Run(ctx, hub, r, 0) }()
	t.Cleanup(func() {
		cancel()
		hub.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("server did not stop")
		}
		r.ag.Shutdown()
	})
	clients := make([]Conn, 3)
	responses := make([]chan []byte, 3)
	for i := range clients {
		s, c := net.Pipe()
		hub.AddConn(NewNetConn(s))
		clients[i] = NewNetConn(c)
		responses[i] = make(chan []byte, 20)
		go func(i int) {
			for {
				m, e := clients[i].ReadMessage()
				if e != nil {
					return
				}
				responses[i] <- m
			}
		}(i)
		defer clients[i].Close()
	}
	send := func(i int, msg string) {
		t.Helper()
		if err := clients[i].WriteMessage([]byte(msg)); err != nil {
			t.Fatal(err)
		}
	}
	prompt := func(i int) {
		send(i, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"session/prompt","params":{"prompt":[{"type":"text","text":"%d"}]}}`, i))
	}
	admitted := func() string {
		t.Helper()
		select {
		case id := <-r.admitted:
			return id
		case <-time.After(3 * time.Second):
			t.Fatal("admission timeout")
			return ""
		}
	}
	marker := func(i int) {
		t.Helper()
		send(i, `{"jsonrpc":"2.0","id":99,"method":"marker"}`)
		for {
			select {
			case m := <-responses[i]:
				var v struct {
					ID json.RawMessage `json:"id"`
				}
				json.Unmarshal(m, &v)
				if string(v.ID) == "99" {
					return
				}
			case <-time.After(3 * time.Second):
				t.Fatal("marker timeout")
			}
		}
	}
	noCancel := func() {
		t.Helper()
		select {
		case m := <-hub.cancels:
			t.Fatalf("unexpected cancel: %s", m)
		default:
		}
	}
	sendCancel := func(i int) { send(i, `{"jsonrpc":"2.0","method":"session/cancel","params":{}}`) }
	prompt(0)
	first := admitted()
	prompt(1)
	marker(1)
	r.events <- agent.AgentEvent{Type: agent.EventAgentEnd, TurnID: first, TurnOrigin: "user"}
	second := admitted()
	sendCancel(0)
	marker(0)
	noCancel()
	prompt(2)
	marker(2)
	sendCancel(2)
	marker(2)
	noCancel()
	sendCancel(1)
	marker(1)
	select {
	case <-hub.cancels:
	case <-time.After(3 * time.Second):
		t.Fatal("B cancellation not routed")
	}
	r.events <- agent.AgentEvent{Type: agent.EventAgentEnd, TurnID: second, TurnOrigin: "user"}
	third := admitted()
	sendCancel(1)
	marker(1)
	noCancel()
	sendCancel(2)
	marker(2)
	select {
	case <-hub.cancels:
	case <-time.After(3 * time.Second):
		t.Fatal("C cancellation not routed")
	}
	r.events <- agent.AgentEvent{Type: agent.EventAgentEnd, TurnID: third, TurnOrigin: "user"}
}
func TestHubAdmissionStaleCancelAndDisconnect(t *testing.T) {
	hub := NewHub()
	defer hub.Close()
	as, ac := net.Pipe()
	bs, bc := net.Pipe()
	defer ac.Close()
	defer bc.Close()
	hub.AddConn(NewNetConn(as))
	hub.AddConn(NewNetConn(bs))
	a, b := NewNetConn(ac), NewNetConn(bc)
	request := func(c Conn) []byte {
		t.Helper()
		go c.WriteMessage([]byte(`{"jsonrpc":"2.0","id":1,"method":"session/prompt"}`))
		msg, err := hub.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		id, _ := extractRequestID(msg)
		return id
	}
	first := request(a)
	second := request(b)
	hub.AdmitPrompt(first)
	go a.WriteMessage([]byte(`{"jsonrpc":"2.0","method":"session/cancel"}`))
	stale, err := hub.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	hub.AdmitPrompt(second)
	var decoded struct {
		ID json.RawMessage `json:"_hub_prompt_id"`
	}
	if err := json.Unmarshal(stale, &decoded); err != nil || string(decoded.ID) != string(first) {
		t.Fatalf("stale cancellation lost original identity: %s (%v)", stale, err)
	}
	// Removing the admitted peer and then admitting its already queued route
	// must never give another peer ownership of that request.
	hub.removeConn(1)
	hub.AdmitPrompt(second)
	go func() {
		_ = a.WriteMessage([]byte(`{"jsonrpc":"2.0","method":"session/cancel"}`))
		_ = a.WriteMessage([]byte(`{"jsonrpc":"2.0","id":2,"method":"marker"}`))
	}()
	msg, err := hub.ReadMessage()
	if err != nil || requestMethod(msg) != "marker" {
		t.Fatalf("cancel after disconnect reached server: %s %v", msg, err)
	}
}

type busyWakeRuntime struct{ *admissionRuntime }

func (r *busyWakeRuntime) HandlePromptTurn(_ string, _ bool, _ string, _ string) (any, error) {
	return nil, agent.ErrAgentBusy
}

func TestHubCancelPromptDuringBusyWake(t *testing.T) {
	hub := &observedHub{Hub: NewHub(), cancels: make(chan []byte, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	base := &admissionRuntime{ag: agent.NewAgent(llm.Model{ID: "fake"}, "test", "test"), admitted: make(chan string, 1), events: make(chan agent.AgentEvent)}
	done := make(chan error, 1)
	go func() { done <- protocol.Run(ctx, hub, &busyWakeRuntime{base}, 0) }()
	t.Cleanup(func() { cancel(); hub.Close(); <-done; base.ag.Shutdown() })
	s, c := net.Pipe()
	hub.AddConn(NewNetConn(s))
	client := NewNetConn(c)
	defer client.Close()
	responses := make(chan []byte, 10)
	go func() {
		for {
			m, err := client.ReadMessage()
			if err != nil {
				return
			}
			responses <- m
		}
	}()
	if err := client.WriteMessage([]byte(`{"jsonrpc":"2.0","id":1,"method":"session/prompt","params":{"streamingBehavior":"followUp","prompt":[{"type":"text","text":"queued"}]}}`)); err != nil {
		t.Fatal(err)
	}
	if err := client.WriteMessage([]byte(`{"jsonrpc":"2.0","method":"session/cancel","params":{}}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-hub.cancels:
	case <-time.After(3 * time.Second):
		t.Fatal("same peer cancel dropped during wake")
	}
	select {
	case m := <-responses:
		for !containsCancelledResponse(m) {
			select {
			case m = <-responses:
			case <-time.After(3 * time.Second):
				t.Fatal("cancelled response missing")
			}
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled response missing")
	}
}

func containsCancelledResponse(m []byte) bool {
	var v struct {
		ID     json.RawMessage `json:"id"`
		Result struct {
			StopReason string `json:"stopReason"`
		} `json:"result"`
	}
	return json.Unmarshal(m, &v) == nil && string(v.ID) == "1" && v.Result.StopReason == "cancelled"
}
