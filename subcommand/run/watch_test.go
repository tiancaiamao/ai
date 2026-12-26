package run

import (
	"bytes"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	protocol "github.com/tiancaiamao/ai/pkg/protocol"
	tui "github.com/tiancaiamao/ai/subcommand/run/tui"
)

func TestWrapContent_PlainTextShortLine(t *testing.T) {
	// Line shorter than width — no wrapping.
	input := "hello world"
	got := wrapContent(input, 80)
	if got != input {
		t.Errorf("expected %q, got %q", input, got)
	}
}

func TestWrapContent_PlainTextLongLine(t *testing.T) {
	// Line longer than width — should be wrapped.
	input := strings.Repeat("abcdefghij ", 10) // 110 chars
	got := wrapContent(input, 40)
	for _, line := range strings.Split(got, "\n") {
		// Each wrapped line should be at most ~40 visible chars.
		// We allow some slack since word boundaries may not align exactly.
		visible := stripAnsi(line)
		if len(visible) > 50 {
			t.Errorf("wrapped line too long (%d chars): %q", len(visible), visible)
		}
	}
}

func TestWrapContent_MultipleLines(t *testing.T) {
	// Multiple short lines — should remain unchanged.
	input := "line1\nline2\nline3"
	got := wrapContent(input, 80)
	if got != input {
		t.Errorf("expected %q, got %q", input, got)
	}
}

func TestWrapContent_EmptyString(t *testing.T) {
	got := wrapContent("", 80)
	if got != "" {
		t.Errorf("expected empty string, got %q", got)
	}
}

func TestWrapContent_ZeroWidth(t *testing.T) {
	input := "some text"
	got := wrapContent(input, 0)
	if got != input {
		t.Errorf("expected %q with zero width, got %q", input, got)
	}
}

func TestWrapContent_WithANSI(t *testing.T) {
	// ANSI styled text should be preserved and wrapped correctly.
	// Simulate a styled line (lipgloss output).
	styled := "\x1b[36m" + strings.Repeat("tool output line ", 10) + "\x1b[0m"
	got := wrapContent(styled, 40)

	// The result should still contain the ANSI codes.
	if !strings.Contains(got, "\x1b[36m") {
		t.Error("expected ANSI escape code \\x1b[36m to be preserved")
	}
	if !strings.Contains(got, "\x1b[0m") {
		t.Error("expected ANSI reset \\x1b[0m to be preserved")
	}

	// Should have been wrapped into multiple lines.
	if !strings.Contains(got, "\n") {
		t.Error("expected wrapped content to contain newlines")
	}
}

func TestWrapContent_MixedANSIAndPlain(t *testing.T) {
	// Mix of styled and plain lines.
	input := "plain line\n\x1b[31mred styled line that is quite long and should be wrapped at word boundaries\x1b[0m\nanother plain"
	got := wrapContent(input, 30)

	lines := strings.Split(got, "\n")
	if len(lines) < 3 {
		t.Errorf("expected at least 3 lines, got %d: %q", len(lines), got)
	}
}

func TestWrapContent_CJKWideCharacters(t *testing.T) {
	// CJK characters are double-width, wrapping should account for that.
	input := strings.Repeat("你好世界", 10) // 40 wide chars = 80 visible columns
	got := wrapContent(input, 40)

	// Should have been wrapped.
	if !strings.Contains(got, "\n") {
		t.Error("expected CJK content to be wrapped")
	}
}

func TestWrapContent_PreservesTrailingNewlines(t *testing.T) {
	// Content ending with newline should be handled.
	input := "line1\nline2\n"
	got := wrapContent(input, 80)
	// The trailing newline produces an empty string after split, which is skipped.
	if !strings.HasPrefix(got, "line1\nline2") {
		t.Errorf("expected preserved content, got %q", got)
	}
}

func TestProcessEvent_LiveThinkingDelta_RendersImmediately(t *testing.T) {
	m := newWatchModelForACP("ai run", "test")
	m.mode = "live"

	// A short delta without sentence boundary should still be visible immediately.
	m.processEvent(&tui.FormattedEvent{
		Kind: tui.KindThinking,
		Role: "thinking",
		Text: "abc",
		Raw:  "abc",
	})

	out := m.rawText()
	if !strings.Contains(out, "thinking: ") {
		t.Fatalf("expected thinking prefix, got %q", out)
	}
	if !strings.Contains(out, "abc") {
		t.Fatalf("expected delta content rendered immediately, got %q", out)
	}
}

func textChunk(t string) protocol.ACPUpdate {
	return protocol.ACPUpdate{SessionUpdate: "agent_message_chunk", Content: map[string]any{"text": t}}
}

func turnEnd() protocol.ACPUpdate {
	return protocol.ACPUpdate{SessionUpdate: "_turn_end", Meta: map[string]any{"success": true}}
}

func updateChan(us ...protocol.ACPUpdate) <-chan protocol.ACPUpdate {
	ch := make(chan protocol.ACPUpdate, len(us))
	for _, u := range us {
		ch <- u
	}
	close(ch)
	return ch
}

// captureStd captures stdout and stderr into buffers until restore is called.
func captureStd(t *testing.T) (*bytes.Buffer, *bytes.Buffer, func()) {
	t.Helper()
	oldStdout, oldStderr := os.Stdout, os.Stderr
	rOut, wOut, _ := os.Pipe()
	rErr, wErr, _ := os.Pipe()
	os.Stdout, os.Stderr = wOut, wErr
	var stdout, stderrBuf bytes.Buffer
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); io.Copy(&stdout, rOut) }()
	go func() { defer wg.Done(); io.Copy(&stderrBuf, rErr) }()
	restore := func() {
		wOut.Close()
		wErr.Close()
		os.Stdout, os.Stderr = oldStdout, oldStderr
		wg.Wait()
	}
	return &stdout, &stderrBuf, restore
}

func TestFollowWatchExitCode(t *testing.T) {
	tests := []struct {
		name   string
		result followWatchResult
		want   int
	}{
		{name: "completed", result: followWatchResult{ended: true}, want: 0},
		{name: "done reason", result: followWatchResult{ended: true, endReason: "done"}, want: 0},
		{name: "max turns reason", result: followWatchResult{ended: true, endReason: "max_turns"}, want: 0},
		{name: "error reason", result: followWatchResult{ended: true, endReason: "error"}, want: 3},
		{name: "timeout wins over error reason", result: followWatchResult{timedOut: true, ended: true, endReason: "error"}, want: 2},
		{name: "timeout", result: followWatchResult{timedOut: true}, want: 2},
		{name: "stream closed", result: followWatchResult{}, want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := followWatchExitCode(tt.result); got != tt.want {
				t.Fatalf("followWatchExitCode(%+v) = %d, want %d", tt.result, got, tt.want)
			}
		})
	}
}

func TestTurnEndReason(t *testing.T) {
	tests := []struct {
		name string
		meta any
		want string
	}{
		{name: "reason error", meta: map[string]any{"reason": "error"}, want: "error"},
		{name: "reason done", meta: map[string]any{"reason": "done"}, want: "done"},
		{name: "reason max turns", meta: map[string]any{"reason": "max_turns"}, want: "max_turns"},
		{name: "success false", meta: map[string]any{"success": false}, want: "error"},
		{name: "error message", meta: map[string]any{"error": "network failure"}, want: "error"},
		{name: "success true", meta: map[string]any{"success": true}, want: ""},
		{name: "missing meta", meta: nil, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u := protocol.ACPUpdate{SessionUpdate: "_turn_end", Meta: tt.meta}
			if got := turnEndReason(u); got != tt.want {
				t.Fatalf("turnEndReason(%v) = %q, want %q", tt.meta, got, tt.want)
			}
		})
	}
}

func TestPrettyEvent(t *testing.T) {
	tests := []struct {
		name string
		meta any
		want string
	}{
		{name: "error", meta: map[string]any{"reason": "error"}, want: "ai: turn ended with error"},
		{name: "error with message", meta: map[string]any{"reason": "error", "error": "connection reset by peer"}, want: "ai: turn ended with error: connection reset by peer"},
		{name: "done", meta: map[string]any{"reason": "done"}, want: "ai: turn complete"},
		{name: "max turns", meta: map[string]any{"reason": "max_turns"}, want: "ai: turn complete"},
		{name: "failed without reason", meta: map[string]any{"success": false, "error": "network failure"}, want: "ai: turn ended with error: network failure"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u := protocol.ACPUpdate{SessionUpdate: "_turn_end", Meta: tt.meta}
			evt := prettyEvent(u)
			if evt == nil {
				t.Fatal("prettyEvent returned nil")
			}
			if evt.Kind != tui.KindMeta {
				t.Fatalf("prettyEvent kind = %q, want %q", evt.Kind, tui.KindMeta)
			}
			if evt.Text != tt.want {
				t.Fatalf("prettyEvent text = %q, want %q", evt.Text, tt.want)
			}
		})
	}
}

func TestPrettyEvent_NonTurnEndWithReasonUnaffected(t *testing.T) {
	u := protocol.ACPUpdate{SessionUpdate: "_loop_guard", Meta: map[string]any{"reason": "error"}}
	if got := prettyEvent(u); got == nil || got.Text == "ai: turn ended with error" {
		t.Fatalf("non-turn-end event was overridden: %+v", got)
	}
}

func TestFollowWatchSummaryWithReason_ErrorTurnEnd(t *testing.T) {
	updates := updateChan(
		textChunk("partial "),
		textChunk("answer"),
		protocol.ACPUpdate{SessionUpdate: "_turn_end", Meta: map[string]any{"reason": "error"}},
		textChunk("should not appear"),
	)

	stdout, _, restore := captureStd(t)
	ended, reason := followWatchSummaryWithReason(updates, 0, true)
	restore()
	if !ended {
		t.Fatal("followWatchSummaryWithReason did not report ended")
	}
	if reason != "error" {
		t.Fatalf("end reason = %q, want error", reason)
	}
	if got := stdout.String(); got != "partial answer\n" {
		t.Fatalf("summary output = %q, want %q", got, "partial answer\n")
	}
}

func TestFollowWatchSummary_ExitsOnTurnEnd_IgnoresLaterUpdates(t *testing.T) {
	// followWatchSummary must stop processing at _turn_end, even if

	// more updates arrive on the channel afterwards.
	updates := updateChan(
		textChunk("hello "),
		textChunk("world"),
		turnEnd(),
		textChunk("should not appear"),
	)

	stdout, stderrBuf, restore := captureStd(t)
	done := make(chan struct{})
	go func() {
		followWatchSummary(updates, 0)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		restore()
		t.Fatal("followWatchSummary did not exit on _turn_end within 2s")
	}
	restore()

	if !strings.Contains(stdout.String(), "hello world") {
		t.Errorf("expected stdout to contain 'hello world', got %q", stdout.String())
	}
	if strings.Contains(stdout.String(), "should not appear") {
		t.Error("should not have processed updates after _turn_end")
	}
	if !strings.Contains(stderrBuf.String(), "__seq:3") {
		t.Errorf("expected stderr to contain '__seq:3', got %q", stderrBuf.String())
	}
}

func TestFollowWatchSummary_ExitsOnTurnEnd(t *testing.T) {
	updates := updateChan(textChunk("done"), turnEnd())

	stdout, stderrBuf, restore := captureStd(t)
	done := make(chan struct{})
	go func() {
		followWatchSummary(updates, 0)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		restore()
		t.Fatal("followWatchSummary did not exit on _turn_end")
	}
	restore()

	if !strings.Contains(stdout.String(), "done") {
		t.Errorf("expected stdout to contain 'done', got %q", stdout.String())
	}
	if !strings.Contains(stderrBuf.String(), "__seq:2") {
		t.Errorf("expected stderr to contain '__seq:2', got %q", stderrBuf.String())
	}
}

func TestFollowWatchSummaryUntilTurnEnd_IgnoresReplayCompletion(t *testing.T) {
	updates := make(chan protocol.ACPUpdate, 3)
	updates <- protocol.ACPUpdate{SessionUpdate: protocol.ACPUpdateSessionLoadEnd}
	updates <- textChunk("live")
	updates <- turnEnd()
	close(updates)

	stdout, stderrBuf, restore := captureStd(t)
	done := make(chan bool, 1)
	go func() {
		done <- followWatchSummaryWithReplay(updates, 0, false)
	}()
	select {
	case ended := <-done:
		restore()
		if !ended {
			t.Fatal("followWatchSummaryUntilTurnEnd reported an incomplete turn")
		}
	case <-time.After(2 * time.Second):
		restore()
		t.Fatal("followWatchSummaryUntilTurnEnd did not exit on _turn_end")
	}

	if !strings.Contains(stdout.String(), "live") {
		t.Errorf("expected live turn text, got %q", stdout.String())
	}
	if !strings.Contains(stderrBuf.String(), "__seq:2") {
		t.Errorf("expected stderr to contain '__seq:2', got %q", stderrBuf.String())
	}
}

func TestFollowWatchSummary_ExitsOnReplayComplete(t *testing.T) {
	// A successful session/load completes replay without sending _turn_end.
	updates := updateChan(textChunk("replayed"), protocol.ACPUpdate{SessionUpdate: protocol.ACPUpdateSessionLoadEnd})

	stdout, stderrBuf, restore := captureStd(t)
	done := make(chan struct{})
	go func() {
		followWatchSummary(updates, 0)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		restore()
		t.Fatal("followWatchSummary did not exit when replay completed")
	}
	restore()

	if !strings.Contains(stdout.String(), "replayed") {
		t.Errorf("expected stdout to contain 'replayed', got %q", stdout.String())
	}
	if !strings.Contains(stderrBuf.String(), "__seq:1") {
		t.Errorf("expected stderr to contain '__seq:1', got %q", stderrBuf.String())
	}
}

func TestFollowWatchSummary_StreamEndsWithoutTurnEnd(t *testing.T) {
	// If the stream ends without _turn_end, should print whatever text was accumulated.
	updates := updateChan(textChunk("partial"))

	stdout, _, restore := captureStd(t)
	done := make(chan struct{})
	go func() {
		followWatchSummary(updates, 0)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		restore()
		t.Fatal("followWatchSummary did not exit when stream ended")
	}
	restore()

	if !strings.Contains(stdout.String(), "partial") {
		t.Errorf("expected stdout to contain 'partial', got %q", stdout.String())
	}
}

// stripAnsi removes ANSI escape sequences for measuring visible width.
func stripAnsi(s string) string {
	var result []byte
	inEscape := false
	for i := 0; i < len(s); i++ {
		if s[i] == '\x1b' {
			inEscape = true
			continue
		}
		if inEscape {
			if (s[i] >= 'a' && s[i] <= 'z') || (s[i] >= 'A' && s[i] <= 'Z') {
				inEscape = false
			}
			continue
		}
		result = append(result, s[i])
	}
	return string(result)
}

// --- TUI watch --timeout ---

type fakeQuitter struct {
	quitCalled atomic.Bool
}

func (f *fakeQuitter) Quit() { f.quitCalled.Store(true) }

func TestQuitAfterTimeout_FiresQuit(t *testing.T) {
	fq := &fakeQuitter{}
	quitAfterTimeout(fq, 20*time.Millisecond)

	deadline := time.Now().Add(2 * time.Second)
	for !fq.quitCalled.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !fq.quitCalled.Load() {
		t.Fatal("expected Quit to be called after the timeout duration")
	}
}

func TestQuitAfterTimeout_ZeroDisables(t *testing.T) {
	fq := &fakeQuitter{}
	quitAfterTimeout(fq, 0)
	time.Sleep(30 * time.Millisecond)
	if fq.quitCalled.Load() {
		t.Fatal("Quit must not be called when timeout is 0")
	}
}

func TestFollowWatchRecognizesTaskWake(t *testing.T) {
	updates := make(chan protocol.ACPUpdate, 1)
	updates <- protocol.ACPUpdate{SessionUpdate: "_task_wake_end", Meta: map[string]any{"origin": "task_wake", "turn_id": "w", "success": false, "error": "failed"}}
	close(updates)
	ended, reason := followWatchSummaryWithReason(updates, 0, false)
	if !ended || reason != "error" {
		t.Fatalf("wake end = %v, %q", ended, reason)
	}
	if evt := prettyEvent(protocol.ACPUpdate{SessionUpdate: "_task_wake_end", Meta: map[string]any{"success": true}}); evt == nil {
		t.Fatal("wake not displayed")
	}
}
