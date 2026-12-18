package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// Stop stops an agent's container and keeps it, so the next start resumes its harness on the conversation it had.
type Stop struct {
	Locks      Locks
	Containers Containers
}

// StopInput is the agent to stop.
type StopInput struct {
	Target string
}

// StopResult is the agent a stop found, and what it did to it.
type StopResult struct {
	// Agent is the agent its container's labels record, or only its target when there is no container or they record none.
	Agent ng.Agent
	// Found means the agent has a container.
	Found bool
	// Actions is what the plan held, and is empty when the agent was already stopped or missing.
	Actions []ng.EndAction
	// Diagnostics is why the stop was refused.
	Diagnostics []ng.Diagnostic
}

// Failed reports whether a diagnostic stopped the run.
func (r StopResult) Failed() bool {
	return ng.Stopped(r.Diagnostics)
}

// Run plans the stop from what Docker holds, under the agent's lock, then applies the plan.
func (s Stop) Run(ctx context.Context, in StopInput) (result StopResult, err error) {
	if refused := ng.CheckTarget(in.Target); refused != nil {
		return StopResult{Diagnostics: listed(refused)}, nil
	}
	release, refused, err := lockAgent(ctx, s.Locks, in.Target)
	if err != nil || refused != nil {
		return StopResult{Diagnostics: listed(refused)}, err
	}
	defer unlock(release, &err)

	agent, state, err := findAgent(ctx, s.Containers, in.Target)
	if err != nil {
		return StopResult{}, err
	}
	result = StopResult{Agent: agent, Found: state != ng.ContainerMissing, Actions: ng.PlanStop(state)}
	return result, end(ctx, s.Containers, agent, result.Actions)
}

// findAgent is the agent named target, as its container's labels record it, or only its target when they record none.
// A container whose labels are not an agent's is still the agent's, so it can be stopped and removed.
func findAgent(ctx context.Context, containers Containers, target string) (ng.Agent, ng.ContainerState, error) {
	state, labels, err := containers.FindAgent(ctx, target)
	if err != nil {
		return ng.Agent{}, ng.ContainerMissing, fmt.Errorf("snapshot: %w", err)
	}
	agent, ok := ng.AgentFromLabels(labels)
	if !ok {
		agent = ng.Agent{Target: target}
	}
	return agent, state, nil
}

// end applies a stop's or a removal's plan.
func end(ctx context.Context, containers Containers, agent ng.Agent, actions []ng.EndAction) error {
	for _, action := range actions {
		var err error
		switch action {
		case ng.StopContainer:
			err = containers.StopContainer(ctx, agent.Container())
		case ng.RemoveContainer:
			err = containers.RemoveContainer(ctx, agent.Container())
		}
		if err != nil {
			return fmt.Errorf("apply: %w", err)
		}
	}
	return nil
}
