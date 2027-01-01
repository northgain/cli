package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/command/commandtest"
)

// installed is ng at a path in a new folder, holding the old program.
func installed(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ng")
	if err := os.WriteFile(path, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func entries(t *testing.T, dir string) []string {
	t.Helper()
	found, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range found {
		names = append(names, entry.Name())
	}
	return names
}

func TestStage_WritesAProgramBesidePathAndLeavesPathAlone(t *testing.T) {
	path := installed(t)

	staged, err := New(&commandtest.Runner{}).Stage(t.Context(), path, []byte("new"))

	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	if filepath.Dir(staged) != filepath.Dir(path) || staged == path {
		t.Errorf("staged at %s, want a new file beside %s", staged, path)
	}
	content, err := os.ReadFile(staged)
	if err != nil || string(content) != "new" {
		t.Errorf("staged file holds %q, %v, want new", content, err)
	}
	if info, err := os.Stat(staged); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("staged file mode = %v, %v, want 0755", info.Mode().Perm(), err)
	}
	if old, err := os.ReadFile(path); err != nil || string(old) != "old" {
		t.Errorf("installed file holds %q, %v, want old", old, err)
	}
}

func TestPath_IsThisProgramsFileWithLinksFollowed(t *testing.T) {
	path, err := New(&commandtest.Runner{}).Path(t.Context())

	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	info, err := os.Lstat(path)
	if err != nil || !filepath.IsAbs(path) || !info.Mode().IsRegular() {
		t.Errorf("Path() = %s, %v, want an absolute path to a regular file", path, err)
	}
}

func TestStage_AFolderNgCannotWriteToFailsWithPermissionAndLeavesNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes to a folder whatever its mode")
	}
	path := installed(t)
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) }) //nolint:errcheck // TempDir's cleanup reports a folder it cannot remove

	_, err := New(&commandtest.Runner{}).Stage(t.Context(), path, []byte("new"))

	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("err = %v, want fs.ErrPermission", err)
	}
	if got := entries(t, dir); !slices.Equal(got, []string{"ng"}) {
		t.Errorf("folder holds %q, want only ng", got)
	}
}

func TestVersion_IsWhatTheProgramPrints(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stdout: "ng v0.2.0\n"}, nil)}

	said, err := New(runner).Version(t.Context(), "/usr/local/bin/.ng.update-1")

	want := []string{"/usr/local/bin/.ng.update-1", "version"}
	if err != nil || said != "ng v0.2.0" || !slices.Equal(runner.Last().Command(), want) {
		t.Errorf("Version() = %q, %v after %q, want ng v0.2.0 after %q", said, err, runner.Last().Command(), want)
	}
}

func TestVersion_AProgramThatFailsSaysWhyInItsOwnWords(t *testing.T) {
	runner := &commandtest.Runner{Reply: commandtest.Always(command.Result{Stderr: "dyld: Library not loaded\n"}, &command.ExitError{Name: "ng", Code: 134})}

	_, err := New(runner).Version(t.Context(), "/usr/local/bin/.ng.update-1")

	if err == nil || !strings.HasSuffix(err.Error(), ": dyld: Library not loaded") {
		t.Errorf("err = %v, want the program's own reason", err)
	}
}

func TestReplace_MovesTheStagedProgramOverPath(t *testing.T) {
	path := installed(t)
	binary := New(&commandtest.Runner{})
	staged, err := binary.Stage(t.Context(), path, []byte("new"))
	if err != nil {
		t.Fatal(err)
	}

	err = binary.Replace(t.Context(), staged, path)

	if err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if content, err := os.ReadFile(path); err != nil || string(content) != "new" {
		t.Errorf("installed file holds %q, %v, want new", content, err)
	}
	if got := entries(t, filepath.Dir(path)); !slices.Equal(got, []string{"ng"}) {
		t.Errorf("folder holds %q, want only ng", got)
	}
}

func TestDiscard_RemovesTheStagedProgramAndToleratesOneAlreadyGone(t *testing.T) {
	path := installed(t)
	binary := New(&commandtest.Runner{})
	staged, err := binary.Stage(t.Context(), path, []byte("new"))
	if err != nil {
		t.Fatal(err)
	}

	first := binary.Discard(t.Context(), staged)
	second := binary.Discard(t.Context(), staged)

	if first != nil || second != nil {
		t.Errorf("Discard = %v then %v, want both to succeed", first, second)
	}
	if got := entries(t, filepath.Dir(path)); !slices.Equal(got, []string{"ng"}) {
		t.Errorf("folder holds %q, want only ng", got)
	}
}

func TestReplaced(t *testing.T) {
	tests := []struct {
		name   string
		change func(t *testing.T, path string)
		want   bool
	}{
		{name: "left alone", change: func(*testing.T, string) {}},
		{name: "another program moved over it", change: func(t *testing.T, path string) {
			t.Helper()
			binary := New(&commandtest.Runner{})
			staged, err := binary.Stage(t.Context(), path, []byte("new"))
			if err == nil {
				err = binary.Replace(t.Context(), staged, path)
			}
			if err != nil {
				t.Fatal(err)
			}
		}, want: true},
		{name: "written over in place", change: func(t *testing.T, path string) {
			t.Helper()
			if err := os.WriteFile(path, []byte("longer"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, want: true},
		{name: "gone, with none to start in its place", change: func(t *testing.T, path string) {
			t.Helper()
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := installed(t)
			running, err := runningAt(path)
			if err != nil {
				t.Fatal(err)
			}
			tt.change(t, path)

			got, err := running.Replaced(t.Context())

			if err != nil || got != tt.want {
				t.Errorf("Replaced() = %t, %v, want %t", got, err, tt.want)
			}
		})
	}
}
