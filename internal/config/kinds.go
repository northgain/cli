package config

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/northgain/cli/internal/ng"
)

const (
	// kindsDir holds one directory for each agent kind, in ng and under the config directory alike.
	kindsDir = "agents"
	// shippedHashesName lists the hash of every text ng ever shipped for each kind file, the current one included.
	// A file on this Mac that matches one was never edited, so ng may replace it with the current text.
	shippedHashesName = "shipped.sha256"
	kindSettingsName  = "agent.toml"
	kindPromptName    = "prompt.md"
)

//go:embed agents
var shippedKinds embed.FS

type kindSettings struct {
	Description string `toml:"description"`
}

// KindFiles reports, for each file of each agent kind ng ships, where it is on this Mac and how it compares to ng's own.
// A file ng cannot use is reported with its problem, and is not an error.
func (f Files) KindFiles(ctx context.Context) ([]ng.KindFile, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("find kind files: %w", err)
	}
	if f.dir == "" {
		return nil, errNoHome
	}
	names, err := f.kindFileNames()
	if err != nil {
		return nil, err
	}
	shipped, err := f.shippedHashes()
	if err != nil {
		return nil, err
	}
	found := make([]ng.KindFile, 0, len(names))
	for _, name := range names {
		current, err := fs.ReadFile(f.kinds, path.Join(kindsDir, name))
		if err != nil {
			return nil, fmt.Errorf("find kind files: %w", err)
		}
		file, err := f.kindFile(name, current, shipped[name])
		if err != nil {
			file.Problem = err.Error()
		}
		found = append(found, file)
	}
	return found, nil
}

// WriteKindFile brings one kind file to the text ng ships: it writes a missing one, and replaces one an older ng wrote.
// It reports false, and changes nothing, when the file is current or the user edited it.
func (f Files) WriteKindFile(ctx context.Context, name string) (written bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("write %s: %w", name, err)
	}
	if f.dir == "" {
		return false, errNoHome
	}
	current, err := fs.ReadFile(f.kinds, path.Join(kindsDir, name))
	if err != nil {
		return false, fmt.Errorf("write %s: ng ships no such kind file: %w", name, err)
	}
	shipped, err := f.shippedHashes()
	if err != nil {
		return false, err
	}
	file, err := f.kindFile(name, current, shipped[name])
	switch {
	case err != nil:
		return false, err
	case file.State == ng.KindFileMissing:
		if written, err = writeNew(file.Path, current); err != nil {
			return false, fmt.Errorf("write %s: %w", name, err)
		}
		return written, nil
	case file.State != ng.KindFileOutdated:
		return false, nil
	}
	// A link is followed, as for the settings file, so the file it points to is the one that changes.
	// An edit saved between the read above and the rename below would be lost; a rename cannot compare first.
	target, err := filepath.EvalSymlinks(file.Path)
	if err != nil {
		return false, fmt.Errorf("write %s: %w", name, err)
	}
	info, err := os.Stat(target)
	if err != nil {
		return false, fmt.Errorf("write %s: %w", name, err)
	}
	if err := replaceFile(target, current, info.Mode().Perm()); err != nil {
		return false, fmt.Errorf("write %s: %w", name, err)
	}
	return true, nil
}

// KindNames is each kind on this Mac: each folder under the agents directory whose name can name a kind, in order.
func (f Files) KindNames(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("list kinds: %w", err)
	}
	if f.dir == "" {
		return nil, errNoHome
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
	if err := ctx.Err(); err != nil {
		return "", err //nolint:wrapcheck // each caller says what it was reading
	}
	if f.dir == "" {
		return "", errNoHome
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

// kindFile finds the kind file name on this Mac and compares it to current, the text ng ships, and to the hashes of the texts it shipped before.
// The error is why ng cannot use the file, which is returned with it. A file the user edited must still be one ng can read.
func (f Files) kindFile(name string, current []byte, shipped []string) (ng.KindFile, error) {
	file := ng.KindFile{Name: name, Path: filepath.Join(f.dir, kindsDir, filepath.FromSlash(name))}
	exists, err := isThere(file.Path)
	if err != nil || !exists {
		return file, err
	}
	data, err := os.ReadFile(file.Path)
	switch {
	case err != nil:
		return file, fmt.Errorf("read %s: %w", name, err)
	case bytes.Equal(data, current):
		file.State = ng.KindFileCurrent
	case slices.Contains(shipped, hashOf(data)):
		file.State = ng.KindFileOutdated
	default:
		file.State = ng.KindFileEdited
		if path.Base(name) == kindSettingsName {
			return file, checkKindSettings(file.Path, data)
		}
	}
	return file, nil
}

func checkKindSettings(source string, data []byte) error {
	var typed kindSettings
	meta, err := toml.Decode(string(data), &typed)
	if err != nil {
		return fmt.Errorf("%s: %w", source, err)
	}
	known := map[string]reflect.Kind{}
	addKeys(known, "", reflect.TypeFor[kindSettings]())
	var unknown []string
	for _, key := range meta.Keys() {
		if !isKnown(known, key.String()) {
			unknown = append(unknown, key.String())
		}
	}
	if len(unknown) > 0 {
		return unknownKeysError(source, unknown)
	}
	return nil
}

// kindFileNames is every kind file ng ships, named from the agents directory with slashes, in order.
func (f Files) kindFileNames() ([]string, error) {
	var names []string
	err := fs.WalkDir(f.kinds, kindsDir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(file, kindsDir+"/")
		if !entry.IsDir() && name != shippedHashesName {
			names = append(names, name)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list the kind files ng ships: %w", err)
	}
	return names, nil
}

// shippedHashes reads the list of hashes, written as shasum writes them: a hash, two spaces, and the file's name.
func (f Files) shippedHashes() (map[string][]string, error) {
	list, err := fs.ReadFile(f.kinds, path.Join(kindsDir, shippedHashesName))
	if err != nil {
		return nil, fmt.Errorf("read the hashes of the kind files ng shipped: %w", err)
	}
	hashes := map[string][]string{}
	for line := range strings.Lines(string(list)) {
		hash, name, found := strings.Cut(strings.TrimSpace(line), "  ")
		if !found {
			return nil, errors.New("the hashes of the kind files ng shipped: a line is not a hash, two spaces and a name")
		}
		hashes[name] = append(hashes[name], hash)
	}
	return hashes, nil
}

func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
