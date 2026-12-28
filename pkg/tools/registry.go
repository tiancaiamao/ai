package tools

import (
	agentctx "github.com/tiancaiamao/ai/pkg/context"
)

// Registry manages tool registration and lookup.
type Registry struct {
	tools map[string]agentctx.Tool
	order []string
}

// NewRegistry creates a new tool registry.
func NewRegistry() *Registry {
	return &Registry{
		tools: make(map[string]agentctx.Tool),
	}
}

// Register registers a tool.
func (r *Registry) Register(tool agentctx.Tool) {
	name := tool.Name()
	if _, exists := r.tools[name]; !exists {
		r.order = append(r.order, name)
	}
	r.tools[name] = tool
}

// All returns the registered tools in registration order.
func (r *Registry) All() []agentctx.Tool {
	tools := make([]agentctx.Tool, 0, len(r.tools))
	for _, name := range r.order {
		tools = append(tools, r.tools[name])
	}
	return tools
}
