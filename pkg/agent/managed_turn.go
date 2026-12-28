package agent

import (
	"context"
	"errors"

	traceevent "github.com/tiancaiamao/ai/pkg/traceevent"
)

type correlatedTurn struct {
	id, origin string
	cancel     context.CancelFunc
	end        AgentEvent
}

// PromptTurn immediately admits a uniquely identified outer turn or returns
// ErrAgentBusy. Unlike Steer, it never interrupts existing work.
func (a *Agent) PromptTurn(message, id, origin string) error {
	if id == "" || (origin != "user" && origin != "task_wake") {
		return errors.New("invalid turn identity")
	}
	a.turnMu.Lock()
	defer a.turnMu.Unlock()
	select {
	case a.mu <- struct{}{}:
	default:
		return ErrAgentBusy
	}
	ctx, cancel := context.WithCancel(context.Background())
	turn := &correlatedTurn{id: id, origin: origin, cancel: cancel}
	a.activeTurn = turn
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.processTurn(traceevent.WithTraceBuf(ctx, a.traceBuf), message, turn)
		a.turnMu.Lock()
		defer a.turnMu.Unlock()
		end := turn.end
		if end.Type == "" {
			end = NewAgentEndEvent(nil)
			end.TurnID, end.TurnOrigin = turn.id, turn.origin
		}
		if ctx.Err() != nil {
			end.IsError = true
		}
		cancel()
		a.activeTurn = nil
		<-a.mu
		a.emitEvent(end)
	}()
	return nil
}

// AbortTaskWake cancels an autonomous turn without interrupting a user prompt.
func (a *Agent) AbortTaskWake() {
	a.turnMu.Lock()
	defer a.turnMu.Unlock()
	if turn := a.activeTurn; turn != nil && turn.origin == "task_wake" {
		turn.cancel()
	}
}

// CancelTurn cancels only the matching external turn.
func (a *Agent) CancelTurn(id string) bool {
	a.turnMu.Lock()
	defer a.turnMu.Unlock()
	turn := a.activeTurn
	if turn == nil || turn.origin != "user" || turn.id != id {
		return false
	}
	turn.cancel()
	return true
}
