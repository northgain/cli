package ng

import (
	"slices"
	"testing"
)

func TestPlanSetup(t *testing.T) {
	working := Probe{State: ProbeWorking, Saw: "1.2.3"}
	ready := SetupSnapshot{
		Docker:  working,
		Tmux:    working,
		GitHub:  working,
		Config:  ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: true, Harness: "fake"},
		Harness: HarnessFound{Name: "Fake", Offered: []string{"fake", "other"}, Credential: CredentialStored},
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
			wantOpen: []Check{
				{Name: "Config", State: CheckBroken, Diagnostic: Diagnostic{
					Severity: SeverityError, Reason: ReasonUnusable,
					Summary: "ng cannot use its config file", Detail: "config.toml is a link to a file that does not exist",
				}},
				{Name: "Harness", State: CheckBroken, Diagnostic: Diagnostic{
					Severity: SeverityError, Reason: ReasonCheckFailed,
					Summary: "ng could not check the harness", Detail: "the config file that picks it cannot be used",
				}},
			},
		},
		{
			name:   "no harness picked is missing and setup asks for one, then signs in",
			change: func(s *SetupSnapshot) { s.Config.Harness, s.Harness = "", HarnessFound{Offered: []string{"fake"}} },
			wantOpen: []Check{{Name: "Harness", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotFound,
				Summary: "no harness is picked", Detail: "/home/dev/.config/ng/config.toml: harness is not set", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{PickHarness, SignIn},
		},
		{
			name: "no config file yet means no harness picked either",
			change: func(s *SetupSnapshot) {
				s.Config, s.Harness = ConfigFile{Path: s.Config.Path}, HarnessFound{Offered: []string{"fake"}}
			},
			wantOpen: []Check{
				{Name: "Config", State: CheckMissing, Diagnostic: Diagnostic{
					Severity: SeverityError, Reason: ReasonNotFound,
					Summary: "ng has no config file", Detail: "/home/dev/.config/ng/config.toml: not found", Fix: "ng setup",
				}},
				{Name: "Harness", State: CheckMissing, Diagnostic: Diagnostic{
					Severity: SeverityError, Reason: ReasonNotFound,
					Summary: "no harness is picked", Detail: "/home/dev/.config/ng/config.toml: harness is not set", Fix: "ng setup",
				}},
			},
			wantActions: []SetupAction{WriteDefaultConfig, PickHarness, SignIn},
		},
		{
			name: "a picked harness ng does not have is broken, with no guessed fix",
			change: func(s *SetupSnapshot) {
				s.Config.Harness, s.Harness = "nope", HarnessFound{Offered: []string{"fake", "other"}}
			},
			wantOpen: []Check{{Name: "Harness", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonUnusable,
				Summary: `ng has no harness named "nope"`, Detail: `/home/dev/.config/ng/config.toml: harness = "nope"; ng has fake, other`,
			}}},
		},
		{
			name:   "a picked harness with no stored credential is missing and setup signs in",
			change: func(s *SetupSnapshot) { s.Harness.Credential = CredentialMissing },
			wantOpen: []Check{{Name: "Harness", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "Fake is not signed in", Detail: "the Keychain holds no Fake sign-in", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{SignIn},
		},
		{
			name: "a malformed stored credential is broken and setup signs in again",
			change: func(s *SetupSnapshot) {
				s.Harness.Credential, s.Harness.Problem = CredentialMalformed, "the token does not start with tok-"
			},
			wantOpen: []Check{{Name: "Harness", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "the stored Fake sign-in is malformed", Detail: "the token does not start with tok-", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{SignIn},
		},
		{
			name: "a credential ng could not read is broken, with no guessed fix and nothing to do",
			change: func(s *SetupSnapshot) {
				s.Harness.Credential, s.Harness.Problem = CredentialUnknown, "keychain: read fake: User interaction is not allowed."
			},
			wantOpen: []Check{{Name: "Harness", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonCheckFailed,
				Summary: "ng could not check the Fake sign-in", Detail: "keychain: read fake: User interaction is not allowed.",
			}}},
		},
		{
			name: "a sign-in that failed says why",
			change: func(s *SetupSnapshot) {
				s.Harness.Credential, s.Harness.Failed = CredentialMissing, "sign in: run fake: not found on PATH"
			},
			wantOpen: []Check{{Name: "Harness", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "Fake sign-in failed", Detail: "sign in: run fake: not found on PATH", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{SignIn},
		},
		{
			name: "a sign-in that failed for a harness picked in the same run says why, not that none is picked",
			change: func(s *SetupSnapshot) {
				s.Config.Harness, s.Harness = "", HarnessFound{Name: "Fake", Failed: "sign in: fake exited with status 1"}
			},
			wantOpen: []Check{{Name: "Harness", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "Fake sign-in failed", Detail: "sign in: fake exited with status 1", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{PickHarness, SignIn},
		},
		{
			name: "a sign-in that failed over a malformed credential is still broken",
			change: func(s *SetupSnapshot) {
				s.Harness.Credential, s.Harness.Failed = CredentialMalformed, "sign in: fake exited with status 1"
			},
			wantOpen: []Check{{Name: "Harness", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "Fake sign-in failed", Detail: "sign in: fake exited with status 1", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{SignIn},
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
	if want := []string{"Docker", "tmux", "GitHub", "Config", "Harness"}; !slices.Equal(names, want) {
		t.Errorf("checks = %v, want %v", names, want)
	}
}
