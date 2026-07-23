package storage

import (
	"fmt"
	"os"
	"path/filepath"
)

// BlobStore provides filesystem-backed storage for large binary blobs (raw/optimized request bodies).
type BlobStore struct {
	root string
}

// NewBlobStore creates a BlobStore rooted at the given directory. The directory is created if it
// does not exist.
func NewBlobStore(root string) *BlobStore {
	return &BlobStore{root: root}
}

// Save writes data to the blob path for the given session, turn, and suffix. Parent directories are
// created as needed.
func (b *BlobStore) Save(sessionID string, turnNumber int, suffix string, data []byte) (string, error) {
	p := b.BlobPath(sessionID, turnNumber, suffix)
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return "", fmt.Errorf("mkdir blob dir: %w", err)
	}
	if err := os.WriteFile(p, data, 0644); err != nil {
		return "", fmt.Errorf("write blob: %w", err)
	}
	return p, nil
}

// Load reads data from the blob path for the given session, turn, and suffix.
func (b *BlobStore) Load(sessionID string, turnNumber int, suffix string) ([]byte, error) {
	p := b.BlobPath(sessionID, turnNumber, suffix)
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("read blob: %w", err)
	}
	return data, nil
}

// BlobPath returns the expected filesystem path for a blob without performing I/O.
// Directory structure: {root}/blobs/{session_id}/{turn_number}_{suffix}.json
func (b *BlobStore) BlobPath(sessionID string, turnNumber int, suffix string) string {
	return filepath.Join(b.root, "blobs", sessionID, fmt.Sprintf("%d_%s.json", turnNumber, suffix))
}
