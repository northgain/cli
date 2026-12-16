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
	"reflect"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/northgain/cli/internal/ng"
)

const settingsName = "config.toml"

//go:embed config.toml
var defaultSettings []byte

var errNoHome = errors.New("the home directory is not known, so ng has nowhere to keep its config")

// settings is every key ng knows in the settings file.
type settings struct {
	Harness string `toml:"harness"`
}

// Files is ng's config directory.
type Files struct {
	dir string
}

// New returns the config files kept in dir. An empty dir means the home directory is not known.
func New(dir string) Files {
	return Files{dir: dir}
}

// Find reports where the settings file is and whether it is there.
// A file that is not TOML, or that has a key ng does not know, is an error.
// The path is returned also with an error, so the caller can say where it looked.
func (f Files) Find(ctx context.Context) (ng.ConfigFile, error) {
	if err := ctx.Err(); err != nil {
		return ng.ConfigFile{}, fmt.Errorf("find config: %w", err)
	}
	if f.dir == "" {
		return ng.ConfigFile{}, errNoHome
	}
	found := ng.ConfigFile{Path: filepath.Join(f.dir, settingsName)}
	info, err := os.Stat(found.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// Writing the default would fail on a link to nothing, so say so and leave it alone.
		if _, linkErr := os.Lstat(found.Path); linkErr == nil {
			return found, fmt.Errorf("%s is a link to a file that does not exist", found.Path)
		}
		return found, nil
	case err != nil:
		return found, fmt.Errorf("find config: %w", err)
	case !info.Mode().IsRegular():
		return found, fmt.Errorf("%s is not a file", found.Path)
	}
	found.Exists = true
	if err := check(found.Path); err != nil {
		return found, err
	}
	return found, nil
}

func check(path string) error {
	var typed settings
	meta, err := toml.DecodeFile(path, &typed)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	// The module matches a key to a field whatever its case, so the keys are compared here, exactly.
	known := keys()
	var unknown []string
	for _, key := range meta.Keys() {
		if _, ok := known[key.String()]; !ok {
			unknown = append(unknown, key.String())
		}
	}
	if len(unknown) > 0 {
		return fmt.Errorf("%s: ng does not know the key %s", path, strings.Join(unknown, ", "))
	}
	return nil
}

// keys returns the name of every key ng knows, with the type of its value.
func keys() map[string]reflect.Kind {
	known := map[string]reflect.Kind{}
	for field := range reflect.TypeFor[settings]().Fields() {
		known[field.Tag.Get("toml")] = field.Type.Kind()
	}
	return known
}

// WriteDefault writes the settings file ng ships. It reports false, and changes nothing, when a file is already there.
func (f Files) WriteDefault(ctx context.Context) (written bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("write default config: %w", err)
	}
	if f.dir == "" {
		return false, errNoHome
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
