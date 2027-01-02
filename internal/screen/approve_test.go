package screen

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

// withApprovals is the screen with the orchestrator lead selected, which the hub says has waiting.
func withApprovals(t *testing.T, waiting ...ng.Approval) (model, *agenttest.Docker) {
	t.Helper()
	m, docker, _ := withTeams(t, agenttest.Lead, agenttest.Lead)
	docker.Waiting = waiting
	m = heardApprovals(t, m, waiting)
	return press(t, m, orchestratorsPane.key()), docker
}

// heardApprovals is the screen once the hub says what waits. Lead has the token it asks with.
func heardApprovals(t *testing.T, m model, waiting []ng.Approval) model {
	t.Helper()
	agents := slices.Clone(m.listed)
	for i, a := range agents {
		if a.Target == agenttest.Lead {
			agents[i].HubToken = agenttest.LeadOn(agenttest.Lead).HubToken
		}
	}
	m, _ = update(t, m, agentsMsg{WatchUpdate: agent.WatchUpdate{Agents: agents, WorkersKnown: true, Approvals: waiting}})
	return m
}

func stopAndStart() []ng.Approval {
	stop := agenttest.WaitsFor(ng.RequestStop, ng.ApprovalDetails{Running: true})
	start := agenttest.WaitsFor(ng.RequestStart, ng.ApprovalDetails{New: true, Harness: "fake"})
	start.Key = "f" + start.Key[1:]
	return []ng.Approval{stop, start}
}

func TestPress_AShowsAWaitingRequestAndTheAnswerClearsIt(t *testing.T) {
	for answer, want := range map[string]struct{ call, says string }{
		"y": {"decide-request true", "You let orchestrator lead stop worker scratch."},
		"n": {"decide-request false", "You did not let orchestrator lead stop worker scratch."},
	} {
		t.Run(answer, func(t *testing.T) {
			m, docker := withApprovals(t, stopAndStart()[0])
			row := text(m)

			m = press(t, m, "A")
			box := text(m)
			m, run := update(t, m, key(answer))
			if run == nil {
				t.Fatalf("the answer ran nothing:\n%s", box)
			}
			m, _ = update(t, m, run())
			m = heardApprovals(t, m, docker.Waiting)

			for _, shows := range []string{"Asks to stop worker scratch", "1 to answer", "A answer"} {
				if !strings.Contains(row, shows) {
					t.Errorf("the screen does not say %q:\n%s", shows, row)
				}
			}
			if !strings.Contains(box, "Let it stop worker scratch?") || !strings.Contains(box, "Orchestrator lead asked for it") {
				t.Errorf("the box does not say what is asked:\n%s", box)
			}
			got := text(m)
			if !strings.Contains(got, want.says) || strings.Contains(got, "Asks to stop") || strings.Contains(got, "to answer") {
				t.Errorf("the screen does not say %q, or the request still shows:\n%s", want.says, got)
			}
			if !slices.Equal(docker.Calls, []string{want.call}) {
				t.Errorf("the calls were %q, want only %q", docker.Calls, want.call)
			}
		})
	}
}

func TestPress_AMovesBetweenRequestsAndEscAnswersNone(t *testing.T) {
	m, docker := withApprovals(t, stopAndStart()...)
	row := text(m)

	m = press(t, m, "A")
	first := text(m)
	m = press(t, m, "j")
	second := text(m)
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyEscape})

	if !strings.Contains(row, "Asks you for 2 things") {
		t.Errorf("the row does not say how many wait:\n%s", row)
	}
	if !strings.Contains(first, "1 of 2") || !strings.Contains(second, "Let it start worker scratch?") || !strings.Contains(second, "Fix the build.") {
		t.Errorf("the box does not show each request:\n%s\n%s", first, second)
	}
	if got := text(m); strings.Contains(got, "Let it") || len(docker.Calls) != 0 {
		t.Errorf("esc left the box open or answered %q:\n%s", docker.Calls, got)
	}
}

func TestPress_ASaysSoWithNothingToAnswer(t *testing.T) {
	m, docker := withApprovals(t)

	got := text(press(t, m, "A"))

	if !strings.Contains(got, "lead asked nothing that waits for you.") || len(docker.Calls) != 0 {
		t.Errorf("it does not say that nothing waits:\n%s", got)
	}
}

func TestPress_AWindowTooSmallForTheBoxLetsNothingBeAnswered(t *testing.T) {
	m, docker := withApprovals(t, stopAndStart()...)
	m = press(t, m, "A")
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 80, Height: 8})

	m = press(t, m, "j")
	_, run := update(t, m, key("y"))

	if run != nil || len(docker.Calls) != 0 {
		t.Errorf("y answered a request that is not shown: %q", docker.Calls)
	}
}

func TestUpdate_AnAnswerThatWasNotKeptSaysWhy(t *testing.T) {
	gone := ng.ApprovalGone(stopAndStart()[0])
	for name, tt := range map[string]struct {
		msg  decidedMsg
		want string
	}{
		"a hub that did not answer": {decidedMsg{err: errors.New("the hub is busy")}, "the hub is busy"},
		"a request that is gone":    {decidedMsg{result: agent.DecideResult{Diagnostics: []ng.Diagnostic{gone}}}, gone.Summary},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := withApprovals(t, stopAndStart()[0])

			m, _ = update(t, m, tt.msg)

			if got := m.note.text; !strings.Contains(got, tt.want) || strings.Contains(got, "You ") {
				t.Errorf("the note is %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUpdate_ARequestTheUserCanNoLongerAnswerDoesNotShow(t *testing.T) {
	m, _ := withApprovals(t, stopAndStart()[0])

	m, _ = update(t, m, agentsMsg{at: agenttest.StoppedAt().Add(25 * time.Hour), WatchUpdate: agent.WatchUpdate{Agents: m.listed, WorkersKnown: true, Approvals: stopAndStart()[:1]}})

	if got := text(m); strings.Contains(got, "to answer") {
		t.Errorf("it still shows:\n%s", got)
	}
}

func TestApproveLines_SaysWhenTheBoxLeavesSomeOut(t *testing.T) {
	got := approveLines(slices.Repeat([]string{"a line"}, 30), 10)

	if len(got) != 10 || got[9] != "… ng ls --json gives the rest" {
		t.Errorf("approveLines() = %q, want 10 lines, the last saying where the rest is", got)
	}
}
