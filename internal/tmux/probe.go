// Package tmux drives the tmux command line.
package tmux

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

// Runner starts the tmux program.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (command.Result, error)
}

// CLI is the tmux program on this Mac.
type CLI struct {
	runner Runner
}

// New returns a CLI that starts tmux through runner.
func New(runner Runner) CLI {
	return CLI{runner: runner}
}

// Probe reports whether tmux is installed and runs.
func (c CLI) Probe(ctx context.Context) (ng.Probe, error) {
	result, err := c.runner.Run(ctx, "tmux", "-V")
	var exit *command.ExitError
	switch {
	case errors.Is(err, command.ErrNotFound):
		return ng.Probe{}, nil
	case errors.As(err, &exit):
		saw := result.Complaint()
		if saw == "" {
			saw = exit.Error()
		}
		return ng.Probe{Installed: true, Saw: saw}, nil
	case err != nil:
		return ng.Probe{}, fmt.Errorf("probe tmux: %w", err)
	}
	version := strings.TrimPrefix(strings.TrimSpace(result.Stdout), "tmux ")
	return ng.Probe{Installed: true, Working: true, Saw: version}, nil
}
