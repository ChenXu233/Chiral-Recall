package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/attrib"
	"github.com/ChenXu233/Chiral-Recall/internal/cache"
	"github.com/ChenXu233/Chiral-Recall/internal/optimizer"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func TestEventHubPublishAndCancel(t *testing.T) {
	hub := NewEventHub()
	events, cancel := hub.Subscribe()
	hub.Publish(Event{SessionID: "s1", Turn: &types.Turn{TurnNumber: 1}})
	select {
	case event := <-events:
		if event.SessionID != "s1" || event.Turn.TurnNumber != 1 {
			t.Fatalf("unexpected event: %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event")
	}
	cancel()
	if _, open := <-events; open {
		t.Fatal("cancel should close the subscriber channel")
	}
}

func TestEventHubSlowSubscriberDoesNotBlock(t *testing.T) {
	hub := NewEventHub()
	_, cancel := hub.Subscribe() // never read
	defer cancel()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			hub.Publish(Event{SessionID: "s"})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("publish blocked on a slow subscriber")
	}
}

func TestEventsSSEFiltersSession(t *testing.T) {
	blobs := storage.NewBlobStore(t.TempDir())
	store, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	hub := NewEventHub()
	dashboard := NewDashboard(store, blobs)
	dashboard.SetEventHub(hub)
	proxy := NewProxy(attrib.New(cache.New(), blobs), cache.New(), blobs, store, optimizer.New(), ProxyConfig{})
	server := httptest.NewServer(NewHandler(proxy, dashboard, nil))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/events?session_id=sess_x", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if contentType := resp.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "text/event-stream") {
		t.Fatalf("unexpected content type %q", contentType)
	}

	// The other-session event must be filtered out; the matching one is the
	// first payload the client sees.
	hub.Publish(Event{SessionID: "other", Turn: &types.Turn{TurnNumber: 1, SessionID: "other"}})
	hub.Publish(Event{SessionID: "sess_x", Turn: &types.Turn{TurnNumber: 2, SessionID: "sess_x"}})

	type readResult struct {
		lines []string
		err   error
	}
	read := make(chan readResult, 1)
	go func() {
		reader := bufio.NewReader(resp.Body)
		var lines []string
		for len(lines) < 3 {
			line, err := reader.ReadString('\n')
			if err != nil {
				read <- readResult{lines: lines, err: err}
				return
			}
			lines = append(lines, strings.TrimRight(line, "\r\n"))
		}
		read <- readResult{lines: lines}
	}()

	select {
	case result := <-read:
		if result.err != nil {
			t.Fatalf("read SSE: %v (lines %v)", result.err, result.lines)
		}
		payload := strings.Join(result.lines, "\n")
		if !strings.Contains(payload, "event: turn") {
			t.Fatalf("missing event name: %q", payload)
		}
		if !strings.Contains(payload, "sess_x") || !strings.Contains(payload, "\"turn_number\":2") {
			t.Fatalf("unexpected payload: %q", payload)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for SSE data")
	}
}

func TestBackfillPublishesTurn(t *testing.T) {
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
	hub := NewEventHub()
	proxy := NewProxy(attrib.New(tree, blobs), tree, blobs, store, optimizer.New(), ProxyConfig{
		UpstreamURL: upstream.URL,
		TTL:         time.Hour,
		UnitTTL:     time.Hour,
	})
	proxy.SetEventHub(hub)
	t.Cleanup(func() { _ = store.Close() })
	t.Cleanup(proxy.WaitForBackfill)
	server := httptest.NewServer(NewHandler(proxy, NewDashboard(store, blobs), nil))
	defer server.Close()

	events, cancel := hub.Subscribe()
	defer cancel()

	payload := `{"model":"deepseek-chat","messages":[{"role":"user","content":"hello"}]}`
	resp, body := postJSON(t, server.URL+"/v1/chat/completions", payload, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("request failed: %d %s", resp.StatusCode, body)
	}

	select {
	case event := <-events:
		if event.Turn == nil || event.Turn.TurnNumber != 1 {
			t.Fatalf("unexpected event: %+v", event)
		}
		if event.SessionID != event.Turn.SessionID || event.SessionID == "" {
			t.Fatalf("session mismatch: %+v", event)
		}
		if event.Turn.TokenUsage == nil || event.Turn.TokenUsage.InputTokens != 100 {
			t.Fatalf("event should carry usage: %+v", event.Turn)
		}
		if event.Turn.CacheReason == "" {
			t.Fatalf("event should carry the cause: %+v", event.Turn)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for turn event")
	}
}
