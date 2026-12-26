package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/llm"
	traceevent "github.com/tiancaiamao/ai/pkg/traceevent"
	"log/slog"
	"strings"
	"time"
)

const (
	defaultLoopMaxConsecutiveToolCalls = 6
	defaultLoopMaxToolCallsPerName     = 60
	defaultMalformedToolCallRecoveries = 2
	defaultEmptyResponseMaxRetries     = 2
	defaultRuntimeMetaHeartbeatTurns   = 6
	defaultLLMTotalTimeout             = 10 * time.Minute // Total timeout for LLM request
	defaultLLMFirstResponseTimeout     = 2 * time.Minute  // Timeout between streaming chunks (2min)
)

// SessionJournal records a turn in the same order the loop changes its context.
type SessionJournal interface {
	BeginTurn() ([]agentctx.AgentMessage, func(), error)
	AppendMessage(agentctx.AgentMessage) (string, error)
	AppendCompaction(string, []agentctx.AgentMessage) (string, error)
}

type LoopConfig struct {
	Model  llm.Model
	APIKey string
	// GetModel returns the current model. If nil, falls back to Model field.
	// This allows dynamic model switching without restarting the loop.
	GetModel func() llm.Model
	// GetAPIKey returns the current API key. If nil, falls back to APIKey field.
	// This allows dynamic API key switching without restarting the loop.
	GetAPIKey func() string
	// GetWorkingDir returns the current working directory for runtime_state telemetry.
	GetWorkingDir func() string
	// GetStartupPath returns the startup/root path for runtime_state telemetry.
	GetStartupPath func() string
	// GetSessionDir returns the session directory for checkpoint management.
	GetSessionDir func() string
	// GetSessionID returns the active conversation ID for provider request metadata.
	GetSessionID func() string
	// GetSessionJournal binds persistence once per turn. A nil callback is for in-memory loops.
	GetSessionJournal func() SessionJournal
	// TaskCompletions enables the experimental managed-shell inbox.
	TaskCompletions bool
	// RunID is the run ID assigned by the parent ai serve process.
	// Empty when running standalone (ai acp without ai serve).
	RunID string
	// Role is the agent role selected at startup (for example, reviewer).
	// Empty when running with the embedded default role.
	Role       string
	Executor   ToolExecutor // agentctx.Tool executor with concurrency control
	ToolOutput ToolOutputLimits
	Compactor  agentctx.Compactor // Context compression
	// ToolCallCutoff summarizes the oldest tool outputs when visible tool results exceed this.
	ToolCallCutoff int
	// ThinkingLevel: off, minimal, low, medium, high, xhigh.
	ThinkingLevel string
	// MaxLLMRetries is the maximum number of retries for LLM calls.
	MaxLLMRetries int
	// RetryBaseDelay is the base delay for exponential backoff.
	RetryBaseDelay time.Duration
	// MaxConsecutiveToolCalls is the maximum number of consecutive identical tool call signatures (0=default, <0=disabled).
	MaxConsecutiveToolCalls int
	// MaxToolCallsPerName is the maximum number of tool calls per tool name in one run (0=default, <0=disabled).
	MaxToolCallsPerName int
	// ContextWindow is the context window for the model (0=use default 128000).
	ContextWindow int
	// LLMTotalTimeout is the total timeout for an LLM request (default 10min).
	LLMTotalTimeout time.Duration
	// LLMFirstResponseTimeout is the timeout between streaming chunks (default 2min).
	LLMFirstResponseTimeout time.Duration

	// MaxLoopGuardFeedback is the number of feedback rounds the loop guard gives
	// the LLM before escalating to a hard abort (0=default=2).
	MaxLoopGuardFeedback int
	// Hooks is the hook registry for BeforeModel/AfterTool/AfterAgent hooks.
	// Nil is safe — all Run* methods are no-ops.
	Hooks *HookRegistry
	// AgentContextPrefix combines skills and project-level instructions (AGENTS.md)
	// into a single user message injected before the first user message on each LLM call.
	// Empty means no injection.
	// Merging into one message and placing it in the prefix maximizes provider
	// prefix cache hits — both skills and instructions are stable within a session.
	AgentContextPrefix string

	// ConsumeManualCompaction reports and consumes a pending manual compaction request.
	// It is called by the agent loop at a safe step boundary.
	ConsumeManualCompaction func() bool
}

// getEffectiveModel returns the current model, using GetModel callback if available.
func getEffectiveModel(config *LoopConfig) llm.Model {
	if config.GetModel != nil {
		return config.GetModel()
	}
	return config.Model
}

// getEffectiveAPIKey returns the current API key, using GetAPIKey callback if available.
func getEffectiveAPIKey(config *LoopConfig) string {
	if config.GetAPIKey != nil {
		return config.GetAPIKey()
	}
	return config.APIKey
}

// DefaultLoopConfig returns a default LoopConfig with sensible values.
func DefaultLoopConfig() *LoopConfig {
	return &LoopConfig{
		ToolCallCutoff:          10,
		ThinkingLevel:           "high",
		MaxLLMRetries:           defaultLLMMaxRetries,
		RetryBaseDelay:          defaultRetryBaseDelay,
		Executor:                NewToolExecutor(10, 60),
		ToolOutput:              DefaultToolOutputLimits(),
		LLMTotalTimeout:         defaultLLMTotalTimeout,
		LLMFirstResponseTimeout: defaultLLMFirstResponseTimeout,
	}
}

var streamAssistantResponseFn = streamAssistantResponse

// RunLoop starts a new agent loop with the given prompts.
func RunLoop(
	ctx context.Context,
	prompts []agentctx.AgentMessage,
	agentCtx *agentctx.AgentContext,
	config *LoopConfig,
) *llm.EventStream[AgentEvent, []agentctx.AgentMessage] {
	stream := llm.NewEventStream[AgentEvent, []agentctx.AgentMessage](
		func(e AgentEvent) bool { return e.Type == EventAgentEnd },
		func(e AgentEvent) []agentctx.AgentMessage { return e.Messages },
	)

	go func() {
		// Panic recovery must be registered after stream.End so it
		// executes BEFORE stream.End (defers are LIFO). If we recover
		// from a panic, we push error events before stream.End closes
		// the stream.
		defer stream.End(nil)
		defer func() {
			if r := recover(); r != nil {
				slog.Error("[Loop] Agent loop panic (recovered)",
					"panic", r,
					"turn", "unknown")
				stream.Push(NewErrorEvent(fmt.Errorf("agent loop panic (recovered): %v", r)))
				stream.Push(NewAgentEndEvent(agentCtx.RecentMessages))
			}
		}()

		var journal SessionJournal
		var releaseTurn func()
		history := agentCtx.RecentMessages
		if config.GetSessionJournal != nil {
			journal = config.GetSessionJournal()
			if journal != nil {
				fresh, release, err := journal.BeginTurn()
				if err != nil {
					stream.Push(NewAgentStartEvent())
					stream.Push(NewTurnStartEvent())
					stream.Push(NewErrorEvent(fmt.Errorf("begin session turn: %w", err)))
					stream.Push(NewAgentEndEvent(history))
					return
				}
				releaseTurn = release
				defer release()
				if fresh != nil {
					history = fresh
				}
			}
		}

		// Freeze the runtime_state snapshot as a persisted message at the
		// turn boundary (codex-style delta append): state changes add new
		// messages before the user input instead of rewriting history, so
		// requests stay append-only for provider prefix caching.
		turnPrompts := prompts
		// Use the refreshed history when deriving runtime_state deltas.
		snapshotCtx := *agentCtx
		snapshotCtx.RecentMessages = history
		if runtimeMsg := runtimeStateTurnMessage(&snapshotCtx, config); runtimeMsg != nil {
			turnPrompts = append([]agentctx.AgentMessage{*runtimeMsg}, prompts...)
		}

		newMessages := append([]agentctx.AgentMessage{}, turnPrompts...)
		// Copy history onto a fresh backing array: processPrompt's event
		// writebacks (AddMessage) append to agentCtx.RecentMessages from its
		// own goroutine, so appending in place here would make this loop
		// write and read the same slots concurrently (data race flagged by
		// TestSteerMidThinking_NextRequestCarriesPartialThinking under -race).
		currentCtx := &agentctx.AgentContext{
			SystemPrompt:   agentCtx.SystemPrompt,
			RecentMessages: append(append([]agentctx.AgentMessage{}, history...), turnPrompts...),
			Tools:          agentCtx.Tools,
			AgentState:     agentCtx.AgentState,
		}
		currentCtx.SetAllowedTools(agentCtx.GetAllowedTools())

		stream.Push(NewAgentStartEvent())
		stream.Push(NewTurnStartEvent())

		runInnerLoop(ctx, currentCtx, newMessages, config, stream, journal, releaseTurn)
	}()

	return stream
}

// runInnerLoop contains the core loop logic.
func runInnerLoop(
	ctx context.Context,
	agentCtx *agentctx.AgentContext,
	newMessages []agentctx.AgentMessage,
	config *LoopConfig,
	stream *llm.EventStream[AgentEvent, []agentctx.AgentMessage],
	journal SessionJournal,
	releaseTurn func(),
) {
	span := traceevent.StartSpan(ctx, "runInnerLoop", traceevent.CategoryEvent)
	defer span.End()

	state := newLoopState(config, agentCtx, stream, newMessages, journal, releaseTurn)

	for i, msg := range newMessages {
		if !state.persistMessage(msg) {
			// This prompt and all following prompts were not committed.
			agentCtx.RecentMessages = agentCtx.RecentMessages[:len(agentCtx.RecentMessages)-len(newMessages)+i]
			state.endPersistenceFailure()
			return
		}
		stream.Push(NewMessageStartEvent(msg))
		stream.Push(NewMessageEndEvent(msg))
	}

	for {
		if state.shouldStop(ctx) {
			return
		}

		// Pre-LLM compaction: check thresholds and compact if needed.
		_, _ = state.performCompaction(ctx, "pre_llm_threshold", true, false, true)
		if state.persistenceFailed {
			state.endPersistenceFailure()
			return
		}

		taskClaims, err := state.appendTaskCompletions()
		if err != nil {
			stream.Push(NewErrorEvent(fmt.Errorf("prepare task completions: %w", err)))
			state.end()
			return
		}

		// Run BeforeModel hooks: fan-out, inject additional messages before LLM call.
		config.Hooks.RunBeforeModel(HookContext{
			Ctx:      ctx,
			AgentCtx: agentCtx,
			Config:   config,
		}, agentCtx.RecentMessages)

		// Stream assistant response with retry logic.
		msg, err := streamAssistantResponseWithRetry(state.withOutstandingTasks(ctx), agentCtx, config, stream)
		if err != nil {
			if llm.IsContextLengthExceeded(err) && config.Compactor != nil && state.compactionRecs < maxCompactionRecoveries {
				_, recoveryErr := state.performCompaction(ctx, "context_limit_recovery", false, true, true)
				if state.persistenceFailed {
					state.endPersistenceFailure()
					return
				}
				if recoveryErr == nil {
					continue
				}
			}

			slog.Error("Error streaming response", "error", err)
			traceFields := []traceevent.Field{
				{Key: "error_message", Value: err.Error()},
			}
			if stack := ErrorStack(err); stack != "" {
				traceFields = append(traceFields, traceevent.Field{Key: "error_stack", Value: stack})
			}
			traceevent.Log(ctx, traceevent.CategoryEvent, "run_loop_error", traceFields...)
			stream.Push(NewErrorEvent(err))
			stream.Push(NewTurnEndEvent(msg, nil))
			state.end()
			return
		}

		if msg == nil {
			state.end()
			return
		}

		var guardResult ObserveResult
		if msg.StopReason != "error" && msg.StopReason != "aborted" {
			ensureBatchCallIDs(msg)
			guardResult = state.checkToolLoopGuard(msg)
		}
		responseID, err := journalEntry(journal, *msg)
		if err != nil {
			stream.Push(NewErrorEvent(err))
			state.endPersistenceFailure()
			return
		}
		if err := state.acknowledgeTaskCompletions(ctx, taskClaims, responseID, msg); err != nil {
			stream.Push(NewErrorEvent(fmt.Errorf("record task completion receipt: %w", err)))
		}
		if config.GetSessionJournal != nil {
			stream.Push(NewMessageEndEvent(*msg))
		}
		agentCtx.RecentMessages = append(agentCtx.RecentMessages, *msg)
		state.newMessages = append(state.newMessages, *msg)

		// Update AgentState with token usage after successful LLM response.
		if msg.Usage != nil && msg.Usage.TotalTokens > 0 {
			const defaultContextWindow = 200000
			tokensMax := defaultContextWindow
			if config.ContextWindow > 0 {
				tokensMax = config.ContextWindow
			}
			agentCtx.AgentState.TokensUsed = msg.Usage.TotalTokens
			agentCtx.AgentState.TokensLimit = tokensMax
			agentCtx.AgentState.TotalTurns = len(agentCtx.RecentMessages)
		}

		// Check for error or abort (special cases that end the loop immediately).
		if msg.StopReason == "error" || (msg.StopReason == "aborted" && !guardResult.HardAbort) {
			stream.Push(NewTurnEndEvent(msg, nil))
			state.end()
			return
		}

		// Non-success stopReasons (network error, rate limit, content filter,
		// ...) are sanitized in streamAssistantResponse before message_end is
		// emitted, so no extra handling is needed here.

		hasMore, toolResults := state.processToolCalls(ctx, msg, guardResult)

		stream.Push(NewTurnEndEvent(msg, toolResults))
		if state.persistenceFailed {
			state.end()
			return
		}

		// A manual compact requested during a turn runs after the completed
		// tool step and before the next model call. For a final response, this
		// also runs before agent_end below.
		if config.ConsumeManualCompaction != nil && config.ConsumeManualCompaction() {
			_, _ = state.performCompaction(ctx, "manual_command", false, false, false)
			if state.persistenceFailed {
				state.end()
				return
			}
		}

		// If no more tool calls, end the conversation.
		if !hasMore {
			if maybeRecoverMalformedToolCall(ctx, agentCtx, &state.newMessages, stream, msg, &state.malformedRecs) {
				continue
			}

			// Loop guard hard-abort recovery: give the LLM one final turn
			// to produce a text response to the user instead of silently
			// terminating. The sanitized assistant message has no tool calls.
			if msg.StopReason == "aborted" && !state.guardAbortRecovery {
				state.guardAbortRecovery = true
				slog.Info("[Loop] loop guard hard abort — giving LLM one recovery turn")
				continue
			}

			// Check for empty response: stop_reason=stop but no actionable content.
			if msg.StopReason == "stop" && isEmptyActionableResponse(msg) && state.emptyRetries < defaultEmptyResponseMaxRetries {
				state.emptyRetries++
				slog.Warn("[Loop] LLM returned stop_reason=stop with empty actionable output (no text, no tool calls); retrying",
					"stopReason", msg.StopReason,
					"retry_attempt", state.emptyRetries,
					"max_retries", defaultEmptyResponseMaxRetries,
				)
				// Inject a user nudge before retrying. Retrying with a history
				// that ends on the empty assistant message makes the request
				// carry consecutive trailing assistant messages, which strict
				// providers reject (llama.cpp: "Cannot have 2 or more assistant
				// messages at the end of the list"), and gives the model no
				// signal that its previous reply was dropped.
				nudge := buildEmptyResponseRetryMessage()
				agentCtx.RecentMessages = append(agentCtx.RecentMessages, nudge)
				state.newMessages = append(state.newMessages, nudge)
				continue
			}

			break
		}
	}

	// Run AfterAgent hooks: sequential, no data passing, before AgentEndEvent.
	config.Hooks.RunAfterAgent(HookContext{
		Ctx:      ctx,
		AgentCtx: agentCtx,
		Config:   config,
	})

	state.end()
}

func hashAny(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// isEmptyActionableResponse returns true if the message contains no actionable
// content (no non-empty text blocks and no tool calls). Thinking-only content
// is NOT considered actionable.
func isEmptyActionableResponse(msg *agentctx.AgentMessage) bool {
	if msg == nil {
		return true
	}
	for _, block := range msg.Content {
		switch b := block.(type) {
		case agentctx.TextContent:
			// Non-empty text is actionable
			if strings.TrimSpace(b.Text) != "" {
				return false
			}
		case agentctx.ToolCallContent:
			// Tool calls are actionable
			return false
		}
	}
	// Only thinking content (or empty content) — not actionable
	return true
}

// buildEmptyResponseRetryMessage creates the user message injected before an
// empty-response retry. It mirrors the malformed-tool-call recovery message:
// agent-visible only, marked with a kind so downstream consumers (persistence,
// compaction) can recognize it.
func buildEmptyResponseRetryMessage() agentctx.AgentMessage {
	text := "[system] Your previous response contained no visible content (no text and no tool calls). Respond now with either a tool call or your final answer as text."
	return agentctx.NewUserMessage(text).WithVisibility(true, false).WithKind("empty_response_retry")
}
