// Package sqlitefile opens a SQLite file that only ng writes: private to its user, marked as ng's in its header, and brought up to the version of its tables this ng writes.
package sqlitefile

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
	// Driver is the name the SQLite driver is registered under, for a test that opens a file around Open.
	Driver = "sqlite"

	busyTimeout = 5 * time.Second
	privateMode = 0o600

	readHeader = `
SELECT
	(SELECT application_id FROM pragma_application_id),
	(SELECT user_version FROM pragma_user_version),
	(SELECT count(*) FROM sqlite_schema)`
)

// Schema says whose file it is and how its tables are made.
type Schema struct {
	// ApplicationID is kept in the file's header, to say which of ng's files it is.
	ApplicationID int32
	// Upgrades[v] takes the tables from version v to v+1, so a new file runs them all and the version this ng writes is their count.
	Upgrades []string
	// Foreign is returned for a file that is not this schema's, and Newer for one a newer ng wrote.
	Foreign, Newer error
}

// Open opens the file at path, creating it and its tables when they are missing and upgrading tables an older ng wrote.
func Open(ctx context.Context, path string, schema Schema) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve the path: %w", err)
	}
	if err := createPrivate(absolute); err != nil {
		return nil, err
	}
	db, err := sql.Open(Driver, dsn(absolute))
	if err != nil {
		return nil, fmt.Errorf("open the database: %w", err)
	}
	if err := schema.prepare(ctx, db, absolute); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	// Only now is the file known to be ng's, so only now may its mode be changed.
	if err := os.Chmod(absolute, privateMode); err != nil {
		return nil, errors.Join(fmt.Errorf("make the file private: %w", withoutPath(err)), db.Close())
	}
	return db, nil
}

// createPrivate makes the file before SQLite would, because SQLite makes it readable by every user.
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

// withoutPath drops the path an os error carries, because the caller's own error already names it.
func withoutPath(err error) error {
	var failure *fs.PathError
	if errors.As(err, &failure) {
		return failure.Err
	}
	return err
}

func dsn(absolute string) string {
	query := url.Values{
		// Two ng processes may open one file, so a busy file is waited for and a new one is created under a write lock.
		"_pragma": {
			fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()),
			"foreign_keys(1)",
		},
		"_txlock": {"immediate"},
	}
	return (&url.URL{Scheme: "file", Path: absolute, RawQuery: query.Encode()}).String()
}

// Recognize returns err, marked as Foreign when SQLite says the file is not a database or is damaged.
func (s Schema) Recognize(err error) error {
	var failure *sqlite.Error
	if !errors.As(err, &failure) {
		return err
	}
	// The low byte is the primary result code; the rest says which variant of it.
	switch failure.Code() & 0xff {
	case sqlite3.SQLITE_NOTADB, sqlite3.SQLITE_CORRUPT:
		return fmt.Errorf("%w: %w", s.Foreign, err)
	}
	return err
}

// querier is the part of a database and of a transaction that the header is read through.
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// prepare reads the header without a write lock, so opening a file that is up to date never waits on a writer.
func (s Schema) prepare(ctx context.Context, db *sql.DB, path string) error {
	version, err := s.inspect(ctx, db)
	if err != nil || version == len(s.Upgrades) {
		return err
	}
	// The write lock makes a second ng opening the same file wait, and then find the tables made.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", s.Recognize(err))
	}
	if err := s.upgrade(ctx, tx, path); err != nil {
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

// inspect returns the version of the file's tables, 0 for a database with nothing in it yet, and refuses a file this schema cannot use.
func (s Schema) inspect(ctx context.Context, db querier) (int, error) {
	var id, version, tables int
	if err := db.QueryRowContext(ctx, readHeader).Scan(&id, &version, &tables); err != nil {
		return 0, fmt.Errorf("read the header: %w", s.Recognize(err))
	}
	switch {
	case id == 0 && version == 0 && tables == 0:
		return 0, nil
	case id != int(s.ApplicationID) || version == 0:
		return 0, s.Foreign
	case version > len(s.Upgrades):
		return 0, s.Newer
	}
	return version, nil
}

func (s Schema) upgrade(ctx context.Context, tx *sql.Tx, path string) error {
	version, err := s.inspect(ctx, tx)
	if err != nil {
		return err
	}
	if version == 0 {
		// SQLite reads a file shorter than its header as a new database, and writing one would destroy that file.
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("measure the file: %w", withoutPath(err))
		}
		if info.Size() != 0 {
			return s.Foreign
		}
	}
	for v := version; v < len(s.Upgrades); v++ {
		if _, err := tx.ExecContext(ctx, s.Upgrades[v]); err != nil {
			return fmt.Errorf("upgrade the tables to version %d: %w", v+1, err)
		}
	}
	stamp := fmt.Sprintf(`PRAGMA application_id = %d; PRAGMA user_version = %d`, s.ApplicationID, len(s.Upgrades))
	if _, err := tx.ExecContext(ctx, stamp); err != nil {
		return fmt.Errorf("mark the file: %w", err)
	}
	return nil
}
