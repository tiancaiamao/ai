package app

import (
	"crypto/rand"
	"fmt"
	"log/slog"
	"strings"

	"github.com/tiancaiamao/ai/pkg/agent"
	"github.com/tiancaiamao/ai/pkg/skill"
)

// SetTaskWakeBinding enables reconciliation only after the active protocol
// sink has finished binding or replaying a session. Shutdown unbinds first.
func (app *App) SetTaskWakeBinding(bound bool) {
	app.managedMu.Lock()
	defer app.managedMu.Unlock()
	app.wakesBound = bound
}

func (app *App) finishManagedTurn(event agent.AgentEvent) {
	app.managedMu.Lock()
	defer app.managedMu.Unlock()
	if event.TurnID == "" || app.managedTurnID != event.TurnID {
		return
	}
	app.managedTurnID = ""
	if event.TurnOrigin == "task_wake" && event.IsError {
		app.wakesPaused = true
	}
}

// lockManagedIdle guards session changes against admission of new wakes. Call
// this before reading the current session or altering the agent context.
func (app *App) lockManagedIdle() (func(), error) {
	if !managedBashDogfood {
		return func() {}, nil
	}
	app.managedMu.Lock()
	if app.managedTurnID != "" {
		app.managedMu.Unlock()
		return nil, agent.ErrAgentBusy
	}
	return app.managedMu.Unlock, nil
}

func (app *App) reconcileTasks() {
	if !app.idleCompactMu.TryLock() {
		return
	}
	defer app.idleCompactMu.Unlock()
	if !app.managedMu.TryLock() {
		return
	}
	defer app.managedMu.Unlock()
	if !app.wakesBound || app.wakesPaused || app.managedTurnID != "" {
		return
	}
	sess := app.Session()
	if sess == nil {
		return
	}
	release, err := sess.LockTurn()
	if err != nil {
		return
	}
	ready, err := sess.TaskCompletions()
	release()
	if err != nil {
		slog.Warn("Cannot reconcile task completions", "error", err)
		return
	}
	if len(ready) == 0 {
		return
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		slog.Warn("Cannot allocate task wake identity", "error", err)
		return
	}
	app.cancelIdleCompaction()
	if err := app.admitManagedTurn("", fmt.Sprintf("%x", id), "task_wake"); err != nil {
		slog.Warn("Cannot admit task wake", "error", err)
	}
}

func (app *App) admitManagedTurn(message, id, origin string) error {
	if app.managedTurnID != "" {
		return agent.ErrAgentBusy
	}
	if err := app.ag.PromptTurn(message, id, origin); err != nil {
		return err
	}
	app.managedTurnID = id
	return nil
}

func (app *App) handleManagedPrompt(message string, raw bool, id string) (any, error) {
	message = strings.TrimSpace(message)
	if message == "" {
		return nil, fmt.Errorf("empty prompt message")
	}
	app.cancelIdleCompaction()
	app.idleCompactMu.Lock()
	defer app.idleCompactMu.Unlock()
	app.managedMu.Lock()
	defer app.managedMu.Unlock()
	if app.managedTurnID != "" {
		return nil, agent.ErrAgentBusy
	}
	if !raw && skill.IsSkillCommand(message) {
		message = app.expandSkillCommands(message)
	}
	if err := app.admitManagedTurn(message, id, "user"); err != nil {
		return nil, err
	}
	app.wakesPaused = false
	return nil, nil
}
