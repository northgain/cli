package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
)

func TestUserStop_IsKeptForEachAgentUntilItIsForgotten(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state", "ng")
	state := NewState(dir)
	stop := ng.UserStop{Token: ng.HashToken(ng.NewSecret("scratch-token")), At: time.Date(2027, 1, 1, 9, 0, 0, 5, time.UTC)}
	kept := func(target string) *ng.UserStop {
		t.Helper()
		kept, err := state.UserStop(t.Context(), target)
		if err != nil {
			t.Fatal(err)
		}
		return kept
	}
	before := kept("scratch")
	for _, target := range []string{"scratch", "other"} {
		if err := state.SaveUserStop(t.Context(), target, stop); err != nil {
			t.Fatal(err)
		}
	}
	during := kept("scratch")
	info, err := os.Stat(filepath.Join(dir, "stopped", "scratch.json"))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := state.ForgetUserStop(t.Context(), "scratch"); err != nil {
			t.Fatal(err)
		}
	}

	if before != nil || during == nil || *during != stop || kept("scratch") != nil {
		t.Errorf("UserStop(scratch) = %+v, then %+v, then %+v; want it only between its save and its forgetting", before, during, kept("scratch"))
	}
	if kept("other") == nil {
		t.Error("forgetting scratch forgot other too")
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("the file has mode %v, want 0600", info.Mode().Perm())
	}
}

func TestUserStop_AFileNgCannotReadIsAnErrorAndNeverNoStop(t *testing.T) {
	for name, content := range map[string]string{"half a file": `{"tok`, "no token": `{}`} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "stopped"), 0o700); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(dir, "stopped", "scratch.json"), content)

			if stop, err := NewState(dir).UserStop(t.Context(), "scratch"); err == nil {
				t.Errorf("UserStop() = %+v, want an error", stop)
			}
		})
	}
}

func TestUserStop_RefusesANameThatCannotNameAnAgent(t *testing.T) {
	dir := t.TempDir()
	state := NewState(filepath.Join(dir, "ng"))

	if err := state.SaveUserStop(t.Context(), "../../escape", ng.UserStop{Token: ng.HashToken(ng.NewSecret("x"))}); err == nil {
		t.Error("SaveUserStop(../../escape) saved a file, want it refused")
	}
}
