package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/llm"
	"github.com/tiancaiamao/ai/pkg/prompt"
	traceevent "github.com/tiancaiamao/ai/pkg/traceevent"
)

// streamAssistantResponse streams the assistant's response from the LLM.
func streamAssistantResponse(
	ctx context.Context,
	agentCtx *agentctx.AgentContext,
	config *LoopConfig,
	stream *llm.EventStream[AgentEvent, []agentctx.AgentMessage],
) (*agentctx.AgentMessage, error) {
	thinkingLevel := prompt.NormalizeThinkingLevel(config.ThinkingLevel)

	// Create timeout context for LLM calls
	llmTimeout := config.LLMTotalTimeout
	if llmTimeout == 0 {
		llmTimeout = defaultLLMTotalTimeout
	}
	llmCtx, llmCancel := context.WithTimeout(ctx, llmTimeout)
	defer llmCancel()

	var llmMessages []llm.LLMMessage

	selectedMessages, _ := selectMessagesForLLM(agentCtx)
	llmMessages = agentctx.ConvertMessagesToLLM(selectedMessages)

	// Resolve model early — needed for thinking API detection, cache mode, and capability filtering.
	model := getEffectiveModel(config)

	// Filter messages based on model capabilities to avoid API errors.
	// For example, if model doesn't support vision, remove image_url content parts.
	if filtered, removed := llm.FilterUnsupportedContent(llmMessages, model.SupportsVision); removed > 0 {
		slog.Warn("[Loop] Filtering unsupported content for model",
			"model", model.ID,
			"removed", removed,
		)
		llmMessages = filtered
	}

	systemPrompt := agentCtx.SystemPrompt
	// For models that support thinking via API params, skip the text instruction;
	// the thinking level is passed as API parameters instead.
	if !model.Reasoning {
		if instruction := prompt.ThinkingInstruction(thinkingLevel); instruction != "" {
			if strings.TrimSpace(systemPrompt) == "" {
				systemPrompt = instruction
			} else {
				systemPrompt = systemPrompt + "\n\n" + instruction
			}
		}
	}

	// Inject skills + instructions as a single user message before the first
	// user message. Both are stable within a session (skills rarely change,
	// instructions are AGENTS.md content), so merging them into one message
	// and placing them in the prefix maximizes provider prefix cache hits.
	//
	// They are NOT persisted to RecentMessages — re-injected on every LLM call.
	//
	// runtime_state is NOT injected here: it is frozen as a persisted message
	// at the turn boundary in RunLoop (see runtimeStateTurnMessage). Requests
	// must stay append-only; ephemeral re-injection before the last user
	// message would rewrite mid-history positions and kill provider prefix
	// caches (see llm_prefix_cache.go).
	if config.AgentContextPrefix != "" {
		prefixMsg := llm.LLMMessage{
			Role:    "user",
			Content: config.AgentContextPrefix,
		}
		llmMessages = insertBeforeFirstUserMessage(llmMessages, prefixMsg)
	}

	if summary, ok := ctx.Value(outstandingTasksKey{}).(string); ok {
		llmMessages = append(llmMessages, llm.LLMMessage{Role: "user", Content: summary})
	}

	// Convert tools to LLM format
	llmTools := agentctx.ConvertToolsToLLM(agentCtx.ModelTools())

	llmCtxParams := llm.LLMContext{
		SystemPrompt:  systemPrompt,
		Messages:      llmMessages,
		Tools:         llmTools,
		ThinkingLevel: thinkingLevel,
	}
	if config.GetSessionID != nil {
		llmCtxParams.SessionID = config.GetSessionID()
	}

	// Stream LLM response
	llmStart := time.Now()
	llmSpan := traceevent.StartSpan(ctx, "llm_call", traceevent.CategoryLLM,
		traceevent.Field{Key: "model", Value: model.ID},
		traceevent.Field{Key: "provider", Value: model.Provider},
		traceevent.Field{Key: "api", Value: model.API},
		traceevent.Field{Key: "attempt", Value: llmAttemptFromContext(ctx)},
		traceevent.Field{Key: "timeout_ms", Value: llmTimeout.Milliseconds()},
	)
	defer llmSpan.End()

	// Detect provider prefix-cache misses by comparing this request with the
	// previous one before sending (see llm_prefix_cache.go).
	checkPrefixCache(ctx, llmSpan, agentCtx, model.ID, llmCtxParams)
	firstTokenRecorded := false
	firstTokenLatency := time.Duration(0)

	llmStream := llm.StreamLLM(
		llmCtx,
		model,
		llmCtxParams,
		getEffectiveAPIKey(config),
		config.LLMFirstResponseTimeout,
	)

	var partialMessage *agentctx.AgentMessage
	chunkState := NewStreamChunkState()

	for event := range llmStream.Iterator(ctx) {
		if event.Done {
			break
		}

		result := processStreamChunk(chunkState, event.Value, thinkingLevel)

		switch result.EventType {
		case ChunkStart:
			partialMessage = new(agentctx.AgentMessage)
			*partialMessage = agentctx.NewAssistantMessage()
			stream.Push(NewMessageStartEvent(*partialMessage))
			stream.Push(NewMessageUpdateEvent(*partialMessage, AssistantMessageEvent{
				Type:         "text_start",
				ContentIndex: 0,
			}))

		case ChunkTextDelta:
			if partialMessage != nil {
				if !firstTokenRecorded {
					firstTokenRecorded = true
					firstTokenLatency = time.Since(llmStart)
				}
				traceevent.Log(ctx, traceevent.CategoryLLM, "text_delta",
					traceevent.Field{Key: "content_index", Value: result.ContentIndex},
					traceevent.Field{Key: "delta", Value: result.Delta},
				)
				partialMessage.Content = result.Content
				stream.Push(NewMessageUpdateEvent(*partialMessage, AssistantMessageEvent{
					Type:         "text_delta",
					ContentIndex: result.ContentIndex,
					Delta:        result.Delta,
				}))
			}

		case ChunkThinkingDelta:
			if partialMessage != nil {
				if !firstTokenRecorded {
					firstTokenRecorded = true
					firstTokenLatency = time.Since(llmStart)
				}
				traceevent.Log(ctx, traceevent.CategoryLLM, "thinking_delta",
					traceevent.Field{Key: "content_index", Value: result.ContentIndex},
					traceevent.Field{Key: "delta", Value: result.Delta},
				)
				partialMessage.Content = result.Content
				stream.Push(NewMessageUpdateEvent(*partialMessage, AssistantMessageEvent{
					Type:         "thinking_delta",
					ContentIndex: result.ContentIndex,
					Delta:        result.Delta,
				}))
			}

		case ChunkToolCallDelta:
			if partialMessage != nil {
				if !firstTokenRecorded {
					firstTokenRecorded = true
					firstTokenLatency = time.Since(llmStart)
				}
				e := event.Value.(llm.LLMToolCallDeltaEvent)
				traceevent.Log(ctx, traceevent.CategoryLLM, "tool_call_delta",
					traceevent.Field{Key: "content_index", Value: e.Index},
					traceevent.Field{Key: "tool_call_id", Value: e.ToolCall.ID},
					traceevent.Field{Key: "tool_name", Value: e.ToolCall.Function.Name},
				)
				partialMessage.Content = result.Content
				stream.Push(NewMessageUpdateEvent(*partialMessage, AssistantMessageEvent{
					Type:         "toolcall_delta",
					ContentIndex: result.ContentIndex,
				}))
			}

		case ChunkDone:
			e := result.DoneEvent
			llmSpan.AddField("input_tokens", e.Usage.InputTokens)
			llmSpan.AddField("output_tokens", e.Usage.OutputTokens)
			llmSpan.AddField("total_tokens", e.Usage.TotalTokens)

			// Cache statistics: prefer llama.cpp timings.cache_n, fallback to prompt_tokens_details.cached_tokens.
			// Omit cache_read when the provider did not report cache usage; an
			// explicit cached_tokens=0 remains meaningful.
			cachedTokens := 0
			if e.Timings != nil && e.Timings.CacheN > 0 {
				cachedTokens = e.Timings.CacheN
				llmSpan.AddField("cache_read", cachedTokens)
			} else if e.Usage.PromptTokensDetails != nil {
				cachedTokens = e.Usage.PromptTokensDetails.CachedTokens
				llmSpan.AddField("cache_read", cachedTokens)
			}

			// Additional llama.cpp timing metrics if available
			if e.Timings != nil {
				if e.Timings.PromptN > 0 {
					llmSpan.AddField("prompt_processed_tokens", e.Timings.PromptN)
				}
				if e.Timings.PromptMS > 0 {
					llmSpan.AddField("prompt_ms", e.Timings.PromptMS)
				}
				if e.Timings.PromptPerSecond > 0 {
					llmSpan.AddField("prompt_tokens_per_second", e.Timings.PromptPerSecond)
				}
			}

			llmSpan.AddField("stop_reason", e.StopReason)
			elapsed := time.Since(llmStart)
			if elapsed > 0 {
				seconds := elapsed.Seconds()
				llmSpan.AddField("input_tokens_per_sec", float64(e.Usage.InputTokens)/seconds)
				llmSpan.AddField("output_tokens_per_sec", float64(e.Usage.OutputTokens)/seconds)
				llmSpan.AddField("total_tokens_per_sec", float64(e.Usage.TotalTokens)/seconds)
			}
			if firstTokenLatency > 0 {
				llmSpan.AddField("first_token_ms", firstTokenLatency.Milliseconds())
			}

			// Check if stopReason indicates context length exceeded.
			// Some providers return this as a normal completion (ChunkDone) rather
			// than an error (ChunkError). We must convert it to a Go error so the
			// context_limit_recovery path in loop.go can trigger compaction.
			if llm.IsContextLengthStopReason(e.StopReason) {
				ctxErr := &llm.ContextLengthExceededError{
					Message: fmt.Sprintf("LLM returned stopReason=%s indicating context window exceeded", e.StopReason),
				}
				llmSpan.AddField("context_limit_detected", true)
				traceevent.Log(ctx, traceevent.CategoryLLM, "context_limit_from_stop_reason",
					traceevent.Field{Key: "stop_reason", Value: e.StopReason},
					traceevent.Field{Key: "input_tokens", Value: e.Usage.InputTokens},
				)
				return nil, WithErrorStack(ctxErr)
			}

			if partialMessage != nil {
				stream.Push(NewMessageUpdateEvent(*partialMessage, AssistantMessageEvent{
					Type:         "text_end",
					ContentIndex: 0,
				}))
			}
			var finalMessage agentctx.AgentMessage
			model := getEffectiveModel(config)
			if partialMessage != nil {
				finalMessage = *partialMessage
			} else {
				finalMessage = agentctx.NewAssistantMessage()
			}

			// Prefer the authoritative thinking from the DoneEvent message when
			// available. Providers like the Responses API finalize reasoning via
			// output_item.done, which can replace the streamed delta buffer with
			// a cleaner summary than delta concatenation.
			if e.Message != nil && e.Message.Thinking != "" && e.Message.Thinking != finalMessage.ExtractThinking() {
				finalMessage.Content = replaceThinkingBlocks(finalMessage.Content, e.Message.Thinking)
			}

			finalMessage.API = model.API
			finalMessage.Provider = model.Provider
			finalMessage.Model = model.ID
			finalMessage.Timestamp = time.Now().UnixMilli()
			finalMessage.StopReason = e.StopReason
			finalMessage.Usage = &agentctx.Usage{
				InputTokens:  e.Usage.InputTokens,
				OutputTokens: e.Usage.OutputTokens,
				TotalTokens:  e.Usage.TotalTokens,
				CacheRead:    cachedTokens,
			}

			// Try to inject tool calls from tagged text
			if updated, ok := injectToolCallsFromTaggedText(finalMessage); ok {
				finalMessage = updated
			} else if updated, ok := injectToolCallsFromThinking(finalMessage); ok {
				finalMessage = updated
			} else {
				text := finalMessage.ExtractText()
				if len(text) > 0 && strings.Contains(text, "<") {
					issues := DetectIncompleteToolCalls(text)
					if len(issues) > 0 {
						traceevent.Log(ctx, traceevent.CategoryTool, "assistant_tool_tag_parse_failed",
							traceevent.Field{Key: "stop_reason", Value: e.StopReason},
							traceevent.Field{Key: "text_preview", Value: truncateLine(text, 500)},
							traceevent.Field{Key: "issues", Value: issues},
							traceevent.Field{Key: "issue_count", Value: len(issues)},
						)
					}
				}
			}

			// Sanitize non-success stopReasons (network error, rate limit,
			// content filter, ...) BEFORE message_end is emitted, so both
			// the UI and session persistence carry the explanation instead
			// of a silent empty assistant message.
			if sanitized := sanitizeMessageForNonSuccessStopReason(&finalMessage); sanitized {
				slog.Warn("[Stream] LLM request ended with non-success stopReason", "stopReason", finalMessage.StopReason)
				traceevent.Log(ctx, traceevent.CategoryEvent, "non_success_stop_reason_detected",
					traceevent.Field{Key: "stopReason", Value: finalMessage.StopReason})
				// Explicitly surface the failure to the UI. Assistant messages
				// are rendered from streaming deltas only, and a filtered or
				// failed response produces no deltas — without this event the
				// user would see a silent empty turn.
				stream.Push(NewErrorEvent(fmt.Errorf("%s",
					strings.TrimSpace(finalMessage.ExtractText()))))
			}

			if config.GetSessionJournal == nil {

				stream.Push(NewMessageEndEvent(finalMessage))

			}
			return &finalMessage, nil

		case ChunkError:
			errVal := result.Error
			if errVal == nil {
				// A nil error event is a producer bug, not an actionable provider
				// response. Keep that distinction in both the user-facing error and
				// trace instead of collapsing it into "unknown llm error".
				errVal = errors.New("LLM stream emitted an error event without details")
			}

			if errors.Is(errVal, context.DeadlineExceeded) {
				errVal = fmt.Errorf("llm request timeout after %s: %w", llmTimeout, errVal)
			}
			wrappedErr := WithErrorStack(errVal)
			meta := classifyLLMError(wrappedErr)
			llmSpan.AddField("error", wrappedErr.Error())
			llmSpan.AddField("error_type", meta.ErrorType)
			if meta.StatusCode > 0 {
				llmSpan.AddField("error_status_code", meta.StatusCode)
			}
			if meta.RetryAfter > 0 {
				llmSpan.AddField("retry_after_ms", meta.RetryAfter.Milliseconds())
			}
			llmSpan.AddField("retryable", shouldRetryLLMError(wrappedErr))
			if stack := ErrorStack(wrappedErr); stack != "" {
				llmSpan.AddField("error_stack", stack)
			}
			if firstTokenLatency > 0 {
				llmSpan.AddField("first_token_ms", firstTokenLatency.Milliseconds())
			}
			// Context canceled mid-stream (e.g. user steer/abort): salvage the
			// partial response instead of dropping it.
			if aborted := buildAbortedMessage(ctx, partialMessage, config); aborted != nil {
				if config.GetSessionJournal == nil {
					stream.Push(NewMessageEndEvent(*aborted))
				}
				return aborted, nil
			}
			return nil, wrappedErr
		}
	}

	// If the iterator exited without sending DoneEvent or ErrorEvent, the
	// stream was truncated.
	if partialMessage != nil && partialMessage.StopReason == "" {
		// Context canceled mid-stream (e.g. user steer/abort): salvage the
		// partial response instead of erroring out and dropping it.
		if aborted := buildAbortedMessage(ctx, partialMessage, config); aborted != nil {
			if config.GetSessionJournal == nil {
				stream.Push(NewMessageEndEvent(*aborted))
			}
			return aborted, nil
		}
		// Genuine truncation: return an error so the retry logic can kick in.
		return nil, fmt.Errorf("LLM stream ended without completion (no DoneEvent received)")
	}

	return partialMessage, nil
}

// buildAbortedMessage converts a partial streamed assistant message into a
// persistable "aborted" message when the stream was cut short by context
// cancellation (user steer/abort). It returns nil when the stream was not
// canceled or the partial has no salvageable content.
//
// Incomplete ToolCallContent blocks are stripped: they were never executed,
// and keeping them would leave dangling tool_calls without tool results.
func buildAbortedMessage(
	ctx context.Context,
	partial *agentctx.AgentMessage,
	config *LoopConfig,
) *agentctx.AgentMessage {
	if partial == nil || !errors.Is(ctx.Err(), context.Canceled) {
		return nil
	}
	if partial.ExtractText() == "" && partial.ExtractThinking() == "" {
		return nil
	}

	model := getEffectiveModel(config)
	finalMessage := *partial

	kept := make([]agentctx.ContentBlock, 0, len(finalMessage.Content))
	for _, block := range finalMessage.Content {
		if _, isToolCall := block.(agentctx.ToolCallContent); !isToolCall {
			kept = append(kept, block)
		}
	}
	finalMessage.Content = kept
	finalMessage.StopReason = "aborted"
	finalMessage.API = model.API
	finalMessage.Provider = model.Provider
	finalMessage.Model = model.ID
	finalMessage.Timestamp = time.Now().UnixMilli()
	return &finalMessage
}

// replaceThinkingBlocks swaps any thinking content blocks in content for a
// single authoritative ThinkingContent holding finalThinking. Non-thinking
// blocks are preserved in order.
func replaceThinkingBlocks(content []agentctx.ContentBlock, finalThinking string) []agentctx.ContentBlock {
	out := make([]agentctx.ContentBlock, 0, len(content)+1)
	out = append(out, agentctx.ThinkingContent{Type: "thinking", Thinking: finalThinking})
	for _, block := range content {
		if _, ok := block.(agentctx.ThinkingContent); ok {
			continue
		}
		out = append(out, block)
	}
	return out
}

func selectMessagesForLLM(agentCtx *agentctx.AgentContext) ([]agentctx.AgentMessage, string) {
	if agentCtx == nil {
		return nil, "empty_context"
	}
	if len(agentCtx.RecentMessages) == 0 {
		return nil, "no_messages"
	}
	return agentCtx.RecentMessages, "all_available_messages_no_runtime_clip"
}

func buildRuntimeUserAppendix(runtimeMetaSnapshot string) string {
	if strings.TrimSpace(runtimeMetaSnapshot) == "" {
		return ""
	}
	return runtimeMetaSnapshot
}

func updateRuntimeMetaSnapshot(
	agentCtx *agentctx.AgentContext,
	meta ContextMeta,
	heartbeatTurns int,
	currentWorkdir string,
	startupPath string,
	runID string,
	role string,
) string {
	if agentCtx == nil {
		return ""
	}
	if heartbeatTurns <= 0 {
		heartbeatTurns = defaultRuntimeMetaHeartbeatTurns
	}

	agentCtx.AgentState.RuntimeMetaTurns++
	band := runtimeTokenBand(meta.TokensPercent)

	// The snapshot content is identity-only (run_id/role/cwd/startup path),
	// so any content change means the environment moved (e.g.
	// change_workspace) and must be refreshed immediately — not on the next
	// heartbeat.
	candidate := buildRuntimeStateSnapshot(runID, role, currentWorkdir, startupPath)
	shouldRefresh := strings.TrimSpace(agentCtx.AgentState.RuntimeMetaSnapshot) == "" ||
		agentCtx.AgentState.RuntimeMetaBand != band ||
		agentCtx.AgentState.RuntimeMetaSnapshot != candidate ||
		agentCtx.AgentState.RuntimeMetaTurns >= heartbeatTurns

	if !shouldRefresh {
		return agentCtx.AgentState.RuntimeMetaSnapshot
	}

	agentCtx.AgentState.RuntimeMetaSnapshot = candidate
	agentCtx.AgentState.RuntimeMetaBand = band
	agentCtx.AgentState.RuntimeMetaTurns = 0

	return candidate
}

// buildRuntimeStateSnapshot renders the runtime_state payload. Its content
// must only depend on environment identity, never on per-turn counters: the
// snapshot is frozen into the conversation as a persisted message, and
// identical content must not produce a new history entry.
func buildRuntimeStateSnapshot(runID string, role string, currentWorkdir string, startupPath string) string {
	// runtime_state is purely informational - no directives or commands
	// Build run_id line only when available (subagent spawned via ai serve).
	var runIDLine string
	if runID != "" {
		runIDLine = fmt.Sprintf("\n  run_id: %s", runID)
	}
	var roleLine string
	if strings.TrimSpace(role) != "" {
		roleLine = fmt.Sprintf("\n  role: %s", runtimeYAMLString(role))
	}
	return fmt.Sprintf(`<agent:runtime_state/>
%s%s
  current_workdir: %s
  startup_path: %s`,
		runIDLine,
		roleLine,
		runtimeYAMLString(currentWorkdir),
		runtimeYAMLString(startupPath),
	)
}

// insertBeforeFirstUserMessage inserts msg immediately before the first user-role
// message. Used for skills injection to keep the system prompt + skills prefix
// stable across turns for provider prefix caching.
func insertBeforeFirstUserMessage(messages []llm.LLMMessage, msg llm.LLMMessage) []llm.LLMMessage {
	if len(messages) == 0 {
		return []llm.LLMMessage{msg}
	}

	// Find the first user message index
	firstUserIdx := -1
	for i := 0; i < len(messages); i++ {
		if messages[i].Role == "user" {
			firstUserIdx = i
			break
		}
	}

	// If no user message found, prepend to beginning
	if firstUserIdx == -1 {
		result := make([]llm.LLMMessage, 0, len(messages)+1)
		result = append(result, msg)
		result = append(result, messages...)
		return result
	}

	// Insert before the first user message
	result := make([]llm.LLMMessage, 0, len(messages)+1)
	result = append(result, messages[:firstUserIdx]...)
	result = append(result, msg)
	result = append(result, messages[firstUserIdx:]...)
	return result
}
