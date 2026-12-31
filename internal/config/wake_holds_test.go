package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
)

func TestWakeHolds_AreReadBackForTheirHubAlone(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ng")
	state := NewState(dir)
	at := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	holds := []ng.WakeHold{{Target: "api-42", Created: at, Reason: ng.HeldByDraft, Since: at.Add(time.Minute)}}

	if err := state.SaveWakeHolds(t.Context(), "ng-hub", holds); err != nil {
		t.Fatal(err)
	}

	got, err := state.WakeHolds(t.Context(), "ng-hub")
	if err != nil || !slices.Equal(got, holds) {
		t.Errorf("WakeHolds() = %+v, %v, want %+v", got, err, holds)
	}
	if other, err := state.WakeHolds(t.Context(), "ng-hub-0123456789abcdef"); err != nil || len(other) != 0 {
		t.Errorf("another hub's holds = %+v, %v, want none", other, err)
	}
	info, err := os.Stat(filepath.Join(dir, "runners", "ng-hub.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file is %v, %v, want it private to its user", info, err)
	}
}

func TestWakeHolds_AFileNgDidNotWriteHoldsNone(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "runners"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "runners", "ng-hub.json"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}

	if got, err := NewState(dir).WakeHolds(t.Context(), "ng-hub"); err != nil || len(got) != 0 {
		t.Errorf("WakeHolds() = %+v, %v, want none", got, err)
	}
}

func TestWakeHolds_RefusesANameThatIsNoHub(t *testing.T) {
	if err := NewState(t.TempDir()).SaveWakeHolds(t.Context(), "../escape", nil); err == nil {
		t.Error("SaveWakeHolds(../escape) saved, want it refused")
	}
}
