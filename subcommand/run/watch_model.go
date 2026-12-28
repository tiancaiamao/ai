package run

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	ansi "github.com/charmbracelet/x/ansi"

	"github.com/tiancaiamao/ai/internal/frontend/protocol"
	tui "github.com/tiancaiamao/ai/subcommand/run/tui"
)

// --- Styles ---

var (
	metaStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("243")).Italic(true)
	toolStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("86")).Bold(true)
	errStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true)
	sessStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Bold(true).Underline(true)
	thinkingStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("99")).Italic(true)
	aiStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("243")).Italic(true)
	statusBar     = lipgloss.NewStyle().
			Foreground(lipgloss.Color("252")).
			Background(lipgloss.Color("57")).
			Padding(0, 1)
)

// --- Messages ---

// acpEventMsg is a tea.Msg delivered for each ACP session/update received
// from the agent (via a live ACP client connection).
type acpEventMsg struct {
	u protocol.ACPUpdate
}

// acpStreamClosedMsg is a tea.Msg delivered when the ACP connection is closed
// (the agent process exited).
type acpStreamClosedMsg struct{}

// --- Model ---

type watchModel struct {
	viewport   viewport.Model
	ready      bool
	err        error
	width      int
	height     int
	mode       string // "live"
	runID      string
	statusLine string
	label      string // "ai run" or "ai watch"
	p          *tea.Program

	// Content management (line-buffered, incremental wrapping).
	// - rawParas stores completed raw paragraphs (for resize re-wrap), capped.
	// - pendingRaw accumulates the current in-progress text_delta stream.
	// - wrappedLines stores pre-wrapped lines from completed paragraphs.
	rawParas     []string
	pendingRaw   *strings.Builder
	wrappedLines []string
	maxWrapped   int // max wrapped lines before dropping oldest (0 = unlimited)
	// pendingFlushThreshold is the byte size at which pendingRaw is flushed
	// early to avoid O(N²) wrapping of a single long paragraph.
	pendingFlushThreshold int

	// Streaming state: tracks current role prefix for inline content.
	// Role prefix printed once when role changes, then text appended inline
	currentRole  string
	inlineActive bool
	dirty        bool
	showPrefixes bool // whether to show "role: " prefixes (default true)
	showThinking bool // whether to show thinking content
	showTools    bool // whether to show tool content
	quitOnStream bool // quit the TUI when the ACP stream closes (ai watch)
}

func newWatchModelForACP(label, runID string) watchModel {
	return watchModel{
		label:                 label,
		runID:                 runID,
		mode:                  "live",
		statusLine:            fmt.Sprintf("%s | run %s | live", label, runID),
		pendingRaw:            &strings.Builder{},
		showPrefixes:          true,
		showThinking:          true,
		showTools:             true,
		maxWrapped:            5000,
		pendingFlushThreshold: 2000,
	}
}

// scrollStep is the number of columns to scroll horizontally.
const scrollStep = 6

// wrapContent wraps the raw content string to the given width,
// preserving ANSI escape codes. Each line is wrapped independently.
func wrapContent(raw string, width int) string {
	if width <= 0 {
		return raw
	}
	lines := strings.Split(raw, "\n")
	var b strings.Builder
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		if line == "" {
			continue
		}
		b.WriteString(ansi.Wrap(line, width, ""))
	}
	return b.String()
}

// wrapWidth returns the effective wrapping width, with a fallback for the
// case where the terminal size has not been received yet (width <= 0).
func (m *watchModel) wrapWidth() int {
	if m.width <= 0 {
		return 80
	}
	return m.width
}

// wrapAndAppend wraps a raw paragraph at the current width and appends the
// resulting lines to wrappedLines.
func (m *watchModel) wrapAndAppend(raw string) {
	wrapped := ansi.Wrap(raw, m.wrapWidth(), "")
	for _, line := range strings.Split(wrapped, "\n") {
		m.wrappedLines = append(m.wrappedLines, line)
	}
}

// syncContent pushes the current content to the viewport and scrolls to the bottom.
func (m *watchModel) syncContent() {
	if !m.ready {
		return
	}

	var content string
	if len(m.wrappedLines) > 0 {
		content = strings.Join(m.wrappedLines, "\n")
	}

	// If there's in-progress inline text, wrap it and append.
	if m.pendingRaw.Len() > 0 {
		if content != "" {
			content += "\n"
		}
		content += ansi.Wrap(m.pendingRaw.String(), m.wrapWidth(), "")
	}

	m.viewport.SetContent(content)
	m.viewport.GotoBottom()
}

// appendContent writes a complete, non-inline line to the content buffer.
// This is used for tool events, meta messages, etc.
func (m *watchModel) appendContent(text string) {
	m.endInline() // flush any pending inline text

	m.rawParas = append(m.rawParas, text)
	m.wrapAndAppend(text)
	m.capContent()

	m.dirty = true
}

// appendInline appends text to the current inline stream.
// The text is accumulated in pendingRaw and wrapped-on-demand by syncContent.
// If pendingRaw exceeds pendingFlushThreshold, it is flushed early to
// wrappedLines to avoid O(N²) wrapping of a single long paragraph.
func (m *watchModel) appendInline(text string) {
	m.pendingRaw.WriteString(text)
	if m.pendingFlushThreshold > 0 && m.pendingRaw.Len() >= m.pendingFlushThreshold {
		m.flushPendingInline()
	}
	m.dirty = true
}

// flushPendingInline moves the current pendingRaw content to rawParas and
// wrappedLines as a completed paragraph, then resets pendingRaw.
// inlineActive is NOT changed — the caller continues appending to the new
// (empty) pendingRaw as part of the same inline stream.
func (m *watchModel) flushPendingInline() {
	if m.pendingRaw.Len() == 0 {
		return
	}
	raw := m.pendingRaw.String()
	m.pendingRaw.Reset()
	m.rawParas = append(m.rawParas, raw)
	m.wrapAndAppend(raw)
	m.capContent()
}

// syncIfDirty flushes pending content changes to the viewport.
// Call this at the end of processing a batch of events (e.g. after processEvent).
func (m *watchModel) syncIfDirty() {
	if m.dirty {
		m.dirty = false
		m.syncContent()
	}
}

// ensureRole transitions the streaming role.
// If the role changes, it ends the current inline stream, prints a newline,
// and starts a new line with the role prefix (if showPrefixes is on).
// Returns false if this role's content should be suppressed.
func (m *watchModel) ensureRole(role string) bool {
	// Check visibility
	switch role {
	case "thinking":
		if !m.showThinking {
			return false
		}
	case "tool":
		if !m.showTools {
			return false
		}
	}

	if m.currentRole == role && m.inlineActive {
		return true // same role, continue inline
	}

	// Role changed — end previous inline, start new role prefix
	m.endInline()

	if m.showPrefixes && role != "" {
		var styled string
		switch role {
		case "assistant":
			styled = role + ": "
		case "thinking":
			styled = thinkingStyle.Render(role) + ": "
		case "tool":
			styled = toolStyle.Render(role) + ": "
		case "ai":
			styled = aiStyle.Render(role) + ": "
		default:
			styled = role + ": "
		}
		m.pendingRaw.WriteString(styled)
	}

	m.currentRole = role
	m.inlineActive = true
	return true
}

// endInline finishes the current inline stream (if any) with a newline.
// It flushes any accumulated pendingRaw to rawParas and wrappedLines as a
// completed paragraph. If pendingRaw is empty, an empty line is still added
// to preserve paragraph spacing.
func (m *watchModel) endInline() {
	if m.inlineActive {
		if m.pendingRaw.Len() > 0 {
			raw := m.pendingRaw.String()
			m.pendingRaw.Reset()
			m.rawParas = append(m.rawParas, raw)
			m.wrapAndAppend(raw)
		} else {
			// Preserve empty paragraph as a blank line.
			m.rawParas = append(m.rawParas, "")
			m.wrappedLines = append(m.wrappedLines, "")
		}
		m.capContent()

		m.inlineActive = false
		m.currentRole = ""
		m.dirty = true
	}
}

// rebuildWrappedLines re-wraps all completed raw paragraphs from rawParas
// and rebuilds wrappedLines. This is called on terminal resize (rare).
// It does NOT touch pendingRaw — the current inline text is preserved
// and will be wrapped by syncContent on the next update cycle.
func (m *watchModel) rebuildWrappedLines() {
	m.wrappedLines = nil

	for _, para := range m.rawParas {
		m.wrapAndAppend(para)
	}
	m.capContent()

	// Update viewport with rebuilt content.
	m.syncContent()
}

// capContent trims both wrappedLines and rawParas to their respective limits
// by dropping the oldest entries. This bounds memory usage and ensures resize
// cost is proportional to maxWrapped, not total session output.
func (m *watchModel) capContent() {
	if m.maxWrapped <= 0 {
		return
	}
	if len(m.wrappedLines) > m.maxWrapped {
		n := len(m.wrappedLines) - m.maxWrapped
		m.wrappedLines = m.wrappedLines[n:]
	}
	// Cap rawParas to the same limit. Each para produces ≥1 wrapped line,
	// so this ensures rawParas never exceeds wrappedLines in count.
	if len(m.rawParas) > m.maxWrapped {
		m.rawParas = m.rawParas[len(m.rawParas)-m.maxWrapped:]
	}
}

// rawText returns the full raw text (completed paragraphs + pending inline).
// Used for testing and debugging.
func (m *watchModel) rawText() string {
	var parts []string
	parts = append(parts, m.rawParas...)
	if m.pendingRaw.Len() > 0 {
		parts = append(parts, m.pendingRaw.String())
	}
	return strings.Join(parts, "\n")
}

func (m watchModel) Init() tea.Cmd { return nil }

func (m watchModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "left", "h":
			m.viewport.ScrollLeft(scrollStep)
			return m, nil
		case "right", "l":
			m.viewport.ScrollRight(scrollStep)
			return m, nil
		case "ctrl+f":
			m.viewport.PageDown()
			return m, nil
		case "ctrl+b":
			m.viewport.PageUp()
			return m, nil
		}

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		headerHeight := 1 // status bar
		if !m.ready {
			m.viewport = viewport.New(msg.Width, msg.Height-headerHeight)
			m.ready = true
		} else {
			m.viewport.Width = msg.Width
			m.viewport.Height = msg.Height - headerHeight
		}
		// Re-wrap all content at the new width (one-time cost on resize).
		m.rebuildWrappedLines()

	case acpEventMsg:
		formatted := tui.ParseACPUpdate(msg.u)
		if formatted == nil {
			return m, nil
		}
		m.processEvent(formatted)
		m.syncIfDirty()
		m.updateStatus()
		return m, nil

	case acpStreamClosedMsg:
		// The agent process exited — leave the TUI.
		return m, tea.Quit

	case errMsg:
		m.err = msg.err
		return m, tea.Quit
	}

	var cmd tea.Cmd
	m.viewport, cmd = m.viewport.Update(msg)
	return m, cmd
}

// errMsg is a tea.Msg delivered when the TUI hits a fatal error.
type errMsg struct {
	err error
}

func (m *watchModel) updateStatus() {
	m.statusLine = fmt.Sprintf("%s | run %s | %s | %d lines", m.label, m.runID, m.mode, len(m.wrappedLines))
}

func (m watchModel) View() string {
	if !m.ready {
		return fmt.Sprintf("%s | run %s | loading...\n", m.label, m.runID)
	}
	return m.viewport.View() + "\n" + statusBar.Render(m.statusLine)
}

// --- Subcommand entry point ---

func (m *watchModel) consumeACP(updates <-chan protocol.ACPUpdate, p *tea.Program) {
	for u := range updates {
		p.Send(acpEventMsg{u: u})
	}
	if m.quitOnStream {
		p.Send(acpStreamClosedMsg{})
	}
}

func (m *watchModel) processEvent(f *tui.FormattedEvent) {
	if f == nil {
		return
	}

	switch f.Kind {
	case tui.KindText:
		// Text content (assistant or user) — stream inline with role prefix
		role := f.Role
		if role == "" {
			role = "assistant"
		}
		if m.ensureRole(role) {
			m.appendInline(f.Text)
		}

	case tui.KindThinking:
		// Thinking delta — stream inline with role prefix
		if m.ensureRole("thinking") {
			m.appendInline(thinkingStyle.Render(f.Text))
		}

	case tui.KindTool:
		// Tool events — one line per event, prefixed
		m.endInline()
		m.appendContent(toolStyle.Render(f.Text))

	case tui.KindResponse:
		// Slash command response — one line
		m.endInline()
		if strings.Contains(f.Text, "failed") || strings.Contains(f.Text, "error") {
			m.appendContent(errStyle.Render(f.Text))
		} else {
			m.appendContent(metaStyle.Render(f.Text))
		}

	case tui.KindMeta:
		// System messages (ai: agent started, compaction, etc.)
		m.endInline()
		if strings.Contains(f.Text, "failed") || strings.Contains(f.Text, "error") {
			m.appendContent(errStyle.Render(f.Text))
		} else {
			m.appendContent(aiStyle.Render(f.Text))
		}

	case tui.KindSessionSwitch:
		m.endInline()
		m.appendContent(sessStyle.Render(f.Text))

	default:
		m.endInline()
		m.appendContent(f.Text)
	}
}
