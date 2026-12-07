package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/attrib"
	"github.com/ChenXu233/Chiral-Recall/internal/cache"
	"github.com/ChenXu233/Chiral-Recall/internal/optimizer"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func TestSessionListPagination(t *testing.T) {
	blobs := storage.NewBlobStore(t.TempDir())
	store, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	for i := 0; i < 3; i++ {
		now := time.Now()
		session := &types.Session{
			ID:        fmt.Sprintf("sess_%02d", i),
			Provider:  "openai",
			Model:     "deepseek-chat",
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := store.CreateSession(session); err != nil {
			t.Fatal(err)
		}
	}

	proxy := NewProxy(attrib.New(cache.New(), blobs), cache.New(), blobs, store, optimizer.New(), ProxyConfig{})
	server := httptest.NewServer(NewHandler(proxy, NewDashboard(store, blobs), nil))
	defer server.Close()

	type listPayload struct {
		Sessions []types.Session `json:"sessions"`
		Limit    int             `json:"limit"`
		Offset   int             `json:"offset"`
		Total    int             `json:"total"`
	}
	var page listPayload
	if err := json.Unmarshal(getJSON(t, server.URL+"/api/sessions?limit=2&offset=0"), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Sessions) != 2 || page.Total != 3 || page.Limit != 2 || page.Offset != 0 {
		t.Fatalf("first page: %+v", page)
	}

	var second listPayload
	if err := json.Unmarshal(getJSON(t, server.URL+"/api/sessions?limit=2&offset=2"), &second); err != nil {
		t.Fatal(err)
	}
	if len(second.Sessions) != 1 || second.Total != 3 || second.Offset != 2 {
		t.Fatalf("second page: %+v", second)
	}
	if second.Sessions[0].ID == page.Sessions[0].ID || second.Sessions[0].ID == page.Sessions[1].ID {
		t.Fatalf("pages overlap: %+v %+v", page.Sessions, second.Sessions)
	}

	resp, err := http.Get(server.URL + "/api/sessions?limit=0")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("limit=0 should be rejected, got %d", resp.StatusCode)
	}
}
