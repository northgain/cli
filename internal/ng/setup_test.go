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
		Config:  ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: true, Harnesses: []string{"fake"}, DefaultHarness: "fake"},
		Offered: []string{"fake", "other"},
		KindFiles: []KindFile{
			{Name: "worker/agent.toml", Path: "/home/dev/.config/ng/agents/worker/agent.toml", State: KindFileCurrent},
			{Name: "worker/prompt.md", Path: "/home/dev/.config/ng/agents/worker/prompt.md", State: KindFileEdited},
		},
	}
	tests := []struct {
		name        string
		change      func(*SetupSnapshot)
		wantNotOK   []Check
		wantActions []SetupAction
	}{
		{name: "a ready Mac has nothing open and nothing to do", change: func(*SetupSnapshot) {}},
		{
			name:   "Docker not installed is missing",
			change: func(s *SetupSnapshot) { s.Docker = Probe{} },
			wantNotOK: []Check{{Name: "Docker", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotFound,
				Summary: "docker is not installed", Detail: "docker: not found on PATH", Fix: "brew install --cask docker-desktop",
			}}},
		},
		{
			name: "Docker installed but not answering is broken",
			change: func(s *SetupSnapshot) {
				s.Docker = Probe{State: ProbeBroken, Saw: "Cannot connect to the Docker daemon"}
			},
			wantNotOK: []Check{{Name: "Docker", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotRunning,
				Summary: "Docker is not running", Detail: "docker version: Cannot connect to the Docker daemon", Fix: "open -a Docker",
			}}},
		},
		{
			name:   "tmux not installed is missing",
			change: func(s *SetupSnapshot) { s.Tmux = Probe{} },
			wantNotOK: []Check{{Name: "tmux", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotFound,
				Summary: "tmux is not installed", Detail: "tmux: not found on PATH", Fix: "brew install tmux",
			}}},
		},
		{
			name:   "tmux that fails is broken",
			change: func(s *SetupSnapshot) { s.Tmux = Probe{State: ProbeBroken, Saw: "dyld: Library not loaded"} },
			wantNotOK: []Check{{Name: "tmux", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotRunning,
				Summary: "tmux does not run", Detail: "tmux -V: dyld: Library not loaded", Fix: "brew reinstall tmux",
			}}},
		},
		{
			name:   "gh not installed is missing",
			change: func(s *SetupSnapshot) { s.GitHub = Probe{} },
			wantNotOK: []Check{{Name: "GitHub", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotFound,
				Summary: "gh is not installed", Detail: "gh: not found on PATH", Fix: "brew install gh",
			}}},
		},
		{
			name:   "gh not logged in is broken",
			change: func(s *SetupSnapshot) { s.GitHub = Probe{State: ProbeBroken, Saw: "no account for github.com"} },
			wantNotOK: []Check{{Name: "GitHub", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "gh has no working login for github.com", Detail: "gh auth status: no account for github.com", Fix: "gh auth login --hostname github.com",
			}}},
		},
		{
			name:   "a program that could not be asked is broken, with no guessed fix",
			change: func(s *SetupSnapshot) { s.GitHub = Probe{State: ProbeFailed, Saw: "no answer after 10s"} },
			wantNotOK: []Check{{Name: "GitHub", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonCheckFailed,
				Summary: "ng could not check gh", Detail: "gh auth status: no answer after 10s",
			}}},
		},
		{
			name:   "no config file is missing and setup writes it",
			change: func(s *SetupSnapshot) { s.Config.Exists = false },
			wantNotOK: []Check{{Name: "Config", State: CheckMissing, Diagnostic: Diagnostic{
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
			wantNotOK: []Check{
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
			name:   "no harness added is a warning, and setup does nothing about it",
			change: func(s *SetupSnapshot) { s.Config.Harnesses, s.Harnesses = nil, nil },
			wantNotOK: []Check{{Name: "Harnesses", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityWarning, Reason: ReasonNotFound,
				Summary: "no harness is added, so no agent can start yet", Detail: "/home/dev/.config/ng/config.toml: harnesses is empty", Fix: "ng harness add <harness>",
			}}},
		},
		{
			name:   "no config file yet means no harness added either",
			change: func(s *SetupSnapshot) { s.Config, s.Harnesses = ConfigFile{Path: s.Config.Path}, nil },
			wantNotOK: []Check{
				{Name: "Config", State: CheckMissing, Diagnostic: Diagnostic{
					Severity: SeverityError, Reason: ReasonNotFound,
					Summary: "ng has no config file", Detail: "/home/dev/.config/ng/config.toml: not found", Fix: "ng setup",
				}},
				{Name: "Harnesses", State: CheckMissing, Diagnostic: Diagnostic{
					Severity: SeverityWarning, Reason: ReasonNotFound,
					Summary: "no harness is added, so no agent can start yet", Detail: "/home/dev/.config/ng/config.toml: harnesses is empty", Fix: "ng harness add <harness>",
				}},
			},
			wantActions: []SetupAction{WriteDefaultConfig},
		},
		{
			name: "an added harness ng does not have is an error, fixed by removing it",
			change: func(s *SetupSnapshot) {
				s.Config.Harnesses, s.Harnesses = []string{"nope", "fake"}, append([]HarnessFound{{ID: "nope"}}, s.Harnesses...)
			},
			wantNotOK: []Check{{Name: "nope", Group: "Harnesses", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonUnusable,
				Summary: `ng has no harness named "nope"`, Detail: `/home/dev/.config/ng/config.toml: harnesses holds "nope"; ng has fake, other`,
				Fix: "ng harness rm nope",
			}}},
		},
		{
			name: "an added name that is not a plain ID gets no fix, since it would need quoting",
			change: func(s *SetupSnapshot) {
				s.Config.Harnesses, s.Harnesses = []string{"No Pe", "fake"}, append([]HarnessFound{{ID: "No Pe"}}, s.Harnesses...)
			},
			wantNotOK: []Check{{Name: "No Pe", Group: "Harnesses", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonUnusable,
				Summary: `ng has no harness named "No Pe"`, Detail: `/home/dev/.config/ng/config.toml: harnesses holds "No Pe"; ng has fake, other`,
			}}},
		},
		{
			name:   "a harness with no stored login is a warning that names its login command",
			change: func(s *SetupSnapshot) { s.Harnesses[0].Logins[0].Credential = CredentialMissing },
			wantNotOK: []Check{{Name: "Fake", Group: "Harnesses", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityWarning, Reason: ReasonNotAuthenticated,
				Summary: "Fake is not logged in", Detail: "the Keychain holds no Fake login", Fix: "ng harness login fake",
			}}},
		},
		{
			name: "a malformed stored login is a warning that names its login command",
			change: func(s *SetupSnapshot) {
				s.Harnesses[0].Logins[0] = LoginFound{Provider: "acme", Credential: CredentialMalformed, Problem: "the token does not start with tok-"}
			},
			wantNotOK: []Check{{Name: "Fake", Group: "Harnesses", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityWarning, Reason: ReasonNotAuthenticated,
				Summary: "the stored Fake acme login is malformed", Detail: "the token does not start with tok-", Fix: "ng harness login fake",
			}}},
		},
		{
			name: "a malformed login beside a good one is ready, because one good login is enough",
			change: func(s *SetupSnapshot) {
				s.Harnesses[0].Logins = append(s.Harnesses[0].Logins, LoginFound{Provider: "other", Credential: CredentialMalformed, Problem: "too short"})
			},
		},
		{
			name: "an unreadable login beside a good one is ready, because one good login is enough",
			change: func(s *SetupSnapshot) {
				s.Harnesses[0].Logins = append(s.Harnesses[0].Logins, LoginFound{Provider: "other", Credential: CredentialUnknown, Problem: "locked"})
			},
		},
		{
			name: "one stored login of several providers is enough",
			change: func(s *SetupSnapshot) {
				s.Harnesses[0].Logins = append(s.Harnesses[0].Logins, LoginFound{Provider: "other"})
			},
		},
		{
			name: "a login ng could not read is a warning, with no guessed fix",
			change: func(s *SetupSnapshot) {
				s.Harnesses[0].Logins[0] = LoginFound{Provider: "acme", Credential: CredentialUnknown, Problem: "keychain: read fake.acme: User interaction is not allowed."}
			},
			wantNotOK: []Check{{Name: "Fake", Group: "Harnesses", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityWarning, Reason: ReasonCheckFailed,
				Summary: "ng could not check the Fake acme login", Detail: "keychain: read fake.acme: User interaction is not allowed.",
			}}},
		},
		{
			name: "a harness with no login beside a ready one is a warning, and the ready one stays ok",
			change: func(s *SetupSnapshot) {
				s.Config.Harnesses = []string{"fake", "other"}
				s.Harnesses = append(s.Harnesses, HarnessFound{ID: "other", Name: "Other", Logins: []LoginFound{{Provider: "acme"}}})
			},
			wantNotOK: []Check{{Name: "Other", Group: "Harnesses", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityWarning, Reason: ReasonNotAuthenticated,
				Summary: "Other is not logged in", Detail: "the Keychain holds no Other login", Fix: "ng harness login other",
			}}},
		},
		{
			name: "no default harness is a warning that names the command that sets one",
			change: func(s *SetupSnapshot) {
				s.Config.DefaultHarness, s.Harnesses[0].Default = "", false
			},
			wantNotOK: []Check{{Name: "Default", Group: "Harnesses", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityWarning, Reason: ReasonNotFound,
				Summary: "no harness is the default", Detail: "/home/dev/.config/ng/config.toml: default_harness is empty", Fix: "ng harness default <harness>",
			}}},
		},
		{
			name: "a default harness that is not added is a warning",
			change: func(s *SetupSnapshot) {
				s.Config.DefaultHarness, s.Harnesses[0].Default = "other", false
			},
			wantNotOK: []Check{{Name: "Default", Group: "Harnesses", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityWarning, Reason: ReasonUnusable,
				Summary: "the default harness is not an added harness ng supports",
				Detail:  `/home/dev/.config/ng/config.toml: default_harness is "other"`, Fix: "ng harness default <harness>",
			}}},
		},
		{
			name: "a default harness ng does not support is a warning beside the harness's own error",
			change: func(s *SetupSnapshot) {
				s.Config.Harnesses, s.Config.DefaultHarness = []string{"nope"}, "nope"
				s.Harnesses = []HarnessFound{{ID: "nope", Default: true}}
			},
			wantNotOK: []Check{
				{Name: "nope", Group: "Harnesses", State: CheckBroken, Diagnostic: Diagnostic{
					Severity: SeverityError, Reason: ReasonUnusable,
					Summary: `ng has no harness named "nope"`, Detail: `/home/dev/.config/ng/config.toml: harnesses holds "nope"; ng has fake, other`,
					Fix: "ng harness rm nope",
				}},
				{Name: "Default", Group: "Harnesses", State: CheckBroken, Diagnostic: Diagnostic{
					Severity: SeverityWarning, Reason: ReasonUnusable,
					Summary: "the default harness is not an added harness ng supports",
					Detail:  `/home/dev/.config/ng/config.toml: default_harness is "nope"`, Fix: "ng harness default <harness>",
				}},
			},
		},
		{
			name:   "a missing kind file is written",
			change: func(s *SetupSnapshot) { s.KindFiles[1].State = KindFileMissing },
			wantNotOK: []Check{{Name: "worker/prompt.md", Group: "Agents", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotFound,
				Summary: "ng has no worker/prompt.md", Detail: "/home/dev/.config/ng/agents/worker/prompt.md: not found", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{WriteKindFile},
		},
		{
			name:   "a kind file an older ng wrote is updated",
			change: func(s *SetupSnapshot) { s.KindFiles[0].State = KindFileOutdated },
			wantNotOK: []Check{{Name: "worker/agent.toml", Group: "Agents", State: CheckOutdated, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonOutdated,
				Summary: "worker/agent.toml is from an older ng",
				Detail:  "/home/dev/.config/ng/agents/worker/agent.toml: ng ships a newer one, and this one was never edited", Fix: "ng setup",
			}}},
			wantActions: []SetupAction{UpdateKindFile},
		},
		{
			name: "every kind file that needs it gets its own action, in order",
			change: func(s *SetupSnapshot) {
				s.KindFiles[0].State, s.KindFiles[1].State = KindFileOutdated, KindFileMissing
				s.Config = ConfigFile{Path: s.Config.Path}
				s.Harnesses = nil
			},
			wantNotOK: []Check{
				{Name: "Config", State: CheckMissing, Diagnostic: Diagnostic{
					Severity: SeverityError, Reason: ReasonNotFound,
					Summary: "ng has no config file", Detail: "/home/dev/.config/ng/config.toml: not found", Fix: "ng setup",
				}},
				{Name: "worker/agent.toml", Group: "Agents", State: CheckOutdated, Diagnostic: Diagnostic{
					Severity: SeverityError, Reason: ReasonOutdated,
					Summary: "worker/agent.toml is from an older ng",
					Detail:  "/home/dev/.config/ng/agents/worker/agent.toml: ng ships a newer one, and this one was never edited", Fix: "ng setup",
				}},
				{Name: "worker/prompt.md", Group: "Agents", State: CheckMissing, Diagnostic: Diagnostic{
					Severity: SeverityError, Reason: ReasonNotFound,
					Summary: "ng has no worker/prompt.md", Detail: "/home/dev/.config/ng/agents/worker/prompt.md: not found", Fix: "ng setup",
				}},
				{Name: "Harnesses", State: CheckMissing, Diagnostic: Diagnostic{
					Severity: SeverityWarning, Reason: ReasonNotFound,
					Summary: "no harness is added, so no agent can start yet", Detail: "/home/dev/.config/ng/config.toml: harnesses is empty", Fix: "ng harness add <harness>",
				}},
			},
			wantActions: []SetupAction{WriteDefaultConfig, UpdateKindFile, WriteKindFile},
		},
		{
			name: "a kind file ng cannot use is an error, and setup leaves it alone",
			change: func(s *SetupSnapshot) {
				s.KindFiles[0] = KindFile{Name: "worker/agent.toml", State: KindFileEdited, Problem: "agent.toml: ng does not know the key nope"}
			},
			wantNotOK: []Check{{Name: "worker/agent.toml", Group: "Agents", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonUnusable,
				Summary: "ng cannot use worker/agent.toml", Detail: "agent.toml: ng does not know the key nope",
			}}},
		},
		{
			name: "kind files ng could not look for are one error",
			change: func(s *SetupSnapshot) {
				s.KindFiles, s.KindsProblem = nil, "the home directory is not known"
			},
			wantNotOK: []Check{{Name: "Agents", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonCheckFailed,
				Summary: "ng could not check the files of its agent kinds", Detail: "the home directory is not known",
			}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found := ready
			// Each case gets its own harness and kind files, since a change writes into them.
			found.Harnesses = []HarnessFound{{ID: "fake", Name: "Fake", Default: true, Logins: []LoginFound{{Provider: "acme", Credential: CredentialStored}}}}
			found.KindFiles = slices.Clone(ready.KindFiles)
			tt.change(&found)

			plan := PlanSetup(found)

			if got := NotOK(plan.Checks); !reflect.DeepEqual(got, tt.wantNotOK) {
				t.Errorf("checks not ok = %+v, want %+v", got, tt.wantNotOK)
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
			{ID: "one", Name: "One", Default: true, Logins: []LoginFound{{Provider: "acme", Credential: CredentialStored}}},
			{ID: "two", Name: "Two", Logins: []LoginFound{
				{Provider: "acme", Credential: CredentialStored}, {Provider: "zeta"}, {Provider: "omni", Credential: CredentialStored},
			}},
		},
	}

	checks := PlanSetup(found).Checks[4:]

	want := []Check{
		{Name: "One", Group: "Harnesses", State: CheckOK, LoggedIn: []string{"acme"}},
		{Name: "Two", Group: "Harnesses", State: CheckOK, LoggedIn: []string{"acme", "omni"}},
		{Name: "Default", Group: "Harnesses", State: CheckOK, Default: "one"},
	}
	if !reflect.DeepEqual(checks, want) {
		t.Errorf("harness checks = %+v, want %+v", checks, want)
	}
}

func TestPlanSetup_ConfigWrittenInThisRunIsOkAndSaysWhere(t *testing.T) {
	found := SetupSnapshot{Config: ConfigFile{Path: "/home/dev/.config/ng/config.toml", Exists: true}, WroteConfig: true}

	got := PlanSetup(found).Checks[3]

	if want := (Check{Name: "Config", State: CheckOK, Wrote: "/home/dev/.config/ng/config.toml"}); !reflect.DeepEqual(got, want) {
		t.Errorf("config check = %+v, want %+v", got, want)
	}
}

func TestPlanSetup_KindFileChangedInThisRunIsOkAndSaysWhere(t *testing.T) {
	found := SetupSnapshot{KindFiles: []KindFile{
		{Name: "worker/agent.toml", Path: "/agents/worker/agent.toml", State: KindFileCurrent, Applied: WriteKindFile},
		{Name: "worker/prompt.md", Path: "/agents/worker/prompt.md", State: KindFileCurrent, Applied: UpdateKindFile},
	}}

	plan := PlanSetup(found)

	want := []Check{
		{Name: "worker/agent.toml", Group: "Agents", State: CheckOK, Wrote: "/agents/worker/agent.toml"},
		{Name: "worker/prompt.md", Group: "Agents", State: CheckOK, Updated: "/agents/worker/prompt.md"},
	}
	if got := plan.Checks[4:6]; !reflect.DeepEqual(got, want) {
		t.Errorf("kind file checks = %+v, want %+v", got, want)
	}
	if len(plan.Actions) != 1 || plan.Actions[0] != WriteDefaultConfig {
		t.Errorf("actions = %v, want only the config written, since the kind files are current", plan.Actions)
	}
}

func TestOpenChecks_LeavesOutWarnings(t *testing.T) {
	broken := Check{Name: "Docker", State: CheckBroken, Diagnostic: Diagnostic{Severity: SeverityError}}
	warning := Check{Name: "Fake", State: CheckMissing, Diagnostic: Diagnostic{Severity: SeverityWarning}}

	open := OpenChecks([]Check{{Name: "tmux", State: CheckOK}, broken, warning})

	if want := []Check{broken}; !reflect.DeepEqual(open, want) {
		t.Errorf("open checks = %+v, want %+v", open, want)
	}
}

func TestHarnessActions_OffersWhatTheHarnessAllows(t *testing.T) {
	stored := LoginFound{Provider: "acme", Credential: CredentialStored}
	missing := LoginFound{Provider: "zeta"}
	tests := []struct {
		name  string
		found HarnessFound
		added bool
		want  []HarnessAction
	}{
		{name: "a harness not added can only be added", found: HarnessFound{ID: "fake", Name: "Fake"}, want: []HarnessAction{AddHarness}},
		{name: "a harness ng does not support offers nothing", found: HarnessFound{ID: "nope"}, added: true},
		{name: "an added harness with no stored login offers Log in and Remove", found: HarnessFound{ID: "fake", Name: "Fake", Default: true, Logins: []LoginFound{missing}}, added: true, want: []HarnessAction{LoginHarness, RemoveHarness}},
		{name: "an added harness with a login offers Log in, Log out and Remove", found: HarnessFound{ID: "fake", Name: "Fake", Default: true, Logins: []LoginFound{stored, missing}}, added: true, want: []HarnessAction{LoginHarness, LogoutHarness, RemoveHarness}},
		{name: "an added harness with no provider offers only Remove", found: HarnessFound{ID: "fake", Name: "Fake", Default: true}, added: true, want: []HarnessAction{RemoveHarness}},
		{name: "an added harness that is not the default offers Make default before Remove", found: HarnessFound{ID: "fake", Name: "Fake", Logins: []LoginFound{stored}}, added: true, want: []HarnessAction{LoginHarness, LogoutHarness, MakeDefaultHarness, RemoveHarness}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HarnessActions(tt.found, tt.added); !slices.Equal(got, tt.want) {
				t.Errorf("HarnessActions = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLogoutProviders_CountsEveryLoginThatMayBeStored(t *testing.T) {
	found := HarnessFound{Logins: []LoginFound{
		{Provider: "good", Credential: CredentialStored},
		{Provider: "none"},
		{Provider: "bad", Credential: CredentialMalformed},
		{Provider: "locked", Credential: CredentialUnknown},
	}}

	if got, want := LogoutProviders(found), []string{"good", "bad", "locked"}; !slices.Equal(got, want) {
		t.Errorf("LogoutProviders = %v, want %v", got, want)
	}
}

func TestJudgeLogin(t *testing.T) {
	provider := Provider{ID: "acme", Credential: "a test key", Prefix: "tok-"}
	tests := []struct {
		name   string
		value  string
		stored bool
		want   LoginFound
	}{
		{name: "nothing stored is missing", want: LoginFound{Provider: "acme"}},
		{name: "a login of the provider's shape is stored", value: "tok-abc", stored: true, want: LoginFound{Provider: "acme", Credential: CredentialStored}},
		{
			name: "a login of another shape is malformed and says why", value: "abc", stored: true,
			want: LoginFound{Provider: "acme", Credential: CredentialMalformed, Problem: "it is not a test key, which starts with tok- and holds only letters, digits, - and _"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := JudgeLogin(provider, NewSecret(tt.value), tt.stored); got != tt.want {
				t.Errorf("JudgeLogin = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestAgentLoginProblems(t *testing.T) {
	good := LoginFound{Provider: "acme", Credential: CredentialStored}
	bad := LoginFound{Provider: "zeta", Credential: CredentialMalformed, Problem: "too short"}
	tests := []struct {
		name   string
		logins []LoginFound
		needs  string
		want   []Diagnostic
	}{
		{name: "a good login alone is no problem", logins: []LoginFound{good}},
		{
			name: "no login is an error saying there is none", logins: []LoginFound{{Provider: "acme"}},
			want: []Diagnostic{{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "Fake is not logged in", Detail: "the Keychain holds no Fake login", Fix: "ng harness login fake",
			}},
		},
		{
			name: "a malformed login with no good one is an error naming it and its login", logins: []LoginFound{{Provider: "acme"}, bad},
			want: []Diagnostic{{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "the stored Fake zeta login is malformed", Detail: "too short", Fix: "ng harness login fake zeta",
			}},
		},
		{
			name: "a malformed login beside a good one is a warning that the agent is made without it", logins: []LoginFound{good, bad},
			want: []Diagnostic{{
				Severity: SeverityWarning, Reason: ReasonNotAuthenticated,
				Summary: "the stored Fake zeta login is malformed",
				Detail:  "too short; the agent is made without it, and gets it only once removed and started again",
				Fix:     "ng harness login fake zeta",
			}},
		},
		{
			name: "a malformed login the model needs is an error, even beside a good one", logins: []LoginFound{good, bad}, needs: "zeta",
			want: []Diagnostic{{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "the stored Fake zeta login is malformed", Detail: "too short; the agent's model needs it", Fix: "ng harness login fake zeta",
			}},
		},
		{
			name: "a missing login the model needs is an error, even beside a good one", logins: []LoginFound{good, {Provider: "zeta"}}, needs: "zeta",
			want: []Diagnostic{{
				Severity: SeverityError, Reason: ReasonNotAuthenticated,
				Summary: "Fake has no zeta login, which the agent's model needs", Detail: "the Keychain holds no Fake zeta login", Fix: "ng harness login fake zeta",
			}},
		},
		{name: "a missing login the model does not need is no problem", logins: []LoginFound{good, {Provider: "zeta"}}, needs: "acme"},
		{
			name: "a malformed login beside a good one the model needs is a warning", logins: []LoginFound{good, bad}, needs: "acme",
			want: []Diagnostic{{
				Severity: SeverityWarning, Reason: ReasonNotAuthenticated,
				Summary: "the stored Fake zeta login is malformed",
				Detail:  "too short; the agent is made without it, and gets it only once removed and started again",
				Fix:     "ng harness login fake zeta",
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := AgentLoginProblems(HarnessFound{ID: "fake", Name: "Fake", Logins: tt.logins}, tt.needs)

			if !slices.Equal(got, tt.want) {
				t.Errorf("AgentLoginProblems = %+v, want %+v", got, tt.want)
			}
		})
	}
}
