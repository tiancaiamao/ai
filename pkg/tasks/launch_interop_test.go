package tasks

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestLaunchInterop exercises real records and flock across Go and TA. Set
// AI_TEST_TINYACTOR to the absolute path to the pinned tinyactor executable.
func TestLaunchInterop(t *testing.T) {
	ta := os.Getenv("AI_TEST_TINYACTOR")
	if ta == "" {
		t.Skip("set AI_TEST_TINYACTOR to run cross-runtime task tests")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	r := NewRegistry(root, exe)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	id, err := r.Start(Command{Source: "printf 'one'; exit 7", Dir: root, CallID: "go-call"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.Wait(ctx, []string{id})
	if err != nil || len(got) != 1 || got[0].Status != Exited || got[0].ExitCode == nil || *got[0].ExitCode != 7 {
		t.Fatalf("Go worker result: %+v, %v", got, err)
	}
	const pending = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	dir := filepath.Join(r.root, pending)
	if err := reserveTaskDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(dir, "meta.json", intent{CallID: "go-unused", LaunchedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "launch"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	runTA := func(mode, taskID string) {
		t.Helper()
		c := exec.CommandContext(ctx, ta, "run", "tests/task_launch_test.ta", mode, r.root, id, taskID)
		c.Dir = "../../6"
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("TA %s: %v\n%s", mode, err, out)
		}
	}
	lock, err := lockFile(filepath.Join(r.root, ".registry.lock"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	runTA("go-lock-held", pending)
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	runTA("go-recover", pending)
	reopened := NewRegistry(root, exe)
	res, err := reopened.Snapshot(pending)
	if err != nil || res.Status != StartFailed || res.CallID != "go-unused" || res.Reason != "launch permit revoked" {
		t.Fatalf("Go reading TA revocation: %+v, %v", res, err)
	}
	if err := claimLaunch(dir); err == nil {
		t.Fatal("Go launcher claimed a permit revoked by TA")
	}

	const published = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	publishedDir := filepath.Join(r.root, published)
	if err := reserveTaskDir(publishedDir); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(publishedDir, "meta.json", intent{CallID: "ta-worker", LaunchedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(publishedDir, "launch"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	runTA("ta-publish", published)
	res, err = reopened.Snapshot(published)
	if err != nil || res.Status != Exited || res.CallID != "ta-worker" || res.ExitCode == nil || *res.ExitCode != 7 || res.FinishedAt.IsZero() {
		t.Fatalf("Go reading TA terminal result: %+v, %v", res, err)
	}
}
