package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/attrib"
	"github.com/ChenXu233/Chiral-Recall/internal/cache"
	"github.com/ChenXu233/Chiral-Recall/internal/cacheunit"
	"github.com/ChenXu233/Chiral-Recall/internal/calib"
	"github.com/ChenXu233/Chiral-Recall/internal/cause"
	"github.com/ChenXu233/Chiral-Recall/internal/optimizer"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
)

// TestCacheUnitKindsAndCalibrationAPI runs a two-turn conversation against a
// provider that reports usage and checks that every unit kind is recorded, the
// prediction names its unit, and the calibration endpoint reflects both turns.
func TestCacheUnitKindsAndCalibrationAPI(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		promptTokens, cached := 100, 0
		if calls > 1 {
			promptTokens, cached = 150, 100
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"x","usage":{"prompt_tokens":%d,"completion_tokens":20,"prompt_cache_hit_tokens":%d,"prompt_cache_miss_tokens":%d}}`,
			promptTokens, cached, promptTokens-cached)
	}))
	defer upstream.Close()

	blobs := storage.NewBlobStore(t.TempDir())
	store, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	tree := cache.New()
	proxy := NewProxy(attrib.New(tree, blobs), tree, blobs, store, optimizer.New(), ProxyConfig{
		UpstreamURL:  upstream.URL,
		TTL:          time.Hour,
		UnitTTL:      time.Hour,
		UnitInterval: 40,
	})
	t.Cleanup(func() { _ = store.Close() })
	t.Cleanup(proxy.WaitForBackfill)
	server := httptest.NewServer(NewHandler(proxy, NewDashboard(store, blobs), nil))
	defer server.Close()

	system := strings.Repeat("system ", 20)
	payload1 := `{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"}]}`
	payload2 := `{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`

	for i, payload := range []string{payload1, payload2} {
		resp, body := postJSON(t, server.URL+"/v1/chat/completions", payload, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("turn %d failed: %d %s", i+1, resp.StatusCode, body)
		}
		// Wait for this turn's backfill before sending the next one: the output
		// boundary of turn N needs turn N's completion tokens.
		sessions, err := store.ListSessions(10, 0)
		if err != nil || len(sessions) != 1 {
			t.Fatalf("expected one session, got %d (%v)", len(sessions), err)
		}
		waitForTurns(t, store, sessions[0].ID, i+1)
	}

	sessions, err := store.ListSessions(10, 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("expected one session, got %d (%v)", len(sessions), err)
	}
	sessionID := sessions[0].ID

	units, err := store.ListUnits("openai", "deepseek-chat", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[cacheunit.Kind]int{}
	outputEndAnchored := 0
	for _, unit := range units {
		kinds[unit.Kind]++
		if unit.Kind == cacheunit.KindOutputEnd && unit.TokenLen == 120 && unit.Confidence == cacheunit.Anchored {
			outputEndAnchored++
		}
	}
	if kinds[cacheunit.KindRequestEnd] != 2 {
		t.Fatalf("expected two request_end units, got %+v", kinds)
	}
	if outputEndAnchored != 1 {
		t.Fatalf("expected one anchored output_end unit of 120 tokens, got %+v", kinds)
	}
	if kinds[cacheunit.KindFixedInterval] < 2 {
		t.Fatalf("expected fixed-interval units, got %+v", kinds)
	}

	turns := waitForTurns(t, store, sessionID, 2)
	if turns[1].PredictedHitTokens != 100 {
		t.Fatalf("turn2 prediction should be 100, got %d", turns[1].PredictedHitTokens)
	}
	if turns[1].PredictedUnitKind != string(cacheunit.KindRequestEnd) {
		t.Fatalf("turn2 should predict from a request_end unit, got %q", turns[1].PredictedUnitKind)
	}

	resp, err := http.Get(server.URL + "/api/sessions/" + sessionID + "/calibration")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("calibration endpoint failed: %d %s", resp.StatusCode, body)
	}
	var payload struct {
		SessionID   string      `json:"session_id"`
		Calibration calib.Stats `json:"calibration"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode calibration response: %v (%s)", err, body)
	}
	stats := payload.Calibration
	if payload.SessionID != sessionID {
		t.Fatalf("calibration session mismatch: %q", payload.SessionID)
	}
	if stats.Turns != 2 || stats.ObservedTurns != 2 {
		t.Fatalf("calibration turn counts wrong: %+v", stats)
	}
	if stats.PredictedHitTokens != 100 || stats.ActualHitTokens != 100 {
		t.Fatalf("calibration token totals wrong: %+v", stats)
	}
	if stats.ExactTurns != 2 || stats.HitAccuracy != 1 || stats.Coverage != 1 {
		t.Fatalf("calibration accuracy wrong: %+v", stats)
	}
	if stats.ByKind[string(cacheunit.KindRequestEnd)] == nil {
		t.Fatalf("expected request_end breakdown, got %+v", stats.ByKind)
	}

	if turns[0].CacheReason != "first_turn" {
		t.Fatalf("turn1 reason should be first_turn, got %q", turns[0].CacheReason)
	}
	if turns[1].CacheReason != "partial_hit" {
		t.Fatalf("turn2 reason should be partial_hit (100 of 150 tokens cached), got %q", turns[1].CacheReason)
	}
	if turns[1].PromptDiffKind != "append_only" {
		t.Fatalf("turn2 prompt diff should be append_only, got %q", turns[1].PromptDiffKind)
	}

	causeBody := getJSON(t, server.URL+"/api/sessions/"+sessionID+"/causes")
	var causePayload struct {
		Causes cause.Summary `json:"causes"`
	}
	if err := json.Unmarshal(causeBody, &causePayload); err != nil {
		t.Fatalf("decode cause response: %v (%s)", err, causeBody)
	}
	causes := causePayload.Causes
	if causes.Turns != 2 || causes.ObservedTurns != 2 || causes.PartialHitTurns != 1 || causes.FirstTurnTurns != 1 {
		t.Fatalf("cause counts wrong: %+v", causes)
	}
	if causes.WastedTokens != 50 {
		t.Fatalf("expected the 50 uncached tokens of turn2 as waste, got %d", causes.WastedTokens)
	}
	if len(causes.Buckets) != 2 {
		t.Fatalf("expected partial_hit and first_turn buckets, got %+v", causes.Buckets)
	}
	if causes.Buckets[0].Reason != "partial_hit" || causes.Buckets[0].WastedTokens != 50 {
		t.Fatalf("ranking should lead with the partial hit, got %+v", causes.Buckets)
	}
}

// TestProviderSideCause checks that an append-only turn with no provider hit is
// blamed on the provider, not on a prompt change.
func TestProviderSideCause(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","usage":{"prompt_tokens":100,"completion_tokens":10,"prompt_cache_hit_tokens":0,"prompt_cache_miss_tokens":100}}`))
	}))
	defer upstream.Close()

	blobs := storage.NewBlobStore(t.TempDir())
	store, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	tree := cache.New()
	proxy := NewProxy(attrib.New(tree, blobs), tree, blobs, store, optimizer.New(), ProxyConfig{
		UpstreamURL: upstream.URL,
		TTL:         time.Hour,
		UnitTTL:     time.Hour,
	})
	t.Cleanup(func() { _ = store.Close() })
	t.Cleanup(proxy.WaitForBackfill)
	server := httptest.NewServer(NewHandler(proxy, NewDashboard(store, blobs), nil))
	defer server.Close()

	system := strings.Repeat("system ", 20)
	payloads := []string{
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"}]}`,
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`,
	}
	for i, payload := range payloads {
		resp, body := postJSON(t, server.URL+"/v1/chat/completions", payload, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("turn %d failed: %d %s", i+1, resp.StatusCode, body)
		}
		sessions, err := store.ListSessions(10, 0)
		if err != nil || len(sessions) != 1 {
			t.Fatalf("expected one session, got %d (%v)", len(sessions), err)
		}
		waitForTurns(t, store, sessions[0].ID, i+1)
	}

	sessions, err := store.ListSessions(10, 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("expected one session, got %d (%v)", len(sessions), err)
	}
	turns := waitForTurns(t, store, sessions[0].ID, 2)
	if turns[1].PromptDiffKind != "append_only" {
		t.Fatalf("turn2 prompt diff should be append_only, got %q", turns[1].PromptDiffKind)
	}
	if turns[1].CacheReason != "provider_side" {
		t.Fatalf("turn2 reason should be provider_side, got %q", turns[1].CacheReason)
	}

	causeBody := getJSON(t, server.URL+"/api/sessions/"+sessions[0].ID+"/causes")
	var causePayload struct {
		Causes cause.Summary `json:"causes"`
	}
	if err := json.Unmarshal(causeBody, &causePayload); err != nil {
		t.Fatalf("decode cause response: %v (%s)", err, causeBody)
	}
	causes := causePayload.Causes
	if causes.WastedTokens != 100 {
		t.Fatalf("expected 100 wasted tokens, got %d", causes.WastedTokens)
	}
	if len(causes.Buckets) == 0 || causes.Buckets[0].Reason != "provider_side" || causes.Buckets[0].WastedTokens != 100 {
		t.Fatalf("ranking should lead with provider_side, got %+v", causes.Buckets)
	}
}

// getJSON fetches a URL and fails the test when the response is not 200.
func getJSON(t *testing.T, url string) []byte {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d %s", url, resp.StatusCode, body)
	}
	return body
}
