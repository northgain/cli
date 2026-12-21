package config

import (
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/northgain/cli/internal/ng"
)

// twoSeeds is an ng that ships two trackers, alpha with a script and a readme, and beta with a script.
func twoSeeds(dir string) Files {
	hashes := hashOf([]byte("#!/bin/sh\n")) + "  alpha/ng-tracker\n" +
		hashOf([]byte("Alpha.\n")) + "  alpha/README.md\n" +
		hashOf([]byte("#!/bin/sh\n")) + "  beta/ng-tracker\n"
	return Files{dir: dir, ships: fstest.MapFS{
		"trackers/alpha/README.md":  {Data: []byte("Alpha.\n")},
		"trackers/alpha/ng-tracker": {Data: []byte("#!/bin/sh\n")},
		"trackers/beta/ng-tracker":  {Data: []byte("#!/bin/sh\n")},
		"trackers/shipped.sha256":   {Data: []byte(hashes)},
	}}
}

func TestTrackerSeeds_GroupsEachTrackersFilesAndSaysHowEachStands(t *testing.T) {
	dir := t.TempDir()
	writeTrackerFile(t, dir, "alpha/ng-tracker", "#!/bin/sh\n")

	got, err := twoSeeds(dir).TrackerSeeds(t.Context())

	if err != nil {
		t.Fatal(err)
	}
	trackers := filepath.Join(dir, "trackers")
	want := []ng.TrackerSeed{
		{Name: "alpha", Files: []ng.ShippedFile{
			{Name: "alpha/README.md", Path: filepath.Join(trackers, "alpha", "README.md")},
			{Name: "alpha/ng-tracker", Path: filepath.Join(trackers, "alpha", "ng-tracker"), State: ng.ShippedCurrent},
		}},
		{Name: "beta", Files: []ng.ShippedFile{{Name: "beta/ng-tracker", Path: filepath.Join(trackers, "beta", "ng-tracker")}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("TrackerSeeds = %+v, want %+v", got, want)
	}
}

func TestWriteSeedFile_MakesOnlyTheScriptRunnable(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ng")
	files := twoSeeds(dir)

	for _, name := range []string{"alpha/ng-tracker", "alpha/README.md"} {
		if written, err := files.WriteSeedFile(t.Context(), name); err != nil || !written {
			t.Fatalf("WriteSeedFile(%s) = %t, %v, want it written", name, written, err)
		}
	}

	folder := filepath.Join(dir, "trackers", "alpha")
	assertMode(t, filepath.Join(folder, "ng-tracker"), 0o700)
	assertMode(t, filepath.Join(folder, "README.md"), 0o600)
	assertMode(t, folder, 0o700)
}

func TestShippedTrackers_GithubProjectsIsItsScript(t *testing.T) {
	seeds, err := New(t.TempDir(), nil).TrackerSeeds(t.Context())

	if err != nil {
		t.Fatal(err)
	}
	if len(seeds) != 1 || seeds[0].Name != "github-projects" || len(seeds[0].Files) != 1 || seeds[0].Files[0].Name != "github-projects/ng-tracker" {
		t.Errorf("ng ships %+v, want github-projects with its ng-tracker alone", seeds)
	}
}
