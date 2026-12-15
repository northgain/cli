// Package brain keeps this Mac's copy of the shared brain.
package brain

import (
	"context"
	"errors"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// Git is the git program, acting on the clone at dir.
type Git interface {
	// Origin reports whether anything is at dir, and the address it was cloned from, empty when it is no clone.
	Origin(ctx context.Context, dir string) (origin string, occupied bool, err error)
	Clone(ctx context.Context, repo, dir string) error
	Fetch(ctx context.Context, dir string) error
	FastForward(ctx context.Context, dir string) error
	Head(ctx context.Context, dir string) (commit string, err error)
}

// Sync brings the clone of the brain up to date with the shared repo.
type Sync struct {
	Git Git
}

// SyncInput is where the brain comes from and where its clone lives.
type SyncInput struct {
	Repo string
	Dir  string
}

// SyncResult is one run of sync.
type SyncResult struct {
	Repo   string
	Dir    string
	Cloned bool
	// Before is the commit the clone was at, and is empty when this run cloned it.
	Before string
	After  string
	// Diagnostics is why the clone was left as it was, and is empty when it was synced.
	Diagnostics []ng.Diagnostic
}

// Run clones the brain when in.Dir holds nothing, and otherwise fetches and fast-forwards the clone there.
func (s Sync) Run(ctx context.Context, in SyncInput) (SyncResult, error) {
	if in.Repo == "" || in.Dir == "" {
		return SyncResult{}, errors.New("sync: the brain's repo and directory are not set")
	}
	result := SyncResult{Repo: in.Repo, Dir: in.Dir}
	_, occupied, err := s.Git.Origin(ctx, in.Dir)
	if err != nil {
		return SyncResult{}, fmt.Errorf("sync: %w", err)
	}
	if !occupied {
		if err := s.Git.Clone(ctx, in.Repo, in.Dir); err != nil {
			return SyncResult{}, fmt.Errorf("sync: %w", err)
		}
		result.Cloned = true
	} else {
		if result.Before, err = s.Git.Head(ctx, in.Dir); err != nil {
			return SyncResult{}, fmt.Errorf("sync: %w", err)
		}
		if err := s.Git.Fetch(ctx, in.Dir); err != nil {
			return SyncResult{}, fmt.Errorf("sync: %w", err)
		}
		if err := s.Git.FastForward(ctx, in.Dir); err != nil {
			return SyncResult{}, fmt.Errorf("sync: %w", err)
		}
	}
	if result.After, err = s.Git.Head(ctx, in.Dir); err != nil {
		return SyncResult{}, fmt.Errorf("sync: %w", err)
	}
	return result, nil
}
