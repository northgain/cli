package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

// FindHub describes hub's container, whose State is ng.ContainerMissing when there is none.
func (c CLI) FindHub(ctx context.Context, hub ng.Hub) (ng.HubContainer, error) {
	filters := slices.Concat([]string{"--filter", "name=^" + hub.Container + "$"}, labelFilters(hub.Selector()))
	found, err := c.containers(ctx, filters)
	if err != nil {
		return ng.HubContainer{}, fmt.Errorf("find %s: %w", hub.Container, err)
	}
	return hub.Found(found), nil
}

// VolumeExists reports whether Docker holds hub's volume, as ng made it.
func (c CLI) VolumeExists(ctx context.Context, hub ng.Hub) (bool, error) {
	return c.holds(ctx, "volume", hub.Volume, hub.Selector())
}

// CreateVolume makes hub's volume, and is done when another ng made it first.
func (c CLI) CreateVolume(ctx context.Context, hub ng.Hub) error {
	return c.create(ctx, "volume", hub.Volume, hub.Labels())
}

// RemoveVolume removes hub's volume, and only when ng made it for this hub. It is done when the volume is already gone.
func (c CLI) RemoveVolume(ctx context.Context, hub ng.Hub) error {
	there, err := c.VolumeExists(ctx, hub)
	if err != nil || !there {
		return err
	}
	result, err := c.runner.Run(ctx, "docker", "volume", "rm", hub.Volume)
	return settled(ctx, result, err, "remove volume "+hub.Volume, func() (bool, error) {
		there, err := c.VolumeExists(ctx, hub)
		return !there, err
	})
}

// CreateHub makes hub's container at address on its network: no port on the Mac, no mount of it, no login, no capability, and nothing written outside its store.
// Docker starts it again after a crash or a restart of Docker, until it is stopped.
func (c CLI) CreateHub(ctx context.Context, hub ng.Hub, address netip.Addr) error {
	args := append(sealed{Name: hub.Container, Network: hub.Network, Memory: ng.HubMemory, PIDs: ng.HubPIDs}.create(),
		"--ip", address.String(),
		"--read-only",
		"--tmpfs", "/tmp:size=64m",
		"--restart", "unless-stopped",
		"--mount", "type=volume,source="+hub.Volume+",target="+ng.HubStoreDir,
	)
	args = append(append(args, labelArgs(hub.Labels())...), hub.Image.Tag())
	result, err := c.runner.Run(ctx, "docker", args...)
	return settled(ctx, result, err, "create "+hub.Container, func() (bool, error) {
		found, err := c.FindHub(ctx, hub)
		return found.State != ng.ContainerMissing, err
	})
}

// HubLogs passes each line the hub's container has logged to output, then each new one until ctx ends when follow is set.
func (c CLI) HubLogs(ctx context.Context, hub ng.Hub, follow bool, output func(string)) error {
	args := []string{"container", "logs"}
	if follow {
		args = append(args, "--follow")
	}
	opts := command.Options{Output: func(line command.Line) { output(line.Text) }}
	if result, err := c.runner.RunWithOptions(ctx, opts, "docker", append(args, hub.Container)...); err != nil {
		return fmt.Errorf("read the log of %s: %w", hub.Container, result.Explain(err))
	}
	return nil
}

type networkDetail struct {
	IPAM struct {
		Config []struct {
			Subnet string
		}
	}
}

// probeCleanup is how long removing the probe network may take once a start was cancelled.
const probeCleanup = 30 * time.Second

// networkTries is how many probes making a hub's network takes before it gives up.
const networkTries = 3

// CreateHubNetwork makes hub's network on a subnet Docker picks: a network made for a moment says which is free, and the hub's is made on it
// with the gateway, the hub's address and the agents' range set, as ng.LayOutHubNetwork lays them out. It is done when another ng made it first.
func (c CLI) CreateHubNetwork(ctx context.Context, hub ng.Hub) error {
	// Another ng's hub may take the subnet between the probe and the make, so a make that fails is tried again on a new probe.
	var err error
	for range networkTries {
		if err = c.createNetwork(ctx, hub); err == nil || ctx.Err() != nil {
			return err
		}
	}
	return err
}

func (c CLI) createNetwork(ctx context.Context, hub ng.Hub) error {
	probe := hub.ProbeNetwork()
	if err := c.create(ctx, "network", probe, hub.Selector()); err != nil {
		return err
	}
	laid, err := c.layOut(ctx, probe)
	// The probe holds one of Docker's address pools, and nothing lists it, so it goes even when the start was cancelled.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), probeCleanup)
	defer cancel()
	if err = errors.Join(err, c.removeNetwork(cleanup, probe, hub.Selector())); err != nil {
		return err
	}
	args := slices.Concat([]string{
		"network", "create",
		"--subnet", laid.Subnet.String(),
		"--gateway", laid.Gateway.String(),
		"--ip-range", laid.Agents.String(),
	}, labelArgs(hub.Selector()), []string{hub.Network})
	result, err := c.runner.Run(ctx, "docker", args...)
	return settled(ctx, result, err, "create network "+hub.Network, func() (bool, error) { return c.HubNetworkExists(ctx, hub) })
}

// HubNetworkExists reports whether Docker holds hub's network.
func (c CLI) HubNetworkExists(ctx context.Context, hub ng.Hub) (bool, error) {
	return c.holds(ctx, "network", hub.Network, hub.Selector())
}

// Networks names every network ng made.
func (c CLI) Networks(ctx context.Context) ([]string, error) {
	found, err := list[namedEntry](ctx, c.runner, slices.Concat([]string{"network", "ls"}, labelFilters(ng.ImageLabels()))...)
	if err != nil {
		return nil, fmt.Errorf("list networks: %w", err)
	}
	names := make([]string, 0, len(found))
	for _, n := range found {
		names = append(names, n.Name)
	}
	return names, nil
}

// HubNetwork is how hub's network lays out its subnet.
func (c CLI) HubNetwork(ctx context.Context, hub ng.Hub) (ng.HubNetwork, error) {
	return c.layOut(ctx, hub.Network)
}

// layOut is how the network named name lays out its subnet, which must be one a hub can be on.
func (c CLI) layOut(ctx context.Context, name string) (ng.HubNetwork, error) {
	details, err := list[networkDetail](ctx, c.runner, "network", "inspect", name)
	switch {
	case err != nil:
		return ng.HubNetwork{}, fmt.Errorf("inspect network %s: %w", name, err)
	case len(details) != 1 || len(details[0].IPAM.Config) != 1:
		return ng.HubNetwork{}, fmt.Errorf("inspect network %s: it has no one subnet", name)
	}
	subnet, err := netip.ParsePrefix(details[0].IPAM.Config[0].Subnet)
	if err != nil {
		return ng.HubNetwork{}, fmt.Errorf("inspect network %s: %w", name, err)
	}
	laid, ok := ng.LayOutHubNetwork(subnet)
	if !ok {
		return ng.HubNetwork{}, fmt.Errorf("inspect network %s: a hub cannot be on its subnet %s", name, subnet)
	}
	return laid, nil
}

// NetworkInUse reports whether a container other than the hub is on its network, as an agent made to reach it is until it is removed.
func (c CLI) NetworkInUse(ctx context.Context, hub ng.Hub) (bool, error) {
	found, err := list[containerEntry](ctx, c.runner, "container", "ls", "--all", "--filter", "network="+hub.Network)
	if err != nil {
		return false, fmt.Errorf("list the containers on %s: %w", hub.Network, err)
	}
	return slices.ContainsFunc(found, func(e containerEntry) bool { return e.Names != hub.Container }), nil
}

// RemoveHubNetwork removes hub's network, and is done when it is already gone.
func (c CLI) RemoveHubNetwork(ctx context.Context, hub ng.Hub) error {
	return c.removeNetwork(ctx, hub.Network, hub.Selector())
}

func (c CLI) removeNetwork(ctx context.Context, name string, labels map[string]string) error {
	result, err := c.runner.Run(ctx, "docker", "network", "rm", name)
	return settled(ctx, result, err, "remove network "+name, func() (bool, error) {
		there, err := c.holds(ctx, "network", name, labels)
		return !there, err
	})
}

// HubAgents is every agent hub's store knows, read inside its container.
func (c CLI) HubAgents(ctx context.Context, hub ng.Hub) ([]ng.HubAgent, error) {
	agents := []ng.HubAgent{}
	if err := c.askHub(ctx, hub, command.Options{}, &agents, "agents"); err != nil {
		return nil, fmt.Errorf("list the agents %s knows: %w", hub.Container, err)
	}
	for _, agent := range agents {
		if !ng.IsAgentTarget(agent.Target) || !agent.Role.Known() {
			return nil, fmt.Errorf("list the agents %s knows: it named one ng cannot read", hub.Container)
		}
	}
	return agents, nil
}

// HubWorkers is whose each worker is in hub's store, read inside its container.
func (c CLI) HubWorkers(ctx context.Context, hub ng.Hub) ([]ng.HubWorker, error) {
	workers := []ng.HubWorker{}
	if err := c.askHub(ctx, hub, command.Options{}, &workers, "workers"); err != nil {
		return nil, fmt.Errorf("list whose each worker of %s is: %w", hub.Container, err)
	}
	if err := checkWorkers(workers); err != nil {
		return nil, fmt.Errorf("list whose each worker of %s is: %w", hub.Container, err)
	}
	return workers, nil
}

func checkWorkers(workers []ng.HubWorker) error {
	for _, worker := range workers {
		if !ng.IsAgentTarget(worker.Target) || !ng.IsAgentTarget(worker.Orchestrator) {
			return errors.New("it named a worker ng cannot read")
		}
	}
	return nil
}

// HandWorker moves a worker in hub's store as over says. It reports false when the worker or an orchestrator is not as over says any more.
func (c CLI) HandWorker(ctx context.Context, hub ng.Hub, over ng.Handover) (bool, error) {
	args := []string{"hand", over.Worker.Target, "--token-hash", over.Worker.TokenHash.String()}
	if over.From != "" {
		args = append(args, "--from", over.From)
	}
	if over.To.Target != "" {
		args = append(args, "--to", over.To.Target, "--to-token-hash", over.To.TokenHash.String())
	}
	var answer ng.HandAnswer
	if err := c.askHub(ctx, hub, command.Options{}, &answer, args...); err != nil {
		return false, fmt.Errorf("hand over worker %s in %s: %w", over.Worker.Target, hub.Container, err)
	}
	return answer.Moved, nil
}

// JoinHub makes agent known to hub's store, by the hash of its token.
func (c CLI) JoinHub(ctx context.Context, hub ng.Hub, agent ng.HubAgent) error {
	err := c.askHub(ctx, hub, command.Options{}, nil, "join", agent.Target, "--role", string(agent.Role), "--token-hash", agent.TokenHash.String())
	if err != nil {
		return fmt.Errorf("make %s known to %s: %w", agent.Target, hub.Container, err)
	}
	return nil
}

// LeaveHub revokes agent's token in hub's store, and only that token.
func (c CLI) LeaveHub(ctx context.Context, hub ng.Hub, agent ng.HubAgent) error {
	if err := c.askHub(ctx, hub, command.Options{}, nil, "leave", agent.Target, "--token-hash", agent.TokenHash.String()); err != nil {
		return fmt.Errorf("revoke the token of %s in %s: %w", agent.Target, hub.Container, err)
	}
	return nil
}

// askHub runs an ng hub command in hub's container, and reads the JSON it prints into into, unless that is nil.
func (c CLI) askHub(ctx context.Context, hub ng.Hub, opts command.Options, into any, args ...string) error {
	var flags []string
	if opts.Input != "" {
		flags = []string{"--interactive"}
	}
	result, err := c.runner.RunWithOptions(ctx, opts, "docker", inHub(flags, hub, args...)...)
	if err != nil {
		return result.Explain(err) //nolint:wrapcheck // each caller says what it was doing
	}
	if into == nil {
		return nil
	}
	if err := json.Unmarshal([]byte(result.Stdout), into); err != nil {
		return fmt.Errorf("read what it printed: %w", err)
	}
	return nil
}

// inHub is the arguments of docker that run an ng hub command in hub's container, as its own user, on its store, with flags for docker container exec.
func inHub(flags []string, hub ng.Hub, command ...string) []string {
	return slices.Concat([]string{"container", "exec"}, flags, []string{hub.Container, "/ng", "hub"}, command, []string{"--store", ng.HubStoreFile})
}
