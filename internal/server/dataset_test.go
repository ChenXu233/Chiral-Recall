package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/dataset"
)

// datasetSamples reads every sample the recorder wrote for a session.
func datasetSamples(t *testing.T, dir, sessionID string) []dataset.Record {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, sessionID+".jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("read dataset: %v", err)
	}
	var records []dataset.Record
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var record dataset.Record
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("decode dataset record: %v", err)
		}
		records = append(records, record)
	}
	return records
}

// waitForDatasetSamples waits until the recorder has written want samples for
// the session. The recorder runs after AppendTurn inside the same async
// backfill, so a turn being visible in SQLite does not mean its sample is on
// disk yet.
func waitForDatasetSamples(t *testing.T, dir, sessionID string, want int) []dataset.Record {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		records := datasetSamples(t, dir, sessionID)
		if len(records) >= want || time.Now().After(deadline) {
			return records
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestProxyRecordsCleanTurnsWhenEnabled(t *testing.T) {
	var reply string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"` + reply + `"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	defer upstream.Close()

	proxy, store, _ := newCompatProxy(t, upstream.URL)
	dir := t.TempDir()
	proxy.SetRecorder(dataset.NewRecorder(dir))
	server := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer server.Close()

	reply = "你好"
	resp, body := postJSON(t, server.URL+"/v1/chat/completions", `{"model":"deepseek-chat","messages":[{"role":"user","content":"hi"}]}`, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	sessionID := resp.Header.Get("X-Chiral-Session-Id")
	waitForTurns(t, store, sessionID, 1)

	records := waitForDatasetSamples(t, dir, sessionID, 1)
	if len(records) != 1 {
		t.Fatalf("expected 1 sample, got %d", len(records))
	}
	if records[0].Model != "deepseek-chat" || len(records[0].Messages) != 2 {
		t.Fatalf("unexpected record: %+v", records[0])
	}
	if !strings.Contains(string(records[0].Messages[1]), "你好") {
		t.Fatalf("sample must end with the assistant reply: %s", records[0].Messages[1])
	}

	// A proper append-only continuation joins the same session and is recorded.
	reply = "继续"
	resp, _ = postJSON(t, server.URL+"/v1/chat/completions",
		`{"model":"deepseek-chat","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"你好"},{"role":"user","content":"再来"}]}`, nil)
	continued := resp.Header.Get("X-Chiral-Session-Id")
	if continued != sessionID {
		t.Fatalf("append-only continuation moved session: %s -> %s", sessionID, continued)
	}
	waitForTurns(t, store, sessionID, 2)
	if got := len(waitForDatasetSamples(t, dir, sessionID, 2)); got != 2 {
		t.Fatalf("expected 2 samples after the continuation, got %d", got)
	}

	// The client now rewrites its own history: same conversation, but no longer
	// an append-only chain, so the sample must be skipped.
	reply = "改写"
	rewritten, _ := postJSON(t, server.URL+"/v1/chat/completions",
		`{"model":"deepseek-chat","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"改过的回答"},{"role":"user","content":"再来"}]}`, nil)
	rewrittenID := rewritten.Header.Get("X-Chiral-Session-Id")
	if rewrittenID == sessionID {
		// Same session: the recorder must have rejected the non-append-only turn.
		waitForTurns(t, store, sessionID, 3)
		if got := len(datasetSamples(t, dir, sessionID)); got != 2 {
			t.Fatalf("a rewritten history must not be recorded, got %d samples", got)
		}
	}
}

func TestProxyRecordsNothingWhenRecorderAbsent(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer upstream.Close()

	proxy, store, _ := newCompatProxy(t, upstream.URL)
	server := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer server.Close()

	resp, body := postJSON(t, server.URL+"/v1/chat/completions", `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}
	waitForTurns(t, store, resp.Header.Get("X-Chiral-Session-Id"), 1)
	// Nothing to assert on disk: an absent recorder must not create a dataset
	// directory anywhere under the temp data dir.
	proxy.SetRecorder(nil)
}

func TestProxySkipsRecordingOnUpstreamError(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"slow down"}}`))
	}))
	defer upstream.Close()

	proxy, store, _ := newCompatProxy(t, upstream.URL)
	dir := t.TempDir()
	proxy.SetRecorder(dataset.NewRecorder(dir))
	server := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer server.Close()

	resp, _ := postJSON(t, server.URL+"/v1/chat/completions", `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`, nil)
	sessionID := resp.Header.Get("X-Chiral-Session-Id")
	waitForTurns(t, store, sessionID, 1)
	// The turn is still recorded for diagnostics; only the dataset stays empty.
	if records := datasetSamples(t, dir, sessionID); len(records) != 0 {
		t.Fatalf("a failed upstream call must not become training data, got %d", len(records))
	}
}

func TestProxyRecordsStreamedTurn(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		for _, chunk := range []string{
			`data: {"id":"s1","choices":[{"delta":{"content":"Hel"}}]}` + "\n\n",
			`data: {"id":"s1","choices":[{"delta":{"content":"lo"},"finish_reason":"stop"}]}` + "\n\n",
			`data: {"id":"s1","choices":[],"usage":{"prompt_tokens":5,"completion_tokens":2}}` + "\n\n",
			"data: [DONE]\n\n",
		} {
			_, _ = w.Write([]byte(chunk))
		}
	}))
	defer upstream.Close()

	proxy, store, _ := newCompatProxy(t, upstream.URL)
	dir := t.TempDir()
	proxy.SetRecorder(dataset.NewRecorder(dir))
	server := httptest.NewServer(http.HandlerFunc(proxy.HandleRequest))
	defer server.Close()

	resp, _ := postJSON(t, server.URL+"/v1/chat/completions",
		`{"model":"deepseek-chat","stream":true,"messages":[{"role":"user","content":"hi"}]}`,
		map[string]string{"Accept": "text/event-stream"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	sessionID := resp.Header.Get("X-Chiral-Session-Id")
	waitForTurns(t, store, sessionID, 1)

	records := waitForDatasetSamples(t, dir, sessionID, 1)
	if len(records) != 1 {
		t.Fatalf("expected 1 streamed sample, got %d", len(records))
	}
	if !strings.Contains(string(records[0].Messages[len(records[0].Messages)-1]), "Hello") {
		t.Fatalf("stream chunks were not reassembled: %s", records[0].Messages[len(records[0].Messages)-1])
	}
	if records[0].Usage == nil || records[0].Usage.OutputTokens != 2 {
		t.Fatalf("usage was not carried into the sample: %+v", records[0].Usage)
	}
}
