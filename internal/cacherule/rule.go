// Package cacherule holds the provider cache rules the reverse-inference and
// repair layers reason about.
//
// Every field is either declared by the provider or left at zero, meaning
// "unknown, infer it from observed usage". Zero is never a guess: a rule that
// silently invents a minimum token count would make the repair layer promise
// hits the provider cannot deliver.
package cacherule

import (
	"strings"
	"time"
)

// Family is the shape of a provider's cache partition.
type Family string

const (
	// FamilyPrefixUnit: the provider persists whole prefix units and a request
	// only hits when it contains one completely (DeepSeek).
	FamilyPrefixUnit Family = "prefix_unit"
	// FamilyBreakpoint: an implicit or explicit boundary separates cacheable
	// prefix from the uncached tail (OpenAI, xAI).
	FamilyBreakpoint Family = "breakpoint"
	// FamilyExplicit: the client marks the cacheable prefix itself with
	// cache_control (Anthropic).
	FamilyExplicit Family = "explicit"
	// FamilyUnknown: no rule recorded; everything must be inferred.
	FamilyUnknown Family = "unknown"
)

// Source records where a number came from, so the UI can distinguish a
// provider-declared value from a value learned from this deployment's data.
type Source string

const (
	SourceDeclared   Source = "declared"   // stated in provider docs
	SourceDocumented Source = "documented" // stated in docs but version dependent
	SourceInferred   Source = "inferred"   // learned from observed usage
	SourceUnknown    Source = "unknown"
)

// Rule describes one provider/model cache partition.
type Rule struct {
	Provider string
	Family   Family
	Model    string

	// MinCacheTokens is the smallest prefix the provider will cache. 0 means
	// unknown.
	MinCacheTokens int
	MinSource      Source

	// BlockTokens is the granularity of the cached prefix. 0 means the
	// provider caches an exact prefix (Anthropic) or the value is unknown.
	BlockTokens int
	BlockSource Source

	// MaxBreakpoints is the number of breakpoints a request may carry. 0 means
	// the provider has no explicit breakpoint concept.
	MaxBreakpoints int
	// ExplicitMarkers reports whether the request must carry cache_control for
	// the prefix to be cached at all.
	ExplicitMarkers bool
	// TTL is the provider-declared retention. 0 means unknown / automatic.
	TTL time.Duration

	Notes []string
}

// Rules is the static rule table. It is deliberately small: only values we can
// point at a source for are recorded, and everything else is left to the
// reverse-inference layer.
var Rules = []Rule{
	{
		Provider:        "anthropic",
		Family:          FamilyExplicit,
		Model:           "*",
		MinCacheTokens:  1024,
		MinSource:       SourceDocumented,
		MaxBreakpoints:  4,
		ExplicitMarkers: true,
		TTL:             5 * time.Minute,
		Notes: []string{
			"cache_control marks the cacheable prefix; without it nothing is cached",
			"at most 4 breakpoints per request; the 1h TTL costs more on write",
			"cache_read_input_tokens is the hit, cache_creation_input_tokens the write",
		},
	},
	{
		Provider:        "anthropic",
		Family:          FamilyExplicit,
		Model:           "claude-3-haiku",
		MinCacheTokens:  2048,
		MinSource:       SourceDocumented,
		MaxBreakpoints:  4,
		ExplicitMarkers: true,
		TTL:             5 * time.Minute,
		Notes:           []string{"haiku-class models need a longer prefix before caching applies"},
	},
	{
		Provider:        "anthropic",
		Family:          FamilyExplicit,
		Model:           "claude-3-5-haiku",
		MinCacheTokens:  2048,
		MinSource:       SourceDocumented,
		MaxBreakpoints:  4,
		ExplicitMarkers: true,
		TTL:             5 * time.Minute,
	},
	{
		Provider:       "openai",
		Family:         FamilyBreakpoint,
		Model:          "*",
		MinCacheTokens: 1024,
		MinSource:      SourceDocumented,
		BlockTokens:    128,
		BlockSource:    SourceDocumented,
		Notes: []string{
			"implicit breakpoints; the cached prefix is the longest matching one",
			"prompt_cache_key routes to a cache partition but does not guarantee a hit",
		},
	},
	{
		Provider: "xai",
		Family:   FamilyBreakpoint,
		Model:    "*",
		Notes: []string{
			"prefix cache with conversation affinity; the block size is not published",
			"x-grok-conv-id and prompt_cache_key are equivalent, body wins",
		},
	},
	{
		Provider: "deepseek",
		Family:   FamilyPrefixUnit,
		Model:    "*",
		// DeepSeek publishes neither a minimum cacheable length nor a block
		// size; both have to come from observation. Declaring a number here
		// would gate predictions on a rule the provider never stated.
		Notes: []string{
			"cache prefix units are matched whole, not as an arbitrary LCP",
			"minimum length and granularity are unpublished; use the inferred bounds",
		},
	},
}

// Lookup returns the most specific rule for a provider/model pair. The second
// result is false when no rule exists, in which case callers must rely on
// inference only.
//
// The model name outranks the adapter name: a DeepSeek request arrives through
// the OpenAI-compatible path, so the adapter says "openai" while the cache
// behaves like DeepSeek. Getting this backwards would apply breakpoint rules to
// a prefix-unit cache.
func Lookup(provider, model string) (Rule, bool) {
	provider = canonicalProvider(provider, model)
	model = strings.ToLower(strings.TrimSpace(model))
	if provider == "" {
		return Rule{}, false
	}
	best := Rule{}
	found := false
	for _, rule := range Rules {
		if rule.Provider != provider {
			continue
		}
		if rule.Model != "*" && !strings.Contains(model, rule.Model) {
			continue
		}
		if !found || rule.Model != "*" {
			best = rule
			found = true
			if rule.Model != "*" {
				break
			}
		}
	}
	return best, found
}

// canonicalProvider resolves which cache family a request belongs to, using
// the model name first because adapters are generic and models are not.
func canonicalProvider(provider, model string) string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	model = strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.Contains(model, "deepseek"):
		return "deepseek"
	case strings.Contains(model, "grok"):
		return "xai"
	case strings.Contains(model, "claude"):
		return "anthropic"
	case strings.Contains(model, "gpt"), strings.Contains(model, "chatgpt"),
		strings.HasPrefix(model, "o1"), strings.HasPrefix(model, "o3"), strings.HasPrefix(model, "o4"):
		return "openai"
	}
	return provider
}

// WithInferred returns a copy of the rule with values the deployment actually
// observed. Inferred numbers win over documentation because the docs describe
// the provider in general, not the model in front of this proxy.
func (r Rule) WithInferred(blockTokens, minCacheTokens int) Rule {
	if blockTokens > 0 {
		r.BlockTokens = blockTokens
		r.BlockSource = SourceInferred
	}
	if minCacheTokens > 0 {
		r.MinCacheTokens = minCacheTokens
		r.MinSource = SourceInferred
	}
	return r
}
