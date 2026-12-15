// Package github drives the gh command line.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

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
	Hosts map[string][]account
}

type account struct {
	State       string
	Active      bool
	Login       string
	TokenSource string
	Error       string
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
		// gh failed before it could answer, so its sign-in is unknown, not absent.
		return ng.Probe{State: ng.ProbeFailed, Saw: result.Complaint(exit)}, nil
	}
	for _, a := range got.Hosts[host] {
		switch {
		case !a.Active:
			continue
		case a.State == "success":
			return ng.Probe{State: ng.ProbeWorking, Saw: a.Login}, nil
		case a.State == "timeout":
			return ng.Probe{State: ng.ProbeFailed, Saw: describe(a)}, nil
		default:
			return ng.Probe{State: ng.ProbeBroken, Saw: describe(a)}, nil
		}
	}
	return ng.Probe{State: ng.ProbeBroken, Saw: "no account for " + host}, nil
}

// describe names where the token came from, because one from the environment outlives a new sign-in.
func describe(a account) string {
	var parts []string
	if a.Login != "" {
		parts = append(parts, a.Login)
	}
	if a.TokenSource != "" {
		parts = append(parts, "token from "+a.TokenSource)
	}
	parts = append(parts, a.State)
	if reason, _, _ := strings.Cut(strings.TrimSpace(a.Error), "\n"); reason != "" {
		parts = append(parts, strings.TrimSpace(reason))
	}
	return strings.Join(parts, ": ")
}
