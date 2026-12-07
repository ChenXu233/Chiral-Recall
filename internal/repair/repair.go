// Package repair turns a reverse-inferred cache partition into a concrete
// repair plan: what to change in the request, how many tokens it should
// recover, and what it costs semantically.
//
// The package deliberately plans instead of rewriting. A plan is safe to show
// for every request; rewriting is gated behind the optimizer because moving
// bytes in the prompt changes what the model reads.
package repair

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/ChenXu233/Chiral-Recall/internal/cacherule"
	"github.com/ChenXu233/Chiral-Recall/internal/promptview"
	"github.com/ChenXu233/Chiral-Recall/internal/reverse"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// Kind names one repair move.
type Kind string

const (
	KindNothing          Kind = "nothing"
	KindAddBreakpoint    Kind = "add_breakpoint"
	KindMoveBreakpoint   Kind = "move_breakpoint"
	KindReorderTools     Kind = "reorder_tools"
	KindKeepUnitPrefix   Kind = "keep_unit_prefix"
	KindEvictDynamicHead Kind = "evict_dynamic_content"
	KindBelowMinimum     Kind = "below_minimum"
	KindProviderSide     Kind = "provider_side"
)

// Risk states what the move changes for the model.
type Risk string

const (
	RiskNone   Risk = "none"   // prompt text unchanged
	RiskLow    Risk = "low"    // order-only change
	RiskMedium Risk = "medium" // model reads different text
)

// Action is one ranked repair step.
type Action struct {
	Kind                    Kind   `json:"kind"`
	Summary                 string `json:"summary"`
	Detail                  string `json:"detail,omitempty"`
	SemanticRisk            Risk   `json:"semantic_risk"`
	ExpectedRecoveredTokens int    `json:"expected_recovered_tokens"`
	Blocker                 string `json:"blocker,omitempty"`
	// Path/MessageIndex/ToolIndex locate the edit precisely.
	Path         string `json:"path,omitempty"`
	MessageIndex *int   `json:"message_index,omitempty"`
	ToolIndex    *int   `json:"tool_index,omitempty"`
}

// Plan is the answer to "how do I make this request hit cache".
type Plan struct {
	Provider string           `json:"provider"`
	Model    string           `json:"model"`
	Family   cacherule.Family `json:"family"`

	PromptTokens         int `json:"prompt_tokens"`
	CachedTokens         int `json:"cached_tokens"`
	WastedTokens         int `json:"wasted_tokens"`
	Recoverable          int `json:"recoverable_tokens"`
	StablePrefixBytes    int `json:"stable_prefix_bytes,omitempty"`
	StableBoundaryTokens int `json:"stable_boundary_tokens,omitempty"`
	// StableMessageIndex is the last message fully inside the stable prefix,
	// or -1 when no message fits.
	StableMessageIndex int `json:"stable_message_index"`

	// ExistingBreakpoints are the cache_control markers already in the request.
	ExistingBreakpoints []Breakpoint `json:"existing_breakpoints,omitempty"`

	Actions []Action `json:"actions"`
	Notes   []string `json:"notes,omitempty"`
}

// Breakpoint locates one cache_control marker.
type Breakpoint struct {
	Path         string `json:"path"`
	MessageIndex *int   `json:"message_index,omitempty"`
	ToolIndex    *int   `json:"tool_index,omitempty"`
}

// Input carries everything the planner needs.
type Input struct {
	Provider     string
	Model        string
	Current      *promptview.View
	Previous     *promptview.View
	Inference    reverse.Inference
	Rule         cacherule.Rule
	PromptTokens int
	CachedTokens int
}

// Build produces a ranked repair plan.
func Build(in Input) Plan {
	plan := Plan{
		Provider:           in.Provider,
		Model:              in.Model,
		Family:             in.Rule.Family,
		PromptTokens:       in.PromptTokens,
		CachedTokens:       in.CachedTokens,
		StableMessageIndex: -1,
		StablePrefixBytes:  in.Inference.StablePrefixBytes,
	}
	if plan.Family == "" {
		plan.Family = cacherule.FamilyUnknown
	}
	if wasted := in.PromptTokens - in.CachedTokens; wasted > 0 {
		plan.WastedTokens = wasted
	}

	if in.Current == nil {
		plan.Actions = append(plan.Actions, Action{
			Kind:         KindNothing,
			Summary:      "no decoded request to plan against",
			SemanticRisk: RiskNone,
		})
		return plan
	}

	plan.ExistingBreakpoints = detectBreakpoints(in.Current)
	if in.Inference.StablePrefixBytes > 0 {
		index, ok := lastMessageWithin(in.Current, in.Inference.StablePrefixBytes)
		if ok {
			plan.StableMessageIndex = index
			plan.StableBoundaryTokens = tokensAt(in.Current, index, in.Inference.TokensPerByte, in.PromptTokens)
		}
	}

	switch plan.Family {
	case cacherule.FamilyExplicit:
		planExplicit(&plan, in)
	case cacherule.FamilyBreakpoint:
		planBreakpoint(&plan, in)
	case cacherule.FamilyPrefixUnit:
		planPrefixUnit(&plan, in)
	default:
		planGeneric(&plan, in)
	}

	plan.Recoverable = 0
	for _, action := range plan.Actions {
		if action.Blocker != "" {
			continue
		}
		if action.ExpectedRecoveredTokens > plan.Recoverable {
			// Actions are alternatives, not additions: take the best one.
			plan.Recoverable = action.ExpectedRecoveredTokens
		}
	}
	if plan.Recoverable > plan.WastedTokens {
		plan.Recoverable = plan.WastedTokens
	}
	return plan
}

// planExplicit handles Anthropic: nothing is cached without a marker, and the
// marker must sit at the end of a prefix worth at least the minimum length.
func planExplicit(plan *Plan, in Input) {
	minimum := in.Rule.MinCacheTokens
	stableTokens := plan.StableBoundaryTokens

	if in.Inference.HitSamples == 0 && len(plan.ExistingBreakpoints) == 0 {
		note := "no cache_control marker anywhere in the request"
		if minimum > 0 {
			note += fmt.Sprintf("; the provider needs at least %d tokens before it caches", minimum)
		}
		plan.Notes = append(plan.Notes, note)
	}

	if len(plan.ExistingBreakpoints) == 0 {
		action := Action{
			Kind:         KindAddBreakpoint,
			Summary:      "add a cache_control marker at the end of the stable prefix",
			SemanticRisk: RiskNone,
			Path:         "messages",
		}
		if plan.StableMessageIndex < 0 {
			action.Blocker = "no byte-exact repeated prefix found yet; a marker has nothing stable to cover"
			action.Summary = "no stable prefix to mark yet"
		} else {
			index := plan.StableMessageIndex
			action.MessageIndex = &index
			action.Path = fmt.Sprintf("messages[%d].content", index)
			action.ExpectedRecoveredTokens = stableTokens
			action.Detail = fmt.Sprintf(
				"mark messages[0..%d]: it is the byte-exact prefix every turn repeats, about %d tokens",
				index, stableTokens)
			if minimum > 0 && stableTokens < minimum {
				action.Blocker = fmt.Sprintf(
					"stable prefix is about %d tokens, below the %d-token minimum: a marker there caches nothing",
					stableTokens, minimum)
				action.ExpectedRecoveredTokens = 0
			}
		}
		plan.Actions = append(plan.Actions, action)
		return
	}

	last := plan.ExistingBreakpoints[len(plan.ExistingBreakpoints)-1]
	markerTokens := markerTokenEstimate(plan, in, last)
	switch {
	case plan.StableMessageIndex < 0:
		plan.Actions = append(plan.Actions, Action{
			Kind:         KindNothing,
			Summary:      "marker placement cannot be improved without a repeated prefix",
			SemanticRisk: RiskNone,
			Detail:       "record another turn so the stable prefix can be measured",
		})
	case markerTokens > stableTokens:
		plan.Actions = append(plan.Actions, Action{
			Kind:    KindMoveBreakpoint,
			Summary: "move the last cache_control marker earlier, to the end of the stable prefix",
			Detail: fmt.Sprintf(
				"the marker currently covers about %d tokens, but only the first %d are byte-stable; everything past %d is rewritten every turn and poisons the cached prefix",
				markerTokens, stableTokens, stableTokens),
			SemanticRisk:            RiskNone,
			Path:                    last.Path,
			MessageIndex:            last.MessageIndex,
			ExpectedRecoveredTokens: stableTokens - in.CachedTokens,
		})
	case markerTokens < stableTokens:
		plan.Actions = append(plan.Actions, Action{
			Kind:    KindMoveBreakpoint,
			Summary: "extend the last cache_control marker to cover the whole stable prefix",
			Detail: fmt.Sprintf(
				"the marker stops at about %d tokens while %d tokens are byte-stable, so the tail is never cached",
				markerTokens, stableTokens),
			SemanticRisk:            RiskNone,
			Path:                    fmt.Sprintf("messages[%d].content", plan.StableMessageIndex),
			ExpectedRecoveredTokens: stableTokens - markerTokens,
		})
	default:
		plan.Actions = append(plan.Actions, Action{
			Kind:         KindNothing,
			Summary:      "marker already covers the stable prefix",
			Detail:       "the remaining miss is caused by the tail or by the provider side, not by marker placement",
			SemanticRisk: RiskNone,
		})
	}
	// A marker is not free: the provider charges cache writes at a premium, so
	// a marker only pays off on a prefix that gets reused.
	plan.Notes = append(plan.Notes,
		"a marker costs a cache write (Anthropic bills 5m writes at 1.25x and 1h writes at 2x the base input rate), so it only pays off on a prefix that is reused across turns")
	if minimum > 0 && stableTokens > 0 && stableTokens < minimum*6/5 {
		plan.Notes = append(plan.Notes, fmt.Sprintf(
			"the stable prefix is about %d tokens, barely above the %d-token minimum: a slightly shorter prefix would stop being cacheable at all",
			stableTokens, minimum))
	}
	if last.MessageIndex != nil && *last.MessageIndex > plan.StableMessageIndex {
		index := plan.StableMessageIndex
		plan.Notes = append(plan.Notes, fmt.Sprintf(
			"the marker sits on messages[%d], past the stable boundary messages[%d]: it drifts every turn, so each turn writes a fresh prefix and hits nothing",
			*last.MessageIndex, index))
	}
}

// planBreakpoint handles OpenAI / xAI: the cached prefix ends at an implicit
// breakpoint, so the repair is about keeping the prefix stable and the routing
// key fixed, never about moving bytes inside the prompt.
func planBreakpoint(plan *Plan, in Input) {
	appendOnly := in.Previous != nil && in.Current.AppendOnly(in.Previous)
	// 同 DeepSeek：消息只追加但 tools 块变了，前缀断在 tools 那一段。
	if appendOnly {
		if drift := detectToolDrift(in.Current, in.Previous); drift.reordered || drift.definitions {
			plan.Actions = append(plan.Actions, toolDriftAction(in, drift))
			return
		}
	}
	if plan.StableMessageIndex < 0 {
		plan.Actions = append(plan.Actions, Action{
			Kind:         KindNothing,
			Summary:      "no repeated prefix yet",
			SemanticRisk: RiskNone,
			Detail:       "the cache has nothing to hit until the same prefix is sent twice",
		})
		return
	}
	index := plan.StableMessageIndex
	if appendOnly && in.CachedTokens > 0 {
		plan.Actions = append(plan.Actions, Action{
			Kind:                    KindNothing,
			Summary:                 "append-only turn already hit the prefix; the miss is only the new tail",
			SemanticRisk:            RiskNone,
			ExpectedRecoveredTokens: 0,
		})
		return
	}
	action := Action{
		Kind:    KindKeepUnitPrefix,
		Summary: "keep the prefix byte-stable and route it to the same cache partition",
		Detail: fmt.Sprintf(
			"the breakpoint lands after messages[%d] (~%d tokens); every byte before it must stay identical between turns",
			index, plan.StableBoundaryTokens),
		SemanticRisk:            RiskNone,
		MessageIndex:            &index,
		ExpectedRecoveredTokens: plan.StableBoundaryTokens - in.CachedTokens,
	}
	if minimum := in.Rule.MinCacheTokens; minimum > 0 && plan.StableBoundaryTokens < minimum {
		action.Blocker = fmt.Sprintf(
			"stable prefix is about %d tokens, below the %d-token minimum", plan.StableBoundaryTokens, minimum)
		action.ExpectedRecoveredTokens = 0
	}
	plan.Actions = append(plan.Actions, action)
	if appendOnly {
		plan.Notes = append(plan.Notes, "this turn only appends, so a miss here points at routing (prompt_cache_key) or the provider's own cache, not at the prompt")
	}
}

// planPrefixUnit handles DeepSeek: the provider persists whole units, so the
// only repair that works is making the request fully contain one.
func planPrefixUnit(plan *Plan, in Input) {
	if in.Previous == nil {
		plan.Actions = append(plan.Actions, Action{
			Kind:         KindNothing,
			Summary:      "first turn in this branch; there is no unit to contain yet",
			SemanticRisk: RiskNone,
		})
		return
	}
	if in.Current.AppendOnly(in.Previous) {
		// AppendOnly 只看消息。tools 块在缓存顺序上排在消息前面，所以它变了
		// 前缀就在那里断——这时候说「provider 侧问题」是把能改的说成不能改。
		if drift := detectToolDrift(in.Current, in.Previous); drift.reordered || drift.definitions {
			plan.Actions = append(plan.Actions, toolDriftAction(in, drift))
			return
		}
		plan.Actions = append(plan.Actions, Action{
			Kind:         KindNothing,
			Summary:      "append-only turn; it already contains the previous request's unit",
			SemanticRisk: RiskNone,
			Detail:       "if this turn missed anyway, the unit was not persisted, had expired, or the cache build had not finished",
		})
		if in.CachedTokens == 0 {
			plan.Actions = append(plan.Actions, Action{
				Kind:         KindProviderSide,
				Summary:      "miss with an identical prefix: provider-side, not fixable in the request",
				SemanticRisk: RiskNone,
			})
		}
		return
	}

	shared := in.Current.CommonPrefixLen(in.Previous)
	sharedTokens := tokensForBytes(in, shared)
	plan.Actions = append(plan.Actions, Action{
		Kind:    KindKeepUnitPrefix,
		Summary: "keep the shared prefix and append the change as a new tail message",
		Detail: fmt.Sprintf(
			"the request shares %d bytes (~%d tokens) with the previous turn and then diverges; rewriting mid-prefix destroys the unit, appending keeps it",
			shared, sharedTokens),
		SemanticRisk:            RiskMedium,
		ExpectedRecoveredTokens: sharedTokens - in.CachedTokens,
	})
	if index := firstDynamicIndex(in.Current); index >= 0 {
		plan.Actions = append(plan.Actions, Action{
			Kind:    KindEvictDynamicHead,
			Summary: "move the injected dynamic text out of the prefix",
			Detail: fmt.Sprintf(
				"messages[%d] carries a timestamp/UUID/request-id; it changes every turn, so every byte after it is a fresh prefix",
				index),
			SemanticRisk:            RiskMedium,
			Path:                    fmt.Sprintf("messages[%d].content", index),
			MessageIndex:            &index,
			ExpectedRecoveredTokens: plan.StableBoundaryTokens - in.CachedTokens,
		})
	}
}

// toolDrift 说明 tools 块在两轮之间发生了什么。缓存顺序里 tools 排在消息之前，
// 所以这里任何变化都会让后面的每条消息失效；而 AppendOnly 只看消息，
// 会把它误判成「只追加」。
type toolDrift struct {
	reordered   bool // 同一定义换了位置
	definitions bool // 定义本身被改写了
	index       int  // 第一个对不上的工具下标，-1 表示没有差异
}

func detectToolDrift(current, previous *promptview.View) toolDrift {
	drift := toolDrift{index: -1}
	if current == nil || previous == nil {
		return drift
	}
	a, b := current.Tools, previous.Tools
	limit := len(a)
	if len(b) < limit {
		limit = len(b)
	}
	for i := 0; i < limit; i++ {
		if !promptview.ToolDefinitionsEqual(a[i], b[i]) {
			drift.index = i
			break
		}
	}
	if drift.index < 0 {
		if len(a) == len(b) {
			return drift
		}
		drift.index = limit
	}
	if sameToolSet(a, b) {
		drift.reordered = true
	} else {
		drift.definitions = true
	}
	return drift
}

// sameToolSet 判断两组工具是不是只是顺序不同。
func sameToolSet(a, b []types.Tool) bool {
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

// toolDriftAction 把 tools 块的变化翻译成一个真能做的动作。
// 恢复上一轮的 tools 块之后，上一轮整段 prompt 又能当成本轮的前缀。
func toolDriftAction(in Input, drift toolDrift) Action {
	reusable := tokensForBytes(in, len(in.Previous.PromptText()))
	action := Action{
		ExpectedRecoveredTokens: reusable - in.CachedTokens,
	}
	if drift.index >= 0 {
		index := drift.index
		action.ToolIndex = &index
	}
	if drift.reordered {
		action.Kind = KindReorderTools
		action.Summary = "put the tools array back in the order the previous turn used"
		action.SemanticRisk = RiskLow
		action.Detail = fmt.Sprintf(
			"tools[%d] moved. The tools block is cached in front of the messages, so reordering it ends the reusable prefix there even though every message is unchanged; restoring the order brings the whole previous prompt back as a prefix (~%d tokens).",
			drift.index, reusable)
	} else {
		action.Kind = KindKeepUnitPrefix
		action.Summary = "make the tools block byte-identical to the previous turn"
		action.SemanticRisk = RiskMedium
		action.Detail = fmt.Sprintf(
			"the tool definition at tools[%d] differs from the previous turn. The tools block precedes the messages in cache order, so the shared prefix stops there; reverting the edit restores ~%d tokens of reusable prefix, keeping it means the prefix restarts.",
			drift.index, reusable)
	}
	if minimum := in.Rule.MinCacheTokens; minimum > 0 && reusable < minimum {
		action.Blocker = fmt.Sprintf(
			"the reusable prefix would be about %d tokens, below the %d-token minimum", reusable, minimum)
		action.ExpectedRecoveredTokens = 0
	}
	return action
}

func planGeneric(plan *Plan, in Input) {
	plan.Actions = append(plan.Actions, Action{
		Kind:         KindNothing,
		Summary:      "no provider rule recorded for this upstream",
		SemanticRisk: RiskNone,
		Detail:       "cache behaviour can still be measured from usage, but repairs are limited to keeping the prefix stable",
	})
}

// detectBreakpoints finds cache_control markers in the three places the API
// accepts them: a top-level field (Anthropic's "automatic caching", which
// places one checkpoint on the latest message), inside message content blocks,
// and inside tool definitions.
//
// Missing the top-level form would make the plan tell a caller to add a marker
// it already sent.
func detectBreakpoints(view *promptview.View) []Breakpoint {
	var out []Breakpoint
	// A top-level marker carries the value itself ({"type":"ephemeral"}), so
	// its presence is the signal — looking for the "cache_control" key inside
	// the value would never match.
	if marker := bytes.TrimSpace(view.CacheControl); len(marker) > 0 && string(marker) != "null" {
		out = append(out, Breakpoint{Path: "cache_control"})
	}
	for i, message := range view.Messages {
		if hasCacheControl(messageJSON(message)) {
			index := i
			out = append(out, Breakpoint{Path: fmt.Sprintf("messages[%d]", i), MessageIndex: &index})
		}
	}
	for i, tool := range view.Tools {
		if hasCacheControl(tool.Raw) {
			index := i
			out = append(out, Breakpoint{Path: fmt.Sprintf("tools[%d]", i), ToolIndex: &index})
		}
	}
	return out
}

func messageJSON(message types.Message) []byte {
	if len(message.Raw) > 0 {
		return message.Raw
	}
	data, _ := json.Marshal(map[string]interface{}{"role": message.Role, "content": message.Content})
	return data
}

func hasCacheControl(raw []byte) bool {
	return bytes.Contains(raw, []byte(`"cache_control"`))
}

// lastMessageWithin returns the largest index whose rendered boundary is still
// inside the stable byte prefix.
func lastMessageWithin(view *promptview.View, stableBytes int) (int, bool) {
	found := -1
	for i := range view.Messages {
		if len(view.PromptThroughMessage(i)) > stableBytes {
			break
		}
		found = i
	}
	if found < 0 {
		return -1, false
	}
	return found, true
}

func tokensAt(view *promptview.View, index int, tokensPerByte float64, promptTokens int) int {
	offset := len(view.PromptThroughMessage(index))
	tokens := int(float64(offset) * tokensPerByte)
	if tokens > promptTokens && promptTokens > 0 {
		tokens = promptTokens
	}
	return tokens
}

func markerTokenEstimate(plan *Plan, in Input, marker Breakpoint) int {
	if marker.Path == "cache_control" {
		// Automatic caching puts its single checkpoint on the latest message,
		// which is the whole prompt including the turn's new tail.
		return in.PromptTokens
	}
	if marker.MessageIndex != nil {
		return tokensAt(in.Current, *marker.MessageIndex, in.Inference.TokensPerByte, in.PromptTokens)
	}
	if marker.ToolIndex != nil {
		// A tool marker covers system + tools, which always precedes messages.
		if plan.StableBoundaryTokens > 0 {
			return plan.StableBoundaryTokens
		}
	}
	return in.CachedTokens
}

func tokensForBytes(in Input, bytesCount int) int {
	if in.Inference.TokensPerByte > 0 {
		return int(float64(bytesCount) * in.Inference.TokensPerByte)
	}
	if in.PromptTokens > 0 && in.Current != nil {
		total := len(in.Current.PromptText())
		if total > 0 {
			return in.PromptTokens * bytesCount / total
		}
	}
	return 0
}

// firstDynamicIndex finds the first message whose text contains an injected
// dynamic value, which is the cheapest thing to move out of the prefix.
func firstDynamicIndex(view *promptview.View) int {
	for i, message := range view.Messages {
		text := promptview.ContentText(message.Content)
		if text == "" {
			text = string(messageJSON(message))
		}
		if looksDynamic(text) {
			return i
		}
	}
	return -1
}

func looksDynamic(text string) bool {
	return hasTimestamp(text) || hasUUID(text) || hasRequestID(text)
}

func hasTimestamp(text string) bool {
	for i := 0; i+10 <= len(text); i++ {
		// YYYY-MM-DD
		if isDigitAt(text, i, 4) && text[i+4] == '-' && isDigitAt(text, i+5, 2) && text[i+7] == '-' && isDigitAt(text, i+8, 2) {
			return true
		}
	}
	return false
}

func hasUUID(text string) bool {
	for i := 0; i+36 <= len(text); i++ {
		ok := true
		for _, offset := range []int{8, 13, 18, 23} {
			if text[i+offset] != '-' {
				ok = false
				break
			}
		}
		if ok && isHexAt(text, i, 8) {
			return true
		}
	}
	return false
}

func hasRequestID(text string) bool {
	for _, marker := range []string{"request_id", "request-id", "trace_id", "traceparent", "session_id", "x-request-id"} {
		if bytes.Contains([]byte(text), []byte(marker)) {
			return true
		}
	}
	return false
}

func isDigitAt(text string, start, count int) bool {
	if start+count > len(text) {
		return false
	}
	for i := start; i < start+count; i++ {
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}
	return true
}

func isHexAt(text string, start, count int) bool {
	if start+count > len(text) {
		return false
	}
	for i := start; i < start+count; i++ {
		c := text[i]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			continue
		}
		return false
	}
	return true
}
