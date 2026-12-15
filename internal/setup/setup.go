// Package setup readies this Mac for ng.
package setup

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// A program that hangs must not hang setup.
const probeTimeout = 10 * time.Second

// Prober looks for one program this Mac needs. It only looks, and never installs.
type Prober interface {
	Probe(ctx context.Context) (ng.Probe, error)
}

// Config is ng's settings file.
type Config interface {
	// Find returns the path it looked at also when it fails.
	Find(ctx context.Context) (ng.ConfigFile, error)
	// WriteDefault reports false when a file was already there, which it leaves alone.
	WriteDefault(ctx context.Context) (written bool, err error)
}

// Setup reports whether this Mac is ready for ng, and does the part of the work that is ng's own.
type Setup struct {
	Docker Prober
	Tmux   Prober
	GitHub Prober
	Config Config
}

// Input is how one run of setup was asked for.
type Input struct {
	// Check reports and changes nothing.
	Check bool
}

// Result is one run of setup.
type Result struct {
	// Found is the checklist before anything changed.
	Found []ng.Check
	// Applied is what this run itself changed.
	Applied []ng.SetupAction
	// Left is the checklist after this run.
	Left   []ng.Check
	Config ng.ConfigFile
}

// Run snapshots this Mac, plans, and unless in.Check is set, applies the plan.
// A failure it can describe becomes an open check, so one run reports everything; the error is for a cancelled run.
func (s Setup) Run(ctx context.Context, in Input) (Result, error) {
	found, err := s.snapshot(ctx)
	if err != nil {
		return Result{}, err
	}
	plan := ng.PlanSetup(found)
	result := Result{Found: plan.Checks, Left: plan.Checks, Config: found.Config}
	if in.Check || len(plan.Actions) == 0 {
		return result, nil
	}

	for _, action := range plan.Actions {
		changed, err := s.apply(ctx, action)
		switch {
		case ctx.Err() != nil:
			return Result{}, fmt.Errorf("apply: %w", ctx.Err())
		case err != nil:
			found.Config.Problem = err.Error()
			result.Left = ng.PlanSetup(found).Checks
			return result, nil
		case changed:
			result.Applied = append(result.Applied, action)
		}
	}
	// The second look is what makes the result true: it reports what is there, not what was meant.
	if found.Config, err = s.findConfig(ctx); err != nil {
		return Result{}, err
	}
	result.Left = ng.PlanSetup(found).Checks
	return result, nil
}

func (s Setup) snapshot(ctx context.Context) (ng.SetupSnapshot, error) {
	var (
		found ng.SetupSnapshot
		err   error
	)
	if found.Docker, err = probe(ctx, s.Docker); err != nil {
		return ng.SetupSnapshot{}, err
	}
	if found.Tmux, err = probe(ctx, s.Tmux); err != nil {
		return ng.SetupSnapshot{}, err
	}
	if found.GitHub, err = probe(ctx, s.GitHub); err != nil {
		return ng.SetupSnapshot{}, err
	}
	if found.Config, err = s.findConfig(ctx); err != nil {
		return ng.SetupSnapshot{}, err
	}
	return found, nil
}

func probe(ctx context.Context, prober Prober) (ng.Probe, error) {
	limited, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	found, err := prober.Probe(limited)
	switch {
	case ctx.Err() != nil:
		return ng.Probe{}, fmt.Errorf("snapshot: %w", ctx.Err())
	case errors.Is(err, context.DeadlineExceeded):
		return ng.Probe{State: ng.ProbeFailed, Saw: fmt.Sprintf("no answer after %s", probeTimeout)}, nil
	case err != nil:
		return ng.Probe{State: ng.ProbeFailed, Saw: err.Error()}, nil
	default:
		return found, nil
	}
}

func (s Setup) findConfig(ctx context.Context) (ng.ConfigFile, error) {
	found, err := s.Config.Find(ctx)
	switch {
	case ctx.Err() != nil:
		return ng.ConfigFile{}, fmt.Errorf("snapshot: %w", ctx.Err())
	case err != nil:
		found.Exists = false
		found.Problem = err.Error()
	}
	return found, nil
}

func (s Setup) apply(ctx context.Context, action ng.SetupAction) (changed bool, err error) {
	switch action {
	case ng.WriteDefaultConfig:
		written, err := s.Config.WriteDefault(ctx)
		if err != nil {
			return false, fmt.Errorf("apply: %w", err)
		}
		return written, nil
	default:
		panic(fmt.Sprintf("setup: no way to apply %q", action))
	}
}
