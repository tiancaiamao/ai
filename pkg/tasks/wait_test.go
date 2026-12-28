package tasks

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestWaitDurationIsZeroForAlreadyReadyResults(t *testing.T) {
	session := t.TempDir()
	r := NewRegistry(session, "")
	const id = "00000000000000000000000000000001"
	dir := filepath.Join(session, "tasks", id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "result.json"), []byte(`{"status":"exited","exit_code":0}`), 0600); err != nil {
		t.Fatal(err)
	}
	results, waited, err := r.WaitWithDuration(context.Background(), []string{id})
	if err != nil || len(results) != 1 || waited != 0 {
		t.Fatalf("already-ready result: %+v, waited %v, error %v", results, waited, err)
	}
}
