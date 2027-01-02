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
	// Lost is the work in its repos that the removal throws away.
	Lost ng.Lost
}

// Remove removes an agent's container, running or not, and with it the agent's conversation and any work it has not pushed.
type Remove struct {
	Locks Locks
	// Reading finds the agent, reads what its removal would lose, and removes its readers with it.
	Reading Reading
	// Hubs is this ng's hub, which revokes the token of an agent made to reach it.
	Hubs Hubs
	// Requests is used only for an orchestrator's request.
	Requests  Requests
	UserStops UserStops
}

// RemoveInput is the agent to remove.
type RemoveInput struct {
	Target string
	// Yes removes without asking for confirmation.
	Yes bool
	// Ask is who confirms. With none and no Yes, Run removes nothing.
	Ask RemoveAsker
	// For is the orchestrator's request to remove its worker, which asks no one, and is nil for a removal of the user's.
	For *ng.HubRequest
}

// RemoveResult is what a removal found and did.
type RemoveResult struct {
	EndResult
	// Lost is the work an orchestrator's request threw away, or would have.
	Lost ng.Lost
}

// Run removes the agent once it is confirmed, or for an orchestrator once it loses only what the request says to discard. A missing agent is never asked about.
func (r Remove) Run(ctx context.Context, in RemoveInput) (RemoveResult, error) {
	var result RemoveResult
	// read is what went wrong while reading what is lost, which matters only when the agent and its readers stay.
	var read []ng.Diagnostic
	lostOf := func(ctx context.Context, found ng.Agent, state ng.ContainerState) (lost ng.Lost, err error) {
		lost, read, err = r.Reading.lost(ctx, found, state)
		return lost, err
	}
	removal := ending{
		userStops: r.UserStops,
		plan: func(ctx context.Context, found ng.Agent, container ng.AgentContainer) ([]ng.EndAction, *ng.Diagnostic, error) {
			if in.For == nil {
				stopped, err := userStopOf(ctx, r.UserStops, in.Target)
				if err != nil {
					return nil, nil, err
				}
				actions, refused := ng.PlanRemove(found, container.State, r.Hubs.Hub.Container, stopped)
				return actions, refused, nil
			}
			standing, err := begin(ctx, r.Requests, r.Hubs.Hub, *in.For, ng.WorkerRun{Started: container.Started, Running: container.State.Up()})
			if err != nil {
				return nil, nil, err
			}
			asked := ng.RemoveAsked{Request: *in.For, Standing: *standing, Hub: r.Hubs.Hub.Container}
			plan := ng.PlanRequestedRemove(asked, found, container)
			if plan.ReadLost {
				if result.Lost, err = lostOf(ctx, found, container.State); err != nil {
					return nil, nil, err
				}
				asked.Lost = &result.Lost
				plan = ng.PlanRequestedRemove(asked, found, container)
			}
			if plan.Refused == nil && len(plan.Actions) > 0 {
				plan.Refused, err = approve(ctx, r.Requests, r.Hubs.Hub, approval{*in.For, *standing, ng.ShownEnd(found, container.State.Up(), result.Lost)})
			}
			return plan.Actions, plan.Refused, err
		},
		revoke: func(ctx context.Context, found ng.Agent) (*ng.Diagnostic, error) {
			revoked, err := r.Hubs.revoke(ctx, found)
			return warnUnless(ctx, revoked, err, ng.Diagnostic{
				Severity: ng.SeverityWarning,
				Reason:   ng.ReasonNotRunning,
				Summary:  "The hub has not revoked the token of " + found.Named() + " yet",
				Detail:   "The hub is not running as this ng's. The next start of an agent revokes it.",
			})
		},
	}
	if !in.Yes && in.For == nil {
		removal.confirm = func(ctx context.Context, found ng.Agent, state ng.ContainerState) (bool, error) {
			if state == ng.ContainerMissing {
				return true, nil
			}
			if in.Ask == nil {
				return false, ng.ErrNoOneToAsk
			}
			lost, err := lostOf(ctx, found, state)
			if err != nil {
				return false, err
			}
			yes, err := in.Ask.ConfirmRemoveAgent(ctx, RemoveQuestion{Agent: found, Running: state == ng.ContainerRunning, Lost: lost})
			if err != nil {
				return false, fmt.Errorf("confirm the removal: %w", err)
			}
			return yes, nil
		}
	}
	var err error
	result.EndResult, err = removal.run(ctx, r.Locks, r.Reading.Containers, in.Target)
	if err != nil || result.Declined || result.Failed() {
		result.Diagnostics = append(result.Diagnostics, read...)
		return result, err
	}
	// A reader goes with its agent, even one removed before, so nothing ng read of it stays behind.
	all := func(ng.Reader) bool { return true }
	result.Diagnostics = append(result.Diagnostics, removeReaders(ctx, r.Reading.Cleanup, result.Agent, nil, all)...)
	return result, nil
}
