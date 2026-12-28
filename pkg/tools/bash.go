package tools

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
)

// exitGracePeriod is how long the bash tool keeps draining stdout/stderr
// after the main process has exited and no new output has arrived. A
// background descendant (e.g. a subshell waiting on a daemon started with
// `cmd &`) can hold the pipe write ends open, so EOF may never arrive; the
// grace period bounds the drain without truncating actively-written output.
const exitGracePeriod = 250 * time.Millisecond

// maxBashTimeout caps the user-supplied timeout parameter. Models frequently
// pass millisecond values (e.g. 120000 meaning 120s) where the schema asks
// for seconds — unclamped, that becomes a 33-hour timeout and effectively
// disables the safety net. 4h is far beyond any legitimate one-shot command.
// A var (not const) so tests can lower it.
var maxBashTimeout = 4 * time.Hour

// BashTool executes bash commands with dynamic workspace support.
type BashTool struct {
	workspace         *Workspace
	env               *EnvInjector
	timeout           time.Duration
	execTimeout       time.Duration
	managedExecutable string
	foregroundBudget  time.Duration
}

// NewBashTool creates a new Bash tool with dynamic workspace support and an
// empty environment injection table.
func NewBashTool(ws *Workspace) *BashTool {
	return NewBashToolWithEnv(ws, NewEnvInjector())
}

// NewBashToolWithEnv creates a Bash tool that passes env's effective view to
// every child shell. The agent process environment itself is not changed.
func NewBashToolWithEnv(ws *Workspace, env *EnvInjector) *BashTool {
	if env == nil {
		env = NewEnvInjector()
	}
	return &BashTool{
		workspace:   ws,
		env:         env,
		timeout:     120 * time.Second, // Default 120s for overall timeout
		execTimeout: 120 * time.Second, // Default 120s for individual commands (LLM can override)
	}
}

// Name returns the tool name.
func (t *BashTool) Name() string {
	return "bash"
}

// Description returns the tool description.
func (t *BashTool) Description() string {
	if t.foregroundBudget > 0 {
		return `Execute a command once in the current working directory with POSIX /bin/sh, not Bash extensions.

The foreground wait budget is normally 120 seconds. A command that outlives it continues with a task ID. Do not rerun it. Use task_wait for its result, leave it running to receive a completion notification, or cancel it with task_kill. The optional execution timeout is separate: omission defaults to 14400 seconds, it is capped at 14400 seconds, and 0 means no execution limit. A true execution timeout stops the command.

Use change_workspace for a persistent directory change. Use tmux for interactive and explicitly owned terminal sessions, not to relaunch a yielded command.`
	}
	return `Execute bash commands in the current working directory.

⚠️ Shell is /bin/sh (POSIX). NOT bash. Avoid:
  • Process substitution: <(...) or >(...)
  • Bash arrays, [[ ]] tests, &> redirects
  • Heredoc with complex quoting: $(cat <<'EOF' ...)
For multi-line text or complex quoting, write to /tmp file first, then use --body-file or cat the file.

Best for quick commands (<2 minutes). For long-running tasks (builds, large tests, servers), use the /tmux skill instead.

Timeout behavior:
  • Default: 120 seconds
  • Override: Set timeout parameter (in SECONDS, not milliseconds; max 14400 = 4h)
  • No limit: Set timeout=0 to wait indefinitely
  • On timeout: Command is killed (hard termination)

When a command times out:
  • Command is terminated (process group killed)
  • Partial output is returned
  • For long tasks, use /tmux skill for proper background management

Examples:
  • Normal: {"command": "ls -la"}
  • Custom timeout: {"command": "go build ./...", "timeout": 300}
  • No timeout: {"command": "go test -race ./...", "timeout": 0}
  - Long task with tmux: Use /tmux skill instead (e.g., builds, servers, large tests)

Workspace:
  - Use the change_workspace tool for any directory change that must persist across multiple commands (or after creating/selecting a git worktree)
  - cd <dir> && <command> is valid only for a one-off command - a bare cd does not persist the workspace
`
}

// Parameters returns the JSON Schema for tool parameters.
func (t *BashTool) Parameters() map[string]any {
	timeoutDescription := "Timeout in SECONDS (not milliseconds; default: 120, 0 for no timeout, max 14400). On timeout, command is killed."
	if t.foregroundBudget > 0 {
		timeoutDescription = "Optional hard execution limit in seconds (omitted: 14400, maximum: 14400, 0: no limit), separate from the foreground wait budget."
	}
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"command": map[string]any{
				"type":        "string",
				"description": "Bash command to execute",
			},
			"timeout": map[string]any{
				"type":        "integer",
				"description": timeoutDescription,
				"minimum":     0,
			},
		},
		"required": []string{"command"},
	}
}

// Execute executes the bash command synchronously with timeout.
func (t *BashTool) Execute(ctx context.Context, args map[string]any) ([]agentctx.ContentBlock, error) {
	command, ok := args["command"].(string)
	if !ok {
		return nil, fmt.Errorf("invalid command argument")
	}
	command = strings.TrimSpace(command)
	if command == "" {
		return nil, fmt.Errorf("invalid command argument: command cannot be empty")
	}

	// Block dangerous tmux commands that can destroy the entire tmux server.

	// The agent itself runs inside tmux, so kill-server kills the agent too.
	if isDangerousTmuxKill(command) {
		return []agentctx.ContentBlock{
			agentctx.TextContent{
				Type: "text",
				Text: "⛔ Blocked: `tmux kill-server` is forbidden. It destroys the ENTIRE tmux server, killing all sessions including your own.\n\n" +
					"You may only kill sessions you created yourself:\n" +
					"  ✅ tmux kill-session -t <your-session-name>\n" +
					"  ❌ tmux kill-server\n" +
					"  ❌ looping over all sessions and killing them\n\n" +
					"If you need to clean up, kill only the specific named sessions you spawned.",
			},
		}, nil
	}

	// Block broad filesystem searches (find /, find ~, find $HOME).
	// These are slow, noisy, and wasteful. The agent should target specific directories.
	if isBroadFilesystemSearch(command, t.workspace.GetCWD()) {
		return []agentctx.ContentBlock{
			agentctx.TextContent{
				Type: "text",
				Text: "⛔ Blocked: searching from filesystem root or home directory is forbidden.\n\n" +
					"Full-tree `find` is slow, noisy, and wasteful.\n\n" +
					"Instead, search within a specific directory:\n" +
					"  ❌ find /\n" +
					"  ❌ find ~\n" +
					"  ❌ find $HOME\n" +
					"  ✅ find /path/to/specific/dir -name '*.go'\n" +
					"  ✅ Use the grep tool for source code search\n\n" +
					"Either target a known specific directory, or search within the cwd/workspace directory.",
			},
		}, nil
	}

	// Detect sleep commands with duration >= 30 seconds
	if sleepDuration, hasSleep := detectSleepCommand(command); hasSleep && sleepDuration >= 30 {
		return []agentctx.ContentBlock{
			agentctx.TextContent{
				Type: "text",
				Text: fmt.Sprintf(
					"Error: sleep with duration >= 30 seconds is not allowed in bash tool (detected: %d seconds).\n\n"+
						"For long-running tasks, use the /tmux skill instead.\n\n"+
						"Quick guide:\n"+
						"• Start in tmux: tmux new -s <name> -d \"<your command>\"\n"+
						"• Check progress: tmux capture-pane -t <name> -p\n"+
						"• Attach to see: tmux attach -t <name>\n"+
						"• Wait in script: ~/.ai/skills/tmux/bin/tmux_wait.sh <name> [timeout]\n\n"+
						"See /tmux skill documentation for more details.",
					sleepDuration,
				),
			},
		}, nil
	}

	// Block sleep inside while/until loops: `while ...; do sleep N; done`
	// runs indefinitely even with a small N, defeating the sleep guard and
	// the command timeout (which models often pass as milliseconds).
	if hasSleepLoop(command) {
		return []agentctx.ContentBlock{
			agentctx.TextContent{
				Type: "text",
				Text: "⛔ Blocked: sleep inside a while/until loop (`while ...; do sleep ...; done`) can run for an unbounded time.\n\n" +
					"Use one of these instead:\n" +
					"  • Wait for an ai run to finish its turn:  ai watch --id <id> --follow --pretty\n" +
					"    (note: `ai serve` processes are long-lived servers that do NOT exit when\n" +
					"     their turn completes — never wait for their PID to die; use watch for turn completion)\n" +
					"  • Wait for a tmux session:  ~/.ai/skills/tmux/bin/tmux_wait.sh <session> [timeout]\n" +
					"  • Bounded one-shot wait (no loop):  sleep 6\n\n" +
					"For anything longer, use the /tmux skill for background management.",
			},
		}, nil
	}

	if isBareCDCommand(command) {
		return nil, fmt.Errorf("bare 'cd' only affects this shell subprocess and does not persist workspace. For directory changes that must span multiple commands (e.g. after creating/selecting a git worktree), use the change_workspace tool. 'cd <dir> && <command>' is valid only for a one-off command")
	}

	// Transform sudo commands: rewrite to sudo -S -p '' with the password
	// piped when the effective SUDO_PASSWORD is set, or to sudo -n
	// (non-interactive, never blocks) otherwise. Must happen after all safety
	// guards (which check the original command) and before exec below.
	sudoPassword, _ := t.env.Lookup("SUDO_PASSWORD")
	sudoResult := transformSudoCommand(command, sudoPassword)
	execCommand := sudoResult.command

	// Get current working directory from workspace
	cwd := t.workspace.GetCWD()

	// Handle timeout parameter (default: 120 seconds)
	execTimeout := t.execTimeout
	var timeoutWarning string
	var yieldAt time.Duration
	if t.managedExecutable != "" && t.foregroundBudget > 0 && taskControlsAllowed(ctx) {
		var err error
		execTimeout, yieldAt, timeoutWarning, err = managedDeadlines(args, t.foregroundBudget)
		if err != nil {
			return nil, err
		}
	} else if timeoutArg, ok := args["timeout"].(float64); ok {
		if timeoutArg > 0 {
			// Compare in seconds BEFORE converting to nanoseconds: a huge
			// value (e.g. 10000000000) overflows time.Duration (int64 ns)
			// into a negative number, which would skip the cap and fall
			// through to the no-timeout branch.
			if timeoutArg > float64(maxBashTimeout/time.Second) {
				timeoutWarning = fmt.Sprintf("⚠️ bash timeout clamped: requested %ds exceeds the %s cap, using %s.\nIf you meant milliseconds, this tool's timeout is in SECONDS (e.g. 120000 → 33h was clamped; pass 120 for 120s).\n\n", int64(timeoutArg), maxBashTimeout, maxBashTimeout)
				execTimeout = maxBashTimeout
				slog.Warn("[Bash] timeout parameter exceeds cap, clamped", "requested", int64(timeoutArg), "cappedTo", maxBashTimeout.Seconds(), "command", command)
			} else {
				execTimeout = time.Duration(timeoutArg) * time.Second
			}
			slog.Info("[Bash] Custom timeout set", "timeout", execTimeout.Seconds(), "command", command)
		} else {
			// timeout=0 means no timeout - wait for command to complete
			execTimeout = 0
			slog.Info("[Bash] No timeout (will wait indefinitely)", "command", command)
		}
	}

	if t.managedExecutable != "" {
		return t.executeManaged(ctx, command, cwd, sudoResult, execTimeout, yieldAt, timeoutWarning)
	}

	// Create context with timeout
	cmdCtx := context.Background()
	var cancel context.CancelFunc
	if execTimeout > 0 {
		cmdCtx, cancel = context.WithTimeout(cmdCtx, execTimeout)
	} else {
		cmdCtx, cancel = context.WithCancel(cmdCtx)
	}
	defer cancel()

	// Also cancel on parent context done
	if ctx.Done() != nil {
		go func() {
			<-ctx.Done()
			cancel()
		}()
	}

	// Create command — use the sudo-transformed version if applicable.
	cmd := exec.CommandContext(cmdCtx, "/bin/sh", "-c", execCommand)
	cmd.Env = t.env.Environ()
	cmd.Dir = cwd

	// Set process group to enable cleanup of entire process tree
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}

	// When sudo needs a password piped to stdin, set up a pipe.
	// Declare stdinRead outside the if block so the deferred close
	// is visible regardless of which path we take.
	var stdinRead *os.File
	var stdinPipeWrite *os.File
	if sudoResult.passwordLines != "" {
		var pipeErr error
		stdinRead, stdinPipeWrite, pipeErr = os.Pipe()
		if pipeErr != nil {
			return nil, fmt.Errorf("failed to create stdin pipe: %w", pipeErr)
		}
		cmd.Stdin = stdinRead
		defer stdinRead.Close()
	}

	// Setup pipes for stdout and stderr using os.Pipe() instead of
	// cmd.StdoutPipe()/StderrPipe() to avoid a race condition:
	// cmd.Wait() closes pipes returned by StdoutPipe()/StderrPipe(),
	// which can race with our streaming goroutines that are still reading
	// from them, causing "file already closed" errors.
	stdoutRead, stdoutWrite, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("failed to create stdout pipe: %w", err)
	}

	stderrRead, stderrWrite, err := os.Pipe()
	if err != nil {
		stdoutRead.Close()
		stdoutWrite.Close()
		return nil, fmt.Errorf("failed to create stderr pipe: %w", err)
	}

	cmd.Stdout = stdoutWrite
	cmd.Stderr = stderrWrite

	// Start the command
	startTime := time.Now()
	if err := cmd.Start(); err != nil {
		stdoutRead.Close()
		stdoutWrite.Close()
		stderrRead.Close()
		stderrWrite.Close()
		if stdinPipeWrite != nil {
			stdinPipeWrite.Close()
		}
		msg := fmt.Sprintf("Failed to start command: %v", err)
		if cmd.Dir != "" {
			if _, statErr := os.Stat(cmd.Dir); statErr != nil {
				msg = fmt.Sprintf("Failed to start command: working directory %q does not exist (error: %v). Use change_workspace to switch to a valid directory.", cmd.Dir, err)
			}
		}
		return []agentctx.ContentBlock{
			agentctx.TextContent{
				Type: "text",
				Text: msg,
			},
		}, nil
	}

	// If sudo password is needed, write it to stdin on a goroutine to avoid
	// pipe-buffer deadlocks (the child may not read stdin until its stdout
	// buffer fills, or vice versa).
	if stdinPipeWrite != nil {
		go func() {
			defer stdinPipeWrite.Close()
			if _, err := io.WriteString(stdinPipeWrite, sudoResult.passwordLines); err != nil {
				slog.Debug("[Bash] sudo password write error (child may have exited early)", "error", err)
			}
		}()
	}

	// Close write ends in the parent process. The child process has its own
	// copies via fork/exec. Closing the parent's write ends ensures:
	// 1. No fd leak in parent
	// 2. When child exits, the write end is fully closed → our goroutines get EOF
	stdoutWrite.Close()
	stderrWrite.Close()

	// Stream stdout/stderr concurrently to avoid pipe backpressure deadlocks
	var output strings.Builder
	var outputMu sync.Mutex // Protect output from concurrent writes
	var outputWG sync.WaitGroup
	// activity signals that output arrived after the main process exited;
	// it re-arms the idle grace timer below so we don't truncate a slow tail.
	activity := make(chan struct{}, 1)
	streamPipe := func(reader io.Reader) {
		defer outputWG.Done()
		bufReader := bufio.NewReader(reader)
		for {
			line, err := bufReader.ReadString('\n')
			if len(line) > 0 {
				outputMu.Lock()
				output.WriteString(line)
				outputMu.Unlock()
				select {
				case activity <- struct{}{}:
				default:
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				// os.ErrClosed means we closed the read end ourselves (idle
				// grace / timeout path below) — not a real read error.
				if !errors.Is(err, os.ErrClosed) {
					outputMu.Lock()
					output.WriteString(fmt.Sprintf("stream read error: %v\n", err))
					outputMu.Unlock()
				}
				break
			}
		}
	}

	outputWG.Add(2)
	go streamPipe(stdoutRead)
	go streamPipe(stderrRead)
	streamDone := make(chan struct{})
	go func() {
		outputWG.Wait()
		close(streamDone)
	}()

	// Wait for command to finish. Since we use our own os.Pipe(),
	// cmd.Wait() will NOT close our pipes — we control the lifecycle.
	err = cmd.Wait()

	// Drain stdout/stderr without hanging on descendant-held pipes.
	//
	// After the main shell exits, a background descendant (e.g. a subshell
	// waiting on a daemon started with `cmd &`) can keep the pipe write ends
	// open, so EOF never arrives. Blocking on outputWG.Wait() would hang the
	// tool forever (the deadline check below is only reached after the
	// drain). Instead, finalize once the pipes fall idle: the grace timer is
	// re-armed on every chunk, so actively-writing descendants keep us
	// reading, while a quiet holder of the pipe releases us after the grace
	// period elapses. The daemon itself is left running — it is not part of
	// the command.
	idleTimer := time.NewTimer(exitGracePeriod)
	defer idleTimer.Stop()
	drainDone := make(chan struct{})
	go func() {
		defer close(drainDone)
		for {
			select {
			case <-streamDone:
				// Both pipes reached EOF — full output captured.
				return
			case <-activity:
				// Output still arriving — defer finalizing so we don't
				// truncate the tail.
				if !idleTimer.Stop() {
					select {
					case <-idleTimer.C:
					default:
					}
				}
				idleTimer.Reset(exitGracePeriod)
			case <-idleTimer.C:
				// Pipes idle — release the blocked stream goroutines.
				stdoutRead.Close()
				stderrRead.Close()
				<-streamDone
				return
			case <-cmdCtx.Done():
				// Deadline/cancel fired while draining (e.g. a background
				// process keeps producing output past the timeout). Release
				// the pipes so the timeout/cancel handling below proceeds.
				stdoutRead.Close()
				stderrRead.Close()
				<-streamDone
				return
			}
		}
	}()
	<-drainDone

	// Close read ends now that goroutines have finished.
	stdoutRead.Close()
	stderrRead.Close()

	elapsed := time.Since(startTime)

	// Check result
	if cmdCtx.Err() == context.DeadlineExceeded {
		// Kill entire process group to ensure all child processes are terminated
		if cmd.Process != nil {
			pgid, err := syscall.Getpgid(cmd.Process.Pid)
			if err == nil {
				// Kill the process group (negative PID)
				syscall.Kill(-pgid, syscall.SIGKILL)
				slog.Debug("[Bash] Killed process group", "pgid", pgid)
			} else {
				// Fallback: kill just the process
				syscall.Kill(cmd.Process.Pid, syscall.SIGKILL)
				slog.Debug("[Bash] Killed single process (no process group)", "pid", cmd.Process.Pid)
			}
		}

		slog.Warn("[Bash] Command timed out and was killed",
			"command", command,
			"timeout", execTimeout.Seconds(),
			"elapsed", elapsed.Seconds(),
			"outputSize", output.Len())

		resultText := timeoutWarning + fmt.Sprintf(
			"Command timed out after %v and was terminated.\n"+
				"Partial output (%d bytes):\n%s\n\n"+
				"For long-running tasks, use the /tmux skill for proper background management.",
			execTimeout, output.Len(), output.String())

		// When the command pipes into head/tail, the buffered partial output
		// dies with the process group and partial output above is empty.
		if strings.Contains(command, "|") {
			resultText += "\n\ntip: piping to head/tail loses partial output on kill; redirect to a file instead (cmd > /tmp/out.log 2>&1)"
		}

		return []agentctx.ContentBlock{
			agentctx.TextContent{
				Type: "text",
				Text: resultText,
			},
		}, nil
	}

	if cmdCtx.Err() == context.Canceled {
		slog.Info("[Bash] Command canceled",
			"command", command,
			"elapsed", elapsed.Seconds(),
			"outputSize", output.Len())

		resultText := fmt.Sprintf("Command canceled.\n\nOutput:\n%s", output.String())
		return []agentctx.ContentBlock{
			agentctx.TextContent{
				Type: "text",
				Text: resultText,
			},
		}, nil
	}

	slog.Info("[Bash] Command completed",
		"command", command,
		"exitCode", cmd.ProcessState.ExitCode(),
		"elapsed", elapsed.Seconds(),
		"outputSize", output.Len())

	// Handle sudo password issues: add helpful hints when sudo fails
	// in non-interactive contexts.
	outputText := output.String()
	if hint := SudoHint(outputText); hint != "" {
		outputText += hint
	}

	// Build result
	var result strings.Builder
	if timeoutWarning != "" {
		result.WriteString(timeoutWarning)
	}
	result.WriteString(outputText)
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			if result.Len() > 0 {
				result.WriteString("\n")
			}
			result.WriteString(fmt.Sprintf("Command exited with error (exit code %d)", exitErr.ExitCode()))
		} else {
			if result.Len() > 0 {
				result.WriteString("\n")
			}
			result.WriteString(fmt.Sprintf("Command error: %v", err))
		}
	}

	return []agentctx.ContentBlock{
		agentctx.TextContent{
			Type: "text",
			Text: result.String(),
		},
	}, nil
}

// SetTimeout sets the timeout for command execution.
func (t *BashTool) SetTimeout(timeout time.Duration) {
	t.execTimeout = timeout
}

func isBareCDCommand(command string) bool {
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return false
	}
	if cmd == "cd" {
		return true
	}
	if !strings.HasPrefix(cmd, "cd ") && !strings.HasPrefix(cmd, "cd\t") {
		return false
	}
	// Allow command-local directory changes such as `cd dir && make`.
	if strings.Contains(cmd, "&&") || strings.Contains(cmd, "||") {
		return false
	}
	// Any shell operator indicates this is more than a bare cd invocation.
	if strings.ContainsAny(cmd, ";&|\n") {
		return false
	}
	return true
}

// hasSleepLoop reports whether the command sleeps inside a while/until or
// for loop, e.g. `while kill -0 $PID 2>/dev/null; do sleep 2; done`. Such
// loops run for an unbounded time even though each individual sleep is
// small, which bypasses the single-sleep guard. Only the captured loop
// body (between `do` and the first `done`) is inspected, so a `sleep`
// after `done` is not a false positive, and the sleep match accepts any
// argument (variables, decimals) — the loop is what makes the wait
// unbounded, not the duration.
func hasSleepLoop(command string) bool {
	for _, re := range [](*regexp.Regexp){loopBodyRe, forLoopBodyRe} {
		if m := re.FindStringSubmatch(command); m != nil && sleepCmdRe.MatchString(m[1]) {
			return true
		}
	}
	return false
}

var (
	// The captured group is the loop body between `do` and the first `done`
	// (non-greedy), so a `sleep` after `done` is never a false positive and
	// the sleep is matched even when its duration is a variable or decimal.
	loopBodyRe    = regexp.MustCompile(`(?s)\b(?:while|until)\b.*?\bdo\b(.*?)\bdone\b`)
	forLoopBodyRe = regexp.MustCompile(`(?s)\bfor\b.*?\bdo\b(.*?)\bdone\b`)
	sleepCmdRe    = regexp.MustCompile(`\bsleep\b\s+\S`)
)

// detectSleepCommand detects sleep commands and returns the duration in seconds.
// Returns (duration, true) if a sleep command is found, (0, false) otherwise.
// Handles patterns like:
// - sleep 90
// - sleep 30s
// - /bin/sleep 120
// - command && sleep 60
// - sleep 2m
func detectSleepCommand(command string) (int, bool) {
	// Match sleep command followed by a number (possibly with unit)
	// Pattern: sleep<space>[number][unit]
	// Supports: sleep 90, sleep 30s, /bin/sleep 120, command && sleep 60
	sleepPattern := regexp.MustCompile(`\bsleep\s+(\d+)([smh]?\b)`)

	matches := sleepPattern.FindStringSubmatch(command)
	if matches == nil {
		return 0, false
	}

	// Parse the numeric duration
	durationStr := matches[1]
	duration, err := strconv.Atoi(durationStr)
	if err != nil {
		return 0, false
	}

	// Handle time units
	unit := matches[2]
	switch unit {
	case "s", "":
		// Already in seconds
	case "m":
		duration *= 60
	case "h":
		duration *= 3600
	}

	return duration, true
}

// isBroadFilesystemSearch checks if the command runs `find` against the
// filesystem root (/), home directory (~), or $HOME — all of which are
// slow, noisy, and wasteful.
//
// Blocked patterns:
//   - find /            (any position in compound commands)
//   - find /*           (glob expands to all of root)
//   - find -- /         (double-dash separator)
//   - find ~
//   - find ~/*          (glob expands to all of home)
//   - find $HOME
//
// Allowed:
//   - find /tmp -name x   (specific subdirectory)
//   - find ~/project      (specific subdirectory under home)
//   - find .              (current directory)
func isBroadFilesystemSearch(command string, cwd string) bool {
	// find /, find /*, find -- /  — root path or glob of root.
	// Matches when / is immediately followed by: whitespace, pipe, semicolon,
	// &, ), * (glob), or end of string. Does NOT match /tmp, /home/user, etc.
	rootRe := regexp.MustCompile(`\bfind\s+(--\s+)?/([\s|;&)*]|$)`)

	// find ~, find ~/*, find -- ~  — home path or glob of home.
	// Matches when ~ is followed by a terminator (whitespace, pipe, etc.),
	// end of string, /* (glob), or a bare trailing slash (~/ at end or ~/ |).
	// Does NOT match ~/project.
	homeTildeRe := regexp.MustCompile(`\bfind\s+(--\s+)?~([\s|;&)]|$|/\*|/(?:[\s|;&)]|$))`)

	// find $HOME or find ${HOME}
	homeEnvRe := regexp.MustCompile(`\bfind\s+\$\{?HOME\}?\b`)

	if rootRe.MatchString(command) ||
		homeTildeRe.MatchString(command) ||
		homeEnvRe.MatchString(command) {
		return true
	}

	// find /Users/genius — home directory via absolute path.
	// Same risk as find ~, but bypasses the tilde check. Block it too,
	// unless the workspace cwd IS the home directory (equivalent to find .).
	homeDir, err := os.UserHomeDir()
	if err != nil || homeDir == "" || homeDir == "/" {
		return false
	}
	if cwd != "" && cwd == homeDir {
		return false
	}
	homeEscaped := regexp.QuoteMeta(homeDir)
	homeAbsRe := regexp.MustCompile(`\bfind\s+(--\s+)?` + homeEscaped + `([\s|;&)]|$|/\*|/(?:[\s|;&)]|$))`)

	return homeAbsRe.MatchString(command)
}

// isDangerousTmuxKill checks if the command contains tmux kill-server,
// which destroys the entire tmux server and all sessions (including the agent's own).
func isDangerousTmuxKill(command string) bool {
	return regexp.MustCompile(`\btmux\s+kill-server\b`).MatchString(command)
}
