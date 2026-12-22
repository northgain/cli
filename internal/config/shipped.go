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
	names, err := s.names()
	if err != nil {
		return nil, err
	}
	shipped, err := s.hashes()
	if err != nil {
		return nil, err
	}
	ever := slices.Concat(names, slices.Collect(maps.Keys(shipped)))
	slices.Sort(ever)
	ever = slices.Compact(ever)
	found := make([]ng.ShippedFile, 0, len(ever))
	for _, name := range ever {
		current, retired, err := s.current(name, names)
		if err != nil {
			return nil, fmt.Errorf("find the files ng ships in %s: %w", s.folder, err)
		}
		file, err := s.file(name, current, retired, shipped[name])
		if err != nil {
			file.Problem = err.Error()
		}
		found = append(found, file)
	}
	return found, nil
}

// Write brings one file ng ships in the folder to its text: it writes a missing one, replaces one an older ng wrote,
// and removes one an older ng wrote that ng no longer ships.
// It reports false, and changes nothing, when the file is current or the user edited it.
func (s Shipped) Write(ctx context.Context, name string) (written bool, err error) {
	if err := s.files.checkUsable(ctx); err != nil {
		return false, fmt.Errorf("write %s: %w", name, err)
	}
	names, err := s.names()
	if err != nil {
		return false, err
	}
	shipped, err := s.hashes()
	if err != nil {
		return false, err
	}
	if _, once := shipped[name]; !once && !slices.Contains(names, name) {
		return false, fmt.Errorf("write %s: ng ships no such file", name)
	}
	current, retired, err := s.current(name, names)
	if err != nil {
		return false, fmt.Errorf("write %s: %w", name, err)
	}
	file, err := s.file(name, current, retired, shipped[name])
	switch {
	case err != nil:
		return false, err
	case file.Retired && file.State == ng.ShippedOutdated:
		// An edit saved between the read above and the removal below would be lost, as with a replace.
		if err := os.Remove(file.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, fmt.Errorf("remove %s: %w", name, err)
		}
		return true, nil
	case file.Retired:
		return false, nil
	case file.State == ng.ShippedMissing:
		if written, err = writeNew(file.Path, current, s.mode(name)); err != nil {
			return false, fmt.Errorf("write %s: %w", name, err)
		}
		return written, nil
	case file.State != ng.ShippedOutdated:
		return false, nil
	}
	// An edit saved between the read above and the rename below would be lost; a rename cannot compare first.
	if err := replaceFile(file.Path, current); err != nil {
		return false, fmt.Errorf("write %s: %w", name, err)
	}
	return true, nil
}

// current is the text ng ships for name, and reports retired when name is not one of names, the files ng ships now.
func (s Shipped) current(name string, names []string) (current []byte, retired bool, err error) {
	if !slices.Contains(names, name) {
		return nil, true, nil
	}
	current, err = fs.ReadFile(s.files.ships, path.Join(s.folder, name))
	if err != nil {
		return nil, false, fmt.Errorf("read the %s ng ships: %w", name, err)
	}
	return current, false, nil
}

// file finds the file name on this Mac and compares it to current, the text ng ships, and to the hashes of the texts it shipped before.
// A retired file has no current text, so a copy on this Mac is outdated or the user's.
// The error is why ng cannot use the file, which is returned with it. A file the user edited must still be one ng can read.
func (s Shipped) file(name string, current []byte, retired bool, shipped []string) (ng.ShippedFile, error) {
	file := ng.ShippedFile{Name: name, Path: filepath.Join(s.files.dir, s.folder, filepath.FromSlash(name)), Retired: retired}
	exists, err := isThere(file.Path)
	if err != nil || !exists {
		return file, err
	}
	data, err := os.ReadFile(file.Path)
	switch {
	case err != nil:
		return file, fmt.Errorf("read %s: %w", name, err)
	case !file.Retired && bytes.Equal(data, current):
		file.State = ng.ShippedCurrent
	case slices.Contains(shipped, hashOf(data)):
		file.State = ng.ShippedOutdated
	default:
		file.State = ng.ShippedEdited
		if s.check != nil {
			return file, s.check(name, file.Path, data)
		}
	}
	return file, nil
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
