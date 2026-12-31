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

func TestService_ReadsServiceTOMLStrictly(t *testing.T) {
	repo := ngtest.Repo("git@github.com:northgain/monorepo.git")
	const path = "apps/api/.ng/services/postgres-18/service.toml"
	const source = "github.com/northgain/monorepo/" + path
	tests := []struct {
		name    string
		path    string
		text    string
		want    ng.Service
		wantErr string
	}{
		{
			name: "an image and its ports, named by its folder",
			path: path,
			text: "image = \"postgres:18-alpine\"\nports = [5432]\n",
			want: ng.Service{Name: "postgres-18", Image: "postgres:18-alpine", Ports: []int{5432}},
		},
		{
			name:    "a key ng does not know",
			path:    path,
			text:    "image = \"postgres:18-alpine\"\nports = [5432]\nvolume = \"/data\"\n",
			wantErr: source + ": ng does not know the key volume",
		},
		{
			name:    "a port that is not a number",
			path:    path,
			text:    "image = \"postgres:18-alpine\"\nports = [\"5432\"]\n",
			wantErr: source + ": toml: ",
		},
		{
			name:    "a service ng cannot use",
			path:    path,
			text:    "image = \"postgres:18-alpine\"\n",
			wantErr: source + ": has no ports",
		},
		{
			name:    "a file that is not a service's",
			path:    "apps/api/.ng/services/postgres-18/ng-service",
			text:    "image = \"postgres:18-alpine\"\nports = [5432]\n",
			wantErr: "github.com/northgain/monorepo/apps/api/.ng/services/postgres-18/ng-service: is not a service's service.toml",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := New(t.TempDir(), nil).Service(repo, ng.RepoFile{Path: tt.path, Data: []byte(tt.text)})

			if tt.wantErr != "" {
				if err == nil || !strings.HasPrefix(err.Error(), tt.wantErr) {
					t.Fatalf("Service() error = %v, want it to start %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Service() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Service() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func writeService(t *testing.T, dir, folder, toml, script string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(folder))
	if err := os.MkdirAll(full, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(full, "service.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	if script != "" {
		if err := os.WriteFile(filepath.Join(full, "ng-service"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

const postgresTOML = "image = \"postgres:18-alpine\"\nports = [5432]\n"

func TestServiceCopies_ReadsTheNamedServiceHereAndBelowAndNamesTheRest(t *testing.T) {
	dir := t.TempDir()
	writeService(t, dir, ".ng/services/postgres-18", postgresTOML, "#!/bin/sh\n")
	writeService(t, dir, "apps/api/.ng/services/postgres-18", postgresTOML, "#!/bin/sh\necho\n")
	writeService(t, dir, "apps/api/.ng/services/redis-8", "not toml", "")
	writeService(t, dir, "apps/api/.ng/services/Bad", "not toml", "")
	writeService(t, dir, "node_modules/x/.ng/services/postgres-18", "not toml", "")
	writeService(t, dir, ".git/.ng/services/postgres-18", "not toml", "")

	got, names, err := New(t.TempDir(), nil).ServiceCopies(t.Context(), dir, "postgres-18")

	postgres := ng.Service{Name: "postgres-18", Image: "postgres:18-alpine", Ports: []int{5432}}
	want := []ng.ServiceCopy{
		{Where: ".ng/services/postgres-18", Service: postgres, Script: []byte("#!/bin/sh\n")},
		{Where: "apps/api/.ng/services/postgres-18", Service: postgres, Script: []byte("#!/bin/sh\necho\n")},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ServiceCopies() = %+v, %v\nwant %+v", got, err, want)
	}
	if wantNames := []string{"postgres-18", "redis-8"}; !reflect.DeepEqual(names, wantNames) {
		t.Errorf("names = %q, want %q: a broken folder of another service is named, never read", names, wantNames)
	}
}

func TestServiceCopies_ShowsAPathWithoutItsControlCharacters(t *testing.T) {
	dir := t.TempDir()
	writeService(t, dir, "apps/\x1b]52;c;x\a/.ng/services/postgres-18", "not toml", "#!/bin/sh\n")

	_, _, err := New(t.TempDir(), nil).ServiceCopies(t.Context(), dir, "postgres-18")

	if err == nil || strings.ContainsAny(err.Error(), "\x1b\a") {
		t.Errorf("ServiceCopies() error = %q, want one with no control characters", err)
	}
}

func TestServiceCopies_RefusesWhatItCannotRead(t *testing.T) {
	tests := []struct {
		name       string
		toml       string
		script     string
		scriptLink bool
		wantErr    string
	}{
		{name: "a folder with no ng-service", toml: postgresTOML, wantErr: "ng-service"},
		{name: "an ng-service that is a link", toml: postgresTOML, scriptLink: true, wantErr: "which ng does not follow"},
		{name: "an ng-service too large to be one", toml: postgresTOML, script: strings.Repeat("#", mostScript+1), wantErr: "larger than"},
		{name: "a service.toml ng cannot use", toml: "image = \"postgres:18\"\n", script: "#!/bin/sh\n", wantErr: ".ng/services/postgres-18/service.toml: has no ports"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeService(t, dir, ".ng/services/postgres-18", tt.toml, tt.script)
			if tt.scriptLink {
				if err := os.Symlink("/etc/passwd", filepath.Join(dir, ".ng/services/postgres-18/ng-service")); err != nil {
					t.Fatal(err)
				}
			}

			_, _, err := New(t.TempDir(), nil).ServiceCopies(t.Context(), dir, "postgres-18")

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("ServiceCopies() error = %v, want it to hold %q", err, tt.wantErr)
			}
		})
	}
}

func TestServiceCopies_SkipsAFolderItCannotReadUnlessItIsTheServices(t *testing.T) {
	tests := []struct {
		name     string
		locked   string
		wantErr  bool
		wantRead int
	}{
		{name: "another folder", locked: "apps/web/cache", wantRead: 1},
		{name: "the service's own folder", locked: "apps/api/.ng/services/postgres-18", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeService(t, dir, "apps/api/.ng/services/postgres-18", postgresTOML, "#!/bin/sh\n")
			locked := filepath.Join(dir, tt.locked)
			if err := os.MkdirAll(locked, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(locked, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:errcheck // only lets TempDir remove it

			copies, _, err := New(t.TempDir(), nil).ServiceCopies(t.Context(), dir, "postgres-18")

			if (err != nil) != tt.wantErr || len(copies) != tt.wantRead {
				t.Errorf("ServiceCopies() = %d copies, %v; want %d, an error %t", len(copies), err, tt.wantRead, tt.wantErr)
			}
		})
	}
}
