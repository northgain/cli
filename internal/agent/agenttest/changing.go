package agenttest

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// ChangingDocker is a Docker a test changes while it is watched, and each watch ends only with its context.
// Its fields are set before the watch starts, or while it waits in a synctest bubble; after that Docker changes only through Change.
type ChangingDocker struct {
	mu     sync.Mutex
	Docker Docker
	Reads  int
	// Activities counts the reads of what one agent does, and Reads those of the list.
	Activities int
	// Answers makes Docker answer a probe though ListErr is set, and Slow is how long it takes to read an agent.
	Answers  bool
	Slow     time.Duration
	watching map[string]func()
	// watches counts the watches of each name, so one that ends after another started leaves the other's callback.
	watches map[string]int
	// registered is closed once a watch of its name is waiting, so Change never runs before one.
	registered map[string]chan struct{}
}

// mostWaited is how long Change waits for a watch before the test is wrong.
const mostWaited = 10 * time.Second

// ListAgents reports what Docker lists now.
func (d *ChangingDocker) ListAgents(ctx context.Context) ([]ng.AgentContainer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.Reads++
	return d.Docker.ListAgents(ctx)
}

// Activity reports what Docker says the agent does now, after Slow.
func (d *ChangingDocker) Activity(ctx context.Context, container string) (ng.Activity, error) {
	d.mu.Lock()
	d.Activities++
	now, slow := d.Docker, d.Slow
	d.mu.Unlock()
	select {
	case <-ctx.Done():
	case <-time.After(slow):
	}
	return now.Activity(ctx, container)
}

// Screen reports what Docker shows now.
func (d *ChangingDocker) Screen(ctx context.Context, container string, lines int, joined bool) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Docker.Screen(ctx, container, lines, joined)
}

// WatchAgents waits for Change to tell it the list changed.
func (d *ChangingDocker) WatchAgents(ctx context.Context, changed func()) error {
	return d.watch(ctx, "", changed)
}

// WatchActivity waits for Change to tell it what the container does changed.
func (d *ChangingDocker) WatchActivity(ctx context.Context, container string, changed func()) error {
	return d.watch(ctx, container, changed)
}

// Probe reports Docker working when Answers says so, and otherwise as Docker does.
func (d *ChangingDocker) Probe(ctx context.Context) (ng.Probe, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.Answers {
		return ng.Probe{State: ng.ProbeWorking}, nil
	}
	return d.Docker.Probe(ctx)
}

func (d *ChangingDocker) watch(ctx context.Context, what string, changed func()) error {
	d.mu.Lock()
	if d.watching == nil {
		d.watching = map[string]func(){}
	}
	d.watching[what] = changed
	if d.watches == nil {
		d.watches = map[string]int{}
	}
	d.watches[what]++
	if registered := d.registration(what); !isClosed(registered) {
		close(registered)
	}
	d.mu.Unlock()
	<-ctx.Done()
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.watches[what]--; d.watches[what] == 0 {
		delete(d.watching, what)
		delete(d.registered, what)
	}
	return ctx.Err() //nolint:wrapcheck // only its end matters
}

// registration is the channel closed once a watch of what waits. d.mu is held.
func (d *ChangingDocker) registration(what string) chan struct{} {
	if d.registered == nil {
		d.registered = map[string]chan struct{}{}
	}
	if d.registered[what] == nil {
		d.registered[what] = make(chan struct{})
	}
	return d.registered[what]
}

// Watched names the containers whose activity is watched now.
func (d *ChangingDocker) Watched() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var names []string
	for name := range d.watching {
		if name != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// Change edits Docker, then tells the watch of what, "" for the list or a container's name, times times, once that watch waits.
func (d *ChangingDocker) Change(what string, times int, edit func(*Docker)) {
	d.mu.Lock()
	edit(&d.Docker)
	d.mu.Unlock()
	if times == 0 {
		return
	}
	late := time.After(mostWaited)
	for {
		d.mu.Lock()
		changed, registered := d.watching[what], d.registration(what)
		d.mu.Unlock()
		if changed != nil {
			for range times {
				changed()
			}
			return
		}
		// The watch ended between its registration and now, so the next one is waited for.
		select {
		case <-registered:
		case <-late:
			panic("no watch of " + what + " waited for a change")
		}
	}
}

func isClosed(c chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}
