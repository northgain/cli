package agent

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Watcher says when an agent may have changed. Each method calls changed until ctx ends or it can watch no longer, and returns why.
type Watcher interface {
	WatchAgents(ctx context.Context, changed func()) error
	WatchActivity(ctx context.Context, container string, changed func()) error
}

const (
	// burst is how long a change waits for others, so that many at once are one read.
	burst = 100 * time.Millisecond
	// tryAgain is how long Docker is left alone after it failed.
	tryAgain = time.Second
	// mostLooking is how long one read of every agent may take before Docker counts as not answering.
	mostLooking = 15 * time.Second
)

// Watch lists every agent, and lists them again whenever one changes.
type Watch struct {
	List    List
	Changes Watcher
}

// WatchInput is who is told of the agents. Show is called with each list, one at a time.
type WatchInput struct {
	Show func(WatchUpdate)
}

// WatchUpdate is every agent as it is now, in List's order, or why ng cannot tell.
type WatchUpdate struct {
	Agents []ng.ListedAgent
	// Problem is nil unless Docker did not answer, and then Agents is empty.
	Problem *ng.Diagnostic
}

// WatchResult is empty: all a watch finds is shown while it runs.
type WatchResult struct{}

// Run watches until ctx ends, and outlives Docker stopping and coming back.
func (w Watch) Run(ctx context.Context, in WatchInput) (WatchResult, error) {
	var watching sync.WaitGroup
	defer watching.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	changes := make(chan struct{}, 1)
	changed := func() {
		select {
		case changes <- struct{}{}:
		default: // One read is already due, and it will see this change too.
		}
	}
	watching.Go(func() { keepWatching(ctx, w.Changes.WatchAgents, changed) })
	running := activities{watcher: w.Changes, changed: changed, stops: map[string]context.CancelFunc{}}
	for {
		update := w.look(ctx)
		if ctx.Err() != nil {
			return WatchResult{}, fmt.Errorf("watch the agents: %w", ctx.Err())
		}
		in.Show(update)
		running.follow(ctx, &watching, update.Agents)

		var again <-chan time.Time
		if update.Problem != nil || slices.ContainsFunc(update.Agents, func(a ng.ListedAgent) bool { return a.Unread != nil }) {
			again = time.After(tryAgain)
		}
		select {
		case <-ctx.Done():
		case <-again:
		case <-changes:
			pause(ctx, burst)
			select {
			case <-changes:
			default:
			}
		}
	}
}

// activities is the running agents whose activity is watched, each by its container with what stops it.
type activities struct {
	watcher Watcher
	changed func()
	stops   map[string]context.CancelFunc
}

// follow watches each of agents that runs, and stops watching every other one.
func (a activities) follow(ctx context.Context, watching *sync.WaitGroup, agents []ng.ListedAgent) {
	runs := map[string]bool{}
	for _, agent := range agents {
		container := agent.Container()
		if !agent.State.Runs() {
			continue
		}
		runs[container] = true
		if a.stops[container] != nil {
			continue
		}
		one, stop := context.WithCancel(ctx)
		a.stops[container] = stop
		watching.Go(func() {
			keepWatching(one, func(ctx context.Context, changed func()) error {
				return a.watcher.WatchActivity(ctx, container, changed)
			}, a.changed)
		})
	}
	for container, stop := range a.stops {
		if !runs[container] {
			stop()
			delete(a.stops, container)
		}
	}
}

func (w Watch) look(ctx context.Context) WatchUpdate {
	looking, cancel := context.WithTimeout(ctx, mostLooking)
	defer cancel()
	result, err := w.List.Run(looking, ListInput{})
	if err != nil {
		return WatchUpdate{Problem: &ng.Diagnostic{
			Severity: ng.SeverityError,
			Reason:   ng.ReasonCheckFailed,
			Summary:  "Docker does not answer",
			Detail:   ng.Printable(err.Error()),
			Fix:      "open -a Docker",
		}}
	}
	return WatchUpdate{Agents: result.Agents}
}

// keepWatching starts watch again each time it ends, until ctx does. What was missed in between counts as a change.
func keepWatching(ctx context.Context, watch func(context.Context, func()) error, changed func()) {
	for ctx.Err() == nil {
		_ = watch(ctx, changed) //nolint:errcheck // the read that follows meets the same problem, and says so
		changed()
		pause(ctx, tryAgain)
	}
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
