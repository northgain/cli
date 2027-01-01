package agent

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// HubStop stops this ng's hub. A release's keeps its container and store; a build's is removed, with its store, its image and its LaunchAgent.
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
	// Only a build's stop removes the network and the LaunchAgent, so only it asks who else is on the one, and whether there is the other.
	if h.Hub.Line == ng.BuildHub {
		if found.Network {
			if found.NetworkInUse, err = h.Networks.NetworkInUse(ctx, h.Hub); err != nil {
				return result, err //nolint:wrapcheck // the adapter names the network
			}
		}
		// ng setup changes the LaunchAgent under this lock and never takes the hub's, which a start can hold for minutes.
		releaseAgent, takeErr := h.Locks.TakeLaunchAgent(ctx, h.LaunchAgents.Own.Label)
		if takeErr != nil {
			return result, takeErr //nolint:wrapcheck // the lock names the LaunchAgent
		}
		defer unlock(releaseAgent, &err)
		kept, err := h.LaunchAgents.Launchd.Find(ctx, h.LaunchAgents.Own)
		if err != nil {
			return result, err //nolint:wrapcheck // the adapter names the LaunchAgent
		}
		found.LaunchAgent = kept.There()
	}
	result.Actions, _, err = h.apply(ctx, ng.PlanHubStop(h.Hub, found), nil)
	return result, err
}
