package agent

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// HubStop stops this ng's hub. A release's keeps its container and store; a build's is removed, with its store and image.
type HubStop struct {
	Hubs Hubs
}

// HubStopInput asks for the hub to stop.
type HubStopInput struct{}

// HubStopResult is what the stop did, and is empty when the hub was already stopped or gone.
type HubStopResult struct {
	Hub     ng.Hub
	Actions []ng.HubAction
}

// Run stops the hub under its lock, so it never runs beside a start that brings the hub up.
func (s HubStop) Run(ctx context.Context, _ HubStopInput) (result HubStopResult, err error) {
	h := s.Hubs
	result.Hub = h.Hub
	release, err := h.Locks.TakeHub(ctx, h.Hub.Container)
	if err != nil {
		return result, err //nolint:wrapcheck // the lock names the hub
	}
	defer unlock(release, &err)
	found, err := h.snapshot(ctx)
	if err != nil {
		return result, err
	}
	result.Actions = ng.PlanHubStop(h.Hub, found)
	_, err = h.apply(ctx, result.Actions, nil)
	return result, err
}
