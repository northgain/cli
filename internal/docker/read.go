package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

const (
	// readerMemory and readerPIDs bound a reader, which runs only sqlite3 or git once.
	readerMemory = "1g"
	readerPIDs   = 256
	// noNetwork is Docker's network of a container that reaches nothing, not even another container.
	noNetwork = "none"
	// notFoundStatus is how sh exits when it cannot find a program to run.
	notFoundStatus = 127
	// imageIDPrefix starts the ID of every image, which no option or name does.
	imageIDPrefix = "sha256:"
)

// Read runs the read in the agent's container, which runs, and returns what it printed.
// The error is ng.ErrLacksProgram when the container has no program the read needs.
func (c CLI) Read(ctx context.Context, spec ng.ReadSpec) (string, error) {
	result, err := c.runner.Run(ctx, "docker", asAgentWith([]string{"--workdir", spec.Dir}, spec.Container, spec.Command...)...)
	return result.Stdout, readFailure(spec.Container, result, err)
}

func readFailure(container string, result command.Result, err error) error {
	var exit *command.ExitError
	switch {
	case err == nil && len(result.Stdout) >= command.MaxCapture:
		return fmt.Errorf("read %s: it printed more than ng keeps of a process's output", container)
	case err == nil:
		return nil
	case errors.As(err, &exit) && exit.Code == notFoundStatus:
		return fmt.Errorf("read %s: %w: %s", container, ng.ErrLacksProgram, result.Complaint(exit))
	}
	return fmt.Errorf("read %s: %w", container, result.Explain(err))
}

// CreateReader makes the reader, and leaves it created and not started, so files can be copied into it before it runs.
// Its entrypoint is the read, not ng-boot, which needs capabilities a reader is never given.
func (c CLI) CreateReader(ctx context.Context, spec ng.ReaderSpec) error {
	switch {
	case !strings.HasPrefix(spec.Image, imageIDPrefix):
		return fmt.Errorf("create %s: %q is not an image's ID", spec.Name, spec.Image)
	case len(spec.Command) == 0:
		return fmt.Errorf("create %s: it has no read to run", spec.Name)
	}
	args := slices.Concat(
		sealed{Name: spec.Name, Network: noNetwork, Memory: readerMemory, PIDs: readerPIDs}.create(),
		[]string{"--user", ng.AgentUser, "--workdir", spec.Dir},
		labelArgs(spec.Labels),
		[]string{"--entrypoint", spec.Command[0], spec.Image},
		spec.Command[1:],
	)
	result, err := c.runner.Run(ctx, "docker", args...)
	if err != nil {
		return fmt.Errorf("create %s: %w", spec.Name, result.Explain(err))
	}
	return nil
}

// ImageOf is the ID of the image container was made from, which stays while the container does.
func (c CLI) ImageOf(ctx context.Context, container string) (string, error) {
	result, err := c.runner.Run(ctx, "docker", "container", "inspect", "--format", "{{json .Image}}", container)
	if err != nil {
		return "", fmt.Errorf("find the image of %s: %w", container, result.Explain(err))
	}
	var image string
	if err := json.Unmarshal([]byte(result.Stdout), &image); err != nil || !strings.HasPrefix(image, imageIDPrefix) {
		return "", fmt.Errorf("find the image of %s: docker described it as %q", container, strings.TrimSpace(result.Stdout))
	}
	return image, nil
}

// RunReader starts the reader, waits for its read to end, and returns what it printed.
func (c CLI) RunReader(ctx context.Context, name string) (string, error) {
	result, err := c.runner.Run(ctx, "docker", "container", "start", "--attach", name)
	return result.Stdout, readFailure(name, result, err)
}

// RemoveReader removes the reader with any volume its image made it, which may hold the copy, and is done when it is already gone.
func (c CLI) RemoveReader(ctx context.Context, name string) error {
	result, err := c.runner.Run(ctx, "docker", "container", "rm", "--force", "--volumes", name)
	return settled(ctx, result, err, "remove "+name, func() (bool, error) {
		there, err := c.containerNamed(ctx, name)
		return !there, err
	})
}

type readerEntry struct {
	Names     string
	CreatedAt string
}

// Readers is the name and creation time of each reader carrying labels.
func (c CLI) Readers(ctx context.Context, labels map[string]string) ([]ng.Reader, error) {
	found, err := list[readerEntry](ctx, c.runner, slices.Concat([]string{"container", "ls", "--all"}, labelFilters(labels))...)
	if err != nil {
		return nil, fmt.Errorf("list readers: %w", err)
	}
	readers := make([]ng.Reader, 0, len(found))
	for _, entry := range found {
		created, err := time.Parse(dockerTime, entry.CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("list readers: %s was created at %q: %w", entry.Names, entry.CreatedAt, err)
		}
		readers = append(readers, ng.Reader{Name: entry.Names, Created: created})
	}
	return readers, nil
}

// dockerTime is how docker container ls writes a time.
const dockerTime = "2006-01-02 15:04:05 -0700 MST"

// CopyIn copies the folder as an archive that never passes whole through ng, owned as it was.
// Docker's archive lists a folder before what it holds, in the order of their names.
func (c CLI) CopyIn(ctx context.Context, spec ng.CopySpec) (ng.Copied, error) {
	inHome, err := underHome(spec.Folder)
	if err != nil {
		return ng.Copied{}, fmt.Errorf("copy into %s: %w", spec.To, err)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	outOfFrom, intoFilter := io.Pipe()
	outOfFilter, intoTo := io.Pipe()
	var (
		copying        sync.WaitGroup
		fromErr, toErr error
		fromRun, toRun command.Result
		copied         ng.Copied
		filterErr      error
	)
	copying.Go(func() {
		fromRun, fromErr = c.runner.RunWithOptions(ctx, command.Options{Stdout: intoFilter},
			"docker", "container", "cp", "--archive", spec.From+":"+ng.AgentHome+"/"+inHome, "-")
		intoFilter.CloseWithError(fromErr)
	})
	copying.Go(func() {
		copied, filterErr = keepWithin(outOfFrom, intoTo, inHome, spec.Keep, spec.Most)
		// The rest of what From writes is left unread, which ends its copy.
		outOfFrom.CloseWithError(errCopyEnded)
		intoTo.CloseWithError(filterErr)
		if filterErr != nil {
			cancel()
		}
	})
	copying.Go(func() {
		toRun, toErr = c.runner.RunWithOptions(ctx, command.Options{Stdin: outOfFilter},
			"docker", "container", "cp", "--archive", "-", spec.To+":"+ng.AgentHome)
		outOfFilter.CloseWithError(errCopyEnded)
	})
	copying.Wait()
	// Each side that fails ends the others, so a side is named only when it failed of its own.
	switch {
	case filterErr != nil && !errors.Is(filterErr, errCopyEnded) && fromErr != nil && !errors.Is(fromErr, context.Canceled):
		return ng.Copied{}, fmt.Errorf("copy %s out of %s: %w", spec.Folder, spec.From, errors.Join(filterErr, fromRun.Explain(fromErr)))
	case filterErr != nil && !errors.Is(filterErr, errCopyEnded):
		return ng.Copied{}, fmt.Errorf("copy %s out of %s: %w", spec.Folder, spec.From, filterErr)
	case toErr != nil:
		return ng.Copied{}, fmt.Errorf("copy %s into %s: %w", spec.Folder, spec.To, toRun.Explain(toErr))
	case fromErr != nil && copied.CutAt == "":
		return ng.Copied{}, fmt.Errorf("copy %s out of %s: %w", spec.Folder, spec.From, fromRun.Explain(fromErr))
	case filterErr != nil:
		return ng.Copied{}, fmt.Errorf("copy %s into %s: %w", spec.Folder, spec.To, filterErr)
	}
	return copied, nil
}

// errCopyEnded tells a copy's other side that this side stopped reading or writing.
var errCopyEnded = errors.New("the copy ended")

// CloneHead is what the clone in dir has checked out, copied out of container whether it runs or not. Nothing runs in it.
func (c CLI) CloneHead(ctx context.Context, container, dir string) (ng.CloneHead, error) {
	result, err := c.runner.Run(ctx, "docker", "container", "cp", container+":"+dir+"/"+ng.HeadFile, "-")
	if err != nil {
		return ng.CloneHead{}, fmt.Errorf("read what %s has checked out: %w", container, result.Explain(err))
	}
	head, err := ng.ParseHead(result.Stdout)
	if err != nil {
		return ng.CloneHead{}, fmt.Errorf("read %s: %w", container, err)
	}
	return head, nil
}

// GivenSecrets is the value of each of names in the container's environment, read on its own, so no list of agents holds them.
func (c CLI) GivenSecrets(ctx context.Context, container string, names []string) ([]ng.Secret, error) {
	result, err := c.runner.Run(ctx, "docker", "container", "inspect", "--format", "{{json .Config.Env}}", container)
	if err != nil {
		return nil, fmt.Errorf("read the secrets of %s: %w", container, result.Explain(err))
	}
	var env []string
	if err := json.Unmarshal([]byte(result.Stdout), &env); err != nil {
		// What docker printed is left out: it holds the secrets.
		return nil, fmt.Errorf("read the secrets of %s: docker described its environment in a shape ng cannot read", container)
	}
	var secrets []ng.Secret
	for _, entry := range env {
		name, value, _ := strings.Cut(entry, "=")
		if slices.Contains(names, name) && value != "" {
			secrets = append(secrets, ng.NewSecret(value))
		}
	}
	return secrets, nil
}
