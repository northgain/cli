package lock

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestTake_ASecondTakeIsRefusedUntilTheFirstIsReleased(t *testing.T) {
	locks := New(filepath.Join(t.TempDir(), "locks"))
	first := take(t, locks, "scratch")

	_, held, heldErr := locks.Take(t.Context(), "scratch")
	other := take(t, locks, "other")
	releaseErr := first.Close()
	again := take(t, locks, "scratch")

	if held || heldErr != nil {
		t.Errorf("second Take = %t, %v, want it held by the first", held, heldErr)
	}
	if releaseErr != nil {
		t.Errorf("Close: %v", releaseErr)
	}
	for _, lock := range []io.Closer{other, again} {
		if err := lock.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}
}

func TestTake_KeepsItsFilesPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "locks")
	held := take(t, New(dir), "scratch")
	t.Cleanup(func() { _ = held.Close() }) //nolint:errcheck // the test is over

	for path, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, "scratch.lock"): 0o600} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s has mode %v, want %v", path, got, want)
		}
	}
}

func TestTake_RefusesANameThatCannotNameAnAgent(t *testing.T) {
	dir := t.TempDir()

	_, _, err := New(filepath.Join(dir, "locks")).Take(t.Context(), "../escape")

	if err == nil {
		t.Error("Take(../escape) took a lock, want it refused")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "escape.lock")); statErr == nil {
		t.Error("Take wrote a lock outside its directory")
	}
}

func take(t *testing.T, locks Dir, target string) io.Closer {
	t.Helper()
	release, taken, err := locks.Take(t.Context(), target)
	if err != nil || !taken {
		t.Fatalf("Take(%s) = %t, %v, want it taken", target, taken, err)
	}
	return release
}
