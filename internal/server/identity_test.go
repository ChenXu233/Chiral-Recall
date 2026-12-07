package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/attrib"
	"github.com/ChenXu233/Chiral-Recall/internal/cache"
	"github.com/ChenXu233/Chiral-Recall/internal/optimizer"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
)

type bodyRecorder struct {
	mu      sync.Mutex
	bodies  []string
	headers []http.Header
}

func (r *bodyRecorder) add(body []byte, header http.Header) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bodies = append(r.bodies, string(body))
	r.headers = append(r.headers, header.Clone())
}

func (r *bodyRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.bodies...)
}

func newIdentityProxy(t *testing.T, upstreamURL, provider string) (*Proxy, *storage.SQLiteStore) {
	t.Helper()
	blobs := storage.NewBlobStore(t.TempDir())
	store, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	tree := cache.New()
	proxy := NewProxy(attrib.New(tree, blobs), tree, blobs, store, optimizer.New(), ProxyConfig{
		UpstreamURL:      upstreamURL,
		TTL:              time.Hour,
		UnitTTL:          time.Hour,
		UpstreamProvider: provider,
	})
	t.Cleanup(func() { _ = store.Close() })
	t.Cleanup(proxy.WaitForBackfill)
	return proxy, store
}

func TestOpenAIPromptCacheKeyInjection(t *testing.T) {
	recorder := &bodyRecorder{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		recorder.add(body, r.Header)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-1","usage":{"prompt_tokens":100,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":0}}}`))
	}))
	defer upstream.Close()

	proxy, store := newIdentityProxy(t, upstream.URL, "openai")
	server := httptest.NewServer(NewHandler(proxy, nil, nil))
	defer server.Close()

	payload1 := `{"model":"gpt-4o","messages":[{"role":"system","content":"sys"},{"role":"user","content":"u1"}]}`
	resp, body := postJSON(t, server.URL+"/v1/chat/completions", payload1, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("turn1 failed: %d %s", resp.StatusCode, body)
	}
	if header := resp.Header.Get("X-Chiral-Session-Id"); !strings.HasPrefix(header, "sess_") {
		t.Fatalf("missing local session id response header: %q", header)
	}
	sessions, err := store.ListSessions(10, 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("expected one session, got %d (%v)", len(sessions), err)
	}
	waitForTurns(t, store, sessions[0].ID, 1)

	payload2 := `{"model":"gpt-4o","prompt_cache_key":"client-key","messages":[{"role":"system","content":"sys"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`
	resp, body = postJSON(t, server.URL+"/v1/chat/completions", payload2, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("turn2 failed: %d %s", resp.StatusCode, body)
	}
	turns := waitForTurns(t, store, sessions[0].ID, 2)

	bodies := recorder.snapshot()
	if len(bodies) != 2 {
		t.Fatalf("expected two upstream requests, got %d", len(bodies))
	}
	var first map[string]any
	if err := json.Unmarshal([]byte(bodies[0]), &first); err != nil {
		t.Fatalf("decode first upstream body: %v", err)
	}
	if first["prompt_cache_key"] != sessions[0].ID {
		t.Fatalf("turn1 should be keyed by the local session id, got %v", first["prompt_cache_key"])
	}
	if messages, ok := first["messages"].([]any); !ok || len(messages) != 2 {
		t.Fatalf("injected body lost its messages: %s", bodies[0])
	}

	var second map[string]any
	if err := json.Unmarshal([]byte(bodies[1]), &second); err != nil {
		t.Fatalf("decode second upstream body: %v", err)
	}
	if second["prompt_cache_key"] != "client-key" {
		t.Fatalf("client-provided key must win, got %v", second["prompt_cache_key"])
	}

	if turns[0].IdentityInjection != "prompt_cache_key" {
		t.Fatalf("turn1 injection not recorded: %q", turns[0].IdentityInjection)
	}
	if turns[1].IdentityInjection != "" {
		t.Fatalf("turn2 should not inject, got %q", turns[1].IdentityInjection)
	}
}

func TestAnthropicPreviousMessageIDInjection(t *testing.T) {
	recorder := &bodyRecorder{}
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		recorder.add(body, r.Header)
		w.Header().Set("Content-Type", "application/json")
		id := "msg_1"
		if calls > 1 {
			id = "msg_2"
		}
		_, _ = w.Write([]byte(`{"id":"` + id + `","usage":{"input_tokens":10,"output_tokens":5}}`))
	}))
	defer upstream.Close()

	proxy, store := newIdentityProxy(t, upstream.URL, "anthropic")
	server := httptest.NewServer(NewHandler(proxy, nil, nil))
	defer server.Close()

	payload1 := `{"model":"claude-x","max_tokens":16,"messages":[{"role":"user","content":"u1"}]}`
	resp, body := postJSON(t, server.URL+"/v1/messages", payload1, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("turn1 failed: %d %s", resp.StatusCode, body)
	}
	sessions, err := store.ListSessions(10, 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("expected one session, got %d (%v)", len(sessions), err)
	}
	waitForTurns(t, store, sessions[0].ID, 1)

	payload2 := `{"model":"claude-x","max_tokens":16,"messages":[{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`
	resp, body = postJSON(t, server.URL+"/v1/messages", payload2, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("turn2 failed: %d %s", resp.StatusCode, body)
	}
	turns := waitForTurns(t, store, sessions[0].ID, 2)

	if turns[0].ResponseID != "msg_1" {
		t.Fatalf("turn1 response id not persisted: %q", turns[0].ResponseID)
	}
	bodies := recorder.snapshot()
	if len(bodies) != 2 {
		t.Fatalf("expected two upstream requests, got %d", len(bodies))
	}
	var second struct {
		Diagnostics map[string]string `json:"diagnostics"`
		Messages    []any             `json:"messages"`
	}
	if err := json.Unmarshal([]byte(bodies[1]), &second); err != nil {
		t.Fatalf("decode second upstream body: %v", err)
	}
	if second.Diagnostics["previous_message_id"] != "msg_1" {
		t.Fatalf("previous_message_id not injected: %s", bodies[1])
	}
	if len(second.Messages) != 3 {
		t.Fatalf("injected body lost its messages: %s", bodies[1])
	}
	if turns[1].IdentityInjection != "diagnostics.previous_message_id" {
		t.Fatalf("turn2 injection not recorded: %q", turns[1].IdentityInjection)
	}
}
