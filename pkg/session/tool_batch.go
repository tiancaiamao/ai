package session

import (
	"errors"
	"fmt"
	"os"

	"github.com/tiancaiamao/ai/pkg/tasks"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
)

// RecoverToolBatch pairs the last interrupted batch before activating an idle
// session. A missing result is not evidence that the worker did not run.
func (s *Session) RecoverToolBatch() error {
	_, release, err := s.BeginTurn()
	if err == nil {
		release()
	}
	return err
}

func (s *Session) recoverToolBatchLocked() error {
	messages := buildSessionContext(s.entries, s.leafID, s.byID, s.sessionDir)
	paired := make(map[string]bool)
	for i := len(messages) - 1; i >= 0; i-- {
		msg := messages[i]
		if msg.Role == "toolResult" {
			paired[msg.ToolCallID] = true
			continue
		}
		if msg.Role != "assistant" {
			return nil
		}
		for _, call := range msg.ExtractToolCalls() {
			if call.ID == "" || paired[call.ID] {
				continue
			}
			text := "Tool execution was interrupted; its outcome is unknown. Do not automatically retry this call."
			isError := true
			if call.Name == "bash" && s.persist && s.sessionDir != "" {
				registry := tasks.NewRegistry(s.sessionDir, "")
				found, err := registry.FindByCallID(call.ID)
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					return fmt.Errorf("find task for call %s: %w", call.ID, err)
				}
				if err == nil {
					route, result, err := registry.SelectRoute(found.ID, found.Status == tasks.Running)
					if err != nil {
						return fmt.Errorf("select task route for call %s: %w", call.ID, err)
					}
					switch {
					case route == tasks.HandedOff:
						text, isError = tasks.HandoffHeader(result)+result.Tail, false
					case result.Status == tasks.Exited:
						text = result.Tail
						if result.ExitCode == nil || *result.ExitCode != 0 {
							code := -1
							if result.ExitCode != nil {
								code = *result.ExitCode
							}
							text += fmt.Sprintf("\nCommand exited with error (exit code %d)", code)
							isError = true
						} else {
							isError = false
						}
					case result.Status == tasks.TimedOut || result.Status == tasks.Cancelled || result.Status == tasks.StartFailed:
						text = fmt.Sprintf("Managed task %s: %s. %s\n%s", result.ID, result.Status, result.Reason, result.Tail)
					default:
						text = fmt.Sprintf("Managed task %s: %s; outcome not confirmed. Do not retry. %s", result.ID, result.Status, result.Reason)
					}
				}
			}
			result := agentctx.NewToolResultMessage(call.ID, call.Name, []agentctx.ContentBlock{
				agentctx.TextContent{Type: "text", Text: text},
			}, isError)
			if _, err := s.appendMessageLocked(result); err != nil {
				return fmt.Errorf("recover tool call %s: %w", call.ID, err)
			}
			paired[call.ID] = true
		}
		return nil
	}
	return nil
}

// HasToolResult reports pairing evidence in the current model transcript.
// A false result after compaction does not prove that no pairing occurred.
func (s *Session) HasToolResult(callID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, msg := range buildSessionContext(s.entries, s.leafID, s.byID, s.sessionDir) {
		if msg.Role == "toolResult" && msg.ToolCallID == callID {
			return true
		}
	}
	return false
}
