package run

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveRun6Backend(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "ai")
	if err := os.WriteFile(bin, nil, 0755); err != nil {
		t.Fatal(err)
	}
	previous := run6BundleID
	run6BundleID = "test-bundle"
	t.Cleanup(func() { run6BundleID = previous })
	resolvedBin, err := filepath.EvalSymlinks(bin)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(filepath.Dir(resolvedBin), "ai6", "test-bundle", "bin", "ai")
	got, err := resolveRun6Backend("", bin)
	if err != nil || got != want {
		t.Fatalf("default = %q, %v; want %q", got, err, want)
	}
	got, err = resolveRun6Backend(" ./custom ", bin)
	if err != nil || got != "./custom" {
		t.Fatalf("override = %q, %v", got, err)
	}
	if !strings.Contains(run6Usage(), "make install") {
		t.Fatal("help must explain installation")
	}
	link := filepath.Join(t.TempDir(), "ai-link")
	if err := os.Symlink(bin, link); err != nil {
		t.Fatal(err)
	}
	got, err = resolveRun6Backend("", link)
	if err != nil || got != want {
		t.Fatalf("symlink = %q, %v; want %q", got, err, want)
	}
	run6BundleID = ""
	if _, err := resolveRun6Backend("", bin); err == nil || !strings.Contains(err.Error(), "make install") {
		t.Fatalf("missing bundle ID error = %v", err)
	}
	if got, err := resolveRun6Backend("custom", ""); err != nil || got != "custom" {
		t.Fatalf("unbundled override = %q, %v", got, err)
	}
}
