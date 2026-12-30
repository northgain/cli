package setup

import (
	"errors"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup/setuptest"
)

func TestCheckUpdate_SaysWhetherTheLatestReleaseIsNewer(t *testing.T) {
	for _, tt := range []struct {
		name    string
		running string
		want    bool
	}{
		{name: "older", running: "v0.1.0", want: true},
		{name: "the same", running: "v0.2.0", want: false},
		{name: "newer", running: "v0.3.0", want: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			releases := setuptest.Release("v0.2.0", nil)

			got, err := CheckUpdate{Releases: releases}.Run(t.Context(), CheckUpdateInput{Version: tt.running})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if got.Newer != tt.want || got.Newest.String() != "v0.2.0" || len(got.Diagnostics) != 0 {
				t.Errorf("result = %+v, want newer %t than v0.2.0 and no diagnostics", got, tt.want)
			}
			if len(releases.Downloaded) != 0 {
				t.Errorf("downloaded %q, want nothing", releases.Downloaded)
			}
		})
	}
}

func TestCheckUpdate_ABuildFromSourceIsRefusedBeforeAskingForTheLatestRelease(t *testing.T) {
	releases := setuptest.Release("v0.2.0", nil)
	releases.LatestErr = errors.New("no network")

	got, err := CheckUpdate{Releases: releases}.Run(t.Context(), CheckUpdateInput{Version: "(devel)"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got.Newer || len(got.Diagnostics) != 1 || got.Diagnostics[0].Reason != ng.ReasonUnusable {
		t.Errorf("result = %+v, want not newer and one unusable diagnostic", got)
	}
}

func TestCheckUpdate_ALatestTagThatIsNoVersionIsRefused(t *testing.T) {
	got, err := CheckUpdate{Releases: setuptest.Release("nightly", nil)}.Run(t.Context(), CheckUpdateInput{Version: "v0.1.0"})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got.Newer || len(got.Diagnostics) != 1 || got.Diagnostics[0].Reason != ng.ReasonUnusable {
		t.Errorf("result = %+v, want not newer and one unusable diagnostic", got)
	}
}

func TestCheckUpdate_FailsWhenTheLatestReleaseCannotBeFound(t *testing.T) {
	releases := setuptest.Release("v0.2.0", nil)
	releases.LatestErr = errors.New("no network")

	_, err := CheckUpdate{Releases: releases}.Run(t.Context(), CheckUpdateInput{Version: "v0.1.0"})

	if !errors.Is(err, releases.LatestErr) {
		t.Errorf("Run() = %v, want it to wrap %v", err, releases.LatestErr)
	}
}
