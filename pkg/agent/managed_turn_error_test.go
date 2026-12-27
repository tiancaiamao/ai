package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/llm"
)

func TestManagedTurnToolFailureDoesNotFailPrompt(t *testing.T) {
	for _, tc := range []struct {
		name      string
		events    []AgentEvent
		wantError bool
	}{
		{name: "handled tool error", events: []AgentEvent{NewToolExecutionEndEvent("call", "task_wait", nil, true), NewTurnEndEvent(&agentctx.AgentMessage{StopReason: "stop"}, nil)}},
		{name: "prompt error", events: []AgentEvent{NewErrorEvent(errors.New("model failed"))}, wantError: true},
		{name: "failed turn", events: []AgentEvent{NewTurnEndEvent(&agentctx.AgentMessage{StopReason: "error"}, nil)}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := NewAgent(llm.Model{}, "test", "test")
			defer a.Shutdown()
			a.runLoopFn = func(_ context.Context, _ []agentctx.AgentMessage, _ *agentctx.AgentContext, _ *LoopConfig) *llm.EventStream[AgentEvent, []agentctx.AgentMessage] {
				stream := llm.NewEventStream(func(e AgentEvent) bool { return e.Type == EventAgentEnd }, func(e AgentEvent) []agentctx.AgentMessage { return e.Messages })
				go func() {
					for _, event := range tc.events {
						stream.Push(event)
					}
					stream.Push(NewAgentEndEvent(nil))
				}()
				return stream
			}
			if err := a.PromptTurn("check", "turn-1", "user"); err != nil {
				t.Fatal(err)
			}
			timer := time.NewTimer(2 * time.Second)
			defer timer.Stop()
			for {
				select {
				case event := <-a.Events():
					if event.Type == EventAgentEnd {
						if event.IsError != tc.wantError {
							t.Fatalf("turn end IsError = %v, want %v: %+v", event.IsError, tc.wantError, event)
						}
						return
					}
				case <-timer.C:
					t.Fatal("turn did not finish")
				}
			}
		})
	}
}
