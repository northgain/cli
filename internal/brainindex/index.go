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

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

const (
	driver = "sqlite"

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
	db, err := sql.Open(driver, (&url.URL{Scheme: "file", Path: absolute}).String())
	if err != nil {
		return nil, fmt.Errorf("open brain index %s: %w", path, err)
	}
	if err := prepare(ctx, db); err != nil {
		return nil, fmt.Errorf("open brain index %s: %w", path, errors.Join(err, db.Close()))
	}
	return &Index{db: db}, nil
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

func prepare(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, createTables); err != nil {
		return fmt.Errorf("create tables: %w", err)
	}
	return nil
}
