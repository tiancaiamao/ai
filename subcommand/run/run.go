package run

import (
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/tiancaiamao/ai/internal/frontend/protocol"
	"github.com/tiancaiamao/ai/internal/frontend/transport"
	tui "github.com/tiancaiamao/ai/subcommand/run/tui"
)

// --- runModel: watchModel + user input ---

// runModel extends the watch TUI with user input support.
// It embeds watchModel for event rendering and adds a text input
// for sending messages to the agent via ACP.
type runModel struct {
	watchModel
	client    *protocol.ACPClient
	sessionID string
	inputMode bool // true when user is typing a message
	inputBuf  *strings.Builder
}

func newRunModel(runID string, client *protocol.ACPClient, sessionID string) runModel {
	return runModel{
		watchModel: newWatchModelForACP("ai run", runID),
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

// AttachTUI connects to a running ai6 serve over ACP and runs the interactive
// TUI. The serve lifecycle is owned by the airun launcher script; this is the
// whole client side. It returns the exit code: 1 when the run finished in a
// failed state (run.json status), 0 otherwise.
func AttachTUI(runID, socketPath, inputText string) int {
	client, sid, err := connectACP(socketPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: cannot attach to ai6 agent: %v\n", err)
		return 1
	}
	if inputText != "" {
		if err := client.PromptAsync(sid, inputText); err != nil {
			fmt.Fprintf(os.Stderr, "warn: failed to send initial input: %v\n", err)
		}
	}
	model := newRunModel(runID, client, sid)
	p := tea.NewProgram(model, tea.WithAltScreen())
	go model.consumeACP(client.Updates(), p)
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
	}
	if m, err := tui.LoadRunMeta(tui.RunMetaPath("", runID)); err == nil && m.Status == tui.StatusFailed {
		return 1
	}
	return 0
}

func connectACP(path string) (*protocol.ACPClient, string, error) {
	// #552: a backend that just bound its socket may accept the handshake
	// connection before its dispatcher is ready and then never service it.
	// Reconnect from scratch instead of hanging on a stranded connection.
	return protocol.ConnectACPResilient(func() (protocol.Conn, error) {
		return transport.DialUnix(path)
	}, 3, 10*time.Second)
}