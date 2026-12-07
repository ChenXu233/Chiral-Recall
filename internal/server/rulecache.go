package server

import (
	"sync"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/cacherule"
	"github.com/ChenXu233/Chiral-Recall/internal/reverse"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
)

// ruleCache keeps the deployment-wide cache rule for each provider/model pair
// so the hot path does not re-read every session on every request.
//
// The rule only gates prediction, so a stale value costs a slightly wrong
// prediction, never a wrong request: nothing here rewrites a prompt.
type ruleCache struct {
	mu        sync.Mutex
	entries   map[string]ruleEntry
	ttl       time.Duration
	lastSweep time.Time
}

type ruleEntry struct {
	rule        cacherule.Rule
	inference   reverse.Inference
	refreshedAt time.Time
}

func newRuleCache(ttl time.Duration) *ruleCache {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &ruleCache{entries: map[string]ruleEntry{}, ttl: ttl}
}

func ruleKey(provider, model string) string {
	return provider + "\x00" + model
}

// effective returns the rule for a provider/model pair, computing it from the
// stored sessions when the cached copy is stale. It never fails the caller: on
// a storage error the static rule (or an empty one) is used instead.
func (c *ruleCache) effective(store *storage.SQLiteStore, blobs *storage.BlobStore, provider, model string, now time.Time) cacherule.Rule {
	key := ruleKey(provider, model)
	if c == nil {
		rule, _ := cacherule.Lookup(provider, model)
		return rule
	}
	c.mu.Lock()
	entry, ok := c.entries[key]
	c.mu.Unlock()
	if ok && now.Sub(entry.refreshedAt) < c.ttl {
		return entry.rule
	}

	rule := c.compute(store, blobs, provider, model)

	c.mu.Lock()
	c.entries[key] = ruleEntry{rule: rule, inference: entry.inference, refreshedAt: now}
	c.mu.Unlock()
	return rule
}

// compute aggregates recent sessions that share the provider/model pair. The
// session cap keeps this bounded: a busy deployment with thousands of sessions
// must not turn one cache miss into a table scan.
func (c *ruleCache) compute(store *storage.SQLiteStore, blobs *storage.BlobStore, provider, model string) cacherule.Rule {
	rule, _ := cacherule.Lookup(provider, model)
	if store == nil || blobs == nil {
		return rule
	}
	sessions, err := store.ListSessions(ruleCacheSessionCap, 0)
	if err != nil {
		return rule
	}
	var parts []reverse.Inference
	for _, session := range sessions {
		if session.Model != model {
			continue
		}
		turns, err := store.GetSessionTurns(session.ID)
		if err != nil {
			continue
		}
		inference, _ := sessionInference(store, blobs, session, turns)
		if inference.Samples == 0 {
			continue
		}
		parts = append(parts, inference)
	}
	if len(parts) == 0 {
		return rule
	}
	merged := reverse.Merge(provider, model, parts)
	return rule.WithInferred(merged.BlockUpperTokens, 0)
}

// ruleCacheSessionCap bounds how many recent sessions one refresh reads.
const ruleCacheSessionCap = 20
