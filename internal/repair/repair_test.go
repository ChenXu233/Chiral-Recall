package repair

import (
	"encoding/json"
	"testing"

	"github.com/ChenXu233/Chiral-Recall/internal/cacherule"
	"github.com/ChenXu233/Chiral-Recall/internal/promptview"
	"github.com/ChenXu233/Chiral-Recall/internal/reverse"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func view(t *testing.T, provider, model string, messages ...types.Message) *promptview.View {
	t.Helper()
	return &promptview.View{Provider: provider, Model: model, Messages: messages}
}

func TestBuildAddsBreakpointAtStableBoundary(t *testing.T) {
	head := types.Message{Role: "user", Content: bigText(8000)}
	tail := types.Message{Role: "user", Content: "now do Y"}
	previous := view(t, "anthropic", "claude-sonnet", head, types.Message{Role: "user", Content: "now do X"})
	current := view(t, "anthropic", "claude-sonnet", head, tail)

	stable := len(previous.PromptThroughMessage(0))
	rule, _ := cacherule.Lookup("anthropic", "claude-sonnet")
	plan := Build(Input{
		Provider:     "anthropic",
		Model:        "claude-sonnet",
		Current:      current,
		Previous:     previous,
		Rule:         rule,
		Inference:    reverse.Inference{StablePrefixBytes: stable, TokensPerByte: 0.25, HitSamples: 0},
		PromptTokens: 1200,
		CachedTokens: 0,
	})

	if plan.Family != cacherule.FamilyExplicit {
		t.Fatalf("expected explicit family, got %q", plan.Family)
	}
	if len(plan.ExistingBreakpoints) != 0 {
		t.Fatalf("expected no breakpoints, got %+v", plan.ExistingBreakpoints)
	}
	action := firstAction(t, plan, KindAddBreakpoint)
	if action.Blocker != "" {
		t.Fatalf("an 8000-byte stable prefix must be markable, blocked: %s", action.Blocker)
	}
	if action.MessageIndex == nil || *action.MessageIndex != 0 {
		t.Fatalf("expected the marker on messages[0], got %+v", action.MessageIndex)
	}
	if action.ExpectedRecoveredTokens <= 0 {
		t.Fatalf("expected a positive recovery estimate, got %d", action.ExpectedRecoveredTokens)
	}
	if action.SemanticRisk != RiskNone {
		t.Fatalf("adding a marker does not change prompt text, got risk %q", action.SemanticRisk)
	}
}

func TestBuildBlocksBreakpointBelowMinimum(t *testing.T) {
	head := types.Message{Role: "user", Content: "short prefix"}
	previous := view(t, "anthropic", "claude-sonnet", head, types.Message{Role: "user", Content: "X"})
	current := view(t, "anthropic", "claude-sonnet", head, types.Message{Role: "user", Content: "Y"})
	rule, _ := cacherule.Lookup("anthropic", "claude-sonnet")

	plan := Build(Input{
		Provider:     "anthropic",
		Model:        "claude-sonnet",
		Current:      current,
		Previous:     previous,
		Rule:         rule,
		Inference:    reverse.Inference{StablePrefixBytes: len(previous.PromptThroughMessage(0)), TokensPerByte: 1},
		PromptTokens: 20,
	})
	action := firstAction(t, plan, KindAddBreakpoint)
	if action.Blocker == "" {
		t.Fatal("a prefix below the documented minimum must be blocked, not promised")
	}
	if action.ExpectedRecoveredTokens != 0 {
		t.Fatalf("a blocked action must not claim recovered tokens, got %d", action.ExpectedRecoveredTokens)
	}
	if plan.Recoverable != 0 {
		t.Fatalf("plan must not advertise recoverable tokens for a blocked action, got %d", plan.Recoverable)
	}
}

func TestBuildMovesDriftingMarkerEarlier(t *testing.T) {
	head := types.Message{Role: "user", Content: bigText(4000)}
	prevTail := types.Message{Role: "assistant", Content: "old answer"}
	currTail := types.Message{Role: "assistant", Content: "new answer"}
	prevLast := marked(t, "user", "step 1")
	currLast := marked(t, "user", "step 2")

	previous := view(t, "anthropic", "claude-sonnet", head, prevTail, prevLast)
	current := view(t, "anthropic", "claude-sonnet", head, currTail, currLast)
	rule, _ := cacherule.Lookup("anthropic", "claude-sonnet")
	stable := len(previous.PromptThroughMessage(0))

	plan := Build(Input{
		Provider:     "anthropic",
		Model:        "claude-sonnet",
		Current:      current,
		Previous:     previous,
		Rule:         rule,
		Inference:    reverse.Inference{StablePrefixBytes: stable, TokensPerByte: 0.25, HitSamples: 2},
		PromptTokens: 2000,
	})
	if len(plan.ExistingBreakpoints) != 1 {
		t.Fatalf("expected exactly one marker, got %+v", plan.ExistingBreakpoints)
	}
	action := firstAction(t, plan, KindMoveBreakpoint)
	if action.Blocker != "" {
		t.Fatalf("expected a movable marker, blocked: %s", action.Blocker)
	}
	if action.SemanticRisk != RiskNone {
		t.Fatalf("moving a marker does not change prompt text, got %q", action.SemanticRisk)
	}
	found := false
	for _, note := range plan.Notes {
		if note != "" {
			found = true
		}
	}
	if !found {
		t.Fatal("a drifting marker must be explained in plain language")
	}
}

func TestBuildOpenAIAppendOnlyNeedsNoRepair(t *testing.T) {
	head := types.Message{Role: "system", Content: bigText(4000)}
	previous := view(t, "openai", "gpt-5.6", head, types.Message{Role: "user", Content: "q1"})
	current := view(t, "openai", "gpt-5.6", head, types.Message{Role: "user", Content: "q1"},
		types.Message{Role: "assistant", Content: "a1"}, types.Message{Role: "user", Content: "q2"})
	rule, _ := cacherule.Lookup("openai", "gpt-5.6")

	plan := Build(Input{
		Provider:     "openai",
		Model:        "gpt-5.6",
		Current:      current,
		Previous:     previous,
		Rule:         rule,
		Inference:    reverse.Inference{StablePrefixBytes: len(previous.PromptText()), TokensPerByte: 0.25, HitSamples: 3},
		PromptTokens: 1400,
		CachedTokens: 1200,
	})
	if plan.Family != cacherule.FamilyBreakpoint {
		t.Fatalf("expected breakpoint family, got %q", plan.Family)
	}
	if len(plan.Actions) == 0 || plan.Actions[0].Kind != KindNothing {
		t.Fatalf("an append-only hit must be reported as nothing to fix, got %+v", plan.Actions)
	}
	if plan.Recoverable != 0 {
		t.Fatalf("nothing to recover, got %d", plan.Recoverable)
	}
}

func TestBuildDeepSeekMidPrefixRewriteKeepsUnit(t *testing.T) {
	head := types.Message{Role: "system", Content: bigText(3000)}
	previous := view(t, "deepseek", "deepseek-chat", head, types.Message{Role: "user", Content: "original question"})
	current := view(t, "deepseek", "deepseek-chat", head, types.Message{Role: "user", Content: "rewritten question"})
	rule, _ := cacherule.Lookup("deepseek", "deepseek-chat")

	plan := Build(Input{
		Provider:     "deepseek",
		Model:        "deepseek-chat",
		Current:      current,
		Previous:     previous,
		Rule:         rule,
		Inference:    reverse.Inference{StablePrefixBytes: len(previous.PromptThroughMessage(0)), TokensPerByte: 0.25, HitSamples: 2},
		PromptTokens: 900,
		CachedTokens: 0,
	})
	if plan.Family != cacherule.FamilyPrefixUnit {
		t.Fatalf("expected prefix-unit family, got %q", plan.Family)
	}
	action := firstAction(t, plan, KindKeepUnitPrefix)
	if action.SemanticRisk != RiskMedium {
		t.Fatalf("keeping a unit prefix while appending changes what the model reads, got %q", action.SemanticRisk)
	}
	if action.ExpectedRecoveredTokens <= 0 {
		t.Fatalf("expected a positive recovery estimate, got %d", action.ExpectedRecoveredTokens)
	}
}

func TestBuildFlagsDynamicHead(t *testing.T) {
	head := types.Message{Role: "system", Content: "Current time 2026-12-07T01:49:20Z. " + bigText(2000)}
	previous := view(t, "deepseek", "deepseek-chat", head, types.Message{Role: "user", Content: "a"})
	current := view(t, "deepseek", "deepseek-chat", head, types.Message{Role: "user", Content: "b"})
	rule, _ := cacherule.Lookup("deepseek", "deepseek-chat")

	plan := Build(Input{
		Provider:     "deepseek",
		Model:        "deepseek-chat",
		Current:      current,
		Previous:     previous,
		Rule:         rule,
		Inference:    reverse.Inference{StablePrefixBytes: 0, TokensPerByte: 0.25},
		PromptTokens: 800,
	})
	action := firstAction(t, plan, KindEvictDynamicHead)
	if action.MessageIndex == nil || *action.MessageIndex != 0 {
		t.Fatalf("expected the injected timestamp on messages[0], got %+v", action.MessageIndex)
	}
}

func firstAction(t *testing.T, plan Plan, kind Kind) Action {
	t.Helper()
	for _, action := range plan.Actions {
		if action.Kind == kind {
			return action
		}
	}
	t.Fatalf("no %s action in %+v", kind, plan.Actions)
	return Action{}
}

func bigText(n int) string {
	out := make([]byte, n)
	for i := range out {
		out[i] = 'x'
	}
	return string(out)
}

func marked(t *testing.T, role, text string) types.Message {
	t.Helper()
	return types.Message{
		Role: role,
		Raw:  []byte(`{"role":"` + role + `","content":[{"type":"text","text":"` + text + `","cache_control":{"type":"ephemeral"}}]}`),
	}
}

// TestBuildSeesTopLevelCacheControl checks Anthropic's automatic caching form:
// one cache_control field at the top of the request, which places a single
// checkpoint on the latest message. A planner that only scans messages and
// tools would tell the caller to add a marker that is already there.
func TestBuildSeesTopLevelCacheControl(t *testing.T) {
	head := types.Message{Role: "user", Content: bigText(8000)}
	tail := types.Message{Role: "user", Content: "now do Y"}
	previous := view(t, "anthropic", "claude-sonnet-5", head, types.Message{Role: "user", Content: "now do X"})
	current := view(t, "anthropic", "claude-sonnet-5", head, tail)
	current.CacheControl = []byte(`{"type":"ephemeral"}`)

	rule, _ := cacherule.Lookup("anthropic", "claude-sonnet-5")
	plan := Build(Input{
		Provider:     "anthropic",
		Model:        "claude-sonnet-5",
		Current:      current,
		Previous:     previous,
		Rule:         rule,
		Inference:    reverse.Inference{StablePrefixBytes: len(previous.PromptThroughMessage(0)), TokensPerByte: 0.25, HitSamples: 3},
		PromptTokens: 1200,
		CachedTokens: 0,
	})

	if len(plan.ExistingBreakpoints) != 1 || plan.ExistingBreakpoints[0].Path != "cache_control" {
		t.Fatalf("the top-level marker must be detected, got %+v", plan.ExistingBreakpoints)
	}
	for _, action := range plan.Actions {
		if action.Kind == KindAddBreakpoint {
			t.Fatal("a request that already carries cache_control must not be told to add one")
		}
	}
}

// tools 换序时消息一条没变，AppendOnly 会返回 true；但缓存确实从 tools 那一段
// 就断了。把这种情况说成「provider 侧问题、请求里改不了」是错的最贵的一种——
// 用户明明能改。
func TestBuildDeepSeekToolsReorderedIsNotAppendOnly(t *testing.T) {
	head := types.Message{Role: "system", Content: bigText(3000)}
	question := types.Message{Role: "user", Content: "why is the cache missing"}
	rule, _ := cacherule.Lookup("deepseek", "deepseek-chat")

	toolA := types.Tool{Name: "read_file", Raw: json.RawMessage(`{"type":"function","function":{"name":"read_file","description":"read a file"}}`)}
	toolB := types.Tool{Name: "grep_repo", Raw: json.RawMessage(`{"type":"function","function":{"name":"grep_repo","description":"search the repo"}}`)}

	previous := &promptview.View{
		Provider: "deepseek", Model: "deepseek-chat",
		Messages: []types.Message{head, question},
		Tools:    []types.Tool{toolA, toolB},
	}
	// 真实的触发场景是「消息还是只追加，但 tools 被换了序」：AppendOnly 只看
	// 消息，因此这里会返回 true，而缓存其实从 tools 那一段就断了。
	current := &promptview.View{
		Provider: "deepseek", Model: "deepseek-chat",
		Messages: []types.Message{head, question,
			{Role: "assistant", Content: "because the tools array moved"},
			{Role: "user", Content: "so what do I change"}},
		Tools: []types.Tool{toolB, toolA},
	}

	plan := Build(Input{
		Provider:     "deepseek",
		Model:        "deepseek-chat",
		Current:      current,
		Previous:     previous,
		Rule:         rule,
		Inference:    reverse.Inference{StablePrefixBytes: len(previous.PromptThroughMessage(0)), TokensPerByte: 0.25, HitSamples: 2},
		PromptTokens: 1000,
		CachedTokens: 0,
	})

	for _, action := range plan.Actions {
		if action.Kind == KindProviderSide {
			t.Fatalf("a reordered tools array is fixable in the request; blaming the provider lies: %+v", plan.Actions)
		}
	}
	action := firstAction(t, plan, KindReorderTools)
	if action.ToolIndex == nil {
		t.Fatalf("the plan must point at the first tool that moved, got %+v", action)
	}
	if action.SemanticRisk != RiskLow {
		t.Fatalf("reordering tools only changes order, got risk %q", action.SemanticRisk)
	}
}
