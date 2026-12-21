package ng

import "testing"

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
			got, refused := tt.agent.Prompt(tt.prompt, ticket)
			if refused != nil || got != tt.want {
				t.Errorf("Prompt() = %q, %+v, want %q", got, refused, tt.want)
			}
		})
	}
}

func TestAgent_PromptLeavesPlaceholdersInTheTicketsTextAlone(t *testing.T) {
	agent := Agent{Target: "api-42", Kind: "worker", OnTicket: true}

	got, refused := agent.Prompt("{{.Ticket.Body}}", &TicketDetails{Body: "{{.Ticket.ID}} {{template \"x\"}}"})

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
			got, refused := tt.agent.Prompt(tt.prompt, &TicketDetails{})
			if refused == nil || got != "" || refused.Reason != ReasonUnusable || refused.Summary != "ng cannot fill the placeholders of worker/prompt.md" {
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

	_, _ = Agent{Target: "api-42", Kind: "worker", OnTicket: true}.Prompt("Work.", nil)
}
