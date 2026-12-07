package cacherule

import "testing"

func TestLookupPrecedence(t *testing.T) {
	cases := []struct {
		provider, model string
		wantMin         int
		wantFound       bool
	}{
		{"anthropic", "claude-3-haiku-20240307", 2048, true},
		{"anthropic", "claude-sonnet-4-5", 1024, true},
		{"Anthropic", "Claude-3-5-Haiku", 2048, true},
		{"deepseek", "deepseek-chat", 64, true},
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
	rule, _ := Lookup("openai", "gpt-5.6")
	updated := rule.WithInferred(64, 0)
	if updated.BlockTokens != 64 || updated.BlockSource != SourceInferred {
		t.Fatalf("inferred block must win: %+v", updated)
	}
	if updated.MinCacheTokens != rule.MinCacheTokens || updated.MinSource != rule.MinSource {
		t.Fatal("a zero inference must not overwrite a documented minimum")
	}
}
