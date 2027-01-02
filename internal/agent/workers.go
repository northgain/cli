package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/northgain/cli/internal/ng"
)

// Heads reads what a clone in an agent's container has checked out, whether the container runs or not.
type Heads interface {
	CloneHead(ctx context.Context, container, dir string) (ng.CloneHead, error)
}

// Starts knows every worker whose start Reservations holds.
type Starts interface {
	StartsHeld(ctx context.Context) ([]string, error)
}

// Workers reads how each worker of an orchestrator is doing, and how many more may start, without starting, waking or typing to any.
type Workers struct {
	List     List
	Heads    Heads
	Secrets  GivenSecrets
	Settings Settings
	Starts   Starts
	Requests Requests
	Hub      ng.Hub
	Owners   Owners
	// Harnesses is every harness ng supports, each of whose logins is redacted.
	Harnesses []ng.Harness
}

// WorkersInput is the orchestrator's request, and whose each worker is, as the hub last said.
type WorkersInput struct {
	For   ng.HubRequest
	Known []ng.HubWorker
}

// WorkersResult is the orchestrator's workers, safe to show it.
type WorkersResult struct {
	Team ng.TeamShown
	// Diagnostics is why they were not read, or a warning of what could not be.
	Diagnostics []ng.Diagnostic
}

// Run reads every worker side by side, each within its own time, so one that Docker hangs on never hides the others.
func (w Workers) Run(ctx context.Context, in WorkersInput) (WorkersResult, error) {
	standing, err := begin(ctx, w.Requests, w.Hub, in.For, ng.WorkerRun{})
	if err != nil {
		return WorkersResult{}, err
	}
	if refused := standing.Refused(in.For, ng.Agent{}, false); refused != nil {
		return WorkersResult{Diagnostics: listed(refused)}, nil
	}
	// Read before the containers are listed, so a start that ends in between is counted in one of the two.
	starting, unknown := w.Starts.StartsHeld(ctx)
	agents, containers, err := w.List.agents(ctx)
	if err != nil {
		return WorkersResult{}, err
	}
	var own []ng.ListedAgent
	for _, worker := range ng.TeamOf(in.For.Orchestrator, in.Known, agents) {
		if worker.Listed != nil {
			own = append(own, *worker.Listed)
		}
	}
	team := ng.TeamOf(in.For.Orchestrator, in.Known, w.List.read(ctx, own))
	shown, failed := make([]ng.WorkerShown, len(team)), make([]error, len(team))
	var reads sync.WaitGroup
	for i, worker := range team {
		reads.Go(func() { shown[i], failed[i] = w.show(ctx, worker) })
	}
	reads.Wait()
	// An agent the user made under a worker's name while it was read is not the orchestrator's to read.
	now, _, err := w.List.agents(ctx)
	if err != nil {
		return WorkersResult{}, err
	}
	for i, worker := range ng.TeamOf(in.For.Orchestrator, in.Known, now) {
		if worker.Listed == nil {
			shown[i], failed[i] = worker.Shown(nil, nil), nil
		}
	}
	// A worker the user took back while it was read is not the orchestrator's to see.
	owned, err := w.Owners.HubWorkers(ctx, w.Hub)
	if err != nil {
		return WorkersResult{}, fmt.Errorf("%w: %w", ErrHubUnreached, err)
	}
	result := WorkersResult{Team: ng.TeamShown{Workers: []ng.WorkerShown{}}}
	for i, worker := range team {
		if !slices.ContainsFunc(owned, func(o ng.HubWorker) bool { return o.Target == worker.Target && o.Orchestrator == in.For.Orchestrator }) {
			continue
		}
		result.Team.Workers = append(result.Team.Workers, shown[i])
		if failed[i] != nil {
			result.Diagnostics = append(result.Diagnostics, notAllRead("ng could not read all of worker "+worker.Target, failed[i]))
		}
	}
	var settings ng.AgentSettings
	if unknown == nil {
		settings, _, unknown = readSettings(ctx, w.Settings, nil)
	}
	if unknown != nil {
		result.Diagnostics = append(result.Diagnostics, notAllRead("ng could not tell how many more workers may start", unknown))
		return result, nil
	}
	room := ng.CountWorkers("", containers, starting).Room(settings.MaxWorkers)
	result.Team.MayStart = &room
	return result, nil
}

func notAllRead(summary string, err error) ng.Diagnostic {
	return ng.Diagnostic{Severity: ng.SeverityWarning, Reason: ng.ReasonCheckFailed, Summary: summary, Detail: ng.Printable(err.Error())}
}

// show is the worker as its orchestrator sees it, and why any of it could not be read.
func (w Workers) show(ctx context.Context, worker ng.TeamWorker) (ng.WorkerShown, error) {
	if worker.Listed == nil {
		return worker.Shown(nil, nil), nil
	}
	asking, cancel := context.WithTimeout(ctx, mostReading)
	defer cancel()
	secrets, err := w.Secrets.GivenSecrets(asking, worker.Listed.Container(), ng.SecretEnv(w.Harnesses...))
	if err != nil {
		return worker.ShownUnread(), err
	}
	var failed []error
	if unread := worker.Listed.Unread; unread != nil {
		failed = append(failed, errors.New(unread.Summary+": "+unread.Detail))
	}
	var repos []ng.WorkerRepo
	for _, clone := range worker.Listed.Clones() {
		repo := ng.WorkerRepo{Repo: clone.Repo.Name}
		if repo.CloneHead, err = w.head(ctx, worker.Listed.Container(), clone.Dir); err != nil {
			repo.Unread = "ng could not read what it has checked out"
			failed = append(failed, err)
		}
		repos = append(repos, repo)
	}
	return worker.Shown(repos, secrets), redacted(errors.Join(failed...), secrets)
}

// head has a time of its own, so a worker with many clones on a slow Docker has each of them read.
func (w Workers) head(ctx context.Context, container, dir string) (ng.CloneHead, error) {
	ctx, cancel := context.WithTimeout(ctx, mostReading)
	defer cancel()
	return w.Heads.CloneHead(ctx, container, dir) //nolint:wrapcheck // the adapter names the container
}
