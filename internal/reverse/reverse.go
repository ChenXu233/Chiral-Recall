// Package reverse infers a provider's cache partition rules from the usage the
// provider itself reported. It never guesses: every number is a bound that the
// observed samples prove, and the evidence travels with the number.
//
// The three facts worth recovering:
//
//	block      largest stride that divides every observed cached-token count
//	min tokens smallest cached prefix ever observed (an upper bound)
//	ttl        the gap at which a stable prefix still hit vs. stopped hitting
//
// A rule learned here can override the documented rule, because documentation
// describes the provider in general while these samples describe the model in
// front of this proxy.
package reverse

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/cacherule"
)

// Observation is one completed turn as the provider accounted for it.
type Observation struct {
	TurnNumber   int
	Prompt       []byte    // canonical prompt text, in cache order
	PromptTokens int       // usage prompt/input tokens (including cached)
	CachedTokens int       // usage cache-hit tokens
	WriteTokens  int       // usage cache-write tokens (Anthropic)
	At           time.Time // response time
}

// Inference is what the samples prove about the cache partition.
type Inference struct {
	Provider string           `json:"provider"`
	Model    string           `json:"model"`
	Family   cacherule.Family `json:"family"`

	Samples    int `json:"samples"`
	HitSamples int `json:"hit_samples"`

	// ExactHits means the provider reports the exact cached length, so a
	// divisor pattern across hits is coincidence and no block can be inferred.
	// Anthropic (explicit marker) and DeepSeek (whole prefix unit) both report
	// exact counts; only OpenAI's rounding up to GPT-5.5 makes divisors mean
	// granularity.
	ExactHits bool `json:"exact_hits,omitempty"`

	// BlockUpperTokens is the coarsest stride that divides every observed hit.
	// A provider's real block always divides every reported hit, so this is an
	// upper bound; BlockDivisors lists the candidates it cannot rule out.
	BlockUpperTokens int              `json:"block_upper_tokens,omitempty"`
	BlockDivisors    []int            `json:"block_divisors,omitempty"`
	BlockSource      cacherule.Source `json:"block_source,omitempty"`

	// MinCacheTokensUpper is the smallest cached prefix observed: a cache
	// never returns fewer tokens than its minimum, so the real minimum is at
	// most this.
	MinCacheTokensUpper int `json:"min_cache_tokens_upper,omitempty"`
	// MinCacheTokensLower is the largest stable prefix that was not cached:
	// the real minimum is above it.
	MinCacheTokensLower int `json:"min_cache_tokens_lower,omitempty"`

	// TTLRange is the retention window the samples bracket. A hit at gap G
	// proves TTL >= G; a miss on a stable prefix at gap G proves TTL < G.
	TTLLower  time.Duration `json:"ttl_lower_seconds,omitempty"`
	TTLUpper  time.Duration `json:"ttl_upper_seconds,omitempty"`
	TTLReason string        `json:"ttl_reason,omitempty"`

	// StablePrefixBytes is the byte prefix every later prompt repeated exactly.
	// It is measured, not estimated.
	StablePrefixBytes int `json:"stable_prefix_bytes,omitempty"`
	// BoundaryTokens is the proportional estimate of where the cached prefix
	// ended in the newest sample.
	BoundaryTokens int `json:"boundary_tokens,omitempty"`

	// TokensPerByte is the local tokenization rate, used to convert byte
	// offsets into token estimates. Zero means "no sample to derive it".
	TokensPerByte float64 `json:"tokens_per_byte,omitempty"`

	Confidence string   `json:"confidence"`
	Evidence   []string `json:"evidence,omitempty"`
	Warnings   []string `json:"warnings,omitempty"`
}

// MarshalJSON writes the retention bounds as whole seconds. A bare
// time.Duration marshals as nanoseconds, so a 2-minute lower bound would reach
// the UI as ttl_lower_seconds=120000000000 and read as "33333h".
func (i Inference) MarshalJSON() ([]byte, error) {
	// The embedded alias carries every field; the two named here are shallower
	// and therefore win over the alias' own (nanosecond) copies.
	type plain Inference
	return json.Marshal(struct {
		plain
		TTLLower int64 `json:"ttl_lower_seconds,omitempty"`
		TTLUpper int64 `json:"ttl_upper_seconds,omitempty"`
	}{
		plain:    plain(i),
		TTLLower: int64(i.TTLLower / time.Second),
		TTLUpper: int64(i.TTLUpper / time.Second),
	})
}

// blockCandidates lists the strides providers are known to use. The largest
// candidate that divides every hit is the block size, because the real block
// always divides every reported hit.
var blockCandidates = []int{1024, 512, 256, 128, 64, 32, 16}

// Infer computes the inference from ordered observations (oldest first).
func Infer(provider, model string, observations []Observation) Inference {
	family := cacherule.FamilyUnknown
	exactHits := false
	if rule, ok := cacherule.Lookup(provider, model); ok {
		family = rule.Family
		exactHits = rule.ExactHits
	}
	inference := Inference{
		Provider:   provider,
		Model:      model,
		Family:     family,
		ExactHits:  exactHits,
		Samples:    len(observations),
		Confidence: "none",
	}
	if len(observations) == 0 {
		inference.Warnings = append(inference.Warnings, "no turn with usage yet")
		return inference
	}

	var hits []int
	for _, obs := range observations {
		if obs.CachedTokens > 0 {
			hits = append(hits, obs.CachedTokens)
			if obs.CachedTokens < inference.MinCacheTokensUpper || inference.MinCacheTokensUpper == 0 {
				inference.MinCacheTokensUpper = obs.CachedTokens
			}
			if obs.PromptTokens > 0 && len(obs.Prompt) > 0 {
				rate := float64(obs.PromptTokens) / float64(len(obs.Prompt))
				if inference.TokensPerByte == 0 || rate > inference.TokensPerByte {
					inference.TokensPerByte = rate
				}
			}
		}
	}
	inference.HitSamples = len(hits)

	if exactHits && len(hits) > 0 {
		// The provider gave us exact lengths, so every "block" a divisor scan
		// would find is arithmetic on arbitrary numbers, not granularity.
		inference.Evidence = append(inference.Evidence, fmt.Sprintf(
			"%s reports exact cached lengths, so the observed hits (%s) say nothing about a block size",
			describeFamily(family), joinInts(hits)))
	} else if len(hits) >= 2 {
		divisors := commonDivisors(hits)
		inference.BlockDivisors = divisors
		if len(divisors) > 0 {
			inference.BlockUpperTokens = divisors[0]
			inference.BlockSource = cacherule.SourceInferred
			inference.Evidence = append(inference.Evidence, fmt.Sprintf(
				"every observed hit (%s) is a multiple of %s tokens", joinInts(hits), joinInts(divisors)))
			if len(divisors) > 1 {
				inference.Warnings = append(inference.Warnings, fmt.Sprintf(
					"the samples cannot separate a %d-token block from %s; more hits (or a hit that is not a multiple of the larger candidates) will narrow it",
					divisors[0], joinInts(divisors[1:])))
			}
		} else {
			inference.Warnings = append(inference.Warnings, fmt.Sprintf(
				"observed hits (%s) share no known block size; the provider is probably reporting a non-block granularity",
				joinInts(hits)))
		}
	} else if len(hits) == 1 {
		inference.Warnings = append(inference.Warnings,
			"only one hit observed; the block size needs at least two to be pinned down")
	}

	// The stable prefix is the byte prefix every observation repeats exactly:
	// it is measured from the bytes, so it cannot claim more than the requests
	// actually share.
	if common := commonPrefixOfAll(observations); common > 0 {
		inference.StablePrefixBytes = common
		inference.Evidence = append(inference.Evidence,
			fmt.Sprintf("all %d observations share a %d-byte byte-exact prefix", len(observations), common))
	}

	// Walk consecutive turns separately: an append-only pair isolates duration
	// and length from content changes, which is the only way a miss becomes
	// evidence about TTL or about the minimum cacheable length.
	for i := 1; i < len(observations); i++ {
		prev, curr := observations[i-1], observations[i]
		if len(prev.Prompt) == 0 || len(curr.Prompt) == 0 {
			continue
		}
		if !hasPrefix(curr.Prompt, prev.Prompt) {
			continue
		}
		gap := curr.At.Sub(prev.At)
		if gap <= 0 {
			continue
		}
		switch {
		case curr.CachedTokens > 0:
			if gap > inference.TTLLower {
				inference.TTLLower = gap
			}
		case prev.PromptTokens > 0:
			if inference.TTLUpper == 0 || gap < inference.TTLUpper {
				inference.TTLUpper = gap
				inference.TTLReason = fmt.Sprintf(
					"turn %d repeated turn %d's prefix exactly and still missed after %s",
					curr.TurnNumber, prev.TurnNumber, gap.Round(time.Second))
			}
			if prev.PromptTokens > inference.MinCacheTokensLower {
				inference.MinCacheTokensLower = prev.PromptTokens
			}
		}
	}
	if inference.TTLLower > 0 {
		inference.Evidence = append(inference.Evidence,
			fmt.Sprintf("a stable prefix still hit after %s", inference.TTLLower.Round(time.Second)))
	}
	if inference.TTLUpper > 0 && inference.TTLLower > 0 && inference.TTLUpper <= inference.TTLLower {
		inference.Warnings = append(inference.Warnings,
			"the retention bounds contradict each other: the provider is dropping prefixes it should still hold (routing, eviction, or best-effort cache)")
		inference.TTLUpper = 0
	}

	if last := newestWithUsage(observations); last != nil && last.PromptTokens > 0 && last.CachedTokens > 0 && len(last.Prompt) > 0 {
		inference.BoundaryTokens = last.CachedTokens
	}

	switch {
	case len(hits) == 0:
		inference.Confidence = "none"
		inference.Warnings = append(inference.Warnings,
			"no cache hit recorded yet; block size and minimum length cannot be inferred")
	case len(hits) < 3:
		inference.Confidence = "low"
	case inference.ExactHits || (inference.BlockUpperTokens > 0 && len(inference.BlockDivisors) == 1):
		// Exact reporting needs no pinned block; a rounding provider does.
		inference.Confidence = "medium"
	default:
		inference.Confidence = "low"
	}
	if inference.Confidence == "medium" && inference.MinCacheTokensUpper > 0 && inference.TTLLower > 0 {
		inference.Confidence = "high"
	}
	return inference
}

// describeFamily names the family for evidence text.
func describeFamily(family cacherule.Family) string {
	switch family {
	case cacherule.FamilyExplicit:
		return "an explicit-marker cache"
	case cacherule.FamilyPrefixUnit:
		return "a whole-prefix-unit cache"
	case cacherule.FamilyBreakpoint:
		return "a breakpoint cache"
	}
	return "the provider"
}

// EffectiveRule merges the static rule with what the samples proved. Inferred
// values win; documentation fills the gaps that observation has not covered.
func EffectiveRule(rule cacherule.Rule, inference Inference) cacherule.Rule {
	return rule.WithInferred(inference.BlockUpperTokens, 0)
}

func newestWithUsage(observations []Observation) *Observation {
	for i := len(observations) - 1; i >= 0; i-- {
		if observations[i].PromptTokens > 0 {
			return &observations[i]
		}
	}
	return nil
}

// commonDivisors returns every known stride that divides all values, coarsest
// first. Empty means "no known block size divides the hits": an unknown
// granularity, which is reported as such instead of being guessed.
func commonDivisors(values []int) []int {
	var out []int
	for _, candidate := range blockCandidates {
		all := true
		for _, value := range values {
			if value <= 0 || value%candidate != 0 {
				all = false
				break
			}
		}
		if all {
			out = append(out, candidate)
		}
	}
	return out
}

// commonPrefixOfAll returns the length of the byte prefix shared by every
// observation that carries a prompt.
func commonPrefixOfAll(observations []Observation) int {
	var current []byte
	for _, obs := range observations {
		if len(obs.Prompt) == 0 {
			continue
		}
		if current == nil {
			current = obs.Prompt
			continue
		}
		limit := len(current)
		if len(obs.Prompt) < limit {
			limit = len(obs.Prompt)
		}
		i := 0
		for i < limit && current[i] == obs.Prompt[i] {
			i++
		}
		current = current[:i]
		if i == 0 {
			return 0
		}
	}
	return len(current)
}

func hasPrefix(full, prefix []byte) bool {
	if len(prefix) > len(full) {
		return false
	}
	for i := range prefix {
		if full[i] != prefix[i] {
			return false
		}
	}
	return true
}

func joinInts(values []int) string {
	out := ""
	for i, value := range values {
		if i > 0 {
			out += ", "
		}
		out += fmt.Sprintf("%d", value)
	}
	return out
}

// Merge combines per-session inferences into one deployment-wide statement.
// Bounds tighten, they never widen: a block size must divide every hit seen
// anywhere, a retention lower bound is the largest gap any session survived,
// and an upper bound is the smallest gap any session failed to survive.
func Merge(provider, model string, parts []Inference) Inference {
	merged := Inference{Provider: provider, Model: model, Confidence: "none"}
	var blockIntersection []int
	blockConstrained := false

	for _, part := range parts {
		if part.Samples > 0 {
			merged.Samples += part.Samples
		}
		merged.HitSamples += part.HitSamples
		if part.HitSamples > 0 {
			if merged.MinCacheTokensUpper == 0 || (part.MinCacheTokensUpper > 0 && part.MinCacheTokensUpper < merged.MinCacheTokensUpper) {
				merged.MinCacheTokensUpper = part.MinCacheTokensUpper
			}
			if part.TokensPerByte > merged.TokensPerByte {
				merged.TokensPerByte = part.TokensPerByte
			}
		}
		if part.MinCacheTokensLower > merged.MinCacheTokensLower {
			merged.MinCacheTokensLower = part.MinCacheTokensLower
		}
		if part.TTLLower > merged.TTLLower {
			merged.TTLLower = part.TTLLower
		}
		if part.TTLUpper > 0 && (merged.TTLUpper == 0 || part.TTLUpper < merged.TTLUpper) {
			merged.TTLUpper = part.TTLUpper
			merged.TTLReason = part.TTLReason
		}
		if part.ExactHits {
			// One exact-reporting session is enough: the whole deployment's
			// divisor pattern carries no information about granularity.
			merged.ExactHits = true
		}
		if part.HitSamples > 0 && !part.ExactHits {
			// A session with hits but no divisor constrains the block to
			// nothing, and merging must not forget that.
			blockIntersection = intersect(blockIntersection, part.BlockDivisors)
			blockConstrained = true
		}
		if merged.Family == "" || merged.Family == cacherule.FamilyUnknown {
			merged.Family = part.Family
		}
	}

	merged.BlockDivisors = blockIntersection
	if merged.ExactHits {
		merged.Evidence = append(merged.Evidence,
			"the provider reports exact cached lengths; no block size is inferred across sessions")
	}
	if !merged.ExactHits && blockConstrained && len(blockIntersection) == 0 {
		merged.Warnings = append(merged.Warnings,
			"some observed hits share no known block size, so the deployment-wide block stays unknown")
	}
	if len(blockIntersection) > 0 {
		merged.BlockUpperTokens = blockIntersection[0]
		merged.BlockSource = cacherule.SourceInferred
		merged.Evidence = append(merged.Evidence, fmt.Sprintf(
			"every hit across %d sessions is a multiple of %s tokens",
			len(parts), joinInts(blockIntersection)))
	}
	if merged.TTLLower > 0 {
		merged.Evidence = append(merged.Evidence, fmt.Sprintf(
			"the longest gap that still hit is %s", merged.TTLLower.Round(time.Second)))
	}
	if merged.TTLUpper > 0 {
		merged.Evidence = append(merged.Evidence, fmt.Sprintf(
			"the shortest gap that missed a stable prefix is %s", merged.TTLUpper.Round(time.Second)))
	}
	if merged.TTLLower > 0 && merged.TTLUpper > 0 && merged.TTLUpper <= merged.TTLLower {
		merged.Warnings = append(merged.Warnings,
			"the retention bounds contradict: prefixes are being dropped before the proven lower bound, so retention is not a fixed TTL")
		merged.TTLUpper = 0
	}
	if merged.MinCacheTokensUpper > 0 && merged.MinCacheTokensLower >= merged.MinCacheTokensUpper {
		merged.Warnings = append(merged.Warnings,
			"the minimum-length bounds contradict: a longer prefix missed while a shorter one hit, so length is not the only gate")
		merged.MinCacheTokensLower = 0
	}

	switch {
	case merged.HitSamples == 0:
		merged.Confidence = "none"
		merged.Warnings = append(merged.Warnings,
			"no cache hit recorded yet; run real traffic before trusting any of these numbers")
	case merged.HitSamples < 3:
		merged.Confidence = "low"
	case !merged.ExactHits && len(merged.BlockDivisors) != 1:
		// An ambiguous block matters only for a provider that rounds to one.
		merged.Confidence = "low"
	default:
		merged.Confidence = "medium"
		if merged.MinCacheTokensUpper > 0 && merged.TTLLower > 0 {
			merged.Confidence = "high"
		}
	}
	return merged
}

// intersect keeps the values present in both lists. An empty current list
// means "nothing constrained yet", so it takes next verbatim.
func intersect(current, next []int) []int {
	if len(current) == 0 {
		return append([]int(nil), next...)
	}
	var out []int
	for _, candidate := range current {
		for _, other := range next {
			if candidate == other {
				out = append(out, candidate)
				break
			}
		}
	}
	return out
}
