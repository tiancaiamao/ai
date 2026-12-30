package tui

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestTUIHelp builds the ai6-tui binary and checks its CLI surface:
// --help exits 0, no args exits 2 with a usage message.
func TestTUIHelp(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("skipping on non-unix")
	}

	// Build the binary. -mod=mod: the root vendor/ tree is TinyActor's
	// (no modules.txt), so Go must not switch into auto vendor mode.
	dir := t.TempDir()
	bin := filepath.Join(dir, "ai6-tui-test")
	cmd := exec.Command("go", "build", "-mod=mod", "-o", bin, "github.com/tiancaiamao/ai/cmd/ai6-tui")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	out, err := exec.Command(bin, "--help").CombinedOutput()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 0 {
			t.Errorf("--help: unexpected error: %v: %s", err, out)
		}
	}
	out, err = exec.Command(bin).CombinedOutput()
	exitErr, ok := err.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 2 {
		t.Errorf("no args: want exit 2, got %v: %s", err, out)
	}
	if !strings.Contains(string(out), "--id is required") {
		t.Errorf("no args: missing usage message: %s", out)
	}
}
