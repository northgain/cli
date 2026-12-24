package agent

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

// changingDocker is a Docker a test changes while it is watched, and each watch ends only with its context.
type changingDocker struct {
	mu       sync.Mutex
	docker   agenttest.Docker
	reads    int
	watching map[string]func()
}

func (d *changingDocker) ListAgents(ctx context.Context) ([]ng.AgentContainer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.reads++
	return d.docker.ListAgents(ctx) //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
}

func (d *changingDocker) Activity(ctx context.Context, container string) (ng.Activity, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.docker.Activity(ctx, container) //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
}

func (d *changingDocker) WatchAgents(ctx context.Context, changed func()) error {
	return d.watch(ctx, "", changed)
}

func (d *changingDocker) WatchActivity(ctx context.Context, container string, changed func()) error {
	return d.watch(ctx, container, changed)
}

func (d *changingDocker) watch(ctx context.Context, what string, changed func()) error {
	d.mu.Lock()
	d.watching[what] = changed
	d.mu.Unlock()
	<-ctx.Done()
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.watching, what)
	return ctx.Err() //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
}

// watched is each container whose activity is watched, in order.
func (d *changingDocker) watched() []string {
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

// change applies edit, then tells the watch of what, times over.
func (d *changingDocker) change(what string, times int, edit func(*agenttest.Docker)) {
	d.mu.Lock()
	edit(&d.docker)
	changed := d.watching[what]
	d.mu.Unlock()
	for range times {
		changed()
	}
}

// watchTwo starts a Watch of alpha, which waits, and bravo, which is stopped, in the test's bubble. last is what it showed last.
func watchTwo(t *testing.T) (d *changingDocker, last func() WatchUpdate) {
	t.Helper()
	d = &changingDocker{watching: map[string]func(){}, docker: agenttest.Docker{
		Listed:     []ng.AgentContainer{watchedContainer("alpha", ng.ContainerRunning), watchedContainer("bravo", ng.ContainerStopped)},
		Activities: map[string]ng.Activity{"ng-alpha": {State: ng.AgentWaiting}},
	}}
	var mu sync.Mutex
	var shown WatchUpdate
	ended := make(chan error)
	go func() {
		_, err := Watch{List: List{Containers: d}, Changes: d}.Run(t.Context(), WatchInput{Show: func(update WatchUpdate) {
			mu.Lock()
			defer mu.Unlock()
			shown = update
		}})
		ended <- err
	}()
	// The test's context ends before its cleanup runs.
	t.Cleanup(func() {
		if err := <-ended; !errors.Is(err, context.Canceled) {
			t.Errorf("Run() = %v, want context.Canceled", err)
		}
	})
	synctest.Wait()
	return d, func() WatchUpdate {
		mu.Lock()
		defer mu.Unlock()
		return shown
	}
}

func watchedContainer(target string, state ng.ContainerState) ng.AgentContainer {
	agent := ng.Agent{Target: target, Kind: "worker", Harness: "fake"}
	return ng.AgentContainer{Name: agent.Container(), Labels: agent.Labels(), State: state}
}

func TestWatch_ABurstOfChangesIsShownWithinASecondByOneRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, last := watchTwo(t)
		before := d.reads
		d.change("ng-alpha", 50, func(docker *agenttest.Docker) {
			docker.Activities = map[string]ng.Activity{"ng-alpha": {State: ng.AgentWorking}}
		})

		pause(t.Context(), time.Second)

		if got := last().Agents[0].State; got != ng.AgentWorking {
			t.Errorf("alpha is shown %s, want working", got)
		}
		if reads := d.reads - before; reads != 1 {
			t.Errorf("read %d times, want once", reads)
		}
	})
}

func TestWatch_ReadsNothingWhileNothingChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, _ := watchTwo(t)
		pause(t.Context(), time.Hour)

		if d.reads != 1 {
			t.Errorf("read %d times in an hour, want once", d.reads)
		}
	})
}

func TestWatch_FollowsTheStatusOfOnlyAgentsThatRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, _ := watchTwo(t)
		if got := d.watched(); !slices.Equal(got, []string{"ng-alpha"}) {
			t.Errorf("watches %v, want ng-alpha", got)
		}
		d.change("", 1, func(docker *agenttest.Docker) {
			docker.Listed = []ng.AgentContainer{watchedContainer("alpha", ng.ContainerStopped), watchedContainer("bravo", ng.ContainerRunning)}
		})

		pause(t.Context(), time.Second)

		if got := d.watched(); !slices.Equal(got, []string{"ng-bravo"}) {
			t.Errorf("watches %v, want ng-bravo", got)
		}
	})
}

func TestWatch_DockerThatStopsIsSaidAndTheListComesBackByItself(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, last := watchTwo(t)
		d.change("", 1, func(docker *agenttest.Docker) { docker.ListErr = errors.New("cannot connect") })
		pause(t.Context(), time.Second)
		if got := last(); got.Problem == nil || got.Problem.Detail != "cannot connect" || len(got.Agents) != 0 {
			t.Errorf("showed %+v, want only why Docker does not answer", got)
		}

		// Nothing tells of Docker coming back.
		d.mu.Lock()
		d.docker.ListErr = nil
		d.mu.Unlock()
		pause(t.Context(), 2*time.Second)

		if got := last(); got.Problem != nil || len(got.Agents) != 2 {
			t.Errorf("showed %+v, want both agents again", got)
		}
	})
}

func TestWatch_AWatchThatEndsIsStartedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3500*time.Millisecond)
		defer cancel()
		starts, changes := 0, 0

		keepWatching(ctx, func(context.Context, func()) error { starts++; return errors.New("the container stopped") }, func() { changes++ })

		if starts != 4 || changes != starts {
			t.Errorf("started %d times and told of %d changes in 3.5 seconds, want 4 of each", starts, changes)
		}
	})
}

func TestLastLines(t *testing.T) {
	w := newWorld()
	w.docker.Shown = "one\n\n  two\t\x1b[31mred\n   \nthree\nfour\n\n"

	got, err := LastLines{Screens: w.docker}.Run(t.Context(), LastLinesInput{Agent: agenttest.Scratch(), Most: 3})

	if want := []string{"  two [31mred", "three", "four"}; err != nil || !slices.Equal(got.Lines, want) {
		t.Errorf("Run() = %q, %v, want %q", got.Lines, err, want)
	}
}
