package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

func writeTrackerFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, ng.TrackersDir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, content)
	return path
}

func TestTrackerFiles_ReadsEachFileWithItsPrefix(t *testing.T) {
	dir := t.TempDir()
	settings := "prefix = \"api\"\nowner = \"northgain\"\n[project]\nnumber = 3\n"
	path := writeTrackerFile(t, dir, "github-projects/api.toml", settings)
	writeTrackerFile(t, dir, "github-projects/ng-tracker", "#!/bin/sh\n")
	writeTrackerFile(t, dir, "github-projects/notes.md", "notes\n")
	writeTrackerFile(t, dir, "github-projects/web_1.toml", "prefix = \"web\"\n")
	writeTrackerFile(t, dir, "Linear/web.toml", "prefix = \"web\"\n")

	got, err := New(dir, nil).TrackerFiles(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	want := []ng.TrackerFile{{
		Tracker: "github-projects", Path: path, Level: ng.TrackerOnMac, Prefix: "api", Settings: []byte(settings),
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("TrackerFiles = %+v, want %+v", got, want)
	}
}

func TestTrackerFiles_FollowsALinkedTrackerFolder(t *testing.T) {
	dir, dotfiles := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(dotfiles, "web.toml"), "prefix = \"web\"\n")
	if err := os.MkdirAll(filepath.Join(dir, ng.TrackersDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotfiles, filepath.Join(dir, ng.TrackersDir, "linear")); err != nil {
		t.Fatal(err)
	}

	got, err := New(dir, nil).TrackerFiles(t.Context())

	if err != nil || len(got) != 1 || got[0].Tracker != "linear" || got[0].Prefix != "web" {
		t.Errorf("TrackerFiles = %+v, %v, want the linked folder's web.toml", got, err)
	}
}

func TestTrackerFiles_NoTrackersFolderIsNoFiles(t *testing.T) {
	got, err := New(t.TempDir(), nil).TrackerFiles(t.Context())
	if err != nil || got != nil {
		t.Errorf("TrackerFiles = %+v, %v, want none", got, err)
	}
}

func TestRepoTrackerFiles_ReadsEachPrefix(t *testing.T) {
	repo, err := ng.ParseRepo("https://github.com/northgain/cli")
	if err != nil {
		t.Fatal(err)
	}
	files := []ng.RepoFile{
		{Path: ".ng/trackers/linear/web.toml", Data: []byte("prefix = \"web\"\nteam = \"WEB\"\n")},
		{Path: "README.md", Data: []byte("# cli\n")},
	}

	got, err := Files{}.RepoTrackerFiles(repo, files)
	if err != nil {
		t.Fatal(err)
	}

	want := []ng.TrackerFile{{
		Tracker: "linear", Repo: repo, Path: ".ng/trackers/linear/web.toml", Level: ng.TrackerInRoot, Prefix: "web", Settings: files[0].Data,
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("RepoTrackerFiles = %+v, want %+v", got, want)
	}
}

func TestRepoTrackerFiles_RefusesAFileWithNoUsablePrefix(t *testing.T) {
	repo, err := ng.ParseRepo("https://github.com/northgain/cli")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		settings string
		want     string
	}{
		{name: "not TOML", settings: "prefix = \n", want: "github.com/northgain/cli/.ng/trackers/linear/web.toml: "},
		{name: "no prefix", settings: "team = \"WEB\"\n", want: "github.com/northgain/cli/.ng/trackers/linear/web.toml: has no prefix"},
		{name: "a prefix that is not text", settings: "prefix = 3\n", want: "github.com/northgain/cli/.ng/trackers/linear/web.toml: "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := []ng.RepoFile{{Path: ".ng/trackers/linear/web.toml", Data: []byte(tt.settings)}}

			_, err := Files{}.RepoTrackerFiles(repo, files)

			if err == nil || !strings.HasPrefix(err.Error(), tt.want) {
				t.Errorf("RepoTrackerFiles = %v, want an error starting %q", err, tt.want)
			}
		})
	}
}

func TestTrackerFiles_StopsAtAFileWithNoUsablePrefix(t *testing.T) {
	dir := t.TempDir()
	path := writeTrackerFile(t, dir, "linear/web.toml", "team = \"WEB\"\n")

	_, err := New(dir, nil).TrackerFiles(t.Context())

	if err == nil || err.Error() != path+": has no prefix" {
		t.Errorf("TrackerFiles = %v, want %s has no prefix", err, path)
	}
}

func TestRepoTrackerFiles_ALargeFileIsRefusedBeforeItIsDecoded(t *testing.T) {
	repo := ngtest.Repo("git@github.com:northgain/monorepo.git")
	large := ng.RepoFile{Path: ".ng/trackers/fake/api.toml", Data: []byte("prefix = \"api\"\n#" + strings.Repeat("a", ng.MostRepoTOML))}

	_, err := New(t.TempDir(), nil).RepoTrackerFiles(repo, []ng.RepoFile{large})

	if err == nil || err.Error() != "github.com/northgain/monorepo/.ng/trackers/fake/api.toml: larger than 4096 bytes" {
		t.Errorf("RepoTrackerFiles() = %v, want it refused for its size", err)
	}
}
