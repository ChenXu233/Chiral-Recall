package cacheunit

import (
	"testing"
	"time"
)

type memoryStore struct {
	units []*Unit
}

func (m *memoryStore) SaveUnit(unit *Unit) error {
	for i, existing := range m.units {
		if existing.UnitID == unit.UnitID {
			m.units[i] = unit
			return nil
		}
	}
	m.units = append(m.units, unit)
	return nil
}

func (m *memoryStore) ListUnits(provider, model string, now time.Time) ([]*Unit, error) {
	var result []*Unit
	for _, unit := range m.units {
		if unit.Provider == provider && unit.Model == model && unit.ExpiresAt.After(now) {
			result = append(result, unit)
		}
	}
	return result, nil
}

func TestPredictLongestUnit(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	now := time.Now()
	promptA := []byte("prefix-A")
	promptAB := []byte("prefix-A+B")

	if _, err := model.ObserveRequest("openai", "deepseek-chat", "s1", promptA, 100, now); err != nil {
		t.Fatal(err)
	}
	if _, err := model.ObserveRequest("openai", "deepseek-chat", "s1", promptAB, 150, now); err != nil {
		t.Fatal(err)
	}

	pred := model.Predict("openai", "deepseek-chat", []byte("prefix-A+B+C"), 200, now)
	if pred.HitTokens != 150 {
		t.Fatalf("expected longest unit 150, got %+v", pred)
	}
	if pred.MissTokens != 50 {
		t.Fatalf("expected miss 50, got %+v", pred)
	}
}

func TestPredictExpired(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	now := time.Now()
	if _, err := model.ObserveRequest("openai", "deepseek-chat", "s1", []byte("prefix"), 100, now); err != nil {
		t.Fatal(err)
	}
	pred := model.Predict("openai", "deepseek-chat", []byte("prefix-more"), 120, now.Add(2*time.Hour))
	if pred.HitTokens != 0 {
		t.Fatalf("expired unit must not match: %+v", pred)
	}
}

func TestPredictProviderModelIsolation(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	now := time.Now()
	if _, err := model.ObserveRequest("openai", "deepseek-chat", "s1", []byte("prefix"), 100, now); err != nil {
		t.Fatal(err)
	}
	if pred := model.Predict("openai", "other-model", []byte("prefix-more"), 120, now); pred.HitTokens != 0 {
		t.Fatalf("model isolation failed: %+v", pred)
	}
	if pred := model.Predict("anthropic", "deepseek-chat", []byte("prefix-more"), 120, now); pred.HitTokens != 0 {
		t.Fatalf("provider isolation failed: %+v", pred)
	}
}

func TestCommonPrefixUnit(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	model.SetMinCommonBytes(8)
	now := time.Now()

	a := []byte("common-prefix-A+B")
	b := []byte("common-prefix-A+C")
	if _, err := model.ObserveRequest("openai", "deepseek-chat", "s1", a, 100, now); err != nil {
		t.Fatal(err)
	}
	if _, err := model.ObserveCommonPrefix("openai", "deepseek-chat", "s1", a, b, 100, 100, now); err != nil {
		t.Fatal(err)
	}
	pred := model.Predict("openai", "deepseek-chat", []byte("common-prefix-A+D"), 100, now)
	if pred.HitTokens == 0 {
		t.Fatalf("expected common-prefix hit, got %+v", pred)
	}
	if pred.Kind != KindCommonPrefix {
		t.Fatalf("expected common prefix kind, got %+v", pred)
	}
}

func TestOutputEndUnit(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	now := time.Now()

	prompt := []byte("system|user-1|assistant-1")
	if _, err := model.ObserveOutputEnd("openai", "deepseek-chat", "s1", prompt, len(prompt), 120, now); err != nil {
		t.Fatal(err)
	}

	pred := model.Predict("openai", "deepseek-chat", []byte("system|user-1|assistant-1|user-2"), 200, now)
	if pred.HitTokens != 120 || pred.Kind != KindOutputEnd {
		t.Fatalf("expected output_end hit of 120, got %+v", pred)
	}
	if pred.Confidence != Anchored {
		t.Fatalf("output_end must be anchored, got %s", pred.Confidence)
	}

	if unit, err := model.ObserveOutputEnd("openai", "deepseek-chat", "s1", prompt, len(prompt)+1, 120, now); err != nil || unit != nil {
		t.Fatalf("out-of-range boundary must be ignored: %+v %v", unit, err)
	}
	if unit, err := model.ObserveOutputEnd("openai", "deepseek-chat", "s1", prompt, len(prompt), 0, now); err != nil || unit != nil {
		t.Fatalf("missing token length must be ignored: %+v %v", unit, err)
	}
}

func TestFixedIntervalUnits(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	model.SetInterval(100)
	now := time.Now()

	prompt := make([]byte, 1000)
	for i := range prompt {
		prompt[i] = byte('a' + i%26)
	}
	units, err := model.ObserveFixedIntervals("openai", "deepseek-chat", "s1", prompt, 1000, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 8 {
		t.Fatalf("expected the per-request cap of 8 units, got %d", len(units))
	}
	for i, unit := range units {
		if unit.Kind != KindFixedInterval {
			t.Fatalf("unit %d has kind %s", i, unit.Kind)
		}
		if unit.TokenLen != (i+1)*100 {
			t.Fatalf("unit %d has token length %d", i, unit.TokenLen)
		}
		if len(unit.Bytes) != (i+1)*100 {
			t.Fatalf("unit %d has %d bytes", i, len(unit.Bytes))
		}
		if unit.Confidence != Approximate {
			t.Fatalf("fixed-interval units must be approximate")
		}
	}

	// A prompt that shares the first 500 bytes but diverges afterwards must
	// match the fixed-interval unit at 500 tokens.
	diverging := append(append([]byte(nil), prompt[:500]...), []byte("DIFFERENT")...)
	pred := model.Predict("openai", "deepseek-chat", diverging, 700, now)
	if pred.HitTokens != 500 || pred.Kind != KindFixedInterval {
		t.Fatalf("expected fixed-interval hit of 500, got %+v", pred)
	}
}

func TestFixedIntervalDisabledByDefault(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	now := time.Now()
	prompt := []byte("shared-prefix-with-a-tail")
	if _, err := model.ObserveRequest("openai", "deepseek-chat", "s1", prompt, 100, now); err != nil {
		t.Fatal(err)
	}
	if units, err := model.ObserveFixedIntervals("openai", "deepseek-chat", "s1", prompt, 100, now); err != nil || len(units) != 0 {
		t.Fatalf("fixed intervals must be disabled by default: %v %v", units, err)
	}
}

func TestObserveWithoutUsageIsNoop(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	unit, err := model.ObserveRequest("openai", "deepseek-chat", "s1", []byte("prefix"), 0, time.Now())
	if err != nil || unit != nil {
		t.Fatalf("expected no unit without prompt tokens, got %+v %v", unit, err)
	}
}

// TestPredictWithMinimumLength checks that a unit shorter than the provider's
// minimum never predicts a hit: the provider could not have cached it.
func TestPredictWithMinimumLength(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	now := time.Now()
	prompt := []byte("abcdefghij")
	if _, err := model.ObserveRequest("openai", "m", "s", prompt, 500, now); err != nil {
		t.Fatal(err)
	}
	if hit := model.Predict("openai", "m", prompt, 600, now).HitTokens; hit != 500 {
		t.Fatalf("without a rule the measured unit predicts 500, got %d", hit)
	}
	gated := model.PredictWith("openai", "m", prompt, 600, Rule{MinCacheTokens: 1024}, now)
	if gated.HitTokens != 0 {
		t.Fatalf("below the minimum the prediction must be zero, got %d", gated.HitTokens)
	}
}

// TestPredictWithBlockQuantizesEstimates checks that an estimated hit is
// rounded down to the block size while a measured one is left as reported.
func TestPredictWithBlockQuantizesEstimates(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	now := time.Now()
	prompt := []byte("abcdefghijklmnopqrstuvwxyz")

	// Exact unit: measured at 130 tokens, must survive quantization.
	if _, err := model.ObserveRequest("openai", "m", "s", prompt[:10], 130, now); err != nil {
		t.Fatal(err)
	}
	exact := model.PredictWith("openai", "m", prompt, 900, Rule{BlockTokens: 128}, now)
	if exact.HitTokens != 130 {
		t.Fatalf("a measured hit is reported as is, got %d", exact.HitTokens)
	}

	// Approximate unit: 200 estimated tokens must round down to 128.
	model.SetInterval(100)
	units, err := model.ObserveFixedIntervals("anthropic", "m", "s", prompt, 400, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(units) == 0 {
		t.Fatal("expected fixed-interval units")
	}
	matched := units[len(units)-1]
	approx := model.PredictWith("anthropic", "m", prompt, 900, Rule{BlockTokens: 128}, now)
	if approx.HitTokens == 0 || approx.HitTokens%128 != 0 {
		t.Fatalf("an estimated hit must land on a block boundary, got %d", approx.HitTokens)
	}
	if approx.HitTokens > matched.TokenLen && matched.TokenLen%128 != 0 {
		t.Fatalf("quantization must not round up (%d > %d)", approx.HitTokens, matched.TokenLen)
	}
}

// TestQuantizeKeepsTheMinimumExact pins the OpenAI rounding shape: hits above
// the 1024-token minimum come in 128-token increments, but the first 1024
// tokens are all-or-nothing, not a block. Rounding the whole estimate instead
// would report 1152 for a 1151-token prefix — granularity below the minimum
// that the provider does not have.
func TestQuantizeKeepsTheMinimumExact(t *testing.T) {
	cases := []struct{ tokens, block, minimum, want int }{
		{1150, 128, 1024, 1024},
		{1151, 128, 1024, 1024}, // naive floor(1151/128)*128 would give 1152
		{1152, 128, 1024, 1152},
		{1024, 128, 1024, 1024},
		{1023, 128, 1024, 0}, // below the minimum nothing is cached at all
		{1150, 128, 0, 1024}, // no minimum: plain floor rounding to the block
		{1150, 0, 0, 1150},   // no block: leave the estimate alone
	}
	for _, c := range cases {
		if got := quantize(c.tokens, c.block, c.minimum); got != c.want {
			t.Fatalf("quantize(%d, %d, %d) = %d, want %d", c.tokens, c.block, c.minimum, got, c.want)
		}
	}
}

// TestPredictWithSkipsQuantizationForExactReporting checks that a provider
// which reports exact cached lengths never has an estimate rounded: GPT-5.6
// dropped the 128-token rounding, so applying it would understate a hit.
func TestPredictWithSkipsQuantizationForExactReporting(t *testing.T) {
	now := time.Now()
	store := &memoryStore{units: []*Unit{{
		UnitID: "u1", Provider: "openai", Model: "gpt-5.6",
		Kind: KindCommonPrefix, TokenLen: 1150, Bytes: []byte("prompt-text"),
		CreatedAt: now, ExpiresAt: now.Add(time.Hour), Confidence: Approximate,
	}}}
	model := New(store, time.Hour)

	exact := model.PredictWith("openai", "gpt-5.6", []byte("prompt-text"), 1200,
		Rule{BlockTokens: 128, MinCacheTokens: 1024, ExactHits: true}, now)
	if exact.HitTokens != 1150 {
		t.Fatalf("exact reporting must not be quantized, got %d", exact.HitTokens)
	}
	quantized := model.PredictWith("openai", "gpt-5.6", []byte("prompt-text"), 1200,
		Rule{BlockTokens: 128, MinCacheTokens: 1024}, now)
	if quantized.HitTokens != 1024 {
		t.Fatalf("a rounding provider must quantize above the minimum, got %d", quantized.HitTokens)
	}
}
