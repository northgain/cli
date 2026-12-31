package ng

import (
	"reflect"
	"testing"
)

func TestTrackerSeed_StateIsTheOneThatMostNeedsTheUser(t *testing.T) {
	tests := []struct {
		name          string
		files         []ShippedFile
		want          SeedState
		wantInstalled bool
	}{
		{name: "every file missing is not installed", files: []ShippedFile{{}, {}}, want: SeedNotInstalled},
		{name: "one file missing beside another is outdated", files: []ShippedFile{{State: ShippedCurrent}, {}}, want: SeedOutdated},
		{name: "a file an older ng wrote is outdated", files: []ShippedFile{{State: ShippedEdited}, {State: ShippedOutdated}}, want: SeedOutdated},
		{name: "an edited file is edited, and installed", files: []ShippedFile{{State: ShippedCurrent}, {State: ShippedEdited}}, want: SeedEdited, wantInstalled: true},
		{name: "every file current is installed", files: []ShippedFile{{State: ShippedCurrent}, {State: ShippedCurrent}}, want: SeedInstalled, wantInstalled: true},
		{name: "a file ng no longer ships left unedited is outdated", files: []ShippedFile{{State: ShippedCurrent}, {State: ShippedOutdated, Retired: true}}, want: SeedOutdated},
		{name: "a file ng cannot use is broken", files: []ShippedFile{{}, {State: ShippedEdited, Problem: "a directory"}}, want: SeedBroken},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TrackerSeed{Name: "github-projects", Files: tt.files}.State()

			if got != tt.want || got.Installed() != tt.wantInstalled {
				t.Errorf("State = %q, installed %t, want %q, installed %t", got, got.Installed(), tt.want, tt.wantInstalled)
			}
		})
	}
}

func TestTrackerSeeds_GroupsFilesByTheirTrackersFolder(t *testing.T) {
	files := []ShippedFile{
		{Name: "alpha/README.md", Path: "/c/trackers/alpha/README.md"},
		{Name: "alpha/ng-tracker", Path: "/c/trackers/alpha/ng-tracker"},
		{Name: "notes.md", Path: "/c/trackers/notes.md"},
		{Name: "beta/ng-tracker", Path: "/c/trackers/beta/ng-tracker"},
		{Name: "beta/old.md", Path: "/c/trackers/beta/old.md", Retired: true},
		{Name: "gamma/ng-tracker", Path: "/c/trackers/gamma/ng-tracker", Retired: true},
	}

	got := TrackerSeeds(files)

	want := []TrackerSeed{
		{Name: "alpha", Dir: "/c/trackers/alpha", Files: files[:2]},
		{Name: "beta", Dir: "/c/trackers/beta", Files: files[3:4]},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("TrackerSeeds = %+v, want %+v", got, want)
	}
}

func TestTrackerSeed_SettingsWhereNamesTheRepoFolderAndTheMacFolder(t *testing.T) {
	inRepo, onMac := TrackerSeed{Name: "alpha", Dir: "/c/trackers/alpha"}.SettingsWhere()

	if inRepo != ".ng/trackers/alpha/<name>.toml" || onMac != "/c/trackers/alpha/<name>.toml" {
		t.Errorf("SettingsWhere = %q, %q", inRepo, onMac)
	}
}

func TestFindSeed_FindsASeedByItsName(t *testing.T) {
	seeds := []TrackerSeed{{Name: "alpha"}, {Name: "beta", Dir: "/c/trackers/beta"}}
	tests := []struct {
		name      string
		find      string
		want      TrackerSeed
		wantFound bool
	}{
		{name: "a seed ng ships is found", find: "beta", want: seeds[1], wantFound: true},
		{name: "a tracker ng does not ship is not", find: "gamma"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found := FindSeed(seeds, tt.find)

			if !reflect.DeepEqual(got, tt.want) || found != tt.wantFound {
				t.Errorf("FindSeed(%q) = %+v, %t, want %+v, %t", tt.find, got, found, tt.want, tt.wantFound)
			}
		})
	}
}
