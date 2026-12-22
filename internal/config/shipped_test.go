package config

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/northgain/cli/internal/ng"
)

// A file on a user's Mac is updated only when its hash is in the list, so the list must hold every text ng ever shipped.
func TestShipped_EveryFileHasItsHashListed(t *testing.T) {
	files := New(t.TempDir(), nil)
	for _, shipped := range []Shipped{files.Kinds(), files.Trackers()} {
		names, err := shipped.names()
		if err != nil {
			t.Fatal(err)
		}
		listed, err := shipped.hashes()
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			current, err := shippedTree.ReadFile(shipped.folder + "/" + name)
			if err != nil {
				t.Fatal(err)
			}
			if hash := hashOf(current); !slices.Contains(listed[name], hash) {
				t.Errorf("%s/%s changed: add the line %q to %s/%s, and never take a line out of it", shipped.folder, name, hash+"  "+name, shipped.folder, shippedHashesName)
			}
		}
	}
}

func TestShippedTrackers_EachIsAFolderNamedAsATrackerWithItsScript(t *testing.T) {
	names, err := New(t.TempDir(), nil).Trackers().names()
	if err != nil {
		t.Fatal(err)
	}
	files := make([]ng.ShippedFile, 0, len(names))
	for _, name := range names {
		files = append(files, ng.ShippedFile{Name: name})
	}

	seeds := ng.TrackerSeeds(files)

	if len(seeds) == 0 {
		t.Fatal("ng ships no tracker")
	}
	for _, seed := range seeds {
		hasScript := slices.ContainsFunc(seed.Files, func(file ng.ShippedFile) bool { return file.Name == seed.Name+"/"+ng.TrackerScript })
		if !ng.IsTrackerName(seed.Name) || !hasScript {
			t.Errorf("tracker %q: a tracker's folder must be a tracker's name and hold %s", seed.Name, ng.TrackerScript)
		}
	}
}

// twoTrackers is an ng that ships two trackers, alpha with a script and a readme, and beta with a script.
func twoTrackers(dir string) Shipped {
	hashes := hashOf([]byte("#!/bin/sh\n")) + "  alpha/ng-tracker\n" +
		hashOf([]byte("Alpha.\n")) + "  alpha/README.md\n" +
		hashOf([]byte("#!/bin/sh\n")) + "  beta/ng-tracker\n"
	return Files{dir: dir, ships: fstest.MapFS{
		"trackers/alpha/README.md":  {Data: []byte("Alpha.\n")},
		"trackers/alpha/ng-tracker": {Data: []byte("#!/bin/sh\n")},
		"trackers/beta/ng-tracker":  {Data: []byte("#!/bin/sh\n")},
		"trackers/shipped.sha256":   {Data: []byte(hashes)},
	}}.Trackers()
}

func TestTrackersFind_SaysHowEachFileStands(t *testing.T) {
	dir := t.TempDir()
	writeTrackerFile(t, dir, "alpha/ng-tracker", "#!/bin/sh\n")
	writeTrackerFile(t, dir, "beta/ng-tracker", "#!/bin/sh\necho mine\n")

	got, err := twoTrackers(dir).Find(t.Context())

	if err != nil {
		t.Fatal(err)
	}
	trackers := filepath.Join(dir, ng.TrackersDir)
	want := []ng.ShippedFile{
		{Name: "alpha/README.md", Path: filepath.Join(trackers, "alpha", "README.md")},
		{Name: "alpha/ng-tracker", Path: filepath.Join(trackers, "alpha", "ng-tracker"), State: ng.ShippedCurrent},
		{Name: "beta/ng-tracker", Path: filepath.Join(trackers, "beta", "ng-tracker"), State: ng.ShippedEdited},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Find = %+v, want %+v", got, want)
	}
}

func TestTrackersWrite_MakesOnlyTheScriptRunnable(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ng")
	trackers := twoTrackers(dir)

	for _, name := range []string{"alpha/ng-tracker", "alpha/README.md"} {
		if written, err := trackers.Apply(t.Context(), name); err != nil || !written {
			t.Fatalf("Write(%s) = %t, %v, want it written", name, written, err)
		}
	}

	folder := filepath.Join(dir, ng.TrackersDir, "alpha")
	assertMode(t, filepath.Join(folder, ng.TrackerScript), 0o700)
	assertMode(t, filepath.Join(folder, "README.md"), 0o600)
	assertMode(t, folder, 0o700)
}

const (
	oldText     = "Do the work.\n"
	currentText = "Do the work, and test it.\n"
)

// shippedTwice is an ng that ships a tracker named helper, whose readme it shipped once before with other text.
func shippedTwice(dir string) Shipped {
	hashes := hashOf([]byte(oldText)) + "  helper/README.md\n" +
		hashOf([]byte(currentText)) + "  helper/README.md\n" +
		hashOf([]byte("#!/bin/sh\n")) + "  helper/ng-tracker\n"
	return Files{dir: dir, ships: fstest.MapFS{
		"trackers/helper/ng-tracker": {Data: []byte("#!/bin/sh\n")},
		"trackers/helper/README.md":  {Data: []byte(currentText)},
		"trackers/shipped.sha256":    {Data: []byte(hashes)},
	}}.Trackers()
}

func TestShippedFind_ComparesEachFileToTheOneNgShips(t *testing.T) {
	tests := []struct {
		name string
		// text is what the file on this Mac holds, and is not written when it is empty.
		text string
		want ng.ShippedState
	}{
		{name: "a file that is not there is missing", want: ng.ShippedMissing},
		{name: "the text ng ships is current", text: currentText, want: ng.ShippedCurrent},
		{name: "text an older ng shipped is outdated", text: oldText, want: ng.ShippedOutdated},
		{name: "any other text is the user's", text: "Do my work.\n", want: ng.ShippedEdited},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.text != "" {
				writeTrackerFile(t, dir, "helper/README.md", tt.text)
			}

			got, err := shippedTwice(dir).Find(t.Context())

			if err != nil {
				t.Fatalf("Find: %v", err)
			}
			want := []ng.ShippedFile{
				{Name: "helper/README.md", Path: filepath.Join(dir, ng.TrackersDir, "helper", "README.md"), State: tt.want},
				{Name: "helper/ng-tracker", Path: filepath.Join(dir, ng.TrackersDir, "helper", "ng-tracker")},
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("files = %+v, want %+v", got, want)
			}
		})
	}
}

func TestShippedFind_ADirectoryInAFilesPlaceIsItsProblem(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ng.TrackersDir, "helper", "README.md"), 0o700); err != nil {
		t.Fatal(err)
	}

	found, err := shippedTwice(dir).Find(t.Context())

	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if found[0].Problem == "" {
		t.Errorf("the file has no problem, want one: %+v", found[0])
	}
}

func TestShippedApply_WritesAMissingFilePrivately(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ng")
	files := shippedTwice(dir)

	written, err := files.Apply(t.Context(), "helper/README.md")

	if err != nil || !written {
		t.Fatalf("Apply = %t, %v, want the file written", written, err)
	}
	path := filepath.Join(dir, ng.TrackersDir, "helper", "README.md")
	if got := readFile(t, path); got != currentText {
		t.Errorf("wrote %q, want %q", got, currentText)
	}
	assertMode(t, path, 0o600)
	assertMode(t, filepath.Dir(path), 0o700)
	assertMode(t, filepath.Join(dir, ng.TrackersDir), 0o700)
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Errorf("the directory holds %d entries (%v), want only README.md", len(entries), err)
	}
}

func TestShippedApply_ReplacesOnlyAFileTheUserNeverEdited(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		wantWritten bool
		want        string
	}{
		{name: "text an older ng shipped is replaced", content: oldText, wantWritten: true, want: currentText},
		{name: "an edited file is never overwritten", content: "Do my work.\n", want: "Do my work.\n"},
		{name: "the current text is left alone", content: currentText, want: currentText},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := writeTrackerFile(t, dir, "helper/README.md", tt.content)
			if err := os.Chmod(path, 0o640); err != nil {
				t.Fatal(err)
			}
			files := shippedTwice(dir)

			written, err := files.Apply(t.Context(), "helper/README.md")

			if err != nil || written != tt.wantWritten {
				t.Errorf("Apply = %t, %v, want %t and no error", written, err, tt.wantWritten)
			}
			if got := readFile(t, path); got != tt.want {
				t.Errorf("the file holds %q, want %q", got, tt.want)
			}
			assertMode(t, path, 0o640)
			if again, err := files.Apply(t.Context(), "helper/README.md"); err != nil || again {
				t.Errorf("a second Apply = %t, %v, want nothing written", again, err)
			}
		})
	}
}

func TestShippedApply_AFileNgDoesNotShipIsAnError(t *testing.T) {
	dir := t.TempDir()

	_, err := shippedTwice(dir).Apply(t.Context(), "../config.toml")

	if err == nil {
		t.Error("Apply returned no error")
	}
	if entries, readErr := os.ReadDir(dir); readErr != nil || len(entries) != 0 {
		t.Errorf("the directory holds %d entries (%v), want nothing written", len(entries), readErr)
	}
}
