package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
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
	// notFoundStatus is how sh exits when it cannot find a program to run.
	notFoundStatus = 127
)

// ReadSpec is one read, run as the agent from Dir.
type ReadSpec struct {
	Container string
	Dir       string
	Command   []string
}

// Read runs the read in the agent's container, which runs, and returns what it printed.
// The error is ng.ErrLacksProgram when the container has no program the read needs.
func (c CLI) Read(ctx context.Context, spec ReadSpec) (string, error) {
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

// ReaderSpec is a container made from an agent's image only to run one read, sealed from every network.
type ReaderSpec struct {
	// Agent is the container whose image the reader is made from.
	Agent  string
	Name   string
	Labels map[string]string
	Read   ReadSpec
}

// CreateReader makes the reader, and leaves it created and not started, so files can be copied into it before it runs.
// Its entrypoint is the read, not ng-boot, which needs capabilities a reader is never given.
func (c CLI) CreateReader(ctx context.Context, spec ReaderSpec) error {
	image, err := c.imageOf(ctx, spec.Agent)
	if err != nil {
		return err
	}
	if len(spec.Read.Command) == 0 {
		return fmt.Errorf("create %s: it has no read to run", spec.Name)
	}
	args := slices.Concat(
		[]string{"container", "create", "--name", spec.Name, "--init", "--network", "none", "--user", ng.AgentUser, "--workdir", spec.Read.Dir},
		hardening(readerMemory, readerPIDs),
		labelArgs(spec.Labels),
		[]string{"--entrypoint", spec.Read.Command[0], image},
		spec.Read.Command[1:],
	)
	result, err := c.runner.Run(ctx, "docker", args...)
	if err != nil {
		return fmt.Errorf("create %s: %w", spec.Name, result.Explain(err))
	}
	return nil
}

// imageOf is the ID of the image container was made from, which stays while the container does.
func (c CLI) imageOf(ctx context.Context, container string) (string, error) {
	result, err := c.runner.Run(ctx, "docker", "container", "inspect", "--format", "{{json .Image}}", container)
	if err != nil {
		return "", fmt.Errorf("find the image of %s: %w", container, result.Explain(err))
	}
	var image string
	if err := json.Unmarshal([]byte(result.Stdout), &image); err != nil || !strings.HasPrefix(image, "sha256:") {
		return "", fmt.Errorf("find the image of %s: docker described it as %q", container, strings.TrimSpace(result.Stdout))
	}
	return image, nil
}

// hardening is the flags every container ng makes carries, whatever it runs.
func hardening(memory string, pids int) []string {
	return []string{
		"--cap-drop", "ALL",
		// An image that is gone, such as a kind's older one another start removed, fails here and is never pulled from a registry.
		"--pull", "never",
		"--security-opt", "no-new-privileges",
		"--memory", memory,
		"--pids-limit", strconv.Itoa(pids),
	}
}

// RunReader starts the reader, waits for its read to end, and returns what it printed.
func (c CLI) RunReader(ctx context.Context, name string) (string, error) {
	result, err := c.runner.Run(ctx, "docker", "container", "start", "--attach", name)
	return result.Stdout, readFailure(name, result, err)
}

// RemoveReader removes the reader, and is done when it is already gone.
func (c CLI) RemoveReader(ctx context.Context, name string) error {
	result, err := c.runner.Run(ctx, "docker", "container", "rm", "--force", name)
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

// CopySpec is a folder copied from one container into the same place in another, kept to what it says.
type CopySpec struct {
	From, To string
	// Folder is under ng.AgentHome, and Keep is what of it to copy, as ng.Conversation.Keep says.
	Folder string
	Keep   []string
	// Most is the most bytes of files copied. Entries past it are left out, the first named in the copy's result.
	Most int64
}

// CopyIn copies the folder as an archive that never passes whole through ng, owned as it was.
// Docker's archive lists a folder before what it holds, in the order of their names.
func (c CLI) CopyIn(ctx context.Context, spec CopySpec) (ng.Copied, error) {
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
		intoFilter.CloseWithError(fromErr) //nolint:errcheck // a pipe's close never fails, and a nil error closes it cleanly
	})
	copying.Go(func() {
		copied, filterErr = keepWithin(outOfFrom, intoTo, inHome, spec.Keep, spec.Most)
		// The rest of what From writes is left unread, which ends its copy.
		outOfFrom.CloseWithError(errCopyEnded) //nolint:errcheck // a pipe's close never fails
		intoTo.CloseWithError(filterErr)       //nolint:errcheck // a pipe's close never fails, and a nil error closes it cleanly
		if filterErr != nil {
			cancel()
		}
	})
	copying.Go(func() {
		toRun, toErr = c.runner.RunWithOptions(ctx, command.Options{Stdin: outOfFilter},
			"docker", "container", "cp", "--archive", "-", spec.To+":/")
		outOfFilter.CloseWithError(errCopyEnded) //nolint:errcheck // a pipe's close never fails
	})
	copying.Wait()
	switch {
	case filterErr != nil:
		return ng.Copied{}, fmt.Errorf("copy %s out of %s: %w", spec.Folder, spec.From, errors.Join(filterErr, fromRun.Explain(fromErr)))
	case fromErr != nil && copied.CutAt == "":
		return ng.Copied{}, fmt.Errorf("copy %s out of %s: %w", spec.Folder, spec.From, fromRun.Explain(fromErr))
	case toErr != nil:
		return ng.Copied{}, fmt.Errorf("copy %s into %s: %w", spec.Folder, spec.To, toRun.Explain(toErr))
	}
	return copied, nil
}

// errCopyEnded tells a copy's other side that this side stopped reading or writing.
var errCopyEnded = errors.New("the copy ended")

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
