package setup

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
	"github.com/northgain/cli/internal/setup/setuptest"
)

const (
	cliSSH    = "git@github.com:northgain/cli.git"
	cliHTTPS  = "https://github.com/northgain/cli"
	cliMirror = setuptest.MirrorsDir + "/github.com/northgain/cli.git"
)

// repoMac is a Mac whose config file lists the repos at urls, and has no mirror.
func repoMac(urls ...string) (Repos, *setuptest.Config, *setuptest.Git) {
	config := &setuptest.Config{Exists: true, Repos: urls}
	git := &setuptest.Git{}
	return Repos{Config: config, Mirrors: Mirrors{Git: git, Locks: git, Dir: setuptest.MirrorsDir}}, config, git
}

func TestAddRepo_MirrorsThenListsANewRepoAndASecondRunOnlyFetches(t *testing.T) {
	repos, config, git := repoMac()
	add := AddRepo{repos}

	first, err := add.Run(t.Context(), AddRepoInput{URL: cliSSH})
	if err != nil {
		t.Fatalf("first Run: %v", err)
	}
	second, err := add.Run(t.Context(), AddRepoInput{URL: cliSSH})
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}

	repo := ngtest.Repo(cliSSH)
	if want := (AddRepoResult{Repo: repo, Mirror: cliMirror, Actions: []ng.RepoAction{ng.MirrorRepo, ng.ListRepo}}); !reflect.DeepEqual(first, want) {
		t.Errorf("first run = %+v, want %+v", first, want)
	}
	if want := (AddRepoResult{Repo: repo, Mirror: cliMirror, WasListed: true, Actions: []ng.RepoAction{ng.FetchRepo}}); !reflect.DeepEqual(second, want) {
		t.Errorf("second run = %+v, want %+v", second, want)
	}
	if !slices.Equal(config.Repos, []string{cliSSH}) || !slices.Equal(git.Mirrored, []string{cliMirror}) || !slices.Equal(git.Fetched, []string{cliMirror}) {
		t.Errorf("listed %v, mirrored %v, fetched %v; want it listed and mirrored once, then fetched once", config.Repos, git.Mirrored, git.Fetched)
	}
}

func TestAddRepo_AnotherAddressOfAListedRepoUsesTheListedOne(t *testing.T) {
	repos, config, git := repoMac(cliHTTPS)
	git.Origins = map[string]string{cliMirror: cliHTTPS}

	result, err := AddRepo{repos}.Run(t.Context(), AddRepoInput{URL: cliSSH})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := (AddRepoResult{Repo: ngtest.Repo(cliHTTPS), Mirror: cliMirror, WasListed: true, Actions: []ng.RepoAction{ng.FetchRepo}}); !reflect.DeepEqual(result, want) {
		t.Errorf("result = %+v, want %+v", result, want)
	}
	if !slices.Equal(config.Repos, []string{cliHTTPS}) {
		t.Errorf("listed %v, want only the https address", config.Repos)
	}
}

func TestAddRepo_ListedRepoWithNoMirrorIsMirroredAndNotListedAgain(t *testing.T) {
	repos, config, git := repoMac(cliSSH)

	result, err := AddRepo{repos}.Run(t.Context(), AddRepoInput{URL: cliSSH})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !slices.Equal(result.Actions, []ng.RepoAction{ng.MirrorRepo}) || !slices.Equal(config.Repos, []string{cliSSH}) || !slices.Equal(git.Mirrored, []string{cliMirror}) {
		t.Errorf("result = %+v, listed %v, mirrored %v; want it mirrored and listed once", result, config.Repos, git.Mirrored)
	}
}

func TestAddRepo_RefusesAndChangesNothing(t *testing.T) {
	tests := []struct {
		name   string
		url    string
		origin string
		want   ng.Diagnostic
	}{
		{
			name: "an address holding a token, which is never repeated",
			url:  "https://ghp_abc123@github.com/northgain/cli",
			want: ng.Diagnostic{
				Severity: ng.SeverityError, Reason: ng.ReasonUnusable,
				Summary: "ng cannot use that address as a repo",
				Detail:  "a repo's address must not hold a password or token; git's credential helper supplies them",
			},
		},
		{
			name: "a path on this Mac",
			url:  "/srv/git/cli.git",
			want: ng.Diagnostic{
				Severity: ng.SeverityError, Reason: ng.ReasonUnusable,
				Summary: "ng cannot use that address as a repo",
				Detail:  "a repo's address must be an https or ssh address that names a host and a path, such as https://github.com/northgain/cli",
			},
		},
		{
			name:   "a mirror of another repo where its mirror goes",
			url:    cliSSH,
			origin: "https://github.com/northgain/brain",
			want: ng.Diagnostic{
				Severity: ng.SeverityError, Reason: ng.ReasonUnusable,
				Summary: cliMirror + " is not a mirror of github.com/northgain/cli",
				Detail:  "it is a mirror of https://github.com/northgain/brain",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repos, config, git := repoMac()
			if tt.origin != "" {
				git.Origins = map[string]string{cliMirror: tt.origin}
			}

			result, err := AddRepo{repos}.Run(t.Context(), AddRepoInput{URL: tt.url})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !reflect.DeepEqual(result.Diagnostics, []ng.Diagnostic{tt.want}) {
				t.Errorf("diagnostics = %+v, want %+v", result.Diagnostics, tt.want)
			}
			if len(config.Repos) > 0 || len(git.Mirrored) > 0 || len(git.Fetched) > 0 {
				t.Errorf("listed %v, mirrored %v, fetched %v, want nothing changed", config.Repos, git.Mirrored, git.Fetched)
			}
		})
	}
}

func TestAddRepo_ARepoThatCannotBeMirroredIsNotListed(t *testing.T) {
	repos, config, git := repoMac()
	git.MirrorErr = errors.New("git clone: repository not found")

	result, err := AddRepo{repos}.Run(t.Context(), AddRepoInput{URL: cliSSH})

	if err == nil || !strings.Contains(err.Error(), "repository not found") {
		t.Errorf("error = %v, want git's complaint", err)
	}
	if len(result.Actions) > 0 || len(config.Repos) > 0 {
		t.Errorf("result = %+v, listed %v, want nothing mirrored or listed", result, config.Repos)
	}
}

func TestAddRepo_AListThatFailsSaysTheMirrorWasMade(t *testing.T) {
	repos, config, _ := repoMac()
	config.AddRepoErr = errors.New("config.toml: permission denied")

	result, err := AddRepo{repos}.Run(t.Context(), AddRepoInput{URL: cliSSH})

	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("error = %v, want the config file's", err)
	}
	if !slices.Equal(result.Actions, []ng.RepoAction{ng.MirrorRepo}) {
		t.Errorf("result = %+v, want it mirrored and not listed", result)
	}
}

func TestAddRepo_WithNoConfigFileSaysToRunSetup(t *testing.T) {
	repos, config, git := repoMac()
	config.Exists = false

	_, err := AddRepo{repos}.Run(t.Context(), AddRepoInput{URL: cliSSH})

	if err == nil || !strings.Contains(err.Error(), "run ng setup") {
		t.Errorf("error = %v, want one saying to run ng setup", err)
	}
	if len(git.Mirrored) > 0 {
		t.Errorf("mirrored %v, want nothing", git.Mirrored)
	}
}

func TestAddRepo_AMirrorThatCannotBeLookedAtIsADiagnosticAndChangesNothing(t *testing.T) {
	tests := []struct {
		name       string
		change     func(*Repos, *setuptest.Git)
		wantDetail string
	}{
		{name: "git fails", change: func(_ *Repos, g *setuptest.Git) { g.OriginErr = errors.New("git rev-parse: killed") }, wantDetail: "git rev-parse: killed"},
		{name: "no home directory", change: func(r *Repos, _ *setuptest.Git) { r.Dir = "" }, wantDetail: "the home directory is not known, so ng has nowhere to keep the mirrors"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repos, config, git := repoMac()
			tt.change(&repos, git)

			result, err := AddRepo{repos}.Run(t.Context(), AddRepoInput{URL: cliSSH})

			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(result.Diagnostics) != 1 || result.Diagnostics[0].Reason != ng.ReasonCheckFailed || result.Diagnostics[0].Detail != tt.wantDetail {
				t.Errorf("diagnostics = %+v, want one saying ng could not check, with %q", result.Diagnostics, tt.wantDetail)
			}
			if len(config.Repos) > 0 || len(git.Mirrored) > 0 {
				t.Errorf("listed %v, mirrored %v, want nothing changed", config.Repos, git.Mirrored)
			}
		})
	}
}

func TestListRepos_ListsEachRepoWithItsMirror(t *testing.T) {
	repos, _, git := repoMac(cliHTTPS, "https://github.com/northgain/monorepo")
	git.Origins = map[string]string{cliMirror: cliHTTPS}

	result, err := ListRepos{repos}.Run(t.Context(), ListReposInput{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []ng.RepoFound{
		{Repo: ngtest.Repo(cliHTTPS), Mirror: ng.MirrorFound{Dir: cliMirror, Occupied: true, Origin: cliHTTPS}},
		{Repo: ngtest.Repo("https://github.com/northgain/monorepo"), Mirror: ng.MirrorFound{Dir: setuptest.MirrorsDir + "/github.com/northgain/monorepo.git"}},
	}
	if !reflect.DeepEqual(result.Repos, want) {
		t.Errorf("repos = %+v, want %+v", result.Repos, want)
	}
}

// repoSetup is a ready Mac whose config file lists the cli repo, with no mirror.
func repoSetup() (Setup, *setuptest.Git) {
	setup := readyMac(&setuptest.Config{Exists: true, Harnesses: []string{"one"}, DefaultHarness: "one", Repos: []string{cliSSH}})
	git := &setuptest.Git{}
	setup.Mirrors = Mirrors{Git: git, Locks: git, Dir: setuptest.MirrorsDir}
	return setup, git
}

func TestSetup_MakesAMissingMirrorAndASecondRunPlansNothing(t *testing.T) {
	setup, git := repoSetup()

	first, err := setup.Run(t.Context(), Input{})
	if err != nil {
		t.Fatalf("first Run: %v", err)
	}
	second, err := setup.Run(t.Context(), Input{})
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}

	if !slices.Equal(first.Applied, []ng.SetupAction{ng.MakeMirror}) || len(second.Applied) > 0 {
		t.Errorf("applied %v, then %v; want the mirror made once", first.Applied, second.Applied)
	}
	if !slices.Equal(git.Mirrored, []string{cliMirror}) {
		t.Errorf("mirrored %v, want %v", git.Mirrored, []string{cliMirror})
	}
	if check := first.Checks[len(first.Checks)-1]; check.State != ng.CheckOK || check.Wrote != cliMirror {
		t.Errorf("repo check = %+v, want ok, saying it wrote %s", check, cliMirror)
	}
}

func TestSetup_CheckReportsAMissingMirrorAndMakesNone(t *testing.T) {
	setup, git := repoSetup()

	result, err := setup.Run(t.Context(), Input{Check: true})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if left := open(t, result, "github.com/northgain/cli missing"); left[0].Diagnostic.Fix != "ng setup" {
		t.Errorf("fix = %q, want ng setup", left[0].Diagnostic.Fix)
	}
	if len(git.Mirrored) > 0 {
		t.Errorf("mirrored %v, want nothing", git.Mirrored)
	}
}

func TestSetup_AMirrorThatCannotBeMadeIsItsCheckAndTheRestIsStillDone(t *testing.T) {
	setup, git := repoSetup()
	setup.Kinds = kindFiles(ng.ShippedMissing, ng.ShippedOutdated)
	git.MirrorErr = errors.New("git clone: repository not found")

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	left := open(t, result, "github.com/northgain/cli missing")
	if want := "apply: git clone: repository not found"; left[0].Diagnostic.Detail != want {
		t.Errorf("detail = %q, want %q", left[0].Diagnostic.Detail, want)
	}
	if !slices.Equal(result.Applied, []ng.SetupAction{ng.RemoveKindFile}) {
		t.Errorf("applied %v, want the outdated kind file removed", result.Applied)
	}
}

func TestAddRepo_FetchesAMirrorOnlyWhileItsLockIsHeld(t *testing.T) {
	repos, _, git := repoMac(cliHTTPS)
	git.Origins = map[string]string{cliMirror: cliHTTPS}

	_, err := AddRepo{repos}.Run(t.Context(), AddRepoInput{URL: cliHTTPS})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := []string{"github.com/northgain/cli"}; !slices.Equal(git.FetchedHeld, want) || git.Held != "" {
		t.Errorf("fetched holding %q and still holding %q, want one fetch holding %q and the lock released", git.FetchedHeld, git.Held, want)
	}
}

func TestAddRepo_AMirrorWhoseLockCannotBeTakenIsNotFetched(t *testing.T) {
	repos, _, git := repoMac(cliHTTPS)
	git.Origins = map[string]string{cliMirror: cliHTTPS}
	git.LockErr = errors.New("lock the mirror of github.com/northgain/cli: permission denied")

	_, err := AddRepo{repos}.Run(t.Context(), AddRepoInput{URL: cliHTTPS})

	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("error = %v, want the lock's complaint", err)
	}
	if len(git.Fetched) > 0 {
		t.Errorf("fetched %v, want nothing fetched without the lock", git.Fetched)
	}
}

func TestAddRepo_MirrorsARepoOnlyWhileItsLockIsHeld(t *testing.T) {
	repos, _, git := repoMac()

	_, err := AddRepo{repos}.Run(t.Context(), AddRepoInput{URL: cliHTTPS})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := []string{"github.com/northgain/cli"}; !slices.Equal(git.MirroredHeld, want) || git.Held != "" {
		t.Errorf("mirrored holding %q and still holding %q, want one mirror made holding %q and the lock released", git.MirroredHeld, git.Held, want)
	}
}

func TestAddRepo_AMirrorAnotherNgMadeWhileItWaitedIsFetchedAndNotMadeAgain(t *testing.T) {
	repos, config, git := repoMac()
	git.WhileWaiting = func() { git.Origins = map[string]string{cliMirror: cliHTTPS} }

	result, err := AddRepo{repos}.Run(t.Context(), AddRepoInput{URL: cliHTTPS})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(git.Mirrored) > 0 || !slices.Equal(result.Actions, []ng.RepoAction{ng.FetchRepo, ng.ListRepo}) || !slices.Equal(config.Repos, []string{cliHTTPS}) {
		t.Errorf("mirrored %v, result %+v, listed %v; want no second mirror, the mirror fetched, and the repo listed", git.Mirrored, result, config.Repos)
	}
}

func TestAddRepo_SomethingElseWhereTheMirrorGoesAfterItWaitedIsRefusedAsBeforeTheWait(t *testing.T) {
	repos, config, git := repoMac()
	git.WhileWaiting = func() { git.Origins = map[string]string{cliMirror: "https://github.com/other/repo"} }

	result, err := AddRepo{repos}.Run(t.Context(), AddRepoInput{URL: cliHTTPS})

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Reason != ng.ReasonUnusable {
		t.Errorf("Run = %+v, %v, want the diagnostic a mirror in the way gets before any wait, and no error", result, err)
	}
	if len(git.Mirrored) > 0 || len(result.Actions) > 0 || len(config.Repos) > 0 {
		t.Errorf("mirrored %v, result %+v, listed %v; want nothing changed", git.Mirrored, result, config.Repos)
	}
}

func TestSetup_AMirrorAnotherNgMadeWhileItWaitedIsNotMadeAgain(t *testing.T) {
	setup, git := repoSetup()
	git.WhileWaiting = func() { git.Origins = map[string]string{cliMirror: cliSSH} }

	result, err := setup.Run(t.Context(), Input{})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(git.Mirrored) > 0 || len(result.Applied) > 0 {
		t.Errorf("mirrored %v, applied %v, want nothing made by this run", git.Mirrored, result.Applied)
	}
}

func TestSetup_MakesAMirrorOnlyWhileItsLockIsHeld(t *testing.T) {
	setup, git := repoSetup()

	if _, err := setup.Run(t.Context(), Input{}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if want := []string{"github.com/northgain/cli"}; !slices.Equal(git.MirroredHeld, want) || git.Held != "" {
		t.Errorf("mirrored holding %q and still holding %q, want one mirror made holding %q and the lock released", git.MirroredHeld, git.Held, want)
	}
}
