package agent

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func (w *world) hand() Hand {
	return Hand{Locks: w.locks, Kinds: w.kinds, Containers: w.docker, Hubs: w.start().Hubs, Teams: w.docker}
}

// handWorld holds scratch, a worker that runs, and the orchestrators lead and other, all known to the hub. owner has scratch, or no one when it is empty.
func handWorld(owner string) *world {
	w := newWorld()
	w.docker = agenttest.LeadsWorker()
	worker := agenttest.Joined(agenttest.Scratch())
	w.docker.HubOwned = nil
	if owner != "" {
		w.docker.HubOwned = []ng.HubWorker{{HubAgent: worker.HubAgent(), Orchestrator: owner}}
	}
	for _, target := range []string{agenttest.Lead, "other"} {
		lead := agenttest.Joined(ng.Agent{Target: target, Kind: ng.OrchestratorKind, Harness: "fake"})
		w.docker.Listed = append(w.docker.Listed, ng.AgentContainer{Name: lead.Container(), Labels: lead.Labels(), State: ng.ContainerRunning})
		w.docker.HubKnows = append(w.docker.HubKnows, lead.HubAgent())
	}
	return w
}

// handAsker gives the one answer yes to every question, and keeps each question.
type handAsker struct {
	yes   bool
	asked []HandQuestion
}

func (a *handAsker) ConfirmHandWorker(_ context.Context, question HandQuestion) (bool, error) {
	a.asked = append(a.asked, question)
	return a.yes, nil
}

func TestHand_MovesTheWorkerAndASecondRunChangesNothing(t *testing.T) {
	for name, tt := range map[string]struct {
		owner  string
		in     HandInput
		action ng.HandAction
		call   string
	}{
		"handed over":                    {in: HandInput{Worker: "scratch", To: "lead"}, action: ng.HandWorker, call: "hand-worker from  to lead"},
		"taken back":                     {owner: "lead", in: HandInput{Worker: "scratch"}, action: ng.TakeWorkerBack, call: "hand-worker from lead to "},
		"moved, as the user said before": {owner: "other", in: HandInput{Worker: "scratch", To: "lead", Yes: true}, action: ng.HandWorker, call: "hand-worker from other to lead"},
	} {
		t.Run(name, func(t *testing.T) {
			w := handWorld(tt.owner)

			first, firstErr := w.hand().Run(t.Context(), tt.in)
			second, secondErr := w.hand().Run(t.Context(), tt.in)

			if firstErr != nil || first.Failed() || !slices.Equal(first.Actions, []ng.HandAction{tt.action}) || first.Agent.Kind != ng.WorkerKind {
				t.Errorf("first Run() = %+v, %v, want %s", first, firstErr, tt.action)
			}
			if secondErr != nil || second.Failed() || len(second.Actions) != 0 {
				t.Errorf("second Run() = %+v, %v, want nothing done", second, secondErr)
			}
			if !slices.Equal(w.docker.Calls, []string{tt.call}) {
				t.Errorf("the calls were %q, want only %q, and the agent left running", w.docker.Calls, tt.call)
			}
			if w.locks.Released != 2 || w.hubs.Released != 1 {
				t.Errorf("released the worker's lock %d times and the hub's %d, want 2 and 1", w.locks.Released, w.hubs.Released)
			}
		})
	}
}

func TestHand_TakesAWorkerFromAnotherOrchestratorOnlyWhenTheUserSaysSo(t *testing.T) {
	for name, tt := range map[string]struct {
		asker *handAsker
		moved bool
		err   error
	}{
		"yes": {asker: &handAsker{yes: true}, moved: true}, "no": {asker: &handAsker{}}, "no one to ask": {err: ng.ErrNoOneToAsk},
	} {
		t.Run(name, func(t *testing.T) {
			w := handWorld("other")
			in := HandInput{Worker: "scratch", To: "lead"}
			if tt.asker != nil {
				in.Ask = tt.asker
			}

			result, err := w.hand().Run(t.Context(), in)

			if !errors.Is(err, tt.err) || (len(result.Actions) > 0) != tt.moved || (len(w.docker.Calls) > 0) != tt.moved || result.Declined != (tt.asker != nil && !tt.moved) {
				t.Errorf("Run() = %+v, %v with the calls %q, want it moved: %t", result, err, w.docker.Calls, tt.moved)
			}
			if tt.asker != nil && (len(tt.asker.asked) != 1 || tt.asker.asked[0].Handover.From != "other") {
				t.Errorf("asked %+v, want one question naming who has it", tt.asker.asked)
			}
		})
	}
}

func TestHand_RefusesAndChangesNothing(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*world)
		in     HandInput
		want   ng.Reason
	}{
		"a name no agent may have":          {in: HandInput{Worker: "../x", To: "lead"}, want: ng.ReasonUnusable},
		"an orchestrator no agent may be":   {in: HandInput{Worker: "scratch", To: "--yes"}, want: ng.ReasonUnusable},
		"a worker another ng is at work on": {change: func(w *world) { w.locks.Held = "scratch" }, in: HandInput{Worker: "scratch", To: "lead"}, want: ng.HeldElsewhere("scratch", "agent").Reason},
		"a worker that is not there":        {change: func(w *world) { w.docker.Container = ng.ContainerMissing }, in: HandInput{Worker: "scratch", To: "lead"}, want: ng.ReasonNotFound},
		"an orchestrator that is not there": {change: func(w *world) {
			w.docker.Listed = []ng.AgentContainer{{Name: "ng-scratch", Labels: w.docker.Labels, State: ng.ContainerRunning}}
			w.docker.Container, w.docker.Labels = ng.ContainerMissing, nil
		}, in: HandInput{Worker: "scratch", To: "lead"}, want: ng.ReasonNotFound},
		"an orchestrator":                      {in: HandInput{Worker: "other", To: "lead"}, want: ng.ReasonUnusable},
		"a hub that is stopped":                {change: func(w *world) { w.hubs.Container.State = ng.ContainerStopped }, in: HandInput{Worker: "scratch", To: "lead"}, want: ng.ReasonNotRunning},
		"a worker that moved since ng looked":  {change: func(w *world) { w.docker.HandMoved = true }, in: HandInput{Worker: "scratch", To: "lead"}, want: ng.ReasonUnusable},
		"a container whose labels are foreign": {change: func(w *world) { w.docker.Listed[0].Labels = nil }, in: HandInput{Worker: "scratch", To: "lead"}, want: ng.ReasonUnusable},
	} {
		t.Run(name, func(t *testing.T) {
			w := handWorld("")
			if tt.change != nil {
				tt.change(w)
			}

			result, err := w.hand().Run(t.Context(), tt.in)

			if err != nil || !result.Failed() || result.Diagnostics[0].Reason != tt.want || len(result.Actions) != 0 || len(w.docker.HubOwned) != 0 {
				t.Errorf("Run() = %+v, %v, want it refused as %s", result, err, tt.want)
			}
		})
	}
}

func TestHand_SaysWhenTheHubCannotBeAsked(t *testing.T) {
	w := handWorld("")
	w.docker.HubErr = errors.New("the hub is down")

	result, err := w.hand().Run(t.Context(), HandInput{Worker: "scratch", To: "lead"})

	if !errors.Is(err, w.docker.HubErr) || len(result.Actions) != 0 {
		t.Errorf("Run() = %+v, %v, want %v", result, err, w.docker.HubErr)
	}
}
