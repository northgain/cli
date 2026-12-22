package ng

import (
	"reflect"
	"testing"
)

func TestAgent_Prompt(t *testing.T) {
	repo := Repo{URL: "git@github.com:northgain/monorepo.git", Name: "github.com/northgain/monorepo", Site: "https://github.com"}
	onTicket := Agent{Target: "api-42", Kind: "worker", OnTicket: true, Checkout: Checkout{Repo: repo, Branch: "42-fix-login"}}
	onName := Agent{Target: "scratch", Kind: "worker"}
	ticket := &TicketDetails{Title: "Fix login", Body: "It fails.", Closing: "Closes #42"}
	tests := []struct {
		name   string
		agent  Agent
		prompt string
		want   string
	}{
		{
			name:   "every placeholder of a ticket",
			agent:  onTicket,
			prompt: "{{.Ticket.ID}}|{{.Ticket.Title}}|{{.Ticket.Body}}|{{.Ticket.Repo}}|{{.Ticket.Branch}}|{{.Ticket.Closing}}",
			want:   "api-42|Fix login|It fails.|github.com/northgain/monorepo|42-fix-login|Closes #42",
		},
		{
			name:   "a ticket's section for an agent on a ticket",
			agent:  onTicket,
			prompt: "Work.{{if .Ticket}} On {{.Ticket.ID}}.{{end}}",
			want:   "Work. On api-42.",
		},
		{
			name:   "no ticket's section for an agent on a name",
			agent:  onName,
			prompt: "Work.{{if .Ticket}} On {{.Ticket.ID}}.{{end}}",
			want:   "Work.",
		},
		{
			name:   "a comment left out",
			agent:  onName,
			prompt: "{{/* The placeholders. */}}Work.",
			want:   "Work.",
		},
		{
			name:   "a prompt with no placeholders as it is",
			agent:  onName,
			prompt: "You are a worker.\n",
			want:   "You are a worker.\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, refused := tt.agent.Prompt(KindPrompt{Text: tt.prompt}, ticket)
			if refused != nil || got != tt.want {
				t.Errorf("Prompt() = %q, %+v, want %q", got, refused, tt.want)
			}
		})
	}
}

func TestAgent_PromptLeavesPlaceholdersInTheTicketsTextAlone(t *testing.T) {
	agent := Agent{Target: "api-42", Kind: "worker", OnTicket: true}

	got, refused := agent.Prompt(KindPrompt{Text: "{{.Ticket.Body}}"}, &TicketDetails{Body: "{{.Ticket.ID}} {{template \"x\"}}"})

	if want := "{{.Ticket.ID}} {{template \"x\"}}"; refused != nil || got != want {
		t.Errorf("Prompt() = %q, %+v, want %q", got, refused, want)
	}
}

func TestAgent_PromptRefusesAPromptItCannotFill(t *testing.T) {
	tests := []struct {
		name   string
		agent  Agent
		prompt string
	}{
		{name: "a placeholder ng does not know", agent: Agent{Target: "api-42", Kind: "worker", OnTicket: true}, prompt: "{{.Ticket.Owner}}"},
		{name: "a ticket's placeholder outside its section, for an agent on a name", agent: Agent{Target: "scratch", Kind: "worker"}, prompt: "{{.Ticket.Title}}"},
		{name: "a section never closed", agent: Agent{Target: "scratch", Kind: "worker"}, prompt: "{{if .Ticket}}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, refused := tt.agent.Prompt(KindPrompt{Text: tt.prompt, Where: "github.com/northgain/monorepo/.ng/agents/worker/prompt.md"}, &TicketDetails{})
			want := "ng cannot fill the placeholders of github.com/northgain/monorepo/.ng/agents/worker/prompt.md"
			fix := "use only {{.Ticket.ID}}, {{.Ticket.Title}}, {{.Ticket.Body}}, {{.Ticket.Repo}}, {{.Ticket.Branch}}, {{.Ticket.Closing}}, each inside {{if .Ticket}} ... {{end}}"
			if refused == nil || got != "" || refused.Reason != ReasonUnusable || refused.Summary != want || refused.Fix != fix {
				t.Errorf("Prompt() = %q, %+v, want it refused as unusable", got, refused)
			}
		})
	}
}

func TestAgent_PromptPanicsForAnAgentOnATicketGivenNoTicket(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Prompt() did not panic")
		}
	}()

	_, _ = Agent{Target: "api-42", Kind: "worker", OnTicket: true}.Prompt(KindPrompt{Text: "Work."}, nil)
}

func TestAgent_PromptPaths(t *testing.T) {
	repo := Repo{URL: "git@github.com:northgain/monorepo.git", Name: "github.com/northgain/monorepo", Site: "https://github.com"}
	other := Repo{URL: "git@github.com:northgain/web.git", Name: "github.com/northgain/web", Site: "https://github.com"}
	onTicket := Agent{Target: "api-42", Kind: "worker", OnTicket: true, Checkout: Checkout{Repo: repo, Branch: "42-fix-login"}}
	tests := []struct {
		name    string
		agent   Agent
		tracker TrackerFile
		want    []string
	}{
		{
			name:    "an app's tracker file in the cloned repo looks in the app, then the root",
			agent:   onTicket,
			tracker: TrackerFile{Repo: repo, Path: "apps/api/.ng/trackers/fake/api.toml", App: "apps/api/", Level: TrackerInApp},
			want:    []string{"apps/api/.ng/agents/worker/prompt.md", ".ng/agents/worker/prompt.md"},
		},
		{
			name:    "a root tracker file looks in the root",
			agent:   onTicket,
			tracker: TrackerFile{Repo: repo, Path: ".ng/trackers/fake/api.toml", Level: TrackerInRoot},
			want:    []string{".ng/agents/worker/prompt.md"},
		},
		{
			name:    "an app's tracker file in another repo looks only in the cloned repo's root",
			agent:   onTicket,
			tracker: TrackerFile{Repo: other, Path: "apps/api/.ng/trackers/fake/api.toml", App: "apps/api/", Level: TrackerInApp},
			want:    []string{".ng/agents/worker/prompt.md"},
		},
		{
			name:    "a tracker file on this Mac looks in the cloned repo's root",
			agent:   onTicket,
			tracker: TrackerFile{Path: "/home/dev/.config/ng/trackers/fake/api.toml", Level: TrackerOnMac},
			want:    []string{".ng/agents/worker/prompt.md"},
		},
		{
			name:  "an agent on a name looks in no repo",
			agent: Agent{Target: "scratch", Kind: "worker"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.agent.PromptPaths(tt.tracker); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("PromptPaths() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPromptsFound_Nearest(t *testing.T) {
	repo := Repo{Name: "github.com/northgain/monorepo"}
	paths := []string{"apps/api/.ng/agents/worker/prompt.md", ".ng/agents/worker/prompt.md"}
	app := RepoFile{Path: paths[0], Data: []byte("app")}
	root := RepoFile{Path: paths[1], Data: []byte("root")}
	mac := &KindPrompt{Text: "mac", Where: "/home/dev/.config/ng/agents/worker/prompt.md"}
	builtIn := &KindPrompt{Text: "built in", Where: "the worker prompt built into ng"}
	tests := []struct {
		name  string
		found PromptsFound
		want  KindPrompt
		ok    bool
	}{
		{
			name:  "the app's beats the root's",
			found: PromptsFound{Repo: repo, Paths: paths, Read: []RepoFile{root, app}, Mac: mac, BuiltIn: builtIn},
			want:  KindPrompt{Text: "app", Where: "github.com/northgain/monorepo/apps/api/.ng/agents/worker/prompt.md"},
			ok:    true,
		},
		{
			name:  "the root's beats this Mac's",
			found: PromptsFound{Repo: repo, Paths: paths, Read: []RepoFile{root}, Mac: mac, BuiltIn: builtIn},
			want:  KindPrompt{Text: "root", Where: "github.com/northgain/monorepo/.ng/agents/worker/prompt.md"},
			ok:    true,
		},
		{
			name:  "this Mac's beats the one built in",
			found: PromptsFound{Repo: repo, Paths: paths, Mac: mac, BuiltIn: builtIn},
			want:  *mac,
			ok:    true,
		},
		{
			name:  "the one built in when nothing else has one",
			found: PromptsFound{Repo: repo, Paths: paths, BuiltIn: builtIn},
			want:  *builtIn,
			ok:    true,
		},
		{
			name:  "a file read from a path not looked in is not a prompt",
			found: PromptsFound{Repo: repo, Paths: paths[1:], Read: []RepoFile{app}, BuiltIn: builtIn},
			want:  *builtIn,
			ok:    true,
		},
		{
			name:  "an agent on a name takes this Mac's",
			found: PromptsFound{Mac: mac, BuiltIn: builtIn},
			want:  *mac,
			ok:    true,
		},
		{
			name:  "none anywhere",
			found: PromptsFound{Repo: repo, Paths: paths},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := tt.found.Nearest()
			if got != tt.want || ok != tt.ok {
				t.Errorf("Nearest() = %+v, %v, want %+v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}
