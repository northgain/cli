package config

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// awaysFolder is where each hub's runner keeps when it saw agents away, for the runner after it.
const awaysFolder = "away"

// Aways is the times hub's runner last saved that it saw agents away, and none when there is no file or it is not one ng wrote.
func (s State) Aways(ctx context.Context, hub string) ([]ng.Away, error) {
	name, err := ofHub(awaysFolder, hub)
	var aways []ng.Away
	if err == nil {
		aways, err = readState[[]ng.Away](ctx, s, name)
	}
	if err != nil {
		return nil, fmt.Errorf("read when agents were stopped or blocked: %w", err)
	}
	return aways, nil
}

// SaveAways writes the times in place of those before, private to its user.
func (s State) SaveAways(ctx context.Context, hub string, aways []ng.Away) error {
	name, err := ofHub(awaysFolder, hub)
	if err == nil {
		err = s.save(ctx, name, aways)
	}
	if err != nil {
		return fmt.Errorf("save when agents were stopped or blocked: %w", err)
	}
	return nil
}
