package storage

import (
	"testing"

	"github.com/chiral-recall/chiral-recall/internal/types"
)

func TestCreateAndQuerySession(t *testing.T) {
	db, err := NewSQLiteStore(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	s := &types.Session{ID: "ses_001", Provider: "openai", Model: "gpt-4o"}
	err = db.CreateSession(s)
	if err != nil {
		t.Fatal(err)
	}

	got, err := db.GetSession("ses_001")
	if err != nil {
		t.Fatal(err)
	}
	if got.Provider != "openai" {
		t.Errorf("expected openai, got %s", got.Provider)
	}
}
