package config

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/northgain/cli/internal/ng"
)

// trackersDir holds one folder for each tracker on this Mac: its script, and any settings files it reads by default.
const trackersDir = "trackers"

// trackerSettings is the one key ng reads of a tracker settings file. Every other key is the tracker script's.
type trackerSettings struct {
	Prefix string `toml:"prefix"`
}

// TrackerFiles reads each tracker settings file on this Mac, <tracker>/<name>.toml under the trackers folder, with its prefix.
// A folder or file whose name cannot name a tracker is not one.
func (f Files) TrackerFiles(ctx context.Context) ([]ng.TrackerFile, error) {
	if err := f.checkUsable(ctx); err != nil {
		return nil, fmt.Errorf("find tracker files: %w", err)
	}
	root := filepath.Join(f.dir, trackersDir)
	trackers, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find tracker files: %w", err)
	}
	var found []ng.TrackerFile
	for _, tracker := range trackers {
		if !tracker.IsDir() || !ng.IsTrackerName(tracker.Name()) {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(root, tracker.Name()))
		if err != nil {
			return nil, fmt.Errorf("find tracker files: %w", err)
		}
		for _, entry := range entries {
			name, isTOML := strings.CutSuffix(entry.Name(), ".toml")
			if entry.IsDir() || !isTOML || !ng.IsTrackerName(name) {
				continue
			}
			file := ng.TrackerFile{
				Tracker: tracker.Name(), Name: name, Path: filepath.Join(root, tracker.Name(), entry.Name()), Level: ng.TrackerOnMac,
			}
			if file.Settings, err = os.ReadFile(file.Path); err != nil {
				return nil, fmt.Errorf("find tracker files: %w", err)
			}
			if file.Prefix, err = f.TrackerPrefix(file); err != nil {
				return nil, err
			}
			found = append(found, file)
		}
	}
	return found, nil
}

// TrackerPrefix reads the prefix of a tracker settings file, from a repo or this Mac. Every other key is left to the script.
func (Files) TrackerPrefix(file ng.TrackerFile) (string, error) {
	var typed trackerSettings
	meta, err := toml.Decode(string(file.Settings), &typed)
	if err != nil {
		return "", fmt.Errorf("%s: %w", file.Where(), err)
	}
	if !meta.IsDefined("prefix") {
		return "", fmt.Errorf("%s: has no prefix", file.Where())
	}
	if err := ng.CheckPrefix(typed.Prefix); err != nil {
		return "", fmt.Errorf("%s: %w", file.Where(), err)
	}
	return typed.Prefix, nil
}
