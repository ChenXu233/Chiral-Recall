package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/attrib"
	"github.com/ChenXu233/Chiral-Recall/internal/cache"
	"github.com/ChenXu233/Chiral-Recall/internal/optimizer"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
)

// TestReverseInferenceAndRepairAPI drives a DeepSeek-shaped conversation where
// the provider reports a hit on turn 2 and a fresh miss on turn 3, then checks
// that the reverse-inference and repair endpoints explain both from the same
// evidence the proxy stored.
func TestReverseInferenceAndRepairAPI(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		promptTokens, cached := 800, 0
		switch calls {
		case 2:
			promptTokens, cached = 900, 640
		case 3:
			promptTokens, cached = 1000, 0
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
	t.Cleanup(func() { _ = store.Close() })

	tree := cache.New()
	proxy := NewProxy(attrib.New(tree, blobs), tree, blobs, store, optimizer.New(), ProxyConfig{
		UpstreamURL:  upstream.URL,
		TTL:          time.Hour,
		UnitTTL:      time.Hour,
		UnitInterval: 0,
	})
	t.Cleanup(proxy.WaitForBackfill)
	server := httptest.NewServer(NewHandler(proxy, NewDashboard(store, blobs), nil))
	defer server.Close()

	system := strings.Repeat("stable system text ", 60)
	payloads := []string{
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"}]}`,
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`,
		// Turn 3 rewrites u2 mid-history: the unit A+B no longer applies.
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2 edited"}]}`,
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
	sessionID := sessions[0].ID

	var rulePayload struct {
		SessionID string `json:"session_id"`
		Family    string `json:"family"`
		Rule      struct {
			Provider string `json:"provider"`
			Family   string `json:"family"`
			Notes    []string
		} `json:"rule"`
		Effective struct {
			BlockTokens int `json:"block_tokens"`
		} `json:"effective"`
		Inferred struct {
			HitSamples        int      `json:"hit_samples"`
			BlockUpperTokens  int      `json:"block_upper_tokens"`
			StablePrefixBytes int      `json:"stable_prefix_bytes"`
			Confidence        string   `json:"confidence"`
			Warnings          []string `json:"warnings"`
		} `json:"inferred"`
	}
	if err := json.Unmarshal(getJSON(t, server.URL+"/api/sessions/"+sessionID+"/cache-rule"), &rulePayload); err != nil {
		t.Fatal(err)
	}
	if rulePayload.Rule.Provider != "deepseek" {
		// The model name outranks the adapter: a DeepSeek model arrives through
		// the OpenAI-compatible path but its cache is prefix-unit based.
		t.Fatalf("expected the deepseek rule to win over the openai adapter, got %q", rulePayload.Rule.Provider)
	}
	if rulePayload.Inferred.HitSamples != 1 {
		t.Fatalf("expected one hit sample, got %d", rulePayload.Inferred.HitSamples)
	}
	if rulePayload.Inferred.StablePrefixBytes <= 0 {
		t.Fatalf("the shared system prefix must be measured, got %d", rulePayload.Inferred.StablePrefixBytes)
	}
	if rulePayload.Inferred.BlockUpperTokens != 0 {
		t.Fatalf("one hit cannot pin a block size, got %d", rulePayload.Inferred.BlockUpperTokens)
	}
	if rulePayload.Inferred.Confidence == "high" {
		t.Fatalf("one hit sample must not yield high confidence, got %q", rulePayload.Inferred.Confidence)
	}

	var planPayload struct {
		TurnID string `json:"turn_id"`
		Plan   struct {
			Family             string `json:"family"`
			WastedTokens       int    `json:"wasted_tokens"`
			Recoverable        int    `json:"recoverable_tokens"`
			StableMessageIndex int    `json:"stable_message_index"`
			Actions            []struct {
				Kind                    string `json:"kind"`
				SemanticRisk            string `json:"semantic_risk"`
				Blocker                 string `json:"blocker"`
				ExpectedRecoveredTokens int    `json:"expected_recovered_tokens"`
			} `json:"actions"`
			Notes []string `json:"notes"`
		} `json:"plan"`
	}
	turns := waitForTurns(t, store, sessionID, 3)
	turnID := sessionID + "_" + itoa(turns[2].TurnNumber)
	if err := json.Unmarshal(getJSON(t, server.URL+"/api/turns/"+turnID+"/repair-plan"), &planPayload); err != nil {
		t.Fatal(err)
	}
	if planPayload.Plan.Family != "prefix_unit" {
		t.Fatalf("a DeepSeek-shaped upstream has prefix units, got %q", planPayload.Plan.Family)
	}
	if planPayload.Plan.WastedTokens != 1000 {
		t.Fatalf("expected 1000 wasted tokens, got %d", planPayload.Plan.WastedTokens)
	}
	if len(planPayload.Plan.Actions) == 0 {
		t.Fatal("a planned miss must produce at least one action")
	}
	if planPayload.Plan.Recoverable > planPayload.Plan.WastedTokens {
		t.Fatalf("recoverable %d exceeds wasted %d", planPayload.Plan.Recoverable, planPayload.Plan.WastedTokens)
	}
	found := false
	for _, action := range planPayload.Plan.Actions {
		if action.Kind == "keep_unit_prefix" {
			found = true
			if action.SemanticRisk != "medium" {
				t.Fatalf("rewriting the message list must be flagged medium risk, got %q", action.SemanticRisk)
			}
			if action.Blocker != "" {
				t.Fatalf("this rewrite is possible, got blocker %q", action.Blocker)
			}
		}
	}
	if !found {
		t.Fatalf("expected a keep_unit_prefix action, got %+v", planPayload.Plan.Actions)
	}
}

// TestRepairPlanRejectsUnknownTurn checks the honest failure mode: a turn that
// was never recorded returns 404 instead of an empty plan that looks healthy.
func TestRepairPlanRejectsUnknownTurn(t *testing.T) {
	blobs := storage.NewBlobStore(t.TempDir())
	store, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	server := httptest.NewServer(NewHandler(&Proxy{config: ProxyConfig{}}, NewDashboard(store, blobs), nil))
	defer server.Close()

	resp, err := http.Get(server.URL + "/api/turns/nope_1/repair-plan")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", resp.StatusCode)
	}
}
