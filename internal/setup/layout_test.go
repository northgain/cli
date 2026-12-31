package setup

import (
	"errors"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup/setuptest"
)

func TestSaveLayout_IsReadBackAndASecondSaveChangesNothing(t *testing.T) {
	layouts := &setuptest.Layouts{}
	picked := ng.ScreenLayout{ListsWidth: 50, OthersHeight: 9}

	for range 2 {
		if _, err := (SaveLayout{Layouts: layouts}).Run(t.Context(), SaveLayoutInput{Layout: picked}); err != nil {
			t.Fatalf("SaveLayout: %v", err)
		}
	}
	got, err := ReadLayout{Layouts: layouts}.Run(t.Context(), ReadLayoutInput{})

	if err != nil {
		t.Fatalf("ReadLayout: %v", err)
	}
	if got.Layout != picked || layouts.Saved != picked {
		t.Errorf("read %+v and the file holds %+v, want %+v", got.Layout, layouts.Saved, picked)
	}
}

func TestLayout_PassesTheAdaptersFailureUp(t *testing.T) {
	broken := errors.New("permission denied")
	layouts := &setuptest.Layouts{ReadErr: broken, SaveErr: broken}

	_, readErr := ReadLayout{Layouts: layouts}.Run(t.Context(), ReadLayoutInput{})
	_, saveErr := SaveLayout{Layouts: layouts}.Run(t.Context(), SaveLayoutInput{Layout: ng.ScreenLayout{ListsWidth: 50}})

	if !errors.Is(readErr, broken) || !errors.Is(saveErr, broken) {
		t.Errorf("read %v and save %v, want both to keep %v", readErr, saveErr, broken)
	}
}
