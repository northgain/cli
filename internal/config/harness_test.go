package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetHarness_ChangesOnlyTheHarnessLine(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "the default file has its empty harness set",
			content: string(defaultSettings),
			want:    strings.Replace(string(defaultSettings), `harness = ""`, `harness = "some-harness"`, 1),
		},
		{
			name:    "a harness already picked is replaced",
			content: "# mine\nharness = \"other\"\n\n[brain]\nfetch_minutes = 10\n",
			want:    "# mine\nharness = \"some-harness\"\n\n[brain]\nfetch_minutes = 10\n",
		},
		{
			name:    "a file with no harness line gets one above the comments of its first table",
			content: "# ng settings.\n\n# The brain.\n[brain]\nfetch_minutes = 10\n",
			want:    "# ng settings.\n\nharness = \"some-harness\"\n\n# The brain.\n[brain]\nfetch_minutes = 10\n",
		},
		{
			name:    "a file that starts with a table gets the line at its top",
			content: "[brain]\nfetch_minutes = 10\n",
			want:    "harness = \"some-harness\"\n\n[brain]\nfetch_minutes = 10\n",
		},
		{
			name:    "a file with no table gets the line at its end",
			content: "# mine",
			want:    "# mine\nharness = \"some-harness\"\n",
		},
		{name: "an empty file gets the one line", content: "", want: "harness = \"some-harness\"\n"},
		{name: "a file that already picks it is not changed", content: "harness = \"some-harness\"\n", want: "harness = \"some-harness\"\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			writeFile(t, path, tt.content)

			err := New(dir).SetHarness(t.Context(), "some-harness")

			if err != nil {
				t.Fatalf("SetHarness: %v", err)
			}
			if got := readFile(t, path); got != tt.want {
				t.Errorf("the file holds %q, want %q", got, tt.want)
			}
			found, err := New(dir).Find(t.Context())
			if err != nil || found.Harness != "some-harness" {
				t.Errorf("Find = %+v, %v, want the harness some-harness", found, err)
			}
		})
	}
}

func TestSetHarness_KeepsTheModeAndLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	writeFile(t, path, "")
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}

	if err := New(dir).SetHarness(t.Context(), "some-harness"); err != nil {
		t.Fatalf("SetHarness: %v", err)
	}

	assertMode(t, path, 0o640)
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("the directory holds %d entries (%v), want only config.toml", len(entries), err)
	}
}

func TestSetHarness_ChangesTheFileALinkPointsTo(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "dotfiles.toml")
	writeFile(t, target, "")
	link := filepath.Join(dir, "config.toml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	if err := New(dir).SetHarness(t.Context(), "some-harness"); err != nil {
		t.Fatalf("SetHarness: %v", err)
	}

	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("config.toml is no longer a link (%v)", err)
	}
	if got := readFile(t, target); got != "harness = \"some-harness\"\n" {
		t.Errorf("the linked file holds %q", got)
	}
}

func TestSetHarness_RefusesAndChangesNothing(t *testing.T) {
	tests := []struct {
		name    string
		content string
		id      string
		wantErr string
	}{
		{name: "a file ng cannot read", content: "harness = \n", id: "some-harness", wantErr: "line 1"},
		{name: "a name that is not a harness name", content: "", id: "-x\"\n[brain]", wantErr: "not a harness name"},
		{
			name:    "a file where one line cannot set it",
			content: "harness = \"\"\"\nharness = \"x\"\n\"\"\"\n",
			id:      "some-harness",
			wantErr: `add this line above the first table: harness = "some-harness"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			writeFile(t, path, tt.content)

			err := New(dir).SetHarness(t.Context(), tt.id)

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to hold %q", err, tt.wantErr)
			}
			if got := readFile(t, path); got != tt.content {
				t.Errorf("the file now holds %q, want it left as it was", got)
			}
		})
	}
}

func TestSetHarness_NoFileIsAnError(t *testing.T) {
	if err := New(t.TempDir()).SetHarness(t.Context(), "some-harness"); err == nil {
		t.Error("SetHarness returned no error")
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
