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
	Cleanup    ReaderCleanup
}

// RemoveInput is the agent to remove.
type RemoveInput struct {
	Target string
	// Yes removes without asking for confirmation.
	Yes bool
	// Ask is who confirms. With none and no Yes, Run removes nothing.
	Ask RemoveAsker
}

// Run removes the agent once it is confirmed. A missing agent is never asked about.
func (r Remove) Run(ctx context.Context, in RemoveInput) (EndResult, error) {
	removal := ending{plan: ng.PlanRemove}
	if !in.Yes {
		removal.confirm = func(ctx context.Context, found ng.Agent, state ng.ContainerState) (bool, error) {
			if in.Ask == nil {
				return false, ng.ErrNoOneToAsk
			}
			yes, err := in.Ask.ConfirmRemoveAgent(ctx, RemoveQuestion{Agent: found, Running: state == ng.ContainerRunning})
			if err != nil {
				return false, fmt.Errorf("confirm the removal: %w", err)
			}
			return yes, nil
		}
	}
	result, err := removal.run(ctx, r.Locks, r.Containers, in.Target)
	if err != nil || result.Declined || result.Failed() {
		return result, err
	}
	// A reader goes with its agent, even one removed before, so nothing ng read of it stays behind.
	all := func(ng.Reader) bool { return true }
	result.Diagnostics = append(result.Diagnostics, removeReaders(ctx, r.Cleanup, result.Agent, nil, all)...)
	return result, nil
}
