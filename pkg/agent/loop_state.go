package agent

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	agentctx "github.com/tiancaiamao/ai/pkg/context"
	"github.com/tiancaiamao/ai/pkg/llm"
	traceevent "github.com/tiancaiamao/ai/pkg/traceevent"
)

const maxCompactionRecoveries = 1

// loopState holds shared mutable state for the inner agent loop.
// It replaces multiple local variables and repeated parameter passing
// between the loop body and its extracted helper functions.
type loopState struct {
	releaseTurn    func()
	config         *LoopConfig
	agentCtx       *agentctx.AgentContext
	stream         *llm.EventStream[AgentEvent, []agentctx.AgentMessage]
	compactionRecs int
	loopGuard      *toolLoopGuard

	emptyRetries      int
	malformedRecs     int
	newMessages       []agentctx.AgentMessage
	journal           SessionJournal
	persistenceFailed bool
	waitClaims        map[string]string // task ID -> durable wait result entry
	// guardAbortRecovery tracks whether we've already given the LLM a
	// recovery turn after a loop guard hard abort. Prevents re-triggering
	// if the LLM continues the loop.
	guardAbortRecovery bool
}

func newLoopState(
	config *LoopConfig,
	agentCtx *agentctx.AgentContext,
	stream *llm.EventStream[AgentEvent, []agentctx.AgentMessage],
	newMessages []agentctx.AgentMessage,
	journal SessionJournal,
	releaseTurn func(),
) *loopState {
	return &loopState{
		journal:     journal,
		releaseTurn: releaseTurn,
		config:      config,
		agentCtx:    agentCtx,
		stream:      stream,
		loopGuard:   newToolLoopGuard(config),

		newMessages: newMessages,
	}
}

// Release after the last WAL write and before observers see the turn end.
func (s *loopState) end() {
	if s.releaseTurn != nil {
		s.releaseTurn()
	}
	s.stream.Push(NewAgentEndEvent(s.agentCtx.RecentMessages))
}

// shouldStop checks for context cancellation.
// Returns true if the loop should terminate. Pushes AgentEndEvent on stop.
func (s *loopState) shouldStop(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		s.end()
		return true
	default:
	}

	return false
}

// performCompaction executes compaction using the configured compactors.
// It iterates compactors in priority order, emits trace and stream events,
// and updates agent context on success.
//
// Parameters:
//   - trigger: identifies the compaction source (e.g. "pre_llm_threshold", "context_limit_recovery")
//   - checkShouldCompact: if true, calls ShouldCompact before attempting Compact (pre-LLM path);
//     if false, unconditionally calls Compact on each compactor (recovery path)
//   - trackRecovery: if true, increments the compaction recovery counter on success
//
// Returns the CompactionResult (nil if no compactor triggered or all returned nil),
// and any error from the last attempted compaction.
func (s *loopState) performCompaction(
	ctx context.Context,
	trigger string,
	checkShouldCompact bool,
	trackRecovery bool,
	auto bool,
) (*agentctx.CompactionResult, error) {
	c := s.config.Compactor
	if c == nil {
		return nil, nil
	}

	if checkShouldCompact && !c.ShouldCompact(ctx, s.agentCtx) {
		return nil, nil
	}

	previous := append([]agentctx.AgentMessage(nil), s.agentCtx.RecentMessages...)
	before := len(previous)
	compactionSpan := traceevent.StartSpan(ctx, "compaction", traceevent.CategoryEvent,
		traceevent.Field{Key: "source", Value: trigger},
		traceevent.Field{Key: "auto", Value: auto},
		traceevent.Field{Key: "before_messages", Value: before},
		traceevent.Field{Key: "trigger", Value: trigger},
	)
	s.stream.Push(NewCompactionStartEvent(CompactionInfo{
		Auto:    auto,
		Before:  before,
		Trigger: trigger,
	}))

	slog.Info("[Loop] Compaction triggered", "trigger", trigger, "compactor", fmt.Sprintf("%T", c))
	compacted, compactErr := c.Compact(ctx, s.agentCtx)

	if compactErr != nil {
		slog.Warn("[Loop] Compaction failed", "trigger", trigger, "compactor", fmt.Sprintf("%T", c), "error", compactErr)
		compactionSpan.AddField("error", true)
		compactionSpan.AddField("error_message", compactErr.Error())
		if stack := ErrorStack(compactErr); stack != "" {
			compactionSpan.AddField("error_stack", stack)
		}
		compactionSpan.End()
		s.stream.Push(NewCompactionEndEvent(CompactionInfo{
			Auto:    auto,
			Before:  before,
			Error:   compactErr.Error(),
			Trigger: trigger,
		}))
		return nil, compactErr
	}

	if compacted == nil {
		slog.Info("[Loop] Compactor returned nil result", "trigger", trigger, "compactor", fmt.Sprintf("%T", c))
		compactionSpan.End()
		s.stream.Push(NewCompactionEndEvent(CompactionInfo{
			Auto:    auto,
			Before:  before,
			Trigger: trigger,
		}))
		return nil, nil
	}

	after := len(s.agentCtx.RecentMessages)

	// History was replaced, so the next request cannot extend the previous
	// prefix. Clear the fingerprint to mark it as a known reset instead of a
	// divergence in the prefix-cache check.
	s.agentCtx.AgentState.ResetLLMRequestFingerprint("compaction:" + trigger)

	// Plant a fresh canary for context retention checks in future askLLM
	// rounds. The canary is appended to the end and stays in RecentMessages
	// until the next compaction — askLLM never touches RecentMessages.
	// config.Compactor may be a wrapper (e.g. rpc's sessionCompactor), so we
	// go through a narrow interface instead of asserting the concrete type.
	if p, ok := c.(interface {
		PlantCanary(*agentctx.AgentContext) string
	}); ok {
		if val := p.PlantCanary(s.agentCtx); val != "" {
			compactionSpan.AddField("canary_value", val)
		}
	}

	if s.journal != nil {
		if _, err := s.journal.AppendCompaction(compacted.Summary, s.agentCtx.RecentMessages); err != nil {
			s.agentCtx.RecentMessages = previous
			s.persistenceFailed = true
			err = fmt.Errorf("persist compaction: %w", err)
			s.stream.Push(NewCompactionEndEvent(CompactionInfo{Auto: auto, Before: before, Error: err.Error(), Trigger: trigger}))
			s.stream.Push(NewErrorEvent(err))
			compactionSpan.End()
			return nil, err
		}
	}
	// A committed snapshot resets the request prefix.
	s.agentCtx.AgentState.ResetLLMRequestFingerprint("compaction:" + trigger)

	compactionSpan.AddField("after_messages", after)
	compactionSpan.End()

	// Copy the committed snapshot for the outer agent context.
	endEvent := NewCompactionEndEvent(CompactionInfo{
		Type:           compacted.Type,
		Auto:           auto,
		Before:         before,
		After:          after,
		Trigger:        trigger,
		Summary:        compacted.Summary,
		TokensBefore:   compacted.TokensBefore,
		TokensAfter:    compacted.TokensAfter,
		TruncatedCount: compacted.TruncatedCount,
	})
	if len(s.agentCtx.RecentMessages) > 0 {
		msgs := make([]agentctx.AgentMessage, len(s.agentCtx.RecentMessages))
		copy(msgs, s.agentCtx.RecentMessages)
		endEvent.Messages = msgs
	}
	s.stream.Push(endEvent)

	if trackRecovery {
		s.compactionRecs++
	}

	return compacted, nil
}

// persistMessage runs before publishing the message or acting on its calls.
func (s *loopState) persistMessage(msg agentctx.AgentMessage) bool {
	if s.journal == nil {
		return true
	}
	if _, err := s.journal.AppendMessage(msg); err != nil {
		s.persistenceFailed = true
		s.stream.Push(NewErrorEvent(fmt.Errorf("persist %s message: %w", msg.Role, err)))
		return false
	}
	return true
}

func (s *loopState) endPersistenceFailure() {
	s.stream.Push(NewTurnEndEvent(nil, nil))
	s.end()
}

func (s *loopState) checkToolLoopGuard(msg *agentctx.AgentMessage) ObserveResult {
	calls := msg.ExtractToolCalls()
	if len(calls) == 0 || s.loopGuard == nil {
		return ObserveResult{}
	}
	s.malformedRecs = 0
	result := s.loopGuard.Observe(calls)
	if result.HardAbort {
		sanitizeMessageForToolLoopGuard(msg, result.Reason)
	}
	return result
}

func (s *loopState) processToolCalls(
	ctx context.Context,
	msg *agentctx.AgentMessage,
	guard ObserveResult,
) (bool, []agentctx.AgentMessage) {
	calls := msg.ExtractToolCalls()
	if guard.Blocked {
		slog.Warn("[Loop] tool call loop guard triggered", "reason", guard.Reason, "hardAbort", guard.HardAbort, "feedbackAttempt", guard.FeedbackAttempt)
		s.stream.Push(NewLoopGuardTriggeredEvent(LoopGuardInfo{Reason: guard.Reason}))
		traceevent.Log(ctx, traceevent.CategoryEvent, "tool_loop_guard_triggered",
			traceevent.Field{Key: "reason", Value: guard.Reason},
			traceevent.Field{Key: "call_count", Value: len(calls)},
			traceevent.Field{Key: "hard_abort", Value: guard.HardAbort},
			traceevent.Field{Key: "feedback_attempt", Value: guard.FeedbackAttempt},
		)
		if guard.HardAbort {
			return false, nil
		}
		results := buildLoopGuardToolResults(calls, guard, s.loopGuard.maxFeedbackAttempts)
		return true, s.recordToolResults(results)
	}
	if len(calls) == 0 {
		return false, nil
	}

	// Dispatch under the same session that committed the batch, even if the
	// application's selected session changes while this turn is running.
	var sessionDir string
	if journal, ok := s.journal.(interface{ GetDir() string }); ok {
		ctx = agentctx.WithToolExecutionSessionDir(ctx, journal.GetDir())
	}
	if s.config.GetSessionDir != nil {
		sessionDir = s.config.GetSessionDir()
	}
	var delivered map[string][]string
	waitBlocked := false
	if s.config.TaskCompletions {
		if len(calls) == 1 {
			ctx = agentctx.WithTaskWaitBlocked(ctx, func() { waitBlocked = true })
		}
		var mu sync.Mutex
		delivered = make(map[string][]string)
		ctx = agentctx.WithTaskWaitDelivery(ctx, func(callID, taskID string) {
			mu.Lock()
			defer mu.Unlock()
			delivered[callID] = append(delivered[callID], taskID)
		})
	}
	toolResults := executeToolCalls(ctx, s.agentCtx, s.agentCtx.Tools, s.agentCtx.GetAllowedToolsMap(), msg, s.stream, s.config.Executor, s.config.ToolOutput, sessionDir, s.config.RunID)

	// Run AfterTool hooks: chain-style, each hook's output feeds the next.
	hookCtx := HookContext{
		Ctx:      ctx,
		AgentCtx: s.agentCtx,
		Config:   s.config,
	}
	for i := range toolResults {
		toolResults[i] = s.config.Hooks.RunAfterTool(hookCtx, toolResults[i].ToolName, toolResults[i])
	}

	toolResults = s.recordToolResults(toolResults)
	for _, result := range toolResults {
		if result.IsError || !result.IsAgentVisible() || result.EntryID == "" {
			continue
		}
		for _, id := range delivered[result.ToolCallID] {
			if s.waitClaims == nil {
				s.waitClaims = make(map[string]string)
			}
			s.waitClaims[id] = result.EntryID
		}
	}

	// A genuinely blocking wait in a one-call batch breaks rapid polling.
	// Mixed batches still count so a wait cannot mask repeated side effects.
	if waitBlocked {
		s.loopGuard = newToolLoopGuard(s.config)
	}
	// Notify loop guard of tool output so it can detect polling patterns
	// (same tool+args but changing output = legitimate polling, not stuck loop).
	if s.loopGuard != nil {
		for _, result := range toolResults {
			outputHash := result.OutputHash()
			if outputHash != "" {
				s.loopGuard.NotifyToolOutput(outputHash)
			}
		}
	}

	// Increment tool call counter for compactor trigger intervals.
	s.agentCtx.AgentState.ToolCallsSinceLastTrigger += len(toolResults)

	return true, toolResults
}

func (s *loopState) recordToolResults(results []agentctx.AgentMessage) []agentctx.AgentMessage {
	for i, result := range results {
		id, err := journalEntry(s.journal, result)
		if err != nil {
			s.persistenceFailed = true
			s.stream.Push(NewErrorEvent(err))
			return results[:i]
		}
		result.EntryID = id
		results[i] = result
		s.agentCtx.RecentMessages = append(s.agentCtx.RecentMessages, result)
		s.newMessages = append(s.newMessages, result)
	}
	return results
}

// Assign stable, distinct IDs once, before either the journal or workers see them.
func ensureBatchCallIDs(msg *agentctx.AgentMessage) {
	if len(msg.ExtractToolCalls()) == 0 {
		return
	}
	msg.Content = append([]agentctx.ContentBlock(nil), msg.Content...)
	seen := make(map[string]bool)
	for i, block := range msg.Content {
		if call, ok := block.(agentctx.ToolCallContent); ok {
			call.ID = ensureToolCallID(call.ID)
			for seen[call.ID] {
				call.ID = ensureToolCallID("")
			}
			seen[call.ID] = true
			msg.Content[i] = call
		}
	}
}
