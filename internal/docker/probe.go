// Package docker drives the Docker command line.
package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

type runner interface {
	Run(ctx context.Context, name string, args ...string) (command.Result, error)
	RunWithOptions(ctx context.Context, opts command.Options, name string, args ...string) (command.Result, error)
}

// CLI is the docker program on this Mac.
type CLI struct {
	runner runner
}

// New returns a CLI that starts docker through r.
func New(r runner) CLI {
	return CLI{runner: r}
}

type version struct {
	Server *struct {
		Version string
	}
}

// Probe reports whether docker is installed and its daemon answers.
func (c CLI) Probe(ctx context.Context) (ng.Probe, error) {
	result, err := c.runner.Run(ctx, "docker", "version", "--format", "{{json .}}")
	var exit *command.ExitError
	switch {
	case errors.Is(err, command.ErrNotFound):
		return ng.Probe{}, nil
	case errors.As(err, &exit):
		return ng.Probe{State: ng.ProbeBroken, Saw: result.Complaint(exit)}, nil
	case err != nil:
		return ng.Probe{}, fmt.Errorf("probe docker: %w", err)
	}

	var got version
	if err := json.Unmarshal([]byte(result.Stdout), &got); err != nil {
		return ng.Probe{}, fmt.Errorf("parse docker version: %w", err)
	}
	if got.Server == nil || got.Server.Version == "" {
		return ng.Probe{State: ng.ProbeBroken, Saw: "no server version"}, nil
	}
	return ng.Probe{State: ng.ProbeWorking, Saw: got.Server.Version}, nil
}
