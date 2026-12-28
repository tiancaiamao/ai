package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if handled, code := RunWorker(os.Args[1:]); handled {
		os.Exit(code)
	}
	if len(os.Args) == 5 && os.Args[1] == "--test-task-launcher" {
		testDetachedLauncher(os.Args[2], os.Args[3], os.Args[4])
	}
	os.Exit(m.Run())
}

func testDetachedLauncher(root, cwd, source string) {
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	id, err := NewRegistry(root, exe).Start(Command{Source: source, Dir: cwd, Limit: time.Second})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(id)
	os.Exit(0)
}

func TestManagedShellDeadlineAfterLauncherExit(t *testing.T) {
	root, cwd := t.TempDir(), t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	launcher := exec.Command(exe, "--test-task-launcher", root, cwd,
		`printf one > count; trap '' TERM; sleep 30 & printf '%s\n' "$!" > child; wait`)
	launcher.Env = append(os.Environ(), "GORACE=atexit_sleep_ms=0")
	data, err := launcher.CombinedOutput()
	if err != nil {
		t.Fatalf("launcher: %v, %s", err, data)
	}
	id := strings.TrimSpace(string(data))
	r := NewRegistry(root, exe)
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	got, err := r.Wait(ctx, []string{id})
	if err != nil || len(got) != 1 || got[0].Status != TimedOut || got[0].ExitCode != nil {
		t.Fatalf("Wait = %+v, %v", got, err)
	}
	if b, err := os.ReadFile(filepath.Join(cwd, "count")); err != nil || string(b) != "one" {
		t.Fatalf("side effects = %q, %v", b, err)
	}
	child, err := os.ReadFile(filepath.Join(cwd, "child"))
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	if _, err := fmt.Sscan(string(child), &pid); err != nil || pid <= 1 {
		t.Fatalf("invalid descendant PID %q: %v", child, err)
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("descendant %d still present: %v", pid, err)
	}
}

func TestManagedShellOutputBound(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(t.TempDir(), exe)
	id, err := r.Start(Command{Source: `head -c 1000000 /dev/zero | tr '\000' x; printf '\nfinal\n'`, Limit: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	got, err := r.Wait(ctx, []string{id})
	if err != nil || len(got) != 1 || got[0].Status != Exited || len(got[0].Tail) != 64<<10 || !strings.HasSuffix(got[0].Tail, "\nfinal\n") {
		t.Fatalf("bounded final output missing (result count: %d, error: %v)", len(got), err)
	}
}

func TestManagedShellReopensAndPreservesArguments(t *testing.T) {
	root, cwd := t.TempDir(), t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(root, exe)
	stdinPath := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(stdinPath, []byte("stdin\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stdin, err := os.Open(stdinPath)
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	id, err := r.Start(Command{Source: `cat > input; (printf '%s\n' "$MARK"; cat input) | tr a-z A-Z > composed; cat composed; printf 'one\n' >> count; exit 7`, Dir: cwd, Env: append(os.Environ(), "MARK=quoted | &"), Stdin: stdin, Limit: 4 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	// A new registry has no in-memory knowledge of the command or its original waiter.
	r = NewRegistry(root, exe)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	got, err := r.Wait(ctx, []string{id})
	if err != nil || len(got) != 1 {
		t.Fatalf("Wait = %+v, %v", got, err)
	}
	if result := got[0]; result.Status != Exited || result.ExitCode == nil || *result.ExitCode != 7 || result.Tail != "QUOTED | &\nSTDIN\n" {
		t.Fatalf("result = %+v", result)
	}
	b, err := os.ReadFile(filepath.Join(cwd, "count"))
	if err != nil || string(b) != "one\n" {
		t.Fatalf("side effects = %q, %v", b, err)
	}
	other := NewRegistry(t.TempDir(), exe)
	if _, err := other.Cancel(id); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cross-session cancel = %v", err)
	}
}

func TestWaitCancellationDoesNotStopCommand(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(t.TempDir(), exe)
	cwd := t.TempDir()
	id, err := r.Start(Command{Source: `printf ready > started; exec sleep 15`, Dir: cwd, Limit: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = r.Cancel(id) })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := r.Wait(ctx, []string{id}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled wait = %+v, %v", got, err)
	}
	until(t, func() bool { _, err := os.Stat(filepath.Join(cwd, "started")); return err == nil })
	if got, err := r.Cancel(id); err != nil || (got.Status != Cancelling && got.Status != Cancelled) {
		t.Fatalf("cancel = %+v, %v", got, err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
	defer stop()
	got, err := r.Wait(ctx, []string{id})
	if err != nil || len(got) != 1 || got[0].Status != Cancelled {
		t.Fatalf("Wait = %+v, %v", got, err)
	}
	again, err := r.Cancel(id)
	if err != nil || again.Status != Cancelled {
		t.Fatalf("second cancel = %+v, %v", again, err)
	}
}

func until(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatal(fmt.Errorf("condition did not arrive before %s", deadline))
		}
		time.Sleep(10 * time.Millisecond)
	}
}
