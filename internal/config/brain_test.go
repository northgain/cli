package config

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

const home = "/home/dev"

func defaultBrain() Brain {
	return Brain{
		Repo:         "https://github.com/northgain/brain.git",
		Dir:          "/home/dev/.local/share/ng/brain",
		FetchMinutes: 5,
		Fade:         ng.DefaultFade(),
	}
}

func TestBrain(t *testing.T) {
	tests := []struct {
		name     string
		settings string
		noFile   bool
		want     func(*Brain)
	}{
		{name: "no file is the defaults", noFile: true},
		{name: "a file with no brain table is the defaults", settings: "# ng settings.\n"},
		{name: "an empty brain table is the defaults", settings: "[brain]\n"},
		{
			name:     "a missing fade value keeps its default",
			settings: "[brain]\nfade_max_days = 365\n",
			want:     func(b *Brain) { b.Fade.MaxDays = 365 },
		},
		{
			name: "every key is read",
			settings: "[brain]\nrepo = \"git@example.test:team/brain.git\"\ndir = \"/srv/brain\"\n" +
				"fetch_minutes = 30\nfade_min_days = 10\nfade_max_days = 20\n",
			want: func(b *Brain) {
				*b = Brain{Repo: "git@example.test:team/brain.git", Dir: "/srv/brain", FetchMinutes: 30, Fade: ng.Fade{MinDays: 10, MaxDays: 20}}
			},
		},
		{
			name:     "a repo on this Mac is an absolute path",
			settings: "[brain]\nrepo = \"/srv/git/brain.git\"\n",
			want:     func(b *Brain) { b.Repo = "/srv/git/brain.git" },
		},
		{
			name:     "a repo over ssh may name its user",
			settings: "[brain]\nrepo = \"ssh://git@example.test/team/brain.git\"\n",
			want:     func(b *Brain) { b.Repo = "ssh://git@example.test/team/brain.git" },
		},
		{
			name:     "a dir under ~ is under the home directory",
			settings: "[brain]\ndir = \"~/brains/shared\"\n",
			want:     func(b *Brain) { b.Dir = "/home/dev/brains/shared" },
		},
		{
			name:     "comments, blank lines and spacing are skipped",
			settings: "# top\n\n [ brain ] # the brain\n  dir='/srv/brain'   # where\nfetch_minutes=7#often\n",
			want:     func(b *Brain) { b.Dir, b.FetchMinutes = "/srv/brain", 7 },
		},
		{
			name:     "a key outside the brain table leaves the brain alone",
			settings: "harness = \"some-harness\"\n\n[brain]\nfetch_minutes = 9\n",
			want:     func(b *Brain) { b.FetchMinutes = 9 },
		},
		{
			name:     "a # inside a string is part of the value",
			settings: "[brain]\ndir = \"/srv/#brain\"\n",
			want:     func(b *Brain) { b.Dir = "/srv/#brain" },
		},
		{
			name:     "a fade of one length is allowed",
			settings: "[brain]\nfade_min_days = 30\nfade_max_days = 30\n",
			want:     func(b *Brain) { b.Fade = ng.Fade{MinDays: 30, MaxDays: 30} },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if !tt.noFile {
				writeFile(t, filepath.Join(dir, "config.toml"), tt.settings)
			}
			want := defaultBrain()
			if tt.want != nil {
				tt.want(&want)
			}

			got, err := New(dir).Brain(t.Context(), home)

			if err != nil {
				t.Fatalf("Brain: %v", err)
			}
			if got != want {
				t.Errorf("brain = %+v, want %+v", got, want)
			}
		})
	}
}

func TestBrain_RefusesSettingsItCannotUse(t *testing.T) {
	tests := []struct {
		name     string
		settings string
		home     string
		want     []string
	}{
		{name: "a shortest fade longer than the longest", settings: "[brain]\nfade_min_days = 800\n", home: home, want: []string{"fade_min_days", "fade_max_days", "800", "730"}},
		{name: "a negative shortest fade", settings: "[brain]\nfade_min_days = -1\n", home: home, want: []string{"fade_min_days", "fade_max_days", "-1"}},
		{name: "a negative longest fade", settings: "[brain]\nfade_max_days = -2\n", home: home, want: []string{"fade_min_days", "fade_max_days", "-2"}},
		{name: "a fetch more often than every minute", settings: "[brain]\nfetch_minutes = 0\n", home: home, want: []string{"fetch_minutes"}},
		{name: "an empty repo", settings: "[brain]\nrepo = \"\"\n", home: home, want: []string{"repo"}},
		{name: "a repo that reads as an option", settings: "[brain]\nrepo = \"--upload-pack=evil\"\n", home: home, want: []string{"repo"}},
		{name: "a repo address that holds a password", settings: "[brain]\nrepo = \"https://dev:hunter2@example.test/brain.git\"\n", home: home, want: []string{"repo", "password"}},
		{name: "a repo address that holds a token", settings: "[brain]\nrepo = \"https://ghp_abc123@example.test/brain.git\"\n", home: home, want: []string{"repo", "password"}},
		{name: "a repo address with a password no URL parser accepts", settings: "[brain]\nrepo = \"https://dev:hunter2^@example.test/brain.git\"\n", home: home, want: []string{"repo", "password"}},
		{name: "a relative repo path", settings: "[brain]\nrepo = \"../brain.git\"\n", home: home, want: []string{"repo", "../brain.git"}},
		{name: "a relative dir", settings: "[brain]\ndir = \"brain\"\n", home: home, want: []string{"dir", "brain"}},
		{name: "a dir under ~ when the home directory is not known", settings: "[brain]\n", home: "", want: []string{"dir", "home"}},
		{name: "a key ng does not know", settings: "[brain]\nfetch_minuets = 5\n", home: home, want: []string{"ng does not know the key", "brain.fetch_minuets"}},
		{name: "a key set twice", settings: "[brain]\ndir = \"/a\"\ndir = \"/b\"\n", home: home, want: []string{"line 3", "dir"}},
		{name: "a key in another table ng does not know", settings: "[hub]\nrepo = 5\n", home: home, want: []string{"ng does not know the key", "hub.repo"}},
		{name: "a brain key in another letter case", settings: "[brain]\nRepo = \"/srv/brain.git\"\n", home: home, want: []string{"ng does not know the key", "brain.Repo"}},
		{name: "text where a number belongs", settings: "[brain]\nfetch_minutes = \"5\"\n", home: home, want: []string{"line 2", "fetch_minutes"}},
		{name: "a number where text belongs", settings: "[brain]\ndir = 5\n", home: home, want: []string{"line 2", "dir"}},
		{name: "a string that never ends", settings: "[brain]\ndir = \"/srv\n", home: home, want: []string{"line 2"}},
		{name: "text after a value", settings: "[brain]\ndir = \"/srv\" brain\n", home: home, want: []string{"line 2"}},
		{name: "a line that sets nothing", settings: "[brain]\ndir\n", home: home, want: []string{"line 2"}},
		{name: "a table name that never ends", settings: "[brain\ndir = \"/srv\"\n", home: home, want: []string{"table name"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "config.toml"), tt.settings)

			_, err := New(dir).Brain(t.Context(), tt.home)

			if err == nil {
				t.Fatal("Brain returned no error")
			}
			for _, secret := range []string{"hunter2", "ghp_abc123"} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("error = %q, want it not to repeat %q", err, secret)
				}
			}
			for _, want := range append(tt.want, filepath.Join(dir, "config.toml")) {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want it to name %q", err, want)
				}
			}
		})
	}
}

func TestBrain_WithNoConfigDirectoryIsTheDefaults(t *testing.T) {
	got, err := New("").Brain(t.Context(), home)

	if err != nil {
		t.Fatalf("Brain: %v", err)
	}
	if want := defaultBrain(); got != want {
		t.Errorf("brain = %+v, want %+v", got, want)
	}
}
