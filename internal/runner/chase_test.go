package runner

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func (h *hub) ReportMessage(_ context.Context, _ ng.Hub, id int64, text string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.reportErr != nil {
		return h.reportErr
	}
	if h.reported == nil {
		h.reported = map[int64][]string{}
	}
	h.reported[id] = append(h.reported[id], text)
	h.unclosed = slices.DeleteFunc(slices.Clone(h.unclosed), func(m ng.UnclosedMessage) bool { return m.ID == id })
	h.tell()
	return nil
}

func (h *hub) Sightings(context.Context, string) ([]ng.Sighting, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.sightings), nil
}

func (h *hub) SaveSightings(_ context.Context, _ string, sightings []ng.Sighting) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sightings = slices.Clone(sightings)
	return nil
}

func (h *hub) leave(id int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.unclosed = append(slices.Clone(h.unclosed), ng.UnclosedMessage{ID: id, Kind: ng.MessagePlain, From: "lead", To: "scratch", SentAt: time.Now(), Read: true}) //nolint:forbidigo // synctest gives it a clock of its own
	h.tell()
}

func (h *hub) reportsOf(id int64) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.reported[id]
}

func (h *hub) wakes() (sent int) {
	h.Change(func(terminal *agenttest.Terminal) { sent = len(terminal.Sent) })
	return sent
}

func runs(t *testing.T, h *hub, docker *agenttest.ChangingDocker) func() {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error)
	go func() { ended <- runnerOf(h, docker).Run(ctx, func() {}) }()
	return func() {
		stop()
		if err := <-ended; err != nil {
			t.Errorf("Run() = %v, want no error once it is stopped", err)
		}
	}
}

func TestRunner_AMessageIsChasedAndReportedOnceEachAcrossARestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &hub{Terminal: &agenttest.Terminal{State: ng.AgentDone}, changed: make(chan struct{}), stopped: make(chan struct{})}
		docker := &agenttest.ChangingDocker{}
		show(docker, ng.AgentDone, ng.HealthHealthy)
		stop := runs(t, h, docker)
		h.leave(7)
		wait(t, 14*time.Minute)
		early := h.wakes()
		wait(t, 2*time.Minute)
		chased := h.wakes()

		stop()
		stop = runs(t, h, docker)
		wait(t, 13*time.Minute)
		before := len(h.reportsOf(7))
		wait(t, 2*time.Minute)
		stop()
		stop = runs(t, h, docker)
		wait(t, time.Hour)
		stop()

		if early != 0 || chased != 1 || len(h.Sent) != 1 || !slices.Equal(h.Told, []ng.WakeFor{{Chased: 7}}) {
			t.Errorf("woken %d times by 14 minutes, %d by 16 and %d in all, telling the hub %+v; want none, one and one, for message 7", early, chased, len(h.Sent), h.Told)
		}
		if reports := h.reportsOf(7); before != 0 || len(reports) != 1 {
			t.Errorf("reported %d times by 29 minutes and %d in all, want none and one", before, len(reports))
		}
	})
}

func TestRunner_ABlockedReceiverIsNotTypedToAndItsTimeIsSaidAcrossARestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &hub{Terminal: &agenttest.Terminal{State: ng.AgentBlocked}, changed: make(chan struct{}), stopped: make(chan struct{})}
		docker := &agenttest.ChangingDocker{}
		show(docker, ng.AgentBlocked, ng.HealthHealthy)
		stop := runs(t, h, docker)
		h.leave(7)
		wait(t, 20*time.Minute)

		stop()
		stop = runs(t, h, docker)
		wait(t, 11*time.Minute)
		stop()

		reports := h.reportsOf(7)
		if len(reports) != 1 || !strings.Contains(reports[0], "blocked on the user for 2") || !strings.Contains(reports[0], "It is blocked on the user now") {
			t.Errorf("reported %q, want once, with over 20 minutes blocked", reports)
		}
		if h.Presses != 0 {
			t.Errorf("typed %d times to a blocked agent, want never", h.Presses)
		}
	})
}

func TestRunner_AHeldChaseIsReportedAndTheDraftKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := running(t, ng.AgentDone)
		h.Change(func(terminal *agenttest.Terminal) { terminal.Typed = "half a thought" })
		h.leave(7)
		wait(t, 20*time.Minute)
		held := h.held()

		wait(t, 11*time.Minute)

		if !slices.Equal(held, []ng.HoldReason{ng.HeldByDraft}) || h.Typed != "half a thought" || len(h.Sent) != 0 {
			t.Errorf("held %v with %q in the prompt and %q sent, want the draft held and kept", held, h.Typed, h.Sent)
		}
		if reports := h.reportsOf(7); len(reports) != 1 {
			t.Errorf("reported %q, want it once", reports)
		}
	})
}

func TestRunner_AReportTheHubDidNotTakeIsSaidOnceAndMadeAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := running(t, ng.AgentDone)
		h.mu.Lock()
		h.reportErr = errors.New("the hub is busy")
		h.mu.Unlock()
		h.leave(7)
		wait(t, 32*time.Minute)
		said := strings.Count(h.log.String(), "the hub is busy")

		h.mu.Lock()
		h.reportErr = nil
		h.mu.Unlock()
		wait(t, 2*lookAgain)

		if reports := h.reportsOf(7); said != 1 || len(reports) != 1 {
			t.Errorf("said why %d times and then reported %q, want it said once and reported once", said, reports)
		}
	})
}

func TestRunner_AnOldMessageIsChasedFirstWhenDockerOnlyFailsAtFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &hub{Terminal: &agenttest.Terminal{State: ng.AgentDone, PaneErr: errors.New("docker is busy")}, changed: make(chan struct{}), stopped: make(chan struct{})}
		docker := &agenttest.ChangingDocker{}
		show(docker, ng.AgentDone, ng.HealthHealthy)
		h.leave(7)
		wait(t, time.Hour)
		stop := runs(t, h, docker)
		wait(t, 30*time.Second)
		early := len(h.reportsOf(7))

		h.Change(func(terminal *agenttest.Terminal) { terminal.PaneErr = nil })
		wait(t, time.Minute)
		stop()

		if early != 0 || len(h.reportsOf(7)) != 0 || len(h.Sent) != 1 {
			t.Errorf("reported %d while Docker failed and %d in all, and sent %q; want no report and one wake", early, len(h.reportsOf(7)), h.Sent)
		}
	})
}

func TestRunner_NothingIsChasedFromWhatAnEndedWatchSaid(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, _ := running(t, ng.AgentDone)
		h.leave(7)
		wait(t, 10*time.Minute)
		h.mu.Lock()
		h.watchErr = errors.New("docker is busy")
		close(h.stopped)
		h.mu.Unlock()
		wait(t, 30*time.Minute)
		unheard := h.wakes() + len(h.reportsOf(7))

		h.mu.Lock()
		h.watchErr, h.stopped = nil, make(chan struct{})
		h.mu.Unlock()
		wait(t, 2*time.Minute)

		if woken := h.wakes(); unheard != 0 || woken != 1 {
			t.Errorf("chased or reported %d times while the hub was not watched and woken %d times once it was, want none and one", unheard, woken)
		}
	})
}

func TestRunner_TheTimeItIsUnsureOfAReceiverGoesOnAcrossARestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &hub{Terminal: &agenttest.Terminal{State: ng.AgentDone, PaneErr: errors.New("docker is busy")}, changed: make(chan struct{}), stopped: make(chan struct{})}
		docker := &agenttest.ChangingDocker{}
		show(docker, ng.AgentDone, ng.HealthHealthy)
		h.leave(7)
		wait(t, time.Hour)
		for range 4 {
			stop := runs(t, h, docker)
			wait(t, 5*time.Minute)
			stop()
			wait(t, 30*time.Second)
		}

		if reports := h.reportsOf(7); len(reports) != 1 {
			t.Errorf("reported %q after 20 minutes of failing in runs of 5, want it once", reports)
		}
	})
}

func TestRunner_AReceiverChasedBeforeTheMacSleptHasItsTimeToAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &hub{Terminal: &agenttest.Terminal{State: ng.AgentDone}, changed: make(chan struct{}), stopped: make(chan struct{})}
		docker := &agenttest.ChangingDocker{}
		show(docker, ng.AgentDone, ng.HealthHealthy)
		stop := runs(t, h, docker)
		h.leave(7)
		wait(t, 16*time.Minute)
		stop()
		// No runner looks while the Mac sleeps.
		wait(t, 14*time.Hour)

		var reported []int
		for range 4 {
			stop = runs(t, h, docker)
			wait(t, 5*time.Minute)
			stop()
			reported = append(reported, len(h.reportsOf(7)))
		}

		if reported[1] != 0 || reported[3] != 1 {
			t.Errorf("reported %v times after each 5 minutes awake, want none by 10 and once by 20", reported)
		}
	})
}
