package agent

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

type runnerIs bool

func (r runnerIs) RunnerRuns(context.Context, string) (bool, error) { return bool(r), nil }

type decideAsker struct {
	yes   bool
	asked int
}

func (a *decideAsker) ConfirmRequest(context.Context, DecideQuestion) (bool, error) {
	a.asked++
	return a.yes, nil
}

func (w *world) decide() Decide {
	return Decide{Hub: agenttest.Hub(), Containers: w.hubs, Approvals: w.docker, Runner: runnerIs(true), Now: agenttest.StoppedAt}
}

// asksUser is a world whose hub holds count requests for the user.
func asksUser(count int) *world {
	w := newWorld()
	for n := range count {
		waiting := agenttest.WaitsFor(ng.RequestStop, ng.ApprovalDetails{Running: true})
		waiting.Key = string("abcdef"[n]) + waiting.Key[1:]
		w.docker.Waiting = append(w.docker.Waiting, waiting)
	}
	return w
}

func TestDecide_AnswersTheRequestPickedAndASecondRunFindsNone(t *testing.T) {
	for name, tt := range map[string]struct {
		in    DecideInput
		asker *decideAsker
		call  string
	}{
		"a yes the user confirms": {in: DecideInput{Allow: true}, asker: &decideAsker{yes: true}, call: "decide-request true"},
		"a yes given before":      {in: DecideInput{Allow: true, Yes: true}, call: "decide-request true"},
		"a no asks nothing":       {in: DecideInput{}, call: "decide-request false"},
	} {
		t.Run(name, func(t *testing.T) {
			w := asksUser(1)
			if tt.asker != nil {
				tt.in.Ask = tt.asker
			}

			first, firstErr := w.decide().Run(t.Context(), tt.in)
			second, secondErr := w.decide().Run(t.Context(), tt.in)

			if firstErr != nil || first.Failed() || !first.Decided {
				t.Errorf("first Run() = %+v, %v, want it answered", first, firstErr)
			}
			if secondErr != nil || second.Failed() || second.Decided || second.Approval != nil {
				t.Errorf("second Run() = %+v, %v, want nothing done", second, secondErr)
			}
			if !slices.Equal(w.docker.Calls, []string{tt.call}) {
				t.Errorf("the calls were %q, want only %q", w.docker.Calls, tt.call)
			}
		})
	}
}

func TestDecide_LeavesARequestItMayNotAnswer(t *testing.T) {
	for name, tt := range map[string]struct {
		waiting int
		in      DecideInput
		change  func(*world)
		refused ng.Reason
		err     error
	}{
		"the user says no to the question": {waiting: 1, in: DecideInput{Allow: true, Ask: &decideAsker{}}},
		"no one to ask":                    {waiting: 1, in: DecideInput{Allow: true}, err: ng.ErrNoOneToAsk},
		"more than one and none named":     {waiting: 2, in: DecideInput{Allow: true, Yes: true}, refused: ng.ReasonUnusable},
		"an ID that waits no more":         {waiting: 1, in: DecideInput{ID: "ffffffff", Allow: true, Yes: true}, refused: ng.ReasonNotFound},
		"a hub that is down":               {waiting: 1, in: DecideInput{Yes: true, Allow: true}, change: func(w *world) { w.hubs = &agenttest.Hubs{} }, refused: ng.ReasonNotRunning},
	} {
		t.Run(name, func(t *testing.T) {
			w := asksUser(tt.waiting)
			if tt.change != nil {
				tt.change(w)
			}

			result, err := w.decide().Run(t.Context(), tt.in)

			if !errors.Is(err, tt.err) || result.Decided || len(w.docker.Waiting) != tt.waiting || len(w.docker.Calls) != 0 {
				t.Errorf("Run() = %+v, %v with the calls %q, want nothing answered and %v", result, err, w.docker.Calls, tt.err)
			}
			if stopped, failed := ng.StoppedBy(result.Diagnostics); failed != (tt.refused != "") || stopped.Reason != tt.refused {
				t.Errorf("it was refused with %+v, want %q", result.Diagnostics, tt.refused)
			}
		})
	}
}

func TestDecide_WarnsThatAYesWaitsForAnNgRun(t *testing.T) {
	for allow, warned := range map[bool]int{true: 1, false: 0} {
		decide := asksUser(1).decide()
		decide.Runner = runnerIs(false)

		result, err := decide.Run(t.Context(), DecideInput{Allow: allow, Yes: true})

		if err != nil || !result.Decided || result.Failed() || len(result.Diagnostics) != warned {
			t.Errorf("Run() for %t = %+v, %v, want it answered with %d warnings", allow, result, err, warned)
		}
	}
}

func TestDecide_SaysWhenAnotherAnsweredMeanwhile(t *testing.T) {
	w := asksUser(1)
	w.docker.Answered = true

	result, err := w.decide().Run(t.Context(), DecideInput{Allow: true, Yes: true})

	if err != nil || !result.Failed() || result.Decided {
		t.Errorf("Run() = %+v, %v, want it refused", result, err)
	}
}

func TestList_ReadsWhatWaitsForTheUserOnlyWithAnOrchestratorAndAHubThatAnswers(t *testing.T) {
	unread := errors.New("the hub is busy")
	for name, tt := range map[string]struct {
		leads   []string
		health  ng.ContainerHealth
		err     error
		waiting int
		warned  bool
	}{
		"an orchestrator":       {leads: []string{"lead"}, health: ng.HealthHealthy, waiting: 1},
		"no orchestrator":       {health: ng.HealthHealthy},
		"a hub that is down":    {leads: []string{"lead"}, health: ng.HealthUnhealthy},
		"a hub that cannot say": {leads: []string{"lead"}, health: ng.HealthHealthy, err: unread, warned: true},
	} {
		t.Run(name, func(t *testing.T) {
			hub, docker := agenttest.Hub(), agenttest.Teams("", tt.leads...)
			docker.Listed = append(docker.Listed, ng.AgentContainer{Name: hub.Container, Labels: hub.Labels(), State: ng.ContainerRunning, Image: hub.Image.Tag(), Health: tt.health})
			docker.Waiting, docker.WaitingErr = []ng.Approval{agenttest.WaitsFor(ng.RequestStop, ng.ApprovalDetails{})}, tt.err
			if tt.err != nil {
				docker.Waiting = nil
			}

			result, err := List{Containers: docker, Waking: Waking{Hub: hub}, Approvals: docker}.Run(t.Context(), ListInput{})

			if err != nil || len(result.Approvals) != tt.waiting || (result.ApprovalsUnread != nil) != tt.warned || len(result.Agents) != 1+len(tt.leads) {
				t.Errorf("Run() = %+v, %v, want %d waiting, and a warning: %t", result, err, tt.waiting, tt.warned)
			}
		})
	}
}
