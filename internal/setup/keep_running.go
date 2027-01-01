package setup

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	// It reports whether it wrote the file, which it may have when launchd then refused it.
	Install(ctx context.Context, agent ng.LaunchAgent) (wrote bool, err error)
	Start(ctx context.Context, agent ng.LaunchAgent) error
}

// KeepRunningLocks is the lock a hub's ng run holds while it runs, and the one that whoever changes a LaunchAgent holds.
type KeepRunningLocks interface {
	RunnerRuns(ctx context.Context, hub string) (bool, error)
	// TakeLaunchAgent waits for any other ng that holds it.
	TakeLaunchAgent(ctx context.Context, label string) (io.Closer, error)
}

// KeepRunning has launchd keep the ng run of one hub going.
type KeepRunning struct {
	LaunchAgent ng.LaunchAgent
	// Hub is the name of the hub's container.
	Hub     string
	Launchd Launchd
	Locks   KeepRunningLocks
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

// apply looks again under the LaunchAgent's lock, since another ng may have changed it, does what its Action says, and is done once ng run runs.
// What it did is empty when it changed nothing, and is not when it did only part of it.
func (k KeepRunning) apply(ctx context.Context) (did ng.SetupAction, err error) {
	release, err := k.Locks.TakeLaunchAgent(ctx, k.LaunchAgent.Label)
	if err != nil {
		return "", err //nolint:wrapcheck // the lock names the LaunchAgent
	}
	defer func() { err = errors.Join(err, release.Close()) }()
	found, err := k.find(ctx)
	if err != nil {
		return "", err
	}
	action, needed := k.LaunchAgent.Action(found)
	if !needed {
		return "", nil
	}
	if action == ng.StartLaunchAgent {
		err = k.Launchd.Start(ctx, k.LaunchAgent)
	} else {
		var wrote bool
		if wrote, err = k.Launchd.Install(ctx, k.LaunchAgent); wrote {
			did = action
		}
	}
	if err != nil {
		return did, err //nolint:wrapcheck // the adapter says what it did
	}
	return action, k.waitUntilRunning(ctx)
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
