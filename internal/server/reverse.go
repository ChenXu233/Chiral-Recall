package server

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/adapter"
	"github.com/ChenXu233/Chiral-Recall/internal/cacherule"
	"github.com/ChenXu233/Chiral-Recall/internal/promptview"
	"github.com/ChenXu233/Chiral-Recall/internal/repair"
	"github.com/ChenXu233/Chiral-Recall/internal/reverse"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

var (
	errTurnNotFound = errors.New("turn not found")
	errBlobNotFound = errors.New("turn blob not found")
)

// buildObservations replays a session's stored turns into the cache
// observations the reverse-inference layer needs. Turns without usage are
// skipped: their cached-token count is unknown, and guessing it would poison
// the inference.
func buildObservations(store *storage.SQLiteStore, blobs *storage.BlobStore, session *types.Session, turns []*types.Turn) []reverse.Observation {
	observations := make([]reverse.Observation, 0, len(turns))
	for _, turn := range turns {
		if turn == nil || turn.TokenUsage == nil || turn.CacheHit == nil {
			continue
		}
		raw, err := blobs.Load(session.ID, turn.TurnNumber, "raw")
		if err != nil {
			continue
		}
		req, err := adapter.Decode(session.Provider, raw)
		if err != nil {
			continue
		}
		observations = append(observations, reverse.Observation{
			TurnNumber:   turn.TurnNumber,
			Prompt:       promptview.FromRequest(req).PromptText(),
			PromptTokens: turn.TokenUsage.InputTokens,
			CachedTokens: turn.TokenUsage.CachedInputTokens,
			WriteTokens:  turn.TokenUsage.CacheCreationInputTokens,
			At:           turn.Timestamp,
		})
	}
	return observations
}

// sessionInference recomputes the cache partition from what the session
// actually observed.
func sessionInference(store *storage.SQLiteStore, blobs *storage.BlobStore, session *types.Session, turns []*types.Turn) (reverse.Inference, cacherule.Rule) {
	observations := buildObservations(store, blobs, session, turns)
	inference := reverse.Infer(session.Provider, session.Model, observations)
	rule, ok := cacherule.Lookup(session.Provider, session.Model)
	if !ok {
		rule = cacherule.Rule{Provider: session.Provider, Family: cacherule.FamilyUnknown, Model: session.Model}
	}
	return inference, rule
}

// turnRepairPlan builds the repair plan for one turn, using the session's own
// observations to infer the partition and the immediately previous turn as the
// comparison point (that is what the client sent last).
func turnRepairPlan(store *storage.SQLiteStore, blobs *storage.BlobStore, session *types.Session, turns []*types.Turn, turnNum int) (repair.Plan, reverse.Inference, error) {
	var target *types.Turn
	for _, turn := range turns {
		if turn != nil && turn.TurnNumber == turnNum {
			target = turn
			break
		}
	}
	if target == nil {
		return repair.Plan{}, reverse.Inference{}, errTurnNotFound
	}

	raw, err := blobs.Load(session.ID, turnNum, "raw")
	if err != nil {
		return repair.Plan{}, reverse.Inference{}, errBlobNotFound
	}
	current, err := adapter.Decode(session.Provider, raw)
	if err != nil {
		return repair.Plan{}, reverse.Inference{}, err
	}
	currentView := promptview.FromRequest(current)

	var previousView *promptview.View
	if turnNum > 1 {
		if prevRaw, err := blobs.Load(session.ID, turnNum-1, "raw"); err == nil {
			if prevReq, err := adapter.Decode(session.Provider, prevRaw); err == nil {
				previousView = promptview.FromRequest(prevReq)
			}
		}
	}

	inference, rule := sessionInference(store, blobs, session, turns)
	promptTokens, cachedTokens := 0, 0
	if target.TokenUsage != nil {
		promptTokens = target.TokenUsage.InputTokens
		cachedTokens = target.TokenUsage.CachedInputTokens
	}

	plan := repair.Build(repair.Input{
		Provider:     session.Provider,
		Model:        session.Model,
		Current:      currentView,
		Previous:     previousView,
		Inference:    inference,
		Rule:         cacherule.Rule(rule).WithInferred(inference.BlockUpperTokens, 0),
		PromptTokens: promptTokens,
		CachedTokens: cachedTokens,
	})
	return plan, inference, nil
}

// describeRule renders a rule for the API without leaking internal constants:
// every number carries where it came from.
func describeRule(rule cacherule.Rule) map[string]interface{} {
	notes := rule.Notes
	if notes == nil {
		notes = []string{}
	}
	out := map[string]interface{}{
		"provider":         rule.Provider,
		"family":           rule.Family,
		"model":            rule.Model,
		"min_cache_tokens": rule.MinCacheTokens,
		"min_source":       rule.MinSource,
		"block_tokens":     rule.BlockTokens,
		"block_source":     rule.BlockSource,
		"max_breakpoints":  rule.MaxBreakpoints,
		"explicit_markers": rule.ExplicitMarkers,
		"exact_hits":       rule.ExactHits,
		"notes":            notes,
	}
	if rule.TTL > 0 {
		out["ttl_seconds"] = int(rule.TTL.Seconds())
	}
	return out
}

// clockSkewSeconds reports how far the newest observation is from now, so the
// UI can warn that a TTL bound may have expired since it was measured.
func clockSkewSeconds(at time.Time, now time.Time) int {
	if at.IsZero() {
		return 0
	}
	skew := int(now.Sub(at).Seconds())
	if skew < 0 {
		return 0
	}
	return skew
}

func parseTurnNumber(raw string) (int, bool) {
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return 0, false
	}
	return value, true
}

func trimSuffix(path, suffix string) (string, bool) {
	if !strings.HasSuffix(path, suffix) {
		return "", false
	}
	return strings.TrimSuffix(path, suffix), true
}
