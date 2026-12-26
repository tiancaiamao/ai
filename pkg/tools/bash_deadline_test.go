package tools

import (
	"context"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/tasks"
)

func TestManagedBashDeadlinePolicy(t *testing.T) {
	const budget = 120 * time.Second
	for _, tt := range []struct {
		name    string
		args    map[string]any
		limit   time.Duration
		yieldAt time.Duration
		clamped bool
	}{
		{"omitted", nil, 4 * time.Hour, budget, false},
		{"short", map[string]any{"timeout": 30.0}, 30 * time.Second, 0, false},
		{"same as budget", map[string]any{"timeout": 120.0}, budget, 0, false},
		{"long", map[string]any{"timeout": 600.0}, 600 * time.Second, budget, false},
		{"unbounded", map[string]any{"timeout": 0.0}, 0, budget, false},
		{"cap before conversion", map[string]any{"timeout": 1e30}, 4 * time.Hour, budget, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			limit, yieldAt, warning, err := managedDeadlines(tt.args, budget)
			if err != nil || limit != tt.limit || yieldAt != tt.yieldAt || (warning != "") != tt.clamped {
				t.Fatalf("limit=%v yield=%v warning=%q err=%v", limit, yieldAt, warning, err)
			}
		})
	}
	for _, invalid := range []any{-1.0, 0.5, "600", nil, math.NaN(), math.Inf(1)} {
		if _, _, _, err := managedDeadlines(map[string]any{"timeout": invalid}, budget); err == nil {
			t.Fatalf("invalid timeout %#v accepted", invalid)
		}
	}
}
func TestManagedBashHandsOffOnlyWithControls(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	bash := NewManagedBashTool(ws, nil, bin)
	bash.SetForegroundBudget(30 * time.Millisecond)
	ctx := agentctx.WithToolExecutionCallID(agentctx.WithToolExecutionSessionDir(context.Background(), dir), "yield-call")
	args := map[string]any{"command": "printf partial; exec sleep 10", "timeout": 5.0}
	got, err := bash.Execute(ctx, args)
	id := onlyManagedTask(t, dir)
	r := tasks.NewRegistry(dir, bin)
	defer func() {
		_, _ = r.Cancel(id)
		cleanup, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		_, _ = r.Wait(cleanup, []string{id})
	}()
	assertTaskText(t, got, err, id, "NOT KILLED", "Do not rerun", "task_wait", "task_kill", "5s from launch")
	if result, err := r.Snapshot(id); err != nil || result.Status != tasks.Running {
		t.Fatalf("handed off task: %+v (%v)", result, err)
	}
	actx := agentctx.NewAgentContext("")
	actx.SetAllowedTools([]string{"bash"})
	ctx = agentctx.WithToolExecutionAgentContext(ctx, actx)
	ctx = agentctx.WithToolExecutionCallID(ctx, "foreground-call")
	got, err = bash.Execute(ctx, map[string]any{"command": "sleep 0.2; printf foreground"})
	assertTaskText(t, got, err, "foreground")
	if strings.Contains(got[0].(agentctx.TextContent).Text, "NOT KILLED") {
		t.Fatal("yield exposed without permitted controls")
	}
}
