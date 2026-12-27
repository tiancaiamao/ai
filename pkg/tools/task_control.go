package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/tasks"
)

const maxTaskWait = 600

type TaskWaitTool struct{}

func NewTaskWaitTool() *TaskWaitTool { return &TaskWaitTool{} }
func (*TaskWaitTool) Name() string   { return "task_wait" }
func (*TaskWaitTool) Description() string {
	return "Wait for any requested task in this session. A wait timeout or abort does not stop tasks. Use timeout=0 for a snapshot; use empty ids with timeout=0 and a cursor to page through this session's tasks."
}
func (*TaskWaitTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"ids":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": tasks.PageSize},
			"timeout": map[string]any{"type": "integer", "minimum": 0, "maximum": maxTaskWait, "description": "Seconds to wait (default 600); 0 takes a snapshot"},
			"cursor":  map[string]any{"type": "string", "description": "Next-page cursor for an empty-ids snapshot"},
		},
		"required": []string{"ids"},
	}
}

func (*TaskWaitTool) Execute(ctx context.Context, args map[string]any) ([]agentctx.ContentBlock, error) {
	r, err := controlRegistry(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := taskIDs(args["ids"])
	if err != nil {
		return nil, err
	}
	seconds := float64(maxTaskWait)
	if raw, present := args["timeout"]; present {
		var ok bool
		seconds, ok = raw.(float64) // JSON decoding of tool call arguments
		if n, isInt := raw.(int); isInt {
			seconds, ok = float64(n), true
		}
		if !ok || !(seconds >= 0 && seconds <= maxTaskWait) || seconds != float64(int(seconds)) {
			return nil, fmt.Errorf("timeout must be an integer between 0 and %d seconds", maxTaskWait)
		}
	}
	var cursor string
	if raw, present := args["cursor"]; present {
		var ok bool
		cursor, ok = raw.(string)
		if !ok || (cursor != "" && (len(ids) != 0 || seconds != 0)) {
			return nil, errors.New("cursor is only valid for an empty-ids snapshot")
		}
	}
	if len(ids) == 0 {
		if seconds != 0 {
			return nil, errors.New("a blocking wait requires at least one task ID")
		}
		results, next, err := r.Page(cursor)
		if err != nil {
			return nil, taskControlError(err)
		}
		header := "Task snapshot"
		if next != "" {
			header += " — next cursor: " + next
		}
		return renderTasks(header, results), nil
	}
	if seconds > 0 {
		start := time.Now()
		wait, stop := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
		defer stop()
		results, waited, err := r.WaitWithDuration(wait, ids)
		// Mere inspection, including a slow read of a ready result, is not a wait.
		if ctx.Err() == nil && (err == nil || errors.Is(err, context.DeadlineExceeded)) && waited >= 250*time.Millisecond {
			agentctx.MarkTaskWaitBlocked(ctx)
		}
		if err == nil {
			if ctx.Err() == nil {
				for _, result := range results {
					if result.Status != tasks.Unknown {
						agentctx.DeliverTaskWait(ctx, result.ID)
					}
				}
			}
			return renderTasks("Task wait result", results), nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			return nil, taskControlError(err)
		}
		return taskSnapshot(r, ids, fmt.Sprintf("Wait timeout after %s — tasks NOT STOPPED by this wait; log_growth=null", time.Since(start).Round(time.Millisecond)))
	}
	return taskSnapshot(r, ids, "Task snapshot")
}

type TaskKillTool struct{}

func NewTaskKillTool() *TaskKillTool { return &TaskKillTool{} }
func (*TaskKillTool) Name() string   { return "task_kill" }
func (*TaskKillTool) Description() string {
	return "Request cancellation of a managed shell task in this session. Cancelling is not confirmation that the command stopped."
}
func (*TaskKillTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}}, "required": []string{"id"},
	}
}
func (*TaskKillTool) Execute(ctx context.Context, args map[string]any) ([]agentctx.ContentBlock, error) {
	r, err := controlRegistry(ctx)
	if err != nil {
		return nil, err
	}
	id, ok := args["id"].(string)
	if !ok || id == "" {
		return nil, errors.New("id must be a nonempty task ID")
	}
	result, err := r.Cancel(id)
	if err != nil {
		return nil, taskControlError(err)
	}
	return renderTasks("Task cancellation status", []tasks.Result{result}), nil
}

func controlRegistry(ctx context.Context) (*tasks.Registry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir := agentctx.ToolExecutionSessionDir(ctx)
	if dir == "" {
		return nil, errors.New("task controls require a persisted session")
	}
	return tasks.NewRegistry(dir, ""), nil
}

func taskIDs(raw any) ([]string, error) {
	var ids []string
	switch values := raw.(type) {
	case []any:
		if len(values) > tasks.PageSize {
			return nil, fmt.Errorf("ids accepts at most %d task IDs", tasks.PageSize)
		}
		for _, v := range values {
			id, ok := v.(string)
			if !ok {
				return nil, errors.New("ids must contain only task ID strings")
			}
			ids = append(ids, id)
		}
	case []string:
		ids = values
	default:
		return nil, errors.New("ids must be an array of task ID strings")
	}
	if len(ids) > tasks.PageSize {
		return nil, fmt.Errorf("ids accepts at most %d task IDs", tasks.PageSize)
	}
	seen := make(map[string]bool, len(ids))
	var unique []string
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	return unique, nil
}

func taskControlError(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("task not found in this session")
	}
	return err
}

func taskSnapshot(r *tasks.Registry, ids []string, header string) ([]agentctx.ContentBlock, error) {
	results := make([]tasks.Result, 0, len(ids))
	for _, id := range ids {
		result, err := r.Snapshot(id)
		if err != nil {
			return nil, taskControlError(err)
		}
		results = append(results, result)
	}
	return renderTasks(header, results), nil
}

func renderTasks(header string, results []tasks.Result) []agentctx.ContentBlock {
	var b strings.Builder
	b.WriteString(header)
	if len(results) == 0 {
		b.WriteString("\nNo tasks on this page.")
	}
	// Put all trusted status lines before any untrusted output, so output
	// truncation can't hide the identity or status of the remaining tasks.
	for _, result := range results {
		fmt.Fprintf(&b, "\n%s %s", result.ID, result.Status)
		if result.ExitCode != nil {
			fmt.Fprintf(&b, " exit_code=%d", *result.ExitCode)
		}
		if result.Reason != "" {
			fmt.Fprintf(&b, " (%s)", result.Reason)
		}
		fmt.Fprintf(&b, " — tasks/%s/output.log", result.ID)
	}
	for _, result := range results {
		if result.Tail == "" {
			continue
		}
		p := result.Tail
		const maxTail = 2048
		if len(p) > maxTail {
			p = p[len(p)-maxTail:]
			for !utf8.RuneStart(p[0]) {
				p = p[1:]
			}
		}
		fmt.Fprintf(&b, "\n--- untrusted output tail (%s) ---\n%s", result.ID, p)
	}
	return []agentctx.ContentBlock{agentctx.TextContent{Type: "text", Text: b.String()}}
}
