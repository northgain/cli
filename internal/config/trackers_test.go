package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func writeTrackerFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, "trackers", filepath.FromSlash(name))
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
		Tracker: "github-projects", Name: "api", Path: path, Level: ng.TrackerOnMac, Prefix: "api", Settings: []byte(settings),
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("TrackerFiles = %+v, want %+v", got, want)
	}
}

func TestTrackerFiles_NoTrackersFolderIsNoFiles(t *testing.T) {
	got, err := New(t.TempDir(), nil).TrackerFiles(t.Context())
	if err != nil || got != nil {
		t.Errorf("TrackerFiles = %+v, %v, want none", got, err)
	}
}

func TestTrackerPrefix_RefusesAFileWithNoUsablePrefix(t *testing.T) {
	tests := []struct {
		name     string
		settings string
		want     string
	}{
		{name: "not TOML", settings: "prefix = \n", want: "/m/api.toml: "},
		{name: "no prefix", settings: "owner = \"northgain\"\n", want: "/m/api.toml: has no prefix"},
		{name: "a prefix that is not text", settings: "prefix = 3\n", want: "/m/api.toml: "},
		{name: "a prefix a ticket cannot start with", settings: "prefix = \"my-app\"\n", want: `/m/api.toml: prefix "my-app" must be`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := ng.TrackerFile{Path: "/m/api.toml", Level: ng.TrackerOnMac, Settings: []byte(tt.settings)}

			_, err := Files{}.TrackerPrefix(file)

			if err == nil || !strings.HasPrefix(err.Error(), tt.want) {
				t.Errorf("TrackerPrefix = %v, want an error starting %q", err, tt.want)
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
