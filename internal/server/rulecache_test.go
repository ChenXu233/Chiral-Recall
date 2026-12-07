package server

import (
	"testing"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/cacherule"
)

// TestRuleCacheFallsBackToDocumentedRule checks the cache never blocks the hot
// path and never invents a rule when storage is unavailable.
func TestRuleCacheFallsBackToDocumentedRule(t *testing.T) {
	cache := newRuleCache(time.Minute)
	rule := cache.effective(nil, nil, "anthropic", "claude-sonnet-4-5", time.Now())
	if rule.Family != cacherule.FamilyExplicit {
		t.Fatalf("expected the documented family, got %q", rule.Family)
	}
	if rule.MinCacheTokens != 1024 {
		t.Fatalf("expected the documented minimum, got %d", rule.MinCacheTokens)
	}
}

// TestRuleCacheServesStaleWithinTTL checks the cache actually caches: a second
// call within the TTL returns without recomputing.
func TestRuleCacheServesStaleWithinTTL(t *testing.T) {
	cache := newRuleCache(time.Minute)
	now := time.Now()
	cache.mu.Lock()
	cache.entries[ruleKey("openai", "gpt-5.6")] = ruleEntry{
		rule:        cacherule.Rule{Provider: "openai", Family: cacherule.FamilyBreakpoint, BlockTokens: 128, BlockSource: cacherule.SourceInferred},
		refreshedAt: now,
	}
	cache.mu.Unlock()

	rule := cache.effective(nil, nil, "openai", "gpt-5.6", now.Add(30*time.Second))
	if rule.BlockTokens != 128 || rule.BlockSource != cacherule.SourceInferred {
		t.Fatalf("expected the cached inferred rule, got %+v", rule)
	}

	// Past the TTL the entry is recomputed; with no storage that is the
	// documented rule again, which proves the stale value was dropped.
	fresh := cache.effective(nil, nil, "openai", "gpt-5.6", now.Add(2*time.Minute))
	if fresh.BlockSource == cacherule.SourceInferred {
		t.Fatalf("an expired entry must not be served, got %+v", fresh)
	}
}
