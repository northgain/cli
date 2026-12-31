package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestState_ScreenLayoutSavedIsReadBack(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state", "ng")
	state := NewState(dir)
	want := ng.ScreenLayout{ListsWidth: 50, OrchestratorsHeight: 6, OthersHeight: 9}

	if err := state.SaveScreenLayout(t.Context(), ng.ScreenLayout{ListsWidth: 45}); err != nil {
		t.Fatalf("SaveScreenLayout: %v", err)
	}
	if err := state.SaveScreenLayout(t.Context(), want); err != nil {
		t.Fatalf("SaveScreenLayout again: %v", err)
	}
	got, err := state.ScreenLayout(t.Context())

	if err != nil {
		t.Fatalf("ScreenLayout: %v", err)
	}
	if got != want {
		t.Errorf("read %+v, want %+v", got, want)
	}
}

func TestState_SavedFileIsPrivateToItsUser(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ng")
	path := filepath.Join(dir, "state.json")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, "{}")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := NewState(dir).SaveScreenLayout(t.Context(), ng.ScreenLayout{ListsWidth: 45}); err != nil {
		t.Fatalf("SaveScreenLayout: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("the file's mode is %o, want 600", mode)
	}
	parent, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if mode := parent.Mode().Perm(); mode != 0o700 {
		t.Errorf("the folder's mode is %o, want 700", mode)
	}
}

func TestState_AFileNgCannotUseIsNoSizes(t *testing.T) {
	for _, tt := range []struct {
		name string
		data string
	}{
		{name: "missing"},
		{name: "not JSON", data: "lists_width = 50"},
		{name: "a size that is not a number", data: `{"screen": {"lists_width": "wide"}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.data != "" {
				writeFile(t, filepath.Join(dir, "state.json"), tt.data)
			}

			got, err := NewState(dir).ScreenLayout(t.Context())

			if err != nil || got != (ng.ScreenLayout{}) {
				t.Errorf("ScreenLayout() = %+v, %v; want no sizes and no error", got, err)
			}
		})
	}
}

func TestState_NoHomeIsAnError(t *testing.T) {
	state := NewState("")

	_, readErr := state.ScreenLayout(t.Context())
	saveErr := state.SaveScreenLayout(t.Context(), ng.ScreenLayout{ListsWidth: 45})

	if !errors.Is(readErr, errNoHome) || !errors.Is(saveErr, errNoHome) {
		t.Errorf("read %v and save %v, want both to say there is no home", readErr, saveErr)
	}
}
