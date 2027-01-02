package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"

	"github.com/northgain/cli/internal/ng"
)

// HubLocks is the hubs' locks, one for each hub and one for each LaunchAgent, which a second ng waits for.
type HubLocks interface {
	TakeHub(ctx context.Context, container string) (io.Closer, error)
	TakeLaunchAgent(ctx context.Context, label string) (io.Closer, error)
}

// HubFinder looks for a hub's container.
type HubFinder interface {
	// FindHub reports ng.ContainerMissing when the hub has no container.
	FindHub(ctx context.Context, hub ng.Hub) (ng.HubContainer, error)
}

// HubContainers is the hub's container.
type HubContainers interface {
	HubFinder
	// CreateHub makes the hub's container on its network, at address.
	CreateHub(ctx context.Context, hub ng.Hub, address netip.Addr) error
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

// HubNetworks is the hub's network, which every agent made to reach the hub is on too.
type HubNetworks interface {
	HubNetworkExists(ctx context.Context, hub ng.Hub) (bool, error)
	// CreateHubNetwork makes the hub's network on a subnet Docker picks, laid out as ng.LayOutHubNetwork says.
	CreateHubNetwork(ctx context.Context, hub ng.Hub) error
	HubNetwork(ctx context.Context, hub ng.Hub) (ng.HubNetwork, error)
	// NetworkInUse reports whether a container other than the hub is on its network.
	NetworkInUse(ctx context.Context, hub ng.Hub) (bool, error)
	RemoveHubNetwork(ctx context.Context, hub ng.Hub) error
}

// HubRoster is the agents the hub knows, which ng changes inside its container, and every container of ng's, which says which agents it should know.
type HubRoster interface {
	HubAgents(ctx context.Context, hub ng.Hub) ([]ng.HubAgent, error)
	JoinHub(ctx context.Context, hub ng.Hub, agent ng.HubAgent) error
	LeaveHub(ctx context.Context, hub ng.Hub, agent ng.HubAgent) error
	// LinkWorker makes the worker a request made known to the hub, by its token's hash, as the worker of the orchestrator that asked. It reports false when the hub refuses.
	LinkWorker(ctx context.Context, hub ng.Hub, request string, token ng.TokenHash) (bool, error)
	ListAgents(ctx context.Context) ([]ng.AgentContainer, error)
}

// Hubs is this ng's hub, and what it is made with. A start brings it up; HubStatus, HubStop and HubLogs look at it and stop it.
type Hubs struct {
	Hub        ng.Hub
	Locks      HubLocks
	Images     Images
	Containers HubContainers
	Store      HubStore
	Networks   HubNetworks
	Members    HubRoster
	// LaunchAgents is what keeps the hub's ng run going, which only HubStop looks at, on a build.
	LaunchAgents LaunchAgents
}

// Launchd is the LaunchAgents of every ng on this Mac.
type Launchd interface {
	Find(ctx context.Context, agent ng.LaunchAgent) (ng.LaunchAgentState, error)
	// Remove leaves nothing of agent, and is done when there is nothing.
	Remove(ctx context.Context, agent ng.LaunchAgent) error
	// Installed is every ng's LaunchAgent.
	Installed(ctx context.Context) ([]ng.InstalledLaunchAgent, error)
}

// LaunchAgents is this ng's LaunchAgent among those of every ng on this Mac.
type LaunchAgents struct {
	Place   ng.LaunchAgentPlace
	Own     ng.LaunchAgent
	Launchd Launchd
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
	if err == nil {
		found.Network, err = h.Networks.HubNetworkExists(ctx, h.Hub)
	}
	if err != nil {
		return ng.HubSnapshot{}, fmt.Errorf("look at the hub: %w", err)
	}
	return found, nil
}

// down is how the hub stands, whether it needs bringing up, and why it is left as it is, as a warning: the hub never stops an agent's start.
func (h Hubs) down(ctx context.Context) (found ng.HubSnapshot, down bool, left *ng.Diagnostic, err error) {
	if found, err = h.snapshot(ctx); err != nil {
		return ng.HubSnapshot{}, false, nil, err
	}
	actions, left := ng.PlanHub(h.Hub, found)
	return found, len(actions) > 0, asWarning(left), nil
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
			var address netip.AddrPort
			if address, err = h.address(ctx); err == nil {
				err = h.Containers.CreateHub(ctx, h.Hub, address.Addr())
			}
		case ng.StartHubContainer:
			err = h.Containers.StartContainer(ctx, h.Hub.Container)
			// Only now is the older image no container's, so it can go.
			if err == nil && h.Hub.Line == ng.ReleaseHub {
				problems = append(problems, h.removeOlder(ctx)...)
			}
		case ng.RemoveHubVolume:
			err = h.Store.RemoveVolume(ctx, h.Hub)
		case ng.RemoveHubNetwork:
			err = h.Networks.RemoveHubNetwork(ctx, h.Hub)
		case ng.RemoveHubImage:
			err = h.Store.RemoveImage(ctx, h.Hub.Image)
		case ng.RemoveLaunchAgent:
			err = h.LaunchAgents.Launchd.Remove(ctx, h.LaunchAgents.Own)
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

// network makes the hub's network under the hub's lock, looking again once it holds it, since another ng may have made it meanwhile.
// Every agent made to reach the hub is on it, so it is made even when the hub cannot be brought up.
func (h Hubs) network(ctx context.Context) (err error) {
	release, err := h.Locks.TakeHub(ctx, h.Hub.Container)
	if err != nil {
		return fmt.Errorf("lock the hub: %w", err)
	}
	defer unlock(release, &err)
	return h.makeNetwork(ctx)
}

// onNetwork runs use with the hub's address under the hub's lock, making the network again if it is gone,
// so a build's ng hub stop never removes the network while an agent is being made on it.
func (h Hubs) onNetwork(ctx context.Context, use func(hub netip.AddrPort) error) (err error) {
	release, err := h.Locks.TakeHub(ctx, h.Hub.Container)
	if err != nil {
		return fmt.Errorf("lock the hub: %w", err)
	}
	defer unlock(release, &err)
	if err := h.makeNetwork(ctx); err != nil {
		return err
	}
	address, err := h.address(ctx)
	if err != nil {
		return err
	}
	return use(address)
}

func (h Hubs) makeNetwork(ctx context.Context) error {
	there, err := h.Networks.HubNetworkExists(ctx, h.Hub)
	if err != nil || there {
		return err //nolint:wrapcheck // the adapter names the network
	}
	return h.Networks.CreateHubNetwork(ctx, h.Hub) //nolint:wrapcheck // the adapter names the network
}

// members is what the hub in found knows and the agents made to reach it, and is nil when the hub does not run as this ng's, so it cannot be asked.
func (h Hubs) members(ctx context.Context, found ng.HubContainer) (*ng.HubMembers, error) {
	if !h.Hub.Joinable(found) {
		return nil, nil
	}
	known, err := h.Members.HubAgents(ctx, h.Hub)
	if err != nil {
		return nil, err //nolint:wrapcheck // the adapter names the hub
	}
	containers, err := h.Members.ListAgents(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the adapter says what it was listing
	}
	members := h.Hub.HubMembersOf(known, containers)
	return &members, nil
}

// sync has the hub know every agent made to reach it, and forget every other, under the hub's lock.
// It warns of each running agent it makes known, even when a later one fails, since no later start would.
// It reports false when the hub does not run as this ng's, so a later start does it.
func (h Hubs) sync(ctx context.Context) (synced bool, late []ng.Diagnostic, err error) {
	release, err := h.Locks.TakeHub(ctx, h.Hub.Container)
	if err != nil {
		return false, nil, fmt.Errorf("lock the hub: %w", err)
	}
	defer unlock(release, &err)
	found, err := h.Containers.FindHub(ctx, h.Hub)
	if err != nil {
		return false, nil, err //nolint:wrapcheck // the adapter names the hub
	}
	members, err := h.members(ctx, found)
	if err != nil || members == nil {
		return false, nil, err
	}
	join, leave := members.Plan()
	for _, agent := range leave {
		if err := h.Members.LeaveHub(ctx, h.Hub, agent); err != nil {
			return false, late, err //nolint:wrapcheck // the adapter names the agent
		}
	}
	for _, agent := range join {
		if err := h.Members.JoinHub(ctx, h.Hub, agent); err != nil {
			return false, late, err //nolint:wrapcheck // the adapter names the agent
		}
		if warning := members.JoinedLate(agent); warning != nil {
			late = append(late, *warning)
		}
	}
	return true, late, nil
}

// link gives the worker that request made to the orchestrator that asked, under the hub's lock. Its error is ErrHubUnreached when the hub could not be asked.
func (h Hubs) link(ctx context.Context, request string, worker ng.Agent) (linked bool, err error) {
	release, err := h.Locks.TakeHub(ctx, h.Hub.Container)
	if err != nil {
		return false, fmt.Errorf("lock the hub: %w", err)
	}
	defer unlock(release, &err)
	if linked, err = h.Members.LinkWorker(ctx, h.Hub, request, worker.HubToken); err != nil {
		return false, fmt.Errorf("%w: %w", ErrHubUnreached, err)
	}
	return linked, nil
}

// hand moves a worker as over says, under the hub's lock. It reports false when the worker or an orchestrator changed since it was looked at.
func (h Hubs) hand(ctx context.Context, teams HubTeams, over ng.Handover) (moved bool, err error) {
	release, err := h.Locks.TakeHub(ctx, h.Hub.Container)
	if err != nil {
		return false, fmt.Errorf("lock the hub: %w", err)
	}
	defer unlock(release, &err)
	return teams.HandWorker(ctx, h.Hub, over) //nolint:wrapcheck // the adapter names the worker and the hub
}

// revoke has the hub forget agent's token, and only it, under the hub's lock, so a token another start gave since is kept.
// It reports false when the hub does not run as this ng's, so a later start does it.
func (h Hubs) revoke(ctx context.Context, agent ng.Agent) (revoked bool, err error) {
	release, err := h.Locks.TakeHub(ctx, h.Hub.Container)
	if err != nil {
		return false, fmt.Errorf("lock the hub: %w", err)
	}
	defer unlock(release, &err)
	found, err := h.Containers.FindHub(ctx, h.Hub)
	if err != nil || !h.Hub.Joinable(found) {
		return false, err //nolint:wrapcheck // the adapter names the hub
	}
	if err := h.Members.LeaveHub(ctx, h.Hub, agent.HubAgent()); err != nil {
		return false, err //nolint:wrapcheck // the adapter names the agent
	}
	return true, nil
}

// warnUnless gives warning back when the hub could not be told, as an agent works without it and a later start tells it.
func warnUnless(ctx context.Context, told bool, err error, warning ng.Diagnostic) (*ng.Diagnostic, error) {
	failed, err := failedWith(ctx, err, warning)
	if failed == nil && err == nil && !told {
		failed = &warning
	}
	return failed, err
}

// address is where the hub listens on its network, which the network's subnet alone decides.
func (h Hubs) address(ctx context.Context) (netip.AddrPort, error) {
	laid, err := h.Networks.HubNetwork(ctx, h.Hub)
	if err != nil {
		return netip.AddrPort{}, err //nolint:wrapcheck // the adapter names the network
	}
	return laid.Hub, nil
}
