package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// RemoveAsker is the person at the terminal, who confirms the removal.
type RemoveAsker interface {
	ConfirmRemoveAgent(ctx context.Context, question RemoveQuestion) (bool, error)
}

// RemoveQuestion is what the person is asked before an agent is removed.
type RemoveQuestion struct {
	Agent ng.Agent
	// Running means the agent's container runs, so the removal stops it.
	Running bool
}

// Remove removes an agent's container, running or not, and with it the agent's conversation and any work it has not pushed.
type Remove struct {
	Locks      Locks
	Containers Containers
}

// RemoveInput is the agent to remove.
type RemoveInput struct {
	Target string
	// Yes removes without asking for confirmation.
	Yes bool
	// Ask is who confirms. With none and no Yes, Run removes nothing.
	Ask RemoveAsker
}

// RemoveResult is the agent a removal found, and what it did to it.
type RemoveResult struct {
	// Agent is the agent its container's labels record, or only its target when there is no container or they record none.
	Agent ng.Agent
	// Found means the agent had a container.
	Found bool
	// Actions is what the plan held, and is empty when the agent was missing.
	Actions  []ng.EndAction
	Declined bool
	// Diagnostics is why the removal was refused.
	Diagnostics []ng.Diagnostic
}

// Failed reports whether a diagnostic stopped the run.
func (r RemoveResult) Failed() bool {
	return ng.Stopped(r.Diagnostics)
}

// Run plans the removal from what Docker holds, under the agent's lock, confirms it, then applies the plan.
// A missing agent plans nothing, so it is never asked about.
func (r Remove) Run(ctx context.Context, in RemoveInput) (result RemoveResult, err error) {
	if refused := ng.CheckTarget(in.Target); refused != nil {
		return RemoveResult{Diagnostics: listed(refused)}, nil
	}
	release, refused, err := lockAgent(ctx, r.Locks, in.Target)
	if err != nil || refused != nil {
		return RemoveResult{Diagnostics: listed(refused)}, err
	}
	defer unlock(release, &err)

	agent, state, err := findAgent(ctx, r.Containers, in.Target)
	if err != nil {
		return RemoveResult{}, err
	}
	actions := ng.PlanRemove(state)
	result = RemoveResult{Agent: agent, Found: state != ng.ContainerMissing}
	if len(actions) == 0 {
		return result, nil
	}
	if !in.Yes {
		if in.Ask == nil {
			return RemoveResult{}, ng.ErrNoOneToAsk
		}
		yes, err := in.Ask.ConfirmRemoveAgent(ctx, RemoveQuestion{Agent: agent, Running: state == ng.ContainerRunning})
		if err != nil {
			return RemoveResult{}, fmt.Errorf("confirm the removal: %w", err)
		}
		if !yes {
			result.Declined = true
			return result, nil
		}
	}
	result.Actions = actions
	return result, end(ctx, r.Containers, agent, actions)
}
