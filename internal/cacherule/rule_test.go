package cacherule

import "testing"

func TestLookupPrecedence(t *testing.T) {
	cases := []struct {
		provider, model string
		wantMin         int
		wantFound       bool
	}{
		{"anthropic", "claude-3-haiku-20240307", 2048, true},
		{"anthropic", "claude-sonnet-4-5-20250929", 1024, true},
		{"Anthropic", "Claude-3-5-Haiku", 2048, true},
		{"deepseek", "deepseek-chat", 0, true},
		{"openai", "gpt-5.6", 1024, true},
		{"mystery", "whatever", 0, false},
	}
	for _, c := range cases {
		rule, found := Lookup(c.provider, c.model)
		if found != c.wantFound {
			t.Fatalf("%s/%s: found=%v want %v", c.provider, c.model, found, c.wantFound)
		}
		if found && rule.MinCacheTokens != c.wantMin {
			t.Fatalf("%s/%s: min=%d want %d", c.provider, c.model, rule.MinCacheTokens, c.wantMin)
		}
	}
}

func TestWithInferredOverridesDocumentation(t *testing.T) {
	rule, _ := Lookup("openai", "gpt-5.5")
	updated := rule.WithInferred(64, 0)
	if updated.BlockTokens != 64 || updated.BlockSource != SourceInferred {
		t.Fatalf("inferred block must win: %+v", updated)
	}
	if updated.MinCacheTokens != rule.MinCacheTokens || updated.MinSource != rule.MinSource {
		t.Fatal("a zero inference must not overwrite a documented minimum")
	}
}

// TestWithInferredKeepsExactReportingProviderUnquantized checks that a divisor
// found in a GPT-5.6 deployment cannot re-introduce the rounding OpenAI
// dropped: 5.6 reports exact cached lengths.
func TestWithInferredKeepsExactReportingProviderUnquantized(t *testing.T) {
	rule, _ := Lookup("openai", "gpt-5.6")
	if !rule.ExactHits {
		t.Fatal("gpt-5.6 must be marked as reporting exact hits")
	}
	updated := rule.WithInferred(128, 0)
	if updated.BlockTokens != 0 {
		t.Fatalf("an exact-reporting provider has no block to infer, got %d", updated.BlockTokens)
	}
}

// TestWithInferredKeepsPrefixUnitUnquantized checks that a prefix-unit cache
// (DeepSeek) never gains a block from observation: its units are whole and of
// arbitrary length.
func TestWithInferredKeepsPrefixUnitUnquantized(t *testing.T) {
	rule, _ := Lookup("deepseek", "deepseek-chat")
	updated := rule.WithInferred(1024, 0)
	if updated.BlockTokens != 0 {
		t.Fatalf("prefix units are matched whole, got block %d", updated.BlockTokens)
	}
}

// TestLookupPrefersLongestModelMatch checks the specificity rule: a model row
// must beat the family wildcard, and a longer model row must beat a shorter
// one, whatever order the table lists them in.
func TestLookupPrefersLongestModelMatch(t *testing.T) {
	cases := []struct {
		provider, model string
		wantMin         int
	}{
		{"anthropic", "claude-sonnet-5-5", 512},
		{"anthropic", "claude-sonnet-5", 1024},
		{"anthropic", "claude-haiku-4-5-20251001-v1:0", 4096},
		{"anthropic", "claude-opus-4-8", 1024},
		{"anthropic", "claude-opus-4-7", 4096},
		{"anthropic", "claude-3-5-haiku-latest", 2048},
		{"anthropic", "claude-3-haiku-20240307", 2048},
		{"anthropic", "claude-unknown-model", 1024},
	}
	for _, c := range cases {
		rule, found := Lookup(c.provider, c.model)
		if !found {
			t.Fatalf("%s: no rule", c.model)
		}
		if rule.MinCacheTokens != c.wantMin {
			t.Fatalf("%s: min=%d want %d (model pattern %q)", c.model, rule.MinCacheTokens, c.wantMin, rule.Model)
		}
	}
}
