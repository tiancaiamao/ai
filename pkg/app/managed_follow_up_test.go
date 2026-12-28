package app

import (
	"github.com/tiancaiamao/ai/pkg/agent"
	"github.com/tiancaiamao/ai/pkg/llm"
	"testing"
)

func TestManagedSlashFollowUpNotAcknowledged(t *testing.T) {
	ag := agent.NewAgent(llm.Model{ID: "fake"}, "test", "test")
	defer ag.Shutdown()
	app := &App{ag: ag, isStreaming: true, followUpMode: "one-at-a-time", managedTurnID: "active"}
	if _, err := app.handleFollowUpSlash("next"); err == nil {
		t.Fatal("managed follow-up falsely acknowledged")
	}
	if ag.GetPendingFollowUps() != 0 {
		t.Fatal("managed follow-up queued in unconsumed legacy queue")
	}
}
