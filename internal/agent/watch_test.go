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
	mu     sync.Mutex
	docker agenttest.Docker
	reads  int
	// activities counts the reads of what one agent does, and reads those of the list.
	activities int
	// answers makes Docker answer a probe though ListErr is set, and slow is how long it takes to read an agent.
	answers  bool
	slow     time.Duration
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
	d.activities++
	now, slow := d.docker, d.slow
	d.mu.Unlock()
	pause(ctx, slow)
	return now.Activity(ctx, container) //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
}

func (d *changingDocker) WatchAgents(ctx context.Context, changed func()) error {
	return d.watch(ctx, "", changed)
}

func (d *changingDocker) WatchActivity(ctx context.Context, container string, changed func()) error {
	return d.watch(ctx, container, changed)
}

func (d *changingDocker) Probe(ctx context.Context) (ng.Probe, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.answers {
		return ng.Probe{State: ng.ProbeWorking}, nil
	}
	return d.docker.Probe(ctx) //nolint:wrapcheck // a fake stands for the adapter, which says what it was doing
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
		Listed:     []ng.AgentContainer{agenttest.Container("alpha", ng.ContainerRunning), agenttest.Container("bravo", ng.ContainerStopped)},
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

func TestWatch_ABurstOfChangesIsShownWithinASecondByOneRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, last := watchTwo(t)
		before := d.activities
		d.change("ng-alpha", 50, func(docker *agenttest.Docker) {
			docker.Activities = map[string]ng.Activity{"ng-alpha": {State: ng.AgentWorking}}
		})

		pause(t.Context(), time.Second)

		if got := last().Agents[0].State; got != ng.AgentWorking {
			t.Errorf("alpha is shown %s, want working", got)
		}
		if reads := d.activities - before; reads != 1 {
			t.Errorf("read %d times, want once", reads)
		}
	})
}

func TestWatch_ReadsNothingWhileNothingChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, _ := watchTwo(t)
		pause(t.Context(), time.Hour)

		if d.reads != 1 || d.activities != 1 {
			t.Errorf("listed %d times and read alpha %d times in an hour, want once each", d.reads, d.activities)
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
			docker.Listed = []ng.AgentContainer{agenttest.Container("alpha", ng.ContainerStopped), agenttest.Container("bravo", ng.ContainerRunning)}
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
		if got := last(); got.Problem == nil || got.Problem.Detail != "docker version: cannot connect" || len(got.Agents) != 0 {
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

func TestWatch_AnAgentDockerHangsOnHoldsUpNoOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, last := watchTwo(t)
		d.change("", 1, func(docker *agenttest.Docker) {
			docker.Listed = append(docker.Listed, agenttest.Container("charlie", ng.ContainerRunning))
			docker.ActivityHangs = "ng-charlie"
		})
		pause(t.Context(), 1500*time.Millisecond)

		d.change("ng-alpha", 1, func(docker *agenttest.Docker) {
			docker.Activities = map[string]ng.Activity{"ng-alpha": {State: ng.AgentBlocked}}
		})
		pause(t.Context(), 500*time.Millisecond)

		if got := last(); len(got.Agents) != 3 || got.Agents[0].State != ng.AgentBlocked {
			t.Errorf("showed %+v, want alpha blocked while Docker hangs on charlie", got.Agents)
		}
		pause(t.Context(), 10*time.Second)
		if got := last().Agents[2]; got.Unread == nil {
			t.Errorf("charlie is shown as %+v, want why it could not be read", got)
		}
	})
}

func TestWatch_ManyListsInARowHoldNothingBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, last := watchTwo(t)
		d.change("", 1, func(docker *agenttest.Docker) {
			docker.Listed = append(docker.Listed, agenttest.Container("charlie", ng.ContainerRunning))
			docker.ActivityHangs = "ng-charlie"
		})

		for range 4 {
			pause(t.Context(), 500*time.Millisecond)
			d.change("", 1, func(*agenttest.Docker) {})
		}

		if got := last(); len(got.Agents) != 3 || got.Agents[2].Unread == nil {
			t.Errorf("showed %+v after two seconds of lists, want charlie too, not read yet", got.Agents)
		}
	})
}

func TestWatch_AListThatFailsWhileDockerAnswersKeepsTheAgents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, last := watchTwo(t)
		d.answers = true
		d.change("", 1, func(docker *agenttest.Docker) { docker.ListErr = errors.New("too slow") })
		pause(t.Context(), 500*time.Millisecond)

		d.change("ng-alpha", 1, func(docker *agenttest.Docker) {
			docker.Activities = map[string]ng.Activity{"ng-alpha": {State: ng.AgentBlocked}}
		})
		pause(t.Context(), 500*time.Millisecond)

		if got := last(); got.Problem == nil || len(got.Agents) != 2 || got.Agents[0].State != ng.AgentBlocked {
			t.Errorf("showed %+v, want the problem, and alpha blocked", got)
		}
	})
}

func TestWatch_AFailedReadKeepsOnlyABlockedStatus(t *testing.T) {
	asks := ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: "Tea?"}
	for _, tt := range []struct {
		name        string
		doing, want ng.Activity
	}{
		{name: "a question stays", doing: asks, want: asks},
		{name: "working could hide a question", doing: ng.Activity{State: ng.AgentWorking}, want: ng.Activity{State: ng.AgentRunning}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d, last := watchTwo(t)
				d.change("ng-alpha", 1, func(docker *agenttest.Docker) { docker.Activities = map[string]ng.Activity{"ng-alpha": tt.doing} })
				pause(t.Context(), time.Second)

				d.change("ng-alpha", 1, func(docker *agenttest.Docker) {
					docker.ActivityErrs = map[string]error{"ng-alpha": errors.New("docker is busy")}
				})
				pause(t.Context(), 1500*time.Millisecond)

				if got := last().Agents[0]; got.Activity != tt.want || got.Unread == nil {
					t.Errorf("alpha is shown as %+v, want %+v, and why it was not read", got, tt.want)
				}
			})
		})
	}
}

func TestWatch_AnAgentMadeAgainIsNotShownWithTheOldOnesQuestion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, last := watchTwo(t)
		d.change("ng-alpha", 1, func(docker *agenttest.Docker) {
			docker.Activities = map[string]ng.Activity{"ng-alpha": {State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: "Tea?"}}
		})
		pause(t.Context(), time.Second)
		if got := last().Agents[0]; got.State != ng.AgentBlocked {
			t.Fatalf("alpha is %s before it is made again, want blocked", got.State)
		}

		d.change("", 1, func(docker *agenttest.Docker) {
			docker.Listed[0].Created = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
			docker.ActivityErrs = map[string]error{"ng-alpha": errors.New("docker is busy")}
		})
		pause(t.Context(), 3*time.Second)

		// The newest agent is listed last.
		if got := last().Agents[1]; got.Target != "alpha" || got.State != ng.AgentRunning || got.Message != "" || got.Unread == nil {
			t.Errorf("the new alpha is shown as %+v, want it running, and why it was not read", got)
		}
	})
}

func TestWatch_AnAgentMadeAgainEndsTheOldWatchAndDropsItsLateRead(t *testing.T) {
	first := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	alpha := func(created time.Time, state ng.AgentState) ng.ListedAgent {
		return ng.ListedAgent{Agent: ng.Agent{Target: "alpha", Kind: "worker"}, Activity: ng.Activity{State: state}, Created: created}
	}
	made := alpha(first.Add(time.Minute), ng.AgentRunning)
	old, stop := context.WithCancel(t.Context())
	defer stop()
	state := watchState{
		last:          WatchUpdate{Agents: []ng.ListedAgent{made}},
		runningAgents: map[string]*watchedAgent{made.Container(): {stop: stop, created: first}},
	}
	// Ended, so the new watch asks Docker nothing.
	ended, end := context.WithCancel(t.Context())
	end()

	state.follow(ended)
	state.running.Wait()
	state.found(alpha(first, ng.AgentBlocked))

	if old.Err() == nil {
		t.Error("the old container is still watched")
	}
	if late := state.runningAgents[made.Container()].doing; late != nil {
		t.Errorf("the new agent has the old one's status: %+v", late)
	}
	state.found(made)
	if state.runningAgents[made.Container()].doing == nil {
		t.Error("the new agent's own read is dropped")
	}
}

func TestWatch_AStartedAgentIsNotShownUnreadWhileDockerAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, last := watchTwo(t)
		pause(t.Context(), 950*time.Millisecond-burst)
		d.mu.Lock()
		d.slow = 200 * time.Millisecond
		d.mu.Unlock()
		d.change("", 1, func(docker *agenttest.Docker) {
			docker.Listed = append(docker.Listed, agenttest.Container("charlie", ng.ContainerRunning))
		})

		pause(t.Context(), burst+100*time.Millisecond)

		if got := last(); len(got.Agents) != 2 {
			t.Errorf("showed %+v before charlie was read, want it left out until then", got.Agents)
		}
	})
}

func TestWatch_BlamesDockerOnlyWhenItDoesNotAnswer(t *testing.T) {
	failed := errors.New("parse the list")
	for _, tt := range []struct {
		name  string
		probe ng.Probe
		err   error
		want  ng.Reason
	}{
		{name: "docker does not answer", probe: ng.Probe{State: ng.ProbeBroken}, want: ng.ReasonNotRunning},
		{name: "docker answers", probe: ng.Probe{State: ng.ProbeWorking}, want: ng.ReasonListFailed},
		{name: "docker hangs", err: context.DeadlineExceeded, want: ng.ReasonCheckFailed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := watchState{Watch: Watch{Changes: probed{probe: tt.probe, err: tt.err}}}

			if got := w.problem(t.Context(), failed); got.Reason != tt.want {
				t.Errorf("problem() = %+v, want reason %s", got, tt.want)
			}
		})
	}
}

type probed struct {
	Watcher
	probe ng.Probe
	err   error
}

func (p probed) Probe(context.Context) (ng.Probe, error) { return p.probe, p.err }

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

func TestLastLines_AreTheLastThatAreNotBlank(t *testing.T) {
	w := newWorld()
	w.docker.Shown = "one\n\n  two\t\x1b[31mred\n   \nthree\nfour\n\n"

	got, err := LastLines{Screens: w.docker}.Run(t.Context(), LastLinesInput{Agent: agenttest.Scratch(), Most: 3})

	if want := []string{"  two [31mred", "three", "four"}; err != nil || !slices.Equal(got.Lines, want) {
		t.Errorf("Run() = %q, %v, want %q", got.Lines, err, want)
	}
}
