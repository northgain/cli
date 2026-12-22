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
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/northgain/cli/internal/ng"
)

// shippedHashesName, in each folder of shipped files, lists the hash of every text ng ever shipped for each file, the current one included.
// A file on this Mac that matches one was never edited, so ng may replace it with the current text.
const shippedHashesName = "shipped.sha256"

// shippedTree holds the files ng ships: for the user to edit, the kind files under agents and the tracker seeds under trackers,
// and under builtin the kind files ng uses itself when no other has one.
//
//go:embed agents trackers builtin
var shippedTree embed.FS

// Shipped is one folder of the files ng ships for the user to edit, and their copies on this Mac.
type Shipped struct {
	files Files
	// folder holds the files, in ng and under the config directory alike.
	folder string
	// check reads a file the user edited strictly, and is nil when ng takes any text.
	check func(name, path string, data []byte) error
	// mode is the mode of a file ng writes new.
	mode func(name string) fs.FileMode
}

// Kinds is the files of the agent kinds ng ships, each under its kind's folder.
func (f Files) Kinds() Shipped {
	return Shipped{files: f, folder: kindsDir, check: checkKindFile, mode: func(string) fs.FileMode { return 0o600 }}
}

// Trackers is the files of the trackers ng ships, each under its tracker's folder.
func (f Files) Trackers() Shipped {
	return Shipped{files: f, folder: ng.TrackersDir, mode: trackerMode}
}

// trackerMode lets a tracker's script run, and keeps every other file private.
func trackerMode(name string) fs.FileMode {
	if path.Base(name) == ng.TrackerScript {
		return 0o700
	}
	return 0o600
}

// Find reports, for each file ng ships in the folder, and each it shipped once and ships no more, where it is on this Mac and how it compares to ng's own.
// A file ng cannot use is reported with its problem, and is not an error.
func (s Shipped) Find(ctx context.Context) ([]ng.ShippedFile, error) {
	if err := s.files.checkUsable(ctx); err != nil {
		return nil, fmt.Errorf("find the files ng ships in %s: %w", s.folder, err)
	}
	shipped, err := s.catalog()
	if err != nil {
		return nil, fmt.Errorf("find the files ng ships in %s: %w", s.folder, err)
	}
	names := shipped.names()
	found := make([]ng.ShippedFile, 0, len(names))
	for _, name := range names {
		file, err := s.file(name, shipped)
		if err != nil {
			file.Problem = err.Error()
		}
		found = append(found, file)
	}
	return found, nil
}

// Apply does to one file ng ships, or shipped once, what ng.ShippedFile.Action says: it writes a missing one, replaces one an older ng wrote,
// and removes one an older ng wrote that ng ships no more.
// It reports false, and changes nothing, when there is nothing to do.
func (s Shipped) Apply(ctx context.Context, name string) (changed bool, err error) {
	if err := s.files.checkUsable(ctx); err != nil {
		return false, fmt.Errorf("apply %s: %w", name, err)
	}
	shipped, err := s.catalog()
	if err != nil {
		return false, fmt.Errorf("apply %s: %w", name, err)
	}
	if !slices.Contains(shipped.names(), name) {
		return false, fmt.Errorf("apply %s: ng ships no such file", name)
	}
	file, err := s.file(name, shipped)
	if err != nil {
		return false, err
	}
	action, needed := file.Action()
	if !needed {
		return false, nil
	}
	// An edit saved between the read above and the change below would be lost; a rename or a removal cannot compare first.
	switch action {
	case ng.ShippedWrite:
		changed, err = writeNew(file.Path, shipped.now[name], s.mode(name))
	case ng.ShippedUpdate:
		changed, err = true, replaceFile(file.Path, shipped.now[name])
	case ng.ShippedRemove:
		changed, err = true, os.Remove(file.Path)
		if errors.Is(err, fs.ErrNotExist) {
			changed, err = false, nil
		}
	default:
		panic(fmt.Sprintf("config: no way to apply the shipped action %q", action))
	}
	if err != nil {
		return false, fmt.Errorf("apply %s: %w", name, err)
	}
	return changed, nil
}

// catalog is what ng ships in one folder: the text of each file it ships now, and the hash of every text it ever shipped, each by the file's name.
type catalog struct {
	now    map[string][]byte
	hashes map[string][]string
}

func (s Shipped) catalog() (catalog, error) {
	names, err := s.names()
	if err != nil {
		return catalog{}, err
	}
	hashes, err := s.hashes()
	if err != nil {
		return catalog{}, err
	}
	now := make(map[string][]byte, len(names))
	for _, name := range names {
		if now[name], err = fs.ReadFile(s.files.ships, path.Join(s.folder, name)); err != nil {
			return catalog{}, fmt.Errorf("read the %s ng ships: %w", name, err)
		}
	}
	return catalog{now: now, hashes: hashes}, nil
}

// names is every file ng ships now or shipped once, in order.
func (c catalog) names() []string {
	names := slices.Concat(slices.Collect(maps.Keys(c.now)), slices.Collect(maps.Keys(c.hashes)))
	slices.Sort(names)
	return slices.Compact(names)
}

// file finds the file name on this Mac and compares it to the text ng ships, and to the hashes of the texts it shipped before.
// A copy of a file ng ships no more is outdated or the user's, and a link the user made to one is theirs, since removing it would undo their choice.
// The error is why ng cannot use the file, which is returned with it. A file the user edited must still be one ng can read.
func (s Shipped) file(name string, shipped catalog) (ng.ShippedFile, error) {
	current, shipping := shipped.now[name]
	file := ng.ShippedFile{Name: name, Path: filepath.Join(s.files.dir, s.folder, filepath.FromSlash(name)), Retired: !shipping}
	exists, err := isThere(file.Path)
	if err != nil || !exists {
		return file, err
	}
	data, err := os.ReadFile(file.Path)
	if err != nil {
		return file, fmt.Errorf("read %s: %w", name, err)
	}
	link, err := isLink(file.Path)
	switch {
	case err != nil:
		return file, fmt.Errorf("read %s: %w", name, err)
	case shipping && bytes.Equal(data, current):
		file.State = ng.ShippedCurrent
	case (shipping || !link) && slices.Contains(shipped.hashes[name], hashOf(data)):
		file.State = ng.ShippedOutdated
	default:
		file.State = ng.ShippedEdited
		if s.check != nil {
			return file, s.check(name, file.Path, data)
		}
	}
	return file, nil
}

func isLink(file string) (bool, error) {
	info, err := os.Lstat(file)
	if err != nil {
		return false, err //nolint:wrapcheck // the caller names the file
	}
	return info.Mode()&fs.ModeSymlink != 0, nil
}

// names is every file ng ships in the folder, named from it with slashes, in order.
func (s Shipped) names() ([]string, error) {
	var names []string
	err := fs.WalkDir(s.files.ships, s.folder, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(file, s.folder+"/")
		if !entry.IsDir() && name != shippedHashesName {
			names = append(names, name)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list the files ng ships in %s: %w", s.folder, err)
	}
	return names, nil
}

// hashes reads the list of hashes in the folder, written as shasum writes them: a hash, two spaces, and the file's name.
func (s Shipped) hashes() (map[string][]string, error) {
	list, err := fs.ReadFile(s.files.ships, path.Join(s.folder, shippedHashesName))
	if err != nil {
		return nil, fmt.Errorf("read the hashes of the files ng shipped in %s: %w", s.folder, err)
	}
	hashes := map[string][]string{}
	for line := range strings.Lines(string(list)) {
		hash, name, found := strings.Cut(strings.TrimSpace(line), "  ")
		if !found {
			return nil, fmt.Errorf("the hashes of the files ng shipped in %s: a line is not a hash, two spaces and a name", s.folder)
		}
		hashes[name] = append(hashes[name], hash)
	}
	return hashes, nil
}

func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
