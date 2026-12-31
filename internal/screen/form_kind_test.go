package screen

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

// picking is a screen whose tracker gives api-42 one open child, and that offers the orchestrator.
func picking(t *testing.T, docker *agenttest.Docker) model {
	t.Helper()
	m, _ := controlled(t, docker, agenttest.Keychain{"fake.acme": "tok-s3cret"})
	trackerOf(t, m).Tree = []ng.TicketChild{{Ticket: "api-43", Title: "A part", Open: true, Parent: "api-42", Blockers: []string{}}}
	m.controls.choices.Kinds = agenttest.Kinds{"worker": {}, "orchestrator": {}, "griller": {}}
	m.controls.start.Kinds = agenttest.Kinds{"worker": {Prompt: "Work.\n"}, "orchestrator": {Prompt: "Orchestrate.\n"}}
	return m
}

// trackerOf is the fake tracker controlled gave the screen's start and form.
func trackerOf(t *testing.T, m model) *agenttest.Tracker {
	t.Helper()
	tracker, ok := m.controls.start.Tickets.Trackers.(*agenttest.Tracker)
	if !ok {
		t.Fatal("the start has no fake tracker")
	}
	return tracker
}

func tab() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyTab} }

func TestPress_TheFormPicksTheKindOnceATicketIsTypedAndSaysWhy(t *testing.T) {
	docker := &agenttest.Docker{}
	m := press(t, openedForm(t, picking(t, docker)), "api-42")

	m, read := update(t, m, tab())
	if read == nil || !strings.Contains(text(m), "Reading api-42's child tickets…") {
		t.Fatalf("leaving the ticket does not read its children:\n%s", text(m))
	}
	m, _ = update(t, m, read())

	if got := text(m); !strings.Contains(got, "[orchestrator]") || !strings.Contains(got, "1 open child ticket, so an orchestrator") {
		t.Errorf("the form does not pick the orchestrator and say why:\n%s", got)
	}
	if m.form.request().Kind != "" {
		t.Errorf("the form sends the kind %q, want none so the start picks it again", m.form.request().Kind)
	}
	_, start := update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	start()
	if docker.Labels["ng.kind"] != ng.OrchestratorKind {
		t.Errorf("labels = %v, want an orchestrator started", docker.Labels)
	}
}

func TestPress_TheFormLeavesAKindTheUserPicked(t *testing.T) {
	tests := []struct {
		name string
		act  func(t *testing.T, m model) model
	}{
		{
			name: "picked before the ticket is typed, so nothing is read",
			act: func(t *testing.T, m model) model {
				t.Helper()
				m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyUp})
				m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyRight})
				m, _ = update(t, m, tab())
				m, read := update(t, press(t, m, "api-42"), tab())
				if read != nil {
					t.Error("leaving the field read children for a kind the user picked")
				}
				return m
			},
		},
		{
			name: "picked while the children were read",
			act: func(t *testing.T, m model) model {
				t.Helper()
				m, read := update(t, press(t, m, "api-42"), tab())
				for m.form.field != kindField {
					m, _ = update(t, m, tab())
				}
				m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyRight})
				m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyRight})
				m, _ = update(t, m, read())
				return m
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := openedForm(t, picking(t, &agenttest.Docker{}))

			m = tt.act(t, m)

			if got := text(m); !strings.Contains(got, "[griller]") || strings.Contains(got, "open child") {
				t.Errorf("the form changed the kind the user picked:\n%s", got)
			}
		})
	}
}

func TestPress_TheFormDropsAPickForATicketSinceChanged(t *testing.T) {
	m := press(t, openedForm(t, picking(t, &agenttest.Docker{})), "api-42")
	m, read := update(t, m, tab())
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})

	m, _ = update(t, m, read())

	if got := text(m); strings.Contains(got, "[orchestrator]") || strings.Contains(got, "open child") {
		t.Errorf("the form shows a pick for api-42 beside api-4:\n%s", got)
	}
}

func TestPress_TheFormSaysATicketsAgentStartsAgainAndReadsNothing(t *testing.T) {
	m := picking(t, &agenttest.Docker{})
	m, _ = update(t, m, list(listed("api-42", ng.OrchestratorKind, ng.Repo{}, ng.Activity{State: ng.AgentWorking})))
	m = press(t, openedForm(t, m), "api-42")

	m, read := update(t, m, tab())

	if got := text(m); read != nil || !strings.Contains(got, "Starts api-42's agent again, whatever its kind.") {
		t.Errorf("the form does not say the agent starts again, or read children:\n%s", got)
	}
	if m.form.request().Kind != "" {
		t.Errorf("the form sends the kind %q, want none so the agent keeps its own", m.form.request().Kind)
	}
}

func TestDraw_TheFormSaysWhyItCannotPickAKindAndFitsTheSmallestScreen(t *testing.T) {
	m := picking(t, &agenttest.Docker{})
	trackerOf(t, m).ChildrenErr = errors.New("fake children api-42: usage: ng-tracker get|start <ticket>")
	m.width, m.height = leastWidth, leastHeight
	m = press(t, openedForm(t, withRepos(m, 6, ng.RepoChoice{})), "api-42")

	m, read := update(t, m, tab())
	m, _ = update(t, m, read())

	got := text(m)
	for _, want := range []string{"fake could not give the children of api-42", "Repos", "esc cancel"} {
		if !strings.Contains(got, want) {
			t.Errorf("the form does not show %q:\n%s", want, got)
		}
	}
}

func TestDraw_TheFormMarksNoKindForATicketWhoseChildrenAreNotReadYet(t *testing.T) {
	m := press(t, openedForm(t, picking(t, &agenttest.Docker{})), "api-42")

	got := text(m)

	if strings.Contains(got, "[worker]") || !strings.Contains(got, "Picked from api-42's child tickets as it starts.") {
		t.Errorf("the form marks a kind it will not send:\n%s", got)
	}
}

func TestPress_TheFormReadsChildrenAgainAfterAFailedRead(t *testing.T) {
	m := picking(t, &agenttest.Docker{})
	trackerOf(t, m).ChildrenErr = errors.New("offline")
	m = press(t, openedForm(t, m), "api-42")
	m, read := update(t, m, tab())
	m, _ = update(t, m, read())
	trackerOf(t, m).ChildrenErr = nil
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})

	m, read = update(t, m, tab())

	if read == nil {
		t.Fatal("leaving the ticket again does not read its children again")
	}
	if m, _ = update(t, m, read()); !strings.Contains(text(m), "[orchestrator]") {
		t.Errorf("the form does not pick once the children can be read:\n%s", text(m))
	}
}

func TestUpdate_AStartsRowMovesToThePanelOfTheKindItPicked(t *testing.T) {
	m := picking(t, &agenttest.Docker{})
	m = m.withStart(start{agent: ng.Agent{Target: "api-42"}, request: ng.StartRequest{Target: "api-42"}, step: "Starting…"})

	m, _ = update(t, m, startKindMsg{target: "api-42", kind: ng.OrchestratorKind})

	if s, _ := m.startOf("api-42"); s.agent.Kind != ng.OrchestratorKind || paneOf(ng.ListedAgent{Agent: s.agent}) != orchestratorsPane {
		t.Errorf("the start's row is %+v in pane %v, want it among the orchestrators", s.agent, paneOf(ng.ListedAgent{Agent: s.agent}))
	}
}

func TestPress_FromNoKindMarkedTheFirstPressLandsOnAnEnd(t *testing.T) {
	tests := []struct {
		name string
		key  rune
		want string
	}{
		{"right lands on the first kind", tea.KeyRight, "[worker]"},
		{"left lands on the last kind", tea.KeyLeft, "[orchestrator]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := press(t, openedForm(t, picking(t, &agenttest.Docker{})), "api-42")
			m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyUp})

			m, _ = update(t, m, tea.KeyPressMsg{Code: tt.key})

			if got := text(m); !strings.Contains(got, tt.want) {
				t.Errorf("the kind marked is not %s:\n%s", tt.want, got)
			}
		})
	}
}

func TestPress_TheFormDoesNotReadAgainForAPrefixNoTrackerDefines(t *testing.T) {
	m := press(t, openedForm(t, picking(t, &agenttest.Docker{})), "web-1")
	m, read := update(t, m, tab())
	m, _ = update(t, m, read())
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})

	_, read = update(t, m, tab())

	if read != nil {
		t.Error("leaving the ticket reads its children again, though no tracker file defines its prefix")
	}
}

func TestPress_AStartWhoseKindIsNotPickedYetShowsAmongTheWorkers(t *testing.T) {
	m := press(t, openedForm(t, picking(t, &agenttest.Docker{})), "api-42")

	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if s, _ := m.startOf("api-42"); s.agent.Kind != ng.WorkerKind {
		t.Errorf("the start's row has the kind %q, want a worker's until the start picks", s.agent.Kind)
	}
}
