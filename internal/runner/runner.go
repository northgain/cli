// Package runner is the ng run loop: it hears of messages in the hub and wakes the agents they are for, chases those that are not closed, and carries out what orchestrators request.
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
)

// ErrRuns is returned when another ng run already runs for the same hub.
var ErrRuns = errors.New("ng run is already running, and only one runs at a time")

// ErrOutdated is returned once a newer ng made the hub again, which this one cannot serve.
var ErrOutdated = errors.New("the hub is a newer ng's than this ng run: update ng if it is older, then run ng setup")

// ErrReplaced is returned once another program is where this ng run's was, so that launchd, which starts an ng run that fails again, starts the new one.
var ErrReplaced = errors.New("another ng was installed in place of this ng run's: launchd starts it, or start ng run again")

// Work tells of every agent with messages it has not read, every message neither closed nor reported and every open request, at once and on each change, until ctx ends or the hub stops.
type Work interface {
	WatchWork(ctx context.Context, hub ng.Hub, show func(ng.HubWork)) error
}

// Locks takes the lock that lets one runner run for each hub.
type Locks interface {
	TakeRunner(ctx context.Context, hub string) (io.Closer, bool, error)
}

// Holds keeps which agents are not woken yet, for ng ls and the screen.
type Holds interface {
	SaveWakeHolds(ctx context.Context, hub string, holds []ng.WakeHold) error
}

// Program is the file this ng run was started from.
type Program interface {
	// Replaced reports whether another program is there now.
	Replaced(ctx context.Context) (bool, error)
}

// Runner wakes the agents of one hub, chases the messages they do not close, and carries out its orchestrators' requests.
type Runner struct {
	Hub       ng.Hub
	Watch     agent.Watch
	Wake      agent.Wake
	Work      Work
	Start     agent.Start
	Stop      agent.Stop
	Remove    agent.Remove
	Workers   agent.Workers
	Logs      agent.Logs
	Diff      agent.Diff
	Children  agent.Children
	Requests  Requests
	Locks     Locks
	Holds     Holds
	Reports   Reports
	Sightings Sightings
	Program   Program
	// Settings says whether requests wait for the user.
	Settings agent.Settings
	Log      *slog.Logger
	Now      func() time.Time
}

// Run wakes agents and carries out requests until ctx ends, and outlives the hub and Docker stopping and coming back. It ends by itself only once the hub is a newer ng's or its own program was replaced. It calls running once it is the one runner.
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
	l := loop{Runner: r, events: make(chan func()), woken: map[string]ng.Woken{}, waking: map[string]context.CancelFunc{}, tryAfter: map[string]time.Time{}, failures: map[string]string{}, holds: map[string]ng.WakeHold{}, jobs: map[string]*job{}}
	return l.run(ctx)
}

// loop is what the runner knows. Only run's own goroutine touches it: every other one sends what it found as a func for run to call.
type loop struct {
	Runner
	running sync.WaitGroup
	events  chan func()

	agents   []ng.ListedAgent
	pending  []ng.PendingMessages
	unclosed []ng.UnclosedMessage
	// heard means the hub said what is pending and unclosed since its watch was opened. Nothing is done from what an ended watch said, which may be done since.
	heard bool
	woken map[string]ng.Woken
	// waking ends the wake under way of each agent that has one, and tryAfter when one that was held or failed is tried again.
	waking   map[string]context.CancelFunc
	tryAfter map[string]time.Time
	holds    map[string]ng.WakeHold
	saved    []ng.WakeHold
	// sightings is how receivers of an unclosed message were seen to stand, and savedSightings what was last saved of it, at sightingsSavedAt.
	sightings        []ng.Sighting
	savedSightings   []ng.Sighting
	sightingsSavedAt time.Time
	// reporting means a goroutine is having the hub report messages.
	reporting bool
	// openKeys is the key of each open request, oldest first, and jobs how far this runner got with each.
	openKeys []string
	// approvals is each open request that waits for the user.
	approvals []ng.Approval
	jobs      map[string]*job
	// workers is whose each worker is, as the hub last said.
	workers []ng.HubWorker
	// closeHub ends the watch of the hub, and is nil while the hub does not answer.
	closeHub context.CancelFunc
	// failures is the last failure logged of each agent, and of each thing that is not one, so one that goes on is said once.
	failures map[string]string
	outdated bool
}

func (l *loop) run(ctx context.Context) error {
	defer l.running.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	l.readSightings(ctx)
	l.running.Go(func() {
		_, _ = l.Watch.Run(ctx, agent.WatchInput{Show: func(update agent.WatchUpdate) { //nolint:errcheck // it ends only when ctx does
			l.tell(ctx, func() { l.listed(ctx, update) })
		}})
	})
	var due <-chan time.Time
	again := time.NewTicker(lookAgain)
	defer again.Stop()
	for !l.outdated {
		select {
		case <-ctx.Done():
			return nil
		case event := <-l.events:
			event()
			if due == nil {
				due = time.After(settle)
			}
		case <-again.C:
			replaced, err := l.Program.Replaced(ctx)
			if replaced {
				return ErrReplaced
			}
			l.failed(ofProgram, "ng run cannot tell whether its program was replaced; trying again", err)
			l.watchReceivers(ctx)
			l.wake(ctx)
			l.report(ctx)
			l.carryOut(ctx)
		case <-due:
			due = nil
			l.wake(ctx)
		}
	}
	return ErrOutdated
}

func (l *loop) tell(ctx context.Context, event func()) {
	select {
	case <-ctx.Done():
	case l.events <- event:
	}
}

func (l *loop) listed(ctx context.Context, update agent.WatchUpdate) {
	l.agents = update.Agents
	var unlisted error
	if update.Problem != nil {
		unlisted = errors.New(update.Problem.Summary + ": " + update.Problem.Detail)
	}
	l.failed(ofDocker, "no agent can be woken while Docker does not list them; trying again", unlisted)
	l.outdated = slices.ContainsFunc(update.Waking.Problems, func(d ng.Diagnostic) bool { return d.Reason == ng.ReasonOutdated })
	switch answering := update.Waking.Hub == ng.HubAnswering; {
	case answering && l.closeHub == nil:
		watching, stop := context.WithCancel(ctx)
		l.closeHub = stop
		l.running.Go(func() { l.watchHub(watching, ctx) })
	case !answering && l.closeHub != nil:
		l.closeHub()
		l.closeHub, l.pending, l.unclosed, l.workers, l.heard = nil, nil, nil, nil, false
	}
}

// watchHub keeps one watch of the hub open, and opens it again each time it ends, until ctx does. What it hears of runs on in running, which outlives the hub.
func (l *loop) watchHub(ctx, running context.Context) {
	watch := func(ctx context.Context) error {
		return l.Work.WatchWork(ctx, l.Hub, func(work ng.HubWork) {
			l.tell(ctx, func() {
				// What a hub that is down since said no longer counts.
				if ctx.Err() == nil {
					l.pending, l.unclosed, l.workers, l.heard = work.Pending, work.Unclosed, work.Workers, true
					l.endNeedless()
					l.failed(ofHub, "", nil)
					l.listedRequests(running, work.Requests, work.Approvals)
				}
			})
		})
	}
	agent.KeepWatching(ctx, watch, func(err error) {
		l.tell(ctx, func() {
			if ctx.Err() == nil {
				l.heard = false
			}
			l.failed(ofHub, "the hub's messages and requests cannot be watched; trying again", err)
		})
	})
}

// endNeedless ends each wake under way for an agent that meanwhile read and closed what it was for by itself.
func (l *loop) endNeedless() {
	found := l.wakeSnapshot()
	for target, stop := range l.waking {
		if !found.StillDue(target) {
			stop()
		}
	}
}

func (l *loop) wakeSnapshot() ng.WakeSnapshot {
	return ng.WakeSnapshot{Agents: l.agents, Pending: l.pending, Unclosed: l.unclosed, Woken: l.woken, Now: l.Now()}
}

// The failures that are not an agent's, which no agent can be named.
const (
	ofHub       = "/hub"
	ofHolds     = "/holds"
	ofDocker    = "/docker"
	ofProgram   = "/program"
	ofSightings = "/sightings"
	ofReports   = "/reports"
	// ofRead comes before what was read and of whom.
	ofRead = "/read/"
)

// mostSaid is how many characters of a failure are logged. launchd keeps the log for good, and an agent can choose the words of its own failures.
const mostSaid = 500

// failed logs a failure of what once, until it changes or what works again. A nil err is what working.
func (l *loop) failed(what, says string, err error, with ...any) {
	if err == nil {
		delete(l.failures, what)
		return
	}
	if said := ng.CutLine(err.Error(), mostSaid); l.failures[what] != said {
		l.failures[what] = said
		l.Log.Warn(says, append(with, "error", said)...)
	}
}

// wake starts a wake of each agent that is to be woken now, side by side, since Docker can hang on one.
func (l *loop) wake(ctx context.Context) {
	found := l.wakeSnapshot()
	now, planned := found.Now, ng.PlanWakes(l.Hub.Container, found)
	// A hold lasts only while its agent would be woken if it could.
	maps.DeleteFunc(l.holds, func(target string, _ ng.WakeHold) bool {
		return l.waking[target] == nil && !slices.ContainsFunc(planned, func(w ng.Wake) bool { return w.Agent.Target == target && !w.Sent })
	})
	l.saveHolds(ctx)
	if !l.heard {
		return
	}
	for _, wake := range planned {
		target := wake.Agent.Target
		if l.waking[target] != nil || now.Before(l.tryAfter[target]) {
			continue
		}
		waking, stop := context.WithCancel(ctx)
		l.waking[target] = stop
		l.running.Go(func() {
			defer stop()
			result, err := l.Wake.Run(waking, agent.WakeInput{Wake: wake})
			l.tell(ctx, func() { l.woke(ctx, wake, result, err) })
		})
	}
}

func (l *loop) woke(ctx context.Context, wake ng.Wake, result agent.WakeResult, err error) {
	target := wake.Agent.Target
	delete(l.waking, target)
	delete(l.tryAfter, target)
	if errors.Is(err, context.Canceled) && !result.Sent {
		err = nil
	}
	says := "an agent could not be woken; trying again"
	if result.Sent {
		says = "an agent was woken, and the hub could not be told; trying again"
	}
	if err == nil || l.isListed(wake.Agent) {
		l.failed(target, says, err, "agent", target)
		if err != nil && !result.Sent {
			result.Held = ng.HeldByFailure
		}
	}
	if result.Sent {
		woken := ng.Woken{Created: wake.Agent.Created, At: l.Now()}
		if err != nil {
			woken.Untold = wake.WakeFor
		}
		l.woken[target] = woken
		if !wake.Sent {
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
	if err != nil || result.Held != "" {
		l.tryAfter[target] = l.Now().Add(lookAgain)
	}
	l.saveHolds(ctx)
}

// isListed is false for an agent that was removed or stopped while it was woken, which is no failure.
func (l *loop) isListed(woken ng.ListedAgent) bool {
	return slices.ContainsFunc(l.agents, func(a ng.ListedAgent) bool {
		return a.Target == woken.Target && a.Created.Equal(woken.Created) && !a.State.Down()
	})
}

// saveHolds writes the holds when they changed. Waking agents does not wait on them, so a failure is only logged.
func (l *loop) saveHolds(ctx context.Context) {
	holds := slices.SortedFunc(maps.Values(l.holds), func(a, b ng.WakeHold) int { return a.Since.Compare(b.Since) })
	if slices.Equal(holds, l.saved) {
		return
	}
	err := l.Holds.SaveWakeHolds(ctx, l.Hub.Container, holds)
	l.failed(ofHolds, "ng ls cannot be told which agents are not woken yet; trying again", err)
	if err == nil {
		l.saved = holds
	}
}
