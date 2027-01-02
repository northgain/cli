package agent

import (
	"context"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Stop stops an agent's container and keeps it, so the next start resumes its harness on the conversation it had.
type Stop struct {
	Locks      Locks
	Containers Containers
	// Requests and Hub are used only for an orchestrator's request.
	Requests Requests
	Hub      ng.Hub
	// UserStops is told of a stop of the user's, and never of an orchestrator's.
	UserStops UserStops
	Now       func() time.Time
}

// StopInput is the agent to stop.
type StopInput struct {
	Target string
	// For is the orchestrator's request to stop its worker, and is nil for a stop of the user's.
	For *ng.HubRequest
}

// Run stops a running agent. A stopped or missing one is left as it is, and a missing one is refused to an orchestrator.
func (s Stop) Run(ctx context.Context, in StopInput) (EndResult, error) {
	stopping := ending{userStops: s.UserStops, now: s.Now, plan: func(ctx context.Context, found ng.Agent, container ng.AgentContainer) ([]ng.EndAction, *ng.Diagnostic, error) {
		if in.For == nil {
			actions, refused := ng.PlanUserStop(found, container.State)
			return actions, refused, nil
		}
		standing, err := begin(ctx, s.Requests, s.Hub, *in.For, ng.WorkerRun{Started: container.Started, Running: container.State.Up()})
		if err != nil {
			return nil, nil, err
		}
		actions, refused := ng.PlanRequestedStop(*in.For, *standing, found, container)
		if refused == nil && len(actions) > 0 {
			refused, err = approve(ctx, s.Requests, s.Hub, approval{*in.For, *standing, ng.ShownEnd(found, container.State.Up(), ng.Lost{})})
		}
		return actions, refused, err
	}}
	return stopping.run(ctx, s.Locks, s.Containers, in.Target)
}
