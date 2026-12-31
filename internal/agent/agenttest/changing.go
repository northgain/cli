package agenttest

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// ChangingDocker is a Docker a test changes while it is watched, and each watch ends only with its context.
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
}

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
func (d *ChangingDocker) Screen(ctx context.Context, container string, lines int) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.Docker.Screen(ctx, container, lines)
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
	d.mu.Unlock()
	<-ctx.Done()
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.watching, what)
	return ctx.Err() //nolint:wrapcheck // only its end matters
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

// Change edits Docker, then tells the watch of what, "" for the list or a container's name, times times.
func (d *ChangingDocker) Change(what string, times int, edit func(*Docker)) {
	d.mu.Lock()
	edit(&d.Docker)
	changed := d.watching[what]
	d.mu.Unlock()
	for range times {
		changed()
	}
}
