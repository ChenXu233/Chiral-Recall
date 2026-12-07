package server

import (
	"encoding/json"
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

// TestPromptDiffUsesPreviousTurn checks that diagnostics compare a turn with the
// request the client saw last (turn N-1), not with the DAG parent. The DAG
// parent is always a prefix, so comparing with it would mislabel a suffix edit
// as append-only.
func TestPromptDiffUsesPreviousTurn(t *testing.T) {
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

	system := strings.Repeat("system ", 10)
	payloads := []string{
		// turn1
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"}]}`,
		// turn2
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`,
		// turn3 rewrites u2 and appends a new exchange
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2 edited"},{"role":"assistant","content":"a2"},{"role":"user","content":"u3"}]}`,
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
	turns := waitForTurns(t, store, sessions[0].ID, 3)
	if turns[2].PromptDiffKind != "suffix_changed" {
		t.Fatalf("turn3 should be compared with turn2 and be suffix_changed, got %q", turns[2].PromptDiffKind)
	}
	if turns[2].CacheReason != "suffix_changed" {
		t.Fatalf("turn3 cause should be suffix_changed, got %q", turns[2].CacheReason)
	}

	turnID := sessions[0].ID + "_" + itoa(turns[2].TurnNumber)
	var diffPayload struct {
		Kind            string `json:"kind"`
		FirstDivergence *struct {
			Path         string `json:"path"`
			MessageIndex *int   `json:"message_index"`
		} `json:"first_divergence"`
	}
	if err := json.Unmarshal(getJSON(t, server.URL+"/api/turns/"+turnID+"/prompt-diff"), &diffPayload); err != nil {
		t.Fatal(err)
	}
	if diffPayload.Kind != "suffix_changed" {
		t.Fatalf("prompt-diff API should report suffix_changed, got %q", diffPayload.Kind)
	}
	if diffPayload.FirstDivergence == nil || diffPayload.FirstDivergence.MessageIndex == nil || *diffPayload.FirstDivergence.MessageIndex != 3 {
		t.Fatalf("expected divergence at messages[3], got %+v", diffPayload.FirstDivergence)
	}
}
