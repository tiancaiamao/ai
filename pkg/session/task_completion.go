package session

import (
	"fmt"

	"github.com/tiancaiamao/ai/pkg/tasks"
)

// TaskCompletions returns unacknowledged terminal facts whose originating batch
// is completely paired on this branch. Compaction does not erase WAL evidence.
// A model turn must call it under the session turn lock before delivering it.
func (s *Session) TaskCompletions() ([]tasks.Result, error) {
	if !s.persist || s.sessionDir == "" {
		return nil, nil
	}
	ready, err := tasks.NewRegistry(s.sessionDir, "").HandedOffTerminal()
	if err != nil || len(ready) == 0 {
		return nil, err
	}
	if err := s.EnsureFullyLoaded(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	paired := make(map[string]bool)
	batch := make(map[string]bool)
	var calls []string
	for _, entry := range s.getBranchLocked("") {
		msg := entry.Message
		if msg == nil {
			continue
		}
		switch msg.Role {
		case "assistant":
			clear(batch)
			calls = calls[:0]
			for _, c := range msg.ExtractToolCalls() {
				batch[c.ID] = false
				calls = append(calls, c.ID)
			}
		case "toolResult":
			if seen, ok := batch[msg.ToolCallID]; ok && !seen {
				batch[msg.ToolCallID] = true
				for _, id := range calls {
					if !batch[id] {
						goto nextEntry
					}
				}
				for _, id := range calls {
					paired[id] = true
				}
			}
		}
	nextEntry:
	}
	out := ready[:0]
	for _, result := range ready {
		if paired[result.CallID] {
			out = append(out, result)
		}
	}
	return out, nil
}

// AcknowledgeTaskCompletions requires durable context and a successful model
// response. The loop calls this before releasing its session turn lock.
func (s *Session) AcknowledgeTaskCompletions(ids []string, inputID, responseID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	input, response := s.byID[inputID], s.byID[responseID]
	if !s.persist || input == nil || input.Message == nil ||
		response == nil || response.Message == nil || response.Message.Role != "assistant" ||
		response.Message.StopReason == "error" || response.Message.StopReason == "aborted" ||
		!s.isTaskResponseInputLocked(input, response) {
		return fmt.Errorf("task completion requires committed input and successful response")
	}
	r := tasks.NewRegistry(s.sessionDir, "")
	for _, id := range ids {
		if err := r.Acknowledge(id, inputID, responseID); err != nil {
			return fmt.Errorf("acknowledge task %s: %w", id, err)
		}
	}
	return nil
}

func (s *Session) isTaskResponseInputLocked(input, response *SessionEntry) bool {
	if input.Message.Role == "user" {
		return response.ParentID != nil && *response.ParentID == input.ID
	}
	if input.Message.Role != "toolResult" || input.Message.ToolName != "task_wait" || input.Message.IsError {
		return false
	}
	for parent := response.ParentID; parent != nil; {
		entry := s.byID[*parent]
		if entry == nil || entry.Message == nil {
			return false
		}
		if entry.ID == input.ID {
			return true
		}
		if entry.Message.Role != "toolResult" && (entry.Message.Metadata == nil || entry.Message.Metadata.Kind != "taskCompletion") {
			return false
		}
		parent = entry.ParentID
	}
	return false
}
