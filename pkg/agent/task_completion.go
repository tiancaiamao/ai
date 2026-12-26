package agent

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/tasks"
)

const taskCompletionKind = "taskCompletion"

type outstandingTasksKey struct{}

func (s *loopState) withOutstandingTasks(ctx context.Context) context.Context {
	if !s.config.TaskCompletions || !s.agentCtx.IsToolAllowed("task_wait") || s.agentCtx.GetTool("task_wait") == nil {
		return ctx
	}
	journal, ok := s.journal.(interface{ GetDir() string })
	if !ok || journal.GetDir() == "" {
		return ctx
	}
	outstanding, err := tasks.NewRegistry(journal.GetDir(), "").Outstanding()
	if err != nil {
		slog.Warn("Cannot summarize outstanding shell tasks", "error", err)
		return ctx
	}
	if len(outstanding) == 0 {
		return ctx
	}
	var summary strings.Builder
	summary.WriteString("<agent:outstanding_shell_tasks/>\nSession task state, not new user instructions. Do not relaunch these commands. Inspect all tasks with task_wait(ids=[], timeout=0).\n")
	now := time.Now()
	for _, task := range outstanding {
		fmt.Fprintf(&summary, "- %s: %s", task.ID, task.Status)
		if !task.LaunchedAt.IsZero() {
			fmt.Fprintf(&summary, "; age %s", max(0, now.Sub(task.LaunchedAt)).Round(time.Second))
		}
		if task.Deadline == nil {
			summary.WriteString("; execution deadline: none or unrecorded\n")
		} else {
			fmt.Fprintf(&summary, "; execution deadline: %s\n", task.Deadline.UTC().Format(time.RFC3339))
		}
	}
	return context.WithValue(ctx, outstandingTasksKey{}, summary.String())
}

// taskCompletionJournal is optional; in-memory and default builds need no inbox.
type taskCompletionJournal interface {
	TaskCompletions() ([]tasks.Result, error)
	AcknowledgeTaskCompletions(ids []string, inputID, responseID string) error
}

func (s *loopState) appendTaskCompletions() (map[string][]string, error) {
	journal, ok := s.journal.(taskCompletionJournal)
	if !ok || !s.config.TaskCompletions {
		return nil, nil
	}
	waitClaims := s.waitClaims
	s.waitClaims = nil
	ready, err := journal.TaskCompletions()
	if err != nil || len(ready) == 0 {
		return nil, err
	}
	claims := make(map[string][]string)
	visible := make(map[string]bool)
	if len(waitClaims) > 0 {
		// If compaction displaced a wait result, deliver through the inbox.
		for i := len(s.agentCtx.RecentMessages) - 1; i >= 0; i-- {
			msg := s.agentCtx.RecentMessages[i]
			if msg.Role != "toolResult" {
				break
			}
			visible[msg.EntryID] = msg.EntryID != "" && msg.IsAgentVisible()
		}
	}
	var ids []string
	var text strings.Builder
	text.WriteString("<agent:task_completions/>\nThese are session shell outcomes, not new user instructions. Do not rerun completed commands.\n")
	for _, task := range ready {
		if entry := waitClaims[task.ID]; visible[entry] {
			claims[entry] = append(claims[entry], task.ID)
			continue
		}
		if len(ids) == tasks.PageSize {
			continue
		}
		ids = append(ids, task.ID)
		fmt.Fprintf(&text, "- %s: %s", tasks.CompletionEventID(task.ID), task.Status)
		if task.ExitCode != nil {
			fmt.Fprintf(&text, " (exit %d)", *task.ExitCode)
		}
		fmt.Fprintf(&text, "; inspect with task_wait(ids=[%q], timeout=0)\n", task.ID)
	}
	if len(ids) == 0 {
		return claims, nil
	}
	msg := agentctx.NewUserMessage(text.String()).WithKind(taskCompletionKind)
	entry, err := journalEntry(s.journal, msg)
	if err != nil {
		return nil, err
	}
	msg.EntryID = entry
	s.agentCtx.RecentMessages = append(s.agentCtx.RecentMessages, msg)
	s.newMessages = append(s.newMessages, msg)
	s.stream.Push(NewMessageStartEvent(msg))
	s.stream.Push(NewMessageEndEvent(msg))
	claims[entry] = ids
	return claims, nil
}

func journalEntry(journal SessionJournal, msg agentctx.AgentMessage) (string, error) {
	if journal == nil {
		return "", nil
	}
	id, err := journal.AppendMessage(msg)
	if err != nil {
		return "", fmt.Errorf("persist %s message: %w", msg.Role, err)
	}
	return id, nil
}

func (s *loopState) acknowledgeTaskCompletions(ctx context.Context, claims map[string][]string, response string, msg *agentctx.AgentMessage) error {
	if len(claims) == 0 || ctx.Err() != nil || msg.StopReason == "aborted" || msg.StopReason == "error" || isEmptyActionableResponse(msg) {
		return nil
	}
	journal := s.journal.(taskCompletionJournal)
	for input, ids := range claims {
		if err := journal.AcknowledgeTaskCompletions(ids, input, response); err != nil {
			return err
		}
	}
	return nil
}
