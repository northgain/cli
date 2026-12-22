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
	"syscall"

	"github.com/BurntSushi/toml"

	"github.com/northgain/cli/internal/ng"
)

const (
	// kindsDir holds one directory for each agent kind on this Mac. In ng it holds only the hashes of the kind files an older ng wrote there.
	kindsDir = "agents"
	// builtInDir holds one directory for each kind built into ng, with the files ng uses when no other has one, and never copies.
	builtInDir = "builtin"
)

type kindSettings struct {
	Description string `toml:"description"`
}

// KindNames is each kind on this Mac or built into ng: each folder under the agents directory whose name can name a kind, and each kind built into ng, in order.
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

func checkKindName(kind string) error {
	if !ng.IsAgentKind(kind) {
		return fmt.Errorf("%q cannot name a kind", kind)
	}
	return nil
}

// KindFile reads the file name, such as prompt.md, of kind on this Mac, and reports false when there is none.
// Its Path is where ng looked, whether it found the file or not.
func (f Files) KindFile(ctx context.Context, kind, name string) (file ng.KindFile, found bool, err error) {
	if err := f.checkUsable(ctx); err != nil {
		return ng.KindFile{}, false, fmt.Errorf("read the %s of %s: %w", name, kind, err)
	}
	if err := checkKindName(kind); err != nil {
		return ng.KindFile{}, false, fmt.Errorf("read the %s of %s: %w", name, kind, err)
	}
	file = ng.KindFile{Level: ng.KindOnMac, Path: filepath.Join(f.dir, kindsDir, kind, name)}
	data, err := os.ReadFile(file.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// A link to nothing is a file the user meant to have, so it is an error and never none.
		if _, linkErr := os.Lstat(file.Path); linkErr == nil {
			return ng.KindFile{}, false, fmt.Errorf("read the %s of %s: %s links to nothing", name, kind, file.Path)
		}
		return file, false, nil
	case errors.Is(err, syscall.ENOTDIR):
		return file, false, nil
	case err != nil:
		return ng.KindFile{}, false, fmt.Errorf("read the %s of %s: %w", name, kind, err)
	}
	file.Text = string(data)
	return file, true, nil
}

// KindFolder reads every file in kind's folder on this Mac, each by its path there with slashes, for its image to be built from.
// A link is refused, except in place of a file of the kind itself, which KindFile reads through a link too.
func (f Files) KindFolder(ctx context.Context, kind string) (map[string]ng.ImageFile, error) {
	if err := f.checkUsable(ctx); err != nil {
		return nil, fmt.Errorf("read the folder of %s: %w", kind, err)
	}
	if err := checkKindName(kind); err != nil {
		return nil, fmt.Errorf("read the folder of %s: %w", kind, err)
	}
	dir := filepath.Join(f.dir, kindsDir, kind)
	folder := os.DirFS(dir)
	files := map[string]ng.ImageFile{}
	err := fs.WalkDir(folder, ".", func(name string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case ctx.Err() != nil:
			return ctx.Err()
		// Git rewrites its own files as it runs, which would build the image again, and a repo's folder never holds them.
		case entry.Name() == ".git" && entry.IsDir():
			return fs.SkipDir
		case entry.Name() == ".git":
			return nil
		// Finder writes one into any folder it shows, which would build the image again.
		case entry.IsDir(), entry.Name() == ".DS_Store":
			return nil
		}
		linked := entry.Type() == fs.ModeSymlink && slices.Contains(ng.KindFileNames(), name)
		if !entry.Type().IsRegular() && !linked {
			return ng.NotAFile(filepath.Join(dir, filepath.FromSlash(name)))
		}
		info, err := fs.Stat(folder, name)
		if err != nil {
			return err //nolint:wrapcheck // wrapped below
		}
		data, err := fs.ReadFile(folder, name)
		if err != nil {
			return err //nolint:wrapcheck // wrapped below
		}
		files[name] = ng.ImageFile{Text: string(data), Executable: info.Mode()&0o100 != 0}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the folder of %s: %w", kind, err)
	}
	return files, nil
}

// BuiltInKindFile is the file name of kind built into ng, and reports false when ng builds none in.
func (f Files) BuiltInKindFile(kind, name string) (file ng.KindFile, found bool, err error) {
	if err := checkKindName(kind); err != nil {
		return ng.KindFile{}, false, fmt.Errorf("read the %s of %s built into ng: %w", name, kind, err)
	}
	data, err := fs.ReadFile(f.ships, path.Join(builtInDir, kind, name))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ng.KindFile{}, false, nil
	case err != nil:
		return ng.KindFile{}, false, fmt.Errorf("read the %s of %s built into ng: %w", name, kind, err)
	}
	return ng.KindFile{Level: ng.KindBuiltIn, Path: kind + "/" + name, Text: string(data)}, true, nil
}

// checkKindFile reads an edited agent.toml strictly, and takes any other kind file as it is.
func checkKindFile(name, source string, data []byte) error {
	if path.Base(name) != ng.KindSettingsName {
		return nil
	}
	return checkKindSettings(source, data)
}

// CheckKindSettings reads an agent.toml strictly, wherever it was found, and says what is wrong with one ng cannot use.
func (f Files) CheckKindSettings(file ng.KindFile) error {
	return checkKindSettings(file.Where(), []byte(file.Text))
}

func checkKindSettings(source string, data []byte) error {
	var typed kindSettings
	meta, err := decodeSmall(source, data, &typed)
	if err != nil {
		return err
	}
	known := map[string]reflect.Kind{}
	addKeys(known, "", reflect.TypeFor[kindSettings]())
	return checkKeys(source, meta.Keys(), known, toml.Key.String)
}
