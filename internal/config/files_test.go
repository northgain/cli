package config

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestFind(t *testing.T) {
	t.Run("no file is reported as not there, with its path", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "ng")

		got, err := New(dir).Find(t.Context())

		if err != nil {
			t.Fatalf("Find: %v", err)
		}
		if want := (ng.ConfigFile{Path: filepath.Join(dir, "config.toml")}); !reflect.DeepEqual(got, want) {
			t.Errorf("found %+v, want %+v", got, want)
		}
	})

	t.Run("a file is reported as there", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "config.toml"), "# mine\n")

		got, err := New(dir).Find(t.Context())

		if err != nil {
			t.Fatalf("Find: %v", err)
		}
		// The shipped default adds no harness, and a file that leaves the key out keeps it.
		if want := (ng.ConfigFile{Path: filepath.Join(dir, "config.toml"), Exists: true, Harnesses: []string{}}); !reflect.DeepEqual(got, want) {
			t.Errorf("found %+v, want %+v", got, want)
		}
	})

	t.Run("a link to a real file is reported as there", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(t.TempDir(), "dotfiles.toml")
		writeFile(t, target, "# mine\n")
		if err := os.Symlink(target, filepath.Join(dir, "config.toml")); err != nil {
			t.Fatal(err)
		}

		got, err := New(dir).Find(t.Context())

		if err != nil {
			t.Fatalf("Find: %v", err)
		}
		if !got.Exists {
			t.Error("the linked file was reported as not there")
		}
	})

	t.Run("a link to nothing is an error", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Symlink(filepath.Join(dir, "gone.toml"), filepath.Join(dir, "config.toml")); err != nil {
			t.Fatal(err)
		}

		got, err := New(dir).Find(t.Context())

		if err == nil {
			t.Error("Find returned no error")
		}
		if want := filepath.Join(dir, "config.toml"); got.Path != want || got.Exists {
			t.Errorf("found %+v, want the path %s and not there", got, want)
		}
	})

	t.Run("a directory in the file's place is an error", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "config.toml"), 0o700); err != nil {
			t.Fatal(err)
		}

		_, err := New(dir).Find(t.Context())

		if err == nil {
			t.Error("Find returned no error")
		}
	})
}

func TestFind_ReadsTheFileStrictly(t *testing.T) {
	tests := []struct {
		name    string
		content string
		// wantErr is a part of the error the user needs to find the mistake; empty means the file is accepted.
		wantErr string
	}{
		{name: "an empty file is accepted", content: ""},
		{name: "the default file is accepted", content: string(defaultSettings)},
		{name: "the harnesses key is accepted", content: "# mine\nharnesses = [\"some-harness\"]\n"},
		{name: "text that is not TOML is refused with its line", content: "# mine\nharnesses = \n", wantErr: "line 2"},
		{name: "a key ng does not know is refused by name", content: "harnes = [\"some-harness\"]\n", wantErr: "ng does not know the key harnes"},
		{name: "a key ng does not know inside a table is refused by its full name", content: "[models]\ndefault = \"x\"\n", wantErr: "models.default"},
		{name: "every key ng does not know is named", content: "one = 1\ntwo = 2\n", wantErr: "one, two"},
		{name: "a known key in another letter case is refused", content: "Harnesses = [\"some-harness\"]\n", wantErr: "ng does not know the key Harnesses"},
		{name: "a known key of the wrong type is refused", content: "harnesses = 3\n", wantErr: "harnesses"},
		{name: "a key of a table ng knows is accepted", content: "[brain]\nfetch_minutes = 10\n"},
		{name: "a key ng does not know inside a table it knows is refused", content: "[brain]\nfetch = 10\n", wantErr: "ng does not know the key brain.fetch"},
		{name: "a value that breaks a rule is refused with its key", content: "[brain]\nfade_min_days = 900\n", wantErr: "fade_min_days (900) must not be greater than fade_max_days (730)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			writeFile(t, path, tt.content)

			got, err := New(dir).Find(t.Context())

			if got.Path != path || !got.Exists {
				t.Errorf("found %+v, want the path %s and there", got, path)
			}
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("Find: %v, want the file accepted", err)
			case tt.wantErr != "" && err == nil:
				t.Errorf("Find accepted the file, want an error holding %q", tt.wantErr)
			case tt.wantErr != "" && (!strings.Contains(err.Error(), tt.wantErr) || !strings.Contains(err.Error(), path)):
				t.Errorf("error = %q, want it to hold %q and the path", err, tt.wantErr)
			}
			if left, readErr := os.ReadFile(path); readErr != nil || string(left) != tt.content {
				t.Errorf("the file now holds %q (%v), want it left as it was", left, readErr)
			}
		})
	}
}

func TestFiles_WithNoHomeDirectoryFailInsteadOfWritingSomewhereElse(t *testing.T) {
	files := New("")

	if _, err := files.Find(t.Context()); err == nil {
		t.Error("Find returned no error")
	}
	if _, err := files.WriteDefault(t.Context()); err == nil {
		t.Error("WriteDefault returned no error")
	}
}

func TestWriteDefault_WritesAPrivateFileInAPrivateDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ng")

	written, err := New(dir).WriteDefault(t.Context())

	if err != nil {
		t.Fatalf("WriteDefault: %v", err)
	}
	if !written {
		t.Error("WriteDefault reported it wrote nothing")
	}
	path := filepath.Join(dir, "config.toml")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, defaultSettings) {
		t.Errorf("wrote %q, want the default %q", got, defaultSettings)
	}
	assertMode(t, path, 0o600)
	assertMode(t, dir, 0o700)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("the directory holds %d entries, want only config.toml", len(entries))
	}
}

func TestWriteDefault_NeverOverwritesAFileThatIsThere(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	writeFile(t, path, "mine")

	written, err := New(dir).WriteDefault(t.Context())

	if err != nil {
		t.Fatalf("WriteDefault: %v", err)
	}
	if written {
		t.Error("WriteDefault reported a write over a file that was there")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "mine" {
		t.Errorf("the file now holds %q, want it left as %q", got, "mine")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s has mode %o, want %o", path, got, want)
	}
}
