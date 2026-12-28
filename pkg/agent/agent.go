package agent

import (
	"context"
	"errors"
	"fmt"
	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"log/slog"

	"github.com/tiancaiamao/ai/pkg/llm"
	"github.com/tiancaiamao/ai/pkg/prompt"
	traceevent "github.com/tiancaiamao/ai/pkg/traceevent"
)

const (
	agentBusyTimeout = 60 * time.Second // Wait timeout for agent lock
	traceFlushEvery  = 256
	traceFlushWindow = 1 * time.Second
	traceFlushTick   = 200 * time.Millisecond
	// eventDataQueueLimit bounds overflow data events; terminal events are retained.
	eventDataQueueLimit = 256

	// eventDrainTimeout bounds how long processPrompt waits for the loop to
	// finish pushing its tail events after the run's ctx was canceled
	// (steer/abort) before draining them for context writeback. Salvage
	// pushes happen within milliseconds of cancellation; the bound keeps
	// Steer responsive when a producer is wedged in a ctx-unaware tool.
	eventDrainTimeout = 500 * time.Millisecond
)

func shouldLogAgentEvent(eventType string) bool {
	if !traceevent.IsEventEnabled("log:agent_event_stream") {
		return false
	}
	switch eventType {
	case EventMessageUpdate, EventTextDelta, EventThinkingDelta, EventToolCallDelta:
		// Keep high-frequency agent stream logs additionally gated by event type switches.
		if eventType == EventMessageUpdate && !traceevent.IsEventEnabled("message_update") {
			return false
		}
		if eventType == EventTextDelta && !traceevent.IsEventEnabled("text_delta") {
			return false
		}
		if eventType == EventThinkingDelta && !traceevent.IsEventEnabled("thinking_delta") {
			return false
		}
		if eventType == EventToolCallDelta && !traceevent.IsEventEnabled("tool_call_delta") {
			return false
		}
		return true
	default:
		return true
	}
}

// ErrAgentBusy is returned when the agent is already processing a request.
var ErrAgentBusy = errors.New("agent is busy")

// Compactor interface is defined in pkg/context package.
// Agent uses agentctx.Compactor for context compression.
type Compactor = agentctx.Compactor

// CompactionResult is an alias to agentctx.CompactionResult.
type CompactionResult = agentctx.CompactionResult

// Agent represents an AI agent.
type Agent struct {
	mu            chan struct{}
	model         llm.Model
	apiKey        string
	systemPrompt  string
	context       *agentctx.AgentContext
	ctxMu         sync.RWMutex // Protects context.RecentMessages access
	eventChan     chan AgentEvent
	eventMu       sync.Mutex
	eventQueue    []queuedEvent
	eventStop     chan struct{}
	eventStopped  bool
	eventRunning  bool
	eventDone     chan struct{}
	currentStream *llm.EventStream[AgentEvent, []agentctx.AgentMessage]
	streamMu      sync.RWMutex
	// 	ctx             context.Context
	cancel        context.CancelFunc
	turnMu        sync.Mutex // Serializes correlated admission and cancellation.
	activeTurn    *correlatedTurn
	wg            sync.WaitGroup
	followUpQueue chan string // Queue for follow-up messages
	runLoopFn     func(ctx context.Context, prompts []agentctx.AgentMessage, agentCtx *agentctx.AgentContext, config *LoopConfig) *llm.EventStream[AgentEvent, []agentctx.AgentMessage]
	traceBuf      *traceevent.TraceBuf
	traceStop     chan struct{}
	traceDone     chan struct{}
	shutdownOnce  sync.Once
	traceSeq      atomic.Uint64
	manualCompact atomic.Bool

	// LoopConfig embedded for unified configuration management
	LoopConfig
}

// NewAgent creates a new agent with default configuration.
func NewAgent(model llm.Model, apiKey, systemPrompt string) *Agent {
	return NewAgentWithContext(model, apiKey, agentctx.NewAgentContext(systemPrompt))
}

// NewAgentFromConfig creates a new agent from a LoopConfig.
// This is the preferred constructor for production use.
func NewAgentFromConfig(model llm.Model, apiKey, systemPrompt string, cfg *LoopConfig) *Agent {
	return NewAgentFromConfigWithContext(model, apiKey, agentctx.NewAgentContext(systemPrompt), cfg)
}

// NewAgentWithContext creates a new agent with a custom context.
func NewAgentWithContext(model llm.Model, apiKey string, agentCtx *agentctx.AgentContext) *Agent {
	return NewAgentFromConfigWithContext(model, apiKey, agentCtx, DefaultLoopConfig())
}

// NewAgentFromConfigWithContext creates a new agent with a custom context from LoopConfig.
func NewAgentFromConfigWithContext(model llm.Model, apiKey string, agentCtx *agentctx.AgentContext, cfg *LoopConfig) *Agent {
	traceBuf := traceevent.NewTraceBuf()
	traceBuf.SetTraceID(traceevent.GenerateTraceID("session", 0))
	traceBuf.SetFlushEvery(traceFlushEvery)
	traceBuf.SetFlushInterval(traceFlushWindow)
	traceevent.SetActiveTraceBuf(traceBuf)

	// Ensure Executor is set in config
	if cfg.Executor == nil {
		cfg.Executor = NewToolExecutor(10, 60)
	}

	// Ensure ToolOutput is set in config
	if cfg.ToolOutput.MaxChars == 0 {
		cfg.ToolOutput = DefaultToolOutputLimits()
	}

	a := &Agent{
		mu:            make(chan struct{}, 1),
		model:         model,
		apiKey:        apiKey,
		systemPrompt:  agentCtx.SystemPrompt,
		context:       agentCtx,
		eventChan:     make(chan AgentEvent, 100),
		eventStop:     make(chan struct{}),
		followUpQueue: make(chan string, 100),
		runLoopFn:     RunLoop,
		traceBuf:      traceBuf,
		traceStop:     make(chan struct{}),
		traceDone:     make(chan struct{}),
		LoopConfig:    *cfg, // Embedded LoopConfig with applied options
	}

	// Set GetModel callback to enable dynamic model switching during loop execution.
	// This allows the loop to get the current model value after SetModel() is called.
	a.LoopConfig.GetModel = func() llm.Model {
		return a.model
	}

	// Set GetAPIKey callback to enable dynamic API key switching during loop execution.
	// This allows the loop to get the current API key value after SetAPIKey() is called.
	a.LoopConfig.GetAPIKey = func() string {
		return a.apiKey
	}
	a.LoopConfig.ConsumeManualCompaction = func() bool {
		return a.manualCompact.Swap(false)
	}

	go a.runTraceFlusher()
	return a
}

// RequestCompaction queues a manual compaction for the running agent loop.
// The request is consumed at the next safe step boundary.
func (a *Agent) RequestCompaction() {
	a.manualCompact.Store(true)
}

// HasPendingCompaction reports whether a manual compaction is queued.
func (a *Agent) HasPendingCompaction() bool {
	return a.manualCompact.Load()
}

// Prompt sends a user message to the agent and waits for completion.
// Waits up to agentBusyTimeout for the agent to become available.
func (a *Agent) Prompt(message string) error {
	timer := time.NewTimer(agentBusyTimeout)
	defer timer.Stop()

	baseCtx, cancel := context.WithCancel(context.Background())
	ctx := traceevent.WithTraceBuf(baseCtx, a.traceBuf)
	a.cancel = cancel

	select {
	case a.mu <- struct{}{}:
		a.wg.Add(1)
		go func() {
			defer func() { <-a.mu }()
			defer a.wg.Done()
			slog.Info("[Agent] Starting prompt", "message", message)

			a.processPrompt(ctx, message)

			// Check for follow-up messages
			for {
				select {
				case followUpMsg := <-a.followUpQueue:
					if ctx.Err() != nil {
						// This run was cancelled (e.g. Steer) while a follow-up
						// was queued. Put it back so the next run processes it
						// with a fresh context instead of running with a dead one.
						select {
						case a.followUpQueue <- followUpMsg:
						default: // queue full — drop rather than block forever
						}
						return
					}
					slog.Info("[Agent] Processing follow-up", "message", followUpMsg)
					a.processPrompt(ctx, followUpMsg)
				default:
					// No more follow-up messages
					return
				}
			}
		}()
		return nil
	case <-timer.C:
		return fmt.Errorf("agent busy timeout after %v", agentBusyTimeout)
	}
}

// processPrompt handles a single prompt (shared by Prompt and follow-up).
func (a *Agent) processPrompt(ctx context.Context, message string) {
	a.processTurn(ctx, message, nil)
}

func (a *Agent) processTurn(ctx context.Context, message string, turn *correlatedTurn) {
	hadError := false
	promptErrorMessage := ""
	promptErrorStack := ""

	a.rotateTraceForPrompt(ctx)
	defer a.finalizeTraceForPrompt(ctx)

	// Create span for prompt processing - auto-records begin/end
	span := traceevent.StartSpan(ctx, "prompt", traceevent.CategoryEvent,
		traceevent.Field{Key: "message", Value: message})
	defer span.End()

	// Create child span for event iteration
	eventLoopSpan := span.StartChild("event_loop",
		traceevent.Field{Key: "turn_count", Value: len(a.context.RecentMessages)})
	defer eventLoopSpan.End()

	var prompts []agentctx.AgentMessage
	if message != "" {
		prompts = []agentctx.AgentMessage{agentctx.NewUserMessage(message)}
	}

	slog.Info("[Agent] Starting RunLoop")
	stream := a.runLoopFn(ctx, prompts, a.context, &a.LoopConfig)
	a.setCurrentStream(stream)
	defer a.setCurrentStream(nil)

	// Emit events to channel
	slog.Info("[Agent] Starting event iteration")
	eventCount := 0
	handleEvent := func(event llm.IterResult[AgentEvent]) {
		traceFields := []traceevent.Field{
			{Key: "event_at", Value: event.Value.EventAt},
		}
		if event.Value.Message != nil {
			traceFields = append(traceFields,
				traceevent.Field{Key: "role", Value: event.Value.Message.Role},
				traceevent.Field{Key: "stop_reason", Value: event.Value.Message.StopReason},
			)
		}
		if event.Value.ToolName != "" {
			traceFields = append(traceFields,
				traceevent.Field{Key: "tool_name", Value: event.Value.ToolName},
				traceevent.Field{Key: "tool_call_id", Value: event.Value.ToolCallID},
			)
		}
		if event.Value.Type == EventError {
			if event.Value.Error != "" {
				traceFields = append(traceFields, traceevent.Field{Key: "error_message", Value: event.Value.Error})
			}
			if event.Value.ErrorStack != "" {
				traceFields = append(traceFields, traceevent.Field{Key: "error_stack", Value: event.Value.ErrorStack})
			}
		}

		traceevent.Log(ctx, traceevent.CategoryEvent, event.Value.Type, traceFields...)

		if update, ok := event.Value.AssistantMessageEvent.(AssistantMessageEvent); ok {
			traceevent.Log(ctx, traceevent.CategoryEvent, "message_update",
				traceevent.Field{Key: "update_type", Value: update.Type},
				traceevent.Field{Key: "content_index", Value: update.ContentIndex},
			)
			switch update.Type {
			case "text_start":
				traceevent.Log(ctx, traceevent.CategoryLLM, "assistant_text",
					traceevent.Field{Key: "state", Value: "start"})
			case "text_end":
				traceevent.Log(ctx, traceevent.CategoryLLM, "assistant_text",
					traceevent.Field{Key: "state", Value: "end"})
			}
		}

		eventCount++
		if shouldLogAgentEvent(event.Value.Type) {
			slog.Info("[Agent] Got event", "type", event.Value.Type)
		}

		switch event.Value.Type {
		case EventError:
			hadError = true
			if event.Value.Error != "" {
				promptErrorMessage = event.Value.Error
			}
			if event.Value.ErrorStack != "" {
				promptErrorStack = event.Value.ErrorStack
			}
		case EventTurnEnd:
			if event.Value.Message == nil {
				hadError = true
			} else if event.Value.Message.StopReason == "error" || event.Value.Message.StopReason == "aborted" {
				hadError = true
			}
		}

		// Update context with new messages
		if event.Value.Type == EventMessageEnd {
			msg := event.Value.Message
			if msg != nil && msg.Role == "user" {
				a.ctxMu.Lock()
				a.context.AddMessage(*msg)
				a.ctxMu.Unlock()
			}
		}
		if event.Value.Type == EventTurnEnd {
			msg := event.Value.Message
			if msg != nil {
				a.ctxMu.Lock()
				a.context.AddMessage(*msg)
				a.ctxMu.Unlock()
			}
			for _, tr := range event.Value.ToolResults {
				a.ctxMu.Lock()
				a.context.AddMessage(tr)
				a.ctxMu.Unlock()
			}
			// Auto-compaction is owned by runInnerLoop pre-LLM checks.
			// Keeping a second trigger here causes duplicate context management runs.
		}
		if event.Value.Type == EventCompactionEnd {
			// Sync compaction result to the outer context immediately.
			// Without this, a.context.RecentMessages keeps growing via
			// AddMessage above while the loop's currentCtx gets compacted.
			// If EventAgentEnd is never consumed (e.g. Steer cancels ctx),
			// the next prompt starts with the stale un-compacted messages,
			// triggering a spurious compaction.
			if len(event.Value.Messages) > 0 {
				a.ctxMu.Lock()
				a.context.RecentMessages = append([]agentctx.AgentMessage(nil), event.Value.Messages...)
				a.ctxMu.Unlock()
			}
		}
		if event.Value.Type == EventAgentEnd {
			// Keep in-memory context consistent with loop-side mutations
			// (e.g. auto-compaction editing older messages).
			a.ctxMu.Lock()
			a.context.RecentMessages = append([]agentctx.AgentMessage(nil), event.Value.Messages...)
			a.ctxMu.Unlock()
		}

		// A correlated end is emitted once, after cancellation drain and
		// admission release. Legacy prompts still forward stream ends.
		if turn != nil {
			event.Value.TurnID = turn.id
			event.Value.TurnOrigin = turn.origin
			if event.Value.Type == EventAgentEnd {
				turn.end = event.Value
				return
			}
		}
		a.emitEvent(event.Value)
	}

	for event := range stream.Iterator(ctx) {
		if event.Done {
			slog.Info("[Agent] Event stream done", "totalEvents", eventCount)
			break
		}
		handleEvent(event)
	}

	// When ctx is canceled mid-run (steer/abort), Iterator returns on
	// ctx.Done() without draining events the loop pushed afterwards — the
	// salvaged "aborted" assistant message plus its turn_end among them.
	// Wait briefly for the producer to finish, then process whatever is
	// queued so the aborted message reaches a.context (and session
	// persistence) instead of being silently dropped.
	//
	// Drained agent_end events are skipped: abortCurrentStream already emits
	// its synthetic copy directly (re-emitting here would duplicate the
	// subscriber signal), and its snapshot may predate the salvage in this
	// same batch — reprocessing the overwrite would wipe the turn_end
	// writeback above. Baseline parity also gives steer's old run no
	// agent_end; loop-side compaction still syncs via EventCompactionEnd.
	stream.WaitDone(eventDrainTimeout)
	for _, tail := range stream.DrainQueued() {
		if tail.Type == EventAgentEnd {
			continue
		}
		handleEvent(llm.IterResult[AgentEvent]{Value: tail})
	}
	span.AddField("error", hadError)
	if hadError {
		if promptErrorMessage == "" {
			promptErrorMessage = "prompt failed"
		}
		span.AddField("error_message", promptErrorMessage)
		if promptErrorStack != "" {
			span.AddField("error_stack", promptErrorStack)
		}
	}

	if turn != nil && hadError {
		turn.end.IsError = true
		turn.end.Error = promptErrorMessage
		turn.end.ErrorStack = promptErrorStack
	}

	slog.Info("[Agent] Prompt completed")
}

func (a *Agent) rotateTraceForPrompt(ctx context.Context) {
	if a.traceBuf == nil {
		return
	}
	if err := a.traceBuf.DiscardOrFlush(ctx); err != nil {
		slog.Error("[Agent] Failed to rotate trace file", "error", err)
	}

	// Increment prompt count for unique trace file naming
	if handler := traceevent.GetHandler(); handler != nil {
		if fh, ok := handler.(*traceevent.FileHandler); ok {
			fh.IncrementPromptCount()
		}
	}

	seq := int(a.traceSeq.Add(1))
	a.traceBuf.SetTraceID(traceevent.GenerateTraceID("session", seq))
}

func (a *Agent) finalizeTraceForPrompt(ctx context.Context) {
	if a.traceBuf == nil {
		return
	}
	if err := a.traceBuf.Flush(ctx); err != nil {
		slog.Error("[Agent] Failed to flush prompt trace", "error", err)
	}
}

func (a *Agent) runTraceFlusher() {
	ticker := time.NewTicker(traceFlushTick)
	defer ticker.Stop()
	defer close(a.traceDone)
	for {
		select {
		case <-a.traceStop:
			return
		case <-ticker.C:
			if a.traceBuf != nil {
				_ = a.traceBuf.FlushIfNeeded(context.Background())
			}
		}
	}
}

func (a *Agent) shutdownTracing() {
	a.shutdownOnce.Do(func() {
		if a.traceStop != nil {
			close(a.traceStop)
			<-a.traceDone
		}
		if a.traceBuf != nil {
			if err := a.traceBuf.DiscardOrFlush(context.Background()); err != nil {
				slog.Error("[Agent] Failed to flush trace", "error", err)
			}
			traceevent.ClearActiveTraceBuf(a.traceBuf)
		}
	})
}

// Wait waits for all agent operations to complete.
func (a *Agent) Wait() {
	a.wg.Wait()
}

// Shutdown stops and joins event delivery, discards undelivered events, and finalizes tracing.
func (a *Agent) Shutdown() {
	a.eventMu.Lock()
	if !a.eventStopped {
		a.eventStopped = true
		close(a.eventStop)
	}
	done := a.eventDone
	a.eventMu.Unlock()
	if done != nil {
		<-done
	}
	a.eventMu.Lock()
	for _, item := range a.eventQueue {
		if item.barrier != nil {
			close(item.barrier)
		}
	}
	a.eventQueue = nil
	for {
		select {
		case <-a.eventChan:
		default:
			a.eventMu.Unlock()
			a.shutdownTracing()
			return
		}
	}
}

// Steer interrupts the current execution and sends a new message.
func (a *Agent) Steer(message string) {
	message = strings.TrimSpace(message)
	if message == "" {
		slog.Warn("[Agent] Steer called with empty message")
		return
	}

	// Cancel current execution
	if a.cancel != nil {
		a.cancel()
	}

	// Wait for the old loop to fully exit before touching AgentState.
	// The old loop holds a.mu via Prompt's goroutine; acquiring it
	// here guarantees the old loop has released all references to the
	// shared *AgentState.
	a.mu <- struct{}{}

	// Reset tool-call counter — steer is a fresh start, the new loop
	// should not inherit the old loop's compaction timing.
	a.context.AgentState.ToolCallsSinceLastTrigger = 0

	// Release mu — Prompt will re-acquire it.
	<-a.mu

	// Create new context
	ctx, cancel := context.WithCancel(context.Background())
	if a.traceBuf != nil {
		ctx = traceevent.WithTraceBuf(ctx, a.traceBuf)
	}
	// 	a.ctx = ctx
	a.cancel = cancel

	// Send prompt with steering message
	if err := a.Prompt(message); err != nil {
		if errors.Is(err, ErrAgentBusy) {
			if followErr := a.FollowUp(message); followErr != nil {
				slog.Error("[Agent] Steer follow-up failed", "error", followErr)
			}
			return
		}
		slog.Error("[Agent] Steer prompt failed", "error", err)
	}
}

// Abort stops the current execution.
func (a *Agent) Abort() {
	a.turnMu.Lock()
	if turn := a.activeTurn; turn != nil {
		turn.cancel()
		a.turnMu.Unlock()
		return
	}
	a.turnMu.Unlock()
	slog.Info("[Agent] Abort called, canceling context")
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	aborted := a.abortCurrentStream()
	if aborted {
		a.clearFollowUps()
	}
	// 	ctx, cancel := context.WithCancel(context.Background())
	// 	if a.traceBuf != nil {
	// 		ctx = traceevent.WithTraceBuf(ctx, a.traceBuf)
	// 	}
	// 	a.ctx = ctx
	// 	a.cancel = cancel
	slog.Info("[Agent] Context canceled, waiting for agent to finish")
}

// FollowUp adds a message to be processed after the current prompt completes.
func (a *Agent) FollowUp(message string) error {
	select {
	case a.followUpQueue <- message:
		slog.Info("[Agent] Follow-up queued", "message", message)
		return nil
	default:
		return fmt.Errorf("follow-up queue full")
	}
}

// Events returns the event channel.
func (a *Agent) Events() <-chan AgentEvent {
	return a.eventChan
}

// GetState returns the current agent state.
func (a *Agent) GetState() map[string]any {
	return map[string]any{
		"model":        a.model,
		"systemPrompt": a.systemPrompt,
		"messageCount": len(a.context.RecentMessages),
		"toolCount":    len(a.context.Tools),
	}
}

// SetModel updates the active model configuration.
func (a *Agent) SetModel(model llm.Model) {
	a.model = model
	a.LoopConfig.Model = model // Keep LoopConfig in sync for loop that reads from config
}

// SetAPIKey updates the API key for the active model.
func (a *Agent) SetAPIKey(apiKey string) {
	a.apiKey = apiKey
}

// GetModel returns the active model configuration.
func (a *Agent) GetModel() llm.Model {
	return a.model
}

// GetMessages returns all messages in the context.
func (a *Agent) GetMessages() []agentctx.AgentMessage {
	a.ctxMu.RLock()
	defer a.ctxMu.RUnlock()
	return a.context.RecentMessages
}

// AddTool adds a tool to the agent.
func (a *Agent) AddTool(tool agentctx.Tool) {
	a.context.AddTool(tool)
}

// SetContext sets the agent context.
func (a *Agent) SetContext(ctx *agentctx.AgentContext) {
	if ctx != nil && len(ctx.Tools) == 0 && a.context != nil && len(a.context.Tools) > 0 {
		ctx.Tools = append(ctx.Tools, a.context.Tools...)
	}
	a.context = ctx
}

// GetContext returns the agent context.
func (a *Agent) GetContext() *agentctx.AgentContext {
	return a.context
}

// SetCompactor sets the compactor for automatic context compression.
func (a *Agent) SetCompactor(compactor Compactor) {
	a.LoopConfig.Compactor = compactor
}

// SetExecutor sets the tool executor for concurrency control.
func (a *Agent) SetExecutor(executor ToolExecutor) {
	a.LoopConfig.Executor = executor
}

// SetToolOutputLimits sets truncation limits for tool output.
func (a *Agent) SetToolOutputLimits(limits ToolOutputLimits) {
	a.LoopConfig.ToolOutput = normalizeToolOutputLimits(limits)
}

// SetToolCallCutoff sets threshold for automatic tool output summarization.
func (a *Agent) SetToolCallCutoff(cutoff int) {
	if cutoff < 0 {
		cutoff = 0
	}
	a.LoopConfig.ToolCallCutoff = cutoff
}

// SetThinkingLevel controls reasoning depth instructions sent to the model.
func (a *Agent) SetThinkingLevel(level string) {
	a.LoopConfig.ThinkingLevel = prompt.NormalizeThinkingLevel(level)
}

// SetAutoRetry enables/disables LLM automatic retry behavior.
func (a *Agent) SetAutoRetry(enabled bool) {
	if enabled {
		if a.LoopConfig.MaxLLMRetries <= 0 {
			a.LoopConfig.MaxLLMRetries = defaultLLMMaxRetries
		}
		if a.LoopConfig.RetryBaseDelay <= 0 {
			a.LoopConfig.RetryBaseDelay = defaultRetryBaseDelay
		}
		return
	}
	a.LoopConfig.MaxLLMRetries = 0
}

// SetContextWindow sets the context window for the model.
func (a *Agent) SetContextWindow(contextWindow int) {
	if contextWindow < 0 {
		contextWindow = 0
	}
	a.LoopConfig.ContextWindow = contextWindow
}

// SetAgentContextPrefix sets the skills + AGENTS.md prefix that is injected as
// the first message of every request.
//
// The agent embeds a copy of the LoopConfig it was built from, so a change made
// after construction (for example after switching sessions) does not reach the
// running loop on its own. Callers must update it here, otherwise the loop and
// the compactor send different prefixes and every request loses its prefix
// cache.
func (a *Agent) SetAgentContextPrefix(prefix string) {
	a.LoopConfig.AgentContextPrefix = prefix
}

// GetPendingFollowUps returns the number of queued follow-up messages.
func (a *Agent) GetPendingFollowUps() int {
	return len(a.followUpQueue)
}

type queuedEvent struct {
	event   AgentEvent
	barrier chan struct{}
}

// FlushEvents reports when all events queued before this call have entered Events,
// or when Shutdown aborts delivery. A consumer must be actively draining Events.
func (a *Agent) FlushEvents() <-chan struct{} {
	done := make(chan struct{})
	a.eventMu.Lock()
	defer a.eventMu.Unlock()
	if len(a.eventQueue) == 0 || a.eventStopped {
		close(done)
	} else {
		a.eventQueue = append(a.eventQueue, queuedEvent{barrier: done})
	}
	return done
}

func (a *Agent) emitEvent(event AgentEvent) {
	a.eventMu.Lock()
	defer a.eventMu.Unlock()
	if a.eventStopped {
		slog.Warn("[Agent] Event emitted after shutdown", "type", event.Type)
		return
	}
	if len(a.eventQueue) == 0 {
		select {
		case a.eventChan <- event:
			return
		default:
		}
	}
	// Overflow data is lossy so an unattended consumer cannot grow the queue
	// without bound. Agent-end events are never dropped: their number is not
	// bounded if callers repeatedly start turns without consuming events.
	if event.Type != EventAgentEnd && len(a.eventQueue) >= eventDataQueueLimit {
		return
	}
	a.eventQueue = append(a.eventQueue, queuedEvent{event: event})
	if !a.eventRunning {
		a.eventRunning = true
		a.eventDone = make(chan struct{})
		go a.deliverEvents()
	}
}

func (a *Agent) deliverEvents() {
	for {
		a.eventMu.Lock()
		if len(a.eventQueue) == 0 || a.eventStopped {
			a.eventRunning = false
			close(a.eventDone)
			a.eventMu.Unlock()
			return
		}
		item := a.eventQueue[0]
		if item.barrier != nil {
			close(item.barrier)
			a.eventQueue[0] = queuedEvent{}
			a.eventQueue = a.eventQueue[1:]
			a.eventMu.Unlock()
			continue
		}
		a.eventMu.Unlock()
		select {
		case a.eventChan <- item.event:
		case <-a.eventStop:
			a.eventMu.Lock()
			a.eventRunning = false
			close(a.eventDone)
			a.eventMu.Unlock()
			return
		}
		a.eventMu.Lock()
		a.eventQueue[0] = queuedEvent{}
		a.eventQueue = a.eventQueue[1:]
		a.eventMu.Unlock()
	}
}

func (a *Agent) setCurrentStream(stream *llm.EventStream[AgentEvent, []agentctx.AgentMessage]) {
	a.streamMu.Lock()
	a.currentStream = stream
	a.streamMu.Unlock()
}

func (a *Agent) getCurrentStream() *llm.EventStream[AgentEvent, []agentctx.AgentMessage] {
	a.streamMu.RLock()
	stream := a.currentStream
	a.streamMu.RUnlock()
	return stream
}

func (a *Agent) abortCurrentStream() bool {
	stream := a.getCurrentStream()
	a.ctxMu.RLock()
	recent := append([]agentctx.AgentMessage(nil), a.context.RecentMessages...)
	a.ctxMu.RUnlock()

	agentEnd := NewAgentEndEvent(recent)
	if stream != nil && !stream.IsDone() {
		stream.Push(agentEnd)
	}
	// Always emit directly to the event channel. When ctx is cancelled the
	// iterator exits on ctx.Done() and processPrompt clears currentStream,
	// so by the time we get here the stream may be nil or done. Subscribers
	// (UI, event collectors) still need agent_end to reset their state.
	a.emitEvent(agentEnd)
	return stream != nil && !stream.IsDone()
}

func (a *Agent) clearFollowUps() {
	for {
		select {
		case <-a.followUpQueue:
		default:
			return
		}
	}
}
