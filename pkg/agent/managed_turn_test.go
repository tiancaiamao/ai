package agent

import (
	"context"
	"testing"
	"time"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/llm"
)

func TestManagedTurnCancellationKeepsIdentity(t *testing.T) {
	a := NewAgent(llm.Model{}, "test", "test")
	defer a.Shutdown()
	a.runLoopFn = func(ctx context.Context, _ []agentctx.AgentMessage, _ *agentctx.AgentContext, _ *LoopConfig) *llm.EventStream[AgentEvent, []agentctx.AgentMessage] {
		stream := llm.NewEventStream(func(e AgentEvent) bool { return e.Type == EventAgentEnd }, func(e AgentEvent) []agentctx.AgentMessage { return e.Messages })
		go func() {
			<-ctx.Done()
			stream.Push(NewAgentEndEvent(nil))
		}()
		return stream
	}
	if err := a.PromptTurn("check", "external-1", "user"); err != nil {
		t.Fatal(err)
	}
	if a.CancelTurn("external-2") {
		t.Fatal("cancelled a different turn")
	}
	if !a.CancelTurn("external-1") {
		t.Fatal("failed to cancel the active turn")
	}
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case event := <-a.Events():
			if event.Type == EventAgentEnd {
				if event.TurnID != "external-1" || event.TurnOrigin != "user" {
					t.Fatalf("completion lost identity: %+v", event)
				}
				return
			}
		case <-timer.C:
			t.Fatal("cancelled turn did not finish")
		}
	}
}

func TestManagedTurnEndSurvivesSaturatedEvents(t *testing.T) {
	a := NewAgent(llm.Model{}, "test", "test")
	defer a.Shutdown()
	for i := 0; i < cap(a.eventChan); i++ {
		a.eventChan <- AgentEvent{Type: EventTextDelta}
	}
	a.runLoopFn = func(_ context.Context, _ []agentctx.AgentMessage, _ *agentctx.AgentContext, _ *LoopConfig) *llm.EventStream[AgentEvent, []agentctx.AgentMessage] {
		stream := llm.NewEventStream(func(e AgentEvent) bool { return e.Type == EventAgentEnd }, func(e AgentEvent) []agentctx.AgentMessage { return e.Messages })
		stream.Push(NewAgentEndEvent(nil))
		return stream
	}
	if err := a.PromptTurn("check", "saturated", "user"); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { a.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Wait blocked on a full event channel")
	}
	for i := 0; i < cap(a.eventChan); i++ {
		if event := <-a.Events(); event.Type != EventTextDelta {
			t.Fatalf("unexpected buffered event: %+v", event)
		}
	}
	select {
	case event := <-a.Events():
		if event.Type != EventAgentEnd || event.TurnID != "saturated" || event.TurnOrigin != "user" {
			t.Fatalf("unexpected completion: %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("managed completion lost when event channel was full")
	}
}

func TestManagedTurnEndDeliveryStopsOnShutdown(t *testing.T) {
	a := NewAgent(llm.Model{}, "test", "test")
	for i := 0; i < cap(a.eventChan); i++ {
		a.eventChan <- AgentEvent{Type: EventTextDelta}
	}
	a.runLoopFn = func(_ context.Context, _ []agentctx.AgentMessage, _ *agentctx.AgentContext, _ *LoopConfig) *llm.EventStream[AgentEvent, []agentctx.AgentMessage] {
		stream := llm.NewEventStream(func(e AgentEvent) bool { return e.Type == EventAgentEnd }, func(e AgentEvent) []agentctx.AgentMessage { return e.Messages })
		stream.Push(NewAgentEndEvent(nil))
		return stream
	}
	if err := a.PromptTurn("check", "shutdown", "user"); err != nil {
		t.Fatal(err)
	}
	a.Wait()
	done := make(chan struct{})
	go func() { a.Shutdown(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Shutdown blocked on a full event channel")
	}
}

func TestEventQueuePreservesOrderAfterSaturation(t *testing.T) {
	a := NewAgent(llm.Model{}, "test", "test")
	defer a.Shutdown()
	for i := 0; i < cap(a.eventChan); i++ {
		a.emitEvent(AgentEvent{Type: EventTextDelta})
	}
	a.emitEvent(AgentEvent{Type: EventAgentEnd, TurnID: "one"})
	a.emitEvent(AgentEvent{Type: EventAgentEnd, TurnID: "two"})
	for i := 0; i < cap(a.eventChan); i++ {
		if e := <-a.Events(); e.Type != EventTextDelta {
			t.Fatalf("event %d: %+v", i, e)
		}
	}
	for _, id := range []string{"one", "two"} {
		select {
		case e := <-a.Events():
			if e.TurnID != id {
				t.Fatalf("got %+v, want %s", e, id)
			}
		case <-time.After(time.Second):
			t.Fatalf("missing %s", id)
		}
	}
}

func TestFlushEventsWaitsForQueuedDelivery(t *testing.T) {
	a := NewAgent(llm.Model{}, "test", "test")
	defer a.Shutdown()
	for i := 0; i < cap(a.eventChan); i++ {
		a.emitEvent(AgentEvent{Type: EventTextDelta})
	}
	a.emitEvent(AgentEvent{Type: EventAgentEnd, TurnID: "queued"})
	flushed := a.FlushEvents()
	select {
	case <-flushed:
		t.Fatal("flush completed before queued event delivery")
	default:
	}
	<-a.Events()
	select {
	case <-flushed:
	case <-time.After(time.Second):
		t.Fatal("flush did not complete")
	}
	for i := 1; i < cap(a.eventChan); i++ {
		<-a.Events()
	}
	if e := <-a.Events(); e.TurnID != "queued" {
		t.Fatalf("unexpected event: %+v", e)
	}
}

func TestFlushEventsUnblocksOnShutdown(t *testing.T) {
	a := NewAgent(llm.Model{}, "test", "test")
	for i := 0; i < cap(a.eventChan)+1; i++ {
		a.emitEvent(AgentEvent{Type: EventTextDelta})
	}
	done := a.FlushEvents()
	a.Shutdown()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("flush blocked after shutdown")
	}
}

func TestEventDataOverflowDropsAndPreservesTerminal(t *testing.T) {
	a := NewAgent(llm.Model{}, "test", "test")
	defer a.Shutdown()
	for i := 0; i < 10000; i++ {
		a.emitEvent(AgentEvent{Type: EventTextDelta})
	}
	a.emitEvent(AgentEvent{Type: EventAgentEnd, TurnID: "terminal"})
	a.eventMu.Lock()
	n := len(a.eventQueue)
	a.eventMu.Unlock()
	if n > 257 {
		t.Fatalf("data backlog unbounded: %d", n)
	}
	for i := 0; i < 10000; i++ {
		select {
		case e := <-a.Events():
			if e.TurnID == "terminal" {
				return
			}
		case <-time.After(time.Second):
			t.Fatal("terminal event not delivered")
		}
	}
	t.Fatal("terminal event not found")
}

func TestShutdownClearsEventBacklogAndJoinsDelivery(t *testing.T) {
	a := NewAgent(llm.Model{}, "test", "test")
	for i := 0; i < cap(a.eventChan)+10; i++ {
		a.emitEvent(AgentEvent{Type: EventTextDelta})
	}
	flushed := a.FlushEvents()
	a.Shutdown()
	a.eventMu.Lock()
	n, running := len(a.eventQueue), a.eventRunning
	a.eventMu.Unlock()
	if n != 0 || running {
		t.Fatalf("backlog=%d running=%v after shutdown", n, running)
	}
	select {
	case <-flushed:
	default:
		t.Fatal("shutdown did not release barrier")
	}
}

func TestConcurrentShutdownLeavesNoDelivery(t *testing.T) {
	a := NewAgent(llm.Model{}, "test", "test")
	for i := 0; i < cap(a.eventChan)+20; i++ {
		a.emitEvent(AgentEvent{Type: EventTextDelta})
	}
	done := make(chan struct{}, 2)
	for i := 0; i < 2; i++ {
		go func() { a.Shutdown(); done <- struct{}{} }()
	}
	for i := 0; i < 2; i++ {
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("shutdown blocked")
		}
	}
	select {
	case e := <-a.Events():
		t.Fatalf("event retained after shutdown: %+v", e)
	default:
	}
}
