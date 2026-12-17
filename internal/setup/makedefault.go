package setup

import (
	"context"
	"fmt"
)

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
	harness, err := added(ctx, m.Config, m.Harnesses, in.Harness)
	if err != nil {
		return MakeDefaultResult{}, err
	}
	config, err := readConfig(ctx, m.Config)
	if err != nil {
		return MakeDefaultResult{}, err
	}
	result := MakeDefaultResult{HarnessID: harness.ID(), Harness: harness.Name()}
	if config.DefaultHarness == harness.ID() {
		return result, nil
	}
	if err := m.Config.SetDefaultHarness(ctx, harness.ID()); err != nil {
		return MakeDefaultResult{}, fmt.Errorf("make it the default harness: %w", err)
	}
	result.Changed = true
	return result, nil
}
