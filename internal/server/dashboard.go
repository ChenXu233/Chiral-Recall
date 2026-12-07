package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/ChenXu233/Chiral-Recall/internal/adapter"
	"github.com/ChenXu233/Chiral-Recall/internal/calib"
	"github.com/ChenXu233/Chiral-Recall/internal/cause"
	"github.com/ChenXu233/Chiral-Recall/internal/diff"
	"github.com/ChenXu233/Chiral-Recall/internal/promptdiff"
	"github.com/ChenXu233/Chiral-Recall/internal/promptview"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
)

// Dashboard provides the cache-miss diagnostics Web UI API.
type Dashboard struct {
	sqlite *storage.SQLiteStore
	blobs  *storage.BlobStore
}

// NewDashboard creates a new Dashboard wired to the given stores.
func NewDashboard(sqlite *storage.SQLiteStore, blobs *storage.BlobStore) *Dashboard {
	return &Dashboard{sqlite: sqlite, blobs: blobs}
}

// ServeAPI routes within /api/* to the appropriate handler.
func (d *Dashboard) ServeAPI(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/api/sessions":
		d.handleListSessions(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/sessions/") && strings.HasSuffix(r.URL.Path, "/calibration"):
		d.handleCalibration(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/sessions/") && strings.HasSuffix(r.URL.Path, "/causes"):
		d.handleCauses(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/sessions/"):
		d.handleSessionDetail(w, r)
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
	sessions, err := d.sqlite.ListSessions(50, 0)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"sessions": sessions})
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
		"session_id":  id,
		"calibration": calib.Summarize(turns),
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

// handlePromptDiff returns the prompt-visible diff for a turn. It follows the
// DAG parent when available so a branch is compared with the turn it actually
// extends, not blindly with turnNumber-1.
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
	requestID := "req_" + strings.TrimPrefix(sessionID, "sess_") + "_" + strconv.Itoa(turnNum)
	if node, err := d.sqlite.GetNode(requestID); err == nil && node.ParentID != "" {
		if parent, err := d.sqlite.GetNode(node.ParentID); err == nil {
			prevTurn = parent.TurnNumber
		}
	}

	w.Header().Set("Content-Type", "application/json")
	if prevTurn <= 0 || prevTurn == turnNum {
		_, _ = w.Write([]byte("null"))
		return
	}

	prevRaw, err := d.blobs.Load(sessionID, prevTurn, "raw")
	if err != nil {
		http.Error(w, "previous turn blob not found", http.StatusNotFound)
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
