package docker

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

const (
	// scriptDir is ng's own folder in a service's container, so the copy never changes a folder of the stock image.
	scriptDir = "ng"
	// scriptPath is where a start copies ng-service, named in full since a stock image's PATH is its own.
	scriptPath = "/" + scriptDir + "/" + ng.ServiceScriptName
)

type imageVolumes struct {
	Config struct {
		Volumes map[string]struct{}
	}
}

// ImageVolumes pulls image when Docker does not hold it, then says the paths it declares for its data, in order.
func (c CLI) ImageVolumes(ctx context.Context, image string) ([]string, error) {
	held, err := exists(ctx, c.runner, image)
	if err != nil {
		return nil, err
	}
	if !held {
		if result, err := c.runner.Run(ctx, "docker", "image", "pull", "--quiet", image); err != nil {
			return nil, fmt.Errorf("pull %s: %w", image, result.Explain(err))
		}
	}
	details, err := list[imageVolumes](ctx, c.runner, "image", "inspect", image)
	switch {
	case err != nil:
		return nil, fmt.Errorf("inspect %s: %w", image, err)
	case len(details) != 1:
		return nil, fmt.Errorf("inspect %s: docker described it %d times", image, len(details))
	}
	return slices.Sorted(maps.Keys(details[0].Config.Volumes)), nil
}

// CreateServiceVolume makes the volume service keeps the data of path in, labelled as the service's, and is done when it is already there.
func (c CLI) CreateServiceVolume(ctx context.Context, service ng.Service, path string) error {
	return c.create(ctx, "volume", service.Volume(path), service.VolumeLabels(path))
}

// FindService finds the container of service's name, and reports its state and every label it has, which may say it is another service's.
// The state is ng.ContainerMissing when there is none, or when only a container that is no service's has the name.
func (c CLI) FindService(ctx context.Context, service ng.Service) (ng.ContainerState, map[string]string, error) {
	// A repo's name may hold a dot, which Docker's filter would take for any character.
	found, err := c.containers(ctx, []string{"--filter", "name=^" + regexp.QuoteMeta(service.Container()) + "$"})
	if err != nil {
		return "", nil, fmt.Errorf("find service %s: %w", service.Name, err)
	}
	for _, container := range found {
		if _, ok := ng.ServiceFromLabels(container.Labels); ok {
			return container.State, container.Labels, nil
		}
	}
	return ng.ContainerMissing, nil, nil
}

// ServiceContainers lists the container of every repo's service named name, running or not.
func (c CLI) ServiceContainers(ctx context.Context, name string) ([]ng.AgentContainer, error) {
	found, err := c.containers(ctx, labelFilters(ng.ServiceSelector(name)))
	if err != nil {
		return nil, fmt.Errorf("list the services named %s: %w", name, err)
	}
	return found, nil
}

// CreateServiceContainer makes the service's container from its stock image, already pulled, on the agents' network, with each volume.
// It is done when the service's container is already there; a container of the name that is not the service's fails it, as Docker says.
// Docker starts it again after Docker itself restarts, since a service runs until the user stops it.
func (c CLI) CreateServiceContainer(ctx context.Context, spec ng.ServiceSpec) error {
	service := spec.Service
	name := service.Container()
	// Docker's default capabilities are kept, since a stock image's entrypoint sets up its data folder as root, with chown and setuid.
	args := append(ngCreate(name, ng.AgentNetwork), "--restart", "unless-stopped")
	args = append(args, labelArgs(service.Labels())...)
	for _, path := range spec.Volumes {
		mount, err := volumeMount(service.Volume(path), path)
		if err != nil {
			return fmt.Errorf("create %s: %w", name, err)
		}
		args = append(args, "--mount", mount)
	}
	args = append(args, service.Image)
	result, err := c.runner.Run(ctx, "docker", args...)
	return settled(ctx, result, err, "create "+name, func() (bool, error) {
		state, labels, err := c.FindService(ctx, service)
		return state != ng.ContainerMissing && service.NameTaken(labels) == nil, err
	})
}

// CopyScript copies a service's ng-service into its container, in ng's own folder, owned by root and runnable.
// It works on a container that does not run, and replaces the copy an earlier start made.
func (c CLI) CopyScript(ctx context.Context, container string, script []byte) error {
	archive, err := tarOf([]tarEntry{
		{header: &tar.Header{Typeflag: tar.TypeDir, Name: scriptDir + "/", Mode: 0o755}},
		{header: &tar.Header{Typeflag: tar.TypeReg, Name: scriptDir + "/" + ng.ServiceScriptName, Mode: 0o755}, content: string(script)},
	})
	if err != nil {
		return fmt.Errorf("copy %s into %s: %w", ng.ServiceScriptName, container, err)
	}
	result, err := c.runner.RunWithOptions(ctx, command.Options{Input: archive}, "docker", "container", "cp", "-", container+":/")
	if err != nil {
		return fmt.Errorf("copy %s into %s: %w", ng.ServiceScriptName, container, result.Explain(err))
	}
	return nil
}

// ServiceReady runs the service's ng-service ready, and reports whether it said so by exiting 0.
// Any other exit is not ready yet, even 126 or 127, since a script may exit so while the image is still setting up.
func (c CLI) ServiceReady(ctx context.Context, container string) (bool, error) {
	result, err := c.runner.Run(ctx, "docker", "container", "exec", container, scriptPath, "ready")
	var exit *command.ExitError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &exit):
		return false, nil
	}
	return false, fmt.Errorf("ask %s whether it is ready: %w", container, result.Explain(err))
}

// ServiceUsers lists the running containers labelled as using the service.
func (c CLI) ServiceUsers(ctx context.Context, service ng.Service) ([]ng.AgentContainer, error) {
	filters := slices.Concat(labelFilters(service.UsersSelector()), []string{"--filter", "status=running"})
	found, err := c.containers(ctx, filters)
	if err != nil {
		return nil, fmt.Errorf("list the agents that use %s: %w", service.Name, err)
	}
	return found, nil
}
