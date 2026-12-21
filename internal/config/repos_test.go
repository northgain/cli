package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestFind_ReadsEachListedRepoOnce(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "config.toml"),
		"[[repos]]\nurl = \"git@github.com:northgain/cli.git\"\n\n[[repos]]\nurl = \"https://github.com/northgain/monorepo\"\n"+
			"\n[[repos]]\nurl = \"https://github.com/NorthGain/CLI\"\n")

	got, err := New(dir, nil).Find(t.Context())

	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	want := []ng.Repo{
		{URL: "git@github.com:northgain/cli.git", Name: "github.com/northgain/cli", Site: "https://github.com"},
		{URL: "https://github.com/northgain/monorepo", Name: "github.com/northgain/monorepo", Site: "https://github.com"},
	}
	if !reflect.DeepEqual(got.Repos, want) {
		t.Errorf("repos = %+v, want %+v", got.Repos, want)
	}
}

func TestFind_RefusesARepoItCannotUse(t *testing.T) {
	tests := []struct {
		name     string
		settings string
		want     []string
	}{
		{name: "a key ng does not know", settings: "[[repos]]\nurl = \"https://github.com/northgain/cli\"\nname = \"cli\"\n", want: []string{"ng does not know the key", "repos.name"}},
		{name: "a url that is not a repo's address", settings: "[[repos]]\nurl = \"/srv/git/cli.git\"\n", want: []string{"[repos] url must be an https or ssh address"}},
		{name: "a url holding a token is not repeated", settings: "[[repos]]\nurl = \"https://ghp_abc123@github.com/northgain/cli\"\n", want: []string{"[repos] url must not hold a password or token"}},
		{name: "a list where tables belong", settings: "repos = [\"https://github.com/northgain/cli\"]\n", want: []string{"repos"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "config.toml"), tt.settings)

			_, err := New(dir, nil).Find(t.Context())

			if err == nil {
				t.Fatal("Find returned no error")
			}
			if strings.Contains(err.Error(), "ghp_abc123") {
				t.Errorf("error = %q, want it not to repeat the token", err)
			}
			for _, want := range append(tt.want, filepath.Join(dir, "config.toml")) {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want it to name %q", err, want)
				}
			}
		})
	}
}

func TestAddRepo_AddsOneTableAtTheEnd(t *testing.T) {
	const table = "\n[[repos]]\nurl = \"git@github.com:northgain/cli.git\"\n"
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{name: "the default file gets the table after its last line", content: string(defaultSettings), want: string(defaultSettings) + table},
		{name: "a file with no line end at its end gets one first", content: "# mine", want: "# mine\n" + table},
		{
			name:    "a repo already listed keeps its table, and the new one comes after it",
			content: "[[repos]]\nurl = \"https://github.com/northgain/monorepo\"\n",
			want:    "[[repos]]\nurl = \"https://github.com/northgain/monorepo\"\n" + table,
		},
		{
			name:    "the same repo listed by another address is not changed",
			content: "[[repos]]\nurl = \"https://github.com/northgain/cli\"\n",
			want:    "[[repos]]\nurl = \"https://github.com/northgain/cli\"\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			writeFile(t, path, tt.content)

			if err := New(dir, shippedHarnesses(t)).AddRepo(t.Context(), "git@github.com:northgain/cli.git"); err != nil {
				t.Fatalf("AddRepo: %v", err)
			}

			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("file = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAddRepo_RefusesAndChangesNothing(t *testing.T) {
	tests := []struct {
		name    string
		content string
		url     string
		wantErr string
	}{
		{name: "an address holding a token, which is not repeated", content: "", url: "https://ghp_abc123@github.com/northgain/cli", wantErr: "must not hold a password or token"},
		{name: "a file that is not TOML", content: "[agents\n", url: "https://github.com/northgain/cli", wantErr: "config.toml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			writeFile(t, path, tt.content)

			err := New(dir, shippedHarnesses(t)).AddRepo(t.Context(), tt.url)

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("AddRepo = %v, want an error naming %q", err, tt.wantErr)
			}
			if strings.Contains(err.Error(), "ghp_abc123") {
				t.Errorf("error = %q, want it not to repeat the token", err)
			}
			if got, _ := os.ReadFile(path); string(got) != tt.content { //nolint:errcheck // a missing file reads as empty, and differs
				t.Errorf("file = %q, want it unchanged", got)
			}
		})
	}
}
