package reverse

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func observation(turn, promptTokens, cached int, prompt string, at time.Time) Observation {
	return Observation{
		TurnNumber:   turn,
		Prompt:       []byte(prompt),
		PromptTokens: promptTokens,
		CachedTokens: cached,
		At:           at,
	}
}

// TestInferBlockFromHits pins the block size to the largest stride dividing
// every observed hit. gpt-5.5 rounds hits to 128-token increments above the
// 1024-token minimum, so 1024 and 2048 are a multiple of 1024 — the coarsest
// candidate that survives.
func TestInferBlockFromHits(t *testing.T) {
	now := time.Now()
	base := strings.Repeat("x", 4000)
	inference := Infer("openai", "gpt-5.5", []Observation{
		observation(1, 3000, 0, base, now),
		observation(2, 3500, 1024, base+"a", now.Add(time.Second)),
		observation(3, 4200, 2048, base+"ab", now.Add(2*time.Second)),
	})
	if inference.BlockUpperTokens != 1024 {
		t.Fatalf("expected the coarsest divisor 1024, got %d (%+v)", inference.BlockUpperTokens, inference)
	}
	if inference.BlockSource != "inferred" {
		t.Fatalf("block must be marked inferred, got %q", inference.BlockSource)
	}
	if inference.MinCacheTokensUpper != 1024 {
		t.Fatalf("expected smallest hit 1024, got %d", inference.MinCacheTokensUpper)
	}
}

// TestInferNoBlockWhenCountsAreExact checks that a provider which reports exact
// cached lengths never has a block invented for it: GPT-5.6 dropped the
// 128-token rounding, so dividing its hits would be numerology.
func TestInferNoBlockWhenCountsAreExact(t *testing.T) {
	now := time.Now()
	base := strings.Repeat("x", 6000)
	inference := Infer("openai", "gpt-5.6", []Observation{
		observation(1, 3000, 0, base, now),
		observation(2, 3500, 1024, base+"a", now.Add(time.Second)),
		observation(3, 4200, 2048, base+"ab", now.Add(2*time.Second)),
	})
	if !inference.ExactHits {
		t.Fatal("gpt-5.6 reports exact hits, so the inference must say so")
	}
	if inference.BlockUpperTokens != 0 || len(inference.BlockDivisors) != 0 {
		t.Fatalf("exact hit counts must not yield a block, got %+v", inference.BlockDivisors)
	}
}

// TestInferRefusesToInventBlock checks the honest failure: hit counts that no
// known stride divides must yield no block, not a nearby guess.
func TestInferRefusesToInventBlock(t *testing.T) {
	now := time.Now()
	base := strings.Repeat("x", 4000)
	inference := Infer("openai", "m", []Observation{
		observation(1, 3000, 1001, base, now),
		observation(2, 3500, 1002, base+"a", now.Add(time.Second)),
	})
	if inference.BlockUpperTokens != 0 || len(inference.BlockDivisors) != 0 {
		t.Fatalf("expected no block, got %+v", inference.BlockDivisors)
	}
	if inference.Confidence == "high" {
		t.Fatalf("confidence must stay low without a block, got %q", inference.Confidence)
	}
}

// TestInferTTLBounds checks that a hit and a later miss on the same stable
// prefix bracket the retention window.
func TestInferTTLBounds(t *testing.T) {
	start := time.Now()
	base := strings.Repeat("y", 6000)
	inference := Infer("anthropic", "claude-sonnet", []Observation{
		observation(1, 2000, 0, base, start),
		observation(2, 2400, 1800, base+"1", start.Add(2*time.Minute)),
		observation(3, 2800, 0, base+"12", start.Add(90*time.Minute)),
	})
	if inference.TTLLower != 2*time.Minute {
		t.Fatalf("expected a 2m lower bound, got %s", inference.TTLLower)
	}
	if inference.TTLUpper != 88*time.Minute {
		t.Fatalf("expected an 88m upper bound, got %s (%s)", inference.TTLUpper, inference.TTLReason)
	}
	if inference.TTLReason == "" {
		t.Fatal("an upper bound must explain which pair produced it")
	}
}

// TestInferStablePrefixIsMeasured checks that the stable prefix comes from the
// actual bytes repeated across turns, not from a token estimate.
func TestInferStablePrefixIsMeasured(t *testing.T) {
	now := time.Now()
	head := strings.Repeat("h", 1000)
	inference := Infer("openai", "m", []Observation{
		observation(1, 1000, 0, head+"one", now),
		observation(2, 1000, 512, head+"two", now.Add(time.Second)),
	})
	if inference.StablePrefixBytes != len(head) {
		t.Fatalf("expected %d stable bytes, got %d", len(head), inference.StablePrefixBytes)
	}
	if inference.TokensPerByte <= 0 {
		t.Fatal("a hit sample must yield a tokenization rate")
	}
}

func TestInferWithoutSamples(t *testing.T) {
	inference := Infer("openai", "m", nil)
	if inference.Confidence != "none" {
		t.Fatalf("expected none, got %q", inference.Confidence)
	}
	if len(inference.Warnings) == 0 {
		t.Fatal("an empty sample must warn instead of returning confident zeros")
	}
}

// TestMergeTightensBounds checks that merging never widens what a single
// session proved: the block intersection shrinks, the retention window
// narrows.
func TestMergeTightensBounds(t *testing.T) {
	merged := Merge("openai", "gpt-5.6", []Inference{
		{Family: "breakpoint", Samples: 4, HitSamples: 2, BlockDivisors: []int{1024, 512, 256, 128}, BlockUpperTokens: 1024,
			MinCacheTokensUpper: 1024, TTLLower: 10 * time.Minute, TokensPerByte: 0.25},
		{Family: "breakpoint", Samples: 4, HitSamples: 2, BlockDivisors: []int{256, 128}, BlockUpperTokens: 256,
			MinCacheTokensUpper: 2048, TTLUpper: 30 * time.Minute, TokensPerByte: 0.3},
	})
	if merged.Samples != 8 || merged.HitSamples != 4 {
		t.Fatalf("samples must add up, got %d/%d", merged.Samples, merged.HitSamples)
	}
	if len(merged.BlockDivisors) != 2 || merged.BlockUpperTokens != 256 {
		t.Fatalf("block must narrow to the shared divisors, got %+v", merged.BlockDivisors)
	}
	if merged.MinCacheTokensUpper != 1024 {
		t.Fatalf("the smallest hit across sessions wins, got %d", merged.MinCacheTokensUpper)
	}
	if merged.TTLLower != 10*time.Minute || merged.TTLUpper != 30*time.Minute {
		t.Fatalf("retention window must be the narrowest proven one, got %s..%s", merged.TTLLower, merged.TTLUpper)
	}
	// Two divisors survive the intersection, so the block is still ambiguous:
	// a proven retention window does not make an unpinned block trustworthy.
	if merged.Confidence != "low" {
		t.Fatalf("an ambiguous block must stay low confidence, got %q", merged.Confidence)
	}

	pinned := Merge("openai", "gpt-5.6", []Inference{
		{Family: "breakpoint", Samples: 4, HitSamples: 2, BlockDivisors: []int{1024, 128}, BlockUpperTokens: 1024,
			MinCacheTokensUpper: 1024, TTLLower: 10 * time.Minute},
		{Family: "breakpoint", Samples: 4, HitSamples: 2, BlockDivisors: []int{128}, BlockUpperTokens: 128,
			MinCacheTokensUpper: 2048, TTLLower: 10 * time.Minute},
	})
	if len(pinned.BlockDivisors) != 1 || pinned.BlockUpperTokens != 128 {
		t.Fatalf("the intersection should pin the block to 128, got %+v", pinned.BlockDivisors)
	}
	if pinned.Confidence != "high" {
		t.Fatalf("a pinned block plus a proven window is high confidence, got %q", pinned.Confidence)
	}
}

// TestMergeKeepsUnknownBlock checks that one session with un-divisible hits
// removes the block entirely instead of letting the other session's candidate
// stand in for it.
func TestMergeKeepsUnknownBlock(t *testing.T) {
	merged := Merge("openai", "m", []Inference{
		{HitSamples: 1, BlockDivisors: []int{1024, 512}, BlockUpperTokens: 1024},
		{HitSamples: 1, BlockDivisors: nil},
	})
	if merged.BlockUpperTokens != 0 || len(merged.BlockDivisors) != 0 {
		t.Fatalf("expected no deployment-wide block, got %+v", merged.BlockDivisors)
	}
	found := false
	for _, warning := range merged.Warnings {
		if warning != "" {
			found = true
		}
	}
	if !found {
		t.Fatal("dropping the block must be explained")
	}
}

func TestMergeWithoutHits(t *testing.T) {
	merged := Merge("openai", "m", []Inference{{Samples: 3}})
	if merged.Confidence != "none" {
		t.Fatalf("expected none, got %q", merged.Confidence)
	}
	if len(merged.Warnings) == 0 {
		t.Fatal("no hits must warn, not return confident zeros")
	}
}

// TestMarshalJSONUsesSeconds guards the wire unit: the fields are named
// ttl_lower_seconds / ttl_upper_seconds, so a time.Duration must not leak
// through as nanoseconds — 2m has to arrive as 120, not 120000000000.
func TestMarshalJSONUsesSeconds(t *testing.T) {
	raw, err := json.Marshal(Inference{TTLLower: 2 * time.Minute, TTLUpper: 88 * time.Minute})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var wire struct {
		TTLLower *int64 `json:"ttl_lower_seconds"`
		TTLUpper *int64 `json:"ttl_upper_seconds"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if wire.TTLLower == nil || *wire.TTLLower != 120 {
		t.Fatalf("ttl_lower_seconds must be seconds, got %v (%s)", wire.TTLLower, raw)
	}
	if wire.TTLUpper == nil || *wire.TTLUpper != 5280 {
		t.Fatalf("ttl_upper_seconds must be seconds, got %v (%s)", wire.TTLUpper, raw)
	}

	// A zero bound stays absent rather than becoming an explicit 0.
	empty, err := json.Marshal(Inference{Samples: 1})
	if err != nil {
		t.Fatalf("marshal empty: %v", err)
	}
	var absent map[string]json.RawMessage
	if err := json.Unmarshal(empty, &absent); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"ttl_lower_seconds", "ttl_upper_seconds"} {
		if _, ok := absent[key]; ok {
			t.Fatalf("zero %s must be omitted, got %s", key, empty)
		}
	}
}
