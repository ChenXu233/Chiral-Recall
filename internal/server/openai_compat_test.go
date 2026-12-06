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
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func newCompatProxy(t *testing.T, upstreamURL string) (*Proxy, *storage.SQLiteStore, *storage.BlobStore) {
	t.Helper()
	blobs := storage.NewBlobStore(t.TempDir())
	sqliteStore, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	tree := cache.New()
	proxy := &Proxy{
		attributor: attrib.New(tree, blobs),
		tree:       tree,
		blobs:      blobs,
		sqlite:     sqliteStore,
		optimizer:  optimizer.New(),
		config:     ProxyConfig{UpstreamURL: upstreamURL, TTL: time.Hour},
		client:     &http.Client{},
	}
	t.Cleanup(func() { _ = sqliteStore.Close() })
	t.Cleanup(proxy.WaitForBackfill)
	return proxy, sqliteStore, blobs
}

func postJSON(t *testing.T, url, body string, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, data
}

func waitForTurns(t *testing.T, store *storage.SQLiteStore, sessionID string, want int) []*types.Turn {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		turns, err := store.GetSessionTurns(sessionID)
		if err == nil && len(turns) >= want {
			return turns
		}
		time.Sleep(20 * time.Millisecond)
	}
	turns, _ := store.GetSessionTurns(sessionID)
	t.Fatalf("expected %d turns, got %d", want, len(turns))
	return nil
}

func TestHandlerPassthroughOpenAICompatible(t *testing.T) {
	var mu = make(chan struct{}, 8)
	var gotPath, gotQuery, gotAuth string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu <- struct{}{}
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotAuth = r.Header.Get("Authorization")
		<-mu
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Upstream", "yes")
		_, _ = w.Write([]byte(`{"object":"list","data":[]}`))
	}))
	defer upstream.Close()

	proxy, _, _ := newCompatProxy(t, upstream.URL)
	server := httptest.NewServer(NewHandler(proxy, nil, nil))
	defer server.Close()

	req, _ := http.NewRequest(http.MethodGet, server.URL+"/v1/models?limit=10", nil)
	req.Header.Set("Authorization", "Bearer sk-test")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	if gotPath != "/v1/models" || gotQuery != "limit=10" {
		t.Fatalf("upstream path/query mismatch: %q?%q", gotPath, gotQuery)
	}
	if gotAuth != "Bearer sk-test" {
		t.Fatalf("authorization header not forwarded: %q", gotAuth)
	}
	if resp.Header.Get("X-Upstream") != "yes" {
		t.Fatal("upstream response headers not forwarded")
	}
	if !strings.Contains(string(body), `"object":"list"`) {
		t.Fatalf("unexpected body: %s", body)
	}
}

func TestHandlerPassthroughResponsesAPI(t *testing.T) {
	var gotPath, gotBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"resp_1","object":"response"}`))
	}))
	defer upstream.Close()

	proxy, _, _ := newCompatProxy(t, upstream.URL)
	server := httptest.NewServer(NewHandler(proxy, nil, nil))
	defer server.Close()

	payload := `{"model":"gpt-5","input":"hello"}`
	resp, body := postJSON(t, server.URL+"/v1/responses", payload, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	if gotPath != "/v1/responses" || gotBody != payload {
		t.Fatalf("responses passthrough mismatch: path=%q body=%q", gotPath, gotBody)
	}
}

func TestChatDecodeFailureStillPassesThrough(t *testing.T) {
	var gotBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()

	proxy, _, _ := newCompatProxy(t, upstream.URL)
	server := httptest.NewServer(NewHandler(proxy, nil, nil))
	defer server.Close()

	// Deliberately not JSON: a diagnostic decoder must never break a client.
	payload := `not-json-body`
	resp, body := postJSON(t, server.URL+"/v1/chat/completions", payload, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected passthrough 200, got %d: %s", resp.StatusCode, body)
	}
	if gotBody != payload {
		t.Fatalf("upstream body mismatch: %q", gotBody)
	}
}

func TestDeepSeekStreamingUsageAndSessionStats(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		for _, chunk := range []string{
			`data: {"id":"ds-stream","choices":[{"delta":{"content":"hi"}}]}` + "\n\n",
			`data: {"id":"ds-stream","choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":10,"prompt_cache_hit_tokens":768,"prompt_cache_miss_tokens":232}}` + "\n\n",
			"data: [DONE]\n\n",
		} {
			_, _ = w.Write([]byte(chunk))
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer upstream.Close()

	proxy, store, _ := newCompatProxy(t, upstream.URL)
	server := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer server.Close()

	// Compact JSON: "stream":true with no space. This used to be missed by
	// strings.Contains(body, "stream: true") and buffered as a normal response.
	payload := `{"model":"deepseek-chat","messages":[{"role":"system","content":"` + strings.Repeat("S", 300) + `"},{"role":"user","content":"hello"}],"stream":true}`
	resp, body := postJSON(t, server.URL+"/v1/chat/completions", payload, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Content-Type"); !strings.Contains(got, "text/event-stream") {
		t.Fatalf("expected SSE content type, got %q", got)
	}
	if !strings.Contains(string(body), "prompt_cache_hit_tokens") || !strings.Contains(string(body), "[DONE]") {
		t.Fatalf("unexpected stream body: %s", body)
	}

	sessions, err := store.ListSessions(10, 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d (%v)", len(sessions), err)
	}
	turns := waitForTurns(t, store, sessions[0].ID, 1)
	turn := turns[0]
	if turn.CacheHit == nil || !*turn.CacheHit {
		t.Fatalf("expected streaming cache hit, got %v", turn.CacheHit)
	}
	if turn.TokenUsage == nil || turn.TokenUsage.CachedInputTokens != 768 || turn.TokenUsage.InputTokens != 1000 {
		t.Fatalf("unexpected usage: %+v", turn.TokenUsage)
	}

	session, err := store.GetSession(sessions[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if session.CacheHits != 1 || session.CacheMisses != 0 || session.CachedInputTokens != 768 {
		t.Fatalf("session stats not persisted: %+v", session)
	}
}

func TestNormalMultiTurnStaysOneSession(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"id": "chatcmpl-multi",
			"usage": map[string]interface{}{
				"prompt_tokens":         1200,
				"completion_tokens":     100,
				"prompt_tokens_details": map[string]interface{}{"cached_tokens": 800},
			},
		})
	}))
	defer upstream.Close()

	proxy, store, _ := newCompatProxy(t, upstream.URL)
	server := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer server.Close()

	system := strings.Repeat("You are a helpful coding assistant. ", 20)
	user1 := "Please review this code. " + strings.Repeat("context ", 40)
	assistant1 := strings.Repeat("A", 800)
	user2 := "Now review the second file. " + strings.Repeat("more ", 40)
	mk := func(messages []map[string]string) string {
		data, _ := json.Marshal(map[string]interface{}{"model": "deepseek-chat", "messages": messages})
		return string(data)
	}

	resp, body := postJSON(t, server.URL+"/v1/chat/completions", mk([]map[string]string{
		{"role": "system", "content": system},
		{"role": "user", "content": user1},
	}), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("turn 1 failed: %d %s", resp.StatusCode, body)
	}
	resp, body = postJSON(t, server.URL+"/v1/chat/completions", mk([]map[string]string{
		{"role": "system", "content": system},
		{"role": "user", "content": user1},
		{"role": "assistant", "content": assistant1},
		{"role": "user", "content": user2},
	}), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("turn 2 failed: %d %s", resp.StatusCode, body)
	}

	sessions, err := store.ListSessions(10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 {
		t.Fatalf("expected one session for an append-only conversation, got %d", len(sessions))
	}
	turns := waitForTurns(t, store, sessions[0].ID, 2)
	if turns[0].TurnNumber != 1 || turns[1].TurnNumber != 2 {
		t.Fatalf("unexpected turn numbers: %d, %d", turns[0].TurnNumber, turns[1].TurnNumber)
	}
	if turns[0].SimulatedHit {
		t.Fatal("first turn should not be a simulated hit")
	}
	if !turns[1].SimulatedHit {
		t.Fatal("second turn should be a simulated hit")
	}
	if turns[1].DiffType == "dynamic_content" {
		t.Fatalf("normal conversation growth must not be classified as dynamic_content")
	}
	session, _ := store.GetSession(sessions[0].ID)
	if session.TurnCount != 2 || session.CacheHits != 2 {
		t.Fatalf("unexpected session stats: %+v", session)
	}
}

func TestOpenAINestedCachedTokens(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","usage":{"prompt_tokens":100,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":75}}}`))
	}))
	defer upstream.Close()

	proxy, store, _ := newCompatProxy(t, upstream.URL)
	server := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer server.Close()

	resp, body := postJSON(t, server.URL+"/v1/chat/completions",
		`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	sessions, _ := store.ListSessions(10, 0)
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}
	turns := waitForTurns(t, store, sessions[0].ID, 1)
	if turns[0].TokenUsage == nil || turns[0].TokenUsage.CachedInputTokens != 75 {
		t.Fatalf("nested cached tokens not parsed: %+v", turns[0].TokenUsage)
	}
	if turns[0].CacheHit == nil || !*turns[0].CacheHit {
		t.Fatalf("expected cache hit, got %v", turns[0].CacheHit)
	}
}

func TestUpstreamBasePathDoesNotDoubleV1(t *testing.T) {
	var gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()

	// Common DeepSeek/OpenAI configuration: base URL already includes /v1.
	proxy, _, _ := newCompatProxy(t, upstream.URL+"/v1")
	server := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer server.Close()

	resp, body := postJSON(t, server.URL+"/v1/chat/completions",
		`{"model":"deepseek-chat","messages":[{"role":"user","content":"hi"}]}`, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	if gotPath != "/v1/chat/completions" {
		t.Fatalf("expected /v1/chat/completions, got %q", gotPath)
	}
}

func TestUpstreamBaseQueryPreserved(t *testing.T) {
	var gotQuery string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()

	proxy, _, _ := newCompatProxy(t, upstream.URL+"/v1?api-version=2026-01-01")
	server := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer server.Close()

	resp, body := postJSON(t, server.URL+"/v1/chat/completions?trace=abc",
		`{"model":"deepseek-chat","messages":[{"role":"user","content":"hi"}]}`, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	if gotQuery != "api-version=2026-01-01&trace=abc" {
		t.Fatalf("base query not preserved: %q", gotQuery)
	}
}

func TestBranchDoesNotOverwriteExistingTurn(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","usage":{"prompt_tokens":100,"completion_tokens":10,"prompt_tokens_details":{"cached_tokens":50}}}`))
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
	})
	t.Cleanup(func() { _ = store.Close() })
	t.Cleanup(proxy.WaitForBackfill)

	server := httptest.NewServer(NewHandler(proxy, nil, nil))
	defer server.Close()

	system := strings.Repeat("system ", 60)
	u1 := "first " + strings.Repeat("x", 100)
	a1 := "answer " + strings.Repeat("A", 200)
	u2 := "second " + strings.Repeat("y", 100)
	a2 := "branch " + strings.Repeat("B", 200)
	u3 := "branch question " + strings.Repeat("z", 100)
	mk := func(messages []map[string]string) string {
		data, _ := json.Marshal(map[string]interface{}{"model": "deepseek-chat", "messages": messages})
		return string(data)
	}

	requests := [][]map[string]string{
		{{"role": "system", "content": system}, {"role": "user", "content": u1}},
		{{"role": "system", "content": system}, {"role": "user", "content": u1}, {"role": "assistant", "content": a1}, {"role": "user", "content": u2}},
		// Regeneration branch: same root as turn 1, different assistant/answer.
		{{"role": "system", "content": system}, {"role": "user", "content": u1}, {"role": "assistant", "content": a2}, {"role": "user", "content": u3}},
	}
	for i, messages := range requests {
		resp, body := postJSON(t, server.URL+"/v1/chat/completions", mk(messages), nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("request %d failed: %d %s", i+1, resp.StatusCode, body)
		}
	}

	proxy.WaitForBackfill()
	sessions, err := store.ListSessions(10, 0)
	if err != nil || len(sessions) != 1 {
		for _, s := range sessions {
			turns, _ := store.GetSessionTurns(s.ID)
			t.Logf("session %s: %d turns", s.ID, len(turns))
			for _, turn := range turns {
				t.Logf("  turn %d", turn.TurnNumber)
			}
		}
		t.Fatalf("expected 1 session, got %d (%v)", len(sessions), err)
	}
	turns := waitForTurns(t, store, sessions[0].ID, 3)
	seen := map[int]bool{}
	for _, turn := range turns {
		if seen[turn.TurnNumber] {
			t.Fatalf("duplicate turn number %d", turn.TurnNumber)
		}
		seen[turn.TurnNumber] = true
	}
	if !seen[1] || !seen[2] || !seen[3] {
		t.Fatalf("expected turns 1,2,3, got %v", seen)
	}
}

func TestRequestNodesPersisted(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","usage":{"prompt_tokens":1000,"completion_tokens":10,"prompt_cache_hit_tokens":768,"prompt_cache_miss_tokens":232}}`))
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
	})
	t.Cleanup(func() { _ = store.Close() })
	t.Cleanup(proxy.WaitForBackfill)
	server := httptest.NewServer(NewHandler(proxy, nil, nil))
	defer server.Close()

	payloads := []string{
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"sys"},{"role":"user","content":"u1"}]}`,
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"sys"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`,
	}
	for _, payload := range payloads {
		resp, body := postJSON(t, server.URL+"/v1/chat/completions", payload, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("request failed: %d %s", resp.StatusCode, body)
		}
	}
	proxy.WaitForBackfill()

	sessions, err := store.ListSessions(10, 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d (%v)", len(sessions), err)
	}
	nodes, err := store.ListSessionNodes(sessions[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 {
		t.Fatalf("expected 2 request nodes, got %d", len(nodes))
	}
	if nodes[0].ParentID != "" || nodes[1].ParentID != nodes[0].RequestID {
		t.Fatalf("parent chain mismatch: %+v", nodes)
	}
	if nodes[1].PromptTokens != 1000 || nodes[1].CacheHitTokens != 768 || nodes[1].OutputTokens != 10 {
		t.Fatalf("node usage not updated: %+v", nodes[1])
	}
}

func TestUnitPredictionAndCalibration(t *testing.T) {
	var calls int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		cached := 0
		prompt := 1000
		if calls > 1 {
			cached = 1000
			prompt = 1200
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","usage":{"prompt_tokens":` + itoa(prompt) + `,"completion_tokens":10,"prompt_cache_hit_tokens":` + itoa(cached) + `,"prompt_cache_miss_tokens":` + itoa(prompt-cached) + `}}`))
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
	server := httptest.NewServer(NewHandler(proxy, nil, nil))
	defer server.Close()

	system := strings.Repeat("system ", 40)
	payload1 := `{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"}]}`
	payload2 := `{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`

	resp, body := postJSON(t, server.URL+"/v1/chat/completions", payload1, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("turn1 failed: %d %s", resp.StatusCode, body)
	}
	sessions, err := store.ListSessions(10, 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d (%v)", len(sessions), err)
	}
	waitForTurns(t, store, sessions[0].ID, 1)

	resp, body = postJSON(t, server.URL+"/v1/chat/completions", payload2, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("turn2 failed: %d %s", resp.StatusCode, body)
	}
	turns := waitForTurns(t, store, sessions[0].ID, 2)

	if turns[0].PredictedHitTokens != 0 {
		t.Fatalf("turn1 prediction should be 0, got %d", turns[0].PredictedHitTokens)
	}
	if turns[1].PredictedHitTokens != 1000 {
		t.Fatalf("turn2 prediction should be 1000, got %d", turns[1].PredictedHitTokens)
	}
	if turns[1].CacheHit == nil || !*turns[1].CacheHit {
		t.Fatalf("turn2 should be an actual hit, got %v", turns[1].CacheHit)
	}
	if turns[1].TokenUsage == nil || turns[1].TokenUsage.CachedInputTokens != 1000 {
		t.Fatalf("turn2 actual usage mismatch: %+v", turns[1].TokenUsage)
	}

	units, err := store.ListUnits("openai", "deepseek-chat", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(units) == 0 {
		t.Fatal("expected cache units to be persisted")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func TestPromptDiffAPI(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","usage":{"prompt_tokens":1000,"completion_tokens":10,"prompt_cache_hit_tokens":800,"prompt_cache_miss_tokens":200}}`))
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

	system := strings.Repeat("system ", 40)
	payloads := []string{
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"}]}`,
		`{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`,
	}
	for _, payload := range payloads {
		resp, body := postJSON(t, server.URL+"/v1/chat/completions", payload, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("request failed: %d %s", resp.StatusCode, body)
		}
	}
	proxy.WaitForBackfill()

	sessions, err := store.ListSessions(10, 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d (%v)", len(sessions), err)
	}
	sid := sessions[0].ID

	resp, err := http.Get(server.URL + "/api/turns/" + sid + "_1/prompt-diff")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "null\n" && string(body) != "null" {
		t.Fatalf("turn1 prompt diff should be null, got %q", body)
	}

	resp, err = http.Get(server.URL + "/api/turns/" + sid + "_2/prompt-diff")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("prompt diff failed: %d %s", resp.StatusCode, body)
	}
	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if result["kind"] != "append_only" {
		t.Fatalf("expected append_only, got %s", body)
	}
	if result["prompt_equal"] != false {
		t.Fatalf("expected prompt_equal=false, got %s", body)
	}
}

func TestOptimizerS2AppendsChangedTail(t *testing.T) {
	var bodies []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(data))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","usage":{"prompt_tokens":1000,"completion_tokens":10,"prompt_cache_hit_tokens":1000,"prompt_cache_miss_tokens":0}}`))
	}))
	defer upstream.Close()

	blobs := storage.NewBlobStore(t.TempDir())
	store, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	tree := cache.New()
	proxy := NewProxy(attrib.New(tree, blobs), tree, blobs, store, optimizer.New(), ProxyConfig{
		UpstreamURL:   upstream.URL,
		TTL:           time.Hour,
		UnitTTL:       time.Hour,
		OptimizerMode: optimizer.ModeS2,
	})
	t.Cleanup(func() { _ = store.Close() })
	t.Cleanup(proxy.WaitForBackfill)
	server := httptest.NewServer(NewHandler(proxy, nil, nil))
	defer server.Close()

	system := strings.Repeat("system ", 60)
	payload1 := `{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"old question"}]}`
	payload2 := `{"model":"deepseek-chat","messages":[{"role":"system","content":"` + system + `"},{"role":"user","content":"new question"}]}`

	resp, body := postJSON(t, server.URL+"/v1/chat/completions", payload1, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("turn1 failed: %d %s", resp.StatusCode, body)
	}
	sessions, err := store.ListSessions(10, 0)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d (%v)", len(sessions), err)
	}
	waitForTurns(t, store, sessions[0].ID, 1)

	resp, body = postJSON(t, server.URL+"/v1/chat/completions", payload2, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("turn2 failed: %d %s", resp.StatusCode, body)
	}
	turns := waitForTurns(t, store, sessions[0].ID, 2)

	if len(bodies) != 2 {
		t.Fatalf("expected 2 upstream bodies, got %d", len(bodies))
	}
	var forwarded struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(bodies[1]), &forwarded); err != nil {
		t.Fatal(err)
	}
	if len(forwarded.Messages) != 3 {
		t.Fatalf("expected baseline prefix + new tail (3 messages), got %d: %s", len(forwarded.Messages), bodies[1])
	}
	if forwarded.Messages[1].Content != "old question" || forwarded.Messages[2].Content != "new question" {
		t.Fatalf("unexpected optimized messages: %+v", forwarded.Messages)
	}
	if turns[1].OptimizerMode != "s2" || turns[1].OptimizerReason == "" {
		t.Fatalf("optimizer outcome not recorded: %+v", turns[1])
	}
	if _, err := blobs.Load(sessions[0].ID, 2, "optimized"); err != nil {
		t.Fatalf("expected optimized blob: %v", err)
	}
}
