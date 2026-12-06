package attrib

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/cache"
	"github.com/ChenXu233/Chiral-Recall/internal/promptview"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

func setupTestAttributor(t *testing.T) (*Attributor, *cache.RadixTree, *storage.BlobStore) {
	t.Helper()
	tree := cache.New()
	blobs := storage.NewBlobStore(t.TempDir())
	a := New(tree, blobs)
	return a, tree, blobs
}

// insertTestTurn serializes a request, inserts it into the radix tree, and
// persists the request in blob storage so the Attributor can load it for
// content-set comparison.
func insertTestTurn(t *testing.T, tree *cache.RadixTree, blobs *storage.BlobStore, req *types.Request, sessID string, turnNum int) {
	t.Helper()

	key := promptview.FromRequest(req).Canonical()
	tree.Insert(key, sessID, turnNum, time.Now())

	data, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	if _, err := blobs.Save(sessID, turnNum, "request", data); err != nil {
		t.Fatalf("save request blob: %v", err)
	}
	if _, err := blobs.Save(sessID, turnNum, "canonical", key); err != nil {
		t.Fatalf("save canonical blob: %v", err)
	}
}

// ---------------------------------------------------------------------------
// NGramSimilarity tests
// ---------------------------------------------------------------------------

func TestNGramSimilarity_ExactMatch(t *testing.T) {
	sim := NGramSimilarity("hello world", "hello world", 3)
	if sim != 1.0 {
		t.Errorf("exact match: got %f, want 1.0", sim)
	}
}

func TestNGramSimilarity_NoMatch(t *testing.T) {
	sim := NGramSimilarity("abcde", "fghij", 3)
	if sim != 0.0 {
		t.Errorf("no overlap: got %f, want 0.0", sim)
	}
}

func TestNGramSimilarity_PartialMatch(t *testing.T) {
	// "hello" 5-grams: {"hello"}
	// "hallo" 5-grams: {"hallo"}
	// No overlap with n=5
	sim := NGramSimilarity("hello", "hallo", 5)
	if sim != 0.0 {
		t.Errorf("no 5-gram overlap: got %f, want 0.0", sim)
	}

	// With n=2: "hello" → {he,el,ll,lo}, "hallo" → {ha,al,ll,lo}
	// Intersection: {ll, lo} = 2, Union: {he,el,ll,lo,ha,al} = 6
	// Similarity: 2/6 ≈ 0.333
	sim = NGramSimilarity("hello", "hallo", 2)
	expected := 2.0 / 6.0
	if math.Abs(sim-expected) > 1e-9 {
		t.Errorf("n=2 partial: got %f, want %f", sim, expected)
	}
}

func TestNGramSimilarity_EmptyStrings(t *testing.T) {
	sim := NGramSimilarity("", "", 3)
	if sim != 1.0 {
		t.Errorf("both empty: got %f, want 1.0", sim)
	}

	sim = NGramSimilarity("hello", "", 3)
	if sim != 0.0 {
		t.Errorf("one empty: got %f, want 0.0", sim)
	}
}

func TestNGramSimilarity_ShortString(t *testing.T) {
	// "ab" with n=3 → no valid grams, both sides empty → 1.0
	sim := NGramSimilarity("ab", "xy", 3)
	if sim != 1.0 {
		t.Errorf("both short: got %f, want 1.0", sim)
	}

	sim = NGramSimilarity("abc", "def", 3)
	// "abc" → {abc}, "def" → {def}, intersection=0, union=2 → 0.0
	if sim != 0.0 {
		t.Errorf("short no overlap: got %f, want 0.0", sim)
	}
}

func TestNGramSimilarity_InvalidN(t *testing.T) {
	sim := NGramSimilarity("hello", "hello", 0)
	if sim != 0.0 {
		t.Errorf("n=0: got %f, want 0.0", sim)
	}

	sim = NGramSimilarity("hello", "hello", -1)
	if sim != 0.0 {
		t.Errorf("n=-1: got %f, want 0.0", sim)
	}
}

func TestNGramSimilarity_DateLikeChange(t *testing.T) {
	// Simulate timestamp change: only the date digits differ
	a := "Today is 2024-01-01, a wonderful day for testing."
	b := "Today is 2024-01-02, a wonderful day for testing."

	// With n=5, most n-grams overlap; only those spanning the date digit differ
	sim := NGramSimilarity(a, b, 5)
	if sim < 0.80 {
		t.Errorf("date change: n-gram similarity %f should be >= 0.80", sim)
	}
}

// ---------------------------------------------------------------------------
// ContentSet extraction tests (unit-level)
// ---------------------------------------------------------------------------

func TestExcludeLastUserMessage_NoUserMessage(t *testing.T) {
	msgs := []types.Message{
		{Role: "assistant", Content: "hello"},
		{Role: "assistant", Content: "world"},
	}
	result := excludeLastUserMessage(msgs)
	if len(result) != 2 {
		t.Errorf("expected 2 messages, got %d", len(result))
	}
}

func TestExcludeLastUserMessage_LastIsUser(t *testing.T) {
	msgs := []types.Message{
		{Role: "user", Content: "first"},
		{Role: "assistant", Content: "reply"},
		{Role: "user", Content: "last"},
	}
	result := excludeLastUserMessage(msgs)
	if len(result) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(result))
	}
	if result[0].Role != "user" || result[0].Content != "first" {
		t.Errorf("expected first message preserved")
	}
	if result[1].Role != "assistant" || result[1].Content != "reply" {
		t.Errorf("expected assistant message preserved")
	}
}

func TestExcludeLastUserMessage_SingleUserMessage(t *testing.T) {
	msgs := []types.Message{
		{Role: "user", Content: "only"},
	}
	result := excludeLastUserMessage(msgs)
	if len(result) != 0 {
		t.Errorf("expected 0 messages, got %d", len(result))
	}
}

// ---------------------------------------------------------------------------
// Full three-stage attribution tests
// ---------------------------------------------------------------------------

// TestAttribution_SameSession_NewMessage verifies Stage 1:
// Long LCP with single candidate → attribute to existing session.
func TestAttribution_SameSession_NewMessage(t *testing.T) {
	a, tree, blobs := setupTestAttributor(t)

	// Build a request with enough content to exceed the 200-byte LCP threshold.
	// JSON preamble is ~50 bytes, so ~160 bytes of system content is sufficient.
	longSystem := strings.Repeat("A", 180)

	req1 := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   longSystem,
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
			{Role: "assistant", Content: "Hi there!"},
		},
	}

	sessID := "sess-newmsg"
	insertTestTurn(t, tree, blobs, req1, sessID, 1)

	// New request: same system + existing messages + a new user message.
	req2 := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   longSystem,
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
			{Role: "assistant", Content: "Hi there!"},
			{Role: "user", Content: "What's the weather?"},
		},
	}

	sID, turnNum, isNew, diffType, err := a.Attribute(req2)
	if err != nil {
		t.Fatalf("Attribute failed: %v", err)
	}
	if sID != sessID {
		t.Errorf("sessionID = %q, want %q", sID, sessID)
	}
	if turnNum != 2 {
		t.Errorf("turnNumber = %d, want 2", turnNum)
	}
	if isNew {
		t.Errorf("expected existing session, got new")
	}
	if diffType != "" {
		t.Errorf("expected empty diffType, got %q", diffType)
	}
}

// TestAttribution_ToolsReordered verifies Stage 2:
// Multiple LCP candidates, content-set hashes (multiset) match despite tool
// reordering → attribute to existing session.
func TestAttribution_ToolsReordered(t *testing.T) {
	a, tree, blobs := setupTestAttributor(t)

	// Long shared prefix so LCP returns multiple candidates at the branching point.
	longSystem := strings.Repeat("A", 200)

	// Session A: tools [get_weather, get_time]
	sessA := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   longSystem,
		Messages: []types.Message{
			{Role: "user", Content: "use tools A"},
		},
		Tools: []types.Tool{
			{Name: "get_weather", Schema: json.RawMessage(`{"type":"object"}`)},
			{Name: "get_time", Schema: json.RawMessage(`{"type":"object"}`)},
		},
	}
	insertTestTurn(t, tree, blobs, sessA, "sess-toolsA", 1)

	// Session B: different tools — ensures LCP returns >1 candidate
	sessB := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   longSystem,
		Messages: []types.Message{
			{Role: "user", Content: "use tools B"},
		},
		Tools: []types.Tool{
			{Name: "search", Schema: json.RawMessage(`{"type":"object"}`)},
		},
	}
	insertTestTurn(t, tree, blobs, sessB, "sess-toolsB", 1)

	// New request: messages differ from both sessions (so LCP branches), but
	// tools are the same as sessA's (just reordered) and the historical
	// messages (after excluding the last user message) match sessA's.
	reqNew := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   longSystem,
		Messages: []types.Message{
			{Role: "user", Content: "use tools A"},
			{Role: "user", Content: "new query"},
		},
		Tools: []types.Tool{
			{Name: "get_time", Schema: json.RawMessage(`{"type":"object"}`)},
			{Name: "get_weather", Schema: json.RawMessage(`{"type":"object"}`)},
		},
	}

	sID, turnNum, isNew, diffType, err := a.Attribute(reqNew)
	if err != nil {
		t.Fatalf("Attribute failed: %v", err)
	}
	if sID != "sess-toolsA" {
		t.Errorf("sessionID = %q, want %q", sID, "sess-toolsA")
	}
	if turnNum != 2 {
		t.Errorf("turnNumber = %d, want 2", turnNum)
	}
	if isNew {
		t.Errorf("expected existing session, got new")
	}
	if diffType != "" {
		t.Errorf("expected empty diffType, got %q", diffType)
	}
}

// TestAttribution_TimestampChange verifies Stage 3:
// Multiple LCP candidates, 2/3 content hashes match, n-gram on the mismatched
// system segment ≥ 0.80 → attribute with diff_type="dynamic_content".
func TestAttribution_TimestampChange(t *testing.T) {
	a, tree, blobs := setupTestAttributor(t)

	// System differs only in a date near the end; long enough prefix for LCP.
	longPrefix := strings.Repeat("A", 180)
	systemA := longPrefix + "Today is 2024-01-01"
	systemNew := longPrefix + "Today is 2024-01-02"

	// Session A: same provider/model, messages with last-assistant so content
	// set matches the new request's historical portion.
	sessA := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   systemA,
		Messages: []types.Message{
			{Role: "user", Content: "tell me about the date"},
			{Role: "assistant", Content: "The date is important"},
		},
		Tools: []types.Tool{
			{Name: "get_date", Schema: json.RawMessage(`{"type":"object"}`)},
		},
	}
	insertTestTurn(t, tree, blobs, sessA, "sess-date", 1)

	// Session B: different messages so LCP branches, ensuring multiple candidates.
	sessB := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   systemA,
		Messages: []types.Message{
			{Role: "user", Content: "something completely different"},
		},
		Tools: []types.Tool{
			{Name: "other_tool", Schema: json.RawMessage(`{"type":"object"}`)},
		},
	}
	insertTestTurn(t, tree, blobs, sessB, "sess-other", 1)

	// New request: same historical content as sessA, tools match, but system
	// changed (date). Stage 3 n-gram should match.
	reqNew := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   systemNew,
		Messages: []types.Message{
			{Role: "user", Content: "tell me about the date"},
			{Role: "assistant", Content: "The date is important"},
			{Role: "user", Content: "check the new date"},
		},
		Tools: []types.Tool{
			{Name: "get_date", Schema: json.RawMessage(`{"type":"object"}`)},
		},
	}

	sID, turnNum, isNew, diffType, err := a.Attribute(reqNew)
	if err != nil {
		t.Fatalf("Attribute failed: %v", err)
	}
	if sID != "sess-date" {
		t.Errorf("sessionID = %q, want %q", sID, "sess-date")
	}
	if turnNum != 2 {
		t.Errorf("turnNumber = %d, want 2", turnNum)
	}
	if isNew {
		t.Errorf("expected existing session, got new")
	}
	if diffType != "dynamic_content" {
		t.Errorf("expected diffType %q, got %q", "dynamic_content", diffType)
	}
}

// TestAttribution_DifferentSession verifies Stage 1 filter:
// Short LCP (< 200) → new session created.
func TestAttribution_DifferentSession(t *testing.T) {
	a, tree, blobs := setupTestAttributor(t)

	// Existing session with one turn.
	req1 := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   "You are a math tutor.",
		Messages: []types.Message{
			{Role: "user", Content: "Solve 2+2"},
		},
	}
	insertTestTurn(t, tree, blobs, req1, "sess-math", 1)

	// Completely different request — short/small system, different content.
	req2 := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   "Write poetry.",
		Messages: []types.Message{
			{Role: "user", Content: "Write a haiku about Go"},
		},
	}

	sID, turnNum, isNew, diffType, err := a.Attribute(req2)
	if err != nil {
		t.Fatalf("Attribute failed: %v", err)
	}
	if sID == "sess-math" {
		t.Errorf("expected new session, got existing %q", sID)
	}
	if turnNum != 1 {
		t.Errorf("expected turnNumber 1 for new session, got %d", turnNum)
	}
	if !isNew {
		t.Errorf("expected isNew=true, got false")
	}
	if diffType != "" {
		t.Errorf("expected empty diffType for new session, got %q", diffType)
	}
}

// TestAttribution_ModelSwitch verifies that switching models creates a new
// session because the serialized key differs early (model is in the prefix).
func TestAttribution_ModelSwitch(t *testing.T) {
	a, tree, blobs := setupTestAttributor(t)

	// Warm up the tree with a gpt-4 request.
	req1 := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   strings.Repeat("A", 200),
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
		},
	}
	insertTestTurn(t, tree, blobs, req1, "sess-gpt4", 1)

	// Same system and messages, but different model.
	req2 := &types.Request{
		Provider: "openai",
		Model:    "gpt-3.5-turbo",
		System:   strings.Repeat("A", 200),
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
		},
	}

	sID, turnNum, isNew, _, err := a.Attribute(req2)
	if err != nil {
		t.Fatalf("Attribute failed: %v", err)
	}
	if sID == "sess-gpt4" {
		t.Errorf("expected new session after model switch, got %q", sID)
	}
	if turnNum != 1 {
		t.Errorf("expected turnNumber 1 for new session, got %d", turnNum)
	}
	if !isNew {
		t.Errorf("expected isNew=true, got false")
	}
}

// ---------------------------------------------------------------------------
// Edge case tests
// ---------------------------------------------------------------------------

func TestAttribution_ZeroSystem(t *testing.T) {
	a, tree, blobs := setupTestAttributor(t)

	req1 := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   strings.Repeat("Z", 200),
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
		},
	}
	sessID := "sess-zerosys"
	insertTestTurn(t, tree, blobs, req1, sessID, 1)

	// New message — same session
	req2 := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   strings.Repeat("Z", 200),
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
			{Role: "user", Content: "How are you?"},
		},
	}

	sID, turnNum, isNew, _, err := a.Attribute(req2)
	if err != nil {
		t.Fatalf("Attribute failed: %v", err)
	}
	if sID != sessID {
		t.Errorf("expected session %q, got %q", sessID, sID)
	}
	if turnNum != 2 {
		t.Errorf("expected turnNumber 2, got %d", turnNum)
	}
	if isNew {
		t.Errorf("expected existing session")
	}
}

func TestAttribution_NoTools(t *testing.T) {
	a, tree, blobs := setupTestAttributor(t)

	req1 := &types.Request{
		Provider: "anthropic",
		Model:    "claude-3-opus",
		System:   strings.Repeat("B", 200),
		Messages: []types.Message{
			{Role: "user", Content: "Hi"},
			{Role: "assistant", Content: "Hello!"},
		},
	}
	sessID := "sess-notools"
	insertTestTurn(t, tree, blobs, req1, sessID, 1)

	req2 := &types.Request{
		Provider: "anthropic",
		Model:    "claude-3-opus",
		System:   strings.Repeat("B", 200),
		Messages: []types.Message{
			{Role: "user", Content: "Hi"},
			{Role: "assistant", Content: "Hello!"},
			{Role: "user", Content: "New question"},
		},
	}

	sID, turnNum, isNew, _, err := a.Attribute(req2)
	if err != nil {
		t.Fatalf("Attribute failed: %v", err)
	}
	if sID != sessID {
		t.Errorf("expected session %q, got %q", sessID, sID)
	}
	if turnNum != 2 {
		t.Errorf("expected turnNumber 2, got %d", turnNum)
	}
	if isNew {
		t.Errorf("expected existing session")
	}
}

func TestAttribution_EmptyMessages(t *testing.T) {
	a := New(cache.New(), storage.NewBlobStore(t.TempDir()))

	// A request with no messages at all.
	req := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   "Hello",
	}

	_, _, isNew, _, err := a.Attribute(req)
	if err != nil {
		t.Fatalf("Attribute failed: %v", err)
	}
	if !isNew {
		t.Errorf("expected new session for first request")
	}
}

// ---------------------------------------------------------------------------
// Serialization consistency tests
// ---------------------------------------------------------------------------

func TestSerializeRequestCanonical_Deterministic(t *testing.T) {
	req := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   "You are helpful.",
		Messages: []types.Message{
			{Role: "user", Content: "Hi"},
		},
	}

	b1 := SerializeRequestCanonical(req)
	b2 := SerializeRequestCanonical(req)

	if string(b1) != string(b2) {
		t.Errorf("canonical serialization not deterministic")
	}
}

func TestContentSet_MultisetHashOrderIndependent(t *testing.T) {
	// Tools in one order
	req1 := &types.Request{
		Tools: []types.Tool{
			{Name: "alpha", Schema: json.RawMessage(`{"type":"object"}`)},
			{Name: "beta", Schema: json.RawMessage(`{"type":"object"}`)},
		},
	}
	// Tools in reversed order
	req2 := &types.Request{
		Tools: []types.Tool{
			{Name: "beta", Schema: json.RawMessage(`{"type":"object"}`)},
			{Name: "alpha", Schema: json.RawMessage(`{"type":"object"}`)},
		},
	}

	cs1 := extractCurrentContentSet(req1)
	cs2 := extractCurrentContentSet(req2)

	if cs1.ToolsHash != cs2.ToolsHash {
		t.Errorf("tools hash should be order-independent: %q != %q", cs1.ToolsHash, cs2.ToolsHash)
	}
}

func TestAttribution_EmptySystemString(t *testing.T) {
	a, tree, blobs := setupTestAttributor(t)

	// Empty system but long content elsewhere so key >= 200.
	req1 := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   "",
		Messages: []types.Message{
			{Role: "user", Content: strings.Repeat("X", 250)},
		},
	}
	sessID := "sess-empsys"
	insertTestTurn(t, tree, blobs, req1, sessID, 1)

	req2 := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   "",
		Messages: []types.Message{
			{Role: "user", Content: strings.Repeat("X", 250)},
			{Role: "user", Content: "next turn"},
		},
	}

	sID, turnNum, isNew, _, err := a.Attribute(req2)
	if err != nil {
		t.Fatalf("Attribute failed: %v", err)
	}
	if sID != sessID {
		t.Errorf("expected session %q, got %q", sessID, sID)
	}
	if turnNum != 2 {
		t.Errorf("expected turnNumber 2, got %d", turnNum)
	}
	if isNew {
		t.Errorf("expected existing session")
	}
}

func TestAttribution_NoToolsNoMessages(t *testing.T) {
	a, tree, blobs := setupTestAttributor(t)

	// Only provider, model, and system — no tools, no messages.
	req1 := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   strings.Repeat("S", 250),
	}
	sessID := "sess-bare"
	insertTestTurn(t, tree, blobs, req1, sessID, 1)

	// New request: same bare config. LCP should match via Stage 1.
	req2 := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   strings.Repeat("S", 250),
	}

	sID, turnNum, isNew, _, err := a.Attribute(req2)
	if err != nil {
		t.Fatalf("Attribute failed: %v", err)
	}
	// req2 serializes identically to req1 (no new content), so the tree
	// sees the existing key as identical — LCP returns the leaf.
	// Since matchLen >= 200 and single candidate, Stage 1 attributes.
	if sID != sessID {
		t.Errorf("expected session %q, got %q", sessID, sID)
	}
	if turnNum != 2 {
		t.Errorf("expected turnNumber 2, got %d", turnNum)
	}
	if isNew {
		t.Errorf("expected existing session")
	}
}

func TestAttribution_MultipleExistingSessions_NewSession(t *testing.T) {
	a, tree, blobs := setupTestAttributor(t)

	// Two sessions with long shared prefix and different message content
	// so LCP returns >1 candidate. New request matches none of them.
	longSys := strings.Repeat("M", 200)

	sessA := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   longSys,
		Messages: []types.Message{
			{Role: "user", Content: "session A query"},
		},
	}
	insertTestTurn(t, tree, blobs, sessA, "sess-multiA", 1)

	sessB := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   longSys,
		Messages: []types.Message{
			{Role: "user", Content: "session B query"},
		},
	}
	insertTestTurn(t, tree, blobs, sessB, "sess-multiB", 1)

	// Completely different request — different messages AND different tools.
	reqNew := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   longSys,
		Messages: []types.Message{
			{Role: "user", Content: "something completely new"},
			{Role: "user", Content: "and different"},
		},
		Tools: []types.Tool{
			{Name: "new_tool", Schema: json.RawMessage(`{"type":"object"}`)},
		},
	}

	// LCP returns both A and B (shared long prefix). Stage 2 fails for both.
	// Stage 3 also fails (n-gram on messages vs each session's messages).
	// New session created.
	sID, turnNum, isNew, _, err := a.Attribute(reqNew)
	if err != nil {
		t.Fatalf("Attribute failed: %v", err)
	}
	if sID == "sess-multiA" || sID == "sess-multiB" {
		t.Errorf("expected new session, got existing %q", sID)
	}
	if turnNum != 1 {
		t.Errorf("expected turnNumber 1 for new session, got %d", turnNum)
	}
	if !isNew {
		t.Errorf("expected isNew=true, got false")
	}
}

func TestAttribution_Stage3_Fails_Below_Threshold(t *testing.T) {
	a, tree, blobs := setupTestAttributor(t)

	// Two sessions with long shared prefix. New request's messages start with
	// a byte that does NOT match either session's first message byte, ensuring
	// the LCP returns multiple candidates.
	longSys := strings.Repeat("N", 200)

	sessA := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   longSys,
		Messages: []types.Message{
			{Role: "user", Content: "original stable message"},
		},
	}
	insertTestTurn(t, tree, blobs, sessA, "sess-stg3A", 1)

	sessB := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   longSys,
		Messages: []types.Message{
			{Role: "user", Content: "another session entirely"},
		},
	}
	insertTestTurn(t, tree, blobs, sessB, "sess-stg3B", 1)

	// New request: messages start with "z" which doesn't match 'o' (sessA)
	// or 'a' (sessB), so LCP returns both candidates.
	reqNew := &types.Request{
		Provider: "openai",
		Model:    "gpt-4",
		System:   longSys,
		Messages: []types.Message{
			{Role: "user", Content: "zzzzzzz different content"},
			{Role: "user", Content: "totally unrelated new query"},
		},
	}

	// System matches both, tools match (none), messages diverge at first byte.
	// For each candidate: 2/3 hashes match → Stage 3 on messages.
	// N-gram on messages should be < 0.80 → new session.
	sID, turnNum, isNew, _, err := a.Attribute(reqNew)
	if err != nil {
		t.Fatalf("Attribute failed: %v", err)
	}
	if sID == "sess-stg3A" || sID == "sess-stg3B" {
		t.Errorf("expected new session, got existing %q", sID)
	}
	if turnNum != 1 {
		t.Errorf("expected turnNumber 1 for new session, got %d", turnNum)
	}
	if !isNew {
		t.Errorf("expected isNew=true")
	}
}
