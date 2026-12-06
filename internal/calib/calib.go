package calib

import (
	"fmt"

	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// blockCandidates are the token block sizes checked against observed cache-hit
// token counts. Providers report hit tokens at cache-block granularity, so the
// most common divisor is a hint for the fixed-interval unit step.
var blockCandidates = []int{16, 32, 64, 128, 256, 512, 1024}

// KindStats aggregates calibration for one predicted unit kind.
type KindStats struct {
	Turns              int `json:"turns"`
	OverTurns          int `json:"over_turns"`
	UnderTurns         int `json:"under_turns"`
	ExactTurns         int `json:"exact_turns"`
	PredictedHitTokens int `json:"predicted_hit_tokens"`
	ActualHitTokens    int `json:"actual_hit_tokens"`
	AbsErrorTokens     int `json:"abs_error_tokens"`
}

// Stats compares local cache prediction with provider-reported usage. Only
// turns with a known cache result are counted as observed; predicted values are
// estimates, actual usage is authoritative.
type Stats struct {
	Turns               int                   `json:"turns"`
	ObservedTurns       int                   `json:"observed_turns"`
	PredictedTurns      int                   `json:"predicted_turns"`
	HitTurnsPredicted   int                   `json:"hit_turns_predicted"`
	HitTurnsActual      int                   `json:"hit_turns_actual"`
	HitClassCorrect     int                   `json:"hit_class_correct"`
	ExactTurns          int                   `json:"exact_turns"`
	OverTurns           int                   `json:"over_turns"`
	UnderTurns          int                   `json:"under_turns"`
	PredictedHitTokens  int                   `json:"predicted_hit_tokens"`
	ActualHitTokens     int                   `json:"actual_hit_tokens"`
	PromptTokens        int                   `json:"prompt_tokens"`
	AbsErrorTokens      int                   `json:"abs_error_tokens"`
	MaxAbsErrorTokens   int                   `json:"max_abs_error_tokens"`
	Coverage            float64               `json:"coverage"`
	ActualHitRate       float64               `json:"actual_hit_rate"`
	PredictedHitRate    float64               `json:"predicted_hit_rate"`
	MeanAbsErrorTokens  float64               `json:"mean_abs_error_tokens"`
	AbsErrorRatio       float64               `json:"abs_error_ratio"`
	BiasTokens          float64               `json:"bias_tokens"`
	BiasRatio           float64               `json:"bias_ratio"`
	HitAccuracy         float64               `json:"hit_accuracy"`
	ByKind              map[string]*KindStats `json:"by_kind,omitempty"`
	BlockAlignment      map[int]float64       `json:"block_alignment,omitempty"`
	SuggestedBlock      int                   `json:"suggested_block,omitempty"`
	SuggestedBlockShare float64               `json:"suggested_block_share,omitempty"`
	Hints               []string              `json:"hints,omitempty"`
}

// Summarize computes calibration statistics for a set of turns.
func Summarize(turns []*types.Turn) *Stats {
	stats := &Stats{
		Turns:          len(turns),
		ByKind:         map[string]*KindStats{},
		BlockAlignment: map[int]float64{},
	}
	for _, turn := range turns {
		if turn == nil {
			continue
		}
		if turn.PredictedHitTokens > 0 {
			stats.PredictedTurns++
		}
		if turn.TokenUsage == nil || turn.CacheHit == nil {
			continue
		}

		actual := turn.TokenUsage.CachedInputTokens
		predicted := turn.PredictedHitTokens
		stats.ObservedTurns++
		stats.PromptTokens += turn.TokenUsage.InputTokens
		stats.PredictedHitTokens += predicted
		stats.ActualHitTokens += actual
		if predicted > 0 {
			stats.HitTurnsPredicted++
		}
		if actual > 0 {
			stats.HitTurnsActual++
		}
		if (predicted > 0) == (actual > 0) {
			stats.HitClassCorrect++
		}

		diff := predicted - actual
		if diff > 0 {
			stats.OverTurns++
		} else if diff < 0 {
			stats.UnderTurns++
		} else {
			stats.ExactTurns++
		}
		abs := diff
		if abs < 0 {
			abs = -abs
		}
		stats.AbsErrorTokens += abs
		if abs > stats.MaxAbsErrorTokens {
			stats.MaxAbsErrorTokens = abs
		}

		kind := turn.PredictedUnitKind
		if kind == "" {
			kind = "unknown"
		}
		kindStats := stats.ByKind[kind]
		if kindStats == nil {
			kindStats = &KindStats{}
			stats.ByKind[kind] = kindStats
		}
		kindStats.Turns++
		kindStats.PredictedHitTokens += predicted
		kindStats.ActualHitTokens += actual
		kindStats.AbsErrorTokens += abs
		switch {
		case diff > 0:
			kindStats.OverTurns++
		case diff < 0:
			kindStats.UnderTurns++
		default:
			kindStats.ExactTurns++
		}
	}

	if stats.Turns > 0 {
		stats.Coverage = float64(stats.ObservedTurns) / float64(stats.Turns)
	}
	if stats.PromptTokens > 0 {
		stats.ActualHitRate = float64(stats.ActualHitTokens) / float64(stats.PromptTokens)
		stats.PredictedHitRate = float64(stats.PredictedHitTokens) / float64(stats.PromptTokens)
		stats.AbsErrorRatio = float64(stats.AbsErrorTokens) / float64(stats.PromptTokens)
	}
	if stats.ObservedTurns > 0 {
		stats.MeanAbsErrorTokens = float64(stats.AbsErrorTokens) / float64(stats.ObservedTurns)
		stats.HitAccuracy = float64(stats.HitClassCorrect) / float64(stats.ObservedTurns)
		stats.BiasTokens = float64(stats.PredictedHitTokens-stats.ActualHitTokens) / float64(stats.ObservedTurns)
	}
	if stats.ActualHitTokens > 0 {
		stats.BiasRatio = float64(stats.PredictedHitTokens-stats.ActualHitTokens) / float64(stats.ActualHitTokens)
	}

	stats.estimateBlockSize(turns)
	stats.addHints()
	return stats
}

// estimateBlockSize reports how often observed cache-hit token counts are
// multiples of a candidate block size, and suggests the strongest candidate.
func (s *Stats) estimateBlockSize(turns []*types.Turn) {
	counts := map[int]int{}
	observed := 0
	for _, turn := range turns {
		if turn == nil || turn.TokenUsage == nil || turn.CacheHit == nil {
			continue
		}
		actual := turn.TokenUsage.CachedInputTokens
		if actual <= 0 {
			continue
		}
		observed++
		for _, block := range blockCandidates {
			if actual%block == 0 {
				counts[block]++
			}
		}
	}
	if observed == 0 {
		return
	}
	bestShare := 0.0
	for _, block := range blockCandidates {
		share := float64(counts[block]) / float64(observed)
		s.BlockAlignment[block] = share
		// Prefer the largest block with the highest share: it is the most
		// specific description of the observed granularity.
		if share >= bestShare {
			bestShare = share
			if share >= 0.8 && observed >= 5 {
				s.SuggestedBlock = block
				s.SuggestedBlockShare = share
			}
		}
	}
	if s.SuggestedBlock > 0 {
		return
	}
	// Without enough evidence keep the raw alignment map but no suggestion.
	s.SuggestedBlockShare = 0
}

// addHints explains the numbers in plain language; the UI shows them next to
// the predicted-vs-actual comparison.
func (s *Stats) addHints() {
	if s.Turns == 0 {
		s.Hints = append(s.Hints, "No turns recorded yet.")
		return
	}
	if s.ObservedTurns == 0 {
		s.Hints = append(s.Hints, "No turn has provider usage yet; predictions cannot be calibrated.")
		return
	}
	if s.ObservedTurns < s.Turns {
		s.Hints = append(s.Hints, fmt.Sprintf("%d of %d turns have no usage (streaming needs stream_options.include_usage); they are excluded from calibration.",
			s.Turns-s.ObservedTurns, s.Turns))
	}
	if s.PredictedTurns == 0 && s.HitTurnsActual > 0 {
		s.Hints = append(s.Hints, "The provider reports cache hits but the local model predicted none; a unit kind is probably not modeled yet.")
	}
	if s.ObservedTurns >= 3 && s.AbsErrorRatio > 0.2 {
		s.Hints = append(s.Hints, "Local predictions are far from actual usage; treat usage as authoritative.")
	}
	if s.BiasTokens > 50 {
		s.Hints = append(s.Hints, "Predictions run high: units may not have been persisted yet or may have expired.")
	}
	if s.BiasTokens < -50 {
		s.Hints = append(s.Hints, "Predictions run low: the provider probably hit a prefix the local model does not record.")
	}
	if s.HitAccuracy > 0 && s.HitAccuracy < 1 && s.ObservedTurns > 0 {
		s.Hints = append(s.Hints, fmt.Sprintf("Hit/miss verdict matched %d of %d observed turns.", s.HitClassCorrect, s.ObservedTurns))
	}
}
