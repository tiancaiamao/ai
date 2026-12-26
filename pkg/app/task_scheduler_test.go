//go:build managed_bash_dogfood

package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/tiancaiamao/ai/pkg/agent"
	"github.com/tiancaiamao/ai/pkg/agentconfig"

	"github.com/tiancaiamao/ai/pkg/compact"
	"github.com/tiancaiamao/ai/pkg/config"
	"github.com/tiancaiamao/ai/pkg/llm"
	"github.com/tiancaiamao/ai/pkg/tools"
)

func TestManagedSessionChangesRejectUnconsumedTurn(t *testing.T) {
	app := &App{managedTurnID: "admitted"}
	for name, action := range map[string]func() error{
		"load":    func() error { _, _, err := app.LoadSession("id"); return err },
		"new":     func() error { _, err := app.handleNewSession(""); return err },
		"resume":  func() error { _, err := app.handleResume("id"); return err },
		"fork":    func() error { _, err := app.handleFork("id"); return err },
		"rewind":  func() error { _, err := app.handleRewind("root"); return err },
		"compact": func() error { _, err := app.handleCompact(""); return err },
	} {
		t.Run(name, func(t *testing.T) {
			if err := action(); !errors.Is(err, agent.ErrAgentBusy) {
				t.Fatalf("admitted turn must exclude %s even before streaming: %v", name, err)
			}
		})
	}
}

func TestManagedSessionSwitchPreservesToolWhitelist(t *testing.T) {
	sessionsDir := t.TempDir()
	app := newForkRewindTestApp(t, sessionsDir, "first")
	defer app.ag.Shutdown()
	app.agentConfig = &agentconfig.AgentConfig{Tools: []agentconfig.ToolEntry{{Name: "bash", Enabled: true}}}
	app.ag.GetContext().SetAllowedTools([]string{"bash"})
	next, err := app.sessionMgr.CreateSession("second", "second")
	if err != nil {
		t.Fatal(err)
	}
	app.setSession(next, next.GetID(), "second")
	ctx := app.ag.GetContext()
	if !ctx.IsToolAllowed("bash") || ctx.IsToolAllowed("task_wait") || ctx.IsToolAllowed("task_kill") {
		t.Fatalf("session switch changed tool permissions: %v", ctx.GetAllowedTools())
	}
}

func TestManagedStopPausesIdleWake(t *testing.T) {
	app := &App{}
	if _, err := app.handleAbortSlash(""); err == nil || !strings.Contains(err.Error(), "not streaming") || !app.wakesPaused {
		t.Fatalf("stop must report idle and pause wake scheduling: %v", err)
	}
}

func TestManagedPromptRejectsActiveWake(t *testing.T) {
	app := &App{managedTurnID: "wake"}
	if _, err := app.HandlePromptTurn("message", true, "", "user"); err == nil || !strings.Contains(err.Error(), agent.ErrAgentBusy.Error()) {
		t.Fatalf("prompt admitted during wake: %v", err)
	}
	app.finishManagedTurn(agent.AgentEvent{TurnID: "unrelated"})
	if app.managedTurnID != "wake" {
		t.Fatal("unrelated turn cleared admission")
	}
	app.finishManagedTurn(agent.AgentEvent{TurnID: "wake", TurnOrigin: "task_wake", IsError: true})
	if app.managedTurnID != "" || !app.wakesPaused {
		t.Fatal("failed wake did not pause scheduling")
	}
}

func TestManagedWhitelistLimitsSchemaAndExecution(t *testing.T) {
	app := newForkRewindTestApp(t, t.TempDir(), "restricted")
	app.ag.Shutdown()
	app.cfg = config.DefaultConfig()
	app.compactorConfig = &compact.Config{}
	app.compactor = compact.NewCompactor(app.compactorConfig, llm.Model{}, "", "", 0, "")
	app.agentConfig = &agentconfig.AgentConfig{Tools: []agentconfig.ToolEntry{{Name: "bash", Enabled: true}}}
	var err error
	app.ws, app.registry, _, err = createWorkspaceAndRegistry(t.TempDir(), app.agentConfig)
	if err != nil {
		t.Fatal(err)
	}
	app.customSystemPrompt = "Keep this role instruction."
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tools []struct {
				Function struct{ Name, Description string }
			} `json:"tools"`
			Messages json.RawMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if len(req.Tools) != 1 || req.Tools[0].Function.Name != "bash" {
			t.Errorf("wanted bash-only schema, got %+v", req.Tools)
		}
		if !strings.Contains(string(req.Messages), "Keep this role instruction.") || !strings.Contains(string(req.Messages), "foreground-only") {
			t.Errorf("missing custom prompt or foreground-only contract: %s", req.Messages)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if requests.Add(1) == 1 {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"denied","type":"function","function":{"name":"task_wait","arguments":"{\"ids\":[],\"timeout\":0}"}}]},"finish_reason":"tool_calls"}]}`, "\n\n")
			return
		}
		if !strings.Contains(strings.ToLower(string(req.Messages)), "not allowed") {
			t.Errorf("denied call did not get a permission error: %s", req.Messages)
		}
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"done"},"finish_reason":"stop"}]}`, "\n\n")
	}))
	defer server.Close()
	app.model = llm.Model{ID: "test", Provider: "test", API: "openai-completions", BaseURL: server.URL}
	app.apiKey = "test"
	ag := app.SetupAgent()
	defer ag.Shutdown()
	stop, stopped := app.InitEventEmitter(func(agent.AgentEvent) {})
	defer func() { close(stop); <-stopped }()
	if _, err := app.HandlePromptTurn("test permission", true, "", "restricted"); err != nil {
		t.Fatal(err)
	}
	ag.Wait()
	if got := requests.Load(); got != 2 {
		t.Fatalf("got %d requests; want 2", got)
	}
}

func TestManagedHandoffWakesIdleSession(t *testing.T) {
	testManagedHandoff(t, false, false)
}

func TestManagedBlockingWaitConsumesCompletionWithoutWake(t *testing.T) {
	testManagedHandoff(t, true, false)
}

func TestManagedFailedWakeRetriesOnNextUserTurn(t *testing.T) {
	testManagedHandoff(t, false, true)
}

func testManagedHandoff(t *testing.T, explicitWait, failWake bool) {
	t.Helper()
	app := newForkRewindTestApp(t, t.TempDir(), "wake")
	app.ag.Shutdown()
	app.cfg = config.DefaultConfig()
	app.compactorConfig = &compact.Config{}
	app.compactor = compact.NewCompactor(app.compactorConfig, llm.Model{}, "", "", 0, "")
	workdir := t.TempDir()
	var err error
	app.ws, app.registry, _, err = createWorkspaceAndRegistry(workdir, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range app.registry.All() {
		if bash, ok := tool.(*tools.BashTool); ok {
			bash.SetForegroundBudget(40 * time.Millisecond)
		}
	}
	gatePath := filepath.Join(workdir, "release")
	if err := syscall.Mkfifo(gatePath, 0600); err != nil {
		t.Fatal(err)
	}
	gate, err := os.OpenFile(gatePath, os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close()

	var requests atomic.Int32
	bodies := make(chan string, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		select {
		case bodies <- string(body):
		default:
			t.Error("unexpected additional requests")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		switch n := requests.Add(1); {
		case n == 1:
			fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"run-once","type":"function","function":{"name":"bash","arguments":"{\"command\":\"printf x >> executions; read ignored < release; printf complete\",\"timeout\":8}"}}]},"finish_reason":"tool_calls"}]}`, "\n\n")
		case explicitWait && n == 2:
			match := regexp.MustCompile(`Task ([a-f0-9]{32}) is still running`).FindStringSubmatch(string(body))
			if len(match) != 2 {
				t.Error("model didn't receive a task ID")
				http.Error(w, "missing task ID", http.StatusBadRequest)
				return
			}
			args, err := json.Marshal(fmt.Sprintf(`{"ids":[%q],"timeout":3}`, match[1]))
			if err != nil {
				t.Error(err)
				return
			}
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"wait-once","type":"function","function":{"name":"task_wait","arguments":%s}}]},"finish_reason":"tool_calls"}]}`+"\n\n", args)
			if _, err := fmt.Fprintln(gate, "go"); err != nil {
				t.Error(err)
			}
		case failWake && n == 3:
			http.Error(w, "invalid fake provider request", http.StatusBadRequest)
		default:
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"done"},"finish_reason":"stop"}]}`, "\n\n")
		}
	}))
	defer server.Close()
	app.model = llm.Model{ID: "test", Provider: "test", API: "openai-completions", BaseURL: server.URL}
	app.apiKey = "test"
	ag := app.SetupAgent()
	defer ag.Shutdown()
	done := make(chan agent.AgentEvent, 4)
	stop, stopped := app.InitEventEmitter(func(event agent.AgentEvent) {
		if event.Type == agent.EventAgentEnd {
			done <- event
		}
	})
	defer func() {
		app.SetTaskWakeBinding(false)
		ag.Abort()
		ag.Wait()
		close(stop)
		<-stopped
	}()
	app.SetTaskWakeBinding(true)
	if _, err := app.HandlePromptTurn("run once", true, "", "external"); err != nil {
		t.Fatal(err)
	}
	awaitEnd := func(origin string) agent.AgentEvent {
		t.Helper()
		select {
		case event := <-done:
			if event.IsError || event.TurnOrigin != origin {
				t.Fatalf("wanted successful %s end, got %+v", origin, event)
			}
			return event
		case <-time.After(4 * time.Second):
			t.Fatalf("missing %s turn end", origin)
			return agent.AgentEvent{}
		}
	}
	if event := awaitEnd("user"); event.TurnID != "external" {
		t.Fatalf("wrong user turn ID %s", event.TurnID)
	}
	<-bodies
	if body := <-bodies; !strings.Contains(body, "NOT KILLED") || !strings.Contains(body, "foreground wait budget") || strings.Contains(body, "Default: 120 seconds") {
		t.Fatalf("missing handoff or incorrect Bash schema in model request: %s", body)
	} else if !strings.Contains(body, "agent:outstanding_shell_tasks/") || !strings.Contains(body, "execution deadline") {
		t.Fatalf("missing live task summary in model request: %s", body)
	}
	if explicitWait {
		if body := <-bodies; !strings.Contains(body, "Task wait result") || !strings.Contains(body, "exited exit_code=0") || strings.Contains(body, ":terminal") {
			t.Fatalf("explicit wait should deliver the terminal result without a duplicate inbox entry: %s", body)
		}
	} else {
		if _, err := fmt.Fprintln(gate, "go"); err != nil {
			t.Fatal(err)
		}
		if failWake {
			select {
			case event := <-done:
				if !event.IsError || event.TurnOrigin != "task_wake" {
					t.Fatalf("expected one failed wake: %+v", event)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("missing failed wake")
			}
			<-bodies
			for range 3 {
				app.reconcileTasks()
			}
			ready, err := app.Session().TaskCompletions()
			if err != nil || len(ready) != 1 || requests.Load() != 3 {
				t.Fatalf("failed wake retried itself or lost its pending result: %v, %v, requests=%d", ready, err, requests.Load())
			}
			if _, err := app.HandlePromptTurn("continue after failure", true, "", "retry"); err != nil {
				t.Fatal(err)
			}
			if event := awaitEnd("user"); event.TurnID != "retry" {
				t.Fatalf("wrong retry turn ID: %s", event.TurnID)
			}
		} else if event := awaitEnd("task_wake"); event.TurnID == "" || event.TurnID == "external" {
			t.Fatalf("wrong wake turn ID %s", event.TurnID)
		}
		if body := <-bodies; !strings.Contains(body, ":terminal") {
			t.Fatalf("missing completion in model request: %s", body)
		}
	}
	receipts, err := filepath.Glob(filepath.Join(app.Session().GetDir(), "tasks", "*", "receipt.json"))
	if err != nil || len(receipts) != 1 {
		t.Fatalf("missing durable receipt: %v, %v", receipts, err)
	}
	for range 3 {
		app.reconcileTasks()
	}
	if data, err := os.ReadFile(filepath.Join(workdir, "executions")); err != nil || string(data) != "x" {
		t.Fatalf("not exactly one execution: %q, %v", data, err)
	}
	wantRequests := int32(3)
	if failWake {
		wantRequests++
	}
	if n := requests.Load(); n != wantRequests {
		t.Fatalf("want %d model requests, got %d", wantRequests, n)
	}
}
