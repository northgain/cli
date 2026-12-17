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
)

//go:embed agents
var shippedKinds embed.FS

// kindSettings is every key ng knows in a kind's agent.toml.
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
		file := ng.KindFile{Name: name, Path: f.kindPath(name)}
		exists, err := isThere(file.Path)
		switch {
		case err != nil:
			file.Problem = err.Error()
		case exists:
			file.State, err = f.kindFileState(file, shipped)
			if err != nil {
				file.Problem = err.Error()
			}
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
	file := ng.KindFile{Name: name, Path: f.kindPath(name)}
	exists, err := isThere(file.Path)
	if err != nil {
		return false, err
	}
	if !exists {
		if written, err = writeNew(file.Path, current); err != nil {
			return false, fmt.Errorf("write %s: %w", name, err)
		}
		return written, nil
	}
	state, err := f.kindFileState(file, shipped)
	if err != nil || state != ng.KindFileOutdated {
		return false, err
	}
	// A link is followed, as for the settings file, so the file it points to is the one that changes.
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

func (f Files) kindPath(name string) string {
	return filepath.Join(f.dir, kindsDir, filepath.FromSlash(name))
}

// kindFileState compares the file on this Mac to ng's own. A file the user edited must still be one ng can read.
func (f Files) kindFileState(file ng.KindFile, shipped map[string][]string) (ng.KindFileState, error) {
	data, err := os.ReadFile(file.Path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", file.Name, err)
	}
	current, err := fs.ReadFile(f.kinds, path.Join(kindsDir, file.Name))
	if err != nil {
		return "", fmt.Errorf("read %s: ng ships no such kind file: %w", file.Name, err)
	}
	if bytes.Equal(data, current) {
		return ng.KindFileCurrent, nil
	}
	for _, old := range shipped[file.Name] {
		if old == hashOf(data) {
			return ng.KindFileOutdated, nil
		}
	}
	if path.Base(file.Name) == kindSettingsName {
		if err := checkKindSettings(file.Path, data); err != nil {
			return ng.KindFileEdited, err
		}
	}
	return ng.KindFileEdited, nil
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
