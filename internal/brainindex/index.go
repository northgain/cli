// Package brainindex owns the local full-text index of the brain's cards.
// The index is a cache built from the cards, so deleting its file loses nothing.
package brainindex

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const (
	driver      = "sqlite"
	busyTimeout = 5 * time.Second
	privateMode = 0o600

	// applicationID is "ngbi" in ASCII. SQLite keeps it in the file's header to say whose file it is.
	applicationID = 0x6e676269
	schemaVersion = 1

	readHeader = `
SELECT
	(SELECT application_id FROM pragma_application_id),
	(SELECT user_version FROM pragma_user_version),
	(SELECT count(*) FROM sqlite_schema)`

	createTables = `
CREATE VIRTUAL TABLE cards USING fts5(path UNINDEXED, title, body);
CREATE TABLE built_from (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	commit_hash TEXT NOT NULL
);
INSERT INTO built_from (id, commit_hash) VALUES (1, '');
`
)

var (
	errNotIndex   = errors.New("the file is not a brain index; the index is only a cache, so delete the file and ng builds it again")
	errNewerIndex = errors.New("the file is a brain index written by a newer ng; the index is only a cache, so delete the file or upgrade ng")
)

// Index is an open index file. Close it when done.
type Index struct {
	db *sql.DB
}

// Open opens the index file at path, and creates the file and its tables when they are missing.
func Open(ctx context.Context, path string) (*Index, error) {
	db, err := openFile(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("open brain index %s: %w", path, err)
	}
	return &Index{db: db}, nil
}

func openFile(ctx context.Context, path string) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve the path: %w", err)
	}
	if err := createPrivate(absolute); err != nil {
		return nil, err
	}
	db, err := sql.Open(driver, dsn(absolute))
	if err != nil {
		return nil, fmt.Errorf("open the database: %w", err)
	}
	if err := prepare(ctx, db, absolute); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	// Only now is the file known to be ng's, so only now may its mode be changed.
	if err := os.Chmod(absolute, privateMode); err != nil {
		return nil, errors.Join(fmt.Errorf("make the file private: %w", withoutPath(err)), db.Close())
	}
	return db, nil
}

// createPrivate makes the file before SQLite would, because SQLite makes it readable by every user and cards are private.
func createPrivate(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, privateMode)
	if err != nil {
		return fmt.Errorf("create the file: %w", withoutPath(err))
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("create the file: %w", withoutPath(err))
	}
	return nil
}

// withoutPath drops the path an os error carries, because Open's own error already names it.
func withoutPath(err error) error {
	var failure *fs.PathError
	if errors.As(err, &failure) {
		return failure.Err
	}
	return err
}

func dsn(absolute string) string {
	query := url.Values{
		// Two ng processes may open one index, so a busy file is waited for and a new one is created under a write lock.
		"_pragma": {fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds())},
		"_txlock": {"immediate"},
	}
	return (&url.URL{Scheme: "file", Path: absolute, RawQuery: query.Encode()}).String()
}

// Close releases the index file.
func (i *Index) Close() error {
	if err := i.db.Close(); err != nil {
		return fmt.Errorf("close brain index: %w", err)
	}
	return nil
}

// Commit returns the commit of the brain repo the index was built from, empty when it has not been built.
func (i *Index) Commit(ctx context.Context) (string, error) {
	var commit string
	if err := i.db.QueryRowContext(ctx, `SELECT commit_hash FROM built_from`).Scan(&commit); err != nil {
		return "", fmt.Errorf("read the commit the brain index was built from: %w", notIndexIfNotDatabase(err))
	}
	return commit, nil
}

// SetCommit records the commit of the brain repo the index was built from.
func (i *Index) SetCommit(ctx context.Context, commit string) error {
	if _, err := i.db.ExecContext(ctx, `UPDATE built_from SET commit_hash = ?`, commit); err != nil {
		return fmt.Errorf("record the commit the brain index was built from: %w", notIndexIfNotDatabase(err))
	}
	return nil
}

// querier is the part of a database and of a transaction that the header is read through.
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// prepare reads the header without a write lock, so opening an index to search it never waits on a rebuild.
func prepare(ctx context.Context, db *sql.DB, path string) error {
	fresh, err := inspect(ctx, db)
	if err != nil || !fresh {
		return err
	}
	// The write lock makes a second ng opening the same new file wait, and then find the tables.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", notIndexIfNotDatabase(err))
	}
	if err := create(ctx, tx, path); err != nil {
		// database/sql has already rolled back a transaction whose context ended.
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			return errors.Join(err, fmt.Errorf("roll back: %w", rollbackErr))
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// inspect reports whether the file is a database with nothing in it yet, and refuses one that is not ng's index.
func inspect(ctx context.Context, db querier) (fresh bool, err error) {
	var id, version, tables int
	if err := db.QueryRowContext(ctx, readHeader).Scan(&id, &version, &tables); err != nil {
		return false, fmt.Errorf("read the header: %w", notIndexIfNotDatabase(err))
	}
	switch {
	case id == 0 && version == 0 && tables == 0:
		return true, nil
	case id != applicationID || version < schemaVersion:
		return false, errNotIndex
	case version > schemaVersion:
		return false, errNewerIndex
	}
	return false, nil
}

func create(ctx context.Context, tx *sql.Tx, path string) error {
	fresh, err := inspect(ctx, tx)
	if err != nil || !fresh {
		return err
	}
	// SQLite reads a file shorter than its header as a new database, and writing one would destroy that file.
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("measure the file: %w", withoutPath(err))
	}
	if info.Size() != 0 {
		return errNotIndex
	}
	stamp := fmt.Sprintf(`PRAGMA application_id = %d; PRAGMA user_version = %d`, applicationID, schemaVersion)
	if _, err := tx.ExecContext(ctx, createTables+stamp); err != nil {
		return fmt.Errorf("create tables: %w", err)
	}
	return nil
}

func notIndexIfNotDatabase(err error) error {
	var failure *sqlite.Error
	if !errors.As(err, &failure) {
		return err
	}
	// The low byte is the primary result code; the rest says which variant of it.
	switch failure.Code() & 0xff {
	case sqlite3.SQLITE_NOTADB, sqlite3.SQLITE_CORRUPT:
		return fmt.Errorf("%w: %w", errNotIndex, err)
	}
	return err
}
