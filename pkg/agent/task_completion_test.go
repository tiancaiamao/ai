package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/llm"
	"github.com/tiancaiamao/ai/pkg/session"
	"github.com/tiancaiamao/ai/pkg/tasks"
)

type completionTestJournal struct {
	*session.Session
	result tasks.Result
	acked  bool
}

func (j *completionTestJournal) TaskCompletions() ([]tasks.Result, error) {
	if j.acked {
		return nil, nil
	}
	return []tasks.Result{j.result}, nil
}

func (j *completionTestJournal) AcknowledgeTaskCompletions(ids []string, input, response string) error {
	if len(ids) != 1 || ids[0] != j.result.ID || input == "" || response == "" {
		return errors.New("missing receipt reference")
	}
	j.acked = true
	return nil
}

func TestModelAcknowledgesTaskAfterDurableSuccessfulResponse(t *testing.T) {
	orig := streamAssistantResponseFn
	t.Cleanup(func() { streamAssistantResponseFn = orig })
	j := &completionTestJournal{Session: session.NewSession(t.TempDir()), result: tasks.Result{ID: strings.Repeat("d", 32), Status: tasks.Exited}}
	fail := true
	streamAssistantResponseFn = func(_ context.Context, ctx *agentctx.AgentContext, _ *LoopConfig, _ *llm.EventStream[AgentEvent, []agentctx.AgentMessage]) (*agentctx.AgentMessage, error) {
		last := ctx.RecentMessages[len(ctx.RecentMessages)-1]
		if !strings.Contains(last.ExtractText(), tasks.CompletionEventID(j.result.ID)) || j.acked {
			return nil, errors.New("notification was not shown before acknowledgement")
		}
		if fail {
			return nil, errors.New("provider unavailable")
		}
		msg := agentctx.NewAssistantMessage()
		msg.StopReason = "stop"
		msg.Content = []agentctx.ContentBlock{agentctx.TextContent{Type: "text", Text: "received"}}
		return &msg, nil
	}
	cfg := &LoopConfig{GetSessionJournal: func() SessionJournal { return j }, TaskCompletions: true}
	ctx := agentctx.NewAgentContext("system")
	for _, broken := range []bool{true, false} {
		fail = broken
		stream := RunLoop(context.Background(), []agentctx.AgentMessage{agentctx.NewUserMessage("continue")}, ctx, cfg)
		for item := range stream.Iterator(context.Background()) {
			if item.Done {
				break
			}
		}
		if j.acked == broken {
			t.Fatalf("acknowledged=%v, provider failure=%v", j.acked, broken)
		}
	}
}
