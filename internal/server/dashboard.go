package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/ChenXu233/Chiral-Recall/internal/diff"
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
	case strings.HasPrefix(r.URL.Path, "/api/sessions/"):
		d.handleSessionDetail(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/turns/") && strings.HasSuffix(r.URL.Path, "/optimized-diff"):
		d.handleOptimizedDiff(w, r)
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
		json.NewEncoder(w).Encode(map[string]interface{}{"diff": nil, "message": "first turn, no previous to diff against"})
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
		json.NewEncoder(w).Encode(map[string]interface{}{
			"diff":    nil,
			"message": "no optimization applied",
		})
		return
	}

	result := diff.GenerateDiff(rawBlob, optBlob)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}
