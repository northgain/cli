package setup

import (
	"context"
	"fmt"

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

// Repos is what every repo use case works on: the settings file that lists the repos, and their mirrors.
type Repos struct {
	Config RepoConfig
	Mirrors
}

// Mirrors is where ng keeps a mirror of each repo, and git, which makes and reads them.
type Mirrors struct {
	Git Git
	// Dir holds the mirrors, and is empty when the home directory is not known.
	Dir string
}

// findMirror looks at the repo's mirror. A look git could not make is the mirror's Problem; the error is for a run that was cancelled.
func (m Mirrors) findMirror(ctx context.Context, repo ng.Repo) (ng.RepoFound, error) {
	found := ng.RepoFound{Repo: repo}
	if m.Dir == "" {
		found.Mirror.Problem = "the home directory is not known, so ng has nowhere to keep the mirrors"
		return found, nil
	}
	found.Mirror.Dir = repo.Mirror(m.Dir)
	origin, occupied, err := m.Git.MirrorOrigin(ctx, found.Mirror.Dir)
	switch {
	case ctx.Err() != nil:
		return ng.RepoFound{}, fmt.Errorf("look at the mirror: %w", ctx.Err())
	case err != nil:
		found.Mirror.Problem = err.Error()
	}
	found.Mirror.Origin, found.Mirror.Occupied = origin, occupied
	return found, nil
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
