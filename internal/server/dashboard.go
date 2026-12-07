package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/adapter"
	"github.com/ChenXu233/Chiral-Recall/internal/calib"
	"github.com/ChenXu233/Chiral-Recall/internal/cause"
	"github.com/ChenXu233/Chiral-Recall/internal/cost"
	"github.com/ChenXu233/Chiral-Recall/internal/diff"
	"github.com/ChenXu233/Chiral-Recall/internal/optimizer"
	"github.com/ChenXu233/Chiral-Recall/internal/promptdiff"
	"github.com/ChenXu233/Chiral-Recall/internal/promptview"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
)

// Dashboard provides the cache-miss diagnostics Web UI API.
type Dashboard struct {
	sqlite    *storage.SQLiteStore
	blobs     *storage.BlobStore
	optimizer *optimizer.Optimizer
	unitTTL   time.Duration
	pricing   cost.Pricing
	events    *EventHub
}

// NewDashboard creates a new Dashboard wired to the given stores.
func NewDashboard(sqlite *storage.SQLiteStore, blobs *storage.BlobStore) *Dashboard {
	return &Dashboard{
		sqlite:    sqlite,
		blobs:     blobs,
		optimizer: optimizer.New(),
		unitTTL:   6 * time.Hour,
	}
}

// SetOptimizer configures the what-if optimizer preview and the unit TTL used
// to validate a baseline.
func (d *Dashboard) SetOptimizer(opt *optimizer.Optimizer, unitTTL time.Duration) {
	if opt != nil {
		d.optimizer = opt
	}
	if unitTTL > 0 {
		d.unitTTL = unitTTL
	}
}

// SetPricing configures approximate cost reporting. Zero rates keep the cost
// feature disabled so the UI never invents a number.
func (d *Dashboard) SetPricing(pricing cost.Pricing) {
	d.pricing = pricing
}

// SetEventHub exposes turn events over SSE.
func (d *Dashboard) SetEventHub(hub *EventHub) {
	d.events = hub
}

// ServeAPI routes within /api/* to the appropriate handler.
func (d *Dashboard) ServeAPI(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/api/events":
		d.handleEvents(w, r)
	case r.URL.Path == "/api/sessions":
		d.handleListSessions(w, r)
	case r.URL.Path == "/api/cache-rule":
		d.handleDeploymentRule(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/sessions/") && strings.HasSuffix(r.URL.Path, "/calibration"):
		d.handleCalibration(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/sessions/") && strings.HasSuffix(r.URL.Path, "/causes"):
		d.handleCauses(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/sessions/") && strings.HasSuffix(r.URL.Path, "/cost"):
		d.handleCost(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/sessions/") && strings.HasSuffix(r.URL.Path, "/cache-rule"):
		d.handleCacheRule(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/sessions/"):
		d.handleSessionDetail(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/turns/") && strings.HasSuffix(r.URL.Path, "/repair-plan"):
		d.handleRepairPlan(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/turns/") && strings.HasSuffix(r.URL.Path, "/optimizer-preview"):
		d.handleOptimizerPreview(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/turns/") && strings.HasSuffix(r.URL.Path, "/optimized-diff"):
		d.handleOptimizedDiff(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/turns/") && strings.HasSuffix(r.URL.Path, "/prompt-diff"):
		d.handlePromptDiff(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/turns/"):
		d.handleTurnDiff(w, r)
	default:
		http.NotFound(w, r)
	}
}

// handleListSessions godoc
// @Summary List sessions
// @Description Get all sessions with cache statistics
// @Tags sessions
// @Produce json
// @Success 200 {object} map[string][]types.Session
// @Router /api/sessions [get]
func (d *Dashboard) handleListSessions(w http.ResponseWriter, r *http.Request) {
	limit, offset := 50, 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 200 {
			http.Error(w, "limit must be 1..200", http.StatusBadRequest)
			return
		}
		limit = parsed
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			http.Error(w, "offset must be >= 0", http.StatusBadRequest)
			return
		}
		offset = parsed
	}

	sessions, err := d.sqlite.ListSessions(limit, offset)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	total, err := d.sqlite.CountSessions()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"sessions": sessions,
		"limit":    limit,
		"offset":   offset,
		"total":    total,
	})
}

// handleSessionDetail godoc
// @Summary Get session detail
// @Description Get session with all turns
// @Tags sessions
// @Produce json
// @Param id path string true "Session ID"
// @Success 200 {object} map[string]interface{}
// @Failure 404 {string} string "not found"
// @Router /api/sessions/{id} [get]
func (d *Dashboard) handleSessionDetail(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/sessions/")
	if id == "" {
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

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"session": session,
		"turns":   turns,
	})
}

// handleCalibration godoc
// @Summary Get prediction calibration
// @Description Compare local cache-hit prediction with provider-reported usage
// @Tags sessions
// @Produce json
// @Param id path string true "Session ID"
// @Success 200 {object} map[string]interface{}
// @Failure 404 {string} string "not found"
// @Router /api/sessions/{id}/calibration [get]
func (d *Dashboard) handleCalibration(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/sessions/"), "/calibration")
	if id == "" {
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
	// The reverse-inference layer sits next to the calibration numbers: the
	// calibration says how far the prediction was off, the inference says why
	// (block size, minimum length, retention) in terms the provider reported.
	inference, rule := sessionInference(d.sqlite, d.blobs, session, turns)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"session_id":  id,
		"calibration": calib.Summarize(turns),
		"rule":        describeRule(rule),
		"effective":   describeRule(rule.WithInferred(inference.BlockUpperTokens, 0)),
		"inferred":    inference,
	})
}

// handleCauses godoc
// @Summary Get cause ranking
// @Description Rank cache miss causes for a session, with wasted tokens
// @Tags sessions
// @Produce json
// @Param id path string true "Session ID"
// @Success 200 {object} map[string]interface{}
// @Failure 404 {string} string "not found"
// @Router /api/sessions/{id}/causes [get]
func (d *Dashboard) handleCauses(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/sessions/"), "/causes")
	if id == "" {
		http.NotFound(w, r)
		return
	}
	if _, err := d.sqlite.GetSession(id); err != nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	turns, err := d.sqlite.GetSessionTurns(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"session_id": id,
		"causes":     cause.Summarize(id, turns),
	})
}

// handleCost godoc
// @Summary Get approximate costs
// @Description Price session and per-turn token usage with the configured rates
// @Tags sessions
// @Produce json
// @Param id path string true "Session ID"
// @Success 200 {object} map[string]interface{}
// @Failure 404 {string} string "not found"
// @Router /api/sessions/{id}/cost [get]
func (d *Dashboard) handleCost(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/sessions/"), "/cost")
	if id == "" {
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

	type turnCost struct {
		TurnNumber int            `json:"turn_number"`
		Cost       cost.Breakdown `json:"cost"`
	}
	turnCosts := make([]turnCost, 0, len(turns))
	for _, turn := range turns {
		if turn.TokenUsage == nil {
			continue
		}
		turnCosts = append(turnCosts, turnCost{
			TurnNumber: turn.TurnNumber,
			Cost:       cost.ForUsage(d.pricing, turn.TokenUsage),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"session_id": id,
		"enabled":    d.pricing.Enabled(),
		"pricing":    d.pricing,
		"session":    cost.Summarize(d.pricing, session),
		"turns":      turnCosts,
	})
}

// handleTurnDiff godoc
// @Summary Get turn diff
// @Description Get diff between consecutive turns
// @Tags turns
// @Produce json
// @Param id path string true "Turn ID (format: sessionID_turnNumber)"
// @Success 200 {object} diff.DiffResult
// @Failure 400 {string} string "invalid turn id"
// @Failure 404 {string} string "blob not found"
// @Router /api/turns/{id}/diff [get]
func (d *Dashboard) handleTurnDiff(w http.ResponseWriter, r *http.Request) {
	// Expected URL: /api/turns/{sessionID}_{turnNum}/diff
	path := strings.TrimPrefix(r.URL.Path, "/api/turns/")
	turnID := strings.TrimSuffix(path, "/diff")
	if turnID == "" {
		http.Error(w, "invalid turn id", http.StatusBadRequest)
		return
	}

	// The turnID format is sessionID_turnNumber. Split on the last underscore.
	parts := strings.Split(turnID, "_")
	if len(parts) < 2 {
		http.Error(w, "invalid turn id", http.StatusBadRequest)
		return
	}

	turnNum, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil {
		http.Error(w, "invalid turn number", http.StatusBadRequest)
		return
	}
	sessionID := strings.Join(parts[:len(parts)-1], "_")

	if turnNum <= 1 {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("null"))
		return
	}

	prevBlob, err := d.blobs.Load(sessionID, turnNum-1, "raw")
	if err != nil {
		http.Error(w, "previous turn blob not found", http.StatusNotFound)
		return
	}
	currBlob, err := d.blobs.Load(sessionID, turnNum, "raw")
	if err != nil {
		http.Error(w, "current turn blob not found", http.StatusNotFound)
		return
	}

	result := diff.GenerateDiff(prevBlob, currBlob)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

// handleOptimizerPreview godoc
// @Summary Preview optimizer transformation
// @Description Compute what S1/S2 would change for a turn without sending it upstream
// @Tags turns
// @Produce json
// @Param id path string true "Turn ID (format: sessionID_turnNumber)"
// @Param mode query string false "Optimizer mode: s0, s1 or s2 (default s2)"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {string} string "invalid request"
// @Failure 404 {string} string "not found"
// @Router /api/turns/{id}/optimizer-preview [get]
func (d *Dashboard) handleOptimizerPreview(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/turns/")
	turnID := strings.TrimSuffix(path, "/optimizer-preview")
	sessionID, turnNum, ok := splitTurnID(turnID)
	if !ok {
		http.Error(w, "invalid turn id", http.StatusBadRequest)
		return
	}

	mode := optimizer.ModeS2
	if raw := r.URL.Query().Get("mode"); raw != "" {
		parsed, err := optimizer.ParseMode(raw)
		if err != nil || parsed == optimizer.ModeOff {
			http.Error(w, "mode must be s0, s1 or s2", http.StatusBadRequest)
			return
		}
		mode = parsed
	}

	session, err := d.sqlite.GetSession(sessionID)
	if err != nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	raw, err := d.blobs.Load(sessionID, turnNum, "raw")
	if err != nil {
		http.Error(w, "turn blob not found", http.StatusNotFound)
		return
	}
	current, err := adapter.Decode(session.Provider, raw)
	if err != nil {
		http.Error(w, "decode request: "+err.Error(), http.StatusInternalServerError)
		return
	}

	now := time.Now()
	selection := findBaseline(d.sqlite, d.blobs, sessionID, session.Provider, now, d.unitTTL, turnNum)
	result, preview := d.optimizer.Apply(current, selection.Request, mode)

	response := map[string]interface{}{
		"turn_id":       turnID,
		"mode":          preview.Mode,
		"preview":       preview,
		"baseline_skip": selection.Reason,
	}
	if selection.Turn != nil {
		response["baseline_turn"] = selection.Turn.TurnNumber
		response["baseline_age_seconds"] = int(now.Sub(selection.Turn.Timestamp).Seconds())
	}
	if preview.Applied && result != nil {
		encoded, err := adapter.Encode(result)
		if err != nil {
			http.Error(w, "encode optimized request: "+err.Error(), http.StatusInternalServerError)
			return
		}
		promptResult := promptdiff.Compare(promptview.FromRequest(current), promptview.FromRequest(result), raw, encoded)
		byteResult := diff.GenerateDiff(raw, encoded)
		response["prompt_diff"] = promptResult
		response["byte_diff"] = byteResult
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

// splitTurnID splits a turn ID of the form sessionID_turnNumber.
func splitTurnID(turnID string) (string, int, bool) {
	parts := strings.Split(turnID, "_")
	if len(parts) < 2 {
		return "", 0, false
	}
	turnNum, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil {
		return "", 0, false
	}
	return strings.Join(parts[:len(parts)-1], "_"), turnNum, true
}

// handleOptimizedDiff returns the diff between raw and optimized request bodies
// for a given turn. If no optimization was applied, returns a null diff.
func (d *Dashboard) handleOptimizedDiff(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/turns/")
	turnID := strings.TrimSuffix(path, "/optimized-diff")
	if turnID == "" {
		http.Error(w, "invalid turn id", http.StatusBadRequest)
		return
	}

	parts := strings.Split(turnID, "_")
	if len(parts) < 2 {
		http.Error(w, "invalid turn id", http.StatusBadRequest)
		return
	}

	turnNum, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil {
		http.Error(w, "invalid turn number", http.StatusBadRequest)
		return
	}
	sessionID := strings.Join(parts[:len(parts)-1], "_")

	rawBlob, err := d.blobs.Load(sessionID, turnNum, "raw")
	if err != nil {
		http.Error(w, "raw blob not found", http.StatusNotFound)
		return
	}

	optBlob, err := d.blobs.Load(sessionID, turnNum, "optimized")
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("null"))
		return
	}

	result := diff.GenerateDiff(rawBlob, optBlob)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

// handlePromptDiff returns the prompt-visible diff for a turn. It compares with
// the immediately previous turn when that blob exists, because that is what the
// client most likely saw last; only when the turn is missing (branch gaps) does
// it fall back to the DAG parent.
func (d *Dashboard) handlePromptDiff(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/turns/")
	turnID := strings.TrimSuffix(path, "/prompt-diff")
	parts := strings.Split(turnID, "_")
	if len(parts) < 2 {
		http.Error(w, "invalid turn id", http.StatusBadRequest)
		return
	}
	turnNum, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil {
		http.Error(w, "invalid turn number", http.StatusBadRequest)
		return
	}
	sessionID := strings.Join(parts[:len(parts)-1], "_")

	session, err := d.sqlite.GetSession(sessionID)
	if err != nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}

	prevTurn := turnNum - 1
	prevRaw, loadErr := []byte(nil), error(nil)
	if prevTurn > 0 {
		prevRaw, loadErr = d.blobs.Load(sessionID, prevTurn, "raw")
	}
	if loadErr != nil {
		// Branch gaps: fall back to the DAG parent so a turn on a new branch is
		// still compared with the request it extends.
		requestID := "req_" + strings.TrimPrefix(sessionID, "sess_") + "_" + strconv.Itoa(turnNum)
		if node, err := d.sqlite.GetNode(requestID); err == nil && node.ParentID != "" {
			if parent, err := d.sqlite.GetNode(node.ParentID); err == nil {
				if raw, err := d.blobs.Load(sessionID, parent.TurnNumber, "raw"); err == nil {
					prevTurn, prevRaw, loadErr = parent.TurnNumber, raw, nil
				}
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	if prevTurn <= 0 || prevTurn == turnNum || loadErr != nil {
		_, _ = w.Write([]byte("null"))
		return
	}

	currRaw, err := d.blobs.Load(sessionID, turnNum, "raw")
	if err != nil {
		http.Error(w, "current turn blob not found", http.StatusNotFound)
		return
	}
	prevReq, err := adapter.Decode(session.Provider, prevRaw)
	if err != nil {
		http.Error(w, "decode previous request: "+err.Error(), http.StatusInternalServerError)
		return
	}
	currReq, err := adapter.Decode(session.Provider, currRaw)
	if err != nil {
		http.Error(w, "decode current request: "+err.Error(), http.StatusInternalServerError)
		return
	}

	result := promptdiff.Compare(
		promptview.FromRequest(prevReq),
		promptview.FromRequest(currReq),
		prevRaw,
		currRaw,
	)
	_ = json.NewEncoder(w).Encode(result)
}
