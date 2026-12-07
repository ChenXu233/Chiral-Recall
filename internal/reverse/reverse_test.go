package reverse

import (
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
// every observed hit: 128 divides both 1024 and 2048, 256 only divides the
// latter, so the block is 128.
func TestInferBlockFromHits(t *testing.T) {
	now := time.Now()
	base := strings.Repeat("x", 4000)
	inference := Infer("openai", "gpt-5.6", []Observation{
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
