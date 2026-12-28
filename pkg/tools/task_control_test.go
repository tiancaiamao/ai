package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/tasks"
)

func TestTaskControlsScopedAndWaitDoesNotKill(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	r := tasks.NewRegistry(dir, bin)
	id, err := r.Start(tasks.Command{Dir: dir, Source: "exec sleep 15", Limit: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = r.Cancel(id)
		ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		_, _ = r.Wait(ctx, []string{id})
	})
	ctx := agentctx.WithToolExecutionSessionDir(context.Background(), dir)
	wait, kill := NewTaskWaitTool(), NewTaskKillTool()
	other := agentctx.WithToolExecutionSessionDir(context.Background(), t.TempDir())
	if _, err := kill.Execute(other, map[string]any{"id": id}); err == nil || strings.Contains(err.Error(), otherPath(other)) {
		t.Fatalf("cross-session kill error = %v", err)
	}
	if _, err := wait.Execute(ctx, map[string]any{"ids": []any{}, "timeout": float64(1)}); err == nil {
		t.Fatal("empty blocking wait accepted")
	}
	got, err := wait.Execute(ctx, map[string]any{"ids": []any{id}, "timeout": float64(0), "cursor": ""})
	assertTaskText(t, got, err, id, "running")
	got, err = wait.Execute(ctx, map[string]any{"ids": []any{id}, "timeout": float64(1), "cursor": ""})
	assertTaskText(t, got, err, id, "timeout", "NOT STOPPED", "log_growth=null")
	if snap, err := r.Snapshot(id); err != nil || snap.Status != tasks.Running {
		t.Fatalf("after wait timeout: %+v, %v", snap, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := wait.Execute(cancelled, map[string]any{"ids": []any{id}}); err != context.Canceled {
		t.Fatalf("cancelled wait error = %v", err)
	}
	got, err = kill.Execute(ctx, map[string]any{"id": id})
	assertTaskText(t, got, err, id)
	got, err = wait.Execute(ctx, map[string]any{"ids": []any{id}})
	assertTaskText(t, got, err, id, "cancelled")
	got, err = kill.Execute(ctx, map[string]any{"id": id})
	assertTaskText(t, got, err, id, "cancelled")
}

func TestTaskWaitReportsBlockingButNotSnapshot(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	r := tasks.NewRegistry(dir, bin)
	id, err := r.Start(tasks.Command{Dir: dir, Source: "exec sleep 15", Limit: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = r.Cancel(id)
		ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		_, _ = r.Wait(ctx, []string{id})
	})
	ctx := agentctx.WithToolExecutionSessionDir(context.Background(), dir)
	var blocked int
	ctx = agentctx.WithTaskWaitBlocked(ctx, func() { blocked++ })
	wait := NewTaskWaitTool()
	for _, seconds := range []int{0, 1, 0} {
		if _, err := wait.Execute(ctx, map[string]any{"ids": []any{id}, "timeout": seconds}); err != nil {
			t.Fatal(err)
		}
	}
	if blocked != 1 {
		t.Fatalf("got %d blocking waits, want 1", blocked)
	}
}

func TestTaskControlPages(t *testing.T) {
	dir := t.TempDir()
	r := tasks.NewRegistry(dir, "")
	const (
		first = "00000000000000000000000000000000"
		last  = "00000000000000000000000000000014"
	)
	for i := 0; i <= 20; i++ {
		id := fmt.Sprintf("%032x", i)
		task := filepath.Join(dir, "tasks", id)
		if err := os.MkdirAll(task, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(task, "result.json"), []byte(`{"status":"exited","exit_code":0}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	page, cursor, err := r.Page("")
	if err != nil || len(page) != 20 || page[0].ID != first || cursor != page[19].ID {
		t.Fatalf("first page: %+v cursor %q err %v", page, cursor, err)
	}
	ctx := agentctx.WithToolExecutionSessionDir(context.Background(), dir)
	for _, args := range []map[string]any{
		{"ids": []any{first}, "timeout": 0, "cursor": cursor},
		{"ids": []any{first}, "timeout": 1, "cursor": cursor},
		{"ids": []any{}, "timeout": 0, "cursor": 1},
	} {
		if _, err := NewTaskWaitTool().Execute(ctx, args); err == nil {
			t.Fatalf("invalid cursor accepted: %v", args)
		}
	}
	got, err := NewTaskWaitTool().Execute(ctx, map[string]any{"ids": []any{}, "timeout": float64(0), "cursor": cursor})
	assertTaskText(t, got, err, last, "exited", "exit_code=0")
	if strings.Contains(got[0].(agentctx.TextContent).Text, first) {
		t.Fatal("second page repeated first page")
	}
}

func otherPath(ctx context.Context) string { return agentctx.ToolExecutionSessionDir(ctx) }

func assertTaskText(t *testing.T, got []agentctx.ContentBlock, err error, refs ...string) {
	t.Helper()
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v, err %v", got, err)
	}
	text := got[0].(agentctx.TextContent).Text
	for _, ref := range refs {
		if !strings.Contains(text, ref) {
			t.Fatalf("output %q missing %q", text, ref)
		}
	}
}
