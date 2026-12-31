package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/northgain/cli/internal/ng"
)

// holdsFile is where the runner of the hub whose container is named hub says which agents it does not wake yet. Each hub's runner has a file of its own.
func (s State) holdsFile(hub string) (string, error) {
	if !filepath.IsLocal(hub) || filepath.Base(hub) != hub {
		return "", fmt.Errorf("%s cannot name a hub", hub)
	}
	return filepath.Join(s.dir, "runners", hub+".json"), nil
}

// WakeHolds is the agents hub's runner last said it does not wake yet, and none when there is no file or it is not one ng wrote.
func (s State) WakeHolds(ctx context.Context, hub string) ([]ng.WakeHold, error) {
	path, err := s.holdsFile(hub)
	if err == nil {
		err = checkUsable(ctx, s.dir)
	}
	if err != nil {
		return nil, fmt.Errorf("read which agents are not woken: %w", err)
	}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("read which agents are not woken: %w", err)
	}
	var holds []ng.WakeHold
	if err := json.Unmarshal(data, &holds); err != nil {
		return nil, nil //nolint:nilerr // the file is the runner's alone, and its next save writes it whole
	}
	return holds, nil
}

// SaveWakeHolds writes the agents hub's runner does not wake yet in place of those before, private to its user.
func (s State) SaveWakeHolds(ctx context.Context, hub string, holds []ng.WakeHold) error {
	path, err := s.holdsFile(hub)
	if err == nil {
		err = checkUsable(ctx, s.dir)
	}
	if err != nil {
		return fmt.Errorf("save which agents are not woken: %w", err)
	}
	data, err := json.Marshal(holds)
	if err != nil {
		return fmt.Errorf("save which agents are not woken: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("save which agents are not woken: %w", err)
	}
	if err := writeOver(path, data, 0o600); err != nil {
		return fmt.Errorf("save which agents are not woken: %w", err)
	}
	return nil
}
