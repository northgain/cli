package config

import (
	"slices"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
)

func TestAways_AreReadBackForTheirHubAlone(t *testing.T) {
	state := NewState(t.TempDir())
	at := time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	aways := []ng.Away{{Target: "api-42", Standing: ng.StandsBlocked, From: at, To: at.Add(time.Minute)}}

	if err := state.SaveAways(t.Context(), "ng-hub", aways); err != nil {
		t.Fatal(err)
	}

	if got, err := state.Aways(t.Context(), "ng-hub"); err != nil || !slices.Equal(got, aways) {
		t.Errorf("Aways() = %+v, %v, want %+v", got, err, aways)
	}
	if other, err := state.Aways(t.Context(), "ng-hub-0123456789abcdef"); err != nil || len(other) != 0 {
		t.Errorf("another hub's = %+v, %v, want none", other, err)
	}
	if holds, err := state.WakeHolds(t.Context(), "ng-hub"); err != nil || len(holds) != 0 {
		t.Errorf("the hub's holds = %+v, %v, want them kept apart", holds, err)
	}
}
