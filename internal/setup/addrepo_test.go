package setup

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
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
	return Repos{Config: config, Git: git, Dir: setuptest.MirrorsDir}, config, git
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

	repo := setuptest.Repo(cliSSH)
	if want := (AddRepoResult{Repo: repo, Mirror: cliMirror, Listed: true, Mirrored: true}); !reflect.DeepEqual(first, want) {
		t.Errorf("first run = %+v, want %+v", first, want)
	}
	if want := (AddRepoResult{Repo: repo, Mirror: cliMirror, WasListed: true, Fetched: true}); !reflect.DeepEqual(second, want) {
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
	if want := (AddRepoResult{Repo: setuptest.Repo(cliHTTPS), Mirror: cliMirror, WasListed: true, Fetched: true}); !reflect.DeepEqual(result, want) {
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
	if !result.Mirrored || result.Listed || !slices.Equal(config.Repos, []string{cliSSH}) || !slices.Equal(git.Mirrored, []string{cliMirror}) {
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
	if result.Mirrored || len(config.Repos) > 0 {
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
	if !result.Mirrored || result.Listed {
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
		{Repo: setuptest.Repo(cliHTTPS), Mirror: ng.MirrorFound{Dir: cliMirror, Occupied: true, Origin: cliHTTPS}},
		{Repo: setuptest.Repo("https://github.com/northgain/monorepo"), Mirror: ng.MirrorFound{Dir: setuptest.MirrorsDir + "/github.com/northgain/monorepo.git"}},
	}
	if !reflect.DeepEqual(result.Repos, want) {
		t.Errorf("repos = %+v, want %+v", result.Repos, want)
	}
}

func TestSetup_ReportsARepoWithNoMirrorWithItsFix(t *testing.T) {
	setup := readyMac(&setuptest.Config{Exists: true, Harnesses: []string{"one"}, DefaultHarness: "one", Repos: []string{cliSSH}})
	setup.Repos, _, _ = repoMac()

	result, err := setup.Run(t.Context(), Input{Check: true})

	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	left := open(t, result, "github.com/northgain/cli missing")
	if want := "ng repo add " + cliSSH; left[0].Diagnostic.Fix != want {
		t.Errorf("fix = %q, want %q", left[0].Diagnostic.Fix, want)
	}
}
