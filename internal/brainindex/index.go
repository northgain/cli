// Package brainindex owns the local full-text index of the brain's cards.
// The index is a cache built from the cards, so deleting its file loses nothing.
package brainindex

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

const (
	driver      = "sqlite"
	busyTimeout = 5 * time.Second

	createTables = `
CREATE VIRTUAL TABLE cards USING fts5(path UNINDEXED, title, body);
CREATE TABLE built_from (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	commit_hash TEXT NOT NULL
);
INSERT INTO built_from (id, commit_hash) VALUES (1, '');`
)

// Index is an open index file. Close it when done.
type Index struct {
	db *sql.DB
}

// Open opens the index file at path, and creates the file and its tables when they are missing.
func Open(ctx context.Context, path string) (*Index, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("open brain index %s: %w", path, err)
	}
	db, err := sql.Open(driver, dsn(absolute))
	if err != nil {
		return nil, fmt.Errorf("open brain index %s: %w", path, err)
	}
	if err := prepare(ctx, db); err != nil {
		return nil, fmt.Errorf("open brain index %s: %w", path, errors.Join(err, db.Close()))
	}
	return &Index{db: db}, nil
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
		return "", fmt.Errorf("read the commit the brain index was built from: %w", err)
	}
	return commit, nil
}

// SetCommit records the commit of the brain repo the index was built from.
func (i *Index) SetCommit(ctx context.Context, commit string) error {
	if _, err := i.db.ExecContext(ctx, `UPDATE built_from SET commit_hash = ?`, commit); err != nil {
		return fmt.Errorf("record the commit the brain index was built from: %w", err)
	}
	return nil
}

// prepare creates the tables in a new file, in one transaction so a second ng opening the same file waits and then finds them.
func prepare(ctx context.Context, db *sql.DB) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	var tables int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema`).Scan(&tables); err != nil {
		return fmt.Errorf("read the schema: %w", err)
	}
	if tables == 0 {
		if _, err := tx.ExecContext(ctx, createTables); err != nil {
			return fmt.Errorf("create tables: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}
