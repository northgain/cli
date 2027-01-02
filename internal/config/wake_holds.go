package config

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/northgain/cli/internal/ng"
)

// holdsFolder is where each hub's runner says which agents it does not wake yet.
const holdsFolder = "runners"

// ofHub is the file in folder that the runner of the hub whose container is named hub keeps. Each hub's runner has files of its own.
func ofHub(folder, hub string) (string, error) {
	if !ng.IsFileName(hub) {
		return "", fmt.Errorf("%s cannot name a hub", hub)
	}
	return filepath.Join(folder, hub+".json"), nil
}

// WakeHolds is the agents hub's runner last said it does not wake yet, and none when there is no file or it is not one ng wrote.
func (s State) WakeHolds(ctx context.Context, hub string) ([]ng.WakeHold, error) {
	name, err := ofHub(holdsFolder, hub)
	var holds []ng.WakeHold
	if err == nil {
		holds, err = readState[[]ng.WakeHold](ctx, s, name)
	}
	if err != nil {
		return nil, fmt.Errorf("read which agents are not woken: %w", err)
	}
	return holds, nil
}

// SaveWakeHolds writes the agents hub's runner does not wake yet in place of those before, private to its user.
func (s State) SaveWakeHolds(ctx context.Context, hub string, holds []ng.WakeHold) error {
	name, err := ofHub(holdsFolder, hub)
	if err == nil {
		err = s.save(ctx, name, holds)
	}
	if err != nil {
		return fmt.Errorf("save which agents are not woken: %w", err)
	}
	return nil
}
