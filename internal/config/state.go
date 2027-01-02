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

// State is the files ng keeps between runs: the sizes of the screen's panels, which agents each hub's runner does not wake yet and when it saw them away, and which the user stopped.
// Only ng writes them, each whole. One that holds no JSON is read as empty, but for a user's stop, which must never be taken for none.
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

var errNotJSON = errors.New("it holds no JSON ng can read")

// readState is what the file name in s holds, and T's zero value when there is no file or it is not one ng wrote.
func readState[T any](ctx context.Context, s State, name string) (T, error) {
	saved, _, err := readStrict[T](ctx, s, name)
	if errors.Is(err, errNotJSON) {
		// The next save writes the file whole.
		err = nil
	}
	return saved, err
}

// readStrict is readState that reports whether there is a file, and fails with errNotJSON for one ng did not write.
func readStrict[T any](ctx context.Context, s State, name string) (saved T, found bool, err error) {
	var none T
	if err := checkUsable(ctx, s.dir); err != nil {
		return none, false, err
	}
	data, err := os.ReadFile(filepath.Join(s.dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return none, false, nil
	}
	if err != nil {
		return none, false, err //nolint:wrapcheck // the caller says what it read
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return none, true, fmt.Errorf("%w: %w", errNotJSON, err)
	}
	return saved, true, nil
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

// readOfHub is what the file in folder that hub's runner keeps holds, as readState reads it. Each hub's runner has files of its own.
func readOfHub[T any](ctx context.Context, s State, folder, hub string) (T, error) {
	name, err := ofHub(folder, hub)
	if err != nil {
		var none T
		return none, err
	}
	return readState[T](ctx, s, name)
}

func (s State) saveOfHub(ctx context.Context, folder, hub string, value any) error {
	name, err := ofHub(folder, hub)
	if err != nil {
		return err
	}
	return s.save(ctx, name, value)
}

func ofHub(folder, hub string) (string, error) {
	if !ng.IsFileName(hub) {
		return "", fmt.Errorf("%s cannot name a hub", hub)
	}
	return filepath.Join(folder, hub+".json"), nil
}
