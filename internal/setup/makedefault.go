package setup

import "context"

// MakeDefault makes an added harness the one an agent starts with when none is named.
type MakeDefault struct {
	Machine
}

// MakeDefaultInput names the harness.
type MakeDefaultInput struct {
	// Harness is the ID of an added harness.
	Harness string
}

// MakeDefaultResult is the harness that is now the default.
type MakeDefaultResult struct {
	// HarnessID is the harness's ID, and Harness its name as the user is shown it.
	HarnessID string
	Harness   string
	// Changed is false when the harness was the default already.
	Changed bool
}

// Run checks the name, then names the harness as the default in the config file unless it is that already.
func (m MakeDefault) Run(ctx context.Context, in MakeDefaultInput) (MakeDefaultResult, error) {
	config, err := readConfig(ctx, m.Config)
	if err != nil {
		return MakeDefaultResult{}, err
	}
	harness, err := addedIn(unique(config.Harnesses), m.Harnesses, in.Harness)
	if err != nil {
		return MakeDefaultResult{}, err
	}
	changed, err := makeDefault(ctx, m.Config, config, harness.ID())
	if err != nil {
		return MakeDefaultResult{}, err
	}
	return MakeDefaultResult{HarnessID: harness.ID(), Harness: harness.Name(), Changed: changed}, nil
}
