package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Approvals is the orchestrators' requests that wait for the user, which only Decide answers, for the user.
type Approvals interface {
	HubApprovals(ctx context.Context, hub ng.Hub) ([]ng.Approval, error)
	// DecideRequest reports false for a request that does not wait for the user any more.
	DecideRequest(ctx context.Context, hub ng.Hub, key string, yes bool) (bool, error)
}

// HubFinder looks for a hub's container.
type HubFinder interface {
	FindHub(ctx context.Context, hub ng.Hub) (ng.HubContainer, error)
}

// DecideAsker is the user, who reads what a request would do before they say yes.
type DecideAsker interface {
	ConfirmRequest(ctx context.Context, question DecideQuestion) (bool, error)
}

// DecideQuestion is the request, and when it is asked about.
type DecideQuestion struct {
	Approval ng.Approval
	At       time.Time
}

// Decide gives a waiting request the user's yes, which has ng run carry it out, or closes it with their no. The hub tells the orchestrator which.
type Decide struct {
	Hub        ng.Hub
	Containers HubFinder
	Approvals  Approvals
	Now        func() time.Time
}

// DecideInput is the user's answer to one request.
type DecideInput struct {
	// ID names the request, and is empty for the only one that waits.
	ID string
	// Allow is the user's yes, and false their no.
	Allow bool
	// Yes allows the request without asking first. A no never asks.
	Yes bool
	// Ask is who confirms a yes. With none and no Yes, the request goes on waiting.
	Ask DecideAsker
}

// DecideResult is the request, and whether the run answered it.
type DecideResult struct {
	// Approval is nil when none was picked.
	Approval *ng.Approval
	// Waiting is every request that waited as the run began.
	Waiting []ng.Approval
	// Decided means the hub kept the answer.
	Decided bool
	// Diagnostics is why the run was refused.
	Diagnostics []ng.Diagnostic
}

// Failed reports whether a diagnostic stopped the run.
func (r DecideResult) Failed() bool { return ng.Stopped(r.Diagnostics) }

// Said is what a run that was not refused did, in one sentence.
func (r DecideResult) Said(allow bool) string {
	switch {
	case r.Approval == nil:
		return "No request waits for you."
	case !r.Decided:
		return "Nothing answered. The request still waits for you."
	}
	return r.Approval.Decided(allow)
}

// Run answers one request. It takes no lock: the hub keeps one answer, and ng run carries the request out under the worker's lock.
func (d Decide) Run(ctx context.Context, in DecideInput) (DecideResult, error) {
	var result DecideResult
	hub, err := d.Containers.FindHub(ctx, d.Hub)
	if err != nil {
		return result, fmt.Errorf("snapshot: %w", err)
	}
	if !d.Hub.Joinable(hub) {
		if down := d.Hub.Report(hub).Problem; down != nil {
			down.Severity = ng.SeverityError
			result.Diagnostics = listed(down)
		}
		return result, nil
	}
	if result.Waiting, err = d.Approvals.HubApprovals(ctx, d.Hub); err != nil {
		return result, fmt.Errorf("snapshot: %w", err)
	}
	picked, refused := ng.PickApproval(in.ID, result.Waiting)
	if result.Diagnostics = listed(refused); picked == nil {
		return result, nil
	}
	result.Approval = picked
	if in.Allow && !in.Yes {
		if in.Ask == nil {
			return result, ng.ErrNoOneToAsk
		}
		yes, err := in.Ask.ConfirmRequest(ctx, DecideQuestion{Approval: *picked, At: d.Now()})
		if err != nil {
			return result, fmt.Errorf("confirm the request: %w", err)
		}
		if !yes {
			return result, nil
		}
	}
	if result.Decided, err = d.Approvals.DecideRequest(ctx, d.Hub, picked.Key, in.Allow); err != nil {
		return result, fmt.Errorf("apply: %w", err)
	}
	if !result.Decided {
		gone := ng.ApprovalGone(*picked)
		result.Diagnostics = listed(&gone)
	}
	return result, nil
}
