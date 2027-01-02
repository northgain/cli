package agent

import (
	"context"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// HubTeams is whose each worker is, which only Hand changes, for the user.
type HubTeams interface {
	HubWorkers(ctx context.Context, hub ng.Hub) ([]ng.HubWorker, error)
	// HandWorker reports false when the worker, or an orchestrator, is not as over says any more.
	HandWorker(ctx context.Context, hub ng.Hub, over ng.Handover) (bool, error)
}

// HandAsker is the user, who confirms taking a worker from one orchestrator for another.
type HandAsker interface {
	ConfirmHandWorker(ctx context.Context, question HandQuestion) (bool, error)
}

// HandQuestion is the worker to move, and from and to which orchestrator.
type HandQuestion struct {
	Worker   ng.Agent
	Handover ng.Handover
}

// Hand gives a worker the user has to an orchestrator, or takes it back, while it goes on as it was.
type Hand struct {
	Locks      Locks
	Kinds      Kinds
	Containers Containers
	Hubs       Hubs
	Teams      HubTeams
}

// HandInput is the worker, and the orchestrator to hand it to, or empty to take it back.
type HandInput struct {
	Worker string
	To     string
	// Yes takes the worker from another orchestrator without asking.
	Yes bool
	// Ask is who confirms. With none and no Yes, a worker another orchestrator has stays where it is.
	Ask HandAsker
}

// HandResult is the worker, whose it was and is, and what the run did.
type HandResult struct {
	// Agent is only its target when no such agent was found.
	Agent    ng.Agent
	Handover ng.Handover
	// Actions is what was applied, and is empty when there was nothing to do or the user declined.
	Actions  []ng.HandAction
	Declined bool
	// Diagnostics is why the run was refused.
	Diagnostics []ng.Diagnostic
}

// Failed reports whether a diagnostic stopped the run.
func (r HandResult) Failed() bool { return ng.Stopped(r.Diagnostics) }

// Said is what a run that was not refused did, in one sentence.
func (r HandResult) Said() string {
	if r.Declined {
		return "Nothing handed over."
	}
	return r.Handover.Said(r.Agent, r.Actions)
}

// Run moves the worker under its lock, so no start, stop or removal of it is under way. The hub tells the worker and each orchestrator.
func (h Hand) Run(ctx context.Context, in HandInput) (result HandResult, err error) {
	result.Agent.Target = in.Worker
	refused := ng.CheckTarget(in.Worker)
	if refused == nil && in.To != "" {
		refused = ng.CheckTarget(in.To)
	}
	if refused != nil {
		result.Diagnostics = listed(refused)
		return result, nil
	}
	release, refused, err := lockAgent(ctx, h.Locks, in.Worker)
	if err != nil || refused != nil {
		result.Diagnostics = listed(refused)
		return result, err
	}
	defer unlock(release, &err)

	found, refused, err := h.snapshot(ctx, in)
	if err != nil {
		return result, fmt.Errorf("snapshot: %w", err)
	}
	if refused != nil {
		result.Diagnostics = listed(refused)
		return result, nil
	}
	plan := ng.PlanHand(found)
	result.Agent, result.Handover, result.Diagnostics = found.Worker, plan.Handover, listed(plan.Refused)
	if plan.Refused != nil || len(plan.Actions) == 0 {
		return result, nil
	}
	if plan.Asks && !in.Yes {
		if in.Ask == nil {
			return result, ng.ErrNoOneToAsk
		}
		yes, err := in.Ask.ConfirmHandWorker(ctx, HandQuestion{Worker: found.Worker, Handover: plan.Handover})
		if err != nil {
			return result, fmt.Errorf("confirm the handover: %w", err)
		}
		if !yes {
			result.Declined = true
			return result, nil
		}
	}
	moved, err := h.Hubs.hand(ctx, h.Teams, plan.Handover)
	if err != nil {
		return result, fmt.Errorf("apply: %w", err)
	}
	if !moved {
		changed := ng.MovedMeanwhile(found.Worker)
		result.Diagnostics = listed(&changed)
		return result, nil
	}
	result.Actions = plan.Actions
	return result, nil
}

func (h Hand) snapshot(ctx context.Context, in HandInput) (ng.HandSnapshot, *ng.Diagnostic, error) {
	found := ng.HandSnapshot{Hub: h.Hubs.Hub.Container}
	var refused *ng.Diagnostic
	var err error
	if found.Worker, _, refused, err = findLabelled(ctx, h.Kinds, h.Containers, ng.Agent{Kind: ng.WorkerKind, Target: in.Worker}); err != nil || refused != nil {
		return found, refused, err
	}
	if in.To != "" {
		to, _, refused, err := findLabelled(ctx, h.Kinds, h.Containers, ng.Agent{Kind: ng.OrchestratorKind, Target: in.To})
		if err != nil || refused != nil {
			return found, refused, err
		}
		found.To = &to
	}
	hub, err := h.Hubs.Containers.FindHub(ctx, h.Hubs.Hub)
	if err != nil {
		return found, nil, err //nolint:wrapcheck // the adapter names the hub
	}
	if !h.Hubs.Hub.Joinable(hub) {
		if found.HubDown = h.Hubs.Hub.Report(hub).Problem; found.HubDown != nil {
			found.HubDown.Severity = ng.SeverityError
		}
		return found, nil, nil
	}
	if found.Known, err = h.Hubs.Members.HubAgents(ctx, h.Hubs.Hub); err != nil {
		return found, nil, err //nolint:wrapcheck // the adapter names the hub
	}
	found.Workers, err = h.Teams.HubWorkers(ctx, h.Hubs.Hub)
	return found, nil, err //nolint:wrapcheck // the adapter names the hub
}
