package promptdiff

import (
	"bytes"
	"fmt"

	"github.com/ChenXu233/Chiral-Recall/internal/diff"
	"github.com/ChenXu233/Chiral-Recall/internal/promptview"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// Kind classifies the prompt-visible change between two requests.
type Kind string

const (
	KindIdentical              Kind = "identical"
	KindAppendOnly             Kind = "append_only"
	KindSuffixChanged          Kind = "suffix_changed"
	KindMidHistoryChanged      Kind = "mid_history_changed"
	KindSystemChanged          Kind = "system_changed"
	KindToolsOrderChanged      Kind = "tools_order_changed"
	KindToolsDefinitionChanged Kind = "tools_definition_changed"
	KindModelChanged           Kind = "model_changed"
	KindCacheControlChanged    Kind = "cache_control_changed"
	KindToolChoiceChanged      Kind = "tool_choice_changed"
	KindDynamicContent         Kind = "dynamic_content"
	KindHTTPOnly               Kind = "http_only"
	KindUnknown                Kind = "unknown"
)

// Divergence is the earliest prompt-visible difference.
type Divergence struct {
	Path         string `json:"path"`
	MessageIndex *int   `json:"message_index,omitempty"`
	ToolIndex    *int   `json:"tool_index,omitempty"`
	CharOffset   int    `json:"char_offset"`
	Old          string `json:"old,omitempty"`
	New          string `json:"new,omitempty"`
}

// Result is the prompt-visible diff between two turns.
type Result struct {
	Kind            Kind        `json:"kind"`
	FirstDivergence *Divergence `json:"first_divergence,omitempty"`
	Changes         []string    `json:"changes,omitempty"`
	PromptEqual     bool        `json:"prompt_equal"`
	RawEqual        bool        `json:"raw_equal"`
}

// Compare compares two prompt views. prevRaw/currRaw are the original request
// bytes and are used only to distinguish http_only from identical.
func Compare(prev, curr *promptview.View, prevRaw, currRaw []byte) Result {
	result := Result{RawEqual: bytes.Equal(prevRaw, currRaw)}
	if prev == nil || curr == nil {
		result.Kind = KindUnknown
		return result
	}
	// PromptEqual excludes cache_control: it changes cache behavior, not the
	// prompt tokens the model sees.
	result.PromptEqual = prev.Provider == curr.Provider &&
		prev.Model == curr.Model &&
		prev.System == curr.System &&
		bytes.Equal(promptview.CanonicalJSON(prev.ToolChoice), promptview.CanonicalJSON(curr.ToolChoice)) &&
		toolsEqual(prev.Tools, curr.Tools) &&
		messagesEqual(prev.Messages, curr.Messages)

	if result.PromptEqual {
		if result.RawEqual {
			result.Kind = KindIdentical
		} else {
			result.Kind = KindHTTPOnly
		}
		if !bytes.Equal(promptview.CanonicalJSON(prev.CacheControl), promptview.CanonicalJSON(curr.CacheControl)) {
			result.Kind = KindCacheControlChanged
			result.Changes = append(result.Changes, "cache_control")
			result.FirstDivergence = &Divergence{
				Path: "cache_control",
				Old:  truncate(string(promptview.CanonicalJSON(prev.CacheControl))),
				New:  truncate(string(promptview.CanonicalJSON(curr.CacheControl))),
			}
		}
		return result
	}

	if prev.Model != curr.Model {
		result.Kind = KindModelChanged
		result.Changes = append(result.Changes, "model")
		result.FirstDivergence = &Divergence{Path: "model", Old: prev.Model, New: curr.Model}
		return result
	}
	if prev.System != curr.System {
		result.Kind = KindSystemChanged
		result.Changes = append(result.Changes, "system")
		result.FirstDivergence = stringDivergence("system", prev.System, curr.System)
		return result
	}
	if !toolsEqual(prev.Tools, curr.Tools) {
		result.Changes = append(result.Changes, "tools")
		toolIndex := firstToolDiff(prev.Tools, curr.Tools)
		if toolIndex >= 0 {
			path := fmt.Sprintf("tools[%d]", toolIndex)
			divergence := &Divergence{Path: path, ToolIndex: intPtr(toolIndex)}
			if toolIndex < len(prev.Tools) && toolIndex < len(curr.Tools) {
				divergence.Old = truncate(string(promptview.ToolDefinition(prev.Tools[toolIndex])))
				divergence.New = truncate(string(promptview.ToolDefinition(curr.Tools[toolIndex])))
			}
			result.FirstDivergence = divergence
		}
		if toolsOnlyReordered(prev.Tools, curr.Tools) {
			result.Kind = KindToolsOrderChanged
		} else {
			result.Kind = KindToolsDefinitionChanged
		}
		return result
	}
	if !bytes.Equal(promptview.CanonicalJSON(prev.ToolChoice), promptview.CanonicalJSON(curr.ToolChoice)) {
		result.Kind = KindToolChoiceChanged
		result.Changes = append(result.Changes, "tool_choice")
		result.FirstDivergence = &Divergence{
			Path: "tool_choice",
			Old:  truncate(string(promptview.CanonicalJSON(prev.ToolChoice))),
			New:  truncate(string(promptview.CanonicalJSON(curr.ToolChoice))),
		}
		return result
	}

	messageIndex := firstMessageDiff(prev.Messages, curr.Messages)
	path := "messages"
	if messageIndex >= 0 {
		path = fmt.Sprintf("messages[%d]", messageIndex)
		if messageIndex < len(prev.Messages) && messageIndex < len(curr.Messages) {
			if prev.Messages[messageIndex].Role != curr.Messages[messageIndex].Role {
				path += ".role"
			} else {
				path += ".content"
			}
		}
	}
	result.FirstDivergence = messageDivergence(messageIndex, prev.Messages, curr.Messages)

	if isAppendOnly(prev.Messages, curr.Messages) {
		result.Kind = KindAppendOnly
		result.FirstDivergence = nil
		result.Changes = []string{"messages"}
		return result
	}
	switch {
	case messageIndex == len(prev.Messages)-1:
		result.Kind = KindSuffixChanged
	default:
		result.Kind = KindMidHistoryChanged
	}
	if messageIndex >= 0 && messageIndex < len(prev.Messages) && messageIndex < len(curr.Messages) &&
		dynamicMessageChange(prev.Messages[messageIndex], curr.Messages[messageIndex]) {
		result.Kind = KindDynamicContent
	}
	result.Changes = append(result.Changes, path)
	return result
}

func toolsEqual(a, b []types.Tool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !promptview.ToolDefinitionsEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func toolsOnlyReordered(a, b []types.Tool) bool {
	if len(a) != len(b) {
		return false
	}
	remaining := make([]types.Tool, len(b))
	copy(remaining, b)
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

func firstToolDiff(a, b []types.Tool) int {
	max := len(a)
	if len(b) < max {
		max = len(b)
	}
	for i := 0; i < max; i++ {
		if !promptview.ToolDefinitionsEqual(a[i], b[i]) {
			return i
		}
	}
	if len(a) != len(b) {
		return max
	}
	return -1
}

func messagesEqual(a, b []types.Message) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !promptview.MessageEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func firstMessageDiff(a, b []types.Message) int {
	max := len(a)
	if len(b) < max {
		max = len(b)
	}
	for i := 0; i < max; i++ {
		if !promptview.MessageEqual(a[i], b[i]) {
			return i
		}
	}
	if len(a) != len(b) {
		return max
	}
	return -1
}

func isAppendOnly(prev, curr []types.Message) bool {
	if len(curr) <= len(prev) {
		return false
	}
	for i := range prev {
		if !promptview.MessageEqual(prev[i], curr[i]) {
			return false
		}
	}
	return true
}

func dynamicMessageChange(a, b types.Message) bool {
	oldText := messageText(a)
	newText := messageText(b)
	if oldText == newText {
		return false
	}
	if !diff.ContainsDynamicPattern(oldText) || !diff.ContainsDynamicPattern(newText) {
		return false
	}
	return diff.NormalizeDynamicText(oldText) == diff.NormalizeDynamicText(newText)
}

func messageDivergence(index int, prev, curr []types.Message) *Divergence {
	if index < 0 {
		return nil
	}
	d := &Divergence{MessageIndex: intPtr(index), Path: fmt.Sprintf("messages[%d]", index)}
	if index < len(prev) && index < len(curr) {
		d.Old = truncate(messageText(prev[index]))
		d.New = truncate(messageText(curr[index]))
		d.CharOffset = commonPrefixLen(d.Old, d.New)
	}
	return d
}

func stringDivergence(path, prev, curr string) *Divergence {
	return &Divergence{
		Path:       path,
		CharOffset: commonPrefixLen(prev, curr),
		Old:        truncate(prev),
		New:        truncate(curr),
	}
}

func commonPrefixLen(a, b string) int {
	max := len(a)
	if len(b) < max {
		max = len(b)
	}
	i := 0
	for i < max && a[i] == b[i] {
		i++
	}
	return i
}

func truncate(s string) string {
	const max = 240
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

func intPtr(n int) *int { return &n }

func messageText(m types.Message) string {
	if len(m.Raw) > 0 {
		return string(promptview.CanonicalJSON(m.Raw))
	}
	return promptview.ContentText(m.Content)
}
