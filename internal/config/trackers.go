package config

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"

	"github.com/northgain/cli/internal/ng"
)

// trackerSettings is the one key ng reads of a tracker settings file. Every other key is the tracker script's.
type trackerSettings struct {
	Prefix string `toml:"prefix"`
}

// TrackerFiles reads each tracker settings file on this Mac, <tracker>/<name>.toml in the trackers folder, with its prefix.
// A folder or file whose name cannot name a tracker is not one.
func (f Files) TrackerFiles(ctx context.Context) ([]ng.TrackerFile, error) {
	if err := f.checkUsable(ctx); err != nil {
		return nil, fmt.Errorf("find tracker files: %w", err)
	}
	root := filepath.Join(f.dir, ng.TrackersDir)
	trackers, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find tracker files: %w", err)
	}
	var found []ng.TrackerFile
	for _, folder := range trackers {
		// A tracker's folder may be a link, as to a dotfiles repo, so what it points to decides.
		if info, err := os.Stat(filepath.Join(root, folder.Name())); err != nil || !info.IsDir() {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(root, folder.Name()))
		if err != nil {
			return nil, fmt.Errorf("find tracker files: %w", err)
		}
		for _, entry := range entries {
			tracker, ok := ng.TrackerOf(folder.Name() + "/" + entry.Name())
			if entry.IsDir() || !ok {
				continue
			}
			file := ng.TrackerFile{Tracker: tracker, Path: filepath.Join(root, folder.Name(), entry.Name()), Level: ng.TrackerOnMac}
			if file.Settings, err = os.ReadFile(file.Path); err != nil {
				return nil, fmt.Errorf("find tracker files: %w", err)
			}
			if file.Prefix, err = trackerPrefix(file); err != nil {
				return nil, err
			}
			found = append(found, file)
		}
	}
	return found, nil
}

// RepoTrackerFiles picks the tracker settings files out of files read from repo, each with its prefix.
func (Files) RepoTrackerFiles(repo ng.Repo, files []ng.RepoFile) ([]ng.TrackerFile, error) {
	found := ng.TrackerFilesIn(repo, files)
	for i := range found {
		prefix, err := trackerPrefix(found[i])
		if err != nil {
			return nil, err
		}
		found[i].Prefix = prefix
	}
	return found, nil
}

// trackerPrefix reads the prefix of a tracker settings file, and leaves every other key to the script.
func trackerPrefix(file ng.TrackerFile) (string, error) {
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
