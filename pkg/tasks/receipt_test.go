package tasks

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestCompletionReceiptSuppressesDeliveryWithoutHidingResult(t *testing.T) {
	root := t.TempDir()
	r := NewRegistry(root, "")
	checkCandidates := func(ids ...string) {
		t.Helper()
		rows, err := r.HandedOffTerminal()
		if err != nil || len(rows) != len(ids) {
			t.Fatalf("completion candidates: %+v, %v; want %v", rows, err, ids)
		}
		for i, id := range ids {
			if rows[i].ID != id || rows[i].CallID != "bash-42" || rows[i].Status != Exited {
				t.Fatalf("unexpected candidate for %s: %+v", id, rows[i])
			}
		}
	}
	checkCandidates()
	for i, tc := range []struct {
		status Status
		route  Route
	}{
		{Exited, HandedOff}, {Exited, Foreground}, {Unknown, HandedOff}, {Exited, ""},
	} {
		id := fmt.Sprintf("%032x", i)
		dir := recordedTask(t, r, id, "bash-42", tc.status)
		if tc.route != "" {
			if err := writeJSON(dir, "route.json", map[string]Route{"route": tc.route}); err != nil {
				t.Fatal(err)
			}
		}
	}
	id := fmt.Sprintf("%032x", 0)
	checkCandidates(id)
	if err := r.Acknowledge(id, "", "response-1"); err == nil {
		t.Fatal("accepted receipt without durable input reference")
	}
	if err := r.Acknowledge(id, "input-1", "response-1"); err != nil {
		t.Fatal(err)
	}
	r = NewRegistry(root, "")
	if err := r.Acknowledge(id, "input-2", "response-2"); err != nil {
		t.Fatal(err)
	}
	var receipt Receipt
	dir := filepath.Join(r.root, id)
	want := Receipt{EventID: id + ":terminal", Input: "input-1", Response: "response-1"}
	if err := readJSON(dir, "receipt.json", &receipt); err != nil || receipt != want {
		t.Fatalf("receipt = %+v, %v; want %+v", receipt, err, want)
	}
	checkCandidates()
	if row, err := r.Snapshot(id); err != nil || row.Status != Exited {
		t.Fatalf("snapshot after acknowledgement: %+v, %v", row, err)
	}
	if err := writeJSON(dir, "receipt.json", Receipt{EventID: "wrong:terminal", Input: want.Input, Response: want.Response}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.HandedOffTerminal(); err == nil {
		t.Fatal("silently ignored invalid completion event ID")
	}
	if err := os.WriteFile(filepath.Join(dir, "receipt.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.Acknowledge(id, "input-3", "response-3"); err == nil {
		t.Fatal("silently replaced malformed receipt")
	}
}
