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
	// Only a build's stop removes the network, so only it asks who else is on it.
	if found.Network && h.Hub.Line == ng.BuildHub {
		if found.NetworkInUse, err = h.Networks.NetworkInUse(ctx, h.Hub); err != nil {
			return result, err //nolint:wrapcheck // the adapter names the network
		}
	}
	result.Actions, _, err = h.apply(ctx, ng.PlanHubStop(h.Hub, found), nil)
	return result, err
}
