package app

import (
	"context"
	"sync"

	"github.com/tiancaiamao/ai/pkg/compact"
	agentctx "github.com/tiancaiamao/ai/pkg/context"
)

// sessionCompactor is a thin mutable wrapper around *compact.Compactor.
// It exists so the loop config can hold a stable Compactor reference
// that can be swapped on model/session changes without rebuilding the config.
type sessionCompactor struct {
	mu        sync.Mutex
	compactor agentctx.Compactor
}

func (sc *sessionCompactor) Update(comp agentctx.Compactor) {
	sc.mu.Lock()
	sc.compactor = comp
	sc.mu.Unlock()
}

func (sc *sessionCompactor) ShouldCompact(ctx context.Context, agentCtx *agentctx.AgentContext) bool {
	sc.mu.Lock()
	comp := sc.compactor
	sc.mu.Unlock()
	if comp == nil {
		return false
	}
	return comp.ShouldCompact(ctx, agentCtx)
}

// Compact delegates directly to the underlying compactor.
// The compactor modifies agentCtx.RecentMessages in place.
// Session persistence is handled separately by the caller.
func (sc *sessionCompactor) Compact(ctx context.Context, agentCtx *agentctx.AgentContext) (*agentctx.CompactionResult, error) {
	sc.mu.Lock()
	comp := sc.compactor
	sc.mu.Unlock()
	if comp == nil {
		return nil, nil
	}
	return comp.Compact(ctx, agentCtx)
}

// PlantCanary appends a canary message to the agent context. Called by the
// agent loop after each successful compaction; the loop reaches the compactor
// through this method because it only holds the sessionCompactor wrapper.
// Returns the planted canary value ("" when the underlying compactor is not a
// compact.Compactor).
func (sc *sessionCompactor) PlantCanary(agentCtx *agentctx.AgentContext) string {
	sc.mu.Lock()
	comp := sc.compactor
	sc.mu.Unlock()
	if _, ok := comp.(*compact.Compactor); ok {
		return compact.InsertCanary(agentCtx)
	}
	return ""
}
