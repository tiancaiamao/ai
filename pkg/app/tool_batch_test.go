package app

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/tiancaiamao/ai/pkg/agent"
	"github.com/tiancaiamao/ai/pkg/compact"
	"github.com/tiancaiamao/ai/pkg/config"
	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/llm"
	"github.com/tiancaiamao/ai/pkg/session"
)

type batchProbeTool struct{ run func(context.Context) error }

func (batchProbeTool) Name() string               { return "probe" }
func (batchProbeTool) Description() string        { return "Check committed tool calls" }
func (batchProbeTool) Parameters() map[string]any { return map[string]any{"type": "object"} }
func (p batchProbeTool) Execute(ctx context.Context, _ map[string]any) ([]agentctx.ContentBlock, error) {
	return nil, p.run(ctx)
}

func TestToolBatchDispatchBarrier(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("reject=%t", fail), func(t *testing.T) {
			app := newForkRewindTestApp(t, t.TempDir(), "s-batch")
			app.ag.Shutdown()
			app.cfg = config.DefaultConfig()
			app.compactorConfig = &compact.Config{}
			app.compactor = compact.NewCompactor(app.compactorConfig, llm.Model{}, "", "", 0, "")
			var requests, started atomic.Int32
			results := make(chan error, 2)
			want := []string{"c1", "c2"}
			app.registry.Register(batchProbeTool{run: func(ctx context.Context) error {
				started.Add(1)
				dir := agentctx.ToolExecutionSessionDir(ctx)
				callID := agentctx.ToolExecutionCallID(ctx)
				got, err := diskToolBatch(app.sess.GetDir())
				if dir != app.sess.GetDir() || (callID != "c1" && callID != "c2") {
					err = fmt.Errorf("tool entry bound to directory %q and call ID %q", dir, callID)
				}
				if _, loadErr := app.handleResume("s-batch"); loadErr == nil || !strings.Contains(loadErr.Error(), "busy") {
					err = fmt.Errorf("resume while a worker is active: %v, want busy", loadErr)
				}
				if err == nil && !reflect.DeepEqual(got, want) {
					err = fmt.Errorf("tool entry saw call IDs %v, want %v", got, want)
				}
				results <- err
				return err
			}})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				if requests.Add(1) == 1 {
					if fail {
						// Replace only this test's transcript path with a directory.
						path := filepath.Join(app.sess.GetDir(), "messages.jsonl")
						if _, err := os.Stat(path); err == nil {
							if err := os.Rename(path, path+".saved"); err != nil {
								t.Error(err)
							}
						}
						if err := os.Mkdir(path, 0o700); err != nil {
							t.Error(err)
						}
					}
					fmt.Fprint(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"probe","arguments":"{}"}},{"index":1,"id":"c2","type":"function","function":{"name":"probe","arguments":"{}"}}]},"finish_reason":null}]}`, "\n\n",
						`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`, "\n\n")
				} else {
					fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"done"},"finish_reason":null}]}`, "\n\n",
						`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`, "\n\n")
				}
			}))
			defer server.Close()
			app.model = llm.Model{ID: "test", Provider: "test", BaseURL: server.URL, API: "openai-completions"}
			app.apiKey = "test"
			ag := app.SetupAgent()
			defer ag.Shutdown()
			var turnError string
			// No app event emitter: observation is not the persistence mechanism.
			if err := ag.Prompt("run two probes"); err != nil {
				t.Fatal(err)
			}
			timer := time.NewTimer(5 * time.Second)
			defer timer.Stop()
		turn:
			for {
				select {
				case ev := <-ag.Events():
					switch ev.Type {
					case agent.EventError:
						turnError = ev.Error
					case agent.EventAgentEnd:
						break turn
					}
				case <-timer.C:
					t.Fatal("turn did not finish")
				}
			}
			if fail {
				if got := started.Load(); got != 0 || requests.Load() != 1 {
					t.Errorf("failed batch started %d tools and made %d model requests", got, requests.Load())
				}
				if !strings.Contains(turnError, "persist") {
					t.Errorf("missing persistence error: %q", turnError)
				}
				for _, m := range app.sess.GetMessages() {
					if len(m.ExtractToolCalls()) > 0 {
						t.Error("rejected batch visible in session memory")
					}
				}
				return
			}
			if started.Load() != 2 || requests.Load() != 2 {
				t.Fatalf("started %d tools and made %d model requests", started.Load(), requests.Load())
			}
			for range 2 {
				if err := <-results; err != nil {
					t.Error(err)
				}
			}
			loaded, err := session.LoadSession(app.sess.GetDir())
			if err != nil {
				t.Fatal(err)
			}
			var batchCount int
			var paired []string
			for _, m := range loaded.GetMessages() {
				if len(m.ExtractToolCalls()) > 0 {
					batchCount++
				}
				if m.Role == "toolResult" {
					paired = append(paired, m.ToolCallID)
				}
			}
			if batchCount != 1 || !reflect.DeepEqual(paired, want) {
				t.Errorf("persisted %d batches with result IDs %v, want 1 with %v", batchCount, paired, want)
			}
		})
	}
}

func TestResumeRepairsInterruptedToolBatch(t *testing.T) {
	app := newForkRewindTestApp(t, t.TempDir(), "s-interrupted")
	defer app.ag.Shutdown()
	batch := agentctx.NewAssistantMessage()
	for _, id := range []string{"c1", "c2", "c3"} {
		batch.Content = append(batch.Content, agentctx.ToolCallContent{Type: "toolCall", ID: id, Name: "bash"})
	}
	complete := agentctx.NewToolResultMessage("c1", "bash", []agentctx.ContentBlock{
		agentctx.TextContent{Type: "text", Text: "committed"},
	}, false)
	for _, msg := range []agentctx.AgentMessage{agentctx.NewUserMessage("run a batch"), batch, complete} {
		if _, err := app.sess.AppendMessage(msg); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if _, err := app.handleResume("s-interrupted"); err != nil {
			t.Fatal(err)
		}
		disk, err := session.LoadSession(app.sess.GetDir())
		if err != nil {
			t.Fatal(err)
		}
		for _, messages := range [][]agentctx.AgentMessage{disk.GetMessages(), app.ag.GetMessages()} {
			var ids []string
			for _, msg := range messages {
				if msg.Role != "toolResult" {
					continue
				}
				ids = append(ids, msg.ToolCallID)
				if msg.ToolCallID == "c1" {
					if msg.IsError || !reflect.DeepEqual(msg.Content, complete.Content) {
						t.Errorf("committed result changed: %+v", msg)
					}
				} else if !msg.IsError {
					t.Errorf("unknown result is not an error: %+v", msg)
				}
			}
			if !reflect.DeepEqual(ids, []string{"c1", "c2", "c3"}) {
				t.Errorf("result IDs = %v, want c1 c2 c3 exactly once", ids)
			}
		}
	}
}

func TestResumeRejectsLiveToolBatch(t *testing.T) {
	app := newForkRewindTestApp(t, t.TempDir(), "s-live-batch")
	defer app.ag.Shutdown()
	batch := agentctx.NewAssistantMessage()
	batch.Content = []agentctx.ContentBlock{agentctx.ToolCallContent{Type: "toolCall", ID: "live", Name: "bash"}}
	if _, err := app.sess.AppendMessage(batch); err != nil {
		t.Fatal(err)
	}
	app.isStreaming = true
	original := app.sess
	if _, err := app.handleResume("s-live-batch"); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Errorf("resume during tool execution: %v, want busy error", err)
	}
	if app.sess != original {
		t.Error("resume replaced the live session")
	}
	disk, err := session.LoadSession(original.GetDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range disk.GetMessages() {
		if msg.Role == "toolResult" {
			t.Errorf("live call was repaired as interrupted: %+v", msg)
		}
	}
}

func TestResumeRejectsSessionLockedByAnotherRuntime(t *testing.T) {
	app := newForkRewindTestApp(t, t.TempDir(), "s-locked-batch")
	defer app.ag.Shutdown()
	batch := agentctx.NewAssistantMessage()
	batch.Content = []agentctx.ContentBlock{agentctx.ToolCallContent{Type: "toolCall", ID: "live", Name: "bash"}}
	if _, err := app.sess.AppendMessage(batch); err != nil {
		t.Fatal(err)
	}
	lock, err := os.OpenFile(filepath.Join(app.sess.GetDir(), "messages.jsonl.turn.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if _, err := app.handleResume("s-locked-batch"); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("resume with another turn owner: %v, want busy error", err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	if _, err := app.handleResume("s-locked-batch"); err != nil {
		t.Fatal(err)
	}
	msgs := app.sess.GetMessages()
	last := msgs[len(msgs)-1]
	if last.Role != "toolResult" || last.ToolCallID != "live" || !last.IsError {
		t.Fatalf("resume after owner release did not repair batch: %+v", last)
	}
}

func TestNewSessionRejectsActiveTurn(t *testing.T) {
	app := newForkRewindTestApp(t, t.TempDir(), "s-active")
	defer app.ag.Shutdown()
	old := app.Session()
	_, release, err := old.BeginTurn()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := app.handleNewSession("next"); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("/new while a turn owns the WAL: %v, want busy", err)
	}
	if app.Session() != old || app.SessionID() != "s-active" {
		t.Fatal("failed /new changed the active session")
	}
}

func TestManualCompactionRejectsSessionLockedByAnotherRuntime(t *testing.T) {
	app := newForkRewindTestApp(t, t.TempDir(), "s-live-compact")
	defer app.ag.Shutdown()
	app.compactor = compact.NewCompactor(&compact.Config{}, llm.Model{}, "", "", 200_000, app.sess.GetDir())
	other, err := session.LoadSession(app.sess.GetDir())
	if err != nil {
		t.Fatal(err)
	}
	_, release, err := other.BeginTurn()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := app.handleCompact(""); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("compaction with another turn owner: %v, want busy error", err)
	}
}

func TestManualCompactionDoesNotPublishSuccessOnWALFailure(t *testing.T) {
	app := newForkRewindTestApp(t, t.TempDir(), "s-compact-wal")
	defer app.ag.Shutdown()
	// Advance the transcript through a separate Session so BeginTurn refreshes
	// the app's context from disk before attempting compaction.
	sess, err := session.LoadSession(app.Session().GetDir())
	if err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if _, err := sess.AppendMessage(agentctx.NewUserMessage(strings.Repeat("x", 200))); err != nil {
			t.Fatal(err)
		}
	}
	wal := filepath.Join(sess.GetDir(), "messages.jsonl")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// BeginTurn has already read the history; only the append should fail.
		if err := os.Rename(wal, wal+".saved"); err != nil {
			t.Error(err)
		}
		if err := os.Mkdir(wal, 0o700); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"summary"},"finish_reason":null}]}`, "\n\n",
			`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`, "\n\n")
	}))
	defer server.Close()
	model := llm.Model{ID: "test", BaseURL: server.URL, API: "openai-completions"}
	app.compactor = compact.NewCompactor(&compact.Config{KeepRecentTokens: 100}, model, "test", "", 200_000, "")
	var logs bytes.Buffer
	original := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(original)

	if result, err := app.compactNow("manual_command", false); result != nil || err == nil || !strings.Contains(err.Error(), "persist compaction") {
		t.Fatalf("compact: result=%+v err=%v, want persistence failure", result, err)
	}
	if got := len(app.ag.GetContext().RecentMessages); got != 10 {
		t.Errorf("failed compaction published %d messages, want the 10 original messages", got)
	}
	if strings.Contains(logs.String(), "Compact successful") {
		t.Error("compaction logged success without a persisted snapshot")
	}
}

func diskToolBatch(dir string) ([]string, error) {
	s, err := session.LoadSession(dir)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, m := range s.GetMessages() {
		for _, call := range m.ExtractToolCalls() {
			ids = append(ids, call.ID)
		}
	}
	return ids, nil
}
