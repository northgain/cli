package agent

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// ErrHubUnreached ends the run of an orchestrator's request while the hub does not answer, so it is carried out again once the hub is back.
var ErrHubUnreached = errors.New("the hub does not answer")

// Requests is what the hub knows of orchestrators' requests.
type Requests interface {
	// BeginRequest records that the request is being carried out, and when its worker last started, and says how it stands. Done again, it keeps the first time.
	BeginRequest(ctx context.Context, hub ng.Hub, key string, lastRun time.Time) (ng.RequestStanding, error)
}

// begin is called under the worker's lock, just before anything is changed, so what the hub says of whose worker it is still holds.
func begin(ctx context.Context, requests Requests, hub ng.Hub, request ng.HubRequest, lastRun time.Time) (*ng.RequestStanding, error) {
	standing, err := requests.BeginRequest(ctx, hub, request.Key, lastRun)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHubUnreached, err)
	}
	return &standing, nil
}
