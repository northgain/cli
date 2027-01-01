package setup

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/northgain/cli/internal/ng"
)

const (
	// mostStarting is how long ng run may take to run once launchd starts it. It needs no Docker for that.
	mostStarting = 10 * time.Second
	betweenLooks = 100 * time.Millisecond
)

// Launchd is the LaunchAgent that keeps ng run going, as macOS holds it.
type Launchd interface {
	Find(ctx context.Context, agent ng.LaunchAgent) (ng.LaunchAgentState, error)
	// Install writes the agent and has launchd load it, in place of one that is loaded, which starts its ng run.
	Install(ctx context.Context, agent ng.LaunchAgent) error
	Start(ctx context.Context, agent ng.LaunchAgent) error
}

// RunnerLocks says whether a hub's ng run runs, by the lock it holds.
type RunnerLocks interface {
	RunnerRuns(ctx context.Context, hub string) (bool, error)
}

// KeepRunning has launchd keep the ng run of one hub going.
type KeepRunning struct {
	LaunchAgent ng.LaunchAgent
	// Hub is the name of the hub's container.
	Hub     string
	Launchd Launchd
	Locks   RunnerLocks
}

func (k KeepRunning) find(ctx context.Context) (ng.LaunchAgentFound, error) {
	limited, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	var found ng.LaunchAgentFound
	state, err := k.Launchd.Find(limited, k.LaunchAgent)
	found.State = state
	if err == nil {
		found.Runs, err = k.Locks.RunnerRuns(limited, k.Hub)
	}
	switch {
	case ctx.Err() != nil:
		return ng.LaunchAgentFound{}, fmt.Errorf("snapshot: %w", ctx.Err())
	case errors.Is(err, context.DeadlineExceeded):
		found.Problem = "launchd gave no answer after " + probeTimeout.String()
	case err != nil:
		found.Problem = ng.Printable(err.Error())
	}
	return found, nil
}

// apply does what the LaunchAgent's Action says, and is done once ng run runs. It reports whether launchd did it, which it may have when ng run then does not run.
func (k KeepRunning) apply(ctx context.Context, action ng.SetupAction) (done bool, err error) {
	do := k.Launchd.Install
	if action == ng.StartLaunchAgent {
		do = k.Launchd.Start
	}
	if err := do(ctx, k.LaunchAgent); err != nil {
		return false, err
	}
	return true, k.waitUntilRunning(ctx)
}

func (k KeepRunning) waitUntilRunning(ctx context.Context) error {
	limit := time.After(mostStarting)
	for {
		runs, err := k.Locks.RunnerRuns(ctx, k.Hub)
		if err != nil || runs {
			return err //nolint:wrapcheck // the lock names the runner
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for ng run: %w", ctx.Err())
		case <-limit:
			return fmt.Errorf("launchd started ng run, and it did not run within %s: see %s", mostStarting, k.LaunchAgent.Log)
		case <-time.After(betweenLooks):
		}
	}
}
