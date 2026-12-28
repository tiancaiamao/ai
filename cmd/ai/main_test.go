package main

import (
	"github.com/tiancaiamao/ai/subcommand/run"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackendPath(t *testing.T) {
	d := t.TempDir()
	exe := filepath.Join(d, "ai")
	if err := os.WriteFile(exe, nil, 0700); err != nil {
		t.Fatal(err)
	}

	got, err := run.ResolveBackend(exe)
	if err == nil || got != "" {
		t.Fatalf("unbundled: %q, %v", got, err)
	}
}

func TestDispatchToBundledBackend(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "ai")
	backend := filepath.Join(dir, "ai6", "test-bundle", "bin", "ai")
	if err := os.MkdirAll(filepath.Dir(backend), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backend, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\nexit 23\n"), 0755); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-ldflags", "-X github.com/tiancaiamao/ai/subcommand/run.run6BundleID=test-bundle", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, out)
	}
	out, err := exec.Command(bin, "serve", "--name", "hello world").CombinedOutput()
	if e, ok := err.(*exec.ExitError); !ok || e.ExitCode() != 23 {
		t.Fatalf("exit: %v, %s", err, out)
	}
	if string(out) != "serve\n--name\nhello world\n" {
		t.Fatalf("args: %q", out)
	}
	out, err = exec.Command(bin, "run6", "--help").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "interactive TUI") {
		t.Fatalf("run6 help: %v: %s", err, out)
	}
}
