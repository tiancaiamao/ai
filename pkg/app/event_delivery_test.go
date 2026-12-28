package app

import (
	"testing"
	"time"

	"github.com/tiancaiamao/ai/pkg/agent"
	"github.com/tiancaiamao/ai/pkg/llm"
)

func TestEmitterShutdownDrainsQueuedEvents(t *testing.T) {
	ag := agent.NewAgent(llm.Model{}, "test", "test")
	defer ag.Shutdown()
	app := &App{ag: ag}
	entered, release := make(chan struct{}), make(chan struct{})
	count := 0
	stop, done := app.initEventEmitter(func(e agent.AgentEvent) {
		count++
		if count == 1 {
			close(entered)
			<-release
			ag.Wait()
		}
	})
	ag.Abort()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("callback not entered")
	}
	for i := 0; i < 200; i++ {
		ag.Abort()
	}
	close(stop)
	close(release)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("emitter shutdown blocked")
	}
	if count != 201 {
		t.Fatalf("delivered %d events, want 201", count)
	}
}
