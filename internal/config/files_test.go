package config

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestFind(t *testing.T) {
	t.Run("no file is reported as not there, with its path", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "ng")

		got, err := New(dir, nil).Find(t.Context())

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

		got, err := New(dir, nil).Find(t.Context())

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

		got, err := New(dir, nil).Find(t.Context())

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

		got, err := New(dir, nil).Find(t.Context())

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

		_, err := New(dir, nil).Find(t.Context())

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
		{name: "a default harness is accepted", content: "default_harness = \"one\"\n"},
		{name: "a default model of a harness ng has is accepted", content: "[harness.one]\ndefault_model = \"vendor/big-1.5[1m]\"\n"},
		{name: "an empty default model is accepted", content: "[harness.one]\ndefault_model = \"\"\n"},
		{
			name:    "settings for a harness ng does not have are refused with their line",
			content: "# mine\n[harness.one]\n[harness.nope]\ndefault_model = \"big\"\n",
			wantErr: `line 3: [harness] holds settings for "nope", and ng has no harness by that name`,
		},
		{name: "a key ng does not know in a harness's table is refused by its full name", content: "[harness.one]\nmodel = \"big\"\n", wantErr: "ng does not know the key harness.one.model"},
		{name: "a default model that could pass for a flag is refused", content: "[harness.one]\ndefault_model = \"--big\"\n", wantErr: "[harness.one] default_model must be a model's name"},
		{name: "args and env for a harness are accepted", content: "[harness.one]\nargs = [\"--disallowedTools\", \"Bash\"]\n\n[harness.one.env]\nSOME_VAR = \"1\"\n"},
		{name: "args that are not a list of text are refused", content: "[harness.one]\nargs = \"--verbose\"\n", wantErr: "harness.one.args"},
		{name: "an arg holding a NUL character is refused", content: "[harness.one]\nargs = [\"a\\u0000b\"]\n", wantErr: "[harness.one] args must not hold a NUL character"},
		{name: "an env value that is not text is refused", content: "[harness.one]\nenv = { SOME_VAR = 1 }\n", wantErr: "harness.one.env.SOME_VAR"},
		{name: "an env name that is no variable's name is refused", content: "[harness.one]\nenv = { \"SOME-VAR\" = \"1\" }\n", wantErr: `[harness.one] env names "SOME-VAR", which is not a variable's name`},
		{name: "an env value holding a NUL character is refused", content: "[harness.one]\nenv = { SOME_VAR = \"a\\u0000b\" }\n", wantErr: "[harness.one] env.SOME_VAR must not hold a NUL character"},
		{name: "the limits of an agent are accepted", content: "[agents]\nmemory = \"512m\"\npids = 1\n"},
		{name: "a memory limit that is not a size is refused", content: "[agents]\nmemory = \"lots\"\n", wantErr: `[agents] memory must be a whole number followed by m or g, such as 4g, not "lots"`},
		{name: "a limit of no processes is refused", content: "[agents]\npids = 0\n", wantErr: "line 2 (last key \"agents.pids\"): it must be a whole number, 1 or more, not 0"},
		{name: "a name and email to commit with are accepted", content: "[git]\nname = \"Dev\"\nemail = \"dev@example.com\"\n"},
		{name: "a name of two lines is refused", content: "[git]\nname = \"Dev\\nEloper\"\n", wantErr: "[git] name must be one line of text"},
		{name: "an email holding a control character is refused", content: "[git]\nemail = \"dev\\u001b@example.com\"\n", wantErr: "[git] email must be one line of text"},
		{name: "a name holding a character that turns text around is refused", content: "[git]\nname = \"Dev\\u202eEloper\"\n", wantErr: "[git] name must be one line of text"},
		{name: "a name with a tab around it is accepted, as it is trimmed", content: "[git]\nname = \"\\tDev\\t\"\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			writeFile(t, path, tt.content)

			got, err := New(dir, append(shippedHarnesses(t), "one")).Find(t.Context())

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

func TestFind_ReportsTheDefaultHarness(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "config.toml"), "harnesses = [\"one\", \"two\"]\ndefault_harness = \"two\"\n")

	got, err := New(dir, nil).Find(t.Context())

	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if got.DefaultHarness != "two" {
		t.Errorf("default harness = %q, want two", got.DefaultHarness)
	}
}

func TestParse_AHarnessTableThatLeavesAKeyOutKeepsItsDefault(t *testing.T) {
	want, err := shipped()
	if err != nil {
		t.Fatal(err)
	}
	ids := shippedHarnesses(t)
	var content strings.Builder
	for _, id := range ids {
		content.WriteString("[harness." + id + "]\n")
	}

	got, err := New(t.TempDir(), ids).parse("config.toml", []byte(content.String()))

	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !reflect.DeepEqual(got.Harness, want.Harness) {
		t.Errorf("harness settings = %+v, want the defaults %+v", got.Harness, want.Harness)
	}
}

func TestParse_AHarnessTableWithOnlyArgsKeepsItsDefaultModel(t *testing.T) {
	ids := shippedHarnesses(t)
	want := mustShipped(t).Harness[ids[0]]
	want.Args = []string{"--verbose"}

	got, err := New(t.TempDir(), ids).parse("config.toml", []byte("[harness."+ids[0]+"]\nargs = [\"--verbose\"]\n"))

	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !reflect.DeepEqual(got.Harness[ids[0]], want) {
		t.Errorf("%s's settings = %+v, want %+v", ids[0], got.Harness[ids[0]], want)
	}
}

func TestShipped_SetsEveryNewKeyToItsDefault(t *testing.T) {
	got, err := shipped()

	if err != nil {
		t.Fatalf("shipped: %v", err)
	}
	if got.DefaultHarness != "" {
		t.Errorf("default harness = %q, want none, since no harness is added yet", got.DefaultHarness)
	}
	if want := (agentSettings{Memory: "4g", PIDs: 1024, ReadySeconds: 120, MaxWorkers: 6}); got.Agents != want {
		t.Errorf("agents = %+v, want %+v", got.Agents, want)
	}
	if len(got.Harness) == 0 {
		t.Error("the file ng ships holds no harness table")
	}
}

// shippedHarnesses is the ID of each harness the file ng ships holds a table for.
func shippedHarnesses(t *testing.T) []string {
	t.Helper()
	return slices.Sorted(maps.Keys(mustShipped(t).Harness))
}

func mustShipped(t *testing.T) settings {
	t.Helper()
	typed, err := shipped()
	if err != nil {
		t.Fatal(err)
	}
	return typed
}

func TestFiles_WithNoHomeDirectoryFailInsteadOfWritingSomewhereElse(t *testing.T) {
	files := New("", nil)

	if _, err := files.Find(t.Context()); err == nil {
		t.Error("Find returned no error")
	}
	if _, err := files.WriteDefault(t.Context()); err == nil {
		t.Error("WriteDefault returned no error")
	}
	if _, err := files.Kinds().Find(t.Context()); err == nil {
		t.Error("Kinds().Find returned no error")
	}
	if _, err := files.Kinds().Apply(t.Context(), "worker/prompt.md"); err == nil {
		t.Error("Apply returned no error")
	}
}

func TestWriteDefault_WritesAPrivateFileInAPrivateDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ng")

	written, err := New(dir, nil).WriteDefault(t.Context())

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

	written, err := New(dir, nil).WriteDefault(t.Context())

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

func TestFind_ReportsWhatDefaultReposPicks(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    ng.RepoChoice
	}{
		{name: "left out, it leaves the repos unsaid", content: "harnesses = []\n"},
		{name: "empty, it picks none", content: "default_repos = []\n", want: ng.RepoChoice{Pick: ng.ReposNone}},
		{name: "with names, it picks them", content: "default_repos = [\"cli\", \"northgain/web\"]\n", want: ng.RepoChoice{Pick: ng.ReposNamed, Names: []string{"cli", "northgain/web"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "config.toml"), tt.content)

			got, err := New(dir, nil).Find(t.Context())

			if err != nil {
				t.Fatalf("Find: %v", err)
			}
			if !reflect.DeepEqual(got.DefaultRepos, tt.want) {
				t.Errorf("default repos = %+v, want %+v", got.DefaultRepos, tt.want)
			}
		})
	}
}
