package app

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/tiancaiamao/ai/pkg/compact"
	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/session"
	traceevent "github.com/tiancaiamao/ai/pkg/traceevent"
)

// runSessionUpdater records the active session in the parent run's run.json.
// It is injected by the serve entrypoint (subcommand/run) via
// SetRunSessionUpdater, because pkg/app cannot import subcommand/run/tui
// directly (import cycle through the TUI renderer).
var runSessionUpdater func(baseDir, runID, sessionID string) error

// --- Session management handlers --@

func (app *App) setSession(newSess *session.Session, newID, newName string) {
	// Switch the session ID before building anything session-scoped:
	// createBaseContext keys the frozen agent-context prefix on it, and
	// restores the session's workdir from its metadata.
	app.stateMu.Lock()
	app.sess = newSess
	app.sessionID = newID
	app.sessionName = newName
	app.stateMu.Unlock()

	// Build the base context first: it fixes this session's agent-context
	// prefix, which the compactor copies at construction. Building the
	// compactor first would leave it holding the previous session's prefix,
	// so compaction asks would miss the prefix cache on every request.
	app.setAgentContext(app.createBaseContext())

	// Rebuild compactor with the new session directory so that
	// archive files are written to the correct session dir.
	app.compactor = compact.NewCompactor(app.compactorConfig, app.model, app.apiKey, app.systemPrompt, app.model.ContextWindow, newSess.GetDir())
	app.compactor.SetRunID(app.runID)
	app.compactor.SetSessionID(newID)
	app.compactor.SetAgentContextPrefix(app.agentContextPrefix)
	app.compactor.SetThinkingLevel(app.currentThinkingLevel)
	app.sessionComp.Update(app.compactor)

	// Update trace handler to use the new session ID.
	if handler := traceevent.GetHandler(); handler != nil {
		if fh, ok := handler.(*traceevent.FileHandler); ok {
			fh.SetSessionID(newID)
			app.traceOutputPath = fh.TraceFilePath("")
		}
	}

	// Keep run.json in sync with the active session so run-id addressing
	// (e.g. `ai history --id <run>`) follows /resume-style switches.
	app.updateRunSession(newID)
}

// updateRunSession records the active session in the run's run.json.
// Best-effort: failures are logged and never affect the session switch.
// No-op when the app runs without a parent serve run (empty run ID) or when
// no updater has been registered (non-serve entrypoints).
func (app *App) updateRunSession(sessionID string) {
	if app.runID == "" || runSessionUpdater == nil {
		return
	}
	if err := runSessionUpdater("", app.runID, sessionID); err != nil {
		slog.Warn("failed to update run session",
			"run", app.runID, "session", sessionID, "error", err)
	}
}

// SetRunSessionUpdater registers the function used to record the active
// session in the parent run's run.json. Called by the serve entrypoint,
// which owns the run registry (pkg/app cannot import it without an import
// cycle).
func SetRunSessionUpdater(f func(baseDir, runID, sessionID string) error) {
	runSessionUpdater = f
}

func (app *App) handleNewSession(args string) (any, error) {
	unlock, err := app.lockManagedIdle()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if current := app.Session(); current != nil {
		release, err := current.LockTurn()
		if err != nil {
			return nil, err
		}
		defer release()
	}

	var name, title string
	var jsonData struct {
		Name  string `json:"name"`
		Title string `json:"title"`
	}
	if app.parseJSONArgs(args, &jsonData) {
		name, title = jsonData.Name, jsonData.Title
	} else {
		parts := strings.SplitN(args, " ", 2)
		name = strings.TrimSpace(parts[0])
		if len(parts) > 1 {
			title = strings.TrimSpace(parts[1])
		}
	}
	slog.Info("Received new_session", "name", name, "title", title)
	if strings.TrimSpace(name) == "" {
		name = time.Now().Format("20060102-150405")
	}
	if strings.TrimSpace(title) == "" {
		title = name
	}
	newSess, err := app.sessionMgr.CreateSession(name, title)
	if err != nil {
		return nil, err
	}

	newSessionID := newSess.GetID()

	if err := app.sessionMgr.SetCurrent(newSessionID); err != nil {
		return nil, err
	}
	if err := app.sessionMgr.SaveCurrent(); err != nil {
		slog.Info("Failed to update session metadata:", "value", err)
	}

	app.setSession(newSess, newSessionID, name)

	slog.Info("Created new session", "name", name, "id", newSessionID)

	return map[string]any{"sessionId": newSessionID, "cancelled": false}, nil
}

func (app *App) handleResume(args string) (any, error) {
	arg := strings.TrimSpace(args)
	if arg == "" {
		sessions, err := app.sessionMgr.ListSessions()
		if err != nil {
			return nil, fmt.Errorf("failed to list sessions: %w", err)
		}
		return map[string]any{"sessions": sessions}, nil
	}

	unlock, err := app.lockManagedIdle()
	if err != nil {
		return nil, err
	}
	defer unlock()
	app.stateMu.Lock()
	streaming := app.isStreaming
	app.stateMu.Unlock()
	if streaming {
		return nil, fmt.Errorf("agent is busy; /resume rejected")
	}

	var targetID string
	sessions, err := app.sessionMgr.ListSessions()
	if err != nil {
		return nil, fmt.Errorf("failed to list sessions: %w", err)
	}

	if idx, err := strconv.Atoi(arg); err == nil {
		if idx < 0 || idx >= len(sessions) {
			return nil, fmt.Errorf("session index %d out of range (0-%d)", idx, len(sessions)-1)
		}
		targetID = sessions[idx].ID
	} else {
		for _, s := range sessions {
			if s.ID == arg {
				targetID = s.ID
				break
			}
		}
		if targetID == "" {
			for _, s := range sessions {
				if s.Name == arg {
					targetID = s.ID
					break
				}
			}
		}
		if targetID == "" {
			return nil, fmt.Errorf("session not found: %s", arg)
		}
	}

	newSess, err := app.sessionMgr.GetSession(targetID)
	if err != nil {
		return nil, fmt.Errorf("failed to load session %s: %w", targetID, err)
	}

	if err := newSess.RecoverToolBatch(); err != nil {
		return nil, err
	}
	if err := app.sessionMgr.SetCurrent(targetID); err != nil {
		return nil, err
	}
	if err := app.sessionMgr.SaveCurrent(); err != nil {
		slog.Info("Failed to update session metadata:", "value", err)
	}

	newSessionName := resolveSessionName(app.sessionMgr, targetID)
	app.setSession(newSess, targetID, newSessionName)

	slog.Info("Switched to session", "id", targetID, "name", newSessionName)

	return map[string]any{"sessionId": targetID, "sessionName": newSessionName}, nil
}

func (app *App) handleRewind(args string) (any, error) {
	unlock, err := app.lockManagedIdle()
	if err != nil {
		return nil, err
	}
	defer unlock()
	var jsonData struct {
		EntryID string `json:"entryId"`
	}
	entryID := strings.TrimSpace(args)
	if app.parseJSONArgs(args, &jsonData) && jsonData.EntryID != "" {
		entryID = jsonData.EntryID
	}

	if entryID == "" {
		return nil, fmt.Errorf("usage: /rewind <index|entryId|root>  (use /messages to see indices)")
	}

	slog.Info("Received rewind", "entryId", entryID)
	app.stateMu.Lock()
	streaming := app.isStreaming
	app.stateMu.Unlock()
	if streaming {
		return nil, fmt.Errorf("agent is busy")
	}

	// Lazy loading may not have all entries in byID (e.g., pre-compaction).
	// Ensure the full session is loaded before resolving indices.
	if entryID != "root" {
		if err := app.sess.EnsureFullyLoaded(); err != nil {
			return nil, err
		}
	}

	// Resolve index-based reference (e.g. "/rewind 5" → message at index 5 in
	// /messages). An exact entry id wins over the index reading: entry ids are
	// 8 hex characters, so roughly 2% of them are all digits.
	if entryID != "root" {
		if _, ok := app.sess.GetEntry(entryID); !ok {
			if resolved, ok := resolveMessageIndex(app.ag, app.sess, entryID); ok {
				entryID = resolved
			}
		}
	}

	if entryID == "root" {
		app.sess.ResetLeaf()
	} else {
		if err := app.sess.Branch(entryID); err != nil {
			return nil, err
		}
	}

	app.setAgentContext(app.createBaseContext())

	if err := app.sessionMgr.SaveCurrent(); err != nil {
		slog.Info("Failed to update session metadata:", "value", err)
	}
	return map[string]any{"switched": true, "entryId": entryID}, nil
}

// messageIndexResolver provides the messages needed for index resolution.
type messageIndexResolver interface {
	GetMessages() []agentctx.AgentMessage
}

// resolveMessageIndex maps a numeric string (from /messages index) to the corresponding
// session entry ID. Uses the agent's message list (same source as /messages) so indices
// are consistent regardless of compaction or resume state.
func resolveMessageIndex(ag messageIndexResolver, sess *session.Session, arg string) (string, bool) {
	idx, err := strconv.Atoi(arg)
	if err != nil {
		return "", false // not a number — caller should treat as entryId string
	}
	messages := ag.GetMessages()
	if idx < 0 || idx >= len(messages) {
		return "", false
	}
	msg := messages[idx]
	// If the message has an entryId (from buildSessionContext), use it directly.
	if msg.EntryID != "" {
		return msg.EntryID, true
	}
	// Fallback: search session entries for a matching message by timestamp.
	// This handles cases where the agent loaded messages from a checkpoint
	// that doesn't carry entry IDs.
	branch := sess.GetBranch("")
	for _, entry := range branch {
		if entry.Type != session.EntryTypeMessage || entry.Message == nil {
			continue
		}
		if entry.Message.Role == msg.Role && entry.Message.Timestamp == msg.Timestamp && msg.Timestamp != 0 {
			return entry.ID, true
		}
	}
	return "", false
}

func (app *App) handleFork(args string) (any, error) {
	unlock, err := app.lockManagedIdle()
	if err != nil {
		return nil, err
	}
	defer unlock()
	var jsonData struct {
		EntryID string `json:"entryId"`
	}
	entryID := strings.TrimSpace(args)
	if app.parseJSONArgs(args, &jsonData) && jsonData.EntryID != "" {
		entryID = jsonData.EntryID
	}

	if entryID == "" {
		return nil, fmt.Errorf("usage: /fork <index|entryId>  (use /messages to see indices)")
	}

	// Lazy loading may not have all entries in byID (e.g., pre-compaction).
	// Ensure the full session is loaded before resolving indices.
	if err := app.sess.EnsureFullyLoaded(); err != nil {
		return nil, err
	}

	// Resolve the target. An exact entry id wins over the /messages index
	// reading: entry ids are 8 hex characters, so roughly 2% of them are all
	// digits and would otherwise be rejected as an out-of-range index.
	target := entryID
	if _, ok := app.sess.GetEntry(target); !ok {
		if resolved, ok := resolveMessageIndex(app.ag, app.sess, target); ok {
			entryID = resolved
		} else if idx, err := strconv.Atoi(target); err == nil {
			// A numeric target is an index into /messages, which lists
			// ag.GetMessages() in order. Failing to resolve it means there is
			// no session entry to branch from.
			if n := len(app.ag.GetMessages()); idx < 0 || idx >= n {
				return nil, fmt.Errorf("index %d out of range: session has %d messages", idx, n)
			}
			return nil, fmt.Errorf("index %d has no session entry (compacted summary or unsaved message); pick another index or pass an entryId", idx)
		}
	}

	entry, ok := app.sess.GetEntry(entryID)
	if !ok {
		return nil, fmt.Errorf("entryId %s not found in session", target)
	}

	if entry.Type != session.EntryTypeMessage || entry.Message == nil {
		return nil, fmt.Errorf("entryId %s is not a message; /fork needs a user message", target)
	}
	if entry.Message.Role != "user" {
		return nil, fmt.Errorf("%s is not a user message (role: %s); /fork needs a user message (see /messages)", describeTarget(target, entryID), entry.Message.Role)
	}

	text := entry.Message.ExtractText()
	name := fmt.Sprintf("fork-%s", time.Now().Format("20060102-150405"))
	title := "Forked Session"
	newSess, err := app.sessionMgr.ForkSessionFrom(app.sess, entry.ParentID, name, title)
	if err != nil {
		return nil, err
	}

	newSessionID := newSess.GetID()

	if err := app.sessionMgr.SetCurrent(newSessionID); err != nil {
		return nil, err
	}
	if err := app.sessionMgr.SaveCurrent(); err != nil {
		slog.Info("Failed to update session metadata:", "value", err)
	}

	app.setSession(newSess, newSessionID, name)

	slog.Info("Forked to new session", "name", name, "id", newSessionID)
	return &ForkResult{Cancelled: false, Text: text, SessionID: newSessionID, SessionName: name}, nil
}

// describeTarget names the user-supplied fork target together with the entry id
// it resolved to, so "invalid target" errors stay traceable to what was typed.
func describeTarget(target, entryID string) string {
	if target == entryID {
		return fmt.Sprintf("entryId %s", target)
	}
	return fmt.Sprintf("index %s (entryId %s)", target, entryID)
}

func (app *App) handleSessionGetState() (any, error) {
	slog.Info("Received get_state")
	compactionState := compact.BuildCompactionState(app.compactorConfig, app.compactor)
	app.stateMu.Lock()
	currentSessionID := app.sessionID
	currentSessionName := app.sessionName
	streaming := app.isStreaming
	compacting := app.isCompacting
	thinkingLevel := app.currentThinkingLevel
	autoCompact := app.autoCompactionEnabled
	currentSteeringMode := app.steeringMode
	currentFollowUpMode := app.followUpMode
	modelInfo := app.currentModelInfo
	app.stateMu.Unlock()

	aiLogPath := app.getCurrentAILogPath()

	return &SessionState{
		Model:                 &modelInfo,
		ThinkingLevel:         thinkingLevel,
		IsStreaming:           streaming,
		IsCompacting:          compacting,
		SteeringMode:          currentSteeringMode,
		FollowUpMode:          currentFollowUpMode,
		SessionFile:           app.sess.GetPath(),
		SessionID:             currentSessionID,
		SessionName:           currentSessionName,
		Role:                  app.role,
		AIPid:                 os.Getpid(),
		AILogPath:             aiLogPath,
		AIWorkingDir:          app.ws.GetCWD(),
		AIStartupPath:         app.ws.GetGitRoot(),
		AutoCompactionEnabled: autoCompact,
		MessageCount:          len(app.ag.GetMessages()),
		PendingMessageCount:   app.ag.GetPendingFollowUps(),
		Compaction:            compactionState,
	}, nil
}

func (app *App) handleGetForkMessages(args string) (any, error) {
	_ = args
	slog.Info("Received get_fork_messages")
	// Lazy loading may leave pre-compaction messages represented by synthetic
	// entries whose IDs are discarded by EnsureFullyLoaded. Load the full
	// session so every entryId handed to the client is stable and usable by
	// /fork and /rewind.
	if err := app.sess.EnsureFullyLoaded(); err != nil {
		return nil, err
	}
	forkMessages := app.sess.GetUserMessagesForForking()
	result := make([]ForkMessage, 0, len(forkMessages))
	for _, msg := range forkMessages {
		result = append(result, ForkMessage{
			EntryID: msg.EntryID,
			Text:    msg.Text,
		})
	}
	return map[string]any{"messages": result}, nil
}

func (app *App) handleGetTree(args string) (any, error) {
	_ = args
	slog.Info("Received get_tree")
	// Lazy loading may leave pre-compaction messages represented by synthetic
	// entries whose IDs are discarded by EnsureFullyLoaded. Load the full
	// session so every entryId handed to the client is stable and usable by
	// /fork and /rewind.
	if err := app.sess.EnsureFullyLoaded(); err != nil {
		return nil, err
	}
	entries := app.sess.GetEntries()
	tree := buildTreeEntries(entries, app.sess.GetLeafID())
	return map[string]any{"entries": tree}, nil
}

// registerSessionHandlers registers session-related slash commands.
func (app *App) registerSessionHandlers() {
	app.commands.Register("new", "Create a new session and switch to it", func(args string) (any, error) {
		return app.handleNewSession(args)
	})

	app.commands.Register("session", "Get the current agent state (model, session, streaming status)", func(args string) (any, error) {
		return app.handleSessionGetState()
	})

	app.commands.Register("rewind", "Resume generation on a specific branch", func(args string) (any, error) {
		return app.handleRewind(args)
	})

	app.commands.Register("fork", "Fork the conversation at a specific entry point", func(args string) (any, error) {
		return app.handleFork(args)
	})

	app.commands.Register("resume", "List sessions or resume a session by ID/name", func(args string) (any, error) {
		return app.handleResume(args)
	})

	app.commands.RegisterHidden("get_fork_messages", "Get messages for a fork point (internal)", func(args string) (any, error) {
		return app.handleGetForkMessages(args)
	})

	app.commands.RegisterHidden("get_tree", "Get the conversation tree structure (internal)", func(args string) (any, error) {
		return app.handleGetTree(args)
	})
}
