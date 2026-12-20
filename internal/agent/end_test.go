package agent

import (
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestEnding_ANameNgCannotUseChangesNothing(t *testing.T) {
	w := newWorld()
	w.docker.Container, w.docker.Labels = ng.ContainerRunning, scratchWorker().Labels()

	result, err := ending{plan: ng.PlanRemove}.run(t.Context(), w.locks, w.docker, "-rf")

	if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Reason != ng.ReasonUnusable {
		t.Errorf("run() = %+v, %v, want one diagnostic with reason %q", result.Diagnostics, err, ng.ReasonUnusable)
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("calls = %v, want none", w.docker.Calls)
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
