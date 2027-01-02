package runner

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

// holding is a hub whose requests wait for the user, as the settings file says, over workers.
func holding(workers *agenttest.Docker) *hub {
	h := newHub()
	h.settings.approve, h.standing = true, &workers.Standing
	return h
}

// showUser has the hub list what workers' runner asked the user about.
func (h *hub) showUser(workers *agenttest.Docker) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.approvals = nil
	for _, waiting := range workers.Waiting {
		waiting.MadeAt = time.Now() //nolint:forbidigo // synctest gives it a clock of its own
		h.approvals = append(h.approvals, waiting)
	}
	h.tell()
}

// sayYes gives the first request the user's yes.
func (h *hub) sayYes(workers *agenttest.Docker) {
	h.mu.Lock()
	defer h.mu.Unlock()
	workers.Standing.Approval, workers.Standing.Shown = ng.ApprovalGiven, workers.Waiting[0].Shown
	h.approvals, h.settings.approve = nil, false
	h.tell()
}

func TestRunner_NothingOfARequestRunsBeforeTheUsersYes(t *testing.T) {
	for action, tt := range map[ng.RequestAction]struct {
		workers func() *agenttest.Docker
		does    string
		said    string
	}{
		ng.RequestStart:   {noWorkers, "create ng-scratch", "Started worker scratch."},
		ng.RequestRestart: {agenttest.LeadsWorker, "stop ng-scratch", "Restarted worker scratch."},
		ng.RequestStop:    {agenttest.LeadsWorker, "stop ng-scratch", "Stopped worker scratch."},
		ng.RequestRemove:  {agenttest.LeadsWorker, "remove ng-scratch", "Removed worker scratch and revoked its token for the hub."},
	} {
		t.Run(string(action), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				workers := tt.workers()
				h := holding(workers)
				stop := carrying(t, h, workers)

				h.ask(action)
				wait(t, time.Second)
				h.showUser(workers)
				wait(t, time.Hour)
				stop()
				carrying(t, h, workers)
				wait(t, time.Hour)
				before, asked := times(workers.Calls, tt.does), len(workers.Waiting)
				saidBefore := h.said()
				h.sayYes(workers)
				wait(t, 2*lookAgain)

				if before != 0 || asked != 1 || len(saidBefore) != 0 {
					t.Errorf("before the yes it did it %d times, asked the user %d times and answered %q, want only one question: %q", before, asked, saidBefore, workers.Calls)
				}
				if got := h.said(); !slices.Equal(got, []string{tt.said}) || times(workers.Calls, tt.does) != 1 {
					t.Errorf("after the yes it answered %q, want %q once: %q", got, tt.said, workers.Calls)
				}
			})
		})
	}
}

func TestRunner_ARequestThatWaitsForTheUserHoldsBackNoOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		workers := agenttest.LeadsWorker()
		h := holding(workers)
		carrying(t, h, workers)
		h.ask(ng.RequestStop)
		wait(t, time.Second)
		h.showUser(workers)

		h.ask(ng.RequestWorkers)
		wait(t, time.Second)
		h.ask(ng.RequestRestart)
		wait(t, time.Second)

		if got := h.said(); len(got) != 1 || len(workers.Waiting) != 2 {
			t.Errorf("it answered %q and asked the user about %d requests, want the read answered and both others asked about", got, len(workers.Waiting))
		}
	})
}

func TestRunner_WhatTheRulesRefuseOrIsDoneAlreadyIsNotAskedTheUser(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*agenttest.Docker)
		action ng.RequestAction
		said   string
	}{
		"another's worker": {func(d *agenttest.Docker) { d.Standing.Owner = "other" }, ng.RequestStop, ng.NotYourWorker("scratch").Summary},
		"stopped already":  {func(d *agenttest.Docker) { d.Container = ng.ContainerStopped }, ng.RequestStop, "worker scratch is already stopped."},
		"started before":   {func(*agenttest.Docker) {}, ng.RequestStart, "worker scratch was started before, so it takes no first instruction"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				workers := agenttest.LeadsWorker()
				tt.change(workers)
				h := holding(workers)
				carrying(t, h, workers)

				h.ask(tt.action)
				wait(t, 2*time.Second)

				if got := h.said(); len(workers.Waiting) != 0 || !slices.Equal(got, []string{tt.said}) {
					t.Errorf("it answered %q and asked the user about %d requests, want %q at once", got, len(workers.Waiting), tt.said)
				}
			})
		})
	}
}

func TestRunner_ARequestTheUserDoesNotAnswerIsClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		workers := agenttest.LeadsWorker()
		from := time.Now() //nolint:forbidigo // synctest gives it a clock of its own
		workers.OnCall = func(string) { workers.Standing.Expired = time.Since(from) > ng.UserAnswersWithin }
		h := holding(workers)
		carrying(t, h, workers)
		h.ask(ng.RequestStop)
		wait(t, time.Second)
		h.showUser(workers)

		wait(t, ng.UserAnswersWithin-time.Minute)
		early := h.said()
		wait(t, 2*time.Minute)

		if got := h.said(); len(early) != 0 || len(got) != 1 || !strings.Contains(got[0], "24 hours") || workers.Container != ng.ContainerRunning {
			t.Errorf("it answered %q, then %q, leaving the worker %q; want it closed after its time with nothing done", early, got, workers.Container)
		}
	})
}

func TestRunner_ASettingsFileNgCannotReadRefusesARequestButNotAReadOrOneThatWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		workers := agenttest.LeadsWorker()
		h := holding(workers)
		h.settings.err = errors.New("config.toml: /Users/dev/secret-place line 3")
		carrying(t, h, workers)

		h.ask(ng.RequestStop)
		wait(t, time.Second)
		h.ask(ng.RequestWorkers)
		wait(t, time.Second)
		asked := agenttest.Asked(ng.RequestRestart)
		asked.Key, asked.Approval = strings.Repeat("f", 32), ng.ApprovalWaiting
		h.mu.Lock()
		h.requests = append(h.requests, asked)
		h.tell()
		h.mu.Unlock()
		wait(t, time.Second)

		got := h.said()
		if len(got) != 2 || !slices.Contains(got, ng.RequestFailed(agenttest.Asked(ng.RequestStop)).Summary) || len(workers.Waiting) != 1 || workers.Container != ng.ContainerRunning {
			t.Errorf("it answered %q, asked the user %d times and left the worker %q; want only the stop refused", got, len(workers.Waiting), workers.Container)
		}
		if !strings.Contains(h.log.String(), "secret-place") {
			t.Errorf("the log does not say why:\n%s", h.log.String())
		}
	})
}
