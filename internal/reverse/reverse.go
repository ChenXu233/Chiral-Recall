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

	// BlockTokens is the largest stride dividing every observed hit count.
	BlockTokens int              `json:"block_tokens,omitempty"`
	BlockSource cacherule.Source `json:"block_source,omitempty"`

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

// blockCandidates lists the strides providers are known to use. The largest
// candidate that divides every hit is the block size, because the real block
// always divides every reported hit.
var blockCandidates = []int{1024, 512, 256, 128, 64, 32, 16}

// Infer computes the inference from ordered observations (oldest first).
func Infer(provider, model string, observations []Observation) Inference {
	family := cacherule.FamilyUnknown
	if rule, ok := cacherule.Lookup(provider, model); ok {
		family = rule.Family
	}
	inference := Inference{
		Provider:   provider,
		Model:      model,
		Family:     family,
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

	if len(hits) >= 2 {
		if block := largestCommonDivisor(hits); block > 0 {
			inference.BlockTokens = block
			inference.BlockSource = cacherule.SourceInferred
			inference.Evidence = append(inference.Evidence,
				fmt.Sprintf("every observed hit (%s) is a multiple of %d tokens", joinInts(hits), block))
		}
	} else if len(hits) == 1 {
		inference.Warnings = append(inference.Warnings,
			"only one hit observed; the block size needs at least two to be pinned down")
	}

	// Walk consecutive turns: an append-only pair isolates duration and length
	// from content changes, which is the only way a miss becomes evidence.
	stable := 0
	for i := 1; i < len(observations); i++ {
		prev, curr := observations[i-1], observations[i]
		if len(prev.Prompt) == 0 || len(curr.Prompt) == 0 {
			continue
		}
		if !hasPrefix(curr.Prompt, prev.Prompt) {
			continue
		}
		stable = len(prev.Prompt)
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
	if stable > 0 {
		inference.StablePrefixBytes = stable
		inference.Evidence = append(inference.Evidence,
			fmt.Sprintf("the longest byte-exact repeated prefix is %d bytes", stable))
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
	case len(hits) < 3 || inference.BlockTokens == 0:
		inference.Confidence = "low"
	case inference.BlockTokens > 0 && len(hits) >= 3:
		inference.Confidence = "medium"
	}
	if inference.Confidence == "medium" && inference.MinCacheTokensUpper > 0 && inference.TTLLower > 0 {
		inference.Confidence = "high"
	}
	return inference
}

// EffectiveRule merges the static rule with what the samples proved. Inferred
// values win; documentation fills the gaps that observation has not covered.
func EffectiveRule(rule cacherule.Rule, inference Inference) cacherule.Rule {
	return rule.WithInferred(inference.BlockTokens, 0)
}

func newestWithUsage(observations []Observation) *Observation {
	for i := len(observations) - 1; i >= 0; i-- {
		if observations[i].PromptTokens > 0 {
			return &observations[i]
		}
	}
	return nil
}

// largestCommonDivisor returns the largest known stride dividing every value.
// Zero when no candidate divides them all: an unknown block size, not a guess.
func largestCommonDivisor(values []int) int {
	for _, candidate := range blockCandidates {
		all := true
		for _, value := range values {
			if value <= 0 || value%candidate != 0 {
				all = false
				break
			}
		}
		if all {
			return candidate
		}
	}
	return 0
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
