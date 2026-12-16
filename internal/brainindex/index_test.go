package brainindex

import (
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestOpen_CreatesAnEmptyIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brain index?#%.db")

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

func TestOpen_LeavesTheFilePrivateToItsUser(t *testing.T) {
	tests := []struct {
		name  string
		write func(t *testing.T, path string)
	}{
		{name: "a new file", write: func(*testing.T, string) {}},
		{
			name: "an index that other users could read",
			write: func(t *testing.T, path string) {
				t.Helper()
				createIndex(t, path)
				if err := os.Chmod(path, 0o644); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "index.db")
			tt.write(t, path)

			open(t, path)

			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if mode := info.Mode().Perm(); mode != 0o600 {
				t.Errorf("the index file has mode %o, want 600", mode)
			}
		})
	}
}

func TestOpen_TwoAtOnceOnANewFileBothSucceed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	const openers = 8
	failures := make(chan error, openers)
	var group sync.WaitGroup

	for range openers {
		group.Go(func() {
			index, err := Open(t.Context(), path)
			if err != nil {
				failures <- err
				return
			}
			failures <- index.Close()
		})
	}
	group.Wait()
	close(failures)

	for err := range failures {
		if err != nil {
			t.Errorf("Open: %v", err)
		}
	}
}

func TestOpen_DoesNotWaitForAnotherNgThatIsWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	writer := open(t, path)
	writing, err := writer.db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatalf("begin writing: %v", err)
	}
	if _, err := writing.ExecContext(t.Context(), `UPDATE built_from SET commit_hash = 'half'`); err != nil {
		t.Fatalf("write: %v", err)
	}

	commit, err := open(t, path).Commit(t.Context())

	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if commit != "" {
		t.Errorf("commit = %q, want the one before the unfinished write", commit)
	}
	if err := writing.Rollback(); err != nil {
		t.Errorf("stop writing: %v", err)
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

func TestSetCommit_IsReadBackAfterReopening(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	const commit = "4ab9cee0f1d2c3b4a5968778695a4b3c2d1e0f9a"
	first, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := first.SetCommit(t.Context(), commit); err != nil {
		t.Fatalf("SetCommit: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	got, err := open(t, path).Commit(t.Context())

	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if got != commit {
		t.Errorf("commit = %q, want %q", got, commit)
	}
}

func TestOpen_RefusesAFileThatIsNotItsIndex(t *testing.T) {
	tests := []struct {
		name  string
		write func(t *testing.T, path string)
		want  error
	}{
		{
			name: "random bytes",
			write: func(t *testing.T, path string) {
				t.Helper()
				if err := os.WriteFile(path, noise(t, 8192), 0o600); err != nil {
					t.Fatal(err)
				}
			},
			want: errNotIndex,
		},
		{
			name: "one byte, which SQLite reads as an empty database",
			write: func(t *testing.T, path string) {
				t.Helper()
				if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
			want: errNotIndex,
		},
		{
			name: "an index damaged after its header",
			write: func(t *testing.T, path string) {
				t.Helper()
				createIndex(t, path)
				const header = 100
				damage(t, path, header)
			},
			want: errNotIndex,
		},
		{
			name: "an index written by a newer ng",
			write: func(t *testing.T, path string) {
				t.Helper()
				createIndex(t, path)
				execute(t, path, fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion+1))
			},
			want: errNewerIndex,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "index.db")
			tt.write(t, path)

			_, err := Open(t.Context(), path)

			if !errors.Is(err, tt.want) {
				t.Fatalf("Open: %v, want %v", err, tt.want)
			}
			if !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "delete the file") {
				t.Errorf("Open: %q, want it to name %s and say to delete the file", err, path)
			}
		})
	}
}

func TestIndex_SaysToDeleteAFileDamagedPastItsFirstPage(t *testing.T) {
	tests := []struct {
		name string
		use  func(t *testing.T, index *Index) error
	}{
		{name: "Commit", use: func(t *testing.T, index *Index) error {
			t.Helper()
			_, err := index.Commit(t.Context())
			return err
		}},
		{name: "SetCommit", use: func(t *testing.T, index *Index) error {
			t.Helper()
			return index.SetCommit(t.Context(), "4ab9cee")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "index.db")
			createIndex(t, path)
			const firstPage = 4096
			damage(t, path, firstPage)

			err := tt.use(t, open(t, path))

			if !errors.Is(err, errNotIndex) {
				t.Errorf("%s: %v, want %v", tt.name, err, errNotIndex)
			}
		})
	}
}

// damage overwrites the file at path with noise, from the offset to its end.
func damage(t *testing.T, path string, offset int64) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	info, err := file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt(noise(t, int(info.Size()-offset)), offset); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func noise(t *testing.T, size int) []byte {
	t.Helper()
	bytes := make([]byte, size)
	if _, err := rand.NewChaCha8([32]byte{1}).Read(bytes); err != nil {
		t.Fatal(err)
	}
	return bytes
}

func createIndex(t *testing.T, path string) {
	t.Helper()
	index, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := index.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func execute(t *testing.T, path, statement string) {
	t.Helper()
	db, err := sql.Open(driver, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), statement); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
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
