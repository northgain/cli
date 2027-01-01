package atomicfile_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/northgain/cli/internal/atomicfile"
)

func TestWrite_ReplacesAFileWithItsContentAndMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := atomicfile.Write(path, []byte("new"), 0o644)

	if err != nil {
		t.Fatalf("Write: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "new" {
		t.Errorf("file holds %q, %v, want new", got, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("file = %v, %v, want mode 0644", info, err)
	}
	wantOnly(t, filepath.Dir(path), "settings")
}

func TestWrite_ThatCannotReplaceLeavesNothingBehind(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}

	err := atomicfile.Write(path, []byte("new"), 0o600)

	if err == nil {
		t.Error("Write over a folder succeeded, want an error")
	}
	wantOnly(t, filepath.Dir(path), "settings")
}

func wantOnly(t *testing.T, dir, name string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != name {
		t.Errorf("folder holds %v, want only %s", entries, name)
	}
}
