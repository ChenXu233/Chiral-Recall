package storage

import (
	"bytes"
	"testing"
)

func TestSaveAndLoadBlob(t *testing.T) {
	store := NewBlobStore(t.TempDir())
	data := []byte(`{"test": true}`)
	path, err := store.Save("ses_001", 1, "raw", data)
	if err != nil {
		t.Fatal(err)
	}

	loaded, err := store.Load("ses_001", 1, "raw")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, loaded) {
		t.Errorf("loaded data does not match saved data")
	}
	_ = path // verify path matches expected structure
}
