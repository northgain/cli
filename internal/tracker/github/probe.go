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

type runner interface {
	Run(ctx context.Context, name string, args ...string) (command.Result, error)
}

// CLI is the gh program on this Mac.
type CLI struct {
	runner runner
}

// New returns a CLI that starts gh through r.
func New(r runner) CLI {
	return CLI{runner: r}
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
// It only looks: the token is not asked for, and --no-refresh keeps gh from renewing it.
func (c CLI) Probe(ctx context.Context) (ng.Probe, error) {
	result, err := c.runner.Run(ctx, "gh", "auth", "status", "--active", "--hostname", host, "--no-refresh", "--json", "hosts")
	var exit *command.ExitError
	switch {
	case errors.Is(err, command.ErrNotFound):
		return ng.Probe{}, nil
	case err != nil && !errors.As(err, &exit):
		return ng.Probe{}, fmt.Errorf("probe gh: %w", err)
	}

	var got authStatus
	if parseErr := json.Unmarshal([]byte(result.Stdout), &got); parseErr != nil {
		if exit == nil {
			return ng.Probe{}, fmt.Errorf("parse gh auth status: %w", parseErr)
		}
		// A gh that fails without the JSON it was asked for did not understand the question.
		return ng.Probe{Installed: true, Outdated: true, Saw: result.Complaint(exit)}, nil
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
