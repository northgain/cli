package sqlitefile

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

var (
	errForeign = errors.New("not a test file")
	errNewer   = errors.New("a test file from a newer ng")
)

func testSchema(upgrades ...string) Schema {
	return Schema{ApplicationID: 0x74657374, Upgrades: upgrades, Foreign: errForeign, Newer: errNewer}
}

const (
	makeNotes = `CREATE TABLE notes (text TEXT NOT NULL); INSERT INTO notes (text) VALUES ('kept')`
	makeTags  = `CREATE TABLE tags (name TEXT NOT NULL)`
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
			want: errNewer,
		},
		{
			name: "another of ng's files",
			write: func(t *testing.T, path string) {
				t.Helper()
				other := testSchema(makeNotes)
				other.ApplicationID++
				closeDB(t, open(t, path, other))
			},
			want: errForeign,
		},
		{
			name: "a database no ng made",
			write: func(t *testing.T, path string) {
				t.Helper()
				db, err := sql.Open(Driver, path)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := db.ExecContext(t.Context(), makeTags); err != nil {
					t.Fatal(err)
				}
				closeDB(t, db)
			},
			want: errForeign,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test.db")
			tt.write(t, path)

			_, err := Open(t.Context(), path, testSchema(makeNotes))

			if !errors.Is(err, tt.want) {
				t.Errorf("Open: %v, want %v", err, tt.want)
			}
		})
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
	db := open(t, filepath.Join(t.TempDir(), "test.db"), testSchema(
		`CREATE TABLE parents (id INTEGER PRIMARY KEY); CREATE TABLE children (parent INTEGER NOT NULL REFERENCES parents (id))`))

	_, err := db.ExecContext(t.Context(), `INSERT INTO children (parent) VALUES (1)`)

	if err == nil {
		t.Error("a row that names a missing parent was written, want it refused")
	}
}

// open opens the file and closes it when the test ends; closing twice is harmless.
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
