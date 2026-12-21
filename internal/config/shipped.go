package config

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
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

// shippedTree holds the files ng ships for the user to edit: the kind files under agents, and the tracker seeds under trackers.
//
//go:embed agents trackers
var shippedTree embed.FS

// findShipped reports, for each file ng ships under folder, where it is on this Mac and how it compares to ng's own.
// A file ng cannot use is reported with its problem, and is not an error.
func (f Files) findShipped(ctx context.Context, folder string) ([]ng.ShippedFile, error) {
	if err := f.checkUsable(ctx); err != nil {
		return nil, err
	}
	names, err := f.shippedNames(folder)
	if err != nil {
		return nil, err
	}
	shipped, err := f.shippedHashes(folder)
	if err != nil {
		return nil, err
	}
	found := make([]ng.ShippedFile, 0, len(names))
	for _, name := range names {
		current, err := fs.ReadFile(f.ships, path.Join(folder, name))
		if err != nil {
			return nil, err //nolint:wrapcheck // the caller says what it was finding
		}
		file, err := f.shippedFile(folder, name, current, shipped[name])
		if err != nil {
			file.Problem = err.Error()
		}
		found = append(found, file)
	}
	return found, nil
}

// writeShipped brings one file ng ships under folder to its text: it writes a missing one, and replaces one an older ng wrote.
// It reports false, and changes nothing, when the file is current or the user edited it.
func (f Files) writeShipped(ctx context.Context, folder, name string) (written bool, err error) {
	if err := f.checkUsable(ctx); err != nil {
		return false, fmt.Errorf("write %s: %w", name, err)
	}
	current, err := fs.ReadFile(f.ships, path.Join(folder, name))
	if err != nil {
		return false, fmt.Errorf("write %s: ng ships no such file: %w", name, err)
	}
	shipped, err := f.shippedHashes(folder)
	if err != nil {
		return false, err
	}
	file, err := f.shippedFile(folder, name, current, shipped[name])
	switch {
	case err != nil:
		return false, err
	case file.State == ng.ShippedMissing:
		if written, err = writeNew(file.Path, current, shippedMode(name)); err != nil {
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

// shippedMode lets a tracker's script run, and keeps every other file private.
func shippedMode(name string) fs.FileMode {
	if path.Base(name) == ng.TrackerScript {
		return 0o700
	}
	return 0o600
}

// shippedFile finds the file name under folder on this Mac and compares it to current, the text ng ships, and to the hashes of the texts it shipped before.
// The error is why ng cannot use the file, which is returned with it. A file the user edited must still be one ng can read.
func (f Files) shippedFile(folder, name string, current []byte, shipped []string) (ng.ShippedFile, error) {
	file := ng.ShippedFile{Name: name, Path: filepath.Join(f.dir, folder, filepath.FromSlash(name))}
	exists, err := isThere(file.Path)
	if err != nil || !exists {
		return file, err
	}
	data, err := os.ReadFile(file.Path)
	switch {
	case err != nil:
		return file, fmt.Errorf("read %s: %w", name, err)
	case bytes.Equal(data, current):
		file.State = ng.ShippedCurrent
	case slices.Contains(shipped, hashOf(data)):
		file.State = ng.ShippedOutdated
	default:
		file.State = ng.ShippedEdited
		if folder == kindsDir && path.Base(name) == kindSettingsName {
			return file, checkKindSettings(file.Path, data)
		}
	}
	return file, nil
}

// shippedNames is every file ng ships under folder, named from it with slashes, in order.
func (f Files) shippedNames(folder string) ([]string, error) {
	var names []string
	err := fs.WalkDir(f.ships, folder, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(file, folder+"/")
		if !entry.IsDir() && name != shippedHashesName {
			names = append(names, name)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list the files ng ships in %s: %w", folder, err)
	}
	return names, nil
}

// shippedHashes reads the list of hashes in folder, written as shasum writes them: a hash, two spaces, and the file's name.
func (f Files) shippedHashes(folder string) (map[string][]string, error) {
	list, err := fs.ReadFile(f.ships, path.Join(folder, shippedHashesName))
	if err != nil {
		return nil, fmt.Errorf("read the hashes of the files ng shipped in %s: %w", folder, err)
	}
	hashes := map[string][]string{}
	for line := range strings.Lines(string(list)) {
		hash, name, found := strings.Cut(strings.TrimSpace(line), "  ")
		if !found {
			return nil, fmt.Errorf("the hashes of the files ng shipped in %s: a line is not a hash, two spaces and a name", folder)
		}
		hashes[name] = append(hashes[name], hash)
	}
	return hashes, nil
}

func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
