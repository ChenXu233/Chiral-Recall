package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/cacherule"
	"github.com/ChenXu233/Chiral-Recall/internal/reverse"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// handleCacheRule answers "what does this session prove about the provider's
// cache partition". Static rules stay visible next to the inferred numbers so
// a documented minimum is never confused with an observed one.
func (d *Dashboard) handleCacheRule(w http.ResponseWriter, r *http.Request) {
	id, ok := trimSuffix(strings.TrimPrefix(r.URL.Path, "/api/sessions/"), "/cache-rule")
	if !ok || id == "" {
		http.NotFound(w, r)
		return
	}
	session, err := d.sqlite.GetSession(id)
	if err != nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	turns, err := d.sqlite.GetSessionTurns(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	inference, rule := sessionInference(d.sqlite, d.blobs, session, turns)
	if hint := ttlFreshnessHint(inference, turns); hint != "" {
		inference.Warnings = append(inference.Warnings, hint)
	}

	writeJSONBody(w, map[string]interface{}{
		"session_id": id,
		"adapter":    session.Provider,
		"provider":   rule.Provider,
		"model":      session.Model,
		"rule":       describeRule(rule),
		"effective":  describeRule(rule.WithInferred(inference.BlockUpperTokens, 0)),
		"inferred":   inference,
		"turns":      len(turns),
	})
}

// handleDeploymentRule aggregates the reverse inference across recent sessions
// that share a provider/model pair. One session rarely has enough hits to pin a
// block size; the deployment does.
func (d *Dashboard) handleDeploymentRule(w http.ResponseWriter, r *http.Request) {
	provider := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("provider")))
	model := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("model")))
	limit := 20
	if raw := r.URL.Query().Get("sessions"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 100 {
			http.Error(w, "sessions must be 1..100", http.StatusBadRequest)
			return
		}
		limit = parsed
	}

	sessions, err := d.sqlite.ListSessions(200, 0)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var parts []reverse.Inference
	used := 0
	for _, session := range sessions {
		if used >= limit {
			break
		}
		if provider != "" && !strings.EqualFold(session.Provider, provider) {
			continue
		}
		if model != "" && session.Model != model {
			continue
		}
		turns, err := d.sqlite.GetSessionTurns(session.ID)
		if err != nil {
			continue
		}
		inference, _ := sessionInference(d.sqlite, d.blobs, session, turns)
		if inference.Samples == 0 {
			continue
		}
		parts = append(parts, inference)
		used++
	}

	merged := reverse.Merge(provider, model, parts)
	rule, ok := cacherule.Lookup(provider, model)
	if !ok {
		rule = cacherule.Rule{Provider: provider, Family: cacherule.FamilyUnknown, Model: model}
	}
	writeJSONBody(w, map[string]interface{}{
		"provider":         provider,
		"model":            model,
		"sessions_used":    used,
		"sessions_scanned": len(sessions),
		"rule":             describeRule(rule),
		"effective":        describeRule(rule.WithInferred(merged.BlockUpperTokens, 0)),
		"inferred":         merged,
	})
}

// handleRepairPlan answers "how would I make this turn hit cache", as a ranked
// plan with semantic risk and expected recovery. It never rewrites anything.
func (d *Dashboard) handleRepairPlan(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/turns/")
	turnID, ok := trimSuffix(path, "/repair-plan")
	sessionID, turnNum, split := splitTurnID(turnID)
	if !ok || !split {
		http.Error(w, "invalid turn id", http.StatusBadRequest)
		return
	}
	session, err := d.sqlite.GetSession(sessionID)
	if err != nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	turns, err := d.sqlite.GetSessionTurns(sessionID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	plan, inference, err := turnRepairPlan(d.sqlite, d.blobs, session, turns, turnNum)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, errTurnNotFound) || errors.Is(err, errBlobNotFound) {
			status = http.StatusNotFound
		}
		http.Error(w, err.Error(), status)
		return
	}
	writeJSONBody(w, map[string]interface{}{
		"turn_id":  turnID,
		"plan":     plan,
		"inferred": inference,
	})
}

// ttlFreshnessHint warns that a TTL lower bound measured a while ago says
// nothing about a unit sent now.
func ttlFreshnessHint(inference reverse.Inference, turns []*types.Turn) string {
	if inference.TTLLower <= 0 || len(turns) == 0 {
		return ""
	}
	last := turns[len(turns)-1]
	if last == nil || last.Timestamp.IsZero() {
		return ""
	}
	age := time.Since(last.Timestamp)
	if age > inference.TTLLower {
		return "the TTL lower bound was measured before the last observation and may no longer hold"
	}
	return ""
}

func writeJSONBody(w http.ResponseWriter, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}
