// Package cacherule holds the provider cache rules the reverse-inference and
// repair layers reason about.
//
// Every field is either declared by the provider or left at zero, meaning
// "unknown, infer it from observed usage". Zero is never a guess: a rule that
// silently invents a minimum token count would make the repair layer promise
// hits the provider cannot deliver.
//
// Sources checked 2026-12:
//
//	DeepSeek  api-docs.deepseek.com/guides/kv_cache
//	OpenAI    learn.microsoft.com/azure/ai-foundry/openai/how-to/prompt-caching
//	          (Azure publishes the same rules; platform.openai.com blocks fetch)
//	Anthropic docs.aws.amazon.com/bedrock/latest/userguide/prompt-caching.html
//	          (per-model minimums and TTLs that platform.claude.com hides behind
//	          a region gate)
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

	// ExactHits reports that the provider's cached-token count is the exact
	// cached length, so a divisor pattern across hits is coincidence rather
	// than granularity. Only breakpoint caches round; a documented exception
	// (GPT-5.6 and later) sets this explicitly.
	ExactHits bool

	Notes []string
}

// Rules is the static rule table. It is deliberately small: only values we can
// point at a source for are recorded, and everything else is left to the
// reverse-inference layer.
//
// Model patterns are matched as substrings and the longest match wins, so a
// specific row (claude-sonnet-5-5) beats a family row (claude-sonnet-5) and
// both beat "*".
var Rules = []Rule{
	// --- Anthropic: explicit markers, per-model minimum -------------------
	//
	// "Minimums currently range from 512 to 4,096 tokens per cache checkpoint"
	// and "There is no minimum number of tokens required between cache
	// checkpoints" — the minimum is cumulative over the whole prefix before
	// the marker, and a marker below it still succeeds, it just caches nothing.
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
			"cache_control marks the cacheable prefix; without a marker nothing is cached",
			"the minimum is per model and ranges 512..4096 tokens; 1024 is the family default here",
			"at most 4 checkpoints per request; the 1h TTL is ordered before any 5m entry",
			"the TTL resets on every successful hit; cache_read_input_tokens is the hit, cache_creation_input_tokens the write",
		},
	},
	// Deprecated Haiku generations: still 2048.
	{
		Provider:        "anthropic",
		Family:          FamilyExplicit,
		Model:           "claude-3-haiku",
		MinCacheTokens:  2048,
		MinSource:       SourceDocumented,
		MaxBreakpoints:  4,
		ExplicitMarkers: true,
		TTL:             5 * time.Minute,
		Notes:           []string{"haiku-3 needs twice the prefix of the family default before caching applies"},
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
	// Newer generations: the minimum moved in both directions.
	{
		Provider:        "anthropic",
		Family:          FamilyExplicit,
		Model:           "claude-haiku-4-5",
		MinCacheTokens:  4096,
		MinSource:       SourceDocumented,
		MaxBreakpoints:  4,
		ExplicitMarkers: true,
		TTL:             5 * time.Minute,
		Notes:           []string{"haiku-4-5 needs a 4096-token prefix before a checkpoint caches anything"},
	},
	{
		Provider:        "anthropic",
		Family:          FamilyExplicit,
		Model:           "claude-opus-4-5",
		MinCacheTokens:  4096,
		MinSource:       SourceDocumented,
		MaxBreakpoints:  4,
		ExplicitMarkers: true,
		TTL:             5 * time.Minute,
	},
	{
		Provider:        "anthropic",
		Family:          FamilyExplicit,
		Model:           "claude-opus-4-6",
		MinCacheTokens:  4096,
		MinSource:       SourceDocumented,
		MaxBreakpoints:  4,
		ExplicitMarkers: true,
		TTL:             5 * time.Minute,
	},
	{
		Provider:        "anthropic",
		Family:          FamilyExplicit,
		Model:           "claude-opus-4-7",
		MinCacheTokens:  4096,
		MinSource:       SourceDocumented,
		MaxBreakpoints:  4,
		ExplicitMarkers: true,
		TTL:             5 * time.Minute,
	},
	{
		Provider:        "anthropic",
		Family:          FamilyExplicit,
		Model:           "claude-opus-4-8",
		MinCacheTokens:  1024,
		MinSource:       SourceDocumented,
		MaxBreakpoints:  4,
		ExplicitMarkers: true,
		TTL:             5 * time.Minute,
	},
	{
		Provider:        "anthropic",
		Family:          FamilyExplicit,
		Model:           "claude-sonnet-4-6",
		MinCacheTokens:  1024,
		MinSource:       SourceDocumented,
		MaxBreakpoints:  4,
		ExplicitMarkers: true,
		TTL:             5 * time.Minute,
	},
	{
		Provider:        "anthropic",
		Family:          FamilyExplicit,
		Model:           "claude-sonnet-5",
		MinCacheTokens:  1024,
		MinSource:       SourceDocumented,
		MaxBreakpoints:  4,
		ExplicitMarkers: true,
		TTL:             5 * time.Minute,
	},
	{
		Provider:        "anthropic",
		Family:          FamilyExplicit,
		Model:           "claude-sonnet-5-5",
		MinCacheTokens:  512,
		MinSource:       SourceDocumented,
		MaxBreakpoints:  4,
		ExplicitMarkers: true,
		TTL:             5 * time.Minute,
		Notes:           []string{"the 5.x generation halved the minimum: 512 tokens per checkpoint"},
	},
	{
		Provider:        "anthropic",
		Family:          FamilyExplicit,
		Model:           "claude-opus-5",
		MinCacheTokens:  512,
		MinSource:       SourceDocumented,
		MaxBreakpoints:  4,
		ExplicitMarkers: true,
		TTL:             5 * time.Minute,
	},
	{
		Provider:        "anthropic",
		Family:          FamilyExplicit,
		Model:           "claude-haiku-5-5",
		MinCacheTokens:  512,
		MinSource:       SourceDocumented,
		MaxBreakpoints:  4,
		ExplicitMarkers: true,
		TTL:             5 * time.Minute,
	},

	// --- OpenAI: implicit breakpoints, 128-token rounding only up to 5.5 ---
	{
		Provider:       "openai",
		Family:         FamilyBreakpoint,
		Model:          "*",
		MinCacheTokens: 1024,
		MinSource:      SourceDocumented,
		BlockTokens:    128,
		BlockSource:    SourceDocumented,
		Notes: []string{
			"the first 1024 prompt tokens must be byte-identical; one character difference is a full miss",
			"up to GPT-5.5 the hit count rounds to 128-token increments above the first 1024",
			"in_memory retention typically clears 5-10 min after last use and always within an hour; prompt_cache_retention=24h opts into the longer window",
			"prompt_cache_key routes to a cache partition but does not guarantee a hit",
		},
	},
	{
		Provider:       "openai",
		Family:         FamilyBreakpoint,
		Model:          "gpt-5.6",
		MinCacheTokens: 1024,
		MinSource:      SourceDocumented,
		// No BlockTokens: "this rounding doesn't apply to GPT-5.6 models and
		// later". Quantizing an estimate to 128 would understate a hit the
		// provider reports exactly.
		ExactHits: true,
		Notes: []string{
			"5.6+ reports exact cached tokens, so there is no 128-token rounding to model",
			"5.6+ also reports cache writes (cache_write_tokens) next to cache reads",
			"prompt_cache_key is no longer required for routing from 5.6 on",
		},
	},
	{
		Provider:       "openai",
		Family:         FamilyBreakpoint,
		Model:          "gpt-6",
		MinCacheTokens: 1024,
		MinSource:      SourceDocumented,
		ExactHits:      true,
		Notes:          []string{"the 6.x family keeps the 1024-token minimum and exact hit reporting"},
	},

	// --- xAI: prefix cache with conversation affinity ----------------------
	{
		Provider: "xai",
		Family:   FamilyBreakpoint,
		Model:    "*",
		Notes: []string{
			"prefix cache with conversation affinity; the block size is not published",
			"x-grok-conv-id and prompt_cache_key are equivalent, body wins",
			"docs.x.ai was unreachable from this deployment, so nothing here is marked documented",
		},
	},

	// --- DeepSeek: whole prefix units, no published minimum ---------------
	{
		Provider: "deepseek",
		Family:   FamilyPrefixUnit,
		Model:    "*",
		// DeepSeek publishes neither a minimum cacheable length nor a block
		// size; both have to come from observation. Declaring a number here
		// would gate predictions on a rule the provider never stated.
		Notes: []string{
			"a request hits only when it fully contains a persisted prefix unit; units are matched whole",
			"units are persisted at request-end, output-end, common-prefix detection, and fixed token intervals",
			"minimum length and granularity are unpublished; use the inferred bounds",
			"retention is best-effort: seconds to build, cleared hours to days after last use (not a 300s TTL)",
		},
	},
}

// Lookup returns the most specific rule for a provider/model pair. The second
// result is false when no rule exists, in which case callers must rely on
// inference only.
//
// The longest matching model pattern wins, so adding a row can never silently
// shadow a more specific one listed after it.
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
	matched := -1
	for _, rule := range Rules {
		if rule.Provider != provider {
			continue
		}
		if rule.Model != "*" && !strings.Contains(model, rule.Model) {
			continue
		}
		score := len(rule.Model)
		if rule.Model == "*" {
			score = 0
		}
		if score > matched {
			best = rule
			matched = score
		}
	}
	if best.Family != FamilyBreakpoint {
		// An explicit marker stores exactly the marked prefix and a prefix
		// unit is stored whole: neither has a block to round to.
		best.ExactHits = true
	}
	return best, matched >= 0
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
//
// A prefix-unit cache has no block granularity to override: a hit there is a
// whole unit of arbitrary length, so an inferred "block" is only ever a
// divisor coincidence and must not narrow the provider's rule.
func (r Rule) WithInferred(blockTokens, minCacheTokens int) Rule {
	if r.ExactHits || r.Family == FamilyPrefixUnit {
		blockTokens = 0
	}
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
