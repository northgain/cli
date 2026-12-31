package docker

import (
	"context"
	"fmt"
	"slices"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

// FindHub describes hub's container, whose State is ng.ContainerMissing when there is none.
func (c CLI) FindHub(ctx context.Context, hub ng.Hub) (ng.HubContainer, error) {
	filters := slices.Concat([]string{"--filter", "name=^" + hub.Container + "$"}, labelFilters(hub.Selector()))
	found, err := c.agentContainers(ctx, filters)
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

// CreateHub makes hub's container: no port on the Mac, no mount of it, no login, no capability, and nothing written outside its store.
// Docker starts it again after a crash or a restart of Docker, until it is stopped.
func (c CLI) CreateHub(ctx context.Context, hub ng.Hub) error {
	args := append(sealedCreate(hub.Container, nil, ng.HubMemory, ng.HubPIDs),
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

// RemoveImage removes image, and is done when it is already gone.
func (c CLI) RemoveImage(ctx context.Context, image ng.Image) error {
	tag := image.Tag()
	result, err := c.runner.Run(ctx, "docker", "image", "rm", tag)
	return settled(ctx, result, err, "remove "+tag, func() (bool, error) {
		there, err := exists(ctx, c.runner, tag)
		return !there, err
	})
}

// HubLogs passes each line the hub's container has logged to output, then each new one until ctx ends when follow is set.
func (c CLI) HubLogs(ctx context.Context, container string, follow bool, output func(string)) error {
	args := []string{"container", "logs"}
	if follow {
		args = append(args, "--follow")
	}
	opts := command.Options{Output: func(line command.Line) { output(line.Text) }}
	if result, err := c.runner.RunWithOptions(ctx, opts, "docker", append(args, container)...); err != nil {
		return fmt.Errorf("read the log of %s: %w", container, result.Explain(err))
	}
	return nil
}
