package server

import (
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/adapter"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// baselineSelection is the most recent actual-hit request that the optimizer
// may use as a prefix baseline, or the reason none is available.
type baselineSelection struct {
	Request *types.Request
	Turn    *types.Turn
	Reason  string
}

// findBaseline picks the newest turn with an actual cache hit whose cache unit
// is still inside the unit TTL. Predicted hits are never used: the optimizer
// must anchor on a prefix the provider really cached.
func findBaseline(store *storage.SQLiteStore, blobs *storage.BlobStore, sessionID, provider string, now time.Time, ttl time.Duration, beforeTurn int) baselineSelection {
	if store == nil || blobs == nil {
		return baselineSelection{Reason: "no storage"}
	}
	turns, err := store.GetSessionTurns(sessionID)
	if err != nil {
		return baselineSelection{Reason: "load turns failed"}
	}
	expired := false
	for i := len(turns) - 1; i >= 0; i-- {
		turn := turns[i]
		if beforeTurn > 0 && turn.TurnNumber >= beforeTurn {
			continue
		}
		if turn.CacheHit == nil || !*turn.CacheHit || turn.TokenUsage == nil {
			continue
		}
		if ttl > 0 && now.Sub(turn.Timestamp) > ttl {
			// Turns are ordered oldest to newest, so every remaining hit is
			// even older.
			expired = true
			break
		}
		raw, err := blobs.Load(sessionID, turn.TurnNumber, "raw")
		if err != nil {
			continue
		}
		req, err := adapter.Decode(provider, raw)
		if err != nil {
			continue
		}
		return baselineSelection{Request: req, Turn: turn}
	}
	if expired {
		return baselineSelection{Reason: "baseline unit expired"}
	}
	return baselineSelection{Reason: "no baseline with an actual cache hit"}
}

// unitTTL is the configured cache-unit TTL, defaulting to the same six hours
// the unit model uses.
func (p *Proxy) unitTTL() time.Duration {
	if p.config.UnitTTL > 0 {
		return p.config.UnitTTL
	}
	return 6 * time.Hour
}
