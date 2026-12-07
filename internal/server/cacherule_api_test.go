package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ChenXu233/Chiral-Recall/internal/storage"
)

// TestDeploymentCacheRuleMergesSessions checks that the deployment-wide rule
// aggregates sessions instead of reporting one session's guess.
func TestDeploymentCacheRuleMergesSessions(t *testing.T) {
	blobs := storage.NewBlobStore(t.TempDir())
	store, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	server := httptest.NewServer(NewHandler(&Proxy{config: ProxyConfig{}}, NewDashboard(store, blobs), nil))
	defer server.Close()

	payload := getJSON(t, server.URL+"/api/cache-rule?provider=openai&model=gpt-5.6")
	var parsed struct {
		Provider     string `json:"provider"`
		Model        string `json:"model"`
		SessionsUsed int    `json:"sessions_used"`
		Rule         struct {
			Provider string `json:"provider"`
		} `json:"rule"`
		Inferred struct {
			Confidence string   `json:"confidence"`
			Warnings   []string `json:"warnings"`
		} `json:"inferred"`
	}
	if err := json.Unmarshal(payload, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.SessionsUsed != 0 {
		t.Fatalf("no traffic yet, expected 0 sessions used, got %d", parsed.SessionsUsed)
	}
	if parsed.Inferred.Confidence != "none" {
		t.Fatalf("an empty deployment must claim no confidence, got %q", parsed.Inferred.Confidence)
	}
	if len(parsed.Inferred.Warnings) == 0 {
		t.Fatal("an empty deployment must warn instead of returning zeros")
	}
	if parsed.Rule.Provider != "openai" {
		t.Fatalf("the requested rule must be returned, got %q", parsed.Rule.Provider)
	}

	resp, err := http.Get(server.URL + "/api/cache-rule?sessions=0")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("a zero session count is a client error, got %d", resp.StatusCode)
	}
}
