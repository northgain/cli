package config

import (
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
