package setup

import (
	"context"
	"slices"

	"github.com/northgain/cli/internal/ng"
)

// List finds each harness the config file adds, and where each of its logins stands.
type List struct {
	Config    ConfigReader
	Keychain  KeychainReader
	Harnesses []ng.Harness
}

// ListInput is empty: a list always looks at everything.
type ListInput struct{}

// ListResult is each harness the config file adds, in its order, and each harness ng supports that it does not add.
type ListResult struct {
	// Harnesses holds a harness ng does not support with no Name and no Logins.
	Harnesses []ng.HarnessFound
	// NotAdded is each harness ng supports that the config file does not add, in ng's order, with no Logins.
	NotAdded []ng.HarnessFound
}

// Run reads the config file, then looks up each login of each harness it adds.
// A Keychain that does not answer leaves that login unknown, and is not an error.
func (l List) Run(ctx context.Context, _ ListInput) (ListResult, error) {
	config, err := readConfig(ctx, l.Config)
	if err != nil {
		return ListResult{}, err
	}
	found, err := findHarnesses(ctx, l.Keychain, l.Harnesses, config)
	if err != nil {
		return ListResult{}, err
	}
	result := ListResult{Harnesses: found}
	for _, harness := range l.Harnesses {
		if !slices.Contains(config.Harnesses, harness.ID()) {
			result.NotAdded = append(result.NotAdded, ng.HarnessFound{ID: harness.ID(), Name: harness.Name()})
		}
	}
	return result, nil
}
