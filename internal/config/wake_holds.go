package config

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// holdsFolder is where each hub's runner says which agents it does not wake yet.
const holdsFolder = "runners"

// WakeHolds is the agents hub's runner last said it does not wake yet, and none when there is no file or it is not one ng wrote.
func (s State) WakeHolds(ctx context.Context, hub string) ([]ng.WakeHold, error) {
	holds, err := readOfHub[[]ng.WakeHold](ctx, s, holdsFolder, hub)
	if err != nil {
		return nil, fmt.Errorf("read which agents are not woken: %w", err)
	}
	return holds, nil
}

// SaveWakeHolds writes the agents hub's runner does not wake yet in place of those before, private to its user.
func (s State) SaveWakeHolds(ctx context.Context, hub string, holds []ng.WakeHold) error {
	err := s.saveOfHub(ctx, holdsFolder, hub, holds)
	if err != nil {
		return fmt.Errorf("save which agents are not woken: %w", err)
	}
	return nil
}
