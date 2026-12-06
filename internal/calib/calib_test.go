package calib

import (
	"testing"

	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func hit(v bool) *bool { return &v }

func observedTurn(predicted, actual, input int, kind string) *types.Turn {
	return &types.Turn{
		PredictedHitTokens: predicted,
		PredictedUnitKind:  kind,
		CacheHit:           hit(actual > 0),
		TokenUsage: &types.Usage{
			InputTokens:       input,
			CachedInputTokens: actual,
		},
	}
}

func TestSummarizeCalibration(t *testing.T) {
	turns := []*types.Turn{
		observedTurn(0, 0, 100, ""),
		observedTurn(100, 96, 200, "request_end"),
		observedTurn(200, 128, 300, "request_end"),
		observedTurn(64, 128, 200, "output_end"),
		{PredictedHitTokens: 50}, // no usage: not observed
		observedTurn(256, 256, 300, "common_prefix"),
	}

	stats := Summarize(turns)
	if stats.Turns != 6 || stats.ObservedTurns != 5 {
		t.Fatalf("turn counts wrong: %+v", stats)
	}
	if stats.PredictedHitTokens != 620 || stats.ActualHitTokens != 608 || stats.PromptTokens != 1100 {
		t.Fatalf("token totals wrong: %+v", stats)
	}
	if stats.ExactTurns != 2 || stats.OverTurns != 2 || stats.UnderTurns != 1 {
		t.Fatalf("error direction counts wrong: %+v", stats)
	}
	if stats.AbsErrorTokens != 140 || stats.MaxAbsErrorTokens != 72 {
		t.Fatalf("error totals wrong: %+v", stats)
	}
	if stats.HitAccuracy != 1 {
		t.Fatalf("hit class accuracy should be 1, got %v", stats.HitAccuracy)
	}
	if stats.Coverage < 0.83 || stats.Coverage > 0.84 {
		t.Fatalf("coverage wrong: %v", stats.Coverage)
	}
	if stats.MeanAbsErrorTokens != 28 {
		t.Fatalf("mean abs error wrong: %v", stats.MeanAbsErrorTokens)
	}
	if stats.BiasTokens != 2.4 {
		t.Fatalf("bias wrong: %v", stats.BiasTokens)
	}
	if stats.ByKind["request_end"] == nil || stats.ByKind["request_end"].Turns != 2 {
		t.Fatalf("per-kind stats wrong: %+v", stats.ByKind)
	}
	if stats.BlockAlignment[32] != 1 {
		t.Fatalf("expected 32-token alignment, got %+v", stats.BlockAlignment)
	}
	if stats.SuggestedBlock != 0 {
		t.Fatalf("fewer than five observed hits must not suggest a block size, got %d", stats.SuggestedBlock)
	}
	if len(stats.Hints) == 0 {
		t.Fatal("expected a hint about missing usage")
	}
}

func TestSuggestedBlockSize(t *testing.T) {
	turns := []*types.Turn{
		observedTurn(64, 64, 200, "request_end"),
		observedTurn(128, 128, 300, "request_end"),
		observedTurn(192, 192, 400, "request_end"),
		observedTurn(256, 256, 500, "request_end"),
		observedTurn(320, 320, 600, "request_end"),
		observedTurn(384, 384, 700, "request_end"),
	}
	stats := Summarize(turns)
	if stats.SuggestedBlock != 64 {
		t.Fatalf("expected a 64-token block suggestion, got %d (%+v)", stats.SuggestedBlock, stats.BlockAlignment)
	}
	if stats.SuggestedBlockShare != 1 {
		t.Fatalf("expected full alignment, got %v", stats.SuggestedBlockShare)
	}
}
