package server

import (
	"encoding/json"
	"io"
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

// TestOptimizerPreviewAPI checks the what-if endpoint: S2 reports the prefix it
// would keep, S1 reports why it declines without tools, and an expired baseline
// is rejected instead of silently rewriting the prompt.
func TestOptimizerPreviewAPI(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","usage":{"prompt_tokens":100,"completion_tokens":10,"prompt_cache_hit_tokens":100,"prompt_cache_miss_tokens":0}}`))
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
	t.Cleanup(func() { _ = store.Close() })
	t.Cleanup(proxy.WaitForBackfill)
	server := httptest.NewServer(NewHandler(proxy, dashboard, nil))
	defer server.Close()

	system := strings.Repeat("system ", 20)
	payloads := []string{
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"old question"}]}`,
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"new question"}]}`,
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
	turnID := sessions[0].ID + "_" + itoa(turns[1].TurnNumber)

	var s2 struct {
		Mode         string `json:"mode"`
		BaselineTurn int    `json:"baseline_turn"`
		BaselineSkip string `json:"baseline_skip"`
		Preview      struct {
			Mode             string `json:"mode"`
			Applied          bool   `json:"applied"`
			Reason           string `json:"reason"`
			AppendedMessages int    `json:"appended_messages"`
		} `json:"preview"`
		PromptDiff *struct {
			Kind string `json:"kind"`
		} `json:"prompt_diff"`
		ByteDiff *struct {
			DiffType string `json:"diff_type"`
		} `json:"byte_diff"`
	}
	if err := json.Unmarshal(getJSON(t, server.URL+"/api/turns/"+turnID+"/optimizer-preview?mode=s2"), &s2); err != nil {
		t.Fatal(err)
	}
	if !s2.Preview.Applied || s2.Mode != "s2" || s2.Preview.Mode != "s2" {
		t.Fatalf("S2 preview should apply: %+v", s2)
	}
	if s2.BaselineTurn != 1 || s2.BaselineSkip != "" {
		t.Fatalf("baseline should be turn 1: %+v", s2)
	}
	if s2.Preview.AppendedMessages != 1 {
		t.Fatalf("expected one appended message, got %+v", s2.Preview)
	}
	if s2.PromptDiff == nil || s2.PromptDiff.Kind != "suffix_changed" {
		t.Fatalf("expected suffix_changed prompt diff, got %+v", s2.PromptDiff)
	}
	if s2.ByteDiff == nil {
		t.Fatal("expected a byte diff for the optimized body")
	}

	var s1 struct {
		Preview struct {
			Applied bool   `json:"applied"`
			Reason  string `json:"reason"`
		} `json:"preview"`
	}
	if err := json.Unmarshal(getJSON(t, server.URL+"/api/turns/"+turnID+"/optimizer-preview?mode=s1"), &s1); err != nil {
		t.Fatal(err)
	}
	if s1.Preview.Applied || !strings.Contains(s1.Preview.Reason, "no tools") {
		t.Fatalf("S1 should decline without tools: %+v", s1.Preview)
	}

	// With a nanosecond TTL the baseline hit is expired; the optimizer must not
	// pretend the prefix is still cached.
	dashboard.SetOptimizer(optimizer.New(), time.Nanosecond)
	var expired struct {
		BaselineSkip string `json:"baseline_skip"`
		Preview      struct {
			Applied bool `json:"applied"`
		} `json:"preview"`
	}
	if err := json.Unmarshal(getJSON(t, server.URL+"/api/turns/"+turnID+"/optimizer-preview?mode=s2"), &expired); err != nil {
		t.Fatal(err)
	}
	if expired.Preview.Applied || expired.BaselineSkip != "baseline unit expired" {
		t.Fatalf("expired baseline must be rejected: %+v", expired)
	}
}

// TestOptimizerPreviewRejectsBadInput covers the endpoint's validation paths.
func TestOptimizerPreviewRejectsBadInput(t *testing.T) {
	blobs := storage.NewBlobStore(t.TempDir())
	store, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	dashboard := NewDashboard(store, blobs)
	server := httptest.NewServer(NewHandler(NewProxy(attrib.New(cache.New(), blobs), cache.New(), blobs, store, optimizer.New(), ProxyConfig{}), dashboard, nil))
	defer server.Close()

	resp, err := http.Get(server.URL + "/api/turns/not-a-turn/optimizer-preview")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for a bad turn id, got %d", resp.StatusCode)
	}
}
