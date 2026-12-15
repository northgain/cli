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

// Runner starts the docker program.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (command.Result, error)
}

// CLI is the docker program on this Mac.
type CLI struct {
	runner Runner
}

// New returns a CLI that starts docker through runner.
func New(runner Runner) CLI {
	return CLI{runner: runner}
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
		return ng.Probe{Installed: true, Saw: complaint(result, exit)}, nil
	case err != nil:
		return ng.Probe{}, fmt.Errorf("probe docker: %w", err)
	}

	var got version
	if err := json.Unmarshal([]byte(result.Stdout), &got); err != nil {
		return ng.Probe{}, fmt.Errorf("parse docker version: %w", err)
	}
	if got.Server == nil || got.Server.Version == "" {
		return ng.Probe{Installed: true, Saw: "no server version"}, nil
	}
	return ng.Probe{Installed: true, Working: true, Saw: got.Server.Version}, nil
}

func complaint(result command.Result, exit *command.ExitError) string {
	if said := result.Complaint(); said != "" {
		return said
	}
	return exit.Error()
}
