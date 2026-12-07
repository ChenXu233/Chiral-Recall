package server

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/attrib"
	"github.com/ChenXu233/Chiral-Recall/internal/cache"
	"github.com/ChenXu233/Chiral-Recall/internal/cost"
	"github.com/ChenXu233/Chiral-Recall/internal/optimizer"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
)

func TestCostEndpoint(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","usage":{"prompt_tokens":100,"completion_tokens":20,"prompt_cache_hit_tokens":40,"prompt_cache_miss_tokens":60}}`))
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
	dashboard := NewDashboard(store, blobs)
	dashboard.SetPricing(cost.Pricing{Currency: "USD", InputPerM: 1, CachedInputPerM: 0.2, OutputPerM: 2})
	t.Cleanup(func() { _ = store.Close() })
	t.Cleanup(proxy.WaitForBackfill)
	server := httptest.NewServer(NewHandler(proxy, dashboard, nil))
	defer server.Close()

	system := strings.Repeat("system ", 10)
	payloads := []string{
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"}]}`,
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`,
	}
	for i, payload := range payloads {
		resp, body := postJSON(t, server.URL+"/v1/chat/completions", payload, nil)
		if resp.StatusCode != 200 {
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

	var payload struct {
		Enabled bool           `json:"enabled"`
		Pricing cost.Pricing   `json:"pricing"`
		Session cost.Breakdown `json:"session"`
		Turns   []struct {
			TurnNumber int            `json:"turn_number"`
			Cost       cost.Breakdown `json:"cost"`
		} `json:"turns"`
	}
	if err := json.Unmarshal(getJSON(t, server.URL+"/api/sessions/"+sessions[0].ID+"/cost"), &payload); err != nil {
		t.Fatal(err)
	}
	if !payload.Enabled || payload.Pricing.Currency != "USD" {
		t.Fatalf("pricing should be enabled: %+v", payload)
	}
	if payload.Session.PromptTokens != 200 || payload.Session.CachedInputTokens != 80 || payload.Session.OutputTokens != 40 {
		t.Fatalf("session token totals: %+v", payload.Session)
	}
	// 120 uncached * $1/M + 80 cached * $0.2/M + 40 output * $2/M
	wantActual := (120*1.0 + 80*0.2 + 40*2.0) / 1_000_000
	wantFull := (200*1.0 + 40*2.0) / 1_000_000
	if math.Abs(payload.Session.Actual-wantActual) > 1e-9 {
		t.Fatalf("actual cost: got %v want %v", payload.Session.Actual, wantActual)
	}
	if math.Abs(payload.Session.Full-wantFull) > 1e-9 {
		t.Fatalf("full cost: got %v want %v", payload.Session.Full, wantFull)
	}
	if len(payload.Turns) != 2 || payload.Turns[0].TurnNumber != 1 {
		t.Fatalf("per-turn costs missing: %+v", payload.Turns)
	}

	// Disabling pricing must remove the numbers rather than show zero-cost hits.
	dashboard.SetPricing(cost.Pricing{})
	var disabled struct {
		Enabled bool           `json:"enabled"`
		Session cost.Breakdown `json:"session"`
	}
	if err := json.Unmarshal(getJSON(t, server.URL+"/api/sessions/"+sessions[0].ID+"/cost"), &disabled); err != nil {
		t.Fatal(err)
	}
	if disabled.Enabled || disabled.Session.Actual != 0 || disabled.Session.Saved != 0 {
		t.Fatalf("disabled pricing must not produce money: %+v", disabled)
	}
}
