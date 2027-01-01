package agenttest

import (
	"context"
	"io"
	"net/netip"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

// Hub is the hub of the release of ng the tests run as.
func Hub() ng.Hub {
	return ng.HubFor("v1.2.3", ng.Image{Files: map[string]ng.ImageFile{ng.Dockerfile: {Text: "FROM scratch\n"}}})
}

// Hubs is one hub's image, volume, container and lock, as a start and the hub's commands see them.
// Each call that changes something is recorded in Calls.
type Hubs struct {
	ImageThere  bool
	VolumeThere bool
	Container   ng.HubContainer
	// Logged is what the hub's container logged.
	Logged   []string
	BuildErr error
	FindErr  error
	// RemoveVolumeErr is why the volume cannot be removed, as when a container still uses it.
	RemoveVolumeErr error
	Released        int
	// ReleasedLaunchAgent is how often the LaunchAgent's lock was taken and released.
	ReleasedLaunchAgent int
	Calls               []string
}

// HubUp is hub built, with its store, running and answering.
func HubUp(hub ng.Hub) *Hubs {
	return &Hubs{ImageThere: true, VolumeThere: true, Container: runningHub(hub)}
}

func runningHub(hub ng.Hub) ng.HubContainer {
	return ng.HubContainer{State: ng.ContainerRunning, Image: hub.Image.Tag(), Health: ng.HealthHealthy, Version: hub.Version}
}

// TakeLaunchAgent takes a LaunchAgent's lock.
func (h *Hubs) TakeLaunchAgent(context.Context, string) (io.Closer, error) {
	return ngtest.Closer(func() { h.ReleasedLaunchAgent++ }), nil
}

// TakeHub takes the hub's lock.
func (h *Hubs) TakeHub(context.Context, string) (io.Closer, error) {
	return ngtest.Closer(func() { h.Released++ }), nil
}

// ImageExists reports ImageThere.
func (h *Hubs) ImageExists(context.Context, ng.Image) (bool, error) { return h.ImageThere, nil }

// BuildImage writes one line of output and makes the image there, unless BuildErr says it cannot.
func (h *Hubs) BuildImage(_ context.Context, image ng.Image, output func(string)) error {
	h.Calls = append(h.Calls, "build "+image.Repository)
	output("#1 building " + image.Repository)
	if h.BuildErr != nil {
		return h.BuildErr
	}
	h.ImageThere = true
	return nil
}

// RemoveOlderImages removes nothing.
func (h *Hubs) RemoveOlderImages(_ context.Context, image ng.Image) error {
	h.Calls = append(h.Calls, "remove-older "+image.Repository)
	return nil
}

// FindHub reports Container, or FindErr.
func (h *Hubs) FindHub(context.Context, ng.Hub) (ng.HubContainer, error) {
	return h.Container, h.FindErr
}

// CreateHub makes hub's container at address, stopped.
func (h *Hubs) CreateHub(_ context.Context, hub ng.Hub, address netip.Addr) error {
	h.Calls = append(h.Calls, "create "+hub.Container+" at "+address.String())
	h.Container = runningHub(hub)
	h.Container.State, h.Container.Health = ng.ContainerStopped, ng.HealthNone
	return nil
}

// StartContainer runs the hub's container, answering.
func (h *Hubs) StartContainer(_ context.Context, container string) error {
	h.Calls = append(h.Calls, "start "+container)
	h.Container.State, h.Container.Health = ng.ContainerRunning, ng.HealthHealthy
	return nil
}

// StopContainer stops the hub's container and keeps it.
func (h *Hubs) StopContainer(_ context.Context, container string) error {
	h.Calls = append(h.Calls, "stop "+container)
	h.Container.State, h.Container.Health = ng.ContainerStopped, ng.HealthNone
	return nil
}

// RemoveContainer makes the hub's container missing.
func (h *Hubs) RemoveContainer(_ context.Context, container string) error {
	h.Calls = append(h.Calls, "remove "+container)
	h.Container = ng.HubContainer{}
	return nil
}

// VolumeExists reports VolumeThere.
func (h *Hubs) VolumeExists(context.Context, ng.Hub) (bool, error) { return h.VolumeThere, nil }

// CreateVolume makes the hub's volume there.
func (h *Hubs) CreateVolume(_ context.Context, hub ng.Hub) error {
	h.Calls = append(h.Calls, "create-volume "+hub.Volume)
	h.VolumeThere = true
	return nil
}

// RemoveVolume makes the hub's volume gone, unless RemoveVolumeErr says it cannot.
func (h *Hubs) RemoveVolume(_ context.Context, hub ng.Hub) error {
	h.Calls = append(h.Calls, "remove-volume "+hub.Volume)
	if h.RemoveVolumeErr != nil {
		return h.RemoveVolumeErr
	}
	h.VolumeThere = false
	return nil
}

// RemoveImage makes the hub's image gone.
func (h *Hubs) RemoveImage(_ context.Context, image ng.Image) error {
	h.Calls = append(h.Calls, "remove-image "+image.Tag())
	h.ImageThere = false
	return nil
}

// HubLogs passes on Logged.
func (h *Hubs) HubLogs(_ context.Context, _ ng.Hub, _ bool, output func(string)) error {
	for _, line := range h.Logged {
		output(line)
	}
	return nil
}

// HubToken is the token HubTokens gives every new agent.
const HubToken = "hub-token-3f9a1c7e5b2d4086"

// HubTokens gives every new agent HubToken.
type HubTokens struct{}

// NewHubToken is HubToken.
func (HubTokens) NewHubToken() ng.Secret { return ng.NewSecret(HubToken) }
