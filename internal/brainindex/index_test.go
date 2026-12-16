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

func TestOpen_CardsAreFoundByFullTextSearch(t *testing.T) {
	index := open(t, filepath.Join(t.TempDir(), "index.db"))
	_, err := index.db.ExecContext(t.Context(),
		`INSERT INTO cards (path, title, body) VALUES (?, ?, ?)`,
		"cards/stale-lock.md", "Stale lock after a crash", "Remove the lock file by hand.")
	if err != nil {
		t.Fatalf("add a card: %v", err)
	}

	var path string
	err = index.db.QueryRowContext(t.Context(), `SELECT path FROM cards WHERE cards MATCH ?`, "crash").Scan(&path)

	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if want := "cards/stale-lock.md"; path != want {
		t.Errorf("found %q, want %q", path, want)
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
