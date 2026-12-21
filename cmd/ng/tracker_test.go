package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/config"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/tracker"
)

// The table after the keys holds an owner too, which the script must not read.
const githubProjectsSettings = "prefix = \"api\"\nowner = \"northgain\"  # the org\nproject = 2\nrepo = 'northgain/monorepo'\n\n[extra]\nowner = \"not this one\"\n"

// The canned answers and the calls each test expects are files in testdata/github-projects, so no Go code names GitHub's APIs.
const githubProjectsData = "testdata/github-projects"

// fakeGH is the folder a fake gh answers from and logs its calls in, first on the path.
type fakeGH string

// githubProjects installs the github-projects seed as the setup menu does, and puts a fake gh first on the path.
// These tests prove the script ng ships against ng's own reading of its reply, so they alone name that tracker.
func githubProjects(t *testing.T) (tracker.Scripts, fakeGH) {
	t.Helper()
	configDir := filepath.Join(t.TempDir(), "ng")
	if _, err := config.New(configDir, nil).Trackers().Write(t.Context(), "github-projects/ng-tracker"); err != nil {
		t.Fatal(err)
	}
	gh := fakeGH(t.TempDir())
	gh.answer(t, "issue", readData(t, "issue"))
	gh.answer(t, "options", readData(t, "options"))
	fakes, err := filepath.Abs(filepath.Join("testdata", "fakegh"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakes+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_GH", string(gh))
	return tracker.New(command.Runner{}, configDir), gh
}

func readData(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(githubProjectsData, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (gh fakeGH) answer(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(string(gh), name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// linkBranch makes the issue's answer list a branch linked to it.
func (gh fakeGH) linkBranch(t *testing.T, branch string) {
	t.Helper()
	gh.answer(t, "issue", readData(t, "issue")+branch+"\n")
}

func (gh fakeGH) assertCalls(t *testing.T, wantFile string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(string(gh), "calls"))
	if err != nil {
		t.Fatal(err)
	}
	if want := readData(t, wantFile); string(got) != want {
		t.Errorf("gh ran\n%s\nwant, as in %s,\n%s", got, wantFile, want)
	}
}

func settingsFile(settings string) ng.TrackerFile {
	return ng.TrackerFile{Tracker: "github-projects", Prefix: "api", Settings: []byte(settings)}
}

func TestGithubProjects_GetDescribesTheIssueAndNamesItsBranch(t *testing.T) {
	tests := []struct {
		name, linked, wantBranch string
	}{
		{name: "an issue with no linked branch is named for the ticket", wantBranch: "api-42"},
		{name: "an issue's linked branch is its branch", linked: "42-speed-up", wantBranch: "42-speed-up"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scripts, gh := githubProjects(t)
			if tt.linked != "" {
				gh.linkBranch(t, tt.linked)
			}

			got, err := scripts.Get(t.Context(), settingsFile(githubProjectsSettings), ng.Ticket{Prefix: "api", Number: 42})

			if err != nil {
				t.Fatal(err)
			}
			want := ng.TicketDetails{
				Title: "Speed up the API", Body: "Make it \"fast\".\n",
				Repo:   ng.Repo{URL: "https://github.com/northgain/monorepo", Name: "github.com/northgain/monorepo", Site: "https://github.com"},
				Branch: tt.wantBranch, Closing: "Closes northgain/monorepo#42",
			}
			if got != want {
				t.Errorf("Get = %+v, want %+v", got, want)
			}
			gh.assertCalls(t, "get.calls")
		})
	}
}

func TestGithubProjects_StartMakesABranchOnlyWhenThereIsNoneAndSetsInProgress(t *testing.T) {
	tests := []struct {
		name, linked, wantCalls string
		branchExists            bool
	}{
		{name: "an issue with no linked branch gets one named for the ticket", wantCalls: "start.calls"},
		{name: "an issue with a linked branch keeps it", linked: "42-speed-up", wantCalls: "start-linked.calls"},
		{name: "a branch named for the ticket that is there already is not made again", branchExists: true, wantCalls: "start-existing.calls"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scripts, gh := githubProjects(t)
			if tt.linked != "" {
				gh.linkBranch(t, tt.linked)
			}
			if tt.branchExists {
				gh.answer(t, "branch", "")
			}

			err := scripts.Start(t.Context(), settingsFile(githubProjectsSettings), ng.Ticket{Prefix: "api", Number: 42})

			if err != nil {
				t.Fatal(err)
			}
			gh.assertCalls(t, tt.wantCalls)
		})
	}
}

func TestGithubProjects_FailureSaysWhyOnItsFirstLine(t *testing.T) {
	tests := []struct {
		name     string
		settings string
		answer   map[string]string
		linked   string
		start    bool
		want     string
	}{
		{
			name: "settings with no owner", settings: "prefix = \"api\"\nproject = 2\nrepo = \"northgain/monorepo\"\n",
			want: "github-projects: the settings need owner, the user or organization that owns the Project, such as owner = \"northgain\"",
		},
		{
			name: "a project that is not a number", settings: "prefix = \"api\"\nowner = \"northgain\"\nproject = \"two\"\nrepo = \"northgain/monorepo\"\n",
			want: "github-projects: the settings need project, the number of the Project, such as project = 2",
		},
		{
			name: "a repo that is not an owner and a name", settings: "prefix = \"api\"\nowner = \"northgain\"\nproject = 2\nrepo = \"monorepo\"\n",
			want: "github-projects: the settings need repo, the repo whose issues the tickets are, such as repo = \"northgain/monorepo\"",
		},
		{
			name: "a linked branch ng could not use", settings: githubProjectsSettings, linked: "-x",
			want: "github-projects: the branch linked to api-42 is not one ng can use: -x",
		},
		{
			name: "a Project with no In Progress", settings: githubProjectsSettings, start: true,
			answer: map[string]string{"options": "PVTSSF_9\tf75\tTodo\n"},
			want:   "github-projects: Project 2 of northgain has no Status option named In Progress",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scripts, gh := githubProjects(t)
			for name, text := range tt.answer {
				gh.answer(t, name, text)
			}
			if tt.linked != "" {
				gh.linkBranch(t, tt.linked)
			}

			var err error
			if tt.start {
				err = scripts.Start(t.Context(), settingsFile(tt.settings), ng.Ticket{Prefix: "api", Number: 42})
			} else {
				_, err = scripts.Get(t.Context(), settingsFile(tt.settings), ng.Ticket{Prefix: "api", Number: 42})
			}

			if err == nil || !strings.HasSuffix(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to end %q", err, tt.want)
			}
		})
	}
}

func TestGithubProjects_FailureOfGhIsShownAsGhSaysIt(t *testing.T) {
	scripts, gh := githubProjects(t)
	refused := readData(t, "refused")
	gh.answer(t, "refuse", refused)

	_, err := scripts.Get(t.Context(), settingsFile(githubProjectsSettings), ng.Ticket{Prefix: "api", Number: 42})

	if want := strings.TrimSuffix(refused, "\n"); err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Errorf("err = %v, want it to end %q", err, want)
	}
}

// A moved issue has a new number in its new repo, so closing it by the ticket's number would close another issue.
func TestGithubProjects_AMovedIssueIsRefused(t *testing.T) {
	for _, start := range []bool{false, true} {
		scripts, gh := githubProjects(t)
		gh.answer(t, "issue", readData(t, "moved"))

		var err error
		if start {
			err = scripts.Start(t.Context(), settingsFile(githubProjectsSettings), ng.Ticket{Prefix: "api", Number: 42})
		} else {
			_, err = scripts.Get(t.Context(), settingsFile(githubProjectsSettings), ng.Ticket{Prefix: "api", Number: 42})
		}

		if err == nil || !strings.HasSuffix(err.Error(), "so api-42 no longer names it") {
			t.Errorf("start %t: err = %v, want it refused as moved", start, err)
		}
	}
}
