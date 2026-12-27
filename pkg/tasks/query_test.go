package tasks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func recordedTask(t *testing.T, r *Registry, id, call string, status Status) string {
	t.Helper()
	dir := filepath.Join(r.root, id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(dir, "meta.json", intent{CallID: call}); err != nil {
		t.Fatal(err)
	}
	if err := putResult(dir, Result{Status: status}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPageResumesAfterCursorRecordIsRemoved(t *testing.T) {
	r := NewRegistry(t.TempDir(), "")
	if rows, next, err := r.Page(""); err != nil || len(rows) != 0 || next != "" {
		t.Fatalf("empty store: %v, %q, %v", rows, next, err)
	}
	if _, _, err := r.Page("invalid"); err == nil {
		t.Fatal("accepted invalid cursor")
	}
	for i := PageSize; i >= 0; i-- {
		recordedTask(t, r, fmt.Sprintf("%032x", i), "", Exited)
	}
	rows, next, err := r.Page("")
	wantCursor := fmt.Sprintf("%032x", PageSize-1)
	if err != nil || len(rows) != PageSize || next != wantCursor {
		t.Fatalf("first page: %v, %q, %v", rows, next, err)
	}
	for i, row := range rows {
		if want := fmt.Sprintf("%032x", i); row.ID != want {
			t.Fatalf("row %d = %q, want %q", i, row.ID, want)
		}
	}
	if err := os.Rename(filepath.Join(r.root, next), filepath.Join(filepath.Dir(r.root), "reclaimed")); err != nil {
		t.Fatal(err)
	}
	rows, next, err = r.Page(next)
	if err != nil || len(rows) != 1 || rows[0].ID != fmt.Sprintf("%032x", PageSize) || next != "" {
		t.Fatalf("second page: %v, %q, %v", rows, next, err)
	}
}

func TestOutstandingReturnsBoundedMetadataWithoutReadingOutput(t *testing.T) {
	r := NewRegistry(t.TempDir(), "")
	if rows, err := r.Outstanding(); err != nil || len(rows) != 0 {
		t.Fatalf("empty store: %v, %v", rows, err)
	}
	recordedTask(t, r, fmt.Sprintf("%032x", 0), "", Exited)
	for i := 1; i <= maxActive+1; i++ {
		dir := recordedTask(t, r, fmt.Sprintf("%032x", i), "", Unknown)
		// A directory in place of the output file fails if it is read.
		if err := os.Mkdir(filepath.Join(dir, "output.log"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := r.Outstanding()
	if err != nil || len(rows) != maxActive {
		t.Fatalf("outstanding: %v, %v", rows, err)
	}
	for _, row := range rows {
		if row.Status != Unknown || row.Tail != "" {
			t.Fatalf("unexpected outstanding row: %+v", row)
		}
	}
	if err := os.WriteFile(filepath.Join(r.root, fmt.Sprintf("%032x", 0), "result.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Outstanding(); err == nil {
		t.Fatal("silently ignored corrupted task state")
	}
}

func TestFindByCallIDRejectsAmbiguousRecovery(t *testing.T) {
	r := NewRegistry(t.TempDir(), "")
	if _, err := r.FindByCallID("call"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fresh store: %v", err)
	}
	id := fmt.Sprintf("%032x", 1)
	recordedTask(t, r, id, "call", Exited)
	for _, call := range []string{"", "other"} {
		if _, err := r.FindByCallID(call); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("FindByCallID(%q): %v", call, err)
		}
	}
	if row, err := r.FindByCallID("call"); err != nil || row.ID != id || row.Status != Exited {
		t.Fatalf("recovered: %+v, %v", row, err)
	}
	recordedTask(t, r, fmt.Sprintf("%032x", 2), "call", Exited)
	if _, err := r.FindByCallID("call"); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ambiguous call: %v", err)
	}
}
