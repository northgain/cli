package agent

import (
	"context"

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

// Run stops a running agent. A stopped or missing one is left as it is.
func (s Stop) Run(ctx context.Context, in StopInput) (EndResult, error) {
	return ending{plan: ng.PlanStop}.run(ctx, s.Locks, s.Containers, in.Target)
}
