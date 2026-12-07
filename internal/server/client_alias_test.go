package server

import (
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

func newAliasProxy(t *testing.T, upstreamURL string) (*Proxy, *storage.SQLiteStore, *cache.RadixTree) {
	t.Helper()
	blobs := storage.NewBlobStore(t.TempDir())
	store, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	tree := cache.New()
	proxy := NewProxy(attrib.New(tree, blobs), tree, blobs, store, optimizer.New(), ProxyConfig{
		UpstreamURL: upstreamURL,
		TTL:         time.Hour,
		UnitTTL:     time.Hour,
	})
	t.Cleanup(func() { _ = store.Close() })
	t.Cleanup(proxy.WaitForBackfill)
	return proxy, store, tree
}

func aliasUpstream(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","usage":{"prompt_tokens":100,"completion_tokens":10,"prompt_cache_hit_tokens":0,"prompt_cache_miss_tokens":100}}`))
	}))
	t.Cleanup(server.Close)
	return server
}

// TestClientAliasReattachesAfterEviction: after the radix tree drops a session,
// a client alias must reattach the append-only continuation instead of creating
// a duplicate session.
func TestClientAliasReattachesAfterEviction(t *testing.T) {
	upstream := aliasUpstream(t)
	proxy, store, tree := newAliasProxy(t, upstream.URL)
	server := httptest.NewServer(NewHandler(proxy, nil, nil))
	defer server.Close()

	system := strings.Repeat("system ", 10)
	payload1 := `{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"}]}`
	payload2 := `{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`
	headers := map[string]string{"X-Client-Session-Id": "conv-123"}

	resp, body := postJSON(t, server.URL+"/v1/chat/completions", payload1, headers)
	if resp.StatusCode != 200 {
		t.Fatalf("turn1 failed: %d %s", resp.StatusCode, body)
	}
	firstSession := resp.Header.Get("X-Chiral-Session-Id")
	if firstSession == "" {
		t.Fatal("missing X-Chiral-Session-Id")
	}
	sessions, err := store.ListSessions(10, 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("expected one session, got %d (%v)", len(sessions), err)
	}
	waitForTurns(t, store, sessions[0].ID, 1)

	// Simulate the attribution TTL expiring.
	tree.RemoveExpired(0, time.Now().Add(time.Hour))

	resp, body = postJSON(t, server.URL+"/v1/chat/completions", payload2, headers)
	if resp.StatusCode != 200 {
		t.Fatalf("turn2 failed: %d %s", resp.StatusCode, body)
	}
	if got := resp.Header.Get("X-Chiral-Session-Id"); got != firstSession {
		t.Fatalf("alias should reattach to %s, got %s", firstSession, got)
	}

	sessions, err = store.ListSessions(10, 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("alias must not create a second session, got %d (%v)", len(sessions), err)
	}
	turns := waitForTurns(t, store, sessions[0].ID, 2)
	if turns[1].TurnNumber != 2 {
		t.Fatalf("expected turn 2 after reattach, got %d", turns[1].TurnNumber)
	}
	session, err := store.GetSession(firstSession)
	if err != nil {
		t.Fatal(err)
	}
	if session.ClientQuality != "valid" || session.ClientAliases != 1 || session.ClientConflicts != 0 {
		t.Fatalf("unexpected alias quality: %+v", session)
	}
}

// TestClientAliasUnstable: two different aliases for the same session mark the
// client id as unstable.
func TestClientAliasUnstable(t *testing.T) {
	upstream := aliasUpstream(t)
	proxy, store, _ := newAliasProxy(t, upstream.URL)
	server := httptest.NewServer(NewHandler(proxy, nil, nil))
	defer server.Close()

	system := strings.Repeat("system ", 10)
	payload1 := `{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"}]}`
	payload2 := `{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`

	postJSON(t, server.URL+"/v1/chat/completions", payload1, map[string]string{"X-Client-Session-Id": "conv-a"})
	sessions, err := store.ListSessions(10, 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("expected one session, got %d (%v)", len(sessions), err)
	}
	waitForTurns(t, store, sessions[0].ID, 1)
	postJSON(t, server.URL+"/v1/chat/completions", payload2, map[string]string{"X-Client-Session-Id": "conv-b"})
	waitForTurns(t, store, sessions[0].ID, 2)

	session, err := store.GetSession(sessions[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if session.ClientAliases != 2 || session.ClientQuality != "unstable" {
		t.Fatalf("expected unstable quality with two aliases, got %+v", session)
	}
}

// TestClientAliasConflictAndFake: reusing one alias for unrelated conversations
// is a conflict, and repeated reuse marks the alias as fake.
func TestClientAliasConflictAndFake(t *testing.T) {
	upstream := aliasUpstream(t)
	proxy, store, _ := newAliasProxy(t, upstream.URL)
	server := httptest.NewServer(NewHandler(proxy, nil, nil))
	defer server.Close()

	headers := map[string]string{"X-Client-Session-Id": "reused-id"}
	systems := []string{
		strings.Repeat("alpha ", 20),
		strings.Repeat("omega ", 20),
		strings.Repeat("sigma ", 20),
		strings.Repeat("delta ", 20),
	}
	var sessionIDs []string
	for _, system := range systems {
		payload := `{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"question for ` + system[:12] + `"}]}`
		resp, body := postJSON(t, server.URL+"/v1/chat/completions", payload, headers)
		if resp.StatusCode != 200 {
			t.Fatalf("request failed: %d %s", resp.StatusCode, body)
		}
		sessionIDs = append(sessionIDs, resp.Header.Get("X-Chiral-Session-Id"))
	}
	if sessionIDs[0] == sessionIDs[1] || sessionIDs[1] == sessionIDs[2] {
		t.Fatalf("unrelated conversations must not share a session: %v", sessionIDs)
	}
	// The first session owns the alias and stays valid; the others conflicted.
	second, err := store.GetSession(sessionIDs[1])
	if err != nil {
		t.Fatal(err)
	}
	if second.ClientQuality != "conflict" || second.ClientConflicts != 1 {
		t.Fatalf("expected an alias conflict, got %+v", second)
	}
	last, err := store.GetSession(sessionIDs[3])
	if err != nil {
		t.Fatal(err)
	}
	if last.ClientQuality != "fake" || last.ClientConflicts != 3 {
		t.Fatalf("expected the alias to be treated as fake, got %+v", last)
	}
}
