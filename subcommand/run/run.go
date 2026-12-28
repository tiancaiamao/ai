package run

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/tiancaiamao/ai/internal/frontend/protocol"
	"github.com/tiancaiamao/ai/internal/frontend/transport"
	tui "github.com/tiancaiamao/ai/subcommand/run/tui"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// ServeConfig holds the shared configuration for `ai serve`, `ai run` and
// `ai acp`.
type ServeConfig struct {
	Session      string
	SystemPrompt string
	Timeout      time.Duration
	HTTP         string
	Name         string
	Role         string
	Model        string
	AgentConfig  string // path to agent.yaml; takes precedence over Role
	IDFile       string // write run ID here once the ACP server is live
}

// ServeSubcommand starts the agent in this process. The ACP server runs over
// a transport.Hub served on a unix socket, so local clients (`ai watch`,
// `ai send`, the `ai run` TUI) attach via ACP while the control client keeps
// one long-lived connection for the initial prompt and the events.jsonl
func waitForRunMeta(hint string, idFile string, sp *serveProcess, timeout time.Duration) (*tui.RunMeta, error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case <-sp.exited:
			return nil, fmt.Errorf("serve process exited during startup (see %s)", hint)
		default:
		}
		data, err := os.ReadFile(idFile)
		if err == nil {
			id := strings.TrimSpace(string(data))
			if id != "" {
				meta, err := tui.LoadRunMeta(tui.RunMetaPath("", id))
				if err == nil {
					return meta, nil
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil, fmt.Errorf("timed out waiting for serve process to start (see %s)", hint)
}

type serveProcess struct {
	cmd        *exec.Cmd
	meta       *tui.RunMeta
	exited     chan struct{}
	stderrFile *os.File
}

// stop signals the serve process to shut down (SIGTERM, then SIGKILL) and
// waits for it to exit.
func (sp *serveProcess) stop() {
	if sp.cmd.Process == nil {
		return
	}
	_ = sp.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-sp.exited:
	case <-time.After(5 * time.Second):
		_ = sp.cmd.Process.Signal(syscall.SIGKILL)
	}
	<-sp.exited
}

// wait reaps the serve subprocess.
func (sp *serveProcess) wait() {
	<-sp.exited
}

// --- runModel: watchModel + user input ---

// runModel extends the watch TUI with user input support.
// It embeds watchModel for event rendering and adds a text input
// for sending messages to the agent via ACP.
type runModel struct {
	watchModel
	meta      *tui.RunMeta
	client    *protocol.ACPClient
	sessionID string
	inputMode bool // true when user is typing a message
	inputBuf  *strings.Builder
}

func newRunModel(meta *tui.RunMeta, client *protocol.ACPClient, sessionID string) runModel {
	return runModel{
		watchModel: newWatchModelForACP("ai run", meta.ID),
		meta:       meta,
		client:     client,
		sessionID:  sessionID,
		inputBuf:   &strings.Builder{},
	}
}

func (m runModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if msg, ok := msg.(tea.KeyMsg); ok {
		// q/ctrl+c always quit, even mid-input.
		switch msg.String() {
		case "q", "ctrl+c":
			m.client.Close()
			return m, tea.Quit
		}

		// Handle input mode: user is typing a message.
		if m.inputMode {
			switch msg.Type {
			case tea.KeyEnter:
				// Send the message.
				text := m.inputBuf.String()
				m.inputBuf.Reset()
				m.inputMode = false
				if text != "" {
					if err := m.client.PromptAsync(m.sessionID, text); err != nil {
						m.appendContent(errStyle.Render("ai: send failed: " + err.Error()))
						m.syncIfDirty()
					} else {
						// The user text arrives via the server's
						// user_message_chunk broadcast; no local echo needed.
						m.syncIfDirty()
					}
				}
				return m, nil
			case tea.KeyEsc:
				// Cancel input.
				m.inputBuf.Reset()
				m.inputMode = false
				return m, nil
			case tea.KeyBackspace:
				// Remove last rune from input buffer.
				runes := []rune(m.inputBuf.String())
				if len(runes) > 0 {
					m.inputBuf.Reset()
					m.inputBuf.WriteString(string(runes[:len(runes)-1]))
				}
				return m, nil
			default:
				// Append typed character to input buffer.
				m.inputBuf.WriteString(msg.String())
				return m, nil
			}
		}

		// Normal mode: enter input mode.
		if msg.String() == "i" || msg.String() == ":" {
			m.inputMode = true
			return m, nil
		}
	}

	// Delegate to watchModel for event processing and navigation.
	// (Also closes the client when the ACP stream ends.)
	w, cmd := m.watchModel.Update(msg)
	m.watchModel = w.(watchModel)
	if _, closed := msg.(acpStreamClosedMsg); closed {
		m.client.Close()
	}
	return m, cmd
}

func (m runModel) View() string {
	// Build status bar.
	status := fmt.Sprintf(" ai run | run %s | %s", m.runID, m.mode)
	if m.inputMode {
		input := m.inputBuf.String()
		if input == "" {
			status += " | : " // show prompt cursor
		} else {
			status += " | " + input
		}
		status = statusBar.Render(status)
	} else {
		status += " | press i to input, q to quit"
		status = statusBar.Render(status)
	}

	if !m.ready {
		return "\n  Starting...\n"
	}

	return m.viewport.View() + "\n" + status
}

func connectACP(path string) (*protocol.ACPClient, string, error) {
	// #552: a backend that just bound its socket may accept the handshake
	// connection before its dispatcher is ready and then never service it.
	// Reconnect from scratch instead of hanging on a stranded connection.
	return protocol.ConnectACPResilient(func() (protocol.Conn, error) {
		return transport.DialUnix(path)
	}, 3, 10*time.Second)
}
