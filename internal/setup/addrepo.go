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
	// WasListed means the config file listed the repo before this run.
	WasListed bool
	// Actions is what the run did, in order.
	Actions []ng.RepoAction
	// Diagnostics is why nothing changed: an address ng cannot use, or something in the way of the mirror.
	Diagnostics []ng.Diagnostic
}

// Run mirrors the repo, or fetches its mirror when it has one, then lists it in the config file when it is not listed.
// An address ng cannot use, or a mirror that is not the repo's or that git could not look at, is a diagnostic, and nothing changes.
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
	if listed, found := ng.FindRepo(config.Repos, repo); found {
		result.Repo, result.WasListed = listed, true
	}
	found, err := a.findMirror(ctx, result.Repo)
	if err != nil {
		return AddRepoResult{}, err
	}
	result.Mirror = found.Mirror.Dir
	actions, diagnostics := ng.PlanRepoAdd(found, result.WasListed)
	result.Diagnostics = diagnostics
	for _, action := range actions {
		if err := a.apply(ctx, action, result); err != nil {
			return result, err
		}
		result.Actions = append(result.Actions, action)
	}
	return result, nil
}

func (a AddRepo) apply(ctx context.Context, action ng.RepoAction, result AddRepoResult) error {
	switch action {
	case ng.MirrorRepo:
		if err := a.Git.Mirror(ctx, result.Repo.URL, result.Mirror); err != nil {
			return fmt.Errorf("mirror the repo: %w", err)
		}
	case ng.FetchRepo:
		if err := a.Git.Fetch(ctx, result.Mirror); err != nil {
			return fmt.Errorf("fetch the mirror: %w", err)
		}
	case ng.ListRepo:
		if err := a.Config.AddRepo(ctx, result.Repo.URL); err != nil {
			return fmt.Errorf("list the repo: %w", err)
		}
	default:
		panic(fmt.Sprintf("add repo: no step for action %q", action))
	}
	return nil
}

// Did reports whether the run took the action.
func (r AddRepoResult) Did(action ng.RepoAction) bool {
	return slices.Contains(r.Actions, action)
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

// findRepos looks at the mirror of each repo the config file lists.
func (r Repos) findRepos(ctx context.Context, config ng.ConfigFile) ([]ng.RepoFound, error) {
	found := make([]ng.RepoFound, 0, len(config.Repos))
	for _, repo := range config.Repos {
		one, err := r.findMirror(ctx, repo)
		if err != nil {
			return nil, err
		}
		found = append(found, one)
	}
	return found, nil
}
