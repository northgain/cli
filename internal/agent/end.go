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
	plan func(ctx context.Context, found ng.Agent, container ng.AgentContainer) ([]ng.EndAction, *ng.Diagnostic, error)
	// confirm reports false when the user declined. It is nil when nothing needs confirming.
	confirm func(ctx context.Context, found ng.Agent, state ng.ContainerState) (bool, error)
	// revoke has the hub forget the removed agent's token, or says why it could not. It is nil when no plan revokes one.
	revoke    func(ctx context.Context, found ng.Agent) (*ng.Diagnostic, error)
	userStops UserStops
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

	found, _, container, err := findAgent(ctx, containers, target)
	if err != nil {
		return EndResult{}, fmt.Errorf("snapshot: %w", err)
	}
	state := container.State
	result = EndResult{Agent: found, Found: state != ng.ContainerMissing}
	actions, refused, err := e.plan(ctx, found, container)
	if err != nil {
		return result, err
	}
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
		left, err := e.apply(ctx, containers, found, action)
		if err != nil {
			return result, fmt.Errorf("apply: %w", err)
		}
		if left != nil {
			result.Diagnostics = append(result.Diagnostics, *left)
			continue
		}
		result.Actions = append(result.Actions, action)
	}
	return result, nil
}

// apply takes one step, and gives back why one that only warns was left undone, as a revoke the hub could not be told of.
func (e ending) apply(ctx context.Context, containers Containers, found ng.Agent, action ng.EndAction) (*ng.Diagnostic, error) {
	switch action {
	case ng.StopContainer:
		return nil, containers.StopContainer(ctx, found.Container()) //nolint:wrapcheck // the caller says it was applying
	case ng.RemoveContainer:
		return nil, containers.RemoveContainer(ctx, found.Container()) //nolint:wrapcheck // the caller says it was applying
	case ng.RevokeHubToken:
		if e.revoke == nil {
			return nil, fmt.Errorf("%s has no hub to revoke a token in", action)
		}
		return e.revoke(ctx, found)
	case ng.RecordUserStop:
		return recordUserStop(ctx, e.userStops, found)
	case ng.ForgetUserStop:
		// A record left behind names the hub token of the agent that is gone, so it holds back no other.
		return failedWith(ctx, e.userStops.ForgetUserStop(ctx, found.Target), ng.Diagnostic{
			Severity: ng.SeverityWarning,
			Summary:  "ng left behind its record that you stopped " + found.Named() + ", which changes nothing",
		})
	}
	return nil, fmt.Errorf("unknown action %q", action)
}
