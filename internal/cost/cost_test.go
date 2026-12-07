package cost

import (
	"math"
	"testing"

	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func closeTo(got, want float64) bool {
	return math.Abs(got-want) < 1e-9
}

func TestForUsageOpenAIStyle(t *testing.T) {
	pricing := Pricing{Currency: "USD", InputPerM: 2, CachedInputPerM: 0.5, OutputPerM: 8}
	if !pricing.Enabled() {
		t.Fatal("pricing should be enabled")
	}
	usage := &types.Usage{InputTokens: 1_000_000, CachedInputTokens: 400_000, OutputTokens: 100_000}
	got := ForUsage(pricing, usage)
	if !closeTo(got.Actual, 2.2) {
		t.Fatalf("actual cost: %v", got.Actual)
	}
	if !closeTo(got.Full, 2.8) {
		t.Fatalf("full cost: %v", got.Full)
	}
	if !closeTo(got.Saved, 0.6) {
		t.Fatalf("saved: %v", got.Saved)
	}
	if !closeTo(got.Wasted, 0.9) {
		t.Fatalf("wasted: %v", got.Wasted)
	}
	if got.UncachedInputTokens != 600_000 || got.OutputTokens != 100_000 {
		t.Fatalf("token breakdown: %+v", got)
	}
}

func TestForUsageCacheCreation(t *testing.T) {
	pricing := Pricing{InputPerM: 2, CachedInputPerM: 0.5, CacheWritePerM: 2.5, OutputPerM: 4}
	usage := &types.Usage{
		InputTokens:              100_000,
		CachedInputTokens:        40_000,
		CacheCreationInputTokens: 10_000,
		OutputTokens:             0,
	}
	got := ForUsage(pricing, usage)
	want := 50_000*2.0/1_000_000 + 40_000*0.5/1_000_000 + 10_000*2.5/1_000_000
	if !closeTo(got.Actual, want) {
		t.Fatalf("actual with cache write: got %v want %v", got.Actual, want)
	}
	if !closeTo(got.Full, 0.2) {
		t.Fatalf("full: %v", got.Full)
	}
	if !closeTo(got.Saved, 0.2-want) {
		t.Fatalf("saved: %v", got.Saved)
	}
}

func TestDisabledPricing(t *testing.T) {
	got := ForUsage(Pricing{}, &types.Usage{InputTokens: 1000, CachedInputTokens: 500, OutputTokens: 100})
	if (Pricing{}).Enabled() {
		t.Fatal("zero pricing must be disabled")
	}
	if got.Actual != 0 || got.Full != 0 || got.Saved != 0 || got.Wasted != 0 {
		t.Fatalf("disabled pricing must not invent money: %+v", got)
	}
	if got.PromptTokens != 1000 || got.CachedInputTokens != 500 {
		t.Fatalf("token counts should still be reported: %+v", got)
	}
}

func TestClampAndSessionSummary(t *testing.T) {
	pricing := Pricing{InputPerM: 2, CachedInputPerM: 0.5, OutputPerM: 8}
	got := ForUsage(pricing, &types.Usage{InputTokens: 100, CachedInputTokens: 300, OutputTokens: 10})
	if got.CachedInputTokens != 100 || got.UncachedInputTokens != 0 {
		t.Fatalf("cached tokens must clamp to prompt: %+v", got)
	}

	session := &types.Session{InputTokens: 1_000_000, CachedInputTokens: 400_000, OutputTokens: 100_000}
	summary := Summarize(pricing, session)
	if !closeTo(summary.Actual, 2.2) || !closeTo(summary.Saved, 0.6) {
		t.Fatalf("session summary: %+v", summary)
	}
	if Summarize(pricing, nil).Actual != 0 {
		t.Fatal("nil session must not produce cost")
	}
}
