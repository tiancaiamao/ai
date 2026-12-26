package tools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/tasks"
)

// managedDeadlines distinguishes an omitted execution timeout from an explicit
// unbounded one. A zero yield budget keeps managed execution foreground-only.
func managedDeadlines(args map[string]any, budget time.Duration) (limit, yieldAt time.Duration, warning string, err error) {
	limit = maxBashTimeout
	if raw, present := args["timeout"]; present {
		seconds, ok := raw.(float64)
		if v, isInt := raw.(int); isInt {
			seconds, ok = float64(v), true
		}
		if !ok || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 || seconds != math.Trunc(seconds) {
			return 0, 0, "", errors.New("timeout must be a nonnegative integer in seconds")
		}
		if seconds > maxBashTimeout.Seconds() {
			warning = fmt.Sprintf("Bash timeout capped at %s. Timeout is in seconds, not milliseconds.\n\n", maxBashTimeout)
		} else {
			limit = time.Duration(seconds) * time.Second
		}
	}
	if budget > 0 && (limit == 0 || budget < limit) {
		yieldAt = budget
	}
	return limit, yieldAt, warning, nil
}

// NewManagedBashTool uses the one-shot task worker with a foreground-only
// waiter. It is for isolated dogfood builds until both runtimes are ready.
func NewManagedBashTool(ws *Workspace, env *EnvInjector, executable string) *BashTool {
	t := NewBashToolWithEnv(ws, env)
	t.managedExecutable = executable
	return t
}

// SetForegroundBudget enables handoff when both task controls are permitted.
// A zero budget retains the foreground-only dogfood behavior.
func (t *BashTool) SetForegroundBudget(budget time.Duration) { t.foregroundBudget = budget }

func taskControlsAllowed(ctx context.Context) bool {
	a := agentctx.ToolExecutionAgentContext(ctx)
	return a == nil || (a.IsToolAllowed("task_wait") && a.IsToolAllowed("task_kill"))
}

func (t *BashTool) executeManaged(ctx context.Context, source, cwd string, sudo sudoResult, limit, yieldAt time.Duration, warning string) ([]agentctx.ContentBlock, error) {
	dir, callID := agentctx.ToolExecutionSessionDir(ctx), agentctx.ToolExecutionCallID(ctx)
	if dir == "" || callID == "" {
		return nil, errors.New("managed bash requires a persisted tool call")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	registry := tasks.NewRegistry(dir, t.managedExecutable)
	command := tasks.Command{Source: sudo.command, Dir: cwd, Env: t.env.Environ(), CallID: callID, Limit: max(0, limit)}
	var input *os.File
	if sudo.passwordLines != "" {
		read, write, err := os.Pipe()
		if err != nil {
			return nil, fmt.Errorf("failed to create stdin pipe: %w", err)
		}
		defer read.Close()
		input, command.Stdin = write, read
	}
	id, err := registry.Start(command)
	if command.Stdin != nil {
		command.Stdin.Close()
	}
	if err != nil {
		if input != nil {
			input.Close()
		}
		if id == "" {
			return nil, fmt.Errorf("managed bash could not reserve task: %w", err)
		}
		return nil, fmt.Errorf("managed bash could not confirm launch of task %s; do not retry: %w", id, err)
	}
	if input != nil {
		defer input.Close()
		go func() {
			defer input.Close()
			_, _ = io.WriteString(input, sudo.passwordLines)
		}()
	}

	waitCtx := ctx
	var stopWait context.CancelFunc
	if yieldAt > 0 {
		waitCtx, stopWait = context.WithTimeout(ctx, yieldAt)
		defer stopWait()
	}
	results, err := registry.Wait(waitCtx, []string{id})
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		route, result, routeErr := registry.SelectRoute(id, true)
		if routeErr != nil {
			return nil, fmt.Errorf("cannot confirm handoff for task %s; do not retry: %w", id, routeErr)
		}
		if route == tasks.HandedOff {
			return []agentctx.ContentBlock{agentctx.TextContent{Type: "text", Text: tasks.HandoffHeader(result) + result.Tail}}, nil
		}
		results, err = registry.Wait(ctx, []string{id})
	}
	if err != nil && ctx.Err() != nil {
		// Aborting a foreground bash call requests cancellation. Cancelling a
		// wait by itself (Registry.Wait) does not stop the command.
		if _, err := registry.Cancel(id); err != nil {
			return nil, fmt.Errorf("managed bash could not request cancellation of task %s: %w", id, err)
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer cancel()
		results, err = registry.Wait(cleanup, []string{id})
	}
	if err != nil {
		return nil, fmt.Errorf("managed bash could not confirm outcome of task %s; do not retry: %w", id, err)
	}
	result := results[0]
	_, result, err = registry.SelectRoute(id, false)
	if err != nil {
		return nil, fmt.Errorf("cannot record foreground outcome for task %s; do not retry: %w", id, err)
	}
	var text string
	switch result.Status {
	case tasks.Exited:
		text = warning + result.Tail + SudoHint(result.Tail)
		if result.ExitCode == nil || *result.ExitCode != 0 {
			code := -1
			if result.ExitCode != nil {
				code = *result.ExitCode
			}
			if text != "" {
				text += "\n"
			}
			text += fmt.Sprintf("Command exited with error (exit code %d)", code)
		}
		if result.Reason != "" && result.ExitCode != nil {
			text += "\nManaged shell: " + result.Reason
		}
	case tasks.TimedOut:
		text = warning + fmt.Sprintf("Command timed out after %v and was terminated.\nPartial output (%d bytes):\n%s\n\nFor long-running tasks, use the /tmux skill for proper background management.", limit, len(result.Tail), result.Tail)
		if strings.Contains(source, "|") {
			text += "\n\ntip: piping to head/tail loses partial output on kill; redirect to a file instead (cmd > /tmp/out.log 2>&1)"
		}
	case tasks.Cancelled:
		text = "Command canceled.\n\nOutput:\n" + result.Tail
	case tasks.StartFailed:
		text = "Failed to start command: " + result.Reason
	default:
		return nil, fmt.Errorf("managed bash task %s has unknown outcome; do not retry: %s", id, result.Reason)
	}
	return []agentctx.ContentBlock{agentctx.TextContent{Type: "text", Text: text}}, nil
}
