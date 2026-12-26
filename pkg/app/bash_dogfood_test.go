//go:build managed_bash_dogfood

package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tiancaiamao/ai/pkg/agent"
	"github.com/tiancaiamao/ai/pkg/compact"
	"github.com/tiancaiamao/ai/pkg/config"
	"github.com/tiancaiamao/ai/pkg/llm"
	"github.com/tiancaiamao/ai/pkg/tasks"
)

func TestMain(m *testing.M) {
	if handled, code := tasks.RunWorker(os.Args[1:]); handled {
		os.Exit(code)
	}
	os.Exit(m.Run())
}

func TestManagedBashFollowsSessionSwitch(t *testing.T) {
	app := newForkRewindTestApp(t, t.TempDir(), "first")
	app.ag.Shutdown()
	app.cfg = config.DefaultConfig()
	app.compactorConfig = &compact.Config{}
	app.compactor = compact.NewCompactor(app.compactorConfig, llm.Model{}, "", "", 0, "")
	var err error
	app.ws, app.registry, _, err = createWorkspaceAndRegistry(t.TempDir(), app.cfg)
	if err != nil {
		t.Fatal(err)
	}
	app.setAgentContext(app.createBaseContext())

	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if n := requests.Add(1); n%2 == 1 {
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call-%d","type":"function","function":{"name":"bash","arguments":"{\"command\":\"printf dogfood\"}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n", n)
		} else {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"done"},"finish_reason":"stop"}]}`, "\n\n")
		}
	}))
	defer server.Close()
	app.model = llm.Model{ID: "test", Provider: "test", API: "openai-completions", BaseURL: server.URL}
	app.apiKey = "test"
	ag := app.SetupAgent()
	defer ag.Shutdown()
	runTurn := func() {
		t.Helper()
		if err := ag.Prompt("run bash"); err != nil {
			t.Fatal(err)
		}
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		for {
			select {
			case event := <-ag.Events():
				switch event.Type {
				case agent.EventError:
					t.Fatal(event.Error)
								case agent.EventAgentEnd:
					ag.Wait()
					return
				}
			case <-timer.C:
				t.Fatal("turn did not finish")
			}
		}
	}

	first := app.sess.GetDir()
	runTurn()
	if _, err := app.handleNewSession("second"); err != nil {
		t.Fatal(err)
	}
	second := app.sess.GetDir()
	if second == first {
		t.Fatal("session did not change")
	}
	runTurn()

	for dir, wantID := range map[string]string{first: "call-1", second: "call-3"} {
		records, err := filepath.Glob(filepath.Join(dir, "tasks", "*", "meta.json"))
		if err != nil || len(records) != 1 {
			t.Fatalf("session %q: want one task record, got %v (%v)", dir, records, err)
		}
		data, err := os.ReadFile(records[0])
		if err != nil {
			t.Fatal(err)
		}
		var meta struct {
			CallID string `json:"call_id"`
		}
		if err := json.Unmarshal(data, &meta); err != nil || meta.CallID != wantID {
			t.Fatalf("session %q: got call ID %q (%v), want %q", dir, meta.CallID, err, wantID)
		}
		result, err := tasks.NewRegistry(dir, "").Snapshot(filepath.Base(filepath.Dir(records[0])))
		if err != nil || result.Status != tasks.Exited || result.ExitCode == nil || *result.ExitCode != 0 || result.Tail != "dogfood" {
			t.Fatalf("session %q: unexpected task result %+v (%v)", dir, result, err)
		}
	}
}
