package config

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"

	"github.com/BurntSushi/toml"

	"github.com/northgain/cli/internal/ng"
)

const (
	// kindsDir holds one directory for each agent kind, in ng and under the config directory alike.
	kindsDir         = "agents"
	kindSettingsName = "agent.toml"
	kindPromptName   = "prompt.md"
)

type kindSettings struct {
	Description string `toml:"description"`
}

// KindFiles reports, for each file of each agent kind ng ships, where it is on this Mac and how it compares to ng's own.
// A file ng cannot use is reported with its problem, and is not an error.
func (f Files) KindFiles(ctx context.Context) ([]ng.ShippedFile, error) {
	found, err := f.findShipped(ctx, kindsDir)
	if err != nil {
		return nil, fmt.Errorf("find kind files: %w", err)
	}
	return found, nil
}

// WriteKindFile brings one kind file to the text ng ships: it writes a missing one, and replaces one an older ng wrote.
// It reports false, and changes nothing, when the file is current or the user edited it.
func (f Files) WriteKindFile(ctx context.Context, name string) (written bool, err error) {
	return f.writeShipped(ctx, kindsDir, name)
}

// KindNames is each kind on this Mac: each folder under the agents directory whose name can name a kind, in order.
func (f Files) KindNames(ctx context.Context) ([]string, error) {
	if err := f.checkUsable(ctx); err != nil {
		return nil, fmt.Errorf("list kinds: %w", err)
	}
	entries, err := os.ReadDir(filepath.Join(f.dir, kindsDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list kinds: %w", err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() && ng.IsAgentKind(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// KindPrompt reads the prompt of kind, and reports false when the kind has no folder.
func (f Files) KindPrompt(ctx context.Context, kind string) (prompt string, found bool, err error) {
	folder, err := f.kindFolder(ctx, kind)
	if err != nil {
		return "", false, fmt.Errorf("read the prompt of %s: %w", kind, err)
	}
	if folder == "" {
		return "", false, nil
	}
	data, err := os.ReadFile(filepath.Join(folder, kindPromptName))
	if err != nil {
		return "", true, fmt.Errorf("read the prompt of %s: %w", kind, err)
	}
	return string(data), true, nil
}

// KindDockerfile reads the Dockerfile of kind, and reports false when the kind has no folder or the folder no Dockerfile.
func (f Files) KindDockerfile(ctx context.Context, kind string) (dockerfile string, found bool, err error) {
	folder, err := f.kindFolder(ctx, kind)
	if err != nil {
		return "", false, fmt.Errorf("read the Dockerfile of %s: %w", kind, err)
	}
	if folder == "" {
		return "", false, nil
	}
	file := filepath.Join(folder, ng.Dockerfile)
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		// A link to nothing is a Dockerfile the user meant to have, so it is an error and never none.
		if _, linkErr := os.Lstat(file); linkErr == nil {
			return "", false, fmt.Errorf("read the Dockerfile of %s: %s links to nothing", kind, file)
		}
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read the Dockerfile of %s: %w", kind, err)
	}
	return string(data), true, nil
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
