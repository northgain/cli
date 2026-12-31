// Package service starts, stops and restarts the shared services agents use.
package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/northgain/cli/internal/ng"
)

const (
	defaultPoll = time.Second
	// defaultReadyLimit is far more than a stock image takes to set up its data the first time.
	defaultReadyLimit = 2 * time.Minute
)

// Checkout is how the repo of a folder on this Mac, and the copies of its services, are found, the way ng check finds them:
// the .ng files below a folder, a service.toml read strictly, and where each checkout was cloned from.
type Checkout struct {
	Tree     Tree
	Settings Settings
	Git      Git
}

// Tree is the folders on this Mac.
type Tree interface {
	// NgFiles reads every file of every .ng below root, by the checkout it is in, and lists each place it could not read.
	NgFiles(ctx context.Context, root string) (ng.CheckoutsFound, error)
	// CheckoutTop is the top of the checkout dir is in, and is empty when it is in none.
	CheckoutTop(ctx context.Context, dir string) (string, error)
}

// Git reads where the checkout at dir was cloned from.
type Git interface {
	// CheckoutOrigin is empty when dir is not the top of a clone or a worktree with an origin.
	CheckoutOrigin(ctx context.Context, dir string) (origin string, occupied bool, err error)
}

// Settings reads a service.toml strictly, refusing a service ng cannot use.
type Settings interface {
	Service(repo ng.Repo, file ng.RepoFile) (ng.Service, error)
}

// Locks holds one lock for each service.
type Locks interface {
	// TakeService reports false when another ng holds the service's lock and wait is false. Closing what it returns releases it.
	TakeService(ctx context.Context, service ng.Service, wait bool) (release io.Closer, taken bool, err error)
}

// Docker is what a run asks of Docker itself.
type Docker interface {
	// ServiceContainers lists the container of every repo's service named name, running or not.
	ServiceContainers(ctx context.Context, name string) ([]ng.AgentContainer, error)
	NetworkExists(ctx context.Context, name string) (bool, error)
	CreateNetwork(ctx context.Context, name string) error
	// ImageVolumes pulls image when it is not there, then says the paths it keeps its data in.
	ImageVolumes(ctx context.Context, image string) ([]string, error)
	CreateServiceVolume(ctx context.Context, service ng.Service, path string) error
}

// Containers is the services' containers.
type Containers interface {
	// FindService reports ng.ContainerMissing when no service has a container of the service's name. The labels say whose it is.
	FindService(ctx context.Context, service ng.Service) (ng.ContainerState, map[string]string, error)
	CreateServiceContainer(ctx context.Context, spec ng.ServiceSpec) error
	StartContainer(ctx context.Context, container string) error
	StopContainer(ctx context.Context, container string) error
	RemoveContainer(ctx context.Context, container string) error
}

// Inside is what a start does inside a service's container.
type Inside interface {
	CopyScript(ctx context.Context, container string, script []byte) error
	// ServiceReady reports whether the service's ng-service says ready.
	ServiceReady(ctx context.Context, container string) (bool, error)
}

// Users is the agents that use a service.
type Users interface {
	// ServiceUsers lists the running containers labelled as using the service.
	ServiceUsers(ctx context.Context, service ng.Service) ([]ng.AgentContainer, error)
}

// Asker is the person at the terminal, who confirms a stop.
type Asker interface {
	ConfirmStopService(ctx context.Context, question StopQuestion) (bool, error)
}

// StopQuestion is what the person is asked before a service that running agents use is stopped.
type StopQuestion struct {
	Service ng.Service
	Users   []ng.Agent
}

// Progress is told each step of a start as it runs.
type Progress interface {
	Planned(plan ng.ServicePlan)
	Began(action ng.ServiceAction)
	Ended(action ng.ServiceAction)
}

// Services is what every service use case works on.
type Services struct {
	Locks      Locks
	Docker     Docker
	Containers Containers
	Inside     Inside
	Users      Users
	// Poll is how often a start asks the service whether it is ready. Zero means every second.
	Poll time.Duration
	// ReadyLimit is how long a service may take to be ready. Zero means two minutes.
	ReadyLimit time.Duration
}

// Result is the service a run found, and what it did, filled in as far as the run got when it returns an error.
type Result struct {
	// Service is the one the run worked on: its name alone when no repo was found for it, and no image when it read no copy.
	Service ng.Service
	// From names the folder a start read it from.
	From string
	// Found means the service had a container when the run began.
	Found bool
	// Actions is what was applied.
	Actions []ng.ServiceAction
	// Users is the running agents that use the service a stop found running.
	Users    []ng.Agent
	Declined bool
	// Diagnostics is why the run stopped, and any warning on the way. It failed when one is an error.
	Diagnostics []ng.Diagnostic
}

// Failed reports whether a diagnostic stopped the run.
func (r Result) Failed() bool {
	return ng.Stopped(r.Diagnostics)
}

// runKind is which of the three use cases a run is.
type runKind int

const (
	starting runKind = iota
	stopping
	restarting
)

func (k runKind) stops() bool  { return k != starting }
func (k runKind) starts() bool { return k != stopping }

// run is what one of the three use cases asks.
type run struct {
	Kind runKind
	Dir  string
	Name string
	// Repo names the service's repo as the user did, and is empty for the repo Dir is in.
	Repo     string
	Yes      bool
	Ask      Asker
	Progress Progress
}

// run stops, starts or restarts the service. A start plans before anything changes, so a restart that could not start the service never stops it.
// A stop asks before it takes the lock, so a start, which runs unattended and so waits for the lock, never waits on a question no one answers.
func (s Services) run(ctx context.Context, checkout Checkout, r run) (result Result, err error) {
	result = Result{Service: ng.Service{Name: r.Name}}
	if ng.CheckServiceName(r.Name) != nil {
		return result, ng.NameError{What: "a service's name, such as postgres-18", Name: r.Name}
	}
	script, picked, err := s.pick(ctx, checkout, r, &result)
	if err != nil || !picked {
		return result, err
	}
	if r.Kind.stops() {
		confirmed, err := s.confirmStop(ctx, r, &result)
		if err != nil || !confirmed {
			return result, err
		}
	}
	release, taken, err := s.Locks.TakeService(ctx, result.Service, !r.Kind.stops())
	switch {
	case err != nil:
		return result, fmt.Errorf("lock: %w", err)
	case !taken:
		result.Diagnostics = append(result.Diagnostics, ng.HeldElsewhere(r.Name, "service"))
		return result, nil
	}
	defer unlock(release, &err)

	found, refused, err := s.find(ctx, result.Service, r.Kind)
	if err != nil || refused != nil {
		result.Diagnostics = append(result.Diagnostics, listed(refused)...)
		return result, err
	}
	result.Found = found.Container != ng.ContainerMissing
	plan := ng.ServicePlan{Service: result.Service}
	if r.Kind.stops() {
		if plan.Actions = ng.PlanServiceStop(found); len(plan.Actions) > 0 && !r.Yes {
			changed, err := s.usersChanged(ctx, result.Service, result.Users)
			switch {
			case err != nil:
				return result, err
			case changed && r.Ask == nil:
				return result, ng.ErrNoOneToAsk
			case changed:
				result.Diagnostics = append(result.Diagnostics, result.Service.UsersChanged())
				return result, nil
			}
		}
		found = found.Restarted()
	}
	if r.Kind.starts() {
		started, err := s.planStart(ctx, result.Service, found)
		if err != nil {
			return result, err
		}
		result.Diagnostics = append(result.Diagnostics, started.Warnings...)
		if started.Refused != nil {
			result.Diagnostics = append(result.Diagnostics, *started.Refused)
			return result, nil
		}
		plan.Actions, plan.Volumes = slices.Concat(plan.Actions, started.Actions), started.Volumes
	}
	if r.Progress != nil {
		r.Progress.Planned(plan)
	}
	return result, s.apply(ctx, applying{plan: plan, script: script, progress: r.Progress}, &result)
}

func unlock(release io.Closer, err *error) {
	if closeErr := release.Close(); closeErr != nil {
		*err = errors.Join(*err, fmt.Errorf("unlock: %w", closeErr))
	}
}

func listed(d *ng.Diagnostic) []ng.Diagnostic {
	if d == nil {
		return nil
	}
	return []ng.Diagnostic{*d}
}

// find reads the network only for a start, which makes it when it is missing. A container of the service's name that is another service's
// refuses a start, which needs the name, and is no container of this service to a stop.
func (s Services) find(ctx context.Context, service ng.Service, kind runKind) (ng.ServiceFound, *ng.Diagnostic, error) {
	var found ng.ServiceFound
	var err error
	found.Container, found.Labels, err = s.Containers.FindService(ctx, service)
	if err != nil {
		return ng.ServiceFound{}, nil, fmt.Errorf("snapshot: %w", err)
	}
	if taken := service.NameTaken(found.Labels); taken != nil {
		if kind.starts() {
			return ng.ServiceFound{}, taken, nil
		}
		return ng.ServiceFound{Container: ng.ContainerMissing}, nil, nil
	}
	if kind.starts() {
		if found.Network, err = s.Docker.NetworkExists(ctx, ng.AgentNetwork); err != nil {
			return ng.ServiceFound{}, nil, fmt.Errorf("snapshot: %w", err)
		}
	}
	return found, nil, nil
}

// planStart reads the image first when the plan needs what it declares, then plans again.
func (s Services) planStart(ctx context.Context, service ng.Service, found ng.ServiceFound) (ng.ServicePlan, error) {
	plan := ng.PlanServiceStart(service, found)
	if !plan.ReadImage {
		return plan, nil
	}
	volumes, err := s.Docker.ImageVolumes(ctx, service.Image)
	if err != nil {
		return ng.ServicePlan{}, fmt.Errorf("snapshot: %w", printable(ctx, err))
	}
	found.ImageRead, found.Volumes = true, volumes
	if plan = ng.PlanServiceStart(service, found); plan.ReadImage {
		return ng.ServicePlan{}, errors.New("plan: the start asked again for the image it had read")
	}
	return plan, nil
}

// confirmStop asks before a stop that running agents would feel, and reports false when the user declined, or when a restart finds the container is another service's.
// It runs before the lock, so no other run waits on the answer; run checks the users again once it holds the lock.
func (s Services) confirmStop(ctx context.Context, r run, result *Result) (bool, error) {
	found, refused, err := s.find(ctx, result.Service, r.Kind)
	if refused != nil {
		result.Diagnostics = append(result.Diagnostics, *refused)
		return false, nil
	}
	if err != nil || len(ng.PlanServiceStop(found)) == 0 {
		return err == nil, err
	}
	if result.Users, err = s.users(ctx, result.Service); err != nil {
		return false, err
	}
	switch {
	case len(result.Users) == 0, r.Yes:
		return true, nil
	case r.Ask == nil:
		return false, ng.ErrNoOneToAsk
	}
	confirmed, err := r.Ask.ConfirmStopService(ctx, StopQuestion{Service: result.Service, Users: result.Users})
	if err != nil {
		return false, fmt.Errorf("confirm the stop: %w", err)
	}
	result.Declined = !confirmed
	return confirmed, nil
}

// users is the running agents that use the service. A container whose labels are not an agent's is never named.
func (s Services) users(ctx context.Context, service ng.Service) ([]ng.Agent, error) {
	containers, err := s.Users.ServiceUsers(ctx, service)
	if err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	var users []ng.Agent
	for _, container := range containers {
		if listed, ok := container.Listed(); ok {
			users = append(users, listed.Agent)
		}
	}
	return users, nil
}

// usersChanged reports whether an agent uses the service now that was not among those the user was asked about.
func (s Services) usersChanged(ctx context.Context, service ng.Service, asked []ng.Agent) (bool, error) {
	users, err := s.users(ctx, service)
	if err != nil {
		return false, err
	}
	known := map[string]bool{}
	for _, agent := range asked {
		known[agent.Container()] = true
	}
	return slices.ContainsFunc(users, func(user ng.Agent) bool { return !known[user.Container()] }), nil
}

// applying is a plan, the ng-service its start copies in, and who is told each step. progress may be nil.
type applying struct {
	plan     ng.ServicePlan
	script   []byte
	progress Progress
}

// apply adds each action to the result once it is done, so a run that failed part way still says what it changed.
func (s Services) apply(ctx context.Context, a applying, result *Result) error {
	container := a.plan.Service.Container()
	for _, action := range a.plan.Actions {
		if a.progress != nil {
			a.progress.Began(action)
		}
		var err error
		switch action {
		case ng.ServiceCreateNetwork:
			err = s.Docker.CreateNetwork(ctx, ng.AgentNetwork)
		case ng.ServiceRemoveContainer:
			err = s.Containers.RemoveContainer(ctx, container)
		case ng.ServiceCreateVolume:
			for _, path := range a.plan.Volumes {
				if err = s.Docker.CreateServiceVolume(ctx, a.plan.Service, path); err != nil {
					break
				}
			}
		case ng.ServiceCreateContainer:
			err = s.Containers.CreateServiceContainer(ctx, ng.ServiceSpec{Service: a.plan.Service, Volumes: a.plan.Volumes})
		case ng.ServiceCopyScript:
			err = s.Inside.CopyScript(ctx, container, a.script)
		case ng.ServiceStartContainer:
			err = s.Containers.StartContainer(ctx, container)
		case ng.ServiceStopContainer:
			err = s.Containers.StopContainer(ctx, container)
		case ng.ServiceWaitForReady:
			var problem *ng.Diagnostic
			if problem, err = s.waitForReady(ctx, a.plan.Service); problem != nil {
				result.Diagnostics = append(result.Diagnostics, *problem)
				return nil
			}
		default:
			err = fmt.Errorf("unknown action %q", action)
		}
		if err != nil {
			return fmt.Errorf("apply: %w", printable(ctx, err))
		}
		result.Actions = append(result.Actions, action)
		if a.progress != nil {
			a.progress.Ended(action)
		}
	}
	return nil
}

// printable keeps what a service's container or registry wrote from driving the terminal.
// A cancelled run keeps its error whole, so it still ends as a cancel.
func printable(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return err
	}
	return errors.New(ng.Printable(err.Error()))
}

// waitForReady stops early when the container stops, and waits on while Docker's restart policy brings it back. A service that never gets ready is kept, since its log says why.
func (s Services) waitForReady(ctx context.Context, service ng.Service) (*ng.Diagnostic, error) {
	limit, poll := s.ReadyLimit, s.Poll
	if limit == 0 {
		limit = defaultReadyLimit
	}
	if poll == 0 {
		poll = defaultPoll
	}
	waiting, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	for {
		ready, err := s.Inside.ServiceReady(waiting, service.Container())
		if err == nil && ready {
			return nil, nil
		}
		state := ng.ContainerRunning
		if err == nil {
			state, _, err = s.Containers.FindService(waiting, service)
		}
		switch {
		case waiting.Err() != nil && ctx.Err() == nil:
			return notReady(service, service.Name+" was not ready after "+limit.String()), nil
		case err != nil:
			return nil, err //nolint:wrapcheck // the adapter names the container
		case !state.Up():
			return notReady(service, service.Name+" stopped before it was ready"), nil
		}
		select {
		case <-waiting.Done():
		case <-ticker.C:
		}
	}
}

func notReady(service ng.Service, summary string) *ng.Diagnostic {
	return &ng.Diagnostic{
		Severity: ng.SeverityError,
		Reason:   ng.ReasonNotRunning,
		Summary:  summary,
		Detail:   "its ng-service never said ready; its container is kept",
		Fix:      service.LogsCommand(),
	}
}
