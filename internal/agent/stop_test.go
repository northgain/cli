package agent

import (
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func (w *world) stop() Stop {
	return Stop{Locks: w.locks, Containers: w.docker}
}

func TestStop_StopsARunningAgentAndASecondRunPlansNothing(t *testing.T) {
	w := newWorld()
	w.docker.Container, w.docker.Labels, w.docker.Status, w.docker.Runs = ng.ContainerRunning, scratchWorker().Labels(), "ready", true

	first, firstErr := w.stop().Run(t.Context(), StopInput{Target: "scratch"})
	second, secondErr := w.stop().Run(t.Context(), StopInput{Target: "scratch"})

	if firstErr != nil || first.Agent != scratchWorker() || !first.Found || !slices.Equal(first.Actions, []ng.EndAction{ng.StopContainer}) {
		t.Errorf("first Run() = %+v, %v, want worker scratch found and stopped", first, firstErr)
	}
	if secondErr != nil || !second.Found || len(second.Actions) != 0 {
		t.Errorf("second Run() = %+v, %v, want it found with nothing planned", second, secondErr)
	}
	if want := []string{"stop ng-scratch"}; !slices.Equal(w.docker.Calls, want) {
		t.Errorf("calls = %v, want %v", w.docker.Calls, want)
	}
	if w.docker.Container != ng.ContainerStopped || w.locks.Released != 2 {
		t.Errorf("container is %q and the lock was released %d times, want stopped and 2", w.docker.Container, w.locks.Released)
	}
}

func TestStop_MissingAgentPlansNothing(t *testing.T) {
	w := newWorld()

	result, err := w.stop().Run(t.Context(), StopInput{Target: "scratch"})

	if err != nil || result.Found || len(result.Actions) != 0 || result.Agent != (ng.Agent{Target: "scratch"}) {
		t.Errorf("Run() = %+v, %v, want scratch not found and nothing planned", result, err)
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("calls = %v, want none", w.docker.Calls)
	}
}

func TestStop_ContainerWhoseLabelsAreNotAnAgentsIsStoppedByItsName(t *testing.T) {
	w := newWorld()
	w.docker.Container, w.docker.Labels = ng.ContainerRunning, ng.AgentSelector("scratch")

	result, err := w.stop().Run(t.Context(), StopInput{Target: "scratch"})

	if err != nil || result.Agent != (ng.Agent{Target: "scratch"}) || !slices.Equal(w.docker.Calls, []string{"stop ng-scratch"}) {
		t.Errorf("Run() = %+v, %v with calls %v, want ng-scratch stopped", result, err, w.docker.Calls)
	}
}

func TestStopAndRemove_RefuseAndChangeNothing(t *testing.T) {
	tests := []struct {
		name       string
		target     string
		held       string
		wantReason ng.Reason
	}{
		{name: "another ng holds the agent's lock", target: "scratch", held: "scratch", wantReason: ng.ReasonAlreadyExists},
		{name: "a name ng cannot use", target: "-rf", wantReason: ng.ReasonUnusable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			w.locks.Held = tt.held
			w.docker.Container, w.docker.Labels = ng.ContainerRunning, scratchWorker().Labels()

			stopped, stopErr := w.stop().Run(t.Context(), StopInput{Target: tt.target})
			removed, removeErr := w.remove().Run(t.Context(), RemoveInput{Target: tt.target, Yes: true})

			for _, got := range []struct {
				diagnostics []ng.Diagnostic
				err         error
			}{{stopped.Diagnostics, stopErr}, {removed.Diagnostics, removeErr}} {
				if got.err != nil || len(got.diagnostics) != 1 || got.diagnostics[0].Reason != tt.wantReason {
					t.Errorf("Run() = %+v, %v, want one diagnostic with reason %q", got.diagnostics, got.err, tt.wantReason)
				}
			}
			if len(w.docker.Calls) != 0 {
				t.Errorf("calls = %v, want none", w.docker.Calls)
			}
		})
	}
}
