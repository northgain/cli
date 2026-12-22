package config

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/BurntSushi/toml"

	"github.com/northgain/cli/internal/ng"
)

const (
	// kindsDir holds one directory for each agent kind, in ng and under the config directory alike.
	kindsDir         = "agents"
	kindSettingsName = "agent.toml"
	// builtInDir holds one directory for each kind built into ng, with the files ng uses when no other has one, and never copies.
	builtInDir = "builtin"
)

type kindSettings struct {
	Description string `toml:"description"`
}

// KindNames is each kind ng can start: each folder under the agents directory whose name can name a kind, and each kind built into ng, in order.
func (f Files) KindNames(ctx context.Context) ([]string, error) {
	if err := f.checkUsable(ctx); err != nil {
		return nil, fmt.Errorf("list kinds: %w", err)
	}
	builtIn, err := fs.ReadDir(f.ships, builtInDir)
	if err != nil {
		return nil, fmt.Errorf("list the kinds built into ng: %w", err)
	}
	onMac, err := os.ReadDir(filepath.Join(f.dir, kindsDir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("list kinds: %w", err)
	}
	var names []string
	for _, entry := range slices.Concat(builtIn, onMac) {
		if entry.IsDir() && ng.IsAgentKind(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

// KindPrompt reads the prompt of kind on this Mac, and reports false when there is none.
func (f Files) KindPrompt(ctx context.Context, kind string) (prompt ng.KindPrompt, found bool, err error) {
	data, file, found, err := f.readKindFile(ctx, kind, ng.PromptName)
	if err != nil {
		return ng.KindPrompt{}, false, fmt.Errorf("read the prompt of %s: %w", kind, err)
	}
	return ng.KindPrompt{Text: string(data), Where: file}, found, nil
}

// BuiltInPrompt is the prompt of kind built into ng, and reports false when ng builds none in.
func (f Files) BuiltInPrompt(kind string) (prompt ng.KindPrompt, found bool, err error) {
	if !ng.IsAgentKind(kind) {
		return ng.KindPrompt{}, false, fmt.Errorf("read the prompt of %s built into ng: %q cannot name a kind", kind, kind)
	}
	data, err := fs.ReadFile(f.ships, path.Join(builtInDir, kind, ng.PromptName))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ng.KindPrompt{}, false, nil
	case err != nil:
		return ng.KindPrompt{}, false, fmt.Errorf("read the prompt of %s built into ng: %w", kind, err)
	}
	return ng.BuiltInPrompt(kind, string(data)), true, nil
}

// KindDockerfile reads the Dockerfile of kind, and reports false when the kind has no folder or the folder no Dockerfile.
func (f Files) KindDockerfile(ctx context.Context, kind string) (dockerfile string, found bool, err error) {
	data, _, found, err := f.readKindFile(ctx, kind, ng.Dockerfile)
	if err != nil {
		return "", false, fmt.Errorf("read the Dockerfile of %s: %w", kind, err)
	}
	return string(data), found, nil
}

// readKindFile reads the file name in the folder of kind on this Mac, and where it is, and reports false when either is missing.
func (f Files) readKindFile(ctx context.Context, kind, name string) (data []byte, file string, found bool, err error) {
	folder, err := f.kindFolder(ctx, kind)
	if err != nil || folder == "" {
		return nil, "", false, err
	}
	file = filepath.Join(folder, name)
	data, err = os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		// A link to nothing is a file the user meant to have, so it is an error and never none.
		if _, linkErr := os.Lstat(file); linkErr == nil {
			return nil, "", false, fmt.Errorf("%s links to nothing", file)
		}
		return nil, "", false, nil
	}
	if err != nil {
		return nil, "", false, err //nolint:wrapcheck // each caller says what it was reading, and the error names the file
	}
	return data, file, true, nil
}

// kindFolder is the folder of kind, and is empty when there is none.
func (f Files) kindFolder(ctx context.Context, kind string) (string, error) {
	if err := f.checkUsable(ctx); err != nil {
		return "", err
	}
	if !ng.IsAgentKind(kind) {
		return "", fmt.Errorf("%q cannot name a kind", kind)
	}
	folder := filepath.Join(f.dir, kindsDir, kind)
	info, err := os.Stat(folder)
	switch {
	case errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()):
		return "", nil
	case err != nil:
		return "", err //nolint:wrapcheck // each caller says what it was reading
	}
	return folder, nil
}

// checkKindFile reads an edited agent.toml strictly, and takes any other kind file as it is.
func checkKindFile(name, source string, data []byte) error {
	if path.Base(name) != kindSettingsName {
		return nil
	}
	return checkKindSettings(source, data)
}

func checkKindSettings(source string, data []byte) error {
	var typed kindSettings
	meta, err := toml.Decode(string(data), &typed)
	if err != nil {
		return fmt.Errorf("%s: %w", source, err)
	}
	known := map[string]reflect.Kind{}
	addKeys(known, "", reflect.TypeFor[kindSettings]())
	return checkKeys(source, meta.Keys(), known, toml.Key.String)
}
