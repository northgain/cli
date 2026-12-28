package setup

import (
	"context"
	"fmt"
	"slices"

	"github.com/northgain/cli/internal/ng"
)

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
	for len(actions) > 0 {
		action := actions[0]
		actions = actions[1:]
		again, err := a.apply(ctx, action, result)
		if err != nil {
			return result, err
		}
		if again != nil {
			actions, result.Diagnostics = ng.PlanRepoAdd(*again, result.WasListed)
			continue
		}
		result.Actions = append(result.Actions, action)
	}
	return result, nil
}

// apply does the action. It returns what it found when the mirror was no longer missing once it held the lock, so the add is planned again.
func (a AddRepo) apply(ctx context.Context, action ng.RepoAction, result AddRepoResult) (again *ng.RepoFound, err error) {
	switch action {
	case ng.MirrorRepo:
		found, made, err := a.mirror(ctx, result.Repo)
		switch {
		case err != nil:
			return nil, fmt.Errorf("mirror the repo: %w", err)
		case !made:
			return &found, nil
		}
	case ng.FetchRepo:
		if err := a.fetch(ctx, result.Repo, result.Mirror); err != nil {
			return nil, fmt.Errorf("fetch the mirror: %w", err)
		}
	case ng.ListRepo:
		if err := a.Config.AddRepo(ctx, result.Repo.URL); err != nil {
			return nil, fmt.Errorf("list the repo: %w", err)
		}
	default:
		panic(fmt.Sprintf("add repo: no step for action %q", action))
	}
	return nil, nil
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
