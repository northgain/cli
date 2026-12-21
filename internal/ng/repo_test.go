package ng

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestParseRepo(t *testing.T) {
	tests := []struct {
		name    string
		address string
		want    string
	}{
		{name: "an https URL", address: "https://github.com/northgain/cli", want: "github.com/northgain/cli"},
		{name: "an https URL ending .git and a slash", address: "https://github.com/northgain/cli.git/", want: "github.com/northgain/cli"},
		{name: "an ssh address", address: "git@github.com:northgain/cli.git", want: "github.com/northgain/cli"},
		{name: "an ssh URL with a port", address: "ssh://git@GitHub.com:2222/northgain/cli.git", want: "github.com/northgain/cli"},
		{name: "a path of more than two parts", address: "https://gitlab.example.test/team/sub/app", want: "gitlab.example.test/team/sub/app"},
		{name: "a path whose case is kept", address: "https://github.com/NorthGain/CLI", want: "github.com/NorthGain/CLI"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseRepo(tt.address)
			if err != nil {
				t.Fatalf("ParseRepo(%q): %v", tt.address, err)
			}
			if want := (Repo{URL: tt.address, Name: tt.want}); got != want {
				t.Errorf("ParseRepo(%q) = %+v, want %+v", tt.address, got, want)
			}
		})
	}
}

func TestParseRepo_RefusesAnAddressItCannotName(t *testing.T) {
	tests := []struct {
		name    string
		address string
		want    string
	}{
		{name: "nothing", address: "", want: "must be the address of a git repo"},
		{name: "an option", address: "--upload-pack=evil", want: "must be the address of a git repo"},
		{name: "a space before it", address: " https://github.com/northgain/cli", want: "must be the address of a git repo"},
		{name: "a token", address: "https://ghp_abc123@github.com/northgain/cli", want: "password or token"},
		{name: "a password", address: "https://dev:hunter2@github.com/northgain/cli", want: "password or token"},
		{name: "a path on this Mac", address: "/srv/git/cli.git", want: "https or ssh address"},
		{name: "a file URL", address: "file:///srv/git/cli.git", want: "https or ssh address"},
		{name: "an http URL", address: "http://github.com/northgain/cli", want: "https or ssh address"},
		{name: "no path", address: "https://github.com", want: "https or ssh address"},
		{name: "a path that climbs", address: "https://github.com/northgain/../cli", want: "https or ssh address"},
		{name: "a hidden folder", address: "git@github.com:northgain/.cli", want: "https or ssh address"},
		{name: "an empty folder", address: "https://github.com/northgain//cli", want: "https or ssh address"},
		{name: "a folder ending .git before the last", address: "ssh://git@example.test/srv/a.git/b", want: "https or ssh address"},
		{name: "a query", address: "https://github.com/northgain/cli?x=1", want: "https or ssh address"},
		{name: "a shell character in the user", address: "ssh://g;t@github.com/northgain/cli", want: "https or ssh address"},
		{name: "a user that reads as an option", address: "ssh://-oProxyCommand@github.com/northgain/cli", want: "https or ssh address"},
		{name: "an scp-style user that reads as an option", address: "-o@github.com:northgain/cli", want: "address of a git repo"},
		{name: "a port that is not a number", address: "ssh://github.com:x/northgain/cli", want: "https or ssh address"},
		{name: "a host with a space", address: "https://git hub.com/northgain/cli", want: "https or ssh address"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseRepo(tt.address)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ParseRepo(%q) = %v, want an error saying %q", tt.address, err, tt.want)
			}
			for _, secret := range []string{"ghp_abc123", "hunter2"} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("error = %q, want it not to repeat %q", err, secret)
				}
			}
		})
	}
}

func TestRepo_MirrorIsUnderItsHostAndPath(t *testing.T) {
	repo := Repo{URL: "git@github.com:northgain/cli.git", Name: "github.com/northgain/cli"}

	if got, want := repo.Mirror("/home/dev/.cache/ng/repos"), "/home/dev/.cache/ng/repos/github.com/northgain/cli.git"; got != want {
		t.Errorf("Mirror = %q, want %q", got, want)
	}
}

func TestRepo_RemoteIsHTTPSOnTheRepoSite(t *testing.T) {
	tests := []struct {
		name    string
		address string
		site    string
		remote  string
	}{
		{name: "an ssh address", address: "git@github.com:northgain/cli.git", site: "https://github.com", remote: "https://github.com/northgain/cli.git"},
		{name: "an https address", address: "https://github.com/northgain/cli", site: "https://github.com", remote: "https://github.com/northgain/cli.git"},
		{
			name:    "an https address with its own port keeps it",
			address: "https://git.example.com:8443/org/api.git",
			site:    "https://git.example.com:8443",
			remote:  "https://git.example.com:8443/org/api.git",
		},
		{
			name:    "an ssh address's port is ssh's, so it is not kept",
			address: "ssh://git@git.example.com:2222/org/api.git",
			site:    "https://git.example.com",
			remote:  "https://git.example.com/org/api.git",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, err := ParseRepo(tt.address)
			if err != nil {
				t.Fatalf("ParseRepo: %v", err)
			}

			if site, remote := repo.Site(), repo.Remote(); site != tt.site || remote != tt.remote {
				t.Errorf("Site, Remote = %q, %q, want %q, %q", site, remote, tt.site, tt.remote)
			}
		})
	}
}

func TestRepo_HostIsTheHostOfItsName(t *testing.T) {
	repo := Repo{URL: "https://github.com:8443/northgain/cli", Name: "github.com/northgain/cli"}

	if host := repo.Host(); host != "github.com" {
		t.Errorf("Host = %q, want github.com", host)
	}
}

// cliRepo is a repo found with nothing at its mirror.
func cliRepo() RepoFound {
	return RepoFound{
		Repo:   Repo{URL: "git@github.com:northgain/cli.git", Name: "github.com/northgain/cli"},
		Mirror: MirrorFound{Dir: "/home/dev/.cache/ng/repos/github.com/northgain/cli.git"},
	}
}

func TestRepoFound_State(t *testing.T) {
	tests := []struct {
		name   string
		mirror func(*MirrorFound)
		want   MirrorState
	}{
		{name: "nothing there is missing", mirror: func(*MirrorFound) {}, want: mirrorMissing},
		{name: "a mirror from the same address is mirrored", mirror: func(m *MirrorFound) { m.Occupied, m.Origin = true, "git@github.com:northgain/cli.git" }, want: MirrorReady},
		{name: "a mirror from another address of the same repo is mirrored", mirror: func(m *MirrorFound) { m.Occupied, m.Origin = true, "https://github.com/northgain/cli" }, want: MirrorReady},
		{name: "a mirror from an address that differs only in capitals is mirrored", mirror: func(m *MirrorFound) { m.Occupied, m.Origin = true, "https://github.com/NorthGain/CLI" }, want: MirrorReady},
		{name: "a mirror of another repo is not a mirror", mirror: func(m *MirrorFound) { m.Occupied, m.Origin = true, "https://github.com/northgain/brain" }, want: mirrorForeign},
		{name: "something that is no mirror is not a mirror", mirror: func(m *MirrorFound) { m.Occupied = true }, want: mirrorForeign},
		{name: "a look that failed is unknown", mirror: func(m *MirrorFound) { m.Problem = "git rev-parse: killed" }, want: mirrorUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found := cliRepo()
			tt.mirror(&found.Mirror)
			if got := found.State(); got != tt.want {
				t.Errorf("State() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMirrorState_Words(t *testing.T) {
	tests := map[MirrorState]string{MirrorReady: "mirrored", mirrorMissing: "missing", mirrorForeign: "not a mirror", mirrorUnknown: "unknown"}
	for state, want := range tests {
		if got := state.Words(); got != want {
			t.Errorf("MirrorState(%q).Words() = %q, want %q", state, got, want)
		}
	}
}

func TestFindRepo_FindsARepoByAnyOfItsAddresses(t *testing.T) {
	listed := []Repo{{URL: "https://github.com/northgain/monorepo", Name: "github.com/northgain/monorepo"}, {URL: "https://github.com/northgain/cli", Name: "github.com/northgain/cli"}}
	tests := []struct {
		name  string
		repo  Repo
		found bool
	}{
		{name: "another address", repo: Repo{URL: "git@github.com:northgain/cli.git", Name: "github.com/northgain/cli"}, found: true},
		{name: "a name that differs only in capitals", repo: Repo{URL: "https://github.com/NorthGain/CLI", Name: "github.com/NorthGain/CLI"}, found: true},
		{name: "another repo", repo: Repo{URL: "https://github.com/northgain/brain", Name: "github.com/northgain/brain"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found := FindRepo(listed, tt.repo)
			if found != tt.found || (found && got != listed[1]) {
				t.Errorf("FindRepo = %+v, %t, want the listed cli repo: %t", got, found, tt.found)
			}
		})
	}
}

func TestPlanRepoAdd(t *testing.T) {
	tests := []struct {
		name            string
		mirror          func(*MirrorFound)
		listed          bool
		wantActions     []RepoAction
		wantDiagnostics []Diagnostic
	}{
		{name: "a new repo is mirrored, then listed", mirror: func(*MirrorFound) {}, wantActions: []RepoAction{MirrorRepo, ListRepo}},
		{name: "a listed repo with its mirror is only fetched", mirror: mirrored, listed: true, wantActions: []RepoAction{FetchRepo}},
		{name: "a listed repo with no mirror is mirrored again", mirror: func(*MirrorFound) {}, listed: true, wantActions: []RepoAction{MirrorRepo}},
		{name: "a mirror left by a repo not listed is fetched, then listed", mirror: mirrored, wantActions: []RepoAction{FetchRepo, ListRepo}},
		{
			name:   "a mirror of another repo refuses the add",
			mirror: func(m *MirrorFound) { m.Occupied, m.Origin = true, "https://dev:hunter2@github.com/northgain/brain" },
			wantDiagnostics: []Diagnostic{{
				Severity: SeverityError, Reason: ReasonUnusable,
				Summary: "/home/dev/.cache/ng/repos/github.com/northgain/cli.git is not a mirror of github.com/northgain/cli",
				Detail:  "it is a mirror of https://github.com/northgain/brain",
			}},
		},
		{
			name:   "a mirror git could not look at refuses the add",
			mirror: func(m *MirrorFound) { m.Problem = "the home directory is not known" },
			wantDiagnostics: []Diagnostic{{
				Severity: SeverityError, Reason: ReasonCheckFailed,
				Summary: "ng could not check the mirror of github.com/northgain/cli",
				Detail:  "the home directory is not known",
			}},
		},
		{
			name:   "something that is no mirror refuses the add",
			mirror: func(m *MirrorFound) { m.Occupied = true },
			wantDiagnostics: []Diagnostic{{
				Severity: SeverityError, Reason: ReasonUnusable,
				Summary: "/home/dev/.cache/ng/repos/github.com/northgain/cli.git is not a mirror of github.com/northgain/cli",
				Detail:  "it is not a mirror with an origin",
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found := cliRepo()
			tt.mirror(&found.Mirror)

			actions, diagnostics := PlanRepoAdd(found, tt.listed)

			if !slices.Equal(actions, tt.wantActions) {
				t.Errorf("actions = %v, want %v", actions, tt.wantActions)
			}
			if !reflect.DeepEqual(diagnostics, tt.wantDiagnostics) {
				t.Errorf("diagnostics = %+v, want %+v", diagnostics, tt.wantDiagnostics)
			}
		})
	}
}

func mirrored(m *MirrorFound) {
	m.Occupied, m.Origin = true, "https://github.com/northgain/cli"
}

func TestPlanSetup_ChecksTheMirrorOfEachListedRepo(t *testing.T) {
	missing, foreign, unchecked, ready, madeNow, failed := cliRepo(), cliRepo(), cliRepo(), cliRepo(), cliRepo(), cliRepo()
	foreign.Mirror.Occupied = true
	mirrored(&madeNow.Mirror)
	madeNow.Mirrored = true
	failed.MirrorFailed = "git clone: repository not found"
	unchecked.Mirror.Problem = "git rev-parse: killed"
	mirrored(&ready.Mirror)

	tests := []struct {
		name  string
		found RepoFound
		want  Check
	}{
		{name: "a mirror is ok", found: ready, want: Check{Name: "github.com/northgain/cli", Group: "Repos", State: CheckOK}},
		{name: "a mirror this run made says where", found: madeNow, want: Check{Name: "github.com/northgain/cli", Group: "Repos", State: CheckOK, Wrote: cliRepo().Mirror.Dir}},
		{
			name: "a mirror this run could not make says why, with no fix", found: failed,
			want: Check{Name: "github.com/northgain/cli", Group: "Repos", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonUnusable,
				Summary: "ng could not mirror github.com/northgain/cli",
				Detail:  "git clone: repository not found",
			}},
		},
		{
			name: "no mirror is missing, fixed by adding the repo again", found: missing,
			want: Check{Name: "github.com/northgain/cli", Group: "Repos", State: CheckMissing, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonNotFound,
				Summary: "github.com/northgain/cli has no mirror",
				Detail:  "/home/dev/.cache/ng/repos/github.com/northgain/cli.git: not found",
				Fix:     "ng setup",
			}},
		},
		{
			name: "something else is broken", found: foreign,
			want: Check{Name: "github.com/northgain/cli", Group: "Repos", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonUnusable,
				Summary: "/home/dev/.cache/ng/repos/github.com/northgain/cli.git is not a mirror of github.com/northgain/cli",
				Detail:  "it is not a mirror with an origin",
			}},
		},
		{
			name: "a look that failed is broken, with no fix", found: unchecked,
			want: Check{Name: "github.com/northgain/cli", Group: "Repos", State: CheckBroken, Diagnostic: Diagnostic{
				Severity: SeverityError, Reason: ReasonCheckFailed,
				Summary: "ng could not check the mirror of github.com/northgain/cli",
				Detail:  "git rev-parse: killed",
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checks := PlanSetup(SetupSnapshot{Repos: []RepoFound{tt.found}}).Checks

			if got := checks[len(checks)-1]; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("repo check = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestPlanSetup_MakesEachMissingMirrorOnce(t *testing.T) {
	missing, ready, failed := cliRepo(), cliRepo(), cliRepo()
	mirrored(&ready.Mirror)
	failed.MirrorFailed = "git clone: repository not found"

	plan := PlanSetup(SetupSnapshot{Repos: []RepoFound{missing, ready, failed}})

	if want := []SetupAction{WriteDefaultConfig, MakeMirror}; !slices.Equal(plan.Actions, want) {
		t.Errorf("actions = %v, want %v: one mirror for the missing one, none for one there or one that just failed", plan.Actions, want)
	}
}

func TestSameRepo(t *testing.T) {
	tests := []struct {
		name string
		a, b string
		want bool
	}{
		{name: "the https and ssh addresses of one repo", a: "https://github.com/northgain/brain.git", b: "git@github.com:northgain/brain.git", want: true},
		{name: "two repos", a: "https://github.com/northgain/brain", b: "https://github.com/northgain/cli"},
		{name: "a path on this Mac and itself", a: "/srv/git/brain.git", b: "/srv/git/brain.git", want: true},
		{name: "a path on this Mac and an address", a: "/srv/git/brain.git", b: "https://github.com/northgain/brain"},
		{name: "nothing and an address", a: "", b: "https://github.com/northgain/brain"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SameRepo(tt.a, tt.b); got != tt.want {
				t.Errorf("SameRepo(%q, %q) = %t, want %t", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestRepoFound_Unready(t *testing.T) {
	repo := mustRepo(t, "https://github.com/northgain/monorepo")
	ready := FoundMirror(repo, "/cache", "git@github.com:northgain/monorepo.git", true, nil)
	missing := FoundMirror(repo, "/cache", "", false, nil)
	noHome := FoundMirror(repo, "", "", false, nil)

	if got := ready.Unready(); got != nil {
		t.Errorf("Unready() of a ready mirror = %+v, want nil", got)
	}
	if got := missing.Unready(); got == nil || got.Summary != "github.com/northgain/monorepo has no mirror" || got.Fix != "ng setup" {
		t.Errorf("Unready() of a missing mirror = %+v, want setup's words and fix", got)
	}
	if got := noHome.Unready(); got == nil || got.Detail != NoMirrorsDir {
		t.Errorf("Unready() with no home = %+v, want it to say so", got)
	}
}
