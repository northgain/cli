package ng

import (
	"slices"
	"testing"
)

func TestPlanSetup(t *testing.T) {
	working := Probe{State: ProbeWorking, Saw: "1.2.3"}
	ready := SetupSnapshot{
		Docker: working,
		Tmux:   working,
		GitHub: working,
		Config: ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: true},
	}
	tests := []struct {
		name        string
		change      func(*SetupSnapshot)
		wantOpen    []Check
		wantActions []SetupAction
	}{
		{name: "a ready Mac has nothing open and nothing to do", change: func(*SetupSnapshot) {}},
		{
			name:   "Docker not installed is missing",
			change: func(s *SetupSnapshot) { s.Docker = Probe{} },
			wantOpen: []Check{{Name: "Docker", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotFound,
				Summary: "docker is not installed", Detail: "docker: not found on PATH", Fix: "brew install --cask docker-desktop",
			}}},
		},
		{
			name: "Docker installed but not answering is broken",
			change: func(s *SetupSnapshot) {
				s.Docker = Probe{State: ProbeBroken, Saw: "Cannot connect to the Docker daemon"}
			},
			wantOpen: []Check{{Name: "Docker", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotRunning,
				Summary: "Docker is not running", Detail: "docker version: Cannot connect to the Docker daemon", Fix: "open -a Docker",
			}}},
		},
		{
			name:   "tmux not installed is missing",
			change: func(s *SetupSnapshot) { s.Tmux = Probe{} },
			wantOpen: []Check{{Name: "tmux", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotFound,
				Summary: "tmux is not installed", Detail: "tmux: not found on PATH", Fix: "brew install tmux",
			}}},
		},
		{
			name:   "tmux that fails is broken",
			change: func(s *SetupSnapshot) { s.Tmux = Probe{State: ProbeBroken, Saw: "dyld: Library not loaded"} },
			wantOpen: []Check{{Name: "tmux", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotRunning,
				Summary: "tmux does not run", Detail: "tmux -V: dyld: Library not loaded", Fix: "brew reinstall tmux",
			}}},
		},
		{
			name:   "gh not installed is missing",
			change: func(s *SetupSnapshot) { s.GitHub = Probe{} },
			wantOpen: []Check{{Name: "GitHub", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotFound,
				Summary: "gh is not installed", Detail: "gh: not found on PATH", Fix: "brew install gh",
			}}},
		},
		{
			name:   "gh not signed in is broken",
			change: func(s *SetupSnapshot) { s.GitHub = Probe{State: ProbeBroken, Saw: "no account for github.com"} },
			wantOpen: []Check{{Name: "GitHub", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "gh has no working sign-in for github.com", Detail: "gh auth status: no account for github.com", Fix: "gh auth login --hostname github.com",
			}}},
		},
		{
			name:   "a program that could not be asked is broken, with no guessed fix",
			change: func(s *SetupSnapshot) { s.GitHub = Probe{State: ProbeFailed, Saw: "no answer after 10s"} },
			wantOpen: []Check{{Name: "GitHub", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonCheckFailed,
				Summary: "ng could not check gh", Detail: "gh auth status: no answer after 10s",
			}}},
		},
		{
			name:   "no config file is missing and setup writes it",
			change: func(s *SetupSnapshot) { s.Config.Exists = false },
			wantOpen: []Check{{Name: "Config", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotFound,
				Summary: "ng has no config file", Detail: "/home/dev/.config/ng/config.toml: not found", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{WriteDefaultConfig},
		},
		{
			name: "a config file that cannot be used is broken and setup leaves it alone",
			change: func(s *SetupSnapshot) {
				s.Config = ConfigFile{Path: s.Config.Path, Problem: "config.toml is a link to a file that does not exist"}
			},
			wantOpen: []Check{{Name: "Config", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonUnusable,
				Summary: "ng cannot use its config file", Detail: "config.toml is a link to a file that does not exist",
			}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found := ready
			tt.change(&found)

			plan := PlanSetup(found)

			if got := OpenChecks(plan.Checks); !slices.Equal(got, tt.wantOpen) {
				t.Errorf("open checks = %+v, want %+v", got, tt.wantOpen)
			}
			if !slices.Equal(plan.Actions, tt.wantActions) {
				t.Errorf("actions = %v, want %v", plan.Actions, tt.wantActions)
			}
		})
	}
}

func TestPlanSetup_ListsEveryCheckInOrder(t *testing.T) {
	plan := PlanSetup(SetupSnapshot{})

	var names []string
	for _, check := range plan.Checks {
		names = append(names, check.Name)
	}
	if want := []string{"Docker", "tmux", "GitHub", "Config"}; !slices.Equal(names, want) {
		t.Errorf("checks = %v, want %v", names, want)
	}
}
