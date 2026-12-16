package setup

import (
	"context"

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

// ListResult is each harness the config file adds, in its order.
type ListResult struct {
	// Harnesses holds a harness ng does not support with no Name and no Logins.
	Harnesses []ng.HarnessFound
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
	return ListResult{Harnesses: found}, nil
}
