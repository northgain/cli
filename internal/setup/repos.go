package setup

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/northgain/cli/internal/ng"
)

// RepoConfig is ng's settings file, as the repo use cases read and change it.
type RepoConfig interface {
	configFinder
	// AddRepo adds the repo at url to the file, and changes no other line. A repo the file lists by any address changes nothing.
	AddRepo(ctx context.Context, url string) error
}

// Git is the git program, acting on a repo's mirror at dir.
type Git interface {
	// MirrorOrigin reports whether anything is at dir, and the address the mirror there came from, empty when it is no mirror.
	MirrorOrigin(ctx context.Context, dir string) (origin string, occupied bool, err error)
	Mirror(ctx context.Context, repo, dir string) error
	Fetch(ctx context.Context, dir string) error
}

// MirrorLocks holds one lock for each repo's mirror, so only one ng changes it at a time.
type MirrorLocks interface {
	// TakeMirror waits for the lock, and fails when the wait ends or the lock cannot be taken.
	TakeMirror(ctx context.Context, repo ng.Repo) (release io.Closer, err error)
}

// Repos is what every repo use case works on: the settings file that lists the repos, and their mirrors.
type Repos struct {
	Config RepoConfig
	Mirrors
}

// Mirrors is where ng keeps a mirror of each repo, git, which makes and reads them, and the locks that keep a change to one at a time.
type Mirrors struct {
	Git   Git
	Locks MirrorLocks
	// Dir holds the mirrors, and is empty when the home directory is not known.
	Dir string
}

// findMirror looks at the repo's mirror. A look git could not make is the mirror's Problem; the error is for a run that was cancelled.
func (m Mirrors) findMirror(ctx context.Context, repo ng.Repo) (ng.RepoFound, error) {
	var (
		origin   string
		occupied bool
		err      error
	)
	if m.Dir != "" {
		origin, occupied, err = m.Git.MirrorOrigin(ctx, repo.Mirror(m.Dir))
	}
	if ctx.Err() != nil {
		return ng.RepoFound{}, fmt.Errorf("look at the mirror: %w", ctx.Err())
	}
	return ng.FoundMirror(repo, m.Dir, origin, occupied, err), nil
}

// findRepos looks at the mirror of each repo the config file lists.
func (m Mirrors) findRepos(ctx context.Context, config ng.ConfigFile) ([]ng.RepoFound, error) {
	found := make([]ng.RepoFound, 0, len(config.Repos))
	for _, repo := range config.Repos {
		one, err := m.findMirror(ctx, repo)
		if err != nil {
			return nil, err
		}
		found = append(found, one)
	}
	return found, nil
}

// fetch brings the repo's mirror up to date.
func (m Mirrors) fetch(ctx context.Context, repo ng.Repo, dir string) error {
	return m.holding(ctx, repo, func() error {
		return m.Git.Fetch(ctx, dir)
	})
}

// mirror makes the repo's mirror when it is still missing once the lock is held, and reports whether it did.
// It returns what it found then, so a mirror another ng made or something else in the way is planned for as if first seen.
func (m Mirrors) mirror(ctx context.Context, repo ng.Repo) (found ng.RepoFound, made bool, err error) {
	err = m.holding(ctx, repo, func() error {
		var err error
		if found, err = m.findMirror(ctx, repo); err != nil {
			return err
		}
		if _, needed := found.Action(); !needed {
			return nil
		}
		if err := m.Git.Mirror(ctx, repo.URL, found.Mirror.Dir); err != nil {
			return err //nolint:wrapcheck // the caller says it was the mirror
		}
		made = true
		return nil
	})
	return found, made, err
}

// holding runs do with the repo's lock held, so no other ng changes its mirror at the same time.
func (m Mirrors) holding(ctx context.Context, repo ng.Repo, do func() error) (err error) {
	release, err := m.Locks.TakeMirror(ctx, repo)
	if err != nil {
		return err //nolint:wrapcheck // the lock names the repo
	}
	defer func() {
		if closeErr := release.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("unlock the mirror of %s: %w", repo.Name, closeErr))
		}
	}()
	return do()
}
