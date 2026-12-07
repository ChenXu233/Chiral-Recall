package cause

import (
	"sort"

	"github.com/ChenXu233/Chiral-Recall/internal/promptdiff"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// Reason is the persisted explanation for one turn's cache outcome. The first
// four are about the outcome itself; the rest mirror prompt-visible changes
// that necessarily invalidate a prefix.
type Reason string

const (
	ReasonHit      Reason = "hit"
	ReasonPartial  Reason = "partial_hit"
	ReasonFirst    Reason = "first_turn"
	ReasonProvider Reason = "provider_side"

	ReasonSuffixChanged          Reason = "suffix_changed"
	ReasonMidHistoryChanged      Reason = "mid_history_changed"
	ReasonSystemChanged          Reason = "system_changed"
	ReasonToolsOrderChanged      Reason = "tools_order_changed"
	ReasonToolsDefinitionChanged Reason = "tools_definition_changed"
	ReasonModelChanged           Reason = "model_changed"
	ReasonCacheControlChanged    Reason = "cache_control_changed"
	ReasonToolChoiceChanged      Reason = "tool_choice_changed"
	ReasonDynamicContent         Reason = "dynamic_content"

	ReasonUnknown Reason = "unknown"
	ReasonNoUsage Reason = "no_usage"
)

// Input is the evidence available when a turn finishes.
type Input struct {
	// HasPrevious reports whether a DAG parent prompt was decoded.
	HasPrevious bool
	// PromptKind is the prompt-visible diff against the DAG parent; empty when
	// there is no previous prompt to compare with.
	PromptKind promptdiff.Kind
	// PromptTokens and CachedTokens come from provider usage.
	PromptTokens int
	CachedTokens int
	// CacheKnown is false when the provider did not report usage.
	CacheKnown bool
	// ProviderMissReason is the upstream's own diagnostics text, when present.
	ProviderMissReason string
}

// Classify explains one turn. Actual usage is authoritative: a hit or partial
// hit wins over any prompt diff, and a miss is only blamed on the prompt when
// the prompt-visible prefix actually changed.
func Classify(in Input) Reason {
	if !in.CacheKnown {
		return ReasonNoUsage
	}
	if in.PromptTokens > 0 && in.CachedTokens >= in.PromptTokens {
		return ReasonHit
	}
	if in.CachedTokens > 0 {
		if in.PromptTokens <= 0 {
			return ReasonHit
		}
		return ReasonPartial
	}
	if !in.HasPrevious {
		return ReasonFirst
	}
	switch in.PromptKind {
	case promptdiff.KindIdentical, promptdiff.KindHTTPOnly, promptdiff.KindAppendOnly:
		// The prompt-visible prefix did not change (http_only is not a cache
		// key), so the miss comes from the provider side: TTL, persist delay,
		// routing, or best-effort cache behavior.
		return ReasonProvider
	case promptdiff.KindSuffixChanged:
		return ReasonSuffixChanged
	case promptdiff.KindMidHistoryChanged:
		return ReasonMidHistoryChanged
	case promptdiff.KindSystemChanged:
		return ReasonSystemChanged
	case promptdiff.KindToolsOrderChanged:
		return ReasonToolsOrderChanged
	case promptdiff.KindToolsDefinitionChanged:
		return ReasonToolsDefinitionChanged
	case promptdiff.KindModelChanged:
		return ReasonModelChanged
	case promptdiff.KindCacheControlChanged:
		return ReasonCacheControlChanged
	case promptdiff.KindToolChoiceChanged:
		return ReasonToolChoiceChanged
	case promptdiff.KindDynamicContent:
		return ReasonDynamicContent
	}
	return ReasonUnknown
}

// Bucket aggregates turns that share a reason and prompt-diff kind.
type Bucket struct {
	Reason       Reason `json:"reason"`
	PromptKind   string `json:"prompt_kind,omitempty"`
	Turns        int    `json:"turns"`
	PromptTokens int    `json:"prompt_tokens"`
	CachedTokens int    `json:"cached_tokens"`
	WastedTokens int    `json:"wasted_tokens"`
}

type bucketKey struct {
	reason     Reason
	promptKind string
}

// Summary ranks causes for one session. WastedTokens excludes first turns and
// turns without usage: those could not have hit in this session.
type Summary struct {
	SessionID       string   `json:"session_id"`
	Turns           int      `json:"turns"`
	ObservedTurns   int      `json:"observed_turns"`
	HitTurns        int      `json:"hit_turns"`
	PartialHitTurns int      `json:"partial_hit_turns"`
	MissTurns       int      `json:"miss_turns"`
	FirstTurnTurns  int      `json:"first_turn_turns"`
	NoUsageTurns    int      `json:"no_usage_turns"`
	PromptTokens    int      `json:"prompt_tokens"`
	CachedTokens    int      `json:"cached_tokens"`
	WastedTokens    int      `json:"wasted_tokens"`
	Buckets         []Bucket `json:"buckets"`
}

// Summarize aggregates a session's turns into a cause ranking.
func Summarize(sessionID string, turns []*types.Turn) *Summary {
	summary := &Summary{SessionID: sessionID, Turns: len(turns)}
	buckets := map[bucketKey]*Bucket{}
	for _, turn := range turns {
		if turn == nil {
			continue
		}
		reason := Reason(turn.CacheReason)
		if reason == "" {
			reason = ReasonUnknown
		}
		if turn.CacheHit == nil || turn.TokenUsage == nil {
			summary.NoUsageTurns++
			summary.add(buckets, reason, turn.PromptDiffKind, 0, 0, 0)
			continue
		}

		summary.ObservedTurns++
		promptTokens := turn.TokenUsage.InputTokens
		cachedTokens := turn.TokenUsage.CachedInputTokens
		summary.PromptTokens += promptTokens
		summary.CachedTokens += cachedTokens

		wasted := promptTokens - cachedTokens
		if wasted < 0 {
			wasted = 0
		}
		switch reason {
		case ReasonHit:
			summary.HitTurns++
		case ReasonPartial:
			summary.PartialHitTurns++
		case ReasonFirst:
			summary.FirstTurnTurns++
			wasted = 0
		default:
			summary.MissTurns++
		}
		summary.WastedTokens += wasted
		summary.add(buckets, reason, turn.PromptDiffKind, promptTokens, cachedTokens, wasted)
	}

	summary.Buckets = make([]Bucket, 0, len(buckets))
	for _, bucket := range buckets {
		summary.Buckets = append(summary.Buckets, *bucket)
	}
	sort.Slice(summary.Buckets, func(i, j int) bool {
		left, right := summary.Buckets[i], summary.Buckets[j]
		if left.WastedTokens != right.WastedTokens {
			return left.WastedTokens > right.WastedTokens
		}
		if left.Turns != right.Turns {
			return left.Turns > right.Turns
		}
		if left.Reason != right.Reason {
			return left.Reason < right.Reason
		}
		return left.PromptKind < right.PromptKind
	})
	return summary
}

func (s *Summary) add(buckets map[bucketKey]*Bucket, reason Reason, promptKind string, promptTokens, cachedTokens, wasted int) {
	key := bucketKey{reason: reason, promptKind: promptKind}
	bucket := buckets[key]
	if bucket == nil {
		bucket = &Bucket{Reason: reason, PromptKind: promptKind}
		buckets[key] = bucket
	}
	bucket.Turns++
	bucket.PromptTokens += promptTokens
	bucket.CachedTokens += cachedTokens
	bucket.WastedTokens += wasted
}
