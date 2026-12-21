package setup

import (
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/setup/setuptest"
)

// trackerSeeds ships one tracker, github-projects, whose script and readme stand as given.
func trackerSeeds(script, readme ng.ShippedState) *setuptest.Seeds {
	return &setuptest.Seeds{Shipped: []ng.TrackerSeed{{Name: "github-projects", Files: []ng.ShippedFile{
		{Name: "github-projects/README.md", Path: "/t/github-projects/README.md", State: readme},
		{Name: "github-projects/ng-tracker", Path: "/t/github-projects/ng-tracker", State: script},
	}}}}
}

func seedApplied(seed ng.TrackerSeed) []ng.SetupAction {
	var actions []ng.SetupAction
	for _, file := range seed.Files {
		actions = append(actions, file.Applied)
	}
	return actions
}

func TestInstallTracker_WritesMissingFilesUpdatesOutdatedOnesAndLeavesEditedOnesAlone(t *testing.T) {
	tests := []struct {
		name           string
		script, readme ng.ShippedState
		want           []ng.SetupAction
	}{
		{name: "a tracker not installed is written whole", want: []ng.SetupAction{ng.WriteShippedFile, ng.WriteShippedFile}},
		{name: "a file an older ng wrote is updated", script: ng.ShippedOutdated, readme: ng.ShippedCurrent, want: []ng.SetupAction{"", ng.UpdateShippedFile}},
		{name: "a file the user edited is left alone", script: ng.ShippedEdited, readme: ng.ShippedOutdated, want: []ng.SetupAction{ng.UpdateShippedFile, ""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seeds := trackerSeeds(tt.script, tt.readme)

			result, err := InstallTracker{Seeds: seeds}.Run(t.Context(), InstallTrackerInput{Tracker: "github-projects"})

			if err != nil {
				t.Fatal(err)
			}
			if got := seedApplied(result.Seed); !slices.Equal(got, tt.want) {
				t.Errorf("applied = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestInstallTracker_SecondRunChangesNothing(t *testing.T) {
	seeds := trackerSeeds(ng.ShippedMissing, ng.ShippedOutdated)
	install := InstallTracker{Seeds: seeds}
	if _, err := install.Run(t.Context(), InstallTrackerInput{Tracker: "github-projects"}); err != nil {
		t.Fatal(err)
	}

	result, err := install.Run(t.Context(), InstallTrackerInput{Tracker: "github-projects"})

	if err != nil || seeds.Writes != 2 || slices.ContainsFunc(seedApplied(result.Seed), func(a ng.SetupAction) bool { return a != "" }) {
		t.Errorf("second run = %+v, %v, with %d writes in all, want nothing applied and only the first run's 2 writes", result, err, seeds.Writes)
	}
}

func TestInstallTracker_RefusesATrackerNgDoesNotShip(t *testing.T) {
	seeds := trackerSeeds(ng.ShippedMissing, ng.ShippedMissing)

	_, err := InstallTracker{Seeds: seeds}.Run(t.Context(), InstallTrackerInput{Tracker: "jira"})

	var named ng.NameError
	if !errors.As(err, &named) || !slices.Equal(named.Valid, []string{"github-projects"}) {
		t.Errorf("err = %v, want a name error offering github-projects", err)
	}
	if seeds.Writes != 0 {
		t.Errorf("writes = %d, want none", seeds.Writes)
	}
}

func TestInstallTracker_AFileNgCannotUseStopsItBeforeAnyWrite(t *testing.T) {
	seeds := trackerSeeds(ng.ShippedMissing, ng.ShippedMissing)
	seeds.Shipped[0].Files[1].Problem = "a directory is in its place"

	_, err := InstallTracker{Seeds: seeds}.Run(t.Context(), InstallTrackerInput{Tracker: "github-projects"})

	if err == nil || seeds.Writes != 0 {
		t.Errorf("err = %v with %d writes, want an error and no write", err, seeds.Writes)
	}
}

func TestInstallTracker_AFailedWriteKeepsWhatWasWrittenBeforeIt(t *testing.T) {
	seeds := trackerSeeds(ng.ShippedMissing, ng.ShippedMissing)
	seeds.FailWrite, seeds.WriteErr = "github-projects/ng-tracker", errors.New("disk full")

	result, err := InstallTracker{Seeds: seeds}.Run(t.Context(), InstallTrackerInput{Tracker: "github-projects"})

	if !errors.Is(err, seeds.WriteErr) {
		t.Errorf("err = %v, want the write's", err)
	}
	if got, want := seedApplied(result.Seed), []ng.SetupAction{ng.WriteShippedFile, ""}; !slices.Equal(got, want) {
		t.Errorf("applied = %q, want %q", got, want)
	}
}
