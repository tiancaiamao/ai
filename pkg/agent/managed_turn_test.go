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
