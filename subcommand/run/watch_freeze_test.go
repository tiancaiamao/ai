package run

import (
	"fmt"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Test 1: Dirty flag correctness — appendInline/appendContent/endInline
// set dirty but don't sync; syncIfDirty syncs exactly once.
// ---------------------------------------------------------------------------

func TestDirtyFlag_AppendSetsDirtyNotSync(t *testing.T) {
	m := watchModel{
		pendingRaw:            &strings.Builder{},
		showPrefixes:          true,
		showThinking:          true,
		showTools:             true,
		mode:                  "live",
		width:                 80,
		ready:                 true,
		dirty:                 false,
		maxWrapped:            5000,
		pendingFlushThreshold: 2000,
	}

	// appendInline should only set dirty, not sync viewport.
	m.appendInline("hello ")
	if !m.dirty {
		t.Fatal("appendInline should set dirty=true")
	}

	// appendContent should only set dirty.
	m.appendContent("world")
	if !m.dirty {
		t.Fatal("appendContent should set dirty=true")
	}

	// endInline should only set dirty.
	m.endInline()
	if !m.dirty {
		t.Fatal("endInline should set dirty=true")
	}

	// syncIfDirty syncs once and clears dirty.
	m.syncIfDirty()
	if m.dirty {
		t.Fatal("syncIfDirty should clear dirty")
	}

	// Content should have all appended text.
	got := m.rawText()
	if !strings.Contains(got, "hello ") || !strings.Contains(got, "world") {
		t.Errorf("content should contain both 'hello ' and 'world', got %q", got)
	}
}

// ---------------------------------------------------------------------------
// Test 2: syncContent is O(n) — proves that frequent calls cause slowdown.
//
// If syncContent is called on every append (old behavior), total cost is
// O(1 + 2 + ... + N) = O(N²). With dirty flag, it's called once per event = O(N).
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Test 3: Multiple appends coalesced — dirty flag only triggers one sync.
// ---------------------------------------------------------------------------

func TestDirtyFlag_CoalescesMultipleAppends(t *testing.T) {
	m := watchModel{
		pendingRaw:            &strings.Builder{},
		showPrefixes:          true,
		showThinking:          true,
		showTools:             true,
		mode:                  "live",
		width:                 80,
		ready:                 true,
		dirty:                 false,
		maxWrapped:            5000,
		pendingFlushThreshold: 2000,
	}

	// Simulate 50 streaming tokens (like thinking deltas).
	for i := 0; i < 50; i++ {
		m.appendInline("word ")
	}

	if !m.dirty {
		t.Fatal("expected dirty=true after 50 appendInline calls")
	}

	// One syncIfDirty clears all 50 appends.
	m.syncIfDirty()
	if m.dirty {
		t.Fatal("expected dirty=false after syncIfDirty")
	}

	// pendingRaw has the accumulated text (no endInline was called).
	got := m.pendingRaw.String()
	expected := strings.Repeat("word ", 50)
	if got != expected {
		t.Errorf("content mismatch: got %d chars, expected %d chars", len(got), len(expected))
	}
}

// ---------------------------------------------------------------------------
// ---------------------------------------------------------------------------
// Test 6: rebuildWrappedLines preserves empty lines after resize.
//
// Ensures that paragraphs which produce empty wrapped lines (e.g. from
// endInline with no content) are preserved on resize.
// ---------------------------------------------------------------------------

func TestRebuildWrappedLines_PreservesEmptyLines(t *testing.T) {
	m := watchModel{
		pendingRaw:            &strings.Builder{},
		showPrefixes:          false,
		mode:                  "live",
		width:                 80,
		ready:                 true,
		maxWrapped:            5000,
		pendingFlushThreshold: 2000,
	}

	// Simulate: line1, empty line, line2
	m.appendContent("line1")
	m.inlineActive = true
	m.endInline() // empty inline → produces blank line
	m.appendContent("line2")

	// Before resize: wrappedLines should have "line1", "", "line2".
	if len(m.wrappedLines) != 3 {
		t.Fatalf("expected 3 wrapped lines, got %d: %v", len(m.wrappedLines), m.wrappedLines)
	}
	if m.wrappedLines[1] != "" {
		t.Errorf("expected empty line at index 1, got %q", m.wrappedLines[1])
	}

	// Resize to a different width and rebuild.
	m.width = 60
	m.rebuildWrappedLines()

	// After resize: empty line should still be present.
	if len(m.wrappedLines) != 3 {
		t.Fatalf("expected 3 wrapped lines after resize, got %d: %v", len(m.wrappedLines), m.wrappedLines)
	}
	if m.wrappedLines[1] != "" {
		t.Errorf("expected empty line preserved after resize, got %q", m.wrappedLines[1])
	}
}

// ---------------------------------------------------------------------------
// Test 7: capContent caps both rawParas and wrappedLines.
// ---------------------------------------------------------------------------

func TestCapContent_LimitsGrowth(t *testing.T) {
	m := watchModel{
		pendingRaw: &strings.Builder{},
		mode:       "live",
		width:      80,
		ready:      true,
		maxWrapped: 5, // small limit for testing
	}

	for i := 0; i < 20; i++ {
		m.appendContent(fmt.Sprintf("line %d", i))
	}

	if len(m.wrappedLines) > m.maxWrapped {
		t.Errorf("wrappedLines exceeded max: got %d, max %d", len(m.wrappedLines), m.maxWrapped)
	}
	if len(m.rawParas) > m.maxWrapped {
		t.Errorf("rawParas exceeded max: got %d, max %d", len(m.rawParas), m.maxWrapped)
	}
	// Most recent content should be retained.
	if !strings.Contains(m.wrappedLines[len(m.wrappedLines)-1], "line 19") {
		t.Errorf("expected most recent line retained, got %v", m.wrappedLines)
	}
}

// ---------------------------------------------------------------------------
// Test 8: appendInline flushes early when pendingRaw exceeds threshold.
// ---------------------------------------------------------------------------

func TestAppendInline_EarlyFlush(t *testing.T) {
	m := watchModel{
		pendingRaw:            &strings.Builder{},
		mode:                  "live",
		width:                 80,
		ready:                 true,
		maxWrapped:            5000,
		pendingFlushThreshold: 20, // very small threshold
	}
	m.inlineActive = true
	m.currentRole = "assistant"

	// Append enough text to trigger early flush.
	for i := 0; i < 10; i++ {
		m.appendInline("abcdefghij") // 10 chars each
	}

	// After early flush, pendingRaw should be small (< last chunk).
	if m.pendingRaw.Len() >= 20 {
		t.Errorf("expected pendingRaw to be flushed early, got len=%d", m.pendingRaw.Len())
	}
	// wrappedLines should have content from flushed paragraphs.
	if len(m.wrappedLines) == 0 {
		t.Error("expected wrappedLines to have flushed content")
	}
	// rawParas should have the flushed paragraph(s).
	if len(m.rawParas) == 0 {
		t.Error("expected rawParas to have flushed paragraph(s)")
	}
}
