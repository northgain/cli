package runner

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/northgain/cli/internal/agent"
	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/ng/ngtest"
)

// hub is a hub whose messages and requests a test changes, with the runner's lock and holds.
type hub struct {
	mu sync.Mutex
	*agenttest.Terminal
	pending  []ng.PendingMessages
	unclosed []ng.UnclosedMessage
	// reported is the text of each report, by the message it is of, and reportErr what every report fails with.
	reported  map[int64][]string
	reportErr error
	watchErr  error
	sightings []ng.Sighting
	// changed is closed and made again at each change of pending, and stopped ends the watch open now.
	changed chan struct{}
	stopped chan struct{}
	opened  int
	runs    bool
	holds   []ng.WakeHold
	log     strings.Builder
	// requests are those ever made, oldest first, and answers what each was answered, in order.
	requests []ng.HubRequest
	answers  []ng.RequestAnswer
	workers  []ng.HubWorker
	// settings is the settings file, standing how the hub holds the requests of the test, and approvals those it shows the user.
	settings  onlySettings
	standing  *ng.RequestStanding
	approvals []ng.Approval
	// down has every command on a request fail.
	down bool
	// takes is what the next takes of a request fail with, one each.
	takes []error
}

func (h *hub) WatchWork(ctx context.Context, _ ng.Hub, show func(ng.HubWork)) error {
	h.mu.Lock()
	h.opened++
	stopped := h.stopped
	failed := h.watchErr
	h.mu.Unlock()
	if failed != nil {
		return failed
	}
	for {
		h.mu.Lock()
		work, changed := ng.HubWork{Pending: slices.Clone(h.pending), Unclosed: slices.Clone(h.unclosed), Requests: h.openKeys(), Workers: h.workers, Approvals: slices.Clone(h.approvals)}, h.changed
		h.mu.Unlock()
		show(work)
		select {
		case <-ctx.Done():
			return ctx.Err() //nolint:wrapcheck // only its end matters
		case <-stopped:
			return errors.New("the hub stopped")
		case <-changed:
		}
	}
}

func (h *hub) set(pending ...ng.PendingMessages) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pending = pending
	h.tell()
}

// tell has the watch show what waits now. h.mu is held.
func (h *hub) tell() {
	close(h.changed)
	h.changed = make(chan struct{})
}

// MarkWoken takes the agent's messages off those pending, and marks those it was woken for once more, as the store does.
func (h *hub) MarkWoken(ctx context.Context, of ng.Hub, target string, messages ng.WakeFor) error {
	if err := h.Terminal.MarkWoken(ctx, of, target, messages); err != nil {
		return err //nolint:wrapcheck // a fake passes on what the other fake says
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pending = slices.DeleteFunc(slices.Clone(h.pending), func(p ng.PendingMessages) bool { return p.Target == target && p.Newest <= messages.Newest })
	for i, m := range h.unclosed {
		if m.To == target && m.ID <= messages.Chased && m.ChasedAt.IsZero() {
			h.unclosed[i].ChasedAt = time.Now() //nolint:forbidigo // synctest gives it a clock of its own
		}
	}
	h.tell()
	return nil
}

func (h *hub) TakeRunner(context.Context, string) (io.Closer, bool, error) {
	return ngtest.Closer(func() {}), !h.runs, nil
}

func (h *hub) SaveWakeHolds(_ context.Context, _ string, holds []ng.WakeHold) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.holds = holds
	return nil
}

func (h *hub) held() []ng.HoldReason {
	h.mu.Lock()
	defer h.mu.Unlock()
	var reasons []ng.HoldReason
	for _, hold := range h.holds {
		reasons = append(reasons, hold.Reason)
	}
	return reasons
}

// running starts a runner in the test's bubble, over scratch in state and a hub that answers.
func running(t *testing.T, state ng.AgentState) (*hub, *agenttest.ChangingDocker) {
	t.Helper()
	h := &hub{Terminal: &agenttest.Terminal{State: state}, changed: make(chan struct{}), stopped: make(chan struct{})}
	docker := &agenttest.ChangingDocker{}
	show(docker, state, ng.HealthHealthy)
	ended := make(chan error)
	go func() { ended <- runnerOf(h, docker).Run(t.Context(), func() {}) }()
	// The test's context ends before its cleanup runs.
	t.Cleanup(func() {
		if err := <-ended; err != nil {
			t.Errorf("Run() = %v, want no error once it is stopped", err)
		}
	})
	wait(t, time.Second)
	return h, docker
}

type program struct {
	from time.Time
	// after is how long past from another replaces it, and is 0 when none does.
	after time.Duration
	err   error
}

func (p program) Replaced(context.Context) (bool, error) {
	return p.after > 0 && time.Since(p.from) > p.after, p.err
}

func runnerOf(h *hub, docker *agenttest.ChangingDocker) Runner {
	watch := agent.Watch{List: agent.List{Containers: docker, Waking: agent.Waking{Hub: agenttest.Hub()}}, Changes: docker}
	wake := agent.Wake{Terminals: h, Harnesses: []ng.Harness{ngtest.Harness{}}, Messages: h, Secrets: h, Hub: agenttest.Hub()}
	return Runner{Hub: agenttest.Hub(), Watch: watch, Wake: wake, Work: h, Requests: h, Reports: h, Locks: h, Holds: h, Sightings: h, Program: program{}, Settings: &h.settings, Log: slog.New(slog.NewTextHandler(&h.log, nil)), Now: time.Now} //nolint:forbidigo // synctest gives it a clock of its own
}

// show has Docker list the hub as healthy as given, and scratch in state.
func show(docker *agenttest.ChangingDocker, state ng.AgentState, health ng.ContainerHealth) {
	of, scratch := agenttest.Hub(), agenttest.Scratch()
	container := ng.ContainerRunning
	if state == ng.AgentStopped {
		container = ng.ContainerStopped
	}
	docker.Change("", 0, func(d *agenttest.Docker) {
		d.Listed = []ng.AgentContainer{
			{Name: of.Container, Labels: of.Labels(), State: ng.ContainerRunning, Image: of.Image.Tag(), Health: health},
			{Name: scratch.Container(), Labels: scratch.Labels(), State: container},
		}
		d.Activities = map[string]ng.Activity{scratch.Container(): {State: state}}
	})
}

func changed(docker *agenttest.ChangingDocker, what string) {
	docker.Change(what, 1, func(*agenttest.Docker) {})
}

func wait(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case <-t.Context().Done():
	case <-time.After(d):
	}
	synctest.Wait()
}

func toScratch(newest int64) ng.PendingMessages {
	return ng.PendingMessages{Target: "scratch", Newest: newest}
}

func TestRunner_ABurstOfMessagesWakesAnAgentOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := running(t, ng.AgentDone)

		for id := range int64(5) {
			h.set(toScratch(id + 1))
			wait(t, 50*time.Millisecond)
		}
		wait(t, time.Minute)

		if !slices.Equal(h.Sent, []string{ng.WakeLine()}) || !slices.Equal(h.Told, []ng.WakeFor{{Newest: 5}}) {
			t.Errorf("sent %q and told the hub %+v, want one wake for message 5", h.Sent, h.Told)
		}
	})
}

func TestRunner_AStoppedAgentIsWokenWhenItNextRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, docker := running(t, ng.AgentStopped)
		h.set(toScratch(1))
		wait(t, time.Minute)
		before := len(h.Sent)

		show(docker, ng.AgentWaiting, ng.HealthHealthy)
		h.Change(func(terminal *agenttest.Terminal) { terminal.State = ng.AgentWaiting })
		changed(docker, "")
		wait(t, 5*time.Second)

		if before != 0 || len(h.Sent) != 1 {
			t.Errorf("sent %d while it was stopped and %d in all, want none and one", before, len(h.Sent))
		}
	})
}

func TestRunner_ADraftIsHeldAndTheAgentWokenOnceItIsSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := running(t, ng.AgentDone)
		h.Change(func(terminal *agenttest.Terminal) { terminal.Typed = "half a thought" })
		h.set(toScratch(1))
		wait(t, time.Minute)
		held, typed := h.held(), h.Typed

		h.Change(func(terminal *agenttest.Terminal) { terminal.Typed = "" })
		wait(t, 2*lookAgain)

		if !slices.Equal(held, []ng.HoldReason{ng.HeldByDraft}) || typed != "half a thought" {
			t.Errorf("held %v with %q in the prompt, want the draft held and kept", held, typed)
		}
		if after := h.held(); len(after) != 0 || len(h.Sent) != 1 {
			t.Errorf("then held %v and sent %d, want none held and one sent", after, len(h.Sent))
		}
	})
}

func TestRunner_AHubThatCouldNotBeToldIsToldAgainWithNothingTyped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := running(t, ng.AgentDone)
		h.Change(func(terminal *agenttest.Terminal) { terminal.MarkErr = errors.New("the hub is busy") })
		h.set(toScratch(1))
		wait(t, time.Minute)

		h.Change(func(terminal *agenttest.Terminal) { terminal.MarkErr = nil })
		wait(t, 2*lookAgain)

		if len(h.Sent) != 1 || len(h.Told) != 1 {
			t.Errorf("sent %d and told the hub %d times, want once each", len(h.Sent), len(h.Told))
		}
	})
}

func TestRunner_WatchesTheHubThroughOneRunAndOpensItAgainWhenTheHubIsBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, docker := running(t, ng.AgentDone)
		wait(t, time.Hour)
		quiet := h.opened

		show(docker, ng.AgentDone, ng.HealthUnhealthy)
		changed(docker, "")
		close(h.stopped)
		wait(t, time.Minute)
		down := h.opened
		h.mu.Lock()
		h.stopped = make(chan struct{})
		h.mu.Unlock()
		show(docker, ng.AgentDone, ng.HealthHealthy)
		changed(docker, "")
		h.set(toScratch(1))
		wait(t, time.Minute)

		if quiet != 1 || down-quiet > 1 || len(h.Sent) != 1 {
			t.Errorf("opened %d in a quiet hour, %d more while the hub was down, and sent %d; want 1, at most 1, and one sent after", quiet, down-quiet, len(h.Sent))
		}
	})
}

func TestRunner_OnlyOneRunsAtATime(t *testing.T) {
	h := &hub{Terminal: &agenttest.Terminal{}, runs: true}

	err := runnerOf(h, &agenttest.ChangingDocker{}).Run(t.Context(), func() { t.Error("it said it runs") })

	if !errors.Is(err, ErrRuns) {
		t.Errorf("Run() = %v, want %v", err, ErrRuns)
	}
}

func TestRunner_AWakeThatFailsIsSaidOnceAndTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := running(t, ng.AgentDone)
		h.Change(func(terminal *agenttest.Terminal) { terminal.PaneErr = errors.New("no server running") })
		h.set(toScratch(1))
		wait(t, time.Minute)
		held, said := h.held(), strings.Count(h.log.String(), "no server running")

		h.Change(func(terminal *agenttest.Terminal) { terminal.PaneErr = nil })
		wait(t, 2*lookAgain)

		if !slices.Equal(held, []ng.HoldReason{ng.HeldByFailure}) || said != 1 {
			t.Errorf("held %v and said why %d times in a minute, want it held as failed and said once", held, said)
		}
		if after := h.held(); len(after) != 0 || len(h.Sent) != 1 {
			t.Errorf("then held %v and sent %d, want none held and one sent", after, len(h.Sent))
		}
	})
}

func TestRunner_EndsOnceANewerNgMadeTheHubAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &hub{Terminal: &agenttest.Terminal{State: ng.AgentDone}, changed: make(chan struct{}), stopped: make(chan struct{})}
		docker := &agenttest.ChangingDocker{}
		show(docker, ng.AgentDone, ng.HealthHealthy)
		docker.Change("", 0, func(d *agenttest.Docker) {
			newer := agenttest.Hub()
			newer.Version = "v99.0.0"
			d.Listed[0].Labels, d.Listed[0].Image = newer.Labels(), "ng-hub:newer"
		})
		old := runnerOf(h, docker)

		err := old.Run(t.Context(), func() {})

		if !errors.Is(err, ErrOutdated) {
			t.Errorf("Run() = %v, want %v", err, ErrOutdated)
		}
	})
}

func TestRunner_AnAgentThatReadItsMessagesMeanwhileIsNotWoken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := running(t, ng.AgentDone)
		h.Change(func(terminal *agenttest.Terminal) { terminal.Keying = 10 })
		h.set(toScratch(1))
		wait(t, 5*time.Second)

		// It read the message, and has yet to acknowledge it.
		h.leave(1)
		h.set()
		wait(t, time.Minute)

		if len(h.Sent) != 0 || h.Presses != 0 || len(h.held()) != 0 {
			t.Errorf("sent %q after %d presses, holding %v; want nothing typed or held", h.Sent, h.Presses, h.held())
		}
	})
}

func TestRunner_EndsWithAnErrorOnceItsProgramWasReplacedSoLaunchdStartsTheNewOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &hub{Terminal: &agenttest.Terminal{State: ng.AgentDone}, changed: make(chan struct{}), stopped: make(chan struct{})}
		docker := &agenttest.ChangingDocker{}
		show(docker, ng.AgentDone, ng.HealthHealthy)
		started := time.Now() //nolint:forbidigo // synctest gives it a clock of its own
		old := runnerOf(h, docker)
		old.Program = program{from: started, after: time.Hour}

		err := old.Run(t.Context(), func() {})

		if ran := time.Since(started); !errors.Is(err, ErrReplaced) || ran < time.Hour || ran > time.Hour+2*lookAgain {
			t.Errorf("Run() = %v after %s, want %v soon after an hour", err, ran, ErrReplaced)
		}
	})
}

func TestRunner_AProgramItCannotLookAtIsSaidOnceAndCutShort(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &hub{Terminal: &agenttest.Terminal{State: ng.AgentDone}, changed: make(chan struct{}), stopped: make(chan struct{})}
		docker := &agenttest.ChangingDocker{}
		show(docker, ng.AgentDone, ng.HealthHealthy)
		unsure := runnerOf(h, docker)
		unsure.Program = program{err: errors.New("permission denied" + strings.Repeat("!", 10*mostSaid))}
		ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
		defer cancel()

		err := unsure.Run(ctx, func() {})

		if said := strings.Count(h.log.String(), "permission denied"); err != nil || said != 1 || h.log.Len() > 3*mostSaid {
			t.Errorf("Run() = %v, saying so %d times in an hour in %d characters, want it once and short", err, said, h.log.Len())
		}
	})
}

func TestRunner_ADockerItCannotReachIsSaidOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, docker := running(t, ng.AgentDone)
		docker.Change("", 0, func(d *agenttest.Docker) { d.ListErr = errors.New("docker: not found on PATH") })
		changed(docker, "")

		wait(t, time.Hour)

		if said := strings.Count(h.log.String(), "not found on PATH"); said != 1 {
			t.Errorf("it said %d times in an hour that Docker is not found, want once:\n%s", said, h.log.String())
		}
	})
}
