package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// Choices is what a new agent may be started as: the kinds there are, the harnesses it may run on, and the repos it may clone.
type Choices struct {
	Settings  Settings
	Kinds     Kinds
	Harnesses []ng.Harness
}

// ChoicesInput asks for nothing: there is one set of choices.
type ChoicesInput struct{}

// ChoicesResult is each kind, the worker first, and each harness a new agent may run on, the default first.
type ChoicesResult struct {
	Kinds     []string
	Harnesses []string
	// DefaultHarness is the harness a start that names none runs on, and is empty when no agent may run on the default.
	DefaultHarness string
	// Repos is each repo the settings file lists.
	Repos []ng.Repo
	// DefaultRepos is each of Repos a new agent clones when its start leaves the repos unsaid.
	DefaultRepos []ng.Repo
	// DefaultsRefused is why a start that leaves the repos unsaid is refused: a default_repos ng cannot use.
	DefaultsRefused *ng.Diagnostic
}

// Run reads the settings file and the kinds.
func (c Choices) Run(ctx context.Context, _ ChoicesInput) (ChoicesResult, error) {
	_, wanted, err := readSettings(ctx, c.Settings, c.Harnesses)
	if err != nil {
		return ChoicesResult{}, err
	}
	kinds, err := c.Kinds.KindNames(ctx)
	if err != nil {
		return ChoicesResult{}, fmt.Errorf("list the kinds: %w", err)
	}
	harnesses, usableDefault := wanted.HarnessChoices()
	defaults, refused := wanted.RepoDefaults()
	return ChoicesResult{
		Kinds: ng.KindChoices(kinds), Harnesses: harnesses, DefaultHarness: usableDefault, Repos: wanted.Repos, DefaultRepos: defaults, DefaultsRefused: refused,
	}, nil
}
