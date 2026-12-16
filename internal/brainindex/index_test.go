package brainindex

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpen_CreatesAnEmptyIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")

	index := open(t, path)

	if _, err := os.Stat(path); err != nil {
		t.Errorf("the index file: %v", err)
	}
	commit, err := index.Commit(t.Context())
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if commit != "" {
		t.Errorf("commit = %q, want none", commit)
	}
}

func open(t *testing.T, path string) *Index {
	t.Helper()
	index, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := index.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return index
}
