// Package runner is the ng run loop: it hears of messages in the hub and wakes the agents they are for.
package runner

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/ng"
)

const (
	// settle is how long a change waits for others, so that several messages at once wake an agent once.
	settle = 500 * time.Millisecond
	// lookAgain is how long an agent that was held, or could not be woken, is left before the next try.
	lookAgain = 5 * time.Second
	// openAgain is how long the hub is left alone after its watch ended.
	openAgain = time.Second
)

// ErrRuns is returned when another ng run already runs for the same hub.
var ErrRuns = errors.New("ng run is already running, and only one runs at a time")

// Messages tells of every agent with messages it was not woken for, at once and on each change, until ctx ends or the hub stops.
type Messages interface {
	WatchMessages(ctx context.Context, hub ng.Hub, pending func([]ng.PendingMessages)) error
}

// Locks takes the lock that lets one runner run for each hub.
type Locks interface {
	TakeRunner(ctx context.Context, hub string) (io.Closer, bool, error)
}

// Holds keeps which agents are not woken yet, for ng ls and the screen.
type Holds interface {
	SaveWakeHolds(ctx context.Context, hub string, holds []ng.WakeHold) error
}

// Runner wakes the agents of one hub.
type Runner struct {
	Hub      ng.Hub
	Watch    agent.Watch
	Wake     agent.Wake
	Messages Messages
	Locks    Locks
	Holds    Holds
	Log      *slog.Logger
	Now      func() time.Time
}

// Run wakes agents until ctx ends, and outlives the hub and Docker stopping and coming back. It calls running once it is the one runner.
func (r Runner) Run(ctx context.Context, running func()) (err error) {
	lock, taken, err := r.Locks.TakeRunner(ctx, r.Hub.Container)
	switch {
	case err != nil:
		return err //nolint:wrapcheck // the adapter names the lock
	case !taken:
		return ErrRuns
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	// A runner before this one may have ended with some held.
	if err := r.Holds.SaveWakeHolds(ctx, r.Hub.Container, nil); err != nil {
		return err //nolint:wrapcheck // the adapter says what it saved
	}
	running()
	l := loop{Runner: r, events: make(chan func()), woken: map[string]ng.Woken{}, waking: map[string]bool{}, tryAfter: map[string]time.Time{}, holds: map[string]ng.WakeHold{}}
	l.run(ctx)
	return nil
}

// loop is what the runner knows. Only run's own goroutine touches it: every other one sends what it found as a func for run to call.
type loop struct {
	Runner
	running sync.WaitGroup
	events  chan func()

	agents  []ng.ListedAgent
	pending []ng.PendingMessages
	woken   map[string]ng.Woken
	// waking is each agent a wake is under way for, and tryAfter when one that was held or failed is tried again.
	waking   map[string]bool
	tryAfter map[string]time.Time
	holds    map[string]ng.WakeHold
	saved    []ng.WakeHold
	// closeHub ends the watch of the hub, and is nil while the hub does not answer.
	closeHub context.CancelFunc
	// lastFailure is the last failure of the hub's watch logged, so one that goes on is said once.
	lastFailure string
}

func (l *loop) run(ctx context.Context) {
	defer l.running.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	l.running.Go(func() {
		_, _ = l.Watch.Run(ctx, agent.WatchInput{Show: func(update agent.WatchUpdate) { //nolint:errcheck // it ends only when ctx does
			l.tell(ctx, func() { l.listed(ctx, update) })
		}})
	})
	var due <-chan time.Time
	again := time.NewTicker(lookAgain)
	defer again.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case event := <-l.events:
			event()
			if due == nil {
				due = time.After(settle)
			}
		case <-again.C:
			l.wake(ctx)
		case <-due:
			due = nil
			l.wake(ctx)
		}
	}
}

func (l *loop) tell(ctx context.Context, event func()) {
	select {
	case <-ctx.Done():
	case l.events <- event:
	}
}

func (l *loop) listed(ctx context.Context, update agent.WatchUpdate) {
	l.agents = update.Agents
	switch answering := update.Waking.Hub == ng.HubAnswering; {
	case answering && l.closeHub == nil:
		watching, stop := context.WithCancel(ctx)
		l.closeHub = stop
		l.running.Go(func() { l.watchHub(watching) })
	case !answering && l.closeHub != nil:
		l.closeHub()
		l.closeHub, l.pending = nil, nil
	}
}

// watchHub keeps one watch of the hub open, and opens it again each time it ends, until ctx does.
func (l *loop) watchHub(ctx context.Context) {
	for ctx.Err() == nil {
		err := l.Messages.WatchMessages(ctx, l.Hub, func(pending []ng.PendingMessages) {
			l.tell(ctx, func() {
				// What a hub that is down since said no longer counts.
				if ctx.Err() == nil {
					l.pending, l.lastFailure = pending, ""
				}
			})
		})
		if ctx.Err() != nil {
			return
		}
		l.tell(ctx, func() {
			if failure := err.Error(); failure != l.lastFailure {
				l.lastFailure = failure
				l.Log.Warn("the hub's messages cannot be watched; trying again", "error", err)
			}
		})
		select {
		case <-ctx.Done():
		case <-time.After(openAgain):
		}
	}
}

// wake starts a wake of each agent that is to be woken now, side by side, since Docker can hang on one.
func (l *loop) wake(ctx context.Context) {
	now := l.Now()
	planned := ng.PlanWakes(l.Hub.Container, ng.WakeSnapshot{Agents: l.agents, Pending: l.pending, Woken: l.woken, Now: now})
	// A hold lasts only while its agent would be woken if it could.
	maps.DeleteFunc(l.holds, func(target string, _ ng.WakeHold) bool {
		return !l.waking[target] && !slices.ContainsFunc(planned, func(w ng.Wake) bool { return w.Agent.Target == target && !w.Typed })
	})
	l.saveHolds(ctx)
	for _, wake := range planned {
		target := wake.Agent.Target
		if l.waking[target] || now.Before(l.tryAfter[target]) {
			continue
		}
		l.waking[target] = true
		l.running.Go(func() {
			result, err := l.Wake.Run(ctx, agent.WakeInput{Wake: wake})
			l.tell(ctx, func() { l.woke(ctx, wake, result, err) })
		})
	}
}

func (l *loop) woke(ctx context.Context, wake ng.Wake, result agent.WakeResult, err error) {
	target := wake.Agent.Target
	delete(l.waking, target)
	delete(l.tryAfter, target)
	if err != nil {
		l.tryAfter[target] = l.Now().Add(lookAgain)
		if l.isListed(wake.Agent) {
			l.Log.Warn("an agent could not be woken; trying again", "agent", target, "error", err)
		}
	}
	if result.Typed {
		woken := ng.Woken{Created: wake.Agent.Created, At: l.Now()}
		if err != nil {
			woken.Untold = wake.Newest
		}
		l.woken[target] = woken
		if !wake.Typed {
			l.Log.Info("woke an agent", "agent", target)
		}
	}
	held, before := l.holds[target]
	switch {
	case result.Held == "":
		delete(l.holds, target)
	case !before || held.Reason != result.Held || !held.Created.Equal(wake.Agent.Created):
		l.holds[target] = ng.WakeHold{Target: target, Created: wake.Agent.Created, Reason: result.Held, Since: l.Now()}
		l.Log.Info("an agent is not woken yet", "agent", target, "reason", string(result.Held))
	}
	if result.Held != "" {
		l.tryAfter[target] = l.Now().Add(lookAgain)
	}
	l.saveHolds(ctx)
}

// isListed is false for an agent that was removed or stopped while it was woken, which is no failure.
func (l *loop) isListed(woken ng.ListedAgent) bool {
	return slices.ContainsFunc(l.agents, func(a ng.ListedAgent) bool {
		return a.Target == woken.Target && a.Created.Equal(woken.Created) && a.State != ng.AgentStopped && a.State != ng.AgentFailed
	})
}

// saveHolds writes the holds when they changed. Waking agents does not wait on them, so a failure is only logged.
func (l *loop) saveHolds(ctx context.Context) {
	holds := slices.SortedFunc(maps.Values(l.holds), func(a, b ng.WakeHold) int { return a.Since.Compare(b.Since) })
	if slices.Equal(holds, l.saved) {
		return
	}
	if err := l.Holds.SaveWakeHolds(ctx, l.Hub.Container, holds); err != nil {
		l.Log.Warn("ng ls cannot be told which agents are not woken yet", "error", err)
		return
	}
	l.saved = holds
}
