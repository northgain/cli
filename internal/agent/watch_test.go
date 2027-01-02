package agent

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

// watchTwo starts a Watch of alpha, which waits, and bravo, which is stopped, in the test's bubble. last is what it showed last.
func watchTwo(t *testing.T) (d *agenttest.ChangingDocker, last func() WatchUpdate) {
	t.Helper()
	d = &agenttest.ChangingDocker{Docker: agenttest.Docker{
		Listed:     []ng.AgentContainer{agenttest.Container("alpha", ng.ContainerRunning), agenttest.Container("bravo", ng.ContainerStopped)},
		Activities: map[string]ng.Activity{"ng-alpha": {State: ng.AgentWaiting}},
	}}
	return d, watching(t, Watch{List: List{Containers: d}, Changes: d})
}

func watching(t *testing.T, watch Watch) (last func() WatchUpdate) {
	t.Helper()
	last, _ = counting(t, watch)
	return last
}

// counting also counts how often the agents were shown.
func counting(t *testing.T, watch Watch) (last func() WatchUpdate, shows func() int) {
	t.Helper()
	count := 0
	var mu sync.Mutex
	var shown WatchUpdate
	ended := make(chan error)
	go func() {
		_, err := watch.Run(t.Context(), WatchInput{Show: func(update WatchUpdate) {
			mu.Lock()
			defer mu.Unlock()
			shown = update
			count++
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
	last = func() WatchUpdate {
		mu.Lock()
		defer mu.Unlock()
		return shown
	}
	shows = func() int {
		mu.Lock()
		defer mu.Unlock()
		return count
	}
	return last, shows
}

func TestWatch_ABurstOfChangesIsShownWithinASecondByOneRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, last := watchTwo(t)
		before := d.Activities
		d.Change("ng-alpha", 50, func(docker *agenttest.Docker) {
			docker.Activities = map[string]ng.Activity{"ng-alpha": {State: ng.AgentWorking}}
		})

		pause(t.Context(), time.Second)

		if got := last().Agents[0].State; got != ng.AgentWorking {
			t.Errorf("alpha is shown %s, want working", got)
		}
		if reads := d.Activities - before; reads != 1 {
			t.Errorf("read %d times, want once", reads)
		}
	})
}

func TestWatch_ReadsNothingWhileNothingChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, _ := watchTwo(t)
		pause(t.Context(), time.Hour)

		if d.Reads != 1 || d.Activities != 1 {
			t.Errorf("listed %d times and read alpha %d times in an hour, want once each", d.Reads, d.Activities)
		}
	})
}

func TestWatch_FollowsTheStatusOfOnlyAgentsThatRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, _ := watchTwo(t)
		if got := d.Watched(); !slices.Equal(got, []string{"ng-alpha"}) {
			t.Errorf("watches %v, want ng-alpha", got)
		}
		d.Change("", 1, func(docker *agenttest.Docker) {
			docker.Listed = []ng.AgentContainer{agenttest.Container("alpha", ng.ContainerStopped), agenttest.Container("bravo", ng.ContainerRunning)}
		})

		pause(t.Context(), time.Second)

		if got := d.Watched(); !slices.Equal(got, []string{"ng-bravo"}) {
			t.Errorf("watches %v, want ng-bravo", got)
		}
	})
}

func TestWatch_DockerThatStopsIsSaidAndTheListComesBackByItself(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, last := watchTwo(t)
		d.Change("", 1, func(docker *agenttest.Docker) { docker.ListErr = errors.New("cannot connect") })
		pause(t.Context(), time.Second)
		if got := last(); got.Problem == nil || got.Problem.Detail != "docker version: cannot connect" || len(got.Agents) != 0 {
			t.Errorf("showed %+v, want only why Docker does not answer", got)
		}

		// Nothing tells of Docker coming back.
		d.Change("", 0, func(docker *agenttest.Docker) { docker.ListErr = nil })
		pause(t.Context(), 2*time.Second)

		if got := last(); got.Problem != nil || len(got.Agents) != 2 {
			t.Errorf("showed %+v, want both agents again", got)
		}
	})
}

func TestWatch_AnAgentDockerHangsOnHoldsUpNoOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, last := watchTwo(t)
		d.Change("", 1, func(docker *agenttest.Docker) {
			docker.Listed = append(docker.Listed, agenttest.Container("charlie", ng.ContainerRunning))
			docker.ActivityHangs = "ng-charlie"
		})
		pause(t.Context(), 1500*time.Millisecond)

		d.Change("ng-alpha", 1, func(docker *agenttest.Docker) {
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
		d.Change("", 1, func(docker *agenttest.Docker) {
			docker.Listed = append(docker.Listed, agenttest.Container("charlie", ng.ContainerRunning))
			docker.ActivityHangs = "ng-charlie"
		})

		for range 4 {
			pause(t.Context(), 500*time.Millisecond)
			d.Change("", 1, func(*agenttest.Docker) {})
		}

		if got := last(); len(got.Agents) != 3 || got.Agents[2].Unread == nil {
			t.Errorf("showed %+v after two seconds of lists, want charlie too, not read yet", got.Agents)
		}
	})
}

func TestWatch_AListThatFailsWhileDockerAnswersKeepsTheAgents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, last := watchTwo(t)
		d.Answers = true
		d.Change("", 1, func(docker *agenttest.Docker) { docker.ListErr = errors.New("too slow") })
		pause(t.Context(), 500*time.Millisecond)

		d.Change("ng-alpha", 1, func(docker *agenttest.Docker) {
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
				d.Change("ng-alpha", 1, func(docker *agenttest.Docker) { docker.Activities = map[string]ng.Activity{"ng-alpha": tt.doing} })
				pause(t.Context(), time.Second)

				d.Change("ng-alpha", 1, func(docker *agenttest.Docker) {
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
		d.Change("ng-alpha", 1, func(docker *agenttest.Docker) {
			docker.Activities = map[string]ng.Activity{"ng-alpha": {State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: "Tea?"}}
		})
		pause(t.Context(), time.Second)
		if got := last().Agents[0]; got.State != ng.AgentBlocked {
			t.Fatalf("alpha is %s before it is made again, want blocked", got.State)
		}

		d.Change("", 1, func(docker *agenttest.Docker) {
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
		last:          watchedList{agents: []ng.ListedAgent{made}},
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
		d.Slow = 200 * time.Millisecond
		d.Change("", 1, func(docker *agenttest.Docker) {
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

func TestKeepWatching_StartsAWatchAgainASecondAfterItEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3500*time.Millisecond)
		defer cancel()
		stopped := errors.New("the container stopped")
		starts, ends := 0, 0

		KeepWatching(ctx, func(context.Context) error { starts++; return stopped }, func(err error) {
			if errors.Is(err, stopped) {
				ends++
			}
		})

		if starts != 4 || ends != starts {
			t.Errorf("started %d times and told why %d ended in 3.5 seconds, want 4 of each", starts, ends)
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

func TestWatch_ShowsNothingOfTheRunnerBeforeTheFirstList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var runs atomic.Bool
		var shown atomic.Int32
		docker := neverLists{&agenttest.ChangingDocker{}}
		watch := Watch{List: List{Containers: docker, Waking: Waking{Hub: agenttest.Hub(), Locks: runnerRuns{&runs}, Holds: noHolds{}}}, Changes: docker}
		ctx, stop := context.WithTimeout(t.Context(), 3*lookEvery)
		defer stop()
		runs.Store(true)
		time.AfterFunc(lookEvery/2, func() { runs.Store(false) })

		_, err := watch.Run(ctx, WatchInput{Show: func(WatchUpdate) { shown.Add(1) }})

		if !errors.Is(err, context.DeadlineExceeded) || shown.Load() != 0 {
			t.Errorf("Run() = %v after showing %d lists, want none before Docker answers", err, shown.Load())
		}
	})
}

func TestWatch_ShowsTheRunnerStartingAndEnding(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var runs atomic.Bool
		var last atomic.Pointer[WatchUpdate]
		docker := &agenttest.ChangingDocker{}
		watch := Watch{List: List{Containers: docker, Waking: Waking{Hub: agenttest.Hub(), Locks: runnerRuns{&runs}, Holds: noHolds{}}}, Changes: docker}
		ctx, stop := context.WithCancel(t.Context())
		ended := make(chan error)
		go func() {
			_, err := watch.Run(ctx, WatchInput{Show: func(update WatchUpdate) { last.Store(&update) }})
			ended <- err
		}()
		defer func() {
			stop()
			if err := <-ended; !errors.Is(err, context.Canceled) {
				t.Errorf("Run() = %v, want context.Canceled", err)
			}
		}()

		for _, want := range []ng.RunnerState{ng.RunnerMissing, ng.RunnerRunning, ng.RunnerMissing} {
			runs.Store(want == ng.RunnerRunning)
			pause(t.Context(), 2*lookEvery)
			synctest.Wait()

			if got := last.Load().Waking.Runner; got != want {
				t.Errorf("the runner is shown %q, want %q", got, want)
			}
		}
	})
}

func TestWatch_CountsTheWorkersThatRunAsTheyStartAndStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &agenttest.ChangingDocker{}
		last := watching(t, Watch{List: List{Containers: d}, Changes: d, Settings: agenttest.AddedSettings()})
		worker, lead := agenttest.Container("alpha", ng.ContainerRunning), agenttest.ContainerOf("lead", ng.OrchestratorKind, ng.ContainerRunning)
		for _, step := range []struct {
			name   string
			listed []ng.AgentContainer
			want   int
		}{
			{name: "only an orchestrator runs", listed: []ng.AgentContainer{lead}},
			{name: "a worker started", listed: []ng.AgentContainer{lead, worker}, want: 1},
			{name: "the worker stopped", listed: []ng.AgentContainer{lead, agenttest.Container("alpha", ng.ContainerStopped)}},
		} {
			d.Change("", 1, func(docker *agenttest.Docker) { docker.Listed = step.listed })
			pause(t.Context(), time.Second)

			if got, want := last().Cap, (ng.WorkerCap{Running: step.want, Limit: 6}); got == nil || *got != want {
				t.Errorf("%s: the cap is %+v, want %+v", step.name, got, want)
			}
		}
	})
}

func TestWatch_TheLimitFollowsTheSettingsFileWhileNoAgentChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &agenttest.ChangingDocker{}
		var file changingSettings
		raised := agenttest.AddedSettings().Held
		raised.MaxWorkers = 8
		file.now.Store(&settingsRead{held: agenttest.AddedSettings().Held})
		last := watching(t, Watch{List: List{Containers: d}, Changes: d, Settings: &file})
		for _, step := range []struct {
			name string
			read settingsRead
			want *ng.WorkerCap
		}{
			{name: "the limit raised", read: settingsRead{held: raised}, want: &ng.WorkerCap{Limit: 8}},
			{name: "a file ng cannot read", read: settingsRead{err: errors.New("line 3")}},
			{name: "the file mended", read: settingsRead{held: raised}, want: &ng.WorkerCap{Limit: 8}},
			{name: "no file", read: settingsRead{held: ng.AgentSettings{MaxWorkers: 6}}},
		} {
			file.now.Store(&step.read)
			pause(t.Context(), 2*lookEvery)

			if got := last().Cap; !reflect.DeepEqual(got, step.want) {
				t.Errorf("%s: the cap is %+v, want %+v", step.name, got, step.want)
			}
		}
		if d.Reads != 1 {
			t.Errorf("listed the agents %d times, want once", d.Reads)
		}
	})
}

// teams is a hub that says whose each worker is as a test tells it, and ends its watch when told nil.
type teams chan []ng.HubWorker

func (h teams) WatchWork(ctx context.Context, _ ng.Hub, show func(ng.HubWork)) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err() //nolint:wrapcheck // only its end matters
		case workers := <-h:
			if workers == nil {
				return errors.New("the hub stopped")
			}
			show(ng.HubWork{Workers: workers})
		}
	}
}

func TestWatch_ShowsWhoseEachWorkerIsOnlyWhileTheHubSaysIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hub, says := agenttest.Hub(), make(teams)
		answering := ng.AgentContainer{Name: hub.Container, Labels: hub.Labels(), State: ng.ContainerRunning, Image: hub.Image.Tag(), Health: ng.HealthHealthy}
		d := &agenttest.ChangingDocker{Docker: agenttest.Docker{Listed: []ng.AgentContainer{answering}}}
		last, shows := counting(t, Watch{List: List{Containers: d, Waking: Waking{Hub: hub}}, Changes: d, Teams: says})
		workers := []ng.HubWorker{{HubAgent: agenttest.Joined(agenttest.Scratch()).HubAgent(), Orchestrator: agenttest.Lead}}
		shown := func() []ng.HubWorker {
			synctest.Wait()
			if update := last(); update.WorkersKnown != (len(update.Workers) > 0) {
				t.Errorf("it says it knows the workers: %t, and shows %v", update.WorkersKnown, update.Workers)
			}
			return last().Workers
		}

		before := shown()
		says <- workers
		said := shown()
		reads := shows()
		says <- workers
		synctest.Wait()
		if again := shows(); again != reads {
			t.Errorf("it showed the agents %d times more when nothing of the workers changed", again-reads)
		}
		says <- nil
		dropped := shown()
		says <- workers
		again := shown()
		d.Change("", 1, func(docker *agenttest.Docker) { docker.Listed = nil })
		pause(t.Context(), time.Second)
		gone := shown()

		if before != nil || !slices.Equal(said, workers) || dropped != nil || !slices.Equal(again, workers) || gone != nil {
			t.Errorf("it showed %v, %v once the hub said, %v once its watch ended, %v once it said again and %v once the hub was gone", before, said, dropped, again, gone)
		}
	})
}

func TestWatch_ShowsNoCountItDoesNotHave(t *testing.T) {
	one := &ng.WorkerCap{Running: 1, Limit: 6}
	for _, tt := range []struct {
		name string
		// failsFirst is a Docker that never listed the agents, and answers one that says so to a probe.
		failsFirst, answers bool
		want                *ng.WorkerCap
	}{
		{name: "Docker stopped"},
		{name: "the first list failed", failsFirst: true, answers: true},
		{name: "a later list failed, which keeps the count", answers: true, want: one},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				failure := errors.New("too slow")
				d := &agenttest.ChangingDocker{Answers: tt.answers, Docker: agenttest.Docker{Listed: []ng.AgentContainer{agenttest.Container("alpha", ng.ContainerRunning)}}}
				if tt.failsFirst {
					d.Docker.ListErr = failure
				}
				last := watching(t, Watch{List: List{Containers: d}, Changes: d, Settings: agenttest.AddedSettings()})
				d.Change("", 1, func(docker *agenttest.Docker) { docker.ListErr = failure })
				pause(t.Context(), 500*time.Millisecond)

				if got := last(); got.Problem == nil || !reflect.DeepEqual(got.Cap, tt.want) {
					t.Errorf("the cap is %+v with the problem %+v, want %+v and a problem", got.Cap, got.Problem, tt.want)
				}
			})
		})
	}
}

type changingSettings struct{ now atomic.Pointer[settingsRead] }

type settingsRead struct {
	held ng.AgentSettings
	err  error
}

func (c *changingSettings) Agents(context.Context) (ng.AgentSettings, error) {
	read := c.now.Load()
	return read.held, read.err
}

type runnerRuns struct{ now *atomic.Bool }

func (r runnerRuns) RunnerRuns(context.Context, string) (bool, error) { return r.now.Load(), nil }

type noHolds struct{}

func (noHolds) WakeHolds(context.Context, string) ([]ng.WakeHold, error) { return nil, nil }

// neverLists is a Docker that takes longer to list the agents than anyone waits.
type neverLists struct{ *agenttest.ChangingDocker }

func (neverLists) ListAgents(ctx context.Context) ([]ng.AgentContainer, error) {
	<-ctx.Done()
	return nil, ctx.Err() //nolint:wrapcheck // only its end matters
}
