package setup

import (
	"context"
	"fmt"
	"slices"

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

// Repos is what every repo use case works on: the settings file that lists the repos, and the mirror of each, kept in Dir.
type Repos struct {
	Config RepoConfig
	Git    Git
	// Dir holds the mirrors, and is empty when the home directory is not known.
	Dir string
}

// AddRepo lists a repo in the config file and keeps a mirror of it.
type AddRepo struct {
	Repos
}

// AddRepoInput is the repo to add.
type AddRepoInput struct {
	// URL is the repo's address.
	URL string
}

// AddRepoResult is what the run did, and is filled in as far as the run got when Run returns an error.
type AddRepoResult struct {
	// Repo is the repo as the config file lists it, so its URL is the one listed first when another address named it.
	Repo ng.Repo
	// Mirror is where its mirror is.
	Mirror string
	// WasListed means the config file listed the repo before this run, and Listed that this run listed it.
	WasListed bool
	Listed    bool
	// Mirrored means this run made the mirror, and Fetched that it brought the mirror there up to date.
	Mirrored bool
	Fetched  bool
	// Diagnostics is why nothing changed.
	Diagnostics []ng.Diagnostic
}

// Run mirrors the repo, or fetches its mirror when it has one, then lists it in the config file when it is not listed.
// An address ng cannot use, or something other than the repo's mirror where its mirror goes, is a diagnostic, and nothing changes.
func (a AddRepo) Run(ctx context.Context, in AddRepoInput) (AddRepoResult, error) {
	repo, err := ng.ParseRepo(in.URL)
	if err != nil {
		return AddRepoResult{Diagnostics: []ng.Diagnostic{unusableAddress(err)}}, nil
	}
	config, err := readConfig(ctx, a.Config)
	if err != nil {
		return AddRepoResult{}, err
	}
	result := AddRepoResult{Repo: repo}
	if i := slices.IndexFunc(config.Repos, func(listed ng.Repo) bool { return listed.Name == repo.Name }); i >= 0 {
		result.Repo, result.WasListed = config.Repos[i], true
	}
	found, err := a.findMirror(ctx, result.Repo)
	switch {
	case err != nil:
		return AddRepoResult{}, err
	case found.Mirror.Problem != "":
		return AddRepoResult{}, fmt.Errorf("look at the mirror: %s", found.Mirror.Problem)
	}
	result.Mirror = found.Mirror.Dir
	actions, diagnostics := ng.PlanRepoAdd(found, result.WasListed)
	result.Diagnostics = diagnostics
	for _, action := range actions {
		switch action {
		case ng.MirrorRepo:
			if err := a.Git.Mirror(ctx, result.Repo.URL, result.Mirror); err != nil {
				return result, fmt.Errorf("mirror the repo: %w", err)
			}
			result.Mirrored = true
		case ng.FetchRepo:
			if err := a.Git.Fetch(ctx, result.Mirror); err != nil {
				return result, fmt.Errorf("fetch the mirror: %w", err)
			}
			result.Fetched = true
		case ng.ListRepo:
			if err := a.Config.AddRepo(ctx, result.Repo.URL); err != nil {
				return result, fmt.Errorf("list the repo: %w", err)
			}
			result.Listed = true
		}
	}
	return result, nil
}

// unusableAddress never repeats the address, since a mistyped one is where a pasted token ends up.
func unusableAddress(err error) ng.Diagnostic {
	return ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonUnusable,
		Summary:  "ng cannot use that address as a repo",
		Detail:   "a repo's address " + err.Error(),
	}
}

// findMirror looks at the repo's mirror. A look git could not make is the mirror's Problem; the error is for a run that was cancelled.
func (r Repos) findMirror(ctx context.Context, repo ng.Repo) (ng.RepoFound, error) {
	found := ng.RepoFound{Repo: repo}
	if r.Dir == "" {
		found.Mirror.Problem = "the home directory is not known, so ng has nowhere to keep the mirrors"
		return found, nil
	}
	found.Mirror.Dir = repo.Mirror(r.Dir)
	origin, occupied, err := r.Git.MirrorOrigin(ctx, found.Mirror.Dir)
	switch {
	case ctx.Err() != nil:
		return ng.RepoFound{}, fmt.Errorf("look at the mirror: %w", ctx.Err())
	case err != nil:
		found.Mirror.Problem = err.Error()
	}
	found.Mirror.Origin, found.Mirror.Occupied = origin, occupied
	return found, nil
}

// findRepos looks at the mirror of each repo the config file lists, each once, since a repo listed twice is still one repo.
func (r Repos) findRepos(ctx context.Context, config ng.ConfigFile) ([]ng.RepoFound, error) {
	var found []ng.RepoFound
	for _, repo := range config.Repos {
		if slices.ContainsFunc(found, func(seen ng.RepoFound) bool { return seen.Repo.Name == repo.Name }) {
			continue
		}
		one, err := r.findMirror(ctx, repo)
		if err != nil {
			return nil, err
		}
		found = append(found, one)
	}
	return found, nil
}
