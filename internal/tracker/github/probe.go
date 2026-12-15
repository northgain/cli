// Package github drives the gh command line.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/northgain/cli/internal/command"
	"github.com/northgain/cli/internal/ng"
)

const host = "github.com"

// Runner starts the gh program.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (command.Result, error)
}

// CLI is the gh program on this Mac.
type CLI struct {
	runner Runner
}

// New returns a CLI that starts gh through runner.
func New(runner Runner) CLI {
	return CLI{runner: runner}
}

type authStatus struct {
	Hosts map[string][]struct {
		State  string
		Active bool
		Login  string
		Error  string
	}
}

// Probe reports whether gh is installed and signed in to github.com.
// It asks for the status without the token, so no secret is read.
func (c CLI) Probe(ctx context.Context) (ng.Probe, error) {
	result, err := c.runner.Run(ctx, "gh", "auth", "status", "--active", "--hostname", host, "--json", "hosts")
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
		return ng.Probe{}, fmt.Errorf("probe gh: %w", err)
	}

	var got authStatus
	if err := json.Unmarshal([]byte(result.Stdout), &got); err != nil {
		return ng.Probe{}, fmt.Errorf("parse gh auth status: %w", err)
	}
	saw := "no account for " + host
	for _, account := range got.Hosts[host] {
		if !account.Active {
			continue
		}
		if account.State == "success" {
			return ng.Probe{Installed: true, Working: true, Saw: account.Login}, nil
		}
		saw = account.Login + ": " + account.State
		if account.Error != "" {
			saw += ": " + account.Error
		}
	}
	return ng.Probe{Installed: true, Saw: saw}, nil
}
