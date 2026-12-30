// Package brainindex owns the local full-text index of the brain's cards.
// The index is a cache built from the cards, so deleting its file loses nothing.
package brainindex

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/northgain/cli/internal/sqlitefile"
)

var (
	errNotIndex   = errors.New("the file is not a brain index; the index is only a cache, so delete the file and ng builds it again")
	errNewerIndex = errors.New("the file is a brain index written by a newer ng; the index is only a cache, so delete the file or upgrade ng")
)

// schema is the index's tables. Its application id is "ngbi" in ASCII.
func schema() sqlitefile.Schema {
	return sqlitefile.Schema{
		ApplicationID: 0x6e676269,
		Upgrades: []string{`
CREATE VIRTUAL TABLE cards USING fts5(path UNINDEXED, title, body);
CREATE TABLE built_from (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	commit_hash TEXT NOT NULL
);
INSERT INTO built_from (id, commit_hash) VALUES (1, '');
`},
	}
}

// Index is an open index file. Close it when done.
type Index struct {
	db *sql.DB
}

// Open opens the index file at path, and creates the file and its tables when they are missing.
func Open(ctx context.Context, path string) (*Index, error) {
	db, err := sqlitefile.Open(ctx, path, schema())
	if err != nil {
		return nil, fmt.Errorf("open brain index %s: %w", path, explain(err))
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
		return "", fmt.Errorf("read the commit the brain index was built from: %w", explain(sqlitefile.Recognize(err)))
	}
	return commit, nil
}

// SetCommit records the commit of the brain repo the index was built from.
func (i *Index) SetCommit(ctx context.Context, commit string) error {
	if _, err := i.db.ExecContext(ctx, `UPDATE built_from SET commit_hash = ?`, commit); err != nil {
		return fmt.Errorf("record the commit the brain index was built from: %w", explain(sqlitefile.Recognize(err)))
	}
	return nil
}

// explain puts what sqlitefile refused in the index's words, which say the file is only a cache.
func explain(err error) error {
	switch {
	case errors.Is(err, sqlitefile.ErrForeign):
		return fmt.Errorf("%w: %w", errNotIndex, err)
	case errors.Is(err, sqlitefile.ErrNewer):
		return fmt.Errorf("%w: %w", errNewerIndex, err)
	}
	return err
}
