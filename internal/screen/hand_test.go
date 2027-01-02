package screen

import (
	"context"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

// withTeams shows scratch, selected, which owner has unless it is empty, beside orchestrators.
func withTeams(t *testing.T, owner string, orchestrators ...string) (model, *agenttest.Docker, <-chan tea.Msg) {
	t.Helper()
	docker := agenttest.LeadsWorker()
	worker := agenttest.Joined(agenttest.Scratch())
	agents := []ng.ListedAgent{{Agent: worker, Activity: ng.Activity{State: ng.AgentWorking}}}
	for _, target := range orchestrators {
		lead := agenttest.Joined(ng.Agent{Target: target, Kind: ng.OrchestratorKind, Harness: "fake"})
		docker.Listed = append(docker.Listed, ng.AgentContainer{Name: lead.Container(), Labels: lead.Labels(), State: ng.ContainerRunning})
		docker.HubKnows = append(docker.HubKnows, lead.HubAgent())
		agents = append(agents, ng.ListedAgent{Agent: lead, Activity: ng.Activity{State: ng.AgentWaiting}})
	}
	docker.HubOwned = nil
	if owner != "" {
		docker.HubOwned = []ng.HubWorker{{HubAgent: worker.HubAgent(), Orchestrator: owner}}
	}
	m, told := controlled(t, docker, agenttest.Keychain{})
	m, _ = update(t, m, agentsMsg{WatchUpdate: agent.WatchUpdate{Agents: agents, Workers: docker.HubOwned, WorkersKnown: true}})
	m, _ = update(t, m, key(workersPane.key()))
	if at, found := m.current(); !found || at.Target != "scratch" {
		t.Fatalf("the selected agent is %q, want scratch", at.Target)
	}
	return m, docker, told
}

func TestPress_HOpensTheBoxAndItsAnswerHandsTheWorkerOver(t *testing.T) {
	tests := []struct {
		name, owner string
		leads       []string
		answer      []tea.KeyPressMsg
		shows       []string
		call, says  string
	}{
		{name: "to the first", leads: []string{"lead", "other"}, answer: []tea.KeyPressMsg{{Code: tea.KeyEnter}},
			shows: []string{"Hand over worker scratch", "It has no orchestrator.", "› lead", "other", "enter hand over"}, call: "hand-worker from  to lead", says: "Handed worker scratch to orchestrator lead."},
		{name: "to another picked", leads: []string{"lead", "other"}, answer: []tea.KeyPressMsg{key("j"), {Code: tea.KeyEnter}},
			shows: []string{"› lead"}, call: "hand-worker from  to other", says: "Handed worker scratch to orchestrator other."},
		{name: "back", owner: "lead", leads: []string{"lead"}, answer: []tea.KeyPressMsg{key("b")},
			shows: []string{"It is lead's.", "b take back"}, call: "hand-worker from lead to ", says: "Took worker scratch back from orchestrator lead."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, docker, _ := withTeams(t, tt.owner, tt.leads...)

			m = press(t, m, "H")
			box := text(m)
			var run tea.Cmd
			for _, answer := range tt.answer {
				m, run = update(t, m, answer)
			}
			if run == nil {
				t.Fatalf("the answer ran nothing:\n%s", box)
			}
			m, _ = update(t, m, run())

			for _, want := range tt.shows {
				if !strings.Contains(box, want) {
					t.Errorf("the box does not say %q:\n%s", want, box)
				}
			}
			if got := text(m); strings.Contains(got, "Hand over worker scratch") || !strings.Contains(got, tt.says) {
				t.Errorf("the screen does not say %q, or the box is still open:\n%s", tt.says, got)
			}
			if !slices.Equal(docker.Calls, []string{tt.call}) {
				t.Errorf("the calls were %q, want only %q", docker.Calls, tt.call)
			}
		})
	}
}

func TestPress_HAsksBeforeItTakesAWorkerFromAnotherOrchestrator(t *testing.T) {
	for answer, want := range map[string]struct{ says, owner string }{
		"y": {says: "Handed worker scratch to orchestrator other, and took it from orchestrator lead.", owner: "other"},
		"n": {says: "Nothing handed over.", owner: "lead"},
	} {
		t.Run(answer, func(t *testing.T) {
			m, docker, told := withTeams(t, "lead", "lead", "other")
			m, run := update(t, press(t, m, "H"), tea.KeyPressMsg{Code: tea.KeyEnter})
			ended := make(chan tea.Msg, 1)
			go func() { ended <- run() }()

			m, _ = update(t, m, nextOf[askMsg](t, told))
			m = settled(t, m)
			question := text(m)
			m = press(t, m, answer)
			m, _ = update(t, m, nextOf[handedMsg](t, ended))

			if !strings.Contains(question, "Hand worker scratch to orchestrator other?") || !strings.Contains(question, "worker scratch is orchestrator lead's.") {
				t.Errorf("the question does not say who has the worker:\n%s", question)
			}
			if got := text(m); !strings.Contains(got, want.says) || docker.HubOwned[0].Orchestrator != want.owner {
				t.Errorf("the worker is %s's, want %s's, and the screen saying %q:\n%s", docker.HubOwned[0].Orchestrator, want.owner, want.says, got)
			}
		})
	}
}

func TestPress_HOpensNoBoxWithNothingToHandOver(t *testing.T) {
	m, docker, _ := withTeams(t, "")
	alone := text(press(t, m, "H"))
	m, _, _ = withTeams(t, "", "lead")
	onLead := text(press(t, m, orchestratorsPane.key()+"H"))

	if want := "There is no orchestrator to hand worker scratch to. N starts one."; !strings.Contains(alone, want) {
		t.Errorf("with no orchestrator it does not say %q:\n%s", want, alone)
	}
	if want := "Only a worker can be handed over, not orchestrator lead"; !strings.Contains(onLead, want) || strings.Contains(onLead, "H hand") {
		t.Errorf("on an orchestrator it does not say %q, or offers H:\n%s", want, onLead)
	}
	if len(docker.Calls) != 0 {
		t.Errorf("the calls were %q, want none", docker.Calls)
	}
}

func TestPress_TheBoxKeepsThePickedOrchestratorInView(t *testing.T) {
	m, _, _ := withTeams(t, "", "a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8")

	got := text(press(t, m, "Hjjjjjjjjj"))

	if !strings.Contains(got, "› a8") || !strings.Contains(got, "↑ 2") {
		t.Errorf("the box does not show the last one picked, and how many are above:\n%s", got)
	}
}

func TestHandWorker_CancelledWithTheScreenSaysWhatItLeft(t *testing.T) {
	m, docker, _ := withTeams(t, "", "lead")
	ended, end := context.WithCancel(t.Context())
	end()
	docker.HubErr = context.Canceled
	m.controls.left = &leftBehind{}
	m.controls.inBackground = func(do func(context.Context) tea.Msg) tea.Cmd {
		return func() tea.Msg { return do(ended) }
	}

	m.controls.handWorker(agenttest.Scratch(), "lead")()

	if left := m.controls.left.all(); len(left) != 1 || left[0].Fix != "ng hand scratch lead" {
		t.Errorf("it left behind %+v, want the command that finishes it", left)
	}
}
