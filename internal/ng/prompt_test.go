package ng

import (
	"reflect"
	"strings"
	"testing"
)

func TestAgent_Prompt(t *testing.T) {
	repo := Repo{URL: "git@github.com:northgain/monorepo.git", Name: "github.com/northgain/monorepo", Site: "https://github.com"}
	onTicket := Agent{Target: "api-42", Kind: "worker", OnTicket: true, Checkout: Checkout{Repos: []Repo{repo}}}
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
			prompt: "{{.Ticket.ID}}|{{.Ticket.Title}}|{{.Ticket.Body}}|{{.Ticket.Repo}}|{{.Ticket.Closing}}",
			want:   "api-42|Fix login|It fails.|github.com/northgain/monorepo|Closes #42",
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
			name:   "each repo with its folder",
			agent:  Agent{Target: "idea", Kind: "worker", Checkout: Checkout{Repos: []Repo{repo, repoNamed("github.com/northgain/web")}}},
			prompt: "{{.Repos}}",
			want:   "- github.com/northgain/monorepo in /home/agent/idea/monorepo\n- github.com/northgain/web in /home/agent/idea/web",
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
			got, refused := tt.agent.Prompt(KindFile{Text: tt.prompt}, ticket)
			if refused != nil || got != tt.want {
				t.Errorf("Prompt() = %q, %+v, want %q", got, refused, tt.want)
			}
		})
	}
}

func TestAgent_PromptLeavesPlaceholdersInTheTicketsTextAlone(t *testing.T) {
	agent := Agent{Target: "api-42", Kind: "worker", OnTicket: true}

	got, refused := agent.Prompt(KindFile{Text: "{{.Ticket.Body}}"}, &TicketDetails{Body: "{{.Ticket.ID}} {{template \"x\"}}"})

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
		{name: "the branch, which ng no longer fills", agent: Agent{Target: "scratch", Kind: "worker"}, prompt: "{{.Branch}}"},
		{name: "the ticket's branch, which ng no longer fills", agent: Agent{Target: "api-42", Kind: "worker", OnTicket: true}, prompt: "{{if .Ticket}}{{.Ticket.Branch}}{{end}}"},
		{name: "a ticket's placeholder outside its section, for an agent on a name", agent: Agent{Target: "scratch", Kind: "worker"}, prompt: "{{.Ticket.Title}}"},
		{name: "a section never closed", agent: Agent{Target: "scratch", Kind: "worker"}, prompt: "{{if .Ticket}}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, refused := tt.agent.Prompt(KindFile{Level: KindInRoot, Repo: Repo{Name: "github.com/northgain/monorepo"}, Path: ".ng/agents/worker/prompt.md", Text: tt.prompt}, &TicketDetails{})
			want := "ng cannot fill the placeholders of github.com/northgain/monorepo/.ng/agents/worker/prompt.md"
			fix := "use only {{.Repos}}, and, each inside {{if .Ticket}} ... {{end}}, {{.Ticket.ID}}, {{.Ticket.Title}}, {{.Ticket.Body}}, {{.Ticket.Repo}}, {{.Ticket.Closing}}"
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

	_, _ = Agent{Target: "api-42", Kind: "worker", OnTicket: true}.Prompt(KindFile{Text: "Work."}, nil)
}

func TestAgent_PromptRefusesAPromptThatFillsTooMuch(t *testing.T) {
	agent := Agent{Target: "api-42", Kind: "worker", OnTicket: true}

	_, refused := agent.Prompt(KindFile{Text: "{{.Ticket.Body}}"}, &TicketDetails{Body: strings.Repeat("x", 300<<10)})

	if refused == nil || refused.Reason != ReasonUnusable || !strings.Contains(refused.Detail, "fills to more than") {
		t.Errorf("Prompt() refused %+v, want it unusable for filling too much", refused)
	}
}

// A repo's prompt is filled on the Mac, so one that could run for ever or fill its memory is refused before it is filled.
func TestAgent_PromptRefusesAPromptThatIsNotPlain(t *testing.T) {
	tests := []struct {
		name   string
		prompt string
		want   string
	}{
		{name: "a loop", prompt: "{{range 2000000000}}{{range 2000000000}}{{end}}{{end}}", want: "it loops with range"},
		{name: "a loop inside a section", prompt: "{{if .Ticket}}{{range 3}}x{{end}}{{end}}", want: "it loops with range"},
		{name: "a template it defines", prompt: `{{define "a"}}x{{end}}{{template "a"}}`, want: "it defines a template"},
		{name: "a block", prompt: `{{block "a" .}}x{{end}}`, want: "it defines a template"},
		{name: "a function that builds text", prompt: `{{printf "%0900000000d" 1}}`, want: "it calls printf"},
		{name: "a function inside a test", prompt: `{{if eq (len "x") 1}}x{{end}}`, want: "it calls len"},
		{name: "a function in a chain", prompt: `{{(printf "%0900000000d" 1).X}}`, want: "which a prompt may not"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, refused := Agent{Target: "scratch", Kind: "worker"}.Prompt(KindFile{Text: tt.prompt}, nil)

			if refused == nil || got != "" || refused.Reason != ReasonUnusable || !strings.Contains(refused.Detail, tt.want) {
				t.Errorf("Prompt() = %q, %+v, want it refused saying %q", got, refused, tt.want)
			}
		})
	}
}

func TestAgent_PromptTakesTheTestsAPromptMayMake(t *testing.T) {
	agent := Agent{Target: "api-42", Kind: "worker", OnTicket: true}
	prompt := `{{if and .Ticket (not (eq .Ticket.Closing ""))}}{{.Ticket.Closing}}{{else if or .Ticket (ne 1 2)}}none{{end}}{{with .Ticket}}{{.ID}}{{end}}`

	got, refused := agent.Prompt(KindFile{Text: prompt}, &TicketDetails{Closing: "Closes #42"})

	if want := "Closes #42api-42"; refused != nil || got != want {
		t.Errorf("Prompt() = %q, %+v, want %q", got, refused, want)
	}
}

func TestAgent_KindDirs(t *testing.T) {
	repo := Repo{URL: "git@github.com:northgain/monorepo.git", Name: "github.com/northgain/monorepo", Site: "https://github.com"}
	other := Repo{URL: "git@github.com:northgain/web.git", Name: "github.com/northgain/web", Site: "https://github.com"}
	onTicket := Agent{Target: "api-42", Kind: "worker", OnTicket: true, Checkout: Checkout{Repos: []Repo{repo}}}
	app := KindDir{Level: KindInApp, Path: "apps/api/.ng/agents/worker/"}
	root := KindDir{Level: KindInRoot, Path: ".ng/agents/worker/"}
	tests := []struct {
		name    string
		agent   Agent
		tracker TrackerFile
		want    []KindDir
	}{
		{
			name:    "an app's tracker file in the cloned repo looks in the app, then the root",
			agent:   onTicket,
			tracker: TrackerFile{Repo: repo, Path: "apps/api/.ng/trackers/fake/api.toml", App: "apps/api/", Level: TrackerInApp},
			want:    []KindDir{app, root},
		},
		{
			name:    "a root tracker file looks in the root",
			agent:   onTicket,
			tracker: TrackerFile{Repo: repo, Path: ".ng/trackers/fake/api.toml", Level: TrackerInRoot},
			want:    []KindDir{root},
		},
		{
			name:    "an app's tracker file in another repo looks only in the cloned repo's root",
			agent:   onTicket,
			tracker: TrackerFile{Repo: other, Path: "apps/api/.ng/trackers/fake/api.toml", App: "apps/api/", Level: TrackerInApp},
			want:    []KindDir{root},
		},
		{
			name:    "a tracker file on this Mac looks in the cloned repo's root",
			agent:   onTicket,
			tracker: TrackerFile{Path: "/home/dev/.config/ng/trackers/fake/api.toml", Level: TrackerOnMac},
			want:    []KindDir{root},
		},
		{
			name:  "an agent that clones nothing looks in no repo",
			agent: Agent{Target: "scratch", Kind: "worker"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.agent.KindDirs(tt.tracker); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("KindDirs() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestKindFilesFound_Nearest(t *testing.T) {
	repo := Repo{Name: "github.com/northgain/monorepo"}
	dirs := []KindDir{{Level: KindInApp, Path: "apps/api/.ng/agents/worker/"}, {Level: KindInRoot, Path: ".ng/agents/worker/"}}
	app := RepoFile{Path: "apps/api/.ng/agents/worker/prompt.md", Data: []byte("app")}
	root := RepoFile{Path: ".ng/agents/worker/prompt.md", Data: []byte("root")}
	other := RepoFile{Path: ".ng/agents/worker/agent.toml", Data: []byte("other")}
	mac := KindFile{Level: KindOnMac, Path: "/home/dev/.config/ng/agents/worker/prompt.md", Text: "mac"}
	builtIn := KindFile{Level: KindBuiltIn, Path: "worker/prompt.md", Text: "built in"}
	onMac, inNg := map[string]KindFile{PromptName: mac}, map[string]KindFile{PromptName: builtIn}
	tests := []struct {
		name  string
		found KindFilesFound
		want  KindFile
		ok    bool
	}{
		{
			name:  "the app's beats the root's",
			found: KindFilesFound{Repo: repo, Dirs: dirs, Read: []RepoFile{root, app}, Mac: onMac, BuiltIn: inNg},
			want:  KindFile{Level: KindInApp, Repo: repo, Path: app.Path, Text: "app"},
			ok:    true,
		},
		{
			name:  "the root's beats this Mac's",
			found: KindFilesFound{Repo: repo, Dirs: dirs, Read: []RepoFile{root}, Mac: onMac, BuiltIn: inNg},
			want:  KindFile{Level: KindInRoot, Repo: repo, Path: root.Path, Text: "root"},
			ok:    true,
		},
		{
			name:  "this Mac's beats the one built in",
			found: KindFilesFound{Repo: repo, Dirs: dirs, Mac: onMac, BuiltIn: inNg},
			want:  mac,
			ok:    true,
		},
		{
			name:  "the one built in when the repo has only another file",
			found: KindFilesFound{Repo: repo, Dirs: dirs, Read: []RepoFile{other}, BuiltIn: inNg},
			want:  builtIn,
			ok:    true,
		},
		{
			name:  "a file read from a folder not looked in is not the file",
			found: KindFilesFound{Repo: repo, Dirs: dirs[1:], Read: []RepoFile{app}, BuiltIn: inNg},
			want:  builtIn,
			ok:    true,
		},
		{
			name:  "an agent on a name takes this Mac's",
			found: KindFilesFound{Mac: onMac, BuiltIn: inNg},
			want:  mac,
			ok:    true,
		},
		{
			name:  "none anywhere",
			found: KindFilesFound{Repo: repo, Dirs: dirs},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := tt.found.Nearest(PromptName)
			if got != tt.want || ok != tt.ok {
				t.Errorf("Nearest() = %+v, %v, want %+v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestAgent_CheckKind(t *testing.T) {
	const macDir = "/home/dev/.config/ng/agents/reviewer/"
	dirs := []KindDir{{Level: KindInApp, Path: "apps/api/.ng/agents/reviewer/"}, {Level: KindInRoot, Path: ".ng/agents/reviewer/"}}
	onTicket := KindFilesFound{Repo: Repo{Name: "github.com/northgain/monorepo"}, Dirs: dirs, MacDir: macDir}
	inRepo := onTicket
	inRepo.Read = []RepoFile{{Path: ".ng/agents/reviewer/agent.toml"}}
	onlyDockerfile := onTicket
	onlyDockerfile.Read = []RepoFile{{Path: ".ng/agents/reviewer/Dockerfile"}}
	const nowhere = `"reviewer" is not a kind: pick from worker; ng looked in github.com/northgain/monorepo/apps/api/.ng/agents/reviewer/, ` +
		`github.com/northgain/monorepo/.ng/agents/reviewer/, ` + macDir + `, the kinds built into ng`
	tests := []struct {
		name  string
		known []string
		found KindFilesFound
		// want is empty for a kind that exists.
		want string
	}{
		{name: "a file in the repo makes the kind", known: []string{"worker"}, found: inRepo},
		{name: "a kind this Mac or ng has exists, whatever files it holds", known: []string{"reviewer", "worker"}, found: onTicket},
		{name: "found nowhere for a ticket names every place", known: []string{"worker"}, found: onTicket, want: nowhere},
		{name: "a Dockerfile alone in the repo makes no kind", known: []string{"worker"}, found: onlyDockerfile, want: nowhere},
		{
			name: "found nowhere for a name looks in no repo", known: []string{"worker"}, found: KindFilesFound{MacDir: macDir},
			want: `"reviewer" is not a kind: pick from worker; ng looked in ` + macDir + `, the kinds built into ng`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ""
			if err := (Agent{Target: "api-42", Kind: "reviewer"}).CheckKind(tt.known, tt.found); err != nil {
				got = err.Error()
			}
			if got != tt.want {
				t.Errorf("CheckKind() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestKindFile_WhereNamesItForTheUser(t *testing.T) {
	repo := Repo{Name: "github.com/northgain/monorepo"}
	tests := []struct {
		file KindFile
		want string
	}{
		{file: KindFile{Level: KindInApp, Repo: repo, Path: "apps/api/.ng/agents/worker/prompt.md"}, want: "github.com/northgain/monorepo/apps/api/.ng/agents/worker/prompt.md"},
		{file: KindFile{Level: KindInRoot, Repo: repo, Path: ".ng/agents/w\x1b]0;x\x07/prompt.md"}, want: "github.com/northgain/monorepo/.ng/agents/w]0;x/prompt.md"},
		{file: KindFile{Level: KindOnMac, Path: "/home/dev/.config/ng/agents/worker/prompt.md"}, want: "/home/dev/.config/ng/agents/worker/prompt.md"},
		{file: KindFile{Level: KindBuiltIn, Path: "worker/prompt.md"}, want: "the worker/prompt.md built into ng"},
	}
	for _, tt := range tests {
		t.Run(string(tt.file.Level), func(t *testing.T) {
			if got := tt.file.Where(); got != tt.want {
				t.Errorf("Where() = %q, want %q", got, tt.want)
			}
		})
	}
}
