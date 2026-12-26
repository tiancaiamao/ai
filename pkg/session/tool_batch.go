package session

import (
	"fmt"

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
			result := agentctx.NewToolResultMessage(call.ID, call.Name, []agentctx.ContentBlock{
				agentctx.TextContent{Type: "text", Text: "Tool execution was interrupted; its outcome is unknown. Do not automatically retry this call."},
			}, true)
			if _, err := s.appendMessageLocked(result); err != nil {
				return fmt.Errorf("recover tool call %s: %w", call.ID, err)
			}
			paired[call.ID] = true
		}
		return nil
	}
	return nil
}
