package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Watcher says when an agent may have changed. Each watch calls changed until ctx ends or it can watch no longer, and returns why.
type Watcher interface {
	WatchAgents(ctx context.Context, changed func()) error
	WatchActivity(ctx context.Context, container string, changed func()) error
	Probe(ctx context.Context) (ng.Probe, error)
}

const (
	// burst is how long a change waits for others, so that many at once are one read.
	burst = 100 * time.Millisecond
	// tryAgain is how long Docker is left alone after it failed.
	tryAgain = time.Second
	// mostListing is how long Docker may take to list the containers before it counts as not answering.
	mostListing = 10 * time.Second
	// Nothing tells of the runner starting or ending, or of an edit of the settings file, so both are looked at this often.
	lookEvery = 2 * time.Second
)

// errReadAgain asks for another read of an agent. What was wrong is in the agent itself.
var errReadAgain = errors.New("the agent was not read")

// errNotYet is why an agent shown before its first read has no status.
var errNotYet = errors.New("docker has not answered yet")

// Watch lists every agent, and shows them again whenever one changes.
type Watch struct {
	List    List
	Changes Watcher
	// Settings says the limit on workers, and is nil for a caller that does not ask for it, as the runner itself.
	Settings Settings
	// Teams says whose each worker is and which requests wait for the user, and is nil for a caller that does not ask for it.
	Teams Teams
}

// Teams tells of what the hub holds, whose each worker is and which requests wait for the user among it, at once and on each change, until ctx ends or the hub stops.
type Teams interface {
	WatchWork(ctx context.Context, hub ng.Hub, show func(ng.HubWork)) error
}

// WatchInput is who is told of the agents. Show is called with each list, one at a time.
type WatchInput struct {
	Show func(WatchUpdate)
}

// WatchUpdate is every agent as it is now, in List's order.
type WatchUpdate struct {
	Agents []ng.ListedAgent
	// Problem is nil unless the agents could not be listed. Agents is then as last listed when Docker still answers, and empty when it does not.
	Problem *ng.Diagnostic
	// Waking is whether a message wakes them, and its hub is ng.HubUnknown while the agents cannot be listed.
	Waking ng.WakingReport
	// Cap is nil while the workers cannot be counted or the settings file does not say their limit.
	Cap *ng.WorkerCap
	// Workers is whose each worker is, and WorkersKnown whether the hub says it.
	Workers      []ng.HubWorker
	WorkersKnown bool
	// Approvals is each request that waits for the user, oldest first, and is empty while the hub does not say.
	Approvals []ng.Approval
}

// WatchResult is empty: all a watch finds is shown while it runs.
type WatchResult struct{}

// Run watches until ctx ends, and outlives Docker stopping and coming back.
// Each agent is read by itself, so one that Docker hangs on holds up no other.
func (w Watch) Run(ctx context.Context, in WatchInput) (WatchResult, error) {
	state := watchState{Watch: w, updates: make(chan watchedList), read: make(chan ng.ListedAgent), looks: make(chan look), teams: make(chan func()), runningAgents: map[string]*watchedAgent{}}
	// Cancelled first, so nothing it waits for goes on.
	defer state.running.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	state.looked = w.look(ctx)
	state.running.Go(func() { onEachChange(ctx, w.Changes.WatchAgents, state.list) })
	first := state.looked
	state.running.Go(func() { state.keepLooking(ctx, first) })

	var deadline <-chan time.Time
	listed, late := false, false
	for {
		select {
		case <-ctx.Done():
			return WatchResult{}, fmt.Errorf("watch the agents: %w", ctx.Err())
		case update := <-state.updates:
			if update.problem != nil && update.problem.Reason == ng.ReasonListFailed {
				update.agents, update.hub, update.workers = state.last.agents, state.last.hub, state.last.workers
			}
			state.last, listed = update, true
			state.follow(ctx)
			state.followTeams(ctx)
		case heard := <-state.teams:
			heard()
		case agent := <-state.read:
			state.found(agent)
		case state.looked = <-state.looks:
		case <-deadline:
			late = true
		}
		if !listed {
			continue
		}
		update, whole := state.update()
		switch {
		case whole:
			deadline, late = nil, false
		case deadline == nil:
			deadline = time.After(tryAgain)
		}
		if whole || late {
			in.Show(update)
		}
	}
}

// watchState is what a Watch found. Only Run's own goroutine touches last, looked, runningAgents, workers and closeTeams.
type watchState struct {
	Watch
	running       sync.WaitGroup
	updates       chan watchedList
	read          chan ng.ListedAgent
	looks         chan look
	last          watchedList
	looked        look
	runningAgents map[string]*watchedAgent
	// teams carries what a watch of the hub heard, as a func for Run to call.
	teams        chan func()
	workers      []ng.HubWorker
	workersKnown bool
	approvals    []ng.Approval
	// closeTeams ends the watch of whose each worker is, and is nil while the hub does not answer.
	closeTeams context.CancelFunc
}

// look is what nothing tells of a change in, so ng looks again and again.
type look struct {
	runner ng.RunnerFound
	// maxWorkers is 0 while ng cannot tell, since a limit is at least 1.
	maxWorkers int
}

func (l look) same(other look) bool {
	return l.maxWorkers == other.maxWorkers && l.runner.Same(other.runner)
}

type watchedList struct {
	agents  []ng.ListedAgent
	problem *ng.Diagnostic
	hub     ng.HubReport
	// workers is nil until Docker listed them.
	workers *int
}

type watchedAgent struct {
	stop context.CancelFunc
	// created tells an agent made again under the same name from the one before it, whose status is not its own.
	created time.Time
	// doing is nil until the agent was read.
	doing *ng.ListedAgent
}

func (w *watchState) found(read ng.ListedAgent) {
	known := w.runningAgents[read.Container()]
	if known == nil || !known.created.Equal(read.Created) {
		return
	}
	// A blocked agent stays blocked when a read fails. Any other status could hide a question asked since, so it is not kept.
	if read.Unread != nil && known.doing != nil && known.doing.State == ng.AgentBlocked {
		read.Activity = known.doing.Activity
	}
	known.doing = &read
}

func (w *watchState) list(ctx context.Context) error {
	listing, cancel := context.WithTimeout(ctx, mostListing)
	defer cancel()
	agents, containers, err := w.List.agents(listing)
	hub := w.List.Waking.Hub
	update := watchedList{agents: agents, hub: ng.HubReport{Container: hub.Container, State: ng.HubUnknown}}
	if err == nil {
		update.hub = hub.Report(hub.Found(containers))
		workers := len(ng.WorkersUp(containers))
		update.workers = &workers
	} else {
		problem := w.problem(ctx, err)
		update.problem = &problem
	}
	send(ctx, w.updates, update)
	return err
}

// prober asks Docker whether it answers.
type prober interface {
	Probe(ctx context.Context) (ng.Probe, error)
}

// probe gives Docker as long as a list may take, so a Docker that hangs reads as one that does not answer.
func probe(ctx context.Context, docker prober) ng.Probe {
	asking, cancel := context.WithTimeout(ctx, mostReading)
	defer cancel()
	found, err := docker.Probe(asking)
	return ng.ProbeOf(found, err, mostReading)
}

// problem blames Docker only when Docker does not answer a simpler question either.
func (w *watchState) problem(ctx context.Context, failure error) ng.Diagnostic {
	found := probe(ctx, w.Changes)
	problem := ng.CheckDocker(found).Diagnostic
	if found.State == ng.ProbeWorking {
		problem = ng.Diagnostic{Severity: ng.SeverityError, Reason: ng.ReasonListFailed, Summary: "ng could not list the agents", Detail: failure.Error()}
	}
	problem.Detail = ng.Printable(problem.Detail)
	return problem
}

func (w *watchState) follow(ctx context.Context) {
	runs := map[string]bool{}
	for _, agent := range w.last.agents {
		container := agent.Container()
		if agent.State != ng.AgentRunning {
			continue
		}
		runs[container] = true
		if known := w.runningAgents[container]; known != nil {
			if known.created.Equal(agent.Created) {
				continue
			}
			known.stop()
		}
		one, stop := context.WithCancel(ctx)
		w.runningAgents[container] = &watchedAgent{stop: stop, created: agent.Created}
		w.running.Go(func() { w.followOne(one, agent) })
	}
	for container, agent := range w.runningAgents {
		if !runs[container] {
			agent.stop()
			delete(w.runningAgents, container)
		}
	}
}

// followTeams keeps one watch of whose each worker is open while the hub answers.
func (w *watchState) followTeams(ctx context.Context) {
	if w.Teams == nil {
		return
	}
	switch answering := w.last.hub.State == ng.HubAnswering; {
	case answering && w.closeTeams == nil:
		watching, stop := context.WithCancel(ctx)
		w.closeTeams = stop
		var last ng.HubWork
		said := false
		heard := func(work ng.HubWork, says bool) {
			// The hub tells of each message and request too, and none of those is worth showing every agent again.
			if says == said && slices.Equal(work.Workers, last.Workers) && slices.Equal(work.Approvals, last.Approvals) {
				return
			}
			last, said = work, says
			send(watching, w.teams, func() {
				// What a hub that is down since said no longer counts.
				if watching.Err() == nil {
					w.workers, w.workersKnown, w.approvals = work.Workers, says, work.Approvals
				}
			})
		}
		w.running.Go(func() {
			KeepWatching(watching, func(ctx context.Context) error {
				return w.Teams.WatchWork(ctx, w.List.Waking.Hub, func(work ng.HubWork) { heard(work, true) })
			}, func(error) { heard(ng.HubWork{}, false) })
		})
	case !answering && w.closeTeams != nil:
		w.closeTeams()
		w.closeTeams, w.workers, w.workersKnown, w.approvals = nil, nil, false, nil
	}
}

func (w *watchState) followOne(ctx context.Context, agent ng.ListedAgent) {
	watch := func(ctx context.Context, changed func()) error {
		return w.Changes.WatchActivity(ctx, agent.Container(), changed)
	}
	onEachChange(ctx, watch, func(ctx context.Context) error {
		doing := w.List.doing(ctx, agent)
		if doing.Unread == nil {
			send(ctx, w.read, doing)
			return nil
		}
		// A container that is stopping cannot be read either, and the list says so before this does.
		pause(ctx, tryAgain)
		send(ctx, w.read, doing)
		return errReadAgain
	})
}

func (w *watchState) update() (update WatchUpdate, whole bool) {
	update, whole = WatchUpdate{Problem: w.last.problem, Workers: w.workers, WorkersKnown: w.workersKnown, Approvals: w.approvals}, true
	for _, agent := range w.last.agents {
		if known := w.runningAgents[agent.Container()]; known != nil {
			if known.doing == nil {
				whole = false
				agent = agent.NotRead(errNotYet)
			} else {
				agent.Activity, agent.Unread = known.doing.Activity, known.doing.Unread
			}
		}
		update.Agents = append(update.Agents, agent)
	}
	update.Waking = ng.ReportWaking(w.last.hub, w.looked.runner, update.Agents)
	if w.last.workers != nil && w.looked.maxWorkers > 0 {
		update.Cap = &ng.WorkerCap{Running: *w.last.workers, Limit: w.looked.maxWorkers}
	}
	return update, whole
}

func (w Watch) look(ctx context.Context) look {
	return look{runner: w.List.Waking.runner(ctx), maxWorkers: w.maxWorkers(ctx)}
}

// maxWorkers is 0 when the settings file is missing or cannot be read. No orchestrator's start passes then either, and its refusal says why.
func (w Watch) maxWorkers(ctx context.Context) int {
	if w.Settings == nil {
		return 0
	}
	settings, _, err := readSettings(ctx, w.Settings, nil)
	if err != nil {
		return 0
	}
	return settings.MaxWorkers
}

func (w *watchState) keepLooking(ctx context.Context, last look) {
	if w.List.Waking.Locks == nil && w.Settings == nil {
		return
	}
	for pause(ctx, lookEvery); ctx.Err() == nil; pause(ctx, lookEvery) {
		if found := w.look(ctx); !found.same(last) {
			last = found
			send(ctx, w.looks, found)
		}
	}
}

// onEachChange calls read now, again after each burst of changes watch tells of, and again soon after a read that failed, until ctx ends.
func onEachChange(ctx context.Context, watch func(ctx context.Context, changed func()) error, read func(context.Context) error) {
	changes := make(chan struct{}, 1)
	var running sync.WaitGroup
	defer running.Wait()
	running.Go(func() {
		changed := func() {
			select {
			case changes <- struct{}{}:
			default: // One read is already due, and it will see this change too.
			}
		}
		// What was missed between two watches counts as a change, and the read that follows meets the same problem and says so.
		KeepWatching(ctx, func(ctx context.Context) error { return watch(ctx, changed) }, func(error) { changed() })
	})
	for ctx.Err() == nil {
		var again <-chan time.Time
		if err := read(ctx); err != nil {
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

// KeepWatching starts watch again each time it ends, after a pause, until ctx does. ended is told why each one ended.
func KeepWatching(ctx context.Context, watch func(context.Context) error, ended func(error)) {
	for ctx.Err() == nil {
		err := watch(ctx)
		if ctx.Err() == nil {
			ended(err)
		}
		pause(ctx, tryAgain)
	}
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func send[T any](ctx context.Context, to chan<- T, value T) {
	select {
	case <-ctx.Done():
	case to <- value:
	}
}
