package tools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/tasks"
)

// NewManagedBashTool uses the one-shot task worker with a foreground-only
// waiter. It is for isolated dogfood builds until both runtimes are ready.
func NewManagedBashTool(ws *Workspace, env *EnvInjector, executable string) *BashTool {
	t := NewBashToolWithEnv(ws, env)
	t.managedExecutable = executable
	return t
}

func (t *BashTool) executeManaged(ctx context.Context, source, cwd string, sudo sudoResult, limit time.Duration, warning string) ([]agentctx.ContentBlock, error) {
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

	results, err := registry.Wait(ctx, []string{id})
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
