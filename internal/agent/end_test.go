package agent

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestEnding_RefusesAndChangesNothing(t *testing.T) {
	refuse := func(context.Context, ng.Agent, ng.AgentContainer) ([]ng.EndAction, *ng.Diagnostic, error) {
		return nil, &ng.Diagnostic{Severity: ng.SeverityError, Reason: ng.ReasonNotRunning}, nil
	}
	tests := []struct {
		name       string
		target     string
		plan       func(context.Context, ng.Agent, ng.AgentContainer) ([]ng.EndAction, *ng.Diagnostic, error)
		wantReason ng.Reason
	}{
		{name: "a name ng cannot use", target: "-rf", plan: removePlan, wantReason: ng.ReasonUnusable},
		{name: "a plan that refuses", target: "scratch", plan: refuse, wantReason: ng.ReasonNotRunning},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			w.docker = ready()

			result, err := ending{plan: tt.plan}.run(t.Context(), w.locks, w.docker, tt.target)

			if err != nil || len(result.Diagnostics) != 1 || result.Diagnostics[0].Reason != tt.wantReason {
				t.Errorf("run() = %+v, %v, want one diagnostic with reason %q", result.Diagnostics, err, tt.wantReason)
			}
			if len(w.docker.Calls) != 0 {
				t.Errorf("calls = %v, want none", w.docker.Calls)
			}
		})
	}
}

func TestEnding_MissingAgentConfirmsAndPlansNothing(t *testing.T) {
	w := newWorld()
	confirmed := false
	end := ending{plan: removePlan, confirm: func(context.Context, ng.Agent, ng.ContainerState) (bool, error) {
		confirmed = true
		return true, nil
	}}

	result, err := end.run(t.Context(), w.locks, w.docker, "scratch")

	if err != nil || result.Found || len(result.Actions) != 0 || !reflect.DeepEqual(result.Agent, ng.Agent{Target: "scratch"}) {
		t.Errorf("run() = %+v, %v, want scratch not found and nothing planned", result, err)
	}
	if confirmed || len(w.docker.Calls) != 0 {
		t.Errorf("confirmed %t with calls %v, want nothing asked or changed", confirmed, w.docker.Calls)
	}
}

func TestEnding_ContainerWhoseLabelsAreNotAnAgentsIsFoundByItsName(t *testing.T) {
	w := newWorld()
	w.docker.Container, w.docker.Labels = ng.ContainerRunning, ng.AgentSelector("scratch")

	result, err := ending{plan: removePlan}.run(t.Context(), w.locks, w.docker, "scratch")

	if err != nil || !reflect.DeepEqual(result.Agent, ng.Agent{Target: "scratch"}) || !slices.Equal(w.docker.Calls, []string{"remove ng-scratch"}) {
		t.Errorf("run() = %+v, %v with calls %v, want ng-scratch removed", result, err, w.docker.Calls)
	}
}

func TestEnding_UnknownActionIsAnError(t *testing.T) {
	w := newWorld()
	w.docker = ready()
	unknown := ending{plan: func(context.Context, ng.Agent, ng.AgentContainer) ([]ng.EndAction, *ng.Diagnostic, error) {
		return []ng.EndAction{"pause-container"}, nil, nil
	}}

	result, err := unknown.run(t.Context(), w.locks, w.docker, "scratch")

	if err == nil || len(result.Actions) != 0 {
		t.Errorf("run() = %+v, %v, want an error and nothing applied", result, err)
	}
}

func removePlan(_ context.Context, found ng.Agent, container ng.AgentContainer) ([]ng.EndAction, *ng.Diagnostic, error) {
	actions, refused := ng.PlanRemove(found, container.State, "ng-hub", nil)
	return actions, refused, nil
}
