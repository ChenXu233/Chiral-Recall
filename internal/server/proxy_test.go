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

func TestProxyPipeline_NonStreaming(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"id":      "cmpl-xxx",
			"object":  "chat.completion",
			"choices": []interface{}{map[string]interface{}{"message": map[string]interface{}{"role": "assistant", "content": "Hello!"}}},
			"usage": map[string]interface{}{
				"prompt_tokens":     100,
				"completion_tokens": 50,
				"cached_tokens":     0,
			},
		})
	}))
	defer upstream.Close()

	blobStore := storage.NewBlobStore(t.TempDir())
	sqliteStore, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer sqliteStore.Close()

	tree := cache.New()
	attributor := attrib.New(tree, blobStore)
	opt := optimizer.New()

	proxy := &Proxy{
		attributor: attributor,
		tree:       tree,
		blobs:      blobStore,
		sqlite:     sqliteStore,
		optimizer:  opt,
		config: ProxyConfig{
			UpstreamURL: upstream.URL,
			APIKey:      "sk-test",
			Provider:    "openai",
			TTL:         time.Hour,
		},
		client: &http.Client{},
	}

	proxyServer := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer proxyServer.Close()

	reqBody := `{"model":"gpt-4","messages":[{"role":"user","content":"hi"}]}`
	resp, err := http.Post(proxyServer.URL+"/v1/chat/completions", "application/json",
		strings.NewReader(reqBody))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(respBody), "cmpl-xxx") {
		t.Errorf("response missing expected upstream data: %s", string(respBody))
	}

	sessions, err := sqliteStore.ListSessions(10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) == 0 {
		t.Fatal("expected at least one session to be created")
	}
	session := sessions[0]

	var turn *types.Turn
	for i := 0; i < 20; i++ {
		turns, err := sqliteStore.GetSessionTurns(session.ID)
		if err == nil && len(turns) > 0 {
			turn = turns[0]
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if turn == nil {
		t.Fatal("expected turn to be backfilled")
	}
	if turn.SessionID != session.ID {
		t.Errorf("expected session %s, got %s", session.ID, turn.SessionID)
	}
	if turn.TurnNumber != 1 {
		t.Errorf("expected turn number 1, got %d", turn.TurnNumber)
	}
	if turn.CacheHit == nil {
		t.Fatal("expected cache_hit to be set")
	}
	if *turn.CacheHit {
		t.Error("expected cache_hit=false (no cached tokens in mock response)")
	}

	blobData, err := blobStore.Load(session.ID, 1, "raw")
	if err != nil {
		t.Fatalf("expected raw blob to be saved: %v", err)
	}
	if !strings.Contains(string(blobData), "gpt-4") {
		t.Errorf("raw blob missing expected content: %s", string(blobData))
	}
}

func TestProxyPipeline_UnknownProvider(t *testing.T) {
	proxy := &Proxy{
		config: ProxyConfig{UpstreamURL: "http://localhost:9999"},
		client: &http.Client{},
	}

	proxyServer := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer proxyServer.Close()

	resp, err := http.Post(proxyServer.URL+"/v1/unknown", "application/json",
		strings.NewReader(`{"model":"gpt-4"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", resp.StatusCode)
	}
}

func TestProxyPipeline_OptimizedRequest(t *testing.T) {
	var capturedBody []byte
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"id": "cmpl-optimized",
			"usage": map[string]interface{}{
				"prompt_tokens":     100,
				"completion_tokens": 50,
				"cached_tokens":     10,
			},
		})
	}))
	defer upstream.Close()

	blobStore := storage.NewBlobStore(t.TempDir())
	sqliteStore, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer sqliteStore.Close()

	tree := cache.New()
	attributor := attrib.New(tree, blobStore)
	opt := optimizer.New()

	proxy := &Proxy{
		attributor: attributor,
		tree:       tree,
		blobs:      blobStore,
		sqlite:     sqliteStore,
		optimizer:  opt,
		config: ProxyConfig{
			UpstreamURL:     upstream.URL,
			APIKey:          "sk-test",
			Provider:        "openai",
			TTL:             time.Hour,
			EnableOptimizer: true,
		},
		client: &http.Client{},
	}

	proxyServer := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer proxyServer.Close()

	reqBody := `{"model":"gpt-4","messages":[{"role":"user","content":"hi"}]}`
	resp, err := http.Post(proxyServer.URL+"/v1/chat/completions", "application/json",
		strings.NewReader(reqBody))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}

	if len(capturedBody) == 0 {
		t.Fatal("expected upstream to receive request body")
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal(capturedBody, &parsed); err != nil {
		t.Errorf("upstream body should be valid JSON: %v", err)
	}
}

func TestSSERelay(t *testing.T) {
	sseInput := "data: {\"choices\":[{\"delta\":{\"content\":\"Hello\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\" world\"}}]}\n\ndata: [DONE]\n\n"
	reader, writer := io.Pipe()

	resultCh := make(chan []byte, 1)
	go func() {
		recorder := httptest.NewRecorder()
		buf := RelayStream(recorder, reader)
		resultCh <- buf
	}()

	writer.Write([]byte(sseInput))
	writer.Close()

	select {
	case result := <-resultCh:
		if string(result) != sseInput {
			t.Errorf("relay buffer mismatch:\nexpected: %q\ngot:     %q", sseInput, string(result))
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for relay to complete")
	}
}

func TestNewHandler(t *testing.T) {
	blobStore := storage.NewBlobStore(t.TempDir())
	sqliteStore, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer sqliteStore.Close()

	tree := cache.New()
	attributor := attrib.New(tree, blobStore)
	opt := optimizer.New()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"cmpl-xxx","usage":{"prompt_tokens":10,"completion_tokens":5,"cached_tokens":0}}`))
	}))
	defer upstream.Close()

	proxy := &Proxy{
		attributor: attributor,
		tree:       tree,
		blobs:      blobStore,
		sqlite:     sqliteStore,
		optimizer:  opt,
		config: ProxyConfig{
			UpstreamURL: upstream.URL,
			APIKey:      "sk-test",
			TTL:         time.Hour,
		},
		client: &http.Client{},
	}
	handler := NewHandler(proxy, nil, nil)

	req := httptest.NewRequest("GET", "/health", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("health endpoint expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "ok") {
		t.Errorf("health response missing 'ok': %s", w.Body.String())
	}

	req2 := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"gpt-4","messages":[{"role":"user","content":"hi"}]}`))
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)
	if w2.Code == http.StatusNotFound {
		t.Error("v1/chat/completions should be registered, got 404")
	}
	if w2.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w2.Code)
	}

	req3 := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{}`))
	w3 := httptest.NewRecorder()
	handler.ServeHTTP(w3, req3)
	if w3.Code == http.StatusNotFound {
		t.Error("v1/messages should be registered, got 404")
	}

	req4 := httptest.NewRequest("GET", "/unknown", nil)
	w4 := httptest.NewRecorder()
	handler.ServeHTTP(w4, req4)
	if w4.Code != http.StatusNotFound {
		t.Errorf("unknown route expected 404, got %d", w4.Code)
	}
}

func TestSimulatedCacheHit(t *testing.T) {
	// Simulated cache hit now uses LCP matching on canonical serialization,
	// matching the attribution engine's logic. With an empty tree, any
	// request should report simulatedHit = false (matchLen < threshold).
	req := &types.Request{
		Provider: "openai",
		Model:    "gpt-4o",
		System:   "Be helpful",
		Messages: []types.Message{{Role: "user", Content: "hi"}},
	}
	simKey := attrib.SerializeRequestCanonical(req)
	tree := cache.New()
	_, matchLen := tree.LCP(simKey)
	simulatedHit := matchLen >= attrib.DefaultThreshold
	if simulatedHit {
		t.Errorf("empty tree should not produce simulated hit")
	}
}

func TestParseCacheHit(t *testing.T) {
	tests := []struct {
		name     string
		response string
		want     bool
	}{
		{name: "OpenAI no cache", response: `{"usage":{"prompt_tokens":100,"prompt_tokens_details":{"cached_tokens":0}}}`, want: false},
		{name: "OpenAI with cache", response: `{"usage":{"prompt_tokens":100,"prompt_tokens_details":{"cached_tokens":50}}}`, want: true},
		{name: "Anthropic no cache", response: `{"usage":{"input_tokens":100,"cache_read_input_tokens":0}}`, want: false},
		{name: "Anthropic with cache", response: `{"usage":{"input_tokens":100,"cache_read_input_tokens":50}}`, want: true},
		{name: "Invalid JSON", response: `invalid`, want: false},
		{name: "Empty response", response: ``, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseCacheHit([]byte(tt.response))
			if got != tt.want {
				t.Errorf("parseCacheHit(%q) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestParseUsage(t *testing.T) {
	tests := []struct {
		name     string
		response string
		want     *types.Usage
	}{
		{name: "OpenAI usage", response: `{"usage":{"prompt_tokens":100,"completion_tokens":50,"cached_tokens":10}}`, want: &types.Usage{InputTokens: 100, OutputTokens: 50, CachedInputTokens: 10}},
		{name: "Anthropic usage", response: `{"usage":{"input_tokens":200,"output_tokens":80,"cache_read_input_tokens":20}}`, want: &types.Usage{InputTokens: 200, OutputTokens: 80, CachedInputTokens: 20}},
		{name: "No cached tokens", response: `{"usage":{"prompt_tokens":50,"completion_tokens":25}}`, want: &types.Usage{InputTokens: 50, OutputTokens: 25, CachedInputTokens: 0}},
		{name: "Invalid JSON", response: `invalid`, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseUsage([]byte(tt.response))
			if !usageEqual(got, tt.want) {
				t.Errorf("parseUsage(%q) = %+v, want %+v", tt.name, got, tt.want)
			}
		})
	}
}

func usageEqual(a, b *types.Usage) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.InputTokens == b.InputTokens &&
		a.OutputTokens == b.OutputTokens &&
		a.CachedInputTokens == b.CachedInputTokens
}

func TestProxyPipeline_CreatesSession(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"id": "cmpl-session-test",
			"usage": map[string]interface{}{
				"prompt_tokens":     100,
				"completion_tokens": 50,
				"cached_tokens":     0,
			},
		})
	}))
	defer upstream.Close()

	blobStore := storage.NewBlobStore(t.TempDir())
	sqliteStore, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer sqliteStore.Close()

	tree := cache.New()
	attributor := attrib.New(tree, blobStore)
	opt := optimizer.New()

	proxy := &Proxy{
		attributor: attributor,
		tree:       tree,
		blobs:      blobStore,
		sqlite:     sqliteStore,
		optimizer:  opt,
		config: ProxyConfig{
			UpstreamURL: upstream.URL,
			APIKey:      "sk-test",
			TTL:         time.Hour,
		},
		client: &http.Client{},
	}

	proxyServer := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer proxyServer.Close()

	resp, err := http.Post(proxyServer.URL+"/v1/chat/completions", "application/json",
		strings.NewReader(`{"model":"gpt-4","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}

	sessions, err := sqliteStore.ListSessions(10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) == 0 {
		t.Fatal("expected session to be created")
	}
	firstSession := sessions[0]
	if firstSession.Provider != "openai" {
		t.Errorf("expected provider openai, got %s", firstSession.Provider)
	}
	if firstSession.Model != "gpt-4" {
		t.Errorf("expected model gpt-4, got %s", firstSession.Model)
	}
}

// TestMultiTurnSession verifies that multiple turns within the same session
// are accumulated correctly: each turn is persisted, turn numbers increment,
// and blobs are saved for every turn.
func TestMultiTurnSession(t *testing.T) {
	// All turns use the same request body so attribution links them to one session.
	// This validates turn accumulation, blob persistence, and session tracking
	// across multiple requests through the full proxy pipeline.
	reqBody := `{"model":"gpt-4","messages":[{"role":"system","content":"You are helpful"},{"role":"user","content":"Hello"}]}`

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"id":     "cmpl-multi-turn",
			"object": "chat.completion",
			"choices": []interface{}{map[string]interface{}{
				"message": map[string]interface{}{"role": "assistant", "content": "OK"},
			}},
			"usage": map[string]interface{}{
				"prompt_tokens":     100,
				"completion_tokens": 50,
				"cached_tokens":     0,
			},
		})
	}))
	defer upstream.Close()

	blobStore := storage.NewBlobStore(t.TempDir())
	sqliteStore, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer sqliteStore.Close()

	tree := cache.New()
	attributor := attrib.New(tree, blobStore)
	opt := optimizer.New()

	proxy := &Proxy{
		attributor: attributor,
		tree:       tree,
		blobs:      blobStore,
		sqlite:     sqliteStore,
		optimizer:  opt,
		config: ProxyConfig{
			UpstreamURL: upstream.URL,
			APIKey:      "sk-test",
			Provider:    "openai",
			TTL:         time.Hour,
		},
		client: &http.Client{},
	}

	proxyServer := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer proxyServer.Close()

	// Send 3 identical requests — they should accumulate in one session.
	for i := 0; i < 3; i++ {
		resp, err := http.Post(proxyServer.URL+"/v1/chat/completions",
			"application/json", strings.NewReader(reqBody))
		if err != nil {
			t.Fatalf("turn %d: post failed: %v", i+1, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("turn %d: expected 200, got %d", i+1, resp.StatusCode)
		}
	}

	// Verify sessions exist
	sessions, err := sqliteStore.ListSessions(10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) == 0 {
		t.Fatal("no sessions created")
	}
	session := sessions[0]

	// Verify turns exist (backfill is async, so we retry)
	var recordedTurns []*types.Turn
	for attempt := 0; attempt < 40; attempt++ {
		recordedTurns, err = sqliteStore.GetSessionTurns(session.ID)
		if err == nil && len(recordedTurns) >= 3 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(recordedTurns) < 3 {
		t.Fatalf("expected 3 turns, got %d", len(recordedTurns))
	}
	// Re-fetch session to get updated TurnCount from async backfills
	session, err = sqliteStore.GetSession(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if session.TurnCount != 3 {
		t.Errorf("expected TurnCount=3, got %d", session.TurnCount)
	}

	// Turn numbers should be 1, 2, 3
	for i, turn := range recordedTurns {
		expectedNum := i + 1
		if turn.TurnNumber != expectedNum {
			t.Errorf("turn %d: expected turn_number %d, got %d", i, expectedNum, turn.TurnNumber)
		}
		if turn.SessionID != session.ID {
			t.Errorf("turn %d: expected session_id %s, got %s", i, session.ID, turn.SessionID)
		}
		if turn.CacheHit == nil {
			t.Errorf("turn %d: expected cache_hit to be set", i)
		}
	}

	// Blobs should exist for each turn
	for i := 1; i <= 3; i++ {
		blobData, err := blobStore.Load(session.ID, i, "raw")
		if err != nil {
			t.Errorf("turn %d: expected raw blob: %v", i, err)
			continue
		}
		if !strings.Contains(string(blobData), "gpt-4") {
			t.Errorf("turn %d: raw blob missing expected content", i)
		}
	}
}

func TestProxyPipeline_Streaming(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		chunks := []string{
			`data: {"id":"cmpl-stream","object":"chat.completion.chunk","choices":[{"delta":{"role":"assistant"},"index":0}]}` + "\n\n",
			`data: {"id":"cmpl-stream","object":"chat.completion.chunk","choices":[{"delta":{"content":"Hello"},"index":0}]}` + "\n\n",
			`data: {"id":"cmpl-stream","object":"chat.completion.chunk","choices":[{"delta":{"content":" world"},"index":0}]}` + "\n\n",
			"data: [DONE]\n\n",
		}
		for _, chunk := range chunks {
			w.Write([]byte(chunk))
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer upstream.Close()

	blobStore := storage.NewBlobStore(t.TempDir())
	sqliteStore, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer sqliteStore.Close()

	tree := cache.New()
	attributor := attrib.New(tree, blobStore)
	opt := optimizer.New()

	proxy := &Proxy{
		attributor: attributor,
		tree:       tree,
		blobs:      blobStore,
		sqlite:     sqliteStore,
		optimizer:  opt,
		config: ProxyConfig{
			UpstreamURL: upstream.URL,
			APIKey:      "sk-test",
			Provider:    "openai",
			TTL:         time.Hour,
		},
		client: &http.Client{},
	}

	proxyServer := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer proxyServer.Close()

	reqBody := `{"model":"gpt-4","messages":[{"role":"user","content":"hi"}],"stream":true}`
	req, err := http.NewRequest("POST", proxyServer.URL+"/v1/chat/completions",
		strings.NewReader(reqBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	// Read full SSE response body
	fullBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(fullBody), "Hello") {
		t.Errorf("response missing expected SSE content: %s", string(fullBody))
	}
	if !strings.Contains(string(fullBody), "[DONE]") {
		t.Errorf("response missing [DONE] marker: %s", string(fullBody))
	}

	// Wait for async backfill
	time.Sleep(100 * time.Millisecond)

	sessions, err := sqliteStore.ListSessions(10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) == 0 {
		t.Fatal("expected session to be created")
	}

	var recordedTurns []*types.Turn
	for attempt := 0; attempt < 20; attempt++ {
		recordedTurns, err = sqliteStore.GetSessionTurns(sessions[0].ID)
		if err == nil && len(recordedTurns) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(recordedTurns) == 0 {
		t.Fatal("expected turn to be backfilled for streaming request")
	}

	// Verify blob was saved
	blobData, err := blobStore.Load(sessions[0].ID, 1, "raw")
	if err != nil {
		t.Fatalf("expected raw blob to be saved: %v", err)
	}
	if !strings.Contains(string(blobData), "gpt-4") {
		t.Errorf("raw blob missing expected content: %s", string(blobData))
	}
}
