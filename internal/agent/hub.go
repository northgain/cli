package agent

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/northgain/cli/internal/ng"
)

// HubLocks is the hubs' locks, one for each hub, which a second ng waits for.
type HubLocks interface {
	TakeHub(ctx context.Context, container string) (io.Closer, error)
}

// HubContainers is the hub's container.
type HubContainers interface {
	// FindHub reports ng.ContainerMissing when the hub has no container.
	FindHub(ctx context.Context, hub ng.Hub) (ng.HubContainer, error)
	CreateHub(ctx context.Context, hub ng.Hub) error
	StartContainer(ctx context.Context, container string) error
	StopContainer(ctx context.Context, container string) error
	RemoveContainer(ctx context.Context, container string) error
}

// HubStore is the volume the hub's store is kept on, and the image the hub runs.
type HubStore interface {
	VolumeExists(ctx context.Context, hub ng.Hub) (bool, error)
	CreateVolume(ctx context.Context, hub ng.Hub) error
	RemoveVolume(ctx context.Context, hub ng.Hub) error
	RemoveImage(ctx context.Context, image ng.Image) error
}

// Hubs is this ng's hub, and what it is made with. A start brings it up; HubStatus, HubStop and HubLogs look at it and stop it.
type Hubs struct {
	Hub        ng.Hub
	Locks      HubLocks
	Images     Images
	Containers HubContainers
	Store      HubStore
}

func (h Hubs) snapshot(ctx context.Context) (ng.HubSnapshot, error) {
	var found ng.HubSnapshot
	var err error
	found.Image, err = h.Images.ImageExists(ctx, h.Hub.Image)
	if err == nil {
		found.Volume, err = h.Store.VolumeExists(ctx, h.Hub)
	}
	if err == nil {
		found.Container, err = h.Containers.FindHub(ctx, h.Hub)
	}
	if err != nil {
		return ng.HubSnapshot{}, fmt.Errorf("look at the hub: %w", err)
	}
	return found, nil
}

// down reports whether the hub needs bringing up, and as a warning why it is left as it is or fails as it runs: the hub never stops an agent's start.
func (h Hubs) down(ctx context.Context) (bool, *ng.Diagnostic, error) {
	found, err := h.snapshot(ctx)
	if err != nil {
		return false, nil, err
	}
	actions, left := ng.PlanHub(h.Hub, found)
	// Nothing a start does mends a hub that runs and fails, but the user is told.
	if report := h.Hub.Report(found.Container); report.State == ng.HubNotAnswering || report.State == ng.HubRestarting {
		left = report.Problem
	}
	return len(actions) > 0, asWarning(left), nil
}

// ensure brings the hub up under its lock. It looks again once it holds the lock, since another ng may have brought it up meanwhile.
// What cannot be done is a warning, since agents keep working while the hub is down.
func (h Hubs) ensure(ctx context.Context, output func(string)) (problems []ng.Diagnostic, err error) {
	release, err := h.Locks.TakeHub(ctx, h.Hub.Container)
	if err != nil {
		return nil, fmt.Errorf("lock the hub: %w", err)
	}
	defer unlock(release, &err)
	found, err := h.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	actions, refused := ng.PlanHub(h.Hub, found)
	if refused != nil {
		return listed(asWarning(refused)), nil
	}
	_, problems, err = h.apply(ctx, actions, output)
	return problems, err
}

// apply says which actions it finished, so a run that failed part way says only what it did.
func (h Hubs) apply(ctx context.Context, actions []ng.HubAction, output func(string)) (done []ng.HubAction, problems []ng.Diagnostic, err error) {
	for _, action := range actions {
		var err error
		switch action {
		case ng.BuildHubImage:
			err = h.Images.BuildImage(ctx, h.Hub.Image, output)
		case ng.CreateHubVolume:
			err = h.Store.CreateVolume(ctx, h.Hub)
		case ng.StopHubContainer:
			err = h.Containers.StopContainer(ctx, h.Hub.Container)
		case ng.RemoveHubContainer:
			err = h.Containers.RemoveContainer(ctx, h.Hub.Container)
		case ng.CreateHubContainer:
			err = h.Containers.CreateHub(ctx, h.Hub)
		case ng.StartHubContainer:
			err = h.Containers.StartContainer(ctx, h.Hub.Container)
			// Only now is the older image no container's, so it can go.
			if err == nil && h.Hub.Line == ng.ReleaseHub {
				problems = append(problems, h.removeOlder(ctx)...)
			}
		case ng.RemoveHubVolume:
			err = h.Store.RemoveVolume(ctx, h.Hub)
		case ng.RemoveHubImage:
			err = h.Store.RemoveImage(ctx, h.Hub.Image)
		default:
			err = errors.New("ng does not know this step")
		}
		if err != nil {
			return done, problems, fmt.Errorf("%s: %w", action, err)
		}
		done = append(done, action)
	}
	return done, problems, nil
}

// removeOlder removes the releases' older hub images. A build's hub never does, as another build may be about to use its own.
func (h Hubs) removeOlder(ctx context.Context) []ng.Diagnostic {
	err := h.Images.RemoveOlderImages(ctx, h.Hub.Image)
	if err == nil || ctx.Err() != nil {
		return nil
	}
	return []ng.Diagnostic{{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonCheckFailed,
		Summary:  "Older " + h.Hub.Image.Repository + " images could not all be removed",
		Detail:   ng.Printable(err.Error()),
	}}
}

// hubFailed is why the hub was not brought up, which a start reports and goes on past.
func hubFailed(err error) ng.Diagnostic {
	return ng.Diagnostic{
		Severity: ng.SeverityWarning,
		Reason:   ng.ReasonNotRunning,
		Summary:  "ng could not bring up the hub",
		Detail:   ng.Printable(err.Error()),
		Fix:      "ng hub logs",
	}
}

func asWarning(d *ng.Diagnostic) *ng.Diagnostic {
	if d == nil {
		return nil
	}
	warning := *d
	warning.Severity = ng.SeverityWarning
	return &warning
}
