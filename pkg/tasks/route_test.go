package tasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDurableRoute(t *testing.T) {
	root := t.TempDir()
	r := NewRegistry(root, "/unused")
	id := strings.Repeat("a", 32)
	dir := filepath.Join(r.root, id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := writeJSON(dir, "meta.json", intent{CallID: "call", LaunchedAt: now}); err != nil {
		t.Fatal(err)
	}
	owner, err := lockFile(filepath.Join(dir, "owner.lock"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	route, result, err := r.SelectRoute(id, true)
	if err != nil || route != HandedOff || result.CallID != "call" {
		t.Fatalf("route=%q result=%+v err=%v", route, result, err)
	}
	if err := putResult(dir, Result{Status: Exited}); err != nil {
		t.Fatal(err)
	}
	route, result, err = r.SelectRoute(id, false)
	if err != nil || route != HandedOff || result.Status != Exited {
		t.Fatalf("route=%q result=%+v err=%v", route, result, err)
	}
	candidates, err := r.HandedOffTerminal()
	if err != nil || len(candidates) != 1 || candidates[0].ID != id {
		t.Fatalf("candidates=%+v err=%v", candidates, err)
	}
}

func TestRouteTerminalAndDeadlineWin(t *testing.T) {
	root := t.TempDir()
	r := NewRegistry(root, "/unused")
	id := strings.Repeat("b", 32)
	dir := filepath.Join(r.root, id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Second)
	if err := writeJSON(dir, "meta.json", intent{Deadline: &past}); err != nil {
		t.Fatal(err)
	}
	owner, err := lockFile(filepath.Join(dir, "owner.lock"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	route, result, err := r.SelectRoute(id, true)
	if err != nil || route != "" || result.Status != Cancelling {
		t.Fatalf("route=%q result=%+v err=%v", route, result, err)
	}
	if err := putResult(dir, Result{Status: TimedOut}); err != nil {
		t.Fatal(err)
	}
	route, result, err = r.SelectRoute(id, true)
	if err != nil || route != Foreground || result.Status != TimedOut {
		t.Fatalf("route=%q result=%+v err=%v", route, result, err)
	}
}
