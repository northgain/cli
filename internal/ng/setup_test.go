package ng

import (
	"reflect"
	"slices"
	"testing"
)

func TestPlanSetup(t *testing.T) {
	working := Probe{State: ProbeWorking, Saw: "1.2.3"}
	ready := SetupSnapshot{
		Docker:  working,
		Tmux:    working,
		GitHub:  working,
		Config:  ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: true, Harnesses: []string{"fake"}},
		Offered: []string{"fake", "other"},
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
			name:   "gh not logged in is broken",
			change: func(s *SetupSnapshot) { s.GitHub = Probe{State: ProbeBroken, Saw: "no account for github.com"} },
			wantOpen: []Check{{Name: "GitHub", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "gh has no working login for github.com", Detail: "gh auth status: no account for github.com", Fix: "gh auth login --hostname github.com",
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
				{Name: "Harnesses", State: CheckBroken, Diagnostic: Diagnostic{
					Severity: SeverityError, Reason: ReasonCheckFailed,
					Summary: "ng could not check the harnesses", Detail: "the config file that adds them cannot be used",
				}},
			},
		},
		{
			name:   "no harness added is missing and setup asks for one, then logs in",
			change: func(s *SetupSnapshot) { s.Config.Harnesses, s.Harnesses = nil, nil },
			wantOpen: []Check{{Name: "Harnesses", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotFound,
				Summary: "no harness is added", Detail: "/home/dev/.config/ng/config.toml: harnesses is empty", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{AddHarness, Login},
		},
		{
			name:   "no config file yet means no harness added either",
			change: func(s *SetupSnapshot) { s.Config, s.Harnesses = ConfigFile{Path: s.Config.Path}, nil },
			wantOpen: []Check{
				{Name: "Config", State: CheckMissing, Diagnostic: Diagnostic{
					Severity: SeverityError, Reason: ReasonNotFound,
					Summary: "ng has no config file", Detail: "/home/dev/.config/ng/config.toml: not found", Fix: "ng setup",
				}},
				{Name: "Harnesses", State: CheckMissing, Diagnostic: Diagnostic{
					Severity: SeverityError, Reason: ReasonNotFound,
					Summary: "no harness is added", Detail: "/home/dev/.config/ng/config.toml: harnesses is empty", Fix: "ng setup",
				}},
			},
			wantActions: []SetupAction{WriteDefaultConfig, AddHarness, Login},
		},
		{
			name: "an added harness ng does not have is broken, with no guessed fix",
			change: func(s *SetupSnapshot) {
				s.Config.Harnesses, s.Harnesses = []string{"nope"}, []HarnessFound{{ID: "nope"}}
			},
			wantOpen: []Check{{Name: "nope", Group: "Harnesses", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonUnusable,
				Summary: `ng has no harness named "nope"`, Detail: `/home/dev/.config/ng/config.toml: harnesses holds "nope"; ng has fake, other`,
			}}},
		},
		{
			name:   "a harness with no stored login is missing and setup logs in",
			change: func(s *SetupSnapshot) { s.Harnesses[0].Logins[0].Credential = CredentialMissing },
			wantOpen: []Check{{Name: "Fake", Group: "Harnesses", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "Fake is not logged in", Detail: "the Keychain holds no Fake login", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{Login},
		},
		{
			name: "a malformed stored login is broken and setup logs in again",
			change: func(s *SetupSnapshot) {
				s.Harnesses[0].Logins[0] = LoginFound{Provider: "acme", Credential: CredentialMalformed, Problem: "the token does not start with tok-"}
			},
			wantOpen: []Check{{Name: "Fake", Group: "Harnesses", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "the stored Fake acme login is malformed", Detail: "the token does not start with tok-", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{Login},
		},
		{
			name: "a malformed login beside a good one is still broken",
			change: func(s *SetupSnapshot) {
				s.Harnesses[0].Logins = append(s.Harnesses[0].Logins, LoginFound{Provider: "other", Credential: CredentialMalformed, Problem: "too short"})
			},
			wantOpen: []Check{{Name: "Fake", Group: "Harnesses", State: CheckBroken, LoggedIn: []string{"acme"}, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "the stored Fake other login is malformed", Detail: "too short", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{Login},
		},
		{
			name: "one stored login of several providers is enough",
			change: func(s *SetupSnapshot) {
				s.Harnesses[0].Logins = append(s.Harnesses[0].Logins, LoginFound{Provider: "other"})
			},
		},
		{
			name: "a login ng could not read is broken, with no guessed fix and nothing to do",
			change: func(s *SetupSnapshot) {
				s.Harnesses[0].Logins[0] = LoginFound{Provider: "acme", Credential: CredentialUnknown, Problem: "keychain: read fake.acme: User interaction is not allowed."}
			},
			wantOpen: []Check{{Name: "Fake", Group: "Harnesses", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonCheckFailed,
				Summary: "ng could not check the Fake acme login", Detail: "keychain: read fake.acme: User interaction is not allowed.",
			}}},
		},
		{
			name: "a login that failed says why",
			change: func(s *SetupSnapshot) {
				s.Harnesses[0].Logins[0].Credential, s.Harnesses[0].Failed = CredentialMissing, "log in: run fake: not found on PATH"
			},
			wantOpen: []Check{{Name: "Fake", Group: "Harnesses", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "Fake login failed", Detail: "log in: run fake: not found on PATH", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{Login},
		},
		{
			name: "a login that failed for a harness added in the same run says why, not that none is added",
			change: func(s *SetupSnapshot) {
				s.Config.Harnesses = nil
				s.Harnesses = []HarnessFound{{ID: "fake", Name: "Fake", Logins: []LoginFound{{Provider: "acme"}}, Failed: "log in: fake exited with status 1"}}
			},
			wantOpen: []Check{{Name: "Fake", Group: "Harnesses", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "Fake login failed", Detail: "log in: fake exited with status 1", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{AddHarness, Login},
		},
		{
			name: "a harness logged in but not added says why, with no fix",
			change: func(s *SetupSnapshot) {
				s.Config.Harnesses = nil
				s.Harnesses[0].NotAdded = "add a harness: config.toml: read-only"
			},
			wantOpen: []Check{{Name: "Fake", Group: "Harnesses", State: CheckMissing, LoggedIn: []string{"acme"}, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonUnusable,
				Summary: "Fake is logged in but could not be added", Detail: "add a harness: config.toml: read-only",
			}}},
			wantActions: []SetupAction{AddHarness, Login},
		},
		{
			name: "a login that failed over a malformed one is still broken",
			change: func(s *SetupSnapshot) {
				s.Harnesses[0].Logins[0].Credential, s.Harnesses[0].Failed = CredentialMalformed, "log in: fake exited with status 1"
			},
			wantOpen: []Check{{Name: "Fake", Group: "Harnesses", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "Fake login failed", Detail: "log in: fake exited with status 1", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{Login},
		},
		{
			name: "only the harness that needs it is logged in, and the ready one stays ok",
			change: func(s *SetupSnapshot) {
				s.Config.Harnesses = []string{"fake", "other"}
				s.Harnesses = append(s.Harnesses, HarnessFound{ID: "other", Name: "Other", Logins: []LoginFound{{Provider: "acme"}}})
			},
			wantOpen: []Check{{Name: "Other", Group: "Harnesses", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "Other is not logged in", Detail: "the Keychain holds no Other login", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{Login},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found := ready
			// Each case gets its own harness, since a change writes into it.
			found.Harnesses = []HarnessFound{{ID: "fake", Name: "Fake", Logins: []LoginFound{{Provider: "acme", Credential: CredentialStored}}}}
			tt.change(&found)

			plan := PlanSetup(found)

			if got := OpenChecks(plan.Checks); !reflect.DeepEqual(got, tt.wantOpen) {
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
	if want := []string{"Docker", "tmux", "GitHub", "Config", "Harnesses"}; !slices.Equal(names, want) {
		t.Errorf("checks = %v, want %v", names, want)
	}
}

func TestPlanSetup_ListsEachAddedHarnessUnderOneGroupWithItsLogins(t *testing.T) {
	found := SetupSnapshot{
		Config: ConfigFile{Exists: true, Harnesses: []string{"one", "two"}},
		Harnesses: []HarnessFound{
			{ID: "one", Name: "One", Logins: []LoginFound{{Provider: "acme", Credential: CredentialStored}}},
			{ID: "two", Name: "Two", Logins: []LoginFound{
				{Provider: "acme", Credential: CredentialStored}, {Provider: "zeta"}, {Provider: "omni", Credential: CredentialStored},
			}},
		},
	}

	checks := PlanSetup(found).Checks[4:]

	want := []Check{
		{Name: "One", Group: "Harnesses", State: CheckOK, LoggedIn: []string{"acme"}, Note: "logged in to acme"},
		{Name: "Two", Group: "Harnesses", State: CheckOK, LoggedIn: []string{"acme", "omni"}, Note: "logged in to acme, omni"},
	}
	if !reflect.DeepEqual(checks, want) {
		t.Errorf("harness checks = %+v, want %+v", checks, want)
	}
}

func TestPlanSetup_ConfigWrittenInThisRunIsOkAndSaysWhere(t *testing.T) {
	found := SetupSnapshot{Config: ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: true, Written: true}}

	got := PlanSetup(found).Checks[3]

	if want := (Check{Name: "Config", State: CheckOK, Note: "wrote /home/dev/.config/ng/config.toml"}); !reflect.DeepEqual(got, want) {
		t.Errorf("config check = %+v, want %+v", got, want)
	}
}

func TestLoginProvider(t *testing.T) {
	tests := []struct {
		name   string
		logins []LoginFound
		want   string
		wantOK bool
	}{
		{name: "the only provider", logins: []LoginFound{{Provider: "acme"}}, want: "acme", wantOK: true},
		{name: "the malformed one of several", logins: []LoginFound{{Provider: "acme"}, {Provider: "zeta", Credential: CredentialMalformed}}, want: "zeta", wantOK: true},
		{name: "none of several, so the user picks", logins: []LoginFound{{Provider: "acme"}, {Provider: "zeta"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := LoginProvider(HarnessFound{Logins: tt.logins})

			if got != tt.want || ok != tt.wantOK {
				t.Errorf("LoginProvider = %q, %t, want %q, %t", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}
