package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAddHarness_ChangesOnlyTheHarnessesLine(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "the default file gets the harness in its empty list",
			content: string(defaultSettings),
			want:    strings.Replace(string(defaultSettings), `harnesses = []`, `harnesses = ["some-harness"]`, 1),
		},
		{
			name:    "a harness already added is kept, and the new one comes after it",
			content: "# mine\nharnesses = [ \"other\" ]\n\n[brain]\nfetch_minutes = 10\n",
			want:    "# mine\nharnesses = [\"other\", \"some-harness\"]\n\n[brain]\nfetch_minutes = 10\n",
		},
		{
			name:    "a file with no harnesses line gets one above the comments of its first table",
			content: "# ng settings.\n\n# The brain.\n[brain]\nfetch_minutes = 10\n",
			want:    "# ng settings.\n\nharnesses = [\"some-harness\"]\n\n# The brain.\n[brain]\nfetch_minutes = 10\n",
		},
		{
			name:    "a file that starts with a table gets the line at its top",
			content: "[brain]\nfetch_minutes = 10\n",
			want:    "harnesses = [\"some-harness\"]\n\n[brain]\nfetch_minutes = 10\n",
		},
		{
			name:    "a file with no table gets the line at its end",
			content: "# mine",
			want:    "# mine\nharnesses = [\"some-harness\"]\n",
		},
		{
			name:    "a comment after the list is kept",
			content: "harnesses = []  # add another later\n",
			want:    "harnesses = [\"some-harness\"]  # add another later\n",
		},
		{name: "an empty file gets the one line", content: "", want: "harnesses = [\"some-harness\"]\n"},
		{name: "a file that already adds it is not changed", content: "harnesses = [ 'some-harness' ]\n", want: "harnesses = [ 'some-harness' ]\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			writeFile(t, path, tt.content)

			err := New(dir).AddHarness(t.Context(), "some-harness")

			if err != nil {
				t.Fatalf("AddHarness: %v", err)
			}
			if got := readFile(t, path); got != tt.want {
				t.Errorf("the file holds %q, want %q", got, tt.want)
			}
			found, err := New(dir).Find(t.Context())
			if err != nil || !slices.Contains(found.Harnesses, "some-harness") {
				t.Errorf("Find = %+v, %v, want the harness some-harness added", found, err)
			}
		})
	}
}

func TestAddHarness_KeepsTheModeAndLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	writeFile(t, path, "")
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}

	if err := New(dir).AddHarness(t.Context(), "some-harness"); err != nil {
		t.Fatalf("AddHarness: %v", err)
	}

	assertMode(t, path, 0o640)
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("the directory holds %d entries (%v), want only config.toml", len(entries), err)
	}
}

func TestAddHarness_ChangesTheFileALinkPointsTo(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "dotfiles.toml")
	writeFile(t, target, "")
	link := filepath.Join(dir, "config.toml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	if err := New(dir).AddHarness(t.Context(), "some-harness"); err != nil {
		t.Fatalf("AddHarness: %v", err)
	}

	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("config.toml is no longer a link (%v)", err)
	}
	if got := readFile(t, target); got != "harnesses = [\"some-harness\"]\n" {
		t.Errorf("the linked file holds %q", got)
	}
}

func TestAddHarness_RefusesAndChangesNothing(t *testing.T) {
	tests := []struct {
		name    string
		content string
		id      string
		wantErr string
	}{
		{name: "a file ng cannot read", content: "harnesses = \n", id: "some-harness", wantErr: "line 1"},
		{name: "a name that is not a harness name", content: "", id: "-x\"\n[brain]", wantErr: "not a harness name"},
		{
			name:    "a file where one line cannot set it",
			content: "harnesses = [\n  \"other\",\n]\n",
			id:      "some-harness",
			wantErr: `set this line above the first table: harnesses = ["other", "some-harness"]`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			writeFile(t, path, tt.content)

			err := New(dir).AddHarness(t.Context(), tt.id)

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to hold %q", err, tt.wantErr)
			}
			if got := readFile(t, path); got != tt.content {
				t.Errorf("the file now holds %q, want it left as it was", got)
			}
		})
	}
}

func TestAddHarness_NoFileIsAnError(t *testing.T) {
	if err := New(t.TempDir()).AddHarness(t.Context(), "some-harness"); err == nil {
		t.Error("AddHarness returned no error")
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

func TestRemoveHarness_ChangesOnlyTheHarnessesLine(t *testing.T) {
	tests := []struct {
		name    string
		content string
		id      string
		want    string
	}{
		{
			name:    "the harness leaves the list and the others stay in order",
			content: "# mine\nharnesses = [\"a\", \"some-harness\", \"b\"]\n\n[brain]\nfetch_minutes = 10\n",
			id:      "some-harness",
			want:    "# mine\nharnesses = [\"a\", \"b\"]\n\n[brain]\nfetch_minutes = 10\n",
		},
		{name: "every copy leaves the list", content: "harnesses = [\"some-harness\", \"a\", \"some-harness\"]\n", id: "some-harness", want: "harnesses = [\"a\"]\n"},
		{name: "the last harness leaves an empty list", content: "harnesses = [\"some-harness\"]  # mine\n", id: "some-harness", want: "harnesses = []  # mine\n"},
		{name: "a name ng does not support can be removed", content: "harnesses = [\"Not A Harness\"]\n", id: "Not A Harness", want: "harnesses = []\n"},
		{name: "a harness not in the list changes nothing", content: "harnesses = [ 'a' ]\n", id: "some-harness", want: "harnesses = [ 'a' ]\n"},
		{name: "a file with no harnesses line changes nothing", content: "[brain]\nfetch_minutes = 10\n", id: "some-harness", want: "[brain]\nfetch_minutes = 10\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			writeFile(t, path, tt.content)

			err := New(dir).RemoveHarness(t.Context(), tt.id)

			if err != nil {
				t.Fatalf("RemoveHarness: %v", err)
			}
			if got := readFile(t, path); got != tt.want {
				t.Errorf("the file holds %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRemoveHarness_RefusesAndChangesNothing(t *testing.T) {
	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{name: "a file ng cannot read", content: "harnesses = \n", wantErr: "line 1"},
		{
			name:    "a file where one line cannot set it",
			content: "harnesses = [\n  \"other\",\n  \"some-harness\",\n]\n",
			wantErr: `ng could not remove the harness by changing one line; set this line above the first table: harnesses = ["other"]`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			writeFile(t, path, tt.content)

			err := New(dir).RemoveHarness(t.Context(), "some-harness")

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to hold %q", err, tt.wantErr)
			}
			if got := readFile(t, path); got != tt.content {
				t.Errorf("the file now holds %q, want it left as it was", got)
			}
		})
	}
}
