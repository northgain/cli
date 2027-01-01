package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/northgain/cli/internal/atomicfile"
	"github.com/northgain/cli/internal/ng"
)

const stateName = "state.json"

// State is the files ng keeps between runs: the sizes of the screen's panels, and which agents each hub's runner does not wake yet.
// Only ng writes them, each whole, so a file ng cannot read is read as an empty one.
type State struct {
	dir string
}

// NewState keeps the state files in dir, which is empty when the home directory is not known.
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
	saved, err := readState[stateFile](ctx, s, stateName)
	if err != nil {
		return ng.ScreenLayout{}, fmt.Errorf("read the screen's sizes: %w", err)
	}
	return ng.ScreenLayout(saved.Screen), nil
}

// SaveScreenLayout writes the sizes in place of the file, private to its user.
func (s State) SaveScreenLayout(ctx context.Context, layout ng.ScreenLayout) error {
	if err := s.save(ctx, stateName, stateFile{Screen: screenSizes(layout)}); err != nil {
		return fmt.Errorf("save the screen's sizes: %w", err)
	}
	return nil
}

// readState is what the file name in s holds, and T's zero value when there is no file or it is not one ng wrote.
func readState[T any](ctx context.Context, s State, name string) (T, error) {
	var none, saved T
	if err := checkUsable(ctx, s.dir); err != nil {
		return none, err
	}
	data, err := os.ReadFile(filepath.Join(s.dir, name))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return none, nil
	case err != nil:
		return none, err //nolint:wrapcheck // the caller says what it read
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return none, nil //nolint:nilerr // the file is ng's alone, and the next save writes it whole
	}
	return saved, nil
}

func (s State) save(ctx context.Context, name string, value any) error {
	if err := checkUsable(ctx, s.dir); err != nil {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err //nolint:wrapcheck // the caller says what it saved
	}
	path := filepath.Join(s.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err //nolint:wrapcheck // the caller says what it saved
	}
	return atomicfile.Write(path, data, 0o600) //nolint:wrapcheck // the caller says what it saved
}
