package app

import (
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/tiancaiamao/ai/pkg/skill"
)

// --- Help and miscellaneous handlers ---

func (app *App) handleSteerSlash(args string) (any, error) {
	message := strings.TrimSpace(args)
	if message == "" {
		return nil, fmt.Errorf("usage: /steer <message>")
	}

	slog.Info("Received steer slash command", "value", message)

	expandedMessage := app.expandSkillCommands(message)
	if skill.IsSkillCommand(message) {
		slog.Info("Expanded skill command in steer", "original", message, "skill", skill.ExtractSkillName(message))
	}

	app.stateMu.Lock()
	mode := app.steeringMode
	pending := app.pendingSteer
	app.stateMu.Unlock()

	if mode == "one-at-a-time" && pending {
		return nil, fmt.Errorf("steer already pending")
	}

	app.stateMu.Lock()
	app.pendingSteer = true
	app.stateMu.Unlock()
	app.ag.Steer(expandedMessage)
	return map[string]any{"status": "steered"}, nil
}

func (app *App) handleFollowUpSlash(args string) (any, error) {
	message := strings.TrimSpace(args)
	if message == "" {
		return nil, fmt.Errorf("usage: /follow-up <message>")
	}

	slog.Info("Received follow-up command")
	app.managedMu.Lock()
	defer app.managedMu.Unlock()
	if app.managedTurnID != "" {
		return nil, fmt.Errorf("follow-up is unavailable during a managed turn; send a prompt with streamingBehavior followUp")
	}
	app.stateMu.Lock()
	streaming := app.isStreaming
	mode := app.followUpMode
	app.stateMu.Unlock()

	if !streaming {
		return nil, fmt.Errorf("agent is not busy")
	}

	if mode != "one-at-a-time" && mode != "queue" {
		return nil, fmt.Errorf("follow-up mode is '%s', not enabled", mode)
	}

	if mode == "one-at-a-time" && app.ag.GetPendingFollowUps() > 0 {
		return nil, fmt.Errorf("follow-up queue already has a pending message")
	}

	expandedMessage := app.expandSkillCommands(message)
	return nil, app.ag.FollowUp(expandedMessage)
}

func (app *App) handleAbortSlash(args string) (any, error) {
	_ = args
	slog.Info("Received abort command")
	app.managedMu.Lock()
	defer app.managedMu.Unlock()
	app.wakesPaused = true
	app.stateMu.Lock()
	streaming := app.isStreaming
	app.stateMu.Unlock()
	if app.managedTurnID == "" && !streaming {
		return nil, fmt.Errorf("agent is not streaming")
	}

	app.ag.Abort()
	return map[string]any{"status": "aborting"}, nil
}

// registerHelpHandlers registers help and miscellaneous slash commands.
func (app *App) registerHelpHandlers() {
	// /help
	app.commands.Register("help", "Show available slash commands", func(args string) (any, error) {
		_ = args
		commands := app.commands.ListCommands()
		return map[string]any{"commands": commands}, nil
	})

	// /skills
	app.commands.Register("skills", "List available skills", func(args string) (any, error) {
		_ = args
		slog.Info("Received skills")
		return map[string]any{"commands": app.skillCommands}, nil
	})

	// /quit
	app.commands.Register("quit", "Exit the application", func(args string) (any, error) {
		_ = args
		slog.Info("Received quit command, exiting application")
		os.Exit(0)
		return nil, nil
	})

	// /steer
	app.commands.Register("steer", "Inject mid-conversation guidance", func(args string) (any, error) {
		return app.handleSteerSlash(args)
	})

	// /abort
	app.commands.Register("abort", "Abort the current agent execution", func(args string) (any, error) {
		return app.handleAbortSlash(args)
	})

	// /follow-up
	app.commands.Register("follow-up", "Add a follow-up message when agent is busy", func(args string) (any, error) {
		return app.handleFollowUpSlash(args)
	})
}
