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

const stateName = "state.json"

// State is the file ng keeps the sizes of the screen's panels in between runs, and nothing else: a save writes it whole.
// Only ng writes it, so a file ng cannot read is read as no sizes.
type State struct {
	dir string
}

// NewState keeps the state file in dir, which is empty when the home directory is not known.
func NewState(dir string) State {
	return State{dir: dir}
}

// stateFile is everything in the state file.
type stateFile struct {
	Screen screenSizes `json:"screen"`
}

type screenSizes struct {
	ListsWidth          int `json:"lists_width"`
	OrchestratorsHeight int `json:"orchestrators_height"`
	OthersHeight        int `json:"others_height"`
}

// ScreenLayout is the sizes last saved, or none when there is no file or it is not one ng wrote.
func (s State) ScreenLayout(ctx context.Context) (ng.ScreenLayout, error) {
	if err := checkUsable(ctx, s.dir); err != nil {
		return ng.ScreenLayout{}, fmt.Errorf("read the screen's sizes: %w", err)
	}
	data, err := os.ReadFile(filepath.Join(s.dir, stateName))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ng.ScreenLayout{}, nil
	case err != nil:
		return ng.ScreenLayout{}, fmt.Errorf("read the screen's sizes: %w", err)
	}
	var saved stateFile
	if err := json.Unmarshal(data, &saved); err != nil {
		return ng.ScreenLayout{}, nil //nolint:nilerr // the file is ng's alone, and the next save writes it whole
	}
	return ng.ScreenLayout(saved.Screen), nil
}

// SaveScreenLayout writes the sizes in place of the file, private to its user.
func (s State) SaveScreenLayout(ctx context.Context, layout ng.ScreenLayout) error {
	if err := checkUsable(ctx, s.dir); err != nil {
		return fmt.Errorf("save the screen's sizes: %w", err)
	}
	data, err := json.Marshal(stateFile{Screen: screenSizes(layout)})
	if err != nil {
		return fmt.Errorf("save the screen's sizes: %w", err)
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("save the screen's sizes: %w", err)
	}
	if err := writeOver(filepath.Join(s.dir, stateName), data, 0o600); err != nil {
		return fmt.Errorf("save the screen's sizes: %w", err)
	}
	return nil
}
