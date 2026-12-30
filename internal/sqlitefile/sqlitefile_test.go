package sqlitefile

import (
	"bytes"
	"database/sql"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func testSchema(upgrades ...string) Schema {
	return Schema{ApplicationID: 0x74657374, Upgrades: upgrades}
}

const (
	makeNotes  = `CREATE TABLE notes (text TEXT NOT NULL); INSERT INTO notes (text) VALUES ('kept')`
	makeTags   = `CREATE TABLE tags (name TEXT NOT NULL)`
	makeFamily = `
CREATE TABLE parents (id INTEGER PRIMARY KEY);
CREATE TABLE children (parent INTEGER NOT NULL REFERENCES parents (id) ON DELETE CASCADE);
INSERT INTO parents (id) VALUES (1);
INSERT INTO children (parent) VALUES (1)`
	rebuildParents = `
CREATE TABLE new_parents (id INTEGER PRIMARY KEY, name TEXT NOT NULL DEFAULT '');
INSERT INTO new_parents (id) SELECT id FROM parents;
DROP TABLE parents;
ALTER TABLE new_parents RENAME TO parents`
)

func TestOpen_UpgradesTablesAnOlderNgWroteAndKeepsWhatTheyHold(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	closeDB(t, open(t, path, testSchema(makeNotes)))

	db := open(t, path, testSchema(makeNotes, makeTags))

	var version int
	var note string
	if err := db.QueryRowContext(t.Context(), `SELECT user_version FROM pragma_user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 2 {
		t.Errorf("version = %d, want 2", version)
	}
	if err := db.QueryRowContext(t.Context(), `SELECT text FROM notes`).Scan(&note); err != nil {
		t.Fatalf("read what version 1 held: %v", err)
	}
	if note != "kept" {
		t.Errorf("note = %q, want %q", note, "kept")
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO tags (name) VALUES ('new')`); err != nil {
		t.Errorf("write to the table version 2 made: %v", err)
	}
}

func TestOpen_RefusesAFileItCannotUse(t *testing.T) {
	tests := []struct {
		name  string
		write func(t *testing.T, path string)
		want  error
	}{
		{
			name: "a file a newer ng wrote",
			write: func(t *testing.T, path string) {
				t.Helper()
				closeDB(t, open(t, path, testSchema(makeNotes, makeTags)))
			},
			want: ErrNewer,
		},
		{
			name: "another of ng's files",
			write: func(t *testing.T, path string) {
				t.Helper()
				other := testSchema(makeNotes)
				other.ApplicationID++
				closeDB(t, open(t, path, other))
			},
			want: ErrForeign,
		},
		{
			name: "a database no ng made",
			write: func(t *testing.T, path string) {
				t.Helper()
				db, err := sql.Open(driver, path)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := db.ExecContext(t.Context(), makeTags); err != nil {
					t.Fatal(err)
				}
				closeDB(t, db)
			},
			want: ErrForeign,
		},
		{
			name: "random bytes",
			write: func(t *testing.T, path string) {
				t.Helper()
				writeFile(t, path, noise(t, 8192))
			},
			want: ErrForeign,
		},
		{
			name: "one byte, which SQLite reads as an empty database",
			write: func(t *testing.T, path string) {
				t.Helper()
				writeFile(t, path, []byte("x"))
			},
			want: ErrForeign,
		},
		{
			name: "a file damaged after its header",
			write: func(t *testing.T, path string) {
				t.Helper()
				closeDB(t, open(t, path, testSchema(makeNotes)))
				const header = 100
				damage(t, path, header)
			},
			want: ErrForeign,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test.db")
			tt.write(t, path)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			_, err = Open(t.Context(), path, testSchema(makeNotes))

			if !errors.Is(err, tt.want) {
				t.Errorf("Open: %v, want %v", err, tt.want)
			}
			after, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if !bytes.Equal(after, before) {
				t.Error("Open changed a file it refused, want it left as it was")
			}
		})
	}
}

func TestRecognize_SaysAFileDamagedPastItsFirstPageIsNotTheOneExpected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	closeDB(t, open(t, path, testSchema(makeNotes)))
	const firstPage = 4096
	damage(t, path, firstPage)
	db := open(t, path, testSchema(makeNotes))

	_, err := db.ExecContext(t.Context(), `UPDATE notes SET text = 'changed'`)

	if !errors.Is(Recognize(err), ErrForeign) {
		t.Errorf("Recognize(%v), want %v", err, ErrForeign)
	}
}

func TestOpen_AnUpgradeThatRebuildsATableKeepsTheRowsThatNameIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	closeDB(t, open(t, path, testSchema(makeFamily)))

	db := open(t, path, testSchema(makeFamily, rebuildParents))

	var children int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM children`).Scan(&children); err != nil {
		t.Fatal(err)
	}
	if children != 1 {
		t.Errorf("%d children after the upgrade, want 1", children)
	}
}

func TestOpen_RefusesAnUpgradeThatLeavesRowsNamingWhatIsGone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	closeDB(t, open(t, path, testSchema(makeFamily)))

	_, err := Open(t.Context(), path, testSchema(makeFamily, `DROP TABLE parents; CREATE TABLE parents (id INTEGER PRIMARY KEY)`))

	if err == nil {
		t.Fatal("Open upgraded the tables into rows that name a parent that is gone, want it refused")
	}
	db := open(t, path, testSchema(makeFamily))
	var parents int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM parents`).Scan(&parents); err != nil {
		t.Fatal(err)
	}
	if parents != 1 {
		t.Errorf("%d parents after a refused upgrade, want the 1 there before", parents)
	}
}

func TestOpen_LeavesTheFilePrivateToItsUser(t *testing.T) {
	tests := []struct {
		name  string
		write func(t *testing.T, path string)
	}{
		{name: "a new file", write: func(*testing.T, string) {}},
		{
			name: "a file that other users could read",
			write: func(t *testing.T, path string) {
				t.Helper()
				closeDB(t, open(t, path, testSchema(makeNotes)))
				if err := os.Chmod(path, 0o644); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test.db")
			tt.write(t, path)

			open(t, path, testSchema(makeNotes))

			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if mode := info.Mode().Perm(); mode != 0o600 {
				t.Errorf("the file has mode %o, want 600", mode)
			}
		})
	}
}

func TestOpen_TwoAtOnceOnANewFileBothSucceed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	const openers = 8
	failures := make(chan error, openers)
	var group sync.WaitGroup

	for range openers {
		group.Go(func() {
			db, err := Open(t.Context(), path, testSchema(makeNotes, makeTags))
			if err != nil {
				failures <- err
				return
			}
			failures <- db.Close()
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
	path := filepath.Join(t.TempDir(), "test.db")
	writer := open(t, path, testSchema(makeNotes))
	writing, err := writer.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatalf("begin writing: %v", err)
	}
	if _, err := writing.ExecContext(t.Context(), `UPDATE notes SET text = 'half'`); err != nil {
		t.Fatalf("write: %v", err)
	}

	var note string
	err = open(t, path, testSchema(makeNotes)).QueryRowContext(t.Context(), `SELECT text FROM notes`).Scan(&note)

	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if note != "kept" {
		t.Errorf("note = %q, want the one before the unfinished write", note)
	}
	if err := writing.Rollback(); err != nil {
		t.Errorf("stop writing: %v", err)
	}
}

func TestOpen_EnforcesForeignKeys(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "test.db"), testSchema(makeFamily))

	_, err := db.ExecContext(t.Context(), `INSERT INTO children (parent) VALUES (2)`)

	if err == nil {
		t.Error("a row that names a missing parent was written, want it refused")
	}
}

// open closes the file when the test ends, which is harmless after the test closed it itself.
func open(t *testing.T, path string, schema Schema) *sql.DB {
	t.Helper()
	db, err := Open(t.Context(), path, schema)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { closeDB(t, db) })
	return db
}

func closeDB(t *testing.T, db *sql.DB) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func writeFile(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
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
	data := make([]byte, size)
	if _, err := rand.NewChaCha8([32]byte{1}).Read(data); err != nil {
		t.Fatal(err)
	}
	return data
}
