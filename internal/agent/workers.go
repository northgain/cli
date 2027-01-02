package agent

import (
	"context"
	"fmt"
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
	shown := make([]ng.WorkerShown, len(team))
	var reads sync.WaitGroup
	for i, worker := range team {
		reads.Go(func() { shown[i] = w.show(ctx, worker) })
	}
	reads.Wait()
	// An agent the user made under a worker's name while it was read is not the orchestrator's to read.
	now, _, err := w.List.agents(ctx)
	if err != nil {
		return WorkersResult{}, err
	}
	for i, worker := range ng.TeamOf(in.For.Orchestrator, in.Known, now) {
		if worker.Listed == nil {
			shown[i] = worker.Shown()
		}
	}
	room, diagnostics := w.room(ctx, containers)
	return WorkersResult{Team: ng.TeamShown{Workers: shown, MayStart: room}, Diagnostics: diagnostics}, nil
}

// room is how many more workers may start, as an orchestrator's start counts them, and nil with a warning when ng cannot tell.
func (w Workers) room(ctx context.Context, containers []ng.AgentContainer) (*int, []ng.Diagnostic) {
	starting, err := w.Starts.StartsHeld(ctx)
	if err == nil {
		var settings ng.AgentSettings
		if settings, _, err = readSettings(ctx, w.Settings, nil); err == nil {
			room := ng.CountWorkers("", containers, starting).Room(settings.MaxWorkers)
			return &room, nil
		}
	}
	return nil, []ng.Diagnostic{{
		Severity: ng.SeverityWarning, Reason: ng.ReasonCheckFailed, Summary: "ng could not tell how many more workers may start", Detail: ng.Printable(err.Error()),
	}}
}

func (w Workers) show(ctx context.Context, worker ng.TeamWorker) ng.WorkerShown {
	shown := worker.Shown()
	if worker.Listed == nil {
		return shown
	}
	ctx, cancel := context.WithTimeout(ctx, mostReading)
	defer cancel()
	secrets, err := w.Secrets.GivenSecrets(ctx, worker.Listed.Container(), ng.SecretEnv(w.Harnesses...))
	if err != nil {
		// Without its secrets nothing it wrote can be redacted.
		shown.Unread = "ng could not read what it is blocked on, nor its branches"
		return shown
	}
	var repos []ng.WorkerRepo
	for _, clone := range worker.Listed.Clones() {
		repo := ng.WorkerRepo{Repo: clone.Repo.Name}
		if repo.CloneHead, err = w.Heads.CloneHead(ctx, worker.Listed.Container(), clone.Dir); err != nil {
			repo.Unread = fmt.Sprintf("ng could not read what %s has checked out", clone.Repo.Name)
		}
		repos = append(repos, repo)
	}
	return shown.RedactedWith(worker.Listed.Message, repos, secrets)
}
