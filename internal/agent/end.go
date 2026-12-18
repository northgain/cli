package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// EndResult is the agent a stop or a removal found, and what it did to it.
type EndResult struct {
	// Agent is the agent its container's labels record, or only its target when there is no container or they record none.
	Agent ng.Agent
	// Found means the agent had a container.
	Found bool
	// Actions is what was applied, and is empty when there was nothing to do or the user declined.
	Actions  []ng.EndAction
	Declined bool
	// Diagnostics is why the run was refused.
	Diagnostics []ng.Diagnostic
}

// Failed reports whether a diagnostic stopped the run.
func (r EndResult) Failed() bool {
	return ng.Stopped(r.Diagnostics)
}

// ending is how a stop and a removal differ: how each plans, and who confirms a plan before it is applied.
type ending struct {
	plan func(found ng.Agent, state ng.ContainerState) ([]ng.EndAction, *ng.Diagnostic)
	// confirm reports false when the user declined. It is nil when nothing needs confirming.
	confirm func(ctx context.Context, found ng.Agent, state ng.ContainerState) (bool, error)
}

// run plans from what Docker holds, under the agent's lock, confirms, then applies the plan.
// A run that plans nothing confirms nothing.
func (e ending) run(ctx context.Context, locks Locks, containers Containers, target string) (result EndResult, err error) {
	if refused := ng.CheckTarget(target); refused != nil {
		return EndResult{Diagnostics: listed(refused)}, nil
	}
	release, refused, err := lockAgent(ctx, locks, target)
	if err != nil || refused != nil {
		return EndResult{Diagnostics: listed(refused)}, err
	}
	defer unlock(release, &err)

	found, _, state, err := findAgent(ctx, containers, target)
	if err != nil {
		return EndResult{}, fmt.Errorf("snapshot: %w", err)
	}
	result = EndResult{Agent: found, Found: state != ng.ContainerMissing}
	actions, refused := e.plan(found, state)
	switch {
	case refused != nil:
		result.Diagnostics = listed(refused)
		return result, nil
	case len(actions) == 0:
		return result, nil
	}
	if e.confirm != nil {
		yes, confirmErr := e.confirm(ctx, found, state)
		if confirmErr != nil {
			return EndResult{}, confirmErr
		}
		if !yes {
			result.Declined = true
			return result, nil
		}
	}
	for _, action := range actions {
		if err := apply(ctx, containers, found.Container(), action); err != nil {
			return result, fmt.Errorf("apply: %w", err)
		}
		result.Actions = append(result.Actions, action)
	}
	return result, nil
}

func apply(ctx context.Context, containers Containers, container string, action ng.EndAction) error {
	switch action {
	case ng.StopContainer:
		return containers.StopContainer(ctx, container) //nolint:wrapcheck // the caller says it was applying
	case ng.RemoveContainer:
		return containers.RemoveContainer(ctx, container) //nolint:wrapcheck // the caller says it was applying
	}
	return fmt.Errorf("unknown action %q", action)
}
