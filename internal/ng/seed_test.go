package ng

import "testing"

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
