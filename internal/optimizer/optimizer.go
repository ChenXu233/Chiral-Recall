package optimizer

import (
	"encoding/json"
	"fmt"

	"github.com/ChenXu233/Chiral-Recall/internal/promptview"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// Mode is the optimizer safety level.
type Mode string

const (
	ModeOff Mode = "off"
	ModeS0  Mode = "s0"
	ModeS1  Mode = "s1"
	ModeS2  Mode = "s2"
)

// ParseMode parses OPTIMIZER_MODE.
func ParseMode(value string) (Mode, error) {
	switch Mode(value) {
	case "", ModeOff:
		return ModeOff, nil
	case ModeS0:
		return ModeS0, nil
	case ModeS1:
		return ModeS1, nil
	case ModeS2:
		return ModeS2, nil
	default:
		return ModeOff, fmt.Errorf("unknown optimizer mode %q (want off|s0|s1|s2)", value)
	}
}

// Preview describes what the optimizer did, or why it declined.
type Preview struct {
	Mode             Mode   `json:"mode"`
	Applied          bool   `json:"applied"`
	Changed          bool   `json:"changed"`
	Reason           string `json:"reason,omitempty"`
	Risk             string `json:"risk,omitempty"`
	ReorderedTools   int    `json:"reordered_tools,omitempty"`
	AppendedMessages int    `json:"appended_messages,omitempty"`
}

// Optimizer applies only prefix-preserving transformations.
type Optimizer struct{}

// New creates an Optimizer.
func New() *Optimizer { return &Optimizer{} }

// Apply runs the configured safety level. S0 is observe-only; S1 only reorders
// tools to the baseline order; S2 additionally keeps the full baseline message
// prefix and appends the changed tail. S3 is intentionally not implemented.
func (o *Optimizer) Apply(current, baseline *types.Request, mode Mode) (*types.Request, Preview) {
	preview := Preview{Mode: mode}
	if current == nil {
		preview.Reason = "no current request"
		return nil, preview
	}
	switch mode {
	case ModeOff, ModeS0:
		preview.Reason = "observe-only"
		return current, preview
	case ModeS1:
		return applyS1(current, baseline, preview)
	case ModeS2:
		return applyS2(current, baseline, preview)
	default:
		preview.Reason = "unsupported optimizer mode"
		return current, preview
	}
}

func applyS1(current, baseline *types.Request, preview Preview) (*types.Request, Preview) {
	if baseline == nil || len(current.Tools) == 0 {
		preview.Reason = "no baseline or no tools"
		return current, preview
	}
	tools, reordered := reorderTools(current.Tools, baseline.Tools)
	if reordered == 0 {
		preview.Reason = "tool order already matches baseline"
		return current, preview
	}
	result := cloneRequest(current)
	result.Tools = tools
	preview.Applied = true
	preview.Changed = true
	preview.ReorderedTools = reordered
	preview.Risk = "low: tool order may affect model behavior"
	return result, preview
}

func applyS2(current, baseline *types.Request, preview Preview) (*types.Request, Preview) {
	if baseline == nil {
		preview.Reason = "no baseline with an actual cache hit"
		return current, preview
	}
	if current.Provider != baseline.Provider || current.Model != baseline.Model || current.System != baseline.System {
		preview.Reason = "provider/model/system changed"
		return current, preview
	}
	if !sameToolSet(current.Tools, baseline.Tools) {
		preview.Reason = "tool set changed"
		return current, preview
	}
	if string(promptview.CanonicalJSON(current.ToolChoice)) != string(promptview.CanonicalJSON(baseline.ToolChoice)) {
		preview.Reason = "tool_choice changed"
		return current, preview
	}

	shared := commonMessagePrefix(baseline.Messages, current.Messages)
	if shared == len(baseline.Messages) {
		preview.Reason = "append-only; no rewrite needed"
		return current, preview
	}
	if shared != len(baseline.Messages)-1 || shared >= len(current.Messages) {
		preview.Reason = "diverges before the last baseline message"
		return current, preview
	}

	tail := current.Messages[shared:]
	result := cloneRequest(current)
	result.Messages = make([]types.Message, 0, len(baseline.Messages)+len(tail))
	result.Messages = append(result.Messages, baseline.Messages...)
	result.Messages = append(result.Messages, tail...)
	// Use the full baseline tool order so the unit prefix is byte-stable.
	result.Tools = append([]types.Tool(nil), baseline.Tools...)

	if err := validateToolPairs(current.Provider, result.Messages); err != nil {
		preview.Reason = "tool pairing would break: " + err.Error()
		return current, preview
	}

	preview.Applied = true
	preview.Changed = true
	preview.AppendedMessages = len(tail)
	preview.Risk = "medium: model sees the baseline prefix plus the changed tail"
	return result, preview
}

func reorderTools(current, baseline []types.Tool) ([]types.Tool, int) {
	order := make(map[string]int, len(baseline))
	for i, tool := range baseline {
		order[tool.Name] = i
	}
	// Stable partition: baseline-known tools first in baseline order, then new
	// tools in their original order.
	known := make([]types.Tool, 0, len(current))
	unknown := make([]types.Tool, 0, len(current))
	for _, tool := range current {
		if _, ok := order[tool.Name]; ok {
			known = append(known, tool)
		} else {
			unknown = append(unknown, tool)
		}
	}
	for i := 1; i < len(known); i++ {
		for j := i; j > 0 && order[known[j-1].Name] > order[known[j].Name]; j-- {
			known[j-1], known[j] = known[j], known[j-1]
		}
	}
	result := append(known, unknown...)
	reordered := 0
	for i := range current {
		if i < len(result) && !promptview.ToolDefinitionsEqual(current[i], result[i]) {
			reordered++
		}
	}
	return result, reordered
}

func sameToolSet(a, b []types.Tool) bool {
	if len(a) != len(b) {
		return false
	}
	remaining := append([]types.Tool(nil), b...)
	for _, left := range a {
		found := -1
		for i, right := range remaining {
			if promptview.ToolDefinitionsEqual(left, right) {
				found = i
				break
			}
		}
		if found < 0 {
			return false
		}
		remaining = append(remaining[:found], remaining[found+1:]...)
	}
	return len(remaining) == 0
}

func commonMessagePrefix(a, b []types.Message) int {
	max := len(a)
	if len(b) < max {
		max = len(b)
	}
	i := 0
	for i < max && promptview.MessageEqual(a[i], b[i]) {
		i++
	}
	return i
}

func cloneRequest(req *types.Request) *types.Request {
	if req == nil {
		return nil
	}
	clone := *req
	clone.Messages = append([]types.Message(nil), req.Messages...)
	clone.Tools = append([]types.Tool(nil), req.Tools...)
	clone.Params = append([]types.Param(nil), req.Params...)
	return &clone
}

func validateToolPairs(provider string, messages []types.Message) error {
	switch provider {
	case "openai":
		return validateOpenAIToolPairs(messages)
	case "anthropic":
		return validateAnthropicToolPairs(messages)
	default:
		return nil
	}
}

func validateOpenAIToolPairs(messages []types.Message) error {
	expected := make(map[string]bool)
	provided := make(map[string]bool)
	for _, message := range messages {
		obj := messageObject(message)
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(obj, &fields); err != nil {
			continue
		}
		if rawCalls, ok := fields["tool_calls"]; ok {
			var calls []struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(rawCalls, &calls); err == nil {
				for _, call := range calls {
					if call.ID != "" {
						expected[call.ID] = true
					}
				}
			}
		}
		if rawID, ok := fields["tool_call_id"]; ok {
			var id string
			if err := json.Unmarshal(rawID, &id); err == nil && id != "" {
				provided[id] = true
			}
		}
	}
	for id := range expected {
		if !provided[id] {
			return fmt.Errorf("assistant tool_call %s has no tool result", id)
		}
	}
	for id := range provided {
		if !expected[id] {
			return fmt.Errorf("tool result %s has no assistant tool_call", id)
		}
	}
	return nil
}

func validateAnthropicToolPairs(messages []types.Message) error {
	expected := make(map[string]bool)
	provided := make(map[string]bool)
	for _, message := range messages {
		obj := messageObject(message)
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(obj, &fields); err != nil {
			continue
		}
		rawContent, ok := fields["content"]
		if !ok {
			continue
		}
		var blocks []map[string]json.RawMessage
		if err := json.Unmarshal(rawContent, &blocks); err != nil {
			continue
		}
		for _, block := range blocks {
			var blockType string
			_ = json.Unmarshal(block["type"], &blockType)
			switch blockType {
			case "tool_use":
				var id string
				_ = json.Unmarshal(block["id"], &id)
				if id != "" {
					expected[id] = true
				}
			case "tool_result":
				var id string
				_ = json.Unmarshal(block["tool_use_id"], &id)
				if id != "" {
					provided[id] = true
				}
			}
		}
	}
	for id := range expected {
		if !provided[id] {
			return fmt.Errorf("tool_use %s has no tool_result", id)
		}
	}
	for id := range provided {
		if !expected[id] {
			return fmt.Errorf("tool_result %s has no tool_use", id)
		}
	}
	return nil
}

func messageObject(message types.Message) json.RawMessage {
	if len(message.Raw) > 0 {
		return message.Raw
	}
	obj, _ := json.Marshal(map[string]interface{}{
		"role":    message.Role,
		"content": message.Content,
	})
	return obj
}
