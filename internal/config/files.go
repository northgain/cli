// Package config owns the files under ~/.config/ng.
package config

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/northgain/cli/internal/ng"
)

const settingsName = "config.toml"

//go:embed config.toml
var defaultSettings []byte

// Files is ng's config directory.
type Files struct {
	dir string
}

// New returns the config files kept in dir.
func New(dir string) Files {
	return Files{dir: dir}
}

// Find reports where the settings file is and whether it is there.
func (f Files) Find(ctx context.Context) (ng.ConfigFile, error) {
	if err := ctx.Err(); err != nil {
		return ng.ConfigFile{}, fmt.Errorf("find config: %w", err)
	}
	path := filepath.Join(f.dir, settingsName)
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// Writing the default would fail on a link to nothing, so say so and leave it alone.
		if _, linkErr := os.Lstat(path); linkErr == nil {
			return ng.ConfigFile{}, fmt.Errorf("find config: %s is a link to a file that does not exist", path)
		}
		return ng.ConfigFile{Path: path}, nil
	case err != nil:
		return ng.ConfigFile{}, fmt.Errorf("find config: %w", err)
	case !info.Mode().IsRegular():
		return ng.ConfigFile{}, fmt.Errorf("find config: %s is not a file", path)
	}
	return ng.ConfigFile{Path: path, Exists: true}, nil
}

// WriteDefault writes the settings file ng ships. It reports false, and changes nothing, when a file is already there.
func (f Files) WriteDefault(ctx context.Context) (written bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("write default config: %w", err)
	}
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		return false, fmt.Errorf("write default config: %w", err)
	}
	temporary, err := os.CreateTemp(f.dir, "."+settingsName+".*")
	if err != nil {
		return false, fmt.Errorf("write default config: %w", err)
	}
	defer func() {
		if removeErr := os.Remove(temporary.Name()); removeErr != nil && err == nil {
			err = fmt.Errorf("write default config: %w", removeErr)
		}
	}()
	if _, err := temporary.Write(defaultSettings); err != nil {
		_ = temporary.Close() //nolint:errcheck // the write error is the one worth reporting
		return false, fmt.Errorf("write default config: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return false, fmt.Errorf("write default config: %w", err)
	}
	// A link fails when the name is taken, so a file written since the snapshot is never replaced.
	err = os.Link(temporary.Name(), filepath.Join(f.dir, settingsName))
	switch {
	case errors.Is(err, fs.ErrExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("write default config: link it into place: %w", err)
	}
	return true, nil
}
