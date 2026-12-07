package cause

import (
	"testing"

	"github.com/ChenXu233/Chiral-Recall/internal/promptdiff"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		name string
		in   Input
		want Reason
	}{
		{"no usage", Input{CacheKnown: false}, ReasonNoUsage},
		{"full hit", Input{CacheKnown: true, HasPrevious: true, PromptTokens: 100, CachedTokens: 100, PromptKind: promptdiff.KindAppendOnly}, ReasonHit},
		{"partial", Input{CacheKnown: true, HasPrevious: true, PromptTokens: 100, CachedTokens: 40, PromptKind: promptdiff.KindAppendOnly}, ReasonPartial},
		{"first turn", Input{CacheKnown: true}, ReasonFirst},
		{"unchanged prompt, provider miss", Input{CacheKnown: true, HasPrevious: true, PromptTokens: 100, PromptKind: promptdiff.KindIdentical}, ReasonProvider},
		{"http only, provider miss", Input{CacheKnown: true, HasPrevious: true, PromptTokens: 100, PromptKind: promptdiff.KindHTTPOnly}, ReasonProvider},
		{"append only, provider miss", Input{CacheKnown: true, HasPrevious: true, PromptTokens: 100, PromptKind: promptdiff.KindAppendOnly}, ReasonProvider},
		{"suffix changed", Input{CacheKnown: true, HasPrevious: true, PromptTokens: 100, PromptKind: promptdiff.KindSuffixChanged}, ReasonSuffixChanged},
		{"system changed", Input{CacheKnown: true, HasPrevious: true, PromptTokens: 100, PromptKind: promptdiff.KindSystemChanged}, ReasonSystemChanged},
		{"tools reordered", Input{CacheKnown: true, HasPrevious: true, PromptTokens: 100, PromptKind: promptdiff.KindToolsOrderChanged}, ReasonToolsOrderChanged},
		{"dynamic content", Input{CacheKnown: true, HasPrevious: true, PromptTokens: 100, PromptKind: promptdiff.KindDynamicContent}, ReasonDynamicContent},
		{"missing prompt diff", Input{CacheKnown: true, HasPrevious: true, PromptTokens: 100}, ReasonUnknown},
	}
	for _, test := range cases {
		if got := Classify(test.in); got != test.want {
			t.Errorf("%s: got %q, want %q", test.name, got, test.want)
		}
	}
}

func cacheKnownTurn(reason Reason, promptKind string, promptTokens, cachedTokens int) *types.Turn {
	hit := cachedTokens > 0
	return &types.Turn{
		CacheHit:       &hit,
		CacheReason:    string(reason),
		PromptDiffKind: promptKind,
		TokenUsage:     &types.Usage{InputTokens: promptTokens, CachedInputTokens: cachedTokens},
	}
}

func TestSummarizeRanksWastedTokens(t *testing.T) {
	turns := []*types.Turn{
		cacheKnownTurn(ReasonFirst, "", 1000, 0),
		{PredictedHitTokens: 0}, // no usage
		cacheKnownTurn(ReasonHit, "append_only", 1200, 1200),
		cacheKnownTurn(ReasonSuffixChanged, "suffix_changed", 1400, 400),
		cacheKnownTurn(ReasonProvider, "append_only", 1500, 0),
		cacheKnownTurn(ReasonPartial, "mid_history_changed", 1600, 200),
	}

	summary := Summarize("sess_test", turns)
	if summary.Turns != 6 || summary.ObservedTurns != 5 {
		t.Fatalf("turn counts wrong: %+v", summary)
	}
	if summary.HitTurns != 1 || summary.PartialHitTurns != 1 || summary.MissTurns != 2 || summary.FirstTurnTurns != 1 || summary.NoUsageTurns != 1 {
		t.Fatalf("outcome counts wrong: %+v", summary)
	}
	// First turn and no-usage turn are excluded; the rest waste the uncached
	// part of the prompt: 1500 (provider) + 1400 (partial) + 1000 (suffix).
	if summary.WastedTokens != 3900 {
		t.Fatalf("wasted tokens wrong: %d", summary.WastedTokens)
	}
	if len(summary.Buckets) != 6 {
		t.Fatalf("expected six buckets, got %+v", summary.Buckets)
	}
	if summary.Buckets[0].Reason != ReasonProvider || summary.Buckets[0].WastedTokens != 1500 {
		t.Fatalf("ranking should start with provider_side at 1500 wasted, got %+v", summary.Buckets[0])
	}
	if summary.Buckets[1].Reason != ReasonPartial || summary.Buckets[1].WastedTokens != 1400 {
		t.Fatalf("second bucket should be partial hit, got %+v", summary.Buckets[1])
	}
	if summary.Buckets[2].Reason != ReasonSuffixChanged || summary.Buckets[2].WastedTokens != 1000 {
		t.Fatalf("third bucket should be suffix_changed, got %+v", summary.Buckets[2])
	}
	// Zero-waste buckets come last and keep their turn counts.
	if summary.Buckets[4].WastedTokens != 0 {
		t.Fatalf("last bucket should waste nothing: %+v", summary.Buckets)
	}
}

func TestSummarizeUnclassifiedTurns(t *testing.T) {
	turn := cacheKnownTurn(Reason(""), "", 100, 0)
	summary := Summarize("sess_old", []*types.Turn{turn})
	if summary.Buckets[0].Reason != ReasonUnknown {
		t.Fatalf("old turns should fall under unknown, got %+v", summary.Buckets[0])
	}
}
