package cache

import (
	"testing"
	"time"
)

func TestInsertAndLookup(t *testing.T) {
	tree := New()
	now := time.Now()

	tree.Insert([]byte(`openai::{"model":"gpt-4"`), "ses_001", 1, now)

	// exact match
	val, turn, ok := tree.Lookup([]byte(`openai::{"model":"gpt-4"`))
	if !ok {
		t.Fatal("expected exact match")
	}
	if val != "ses_001" || turn != 1 {
		t.Fatalf("expected ses_001/1, got %s/%d", val, turn)
	}

	// no match
	_, _, ok = tree.Lookup([]byte("nonexistent"))
	if ok {
		t.Fatal("expected no match")
	}
}

func TestLCP(t *testing.T) {
	tree := New()
	now := time.Now()

	tree.Insert([]byte(`openai::{"model":"gpt-4"`), "ses_001", 1, now)
	tree.Insert([]byte(`openai::{"model":"gpt-4","temperature":0.7`), "ses_002", 2, now)

	// LCP should match the shorter prefix
	candidates, matchLen := tree.LCP([]byte(`openai::{"model":"gpt-4","temperature":0.7,"messages":[]}`))
	if matchLen == 0 || len(candidates) == 0 {
		t.Fatal("expected LCP to match")
	}
	if matchLen < 20 {
		t.Fatalf("expected matchLen >= 20, got %d", matchLen)
	}

	// Exact LCP (key that is a prefix of the search)
	candidates, matchLen = tree.LCP([]byte(`openai::{"model":"gpt-4"`))
	if matchLen == 0 {
		t.Fatal("expected LCP match for exact prefix")
	}
}

func TestRemoveExpired(t *testing.T) {
	tree := New()
	now := time.Now()

	tree.Insert([]byte("key1"), "ses_001", 1, now.Add(-10*time.Minute)) // old
	tree.Insert([]byte("key2"), "ses_002", 1, now)                       // recent

	removed := tree.RemoveExpired(5*time.Minute, now) // TTL=5min
	if removed != 1 {
		t.Fatalf("expected 1 removed, got %d", removed)
	}
	if tree.Len() != 1 {
		t.Fatalf("expected 1 remaining, got %d", tree.Len())
	}

	// ses_001 should be gone, ses_002 should remain
	_, _, ok := tree.Lookup([]byte("key2"))
	if !ok {
		t.Fatal("key2 should still exist")
	}
}

func TestEmptyTree(t *testing.T) {
	tree := New()

	// lookup on empty tree
	_, _, ok := tree.Lookup([]byte("anything"))
	if ok {
		t.Fatal("expected no match on empty tree")
	}

	// LCP on empty tree
	candidates, matchLen := tree.LCP([]byte("anything"))
	if len(candidates) != 0 || matchLen != 0 {
		t.Fatal("expected no candidates from empty tree")
	}

	// RemoveExpired on empty tree
	removed := tree.RemoveExpired(5*time.Minute, time.Now())
	if removed != 0 {
		t.Fatalf("expected 0 removed from empty tree, got %d", removed)
	}

	// Len on empty tree
	if tree.Len() != 0 {
		t.Fatalf("expected Len() == 0, got %d", tree.Len())
	}
}

func TestDuplicateInsert(t *testing.T) {
	tree := New()
	now := time.Now()

	tree.Insert([]byte("key"), "ses_001", 1, now)
	tree.Insert([]byte("key"), "ses_002", 2, now.Add(1*time.Second))

	// should have been updated
	val, turn, ok := tree.Lookup([]byte("key"))
	if !ok {
		t.Fatal("expected match after duplicate insert")
	}
	if val != "ses_002" || turn != 2 {
		t.Fatalf("expected ses_002/2, got %s/%d", val, turn)
	}

	if tree.Len() != 1 {
		t.Fatalf("expected Len() == 1 after duplicate, got %d", tree.Len())
	}
}

func TestSingleNode(t *testing.T) {
	tree := New()
	now := time.Now()

	tree.Insert([]byte("single"), "ses_001", 1, now)

	if tree.Len() != 1 {
		t.Fatalf("expected Len() == 1, got %d", tree.Len())
	}

	val, turn, ok := tree.Lookup([]byte("single"))
	if !ok || val != "ses_001" || turn != 1 {
		t.Fatalf("expected ses_001/1, got %s/%d", val, turn)
	}
}

func TestMultipleKeys(t *testing.T) {
	tree := New()
	now := time.Now()

	keys := []struct {
		key        string
		sessionID  string
		turnNumber int
	}{
		{"openai::{\"model\":\"gpt-4\"}", "ses_001", 1},
		{"openai::{\"model\":\"gpt-4\",\"temperature\":0.7}", "ses_002", 2},
		{"anthropic::{\"model\":\"claude-3\"}", "ses_003", 1},
		{"anthropic::{\"model\":\"claude-3\",\"max_tokens\":4096}", "ses_004", 2},
	}

	for _, k := range keys {
		tree.Insert([]byte(k.key), k.sessionID, k.turnNumber, now)
	}

	if tree.Len() != len(keys) {
		t.Fatalf("expected Len() == %d, got %d", len(keys), tree.Len())
	}

	for _, k := range keys {
		val, turn, ok := tree.Lookup([]byte(k.key))
		if !ok {
			t.Fatalf("expected match for %q", k.key)
		}
		if val != k.sessionID || turn != k.turnNumber {
			t.Fatalf("for %q: expected %s/%d, got %s/%d", k.key, k.sessionID, k.turnNumber, val, turn)
		}
	}
}

func TestLCPWithBranching(t *testing.T) {
	tree := New()
	now := time.Now()

	// Insert keys that share long prefixes
	tree.Insert([]byte("abcdef"), "ses_001", 1, now)
	tree.Insert([]byte("abcxyz"), "ses_002", 1, now)
	tree.Insert([]byte("abc123"), "ses_003", 1, now)

	// LCP with a key that shares "abc" then diverges
	candidates, matchLen := tree.LCP([]byte("abc999"))
	if matchLen != 3 {
		t.Fatalf("expected matchLen 3 for 'abc' prefix, got %d", matchLen)
	}
	if len(candidates) != 3 {
		t.Fatalf("expected 3 candidates, got %d", len(candidates))
	}

	// LCP with a key that matches exactly one
	candidates, matchLen = tree.LCP([]byte("abcdef"))
	if matchLen != 6 {
		t.Fatalf("expected matchLen 6 for exact key, got %d", matchLen)
	}
}

func TestRemoveExpiredMultiple(t *testing.T) {
	tree := New()
	now := time.Now()

	// Insert with various ages
	tree.Insert([]byte("fresh1"), "ses_001", 1, now)
	tree.Insert([]byte("fresh2"), "ses_002", 1, now)
	tree.Insert([]byte("stale1"), "ses_003", 1, now.Add(-10*time.Minute))
	tree.Insert([]byte("stale2"), "ses_004", 1, now.Add(-20*time.Minute))
	tree.Insert([]byte("border"), "ses_005", 1, now.Add(-5*time.Minute)) // exactly at TTL boundary

	removed := tree.RemoveExpired(5*time.Minute, now) // TTL=5min
	if removed != 2 {
		t.Fatalf("expected 2 removed (stale1, stale2), got %d", removed)
	}
	if tree.Len() != 3 {
		t.Fatalf("expected 3 remaining, got %d", tree.Len())
	}
}

func TestRemoveExpiredEmptyTree(t *testing.T) {
	tree := New()
	removed := tree.RemoveExpired(time.Minute, time.Now())
	if removed != 0 {
		t.Fatalf("expected 0 removed from empty tree, got %d", removed)
	}
}

func TestLCPNoMatch(t *testing.T) {
	tree := New()
	now := time.Now()

	tree.Insert([]byte("aaaa"), "ses_001", 1, now)
	tree.Insert([]byte("bbbb"), "ses_002", 1, now)

	// No prefix match
	candidates, matchLen := tree.LCP([]byte("cccc"))
	if matchLen != 0 {
		t.Fatalf("expected matchLen 0, got %d", matchLen)
	}
	if len(candidates) != 0 {
		t.Fatalf("expected 0 candidates, got %d", len(candidates))
	}
}

func TestLCPExactLeaf(t *testing.T) {
	tree := New()
	now := time.Now()

	tree.Insert([]byte("exactkey"), "ses_001", 1, now)

	// LCP with the exact key should return the leaf
	candidates, matchLen := tree.LCP([]byte("exactkey"))
	if matchLen != 8 {
		t.Fatalf("expected matchLen 8, got %d", matchLen)
	}
	if len(candidates) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(candidates))
	}
	if candidates[0].SessionID != "ses_001" {
		t.Fatalf("expected ses_001, got %s", candidates[0].SessionID)
	}
}
