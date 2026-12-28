package run

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestInstalledRun6 exercises the installed frontend and bundled runtime offline.
// Set AI_INSTALL_TEST_BIN to the isolated installation created by make install.
func TestInstalledRun6(t *testing.T) {
	bin := os.Getenv("AI_INSTALL_TEST_BIN")
	if bin == "" {
		t.Skip("set AI_INSTALL_TEST_BIN to an isolated installation")
	}
	home := t.TempDir()
	cmd := exec.Command(bin, "run6", "--id", "install-offline-test")
	cmd.Env = append(os.Environ(), "HOME="+home, "TINYACTOR_HOME=/nonexistent")
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "serve process exited during startup") {
		t.Fatalf("run6: %v\n%s", err, output)
	}
	files, err := filepath.Glob(filepath.Join(home, ".ai", "runs", ".ai-stderr-*.log"))
	if err != nil || len(files) != 1 {
		t.Fatalf("backend log: %v %v\n%s", files, err, output)
	}
	log, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "empty baseUrl") {
		t.Fatalf("unexpected backend startup log: %s", log)
	}
}
