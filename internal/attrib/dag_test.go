package attrib

import (
	"strings"
	"testing"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/adapter"
	"github.com/ChenXu233/Chiral-Recall/internal/cache"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func dagRequest(t *testing.T, body string) *types.Request {
	t.Helper()
	req, err := adapter.Decode("openai", []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func TestRequestPrefixDAG(t *testing.T) {
	blobs := storage.NewBlobStore(t.TempDir())
	store, err := storage.NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	tree := cache.New()
	a := New(tree, blobs)
	a.SetNodeStore(store)

	rootReq := dagRequest(t, `{"model":"deepseek-chat","messages":[{"role":"system","content":"sys"},{"role":"user","content":"u1"}]}`)
	root, isNew, _, err := a.AttributeNode(rootReq)
	if err != nil {
		t.Fatal(err)
	}
	if !isNew || root.TurnNumber != 1 || root.ParentID != "" {
		t.Fatalf("unexpected root: %+v isNew=%v", root, isNew)
	}
	if root.SessionID == "" || root.BranchID == "" || root.RequestID == "" {
		t.Fatalf("root missing identity: %+v", root)
	}

	nextReq := dagRequest(t, `{"model":"deepseek-chat","messages":[{"role":"system","content":"sys"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`)
	next, isNew, _, err := a.AttributeNode(nextReq)
	if err != nil {
		t.Fatal(err)
	}
	if isNew || next.SessionID != root.SessionID || next.ParentID != root.RequestID {
		t.Fatalf("append-only not linked: %+v", next)
	}
	if next.TurnNumber != 2 || next.BranchID != root.BranchID {
		t.Fatalf("append-only branch/turn mismatch: %+v", next)
	}

	branchReq := dagRequest(t, `{"model":"deepseek-chat","messages":[{"role":"system","content":"sys"},{"role":"user","content":"u1"},{"role":"assistant","content":"a2"},{"role":"user","content":"u3"}]}`)
	branch, isNew, _, err := a.AttributeNode(branchReq)
	if err != nil {
		t.Fatal(err)
	}
	if isNew || branch.SessionID != root.SessionID || branch.ParentID != root.RequestID {
		t.Fatalf("branch not linked to root: %+v", branch)
	}
	if branch.TurnNumber != 3 || branch.BranchID == root.BranchID {
		t.Fatalf("branch should be a new turn/branch: %+v", branch)
	}

	otherReq := dagRequest(t, `{"model":"deepseek-chat","messages":[{"role":"system","content":"other"},{"role":"user","content":"u1"}]}`)
	other, isNew, _, err := a.AttributeNode(otherReq)
	if err != nil {
		t.Fatal(err)
	}
	if !isNew || other.SessionID == root.SessionID || other.ParentID != "" {
		t.Fatalf("different conversation should be a new root: %+v", other)
	}

	nodes, err := store.ListSessionNodes(root.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 3 {
		t.Fatalf("expected 3 nodes in root session, got %d", len(nodes))
	}
	if nodes[0].RequestID != root.RequestID || nodes[1].RequestID != next.RequestID || nodes[2].RequestID != branch.RequestID {
		t.Fatalf("node order mismatch: %+v", nodes)
	}

	got, err := store.GetNode(next.RequestID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ParentID != root.RequestID || got.SessionID != root.SessionID {
		t.Fatalf("persisted node mismatch: %+v", got)
	}

	if err := store.UpdateNodeUsage(next.RequestID, 1000, 768, 10); err != nil {
		t.Fatal(err)
	}
	got, _ = store.GetNode(next.RequestID)
	if got.PromptTokens != 1000 || got.CacheHitTokens != 768 || got.OutputTokens != 10 {
		t.Fatalf("node usage not persisted: %+v", got)
	}

	if root.CreatedAt.IsZero() || time.Since(root.CreatedAt) > time.Minute {
		t.Fatalf("unexpected created_at: %v", root.CreatedAt)
	}
}

func TestChangedLastMessageSameSession(t *testing.T) {
	blobs := storage.NewBlobStore(t.TempDir())
	tree := cache.New()
	a := New(tree, blobs)
	system := "system " + strings.Repeat("x", 400)
	req1 := dagRequest(t, `{"model":"deepseek-chat","messages":[{"role":"system","content":"`+system+`"},{"role":"user","content":"old question"}]}`)
	if _, _, _, err := a.AttributeNode(req1); err != nil {
		t.Fatal(err)
	}
	req2 := dagRequest(t, `{"model":"deepseek-chat","messages":[{"role":"system","content":"`+system+`"},{"role":"user","content":"new question"}]}`)
	node, isNew, dt, err := a.AttributeNode(req2)
	if err != nil {
		t.Fatal(err)
	}
	if isNew {
		t.Fatalf("changed last message should stay in session: %+v dt=%s", node, dt)
	}
}
