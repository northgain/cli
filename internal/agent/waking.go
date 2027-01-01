package agent

import (
	"context"

	"github.com/northgain/cli/internal/ng"
)

// RunnerLocks says whether a hub's runner runs, by the lock it holds.
type RunnerLocks interface {
	RunnerRuns(ctx context.Context, hub string) (bool, error)
}

// WakeHolds is what a hub's runner last said it does not wake yet.
type WakeHolds interface {
	WakeHolds(ctx context.Context, hub string) ([]ng.WakeHold, error)
}

// Waking reads whether a message wakes an agent of this ng's hub.
type Waking struct {
	Hub ng.Hub
	// Locks is nil for a caller that does not ask about the runner, as the runner itself.
	Locks RunnerLocks
	Holds WakeHolds
	// Log is where an ng run that launchd keeps going prints.
	Log string
}

func (w Waking) runner(ctx context.Context) ng.RunnerFound {
	if w.Locks == nil {
		return ng.RunnerFound{State: ng.RunnerUnknown}
	}
	runs, err := w.Locks.RunnerRuns(ctx, w.Hub.Container)
	switch {
	case err != nil:
		return ng.RunnerFound{State: ng.RunnerUnknown, Err: err}
	case !runs:
		return ng.RunnerFound{State: ng.RunnerMissing}
	}
	holds, err := w.Holds.WakeHolds(ctx, w.Hub.Container)
	return ng.RunnerFound{State: ng.RunnerRunning, Holds: holds, Log: w.Log, Err: err}
}
