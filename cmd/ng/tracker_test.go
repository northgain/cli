package main

import (
	"os"
	"path/filepath"
	"reflect"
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
	if _, err := config.New(configDir, nil).Trackers().Apply(t.Context(), "github-projects/ng-tracker"); err != nil {
		t.Fatal(err)
	}
	gh := fakeGH(t.TempDir())
	gh.answer(t, "issue.json", readData(t, "issue.json"))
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

func TestGithubProjects_GetDescribesTheIssue(t *testing.T) {
	scripts, gh := githubProjects(t)

	got, err := scripts.Get(t.Context(), settingsFile(githubProjectsSettings), ng.Ticket{Prefix: "api", Number: 42})

	if err != nil {
		t.Fatal(err)
	}
	want := ng.TicketDetails{
		Title:   "Speed up the API",
		Body:    "Make it \"fast\".\n",
		Repo:    ng.Repo{URL: "https://github.com/northgain/monorepo", Name: "github.com/northgain/monorepo", Site: "https://github.com"},
		Closing: "Closes northgain/monorepo#42",
	}
	if got != want {
		t.Errorf("Get = %+v, want %+v", got, want)
	}
	gh.assertCalls(t, "get.calls")
}

// An agent makes its own branch by its repo's rules, so start makes none on GitHub.
func TestGithubProjects_StartSetsInProgressAndMakesNoBranch(t *testing.T) {
	scripts, gh := githubProjects(t)

	err := scripts.Start(t.Context(), settingsFile(githubProjectsSettings), ng.Ticket{Prefix: "api", Number: 42})

	if err != nil {
		t.Fatal(err)
	}
	gh.assertCalls(t, "start.calls")
}

func TestGithubProjects_FailureSaysWhyOnItsFirstLine(t *testing.T) {
	tests := []struct {
		name     string
		settings string
		answer   map[string]string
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
		gh.answer(t, "issue.json", readData(t, "moved.json"))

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

func TestGithubProjects_ChildrenListsTheTreeUnderTheIssue(t *testing.T) {
	scripts, gh := githubProjects(t)
	gh.answer(t, "node-I_42.json", readData(t, "node-I_42.json"))
	gh.answer(t, "node-I_44.json", readData(t, "node-I_44.json"))

	got, err := scripts.Children(t.Context(), settingsFile(githubProjectsSettings), ng.Ticket{Prefix: "api", Number: 42})

	if err != nil {
		t.Fatal(err)
	}
	elsewhere := strings.TrimSpace(readData(t, "elsewhere"))
	want := []ng.TicketChild{
		{Ticket: "api-43", Title: "Read the children", Open: true, Parent: "api-42", Blockers: []string{"api-7"}},
		{Ticket: "api-44", Title: "Parse them", Open: false, Parent: "api-43", Blockers: []string{"api-43"}},
		{Ticket: elsewhere, Title: "Elsewhere", Open: true, Parent: "api-42", Blockers: []string{}},
		{Ticket: "api-45", Title: "Deep", Open: true, Parent: "api-44", Blockers: []string{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Children =\n%+v, want\n%+v", got, want)
	}
	gh.assertCalls(t, "children.calls")
}

func TestGithubProjects_ChildrenOfAChildlessIssueIsAnEmptyList(t *testing.T) {
	scripts, gh := githubProjects(t)
	gh.answer(t, "node-I_42.json", readData(t, "childless.json"))

	got, err := scripts.Children(t.Context(), settingsFile(githubProjectsSettings), ng.Ticket{Prefix: "api", Number: 42})

	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("Children = %#v, %v, want an empty list", got, err)
	}
}

// Reading half the children would pick a worker for a ticket whose open children were on the next page.
func TestGithubProjects_ChildrenRefusesAPartOfTheTree(t *testing.T) {
	tests := []struct {
		name, reply, want string
	}{
		{"more than one page", "crowded.json", "api-42 has more than 100 children"},
		{"a blocker gh cannot see", "hidden.json", "api-43 has blockers gh cannot see"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scripts, gh := githubProjects(t)
			gh.answer(t, "node-I_42.json", readData(t, tt.reply))

			_, err := scripts.Children(t.Context(), settingsFile(githubProjectsSettings), ng.Ticket{Prefix: "api", Number: 42})

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
}
