package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/tasks"
)

func TestMain(m *testing.M) {
	if handled, code := tasks.RunWorker(os.Args[1:]); handled {
		os.Exit(code)
	}
	os.Exit(m.Run())
}

func TestManagedBashForeground(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	ws, err := NewWorkspace(cwd)
	if err != nil {
		t.Fatal(err)
	}
	// Use the same fake sudo as the direct bash tests.
	env := fakeSudoInjector(t)
	env.Set("DOGFOOD_VALUE", "injected")
	direct := NewBashToolWithEnv(ws, env)
	managed := NewManagedBashTool(ws, env, bin)
	for _, tc := range []struct {
		name, source, password string
	}{
		{"pipeline", `printf '%s\n' "$DOGFOOD_VALUE" | tr a-z A-Z > result; cat result; exit 7`, ""},
		{"here-document", "cat <<'EOF'\nliteral | && $HOME\nEOF", ""},
		{"sudo non-interactive", `sudo true`, ""},
		{"sudo password stdin", `sudo true`, "fake-test-password"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.password == "" {
				env.Unset("SUDO_PASSWORD")
			} else {
				env.Set("SUDO_PASSWORD", tc.password)
			}
			dir := t.TempDir()
			ctx := agentctx.WithToolExecutionSessionDir(context.Background(), dir)
			ctx = agentctx.WithToolExecutionCallID(ctx, "normalized-call")
			args := map[string]any{"command": tc.source}
			want, err := direct.Execute(ctx, args)
			if err != nil {
				t.Fatal(err)
			}
			got, err := managed.Execute(ctx, args)
			if err != nil || len(got) != 1 || len(want) != 1 || got[0] != want[0] {
				t.Fatalf("managed = %v, %v; direct = %v", got, err, want)
			}
			id := onlyManagedTask(t, dir)
			meta, err := os.ReadFile(filepath.Join(dir, "tasks", id, "meta.json"))
			if err != nil {
				t.Fatal(err)
			}
			var intent map[string]any
			if err := json.Unmarshal(meta, &intent); err != nil || intent["call_id"] != "normalized-call" || intent["launched_at"] == nil || intent["deadline"] == nil || len(intent) != 3 {
				t.Fatalf("metadata should contain only launch timing and tool ID: %s (%v)", meta, err)
			}
			if _, err := tasks.NewRegistry(t.TempDir(), bin).Snapshot(id); !os.IsNotExist(err) {
				t.Fatalf("different session can access task: %v", err)
			}
		})
	}
}

func TestManagedBashTimeoutAndAbort(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, abort := range []bool{false, true} {
		name, want := "timeout", tasks.TimedOut
		if abort {
			name, want = "abort", tasks.Cancelled
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			ws, err := NewWorkspace(dir)
			if err != nil {
				t.Fatal(err)
			}
			base, stop := context.WithCancel(context.Background())
			defer stop()
			ctx := agentctx.WithToolExecutionSessionDir(base, dir)
			ctx = agentctx.WithToolExecutionCallID(ctx, "stoppable")
			bash := NewManagedBashTool(ws, nil, bin)
			bash.SetTimeout(time.Second)
			limit := time.After(5 * time.Second)
			args := map[string]any{"command": `printf x >> ran; exec sleep 20`}
			if abort {
				args["timeout"] = float64(20)
				done := make(chan struct{})
				defer func() { stop(); <-done }()
				go func() {
					defer close(done)
					tick := time.NewTicker(5 * time.Millisecond)
					defer tick.Stop()
					for {
						select {
						case <-base.Done():
							return
						case <-limit:
							return
						case <-tick.C:
							if _, err := os.Stat(filepath.Join(dir, "ran")); err == nil {
								stop()
								return
							}
						}
					}
				}()
			}
			out, err := bash.Execute(ctx, args)
			if err != nil || len(out) != 1 || !strings.Contains(out[0].(agentctx.TextContent).Text, map[bool]string{true: "Command canceled.", false: "timed out after 1s and was terminated"}[abort]) {
				t.Fatalf("output = %v, %v", out, err)
			}
			result, err := tasks.NewRegistry(dir, bin).Snapshot(onlyManagedTask(t, dir))
			if !abort {
				text := out[0].(agentctx.TextContent).Text
				if !strings.Contains(text, onlyManagedTask(t, dir)) || strings.Contains(text, "/tmux skill") {
					t.Fatalf("timeout output must identify the task without stale tmux advice: %s", text)
				}
			}
			if err != nil || result.Status != want {
				t.Fatalf("record = %+v, %v; want %s", result, err, want)
			}
			if data, err := os.ReadFile(filepath.Join(dir, "ran")); err != nil || string(data) != "x" {
				t.Fatalf("command did not run exactly once: %q, %v", data, err)
			}
		})
	}
}

func onlyManagedTask(t *testing.T, dir string) string {
	t.Helper()
	ents, err := os.ReadDir(filepath.Join(dir, "tasks"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, ent := range ents {
		if ent.IsDir() {
			ids = append(ids, ent.Name())
		}
	}
	if len(ids) != 1 {
		t.Fatalf("expected one task, got %v", ids)
	}
	return ids[0]
}
