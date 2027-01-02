package agent

import (
	"context"
	"errors"
	"fmt"

	"github.com/northgain/cli/internal/ng"
)

// ErrHubUnreached ends the run of an orchestrator's request while the hub does not answer, so it is carried out again once the hub is back.
var ErrHubUnreached = errors.New("the hub does not answer")

// ErrWaitsForUser ends the run of an orchestrator's request that waits for the user's yes, so it is carried out once they gave it.
var ErrWaitsForUser = errors.New("the request waits for the user")

// Requests is what the hub knows of orchestrators' requests.
type Requests interface {
	// BeginRequest records that the request is being carried out, and how it finds its worker, and says how it stands. Done again, it keeps the first time.
	BeginRequest(ctx context.Context, hub ng.Hub, key string, run ng.WorkerRun) (ng.RequestStanding, error)
	// ShowRequest records what the user reads before they say yes to the request. Done again, it keeps the first.
	ShowRequest(ctx context.Context, hub ng.Hub, key string, shown ng.ApprovalDetails) error
}

// approval is a request, how it stands, and what it would do now.
type approval struct {
	request  ng.HubRequest
	standing ng.RequestStanding
	shown    ng.ApprovalDetails
}

// approve is called once nothing else refuses the request, before it does any of what it would.
// It ends the run with ErrWaitsForUser when the user has to say yes first, and refuses a request that is not what they said yes to.
func approve(ctx context.Context, requests Requests, hub ng.Hub, asked approval) (*ng.Diagnostic, error) {
	if !asked.standing.NeedsYes {
		return asked.standing.ChangedSinceYes(asked.shown), nil
	}
	asked.shown.LastRun = asked.standing.LastRun
	if err := requests.ShowRequest(ctx, hub, asked.request.Key, asked.shown); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHubUnreached, err)
	}
	return nil, ErrWaitsForUser
}

// begin asks the hub whether the request may be carried out. Its word holds while the caller has the worker's lock.
// A read takes no lock, so it has to find the worker again once it has read, as refuseReplaced does.
func begin(ctx context.Context, requests Requests, hub ng.Hub, request ng.HubRequest, run ng.WorkerRun) (*ng.RequestStanding, error) {
	standing, err := requests.BeginRequest(ctx, hub, request.Key, run)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHubUnreached, err)
	}
	return &standing, nil
}

// beginOwn is begin for a request about the orchestrator that asks, and says why it may not be carried out.
func beginOwn(ctx context.Context, requests Requests, hub ng.Hub, request ng.HubRequest) (*ng.Diagnostic, error) {
	standing, err := begin(ctx, requests, hub, request, ng.WorkerRun{})
	if err != nil {
		return nil, err
	}
	return standing.Refused(request, ng.Agent{}, false), nil
}
