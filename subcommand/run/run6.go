package run

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	tui "github.com/tiancaiamao/ai/subcommand/run/tui"
)

var run6BundleID string

func resolveRun6Backend(override, executable string) (string, error) {
	if backend := strings.TrimSpace(override); backend != "" {
		return backend, nil
	}
	resolved, err := filepath.EvalSymlinks(executable)
	if err != nil {
		return "", fmt.Errorf("resolve ai executable: %w", err)
	}
	if run6BundleID == "" {
		return "", fmt.Errorf("this ai binary has no bundled ai6 backend; run make install or specify --backend")
	}
	return filepath.Join(filepath.Dir(resolved), "ai6", run6BundleID, "bin", "ai"), nil
}

func run6Usage() string {
	return `ai run6 - interactive TUI frontend for the ai6 backend

Usage:
  ai run6 [flags]

Flags:
  --backend <path>         ai6 backend binary (default: installed alongside ai)
  --id <run-id>            Force the ai6 run id (otherwise ai6 generates one)
  --session <path>         Session file path (forwarded to ai6 serve)
  --system-prompt <text>   Custom system prompt (forwarded to ai6 serve)
  --timeout <duration>     Total execution timeout (0 = unlimited)
  --http <addr>            HTTP debug server address (forwarded to ai6 serve)
  --input <text>           Initial prompt to send after startup
  --input-file <path>      Read initial prompt from file (avoids ARG_MAX limits)
  --name <text>            Human-readable name for the run
  --role <role>            Agent role name: loads ~/.ai/roles/<role>/agent.yaml
  --model <id>             Override LLM model ID (use "provider/id" for exact match)
  -h, --help               Print this help

The frontend is the original Go bubbletea TUI; only the served agent is ai6.
Install the bundled backend with make install, or specify --backend explicitly.
`
}

// Run6Subcommand starts `ai6 serve` as a detached subprocess and attaches the
// original Go TUI to it over ACP. It does not start the Go agent: all prompts
// go through the ai6 backend's control socket and session id.
func Run6Subcommand(_ string) {
	args := os.Args[1:]
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(os.Stderr, run6Usage())
		return
	}

	fs := flag.NewFlagSet("run6", flag.ExitOnError)
	backendFlag := fs.String("backend", "", "ai6 backend binary")
	idFlag := fs.String("id", "", "ai6 run id")
	sessionFlag := fs.String("session", "", "Session file path")
	systemPromptFlag := fs.String("system-prompt", "", "Custom system prompt")
	timeoutFlag := fs.Duration("timeout", 0, "Total execution timeout")
	httpFlag := fs.String("http", "", "HTTP debug server address")
	inputFlag := fs.String("input", "", "Initial prompt")
	inputFileFlag := fs.String("input-file", "", "Read initial prompt from file")
	nameFlag := fs.String("name", "", "Human-readable name")
	roleFlag := fs.String("role", "", "Agent role name")
	modelFlag := fs.String("model", "", "Override LLM model ID")
	_ = fs.Parse(args)

	inputText := *inputFlag
	if *inputFileFlag != "" {
		data, err := os.ReadFile(*inputFileFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: failed to read input file: %v\n", err)
			os.Exit(1)
		}
		inputText = string(data)
	}

	idFile, err := os.CreateTemp("", "ai6-run-*.id")
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: failed to create temp file: %v\n", err)
		os.Exit(1)
	}
	idFile.Close()
	defer os.Remove(idFile.Name())

	cfg := ServeConfig{
		Session:      *sessionFlag,
		SystemPrompt: *systemPromptFlag,
		Timeout:      *timeoutFlag,
		HTTP:         *httpFlag,
		Name:         *nameFlag,
		Role:         *roleFlag,
		Model:        *modelFlag,
	}

	executable := ""
	if strings.TrimSpace(*backendFlag) == "" {
		executable, err = os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: cannot locate ai executable: %v\n", err)
			os.Exit(1)
		}
	}
	backend, err := resolveRun6Backend(*backendFlag, executable)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if _, err := os.Stat(backend); err != nil && strings.TrimSpace(*backendFlag) == "" {
		fmt.Fprintf(os.Stderr, "error: cannot access bundled ai6 backend at %s: %v; run make install or specify --backend\n", backend, err)
		os.Exit(1)
	}
	sp, err := startRun6ServeProcess(backend, cfg, idFile.Name(), strings.TrimSpace(*idFlag))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: failed to start ai6 serve process: %v\n", err)
		os.Exit(1)
	}
	sp.meta, err = waitForRunMeta(sp.stderrFile.Name(), idFile.Name(), sp, 60*time.Second)
	if err != nil {
		sp.stop()
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	// ai6 writes id-file / run.json before opening the ACP unix socket, so a
	// plain dial here races startup. Wait for the socket file to exist first.
	if err := waitForRun6Socket(tui.SocketPath("", sp.meta.ID), sp, 60*time.Second); err != nil {
		sp.stop()
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	client, sid, err := connectACP(tui.SocketPath("", sp.meta.ID))
	if err != nil {
		sp.stop()
		sp.wait()
		fmt.Fprintf(os.Stderr, "error: cannot attach to ai6 agent: %v\n", err)
		os.Exit(1)
	}
	if inputText != "" {
		if err := client.PromptAsync(sid, inputText); err != nil {
			fmt.Fprintf(os.Stderr, "warn: failed to send initial input: %v\n", err)
		}
	}

	model := newRunModel(sp.meta, client, sid)
	p := tea.NewProgram(model, tea.WithAltScreen())
	go model.consumeACP(client.Updates(), p)
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
	}

	sp.stop()
	sp.wait()

	if m, err := tui.LoadRunMeta(tui.RunMetaPath("", sp.meta.ID)); err == nil && m.Status == tui.StatusFailed {
		os.Exit(1)
	}
}

// startRun6ServeProcess is startServeProcess with an explicit backend path and
// ai6's --id flag. Everything else (detached process group, flags, stdout)
// stays identical so TUI cleanup can reuse serveProcess.stop/wait.
func startRun6ServeProcess(binPath string, cfg ServeConfig, idFile, id string) (*serveProcess, error) {
	args := []string{"serve"}
	if id != "" {
		args = append(args, "--id", id)
	}
	args = append(args, "--id-file", idFile)
	if cfg.Session != "" {
		args = append(args, "--session", cfg.Session)
	}
	if cfg.SystemPrompt != "" {
		args = append(args, "--system-prompt", cfg.SystemPrompt)
	}
	if cfg.Timeout > 0 {
		args = append(args, "--timeout", cfg.Timeout.String())
	}
	if cfg.HTTP != "" {
		args = append(args, "--http", cfg.HTTP)
	}
	if cfg.Name != "" {
		args = append(args, "--name", cfg.Name)
	}
	if cfg.Role != "" {
		args = append(args, "--role", cfg.Role)
	}
	if cfg.Model != "" {
		args = append(args, "--model", cfg.Model)
	}

	// Capture the serve process's stderr (ta actor crash reports, ta VM
	// diagnostics) to a file instead of letting it inherit /dev/null —
	// without this, a hung or crashed ai6 leaves zero forensic evidence.
	// 0600 to match the id file: captured stderr can embed paths and
	// prompt/tool fragments and must not be world-readable on shared /tmp.
	errFile, err := os.OpenFile(idFile+".stderr", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return nil, fmt.Errorf("failed to create serve stderr log: %w", err)
	}

	cmd := exec.Command(binPath, args...)
	cmd.Stdout = nil
	cmd.Stderr = errFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		errFile.Close()
		os.Remove(idFile + ".stderr")
		return nil, err
	}
	sp := &serveProcess{cmd: cmd, exited: make(chan struct{}), stderrFile: errFile}
	go func() {
		_ = cmd.Wait()
		// Keep the log when the serve wrote anything to stderr (crash
		// evidence); drop the empty file left behind by clean runs.
		if info, statErr := errFile.Stat(); statErr == nil && info.Size() == 0 {
			os.Remove(errFile.Name())
		}
		errFile.Close()
		close(sp.exited)
	}()
	return sp, nil
}

func waitForRun6Socket(path string, sp *serveProcess, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case <-sp.exited:
			return fmt.Errorf("ai6 serve process exited during startup (see serve stderr log %s)", sp.stderrFile.Name())
		default:
		}
		if _, err := os.Stat(path); err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for ai6 ACP socket at %s", path)
}

// ResolveBackend locates the installed TinyActor backend next to the frontend.
func ResolveBackend(executable string) (string, error) {
	return resolveRun6Backend("", executable)
}
