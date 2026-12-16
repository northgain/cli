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

const (
	settingsName = "config.toml"
	// shippedName stands where a path would, in an error about the settings ng ships.
	shippedName = "the config ng ships"
)

//go:embed config.toml
var defaultSettings []byte

var errNoHome = errors.New("the home directory is not known, so ng has nowhere to keep its config")

// settings is every key ng knows in the settings file.
type settings struct {
	Harnesses []string      `toml:"harnesses"`
	Brain     brainSettings `toml:"brain"`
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
	exists, err := isThere(found.Path)
	if err != nil || !exists {
		return found, err
	}
	found.Exists = true
	typed, err := read(found.Path)
	if err != nil {
		return found, err
	}
	found.Harnesses = typed.Harnesses
	return found, nil
}

// isThere reports whether a settings file is at path. Something there that is not a file ng can read is an error.
func isThere(path string) (bool, error) {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// Writing the default would fail on a link to nothing, so say so and leave it alone.
		if _, linkErr := os.Lstat(path); linkErr == nil {
			return false, fmt.Errorf("%s is a link to a file that does not exist", path)
		}
		return false, nil
	case err != nil:
		return false, fmt.Errorf("find config: %w", err)
	case !info.Mode().IsRegular():
		return false, fmt.Errorf("%s is not a file", path)
	}
	return true, nil
}

// read returns the settings in the file at path, over the ones ng ships for every key the file leaves out.
func read(path string) (settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return settings{}, fmt.Errorf("read config: %w", err)
	}
	return parse(path, data)
}

// parse is read for the bytes of a file, so a change can be checked before it is written. Path is for errors.
func parse(path string, data []byte) (settings, error) {
	typed, err := shipped()
	if err != nil {
		return settings{}, err
	}
	meta, err := toml.Decode(string(data), &typed)
	if err != nil {
		return settings{}, fmt.Errorf("%s: %w", path, err)
	}
	// The module matches a key to a field whatever its case, so the keys are compared here, exactly.
	known := keys()
	var unknown []string
	for _, key := range meta.Keys() {
		name := key.String()
		_, isKey := known[name]
		if !isKey && !isTable(known, name) {
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		return settings{}, fmt.Errorf("%s: ng does not know the key %s", path, strings.Join(unknown, ", "))
	}
	if err := typed.Brain.check(); err != nil {
		return settings{}, brainError(path, err)
	}
	return typed, nil
}

func shipped() (settings, error) {
	var typed settings
	if _, err := toml.Decode(string(defaultSettings), &typed); err != nil {
		return settings{}, fmt.Errorf("%s: %w", shippedName, err)
	}
	return typed, nil
}

func isTable(known map[string]reflect.Kind, name string) bool {
	for key := range known {
		if strings.HasPrefix(key, name+".") {
			return true
		}
	}
	return false
}

// keys returns the name of every key ng knows, with the type of its value. A key in a table is named table.key.
func keys() map[string]reflect.Kind {
	known := map[string]reflect.Kind{}
	addKeys(known, "", reflect.TypeFor[settings]())
	return known
}

func addKeys(known map[string]reflect.Kind, table string, fields reflect.Type) {
	for field := range fields.Fields() {
		name := table + field.Tag.Get("toml")
		if field.Type.Kind() == reflect.Struct {
			addKeys(known, name+".", field.Type)
			continue
		}
		known[name] = field.Type.Kind()
	}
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
