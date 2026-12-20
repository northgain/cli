package setup

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// ListRepos lists the repos the config file lists, and where the mirror of each stands.
type ListRepos struct {
	Repos
}

// ListReposInput asks for nothing; every listed repo is listed.
type ListReposInput struct{}

// ListReposResult is each repo the config file lists, in its order, each once.
type ListReposResult struct {
	Repos []ng.RepoFound
}

// Run reads the config file, then looks at each repo's mirror. A mirror git could not look at is listed with its problem.
func (l ListRepos) Run(ctx context.Context, _ ListReposInput) (ListReposResult, error) {
	config, err := readConfig(ctx, l.Config)
	if err != nil {
		return ListReposResult{}, err
	}
	found, err := l.findRepos(ctx, config)
	if err != nil {
		return ListReposResult{}, err
	}
	return ListReposResult{Repos: found}, nil
}
