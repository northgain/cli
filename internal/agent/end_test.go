package agent

import (
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestEnding_RefusesAndChangesNothing(t *testing.T) {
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

			result, err := ending{plan: ng.PlanRemove}.run(t.Context(), w.locks, w.docker, tt.target)

			if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Reason != tt.wantReason {
				t.Errorf("run() = %+v, %v, want one diagnostic with reason %q", result.Diagnostics, err, tt.wantReason)
			}
			if len(w.docker.Calls) != 0 {
				t.Errorf("calls = %v, want none", w.docker.Calls)
			}
		})
	}
}

func TestEnding_UnknownActionIsAnError(t *testing.T) {
	w := newWorld()
	w.docker.Container, w.docker.Labels = ng.ContainerRunning, scratchWorker().Labels()
	unknown := ending{plan: func(ng.Agent, ng.ContainerState) ([]ng.EndAction, *ng.Diagnostic) {
		return []ng.EndAction{"pause-container"}, nil
	}}

	result, err := unknown.run(t.Context(), w.locks, w.docker, "scratch")

	if err == nil || len(result.Actions) != 0 {
		t.Errorf("run() = %+v, %v, want an error and nothing applied", result, err)
	}
}
