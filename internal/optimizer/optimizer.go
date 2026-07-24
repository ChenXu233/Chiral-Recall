package optimizer

import (
	"fmt"
	"sort"

	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// Optimizer restructures requests to maximize upstream cache hits.
type Optimizer struct{}

// New creates a new Optimizer.
func New() *Optimizer {
	return &Optimizer{}
}

// Optimize restructures 'current' to match 'baseline' structure.
// Returns a new Request struct — does not modify the input.
func (o *Optimizer) Optimize(current, baseline *types.Request) *types.Request {
	result := &types.Request{}

	// Copy fields from current, preserving baseline field order.
	result.Provider = current.Provider
	result.Model = current.Model
	result.System = current.System
	result.Messages = copyMessages(current.Messages)
	result.Tools = o.sortTools(current.Tools)
	result.ToolChoice = current.ToolChoice
	result.Params = o.reorderParams(current.Params, baseline.Params)
	result.Raw = current.Raw

	// Dynamic content: compare messages against baseline.
	result.Messages = o.appendChangedMessages(result.Messages, baseline.Messages)

	return result
}

// ColdStart restructures 'current' with deterministic ordering when no
// baseline is available.
func (o *Optimizer) ColdStart(current *types.Request) *types.Request {
	result := &types.Request{}

	// Lexicographic field order: Messages, Model, Params, Provider, Raw, System, ToolChoice, Tools.
	// Assign in that order for determinism.
	result.Messages = copyMessages(current.Messages)
	result.Model = current.Model
	result.Params = o.sortParamsByKey(current.Params)
	result.Provider = current.Provider
	result.Raw = current.Raw
	result.System = current.System
	result.ToolChoice = current.ToolChoice
	result.Tools = o.sortTools(current.Tools)

	return result
}

// sortTools returns tools sorted by Name. Returns nil for nil input.
func (o *Optimizer) sortTools(tools []types.Tool) []types.Tool {
	if tools == nil {
		return nil
	}
	sorted := make([]types.Tool, len(tools))
	copy(sorted, tools)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Name < sorted[j].Name
	})
	return sorted
}

// reorderParams reorders current's params to match baseline's param key order,
// then appends any current params not present in baseline.
func (o *Optimizer) reorderParams(current, baseline []types.Param) []types.Param {
	if len(current) == 0 {
		return nil
	}

	// Build a map from current params for O(1) lookup.
	curMap := make(map[string]types.Param, len(current))
	seen := make(map[string]bool, len(current))
	for _, p := range current {
		curMap[p.Key] = p
		seen[p.Key] = false
	}

	result := make([]types.Param, 0, len(current))

	// First, add params in baseline's key order.
	for _, bp := range baseline {
		if cp, ok := curMap[bp.Key]; ok {
			result = append(result, cp)
			seen[bp.Key] = true
		}
	}

	// Then, append any current params not in baseline.
	for _, cp := range current {
		if !seen[cp.Key] {
			result = append(result, cp)
		}
	}

	return result
}

// sortParamsByKey returns params sorted lexicographically by key.
func (o *Optimizer) sortParamsByKey(params []types.Param) []types.Param {
	if params == nil {
		return nil
	}
	sorted := make([]types.Param, len(params))
	copy(sorted, params)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Key < sorted[j].Key
	})
	return sorted
}

// copyMessages returns a deep copy of the messages slice.
func copyMessages(msgs []types.Message) []types.Message {
	if msgs == nil {
		return nil
	}
	out := make([]types.Message, len(msgs))
	copy(out, msgs)
	return out
}

// appendChangedMessages restores the baseline message prefix (what upstream
// has cached) and appends any messages that differ or are new in current.
// This preserves the upstream cache prefix while delivering the latest content.
func (o *Optimizer) appendChangedMessages(current, baseline []types.Message) []types.Message {
	if len(baseline) == 0 {
		return current
	}

	// Use baseline messages as prefix to restore upstream cache hit.
	// Cap at current's length — never send messages the user removed.
	prefixLen := len(baseline)
	if len(current) < prefixLen {
		prefixLen = len(current)
	}
	result := copyMessages(baseline[:prefixLen])

	// For positions where current differs from baseline, append current's content.
	for i := range prefixLen {
		if !messagesEqual(current[i], baseline[i]) {
			result = append(result, types.Message{
				Role:    current[i].Role,
				Content: current[i].Content,
			})
		}
	}

	// Append extra messages in current beyond baseline's length.
	for i := range len(current) - prefixLen {
		result = append(result, current[prefixLen+i])
	}

	return result
}

// messagesEqual compares two messages for equality.
func messagesEqual(a, b types.Message) bool {
	return a.Role == b.Role && fmt.Sprint(a.Content) == fmt.Sprint(b.Content)
}
