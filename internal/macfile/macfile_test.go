package macfile

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestFind_DescribesWhatIsThereWithoutFollowingALink(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "notes.txt"), "notes")
	if err := os.Symlink(filepath.Join(dir, "notes.txt"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		path  string
		found bool
		mode  fs.FileMode
		size  int64
	}{
		{name: "a file", path: filepath.Join(dir, "notes.txt"), found: true, size: 5},
		{name: "a folder", path: dir, found: true, mode: fs.ModeDir},
		{name: "a link", path: filepath.Join(dir, "link"), found: true, mode: fs.ModeSymlink},
		{name: "nothing", path: filepath.Join(dir, "gone.txt")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found, err := Files{}.Find(t.Context(), tt.path)
			if err != nil {
				t.Fatal(err)
			}

			if found != tt.found || got.Path != tt.path && found || got.Mode.Type() != tt.mode || tt.mode == 0 && got.Size != tt.size {
				t.Errorf("Find() = %+v, %t, want found %t with mode %v and size %d", got, found, tt.found, tt.mode, tt.size)
			}
		})
	}
}

func TestFind_FailsOnAPathItMayNotLookAt(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may look anywhere")
	}
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(locked, "secret"), "x")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:errcheck // only so the folder can be removed

	if _, _, err := (Files{}).Find(t.Context(), filepath.Join(locked, "secret")); err == nil {
		t.Error("Find() gave no error")
	}
}

func TestRead_ReadsAPlainFileOfAtMostTheSizeGiven(t *testing.T) {
	file := filepath.Join(t.TempDir(), "notes.txt")
	write(t, file, "notes")

	got, err := Files{}.Read(t.Context(), file, 5)

	if err != nil || got != "notes" {
		t.Errorf("Read() = %q, %v, want the file", got, err)
	}
}

func TestRead_RefusesWhatIsNotAPlainFileOfAtMostTheSizeGiven(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "notes.txt"), "notes")
	if err := os.Symlink(filepath.Join(dir, "notes.txt"), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		path string
		most int64
	}{
		{name: "a file over the size", path: filepath.Join(dir, "notes.txt"), most: 4},
		{name: "a link", path: filepath.Join(dir, "link"), most: 100},
		{name: "a folder", path: dir, most: 100},
		{name: "a pipe, which would never end", path: filepath.Join(dir, "fifo"), most: 100},
		{name: "nothing", path: filepath.Join(dir, "gone.txt"), most: 100},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := (Files{}).Read(t.Context(), tt.path, tt.most); err == nil {
				t.Errorf("Read() = %q, want an error", got)
			}
		})
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
