package agent

import (
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func TestStart_ARequestThatWaitsForTheUserTakesNoPlaceAndHoldsNoLock(t *testing.T) {
	w := newWorld()
	w.docker.Standing = ng.RequestStanding{Stands: true, NeedsYes: true}
	request := agenttest.Asked(ng.RequestStart)
	asked, _ := request.StartRequest()

	_, err := w.start().Run(t.Context(), StartInput{Request: asked})

	if !errors.Is(err, ErrWaitsForUser) || !slices.Equal(w.docker.Calls, []string{"begin-request", "show-request"}) {
		t.Errorf("Run() = %v with the calls %q, want it to end once the user is asked", err, w.docker.Calls)
	}
	if w.locks.Released == 0 || len(w.locks.Reserved) != 0 || w.docker.Container != "" && w.docker.Container != ng.ContainerMissing {
		t.Errorf("it released %d locks, still holds a place for %q and left the worker %q, want nothing held or made", w.locks.Released, w.locks.Reserved, w.docker.Container)
	}
	if got := w.docker.Waiting[0].View(); !got.New || got.Harness != "fake" {
		t.Errorf("the user reads %+v, want the new worker and its harness", got)
	}
}

func TestStart_TheUserIsNotAskedAboutAWorkerWithNoLogin(t *testing.T) {
	w := newWorld()
	w.docker.Standing = ng.RequestStanding{Stands: true, NeedsYes: true}
	w.keychain = agenttest.Keychain{}
	request := agenttest.Asked(ng.RequestStart)
	asked, _ := request.StartRequest()

	result, err := w.start().Run(t.Context(), StartInput{Request: asked})

	if err != nil || !result.Failed() || len(w.docker.Waiting) != 0 {
		t.Errorf("Run() = %+v, %v with %d asked of the user, want it refused at once", result, err, len(w.docker.Waiting))
	}
}

func TestRemove_AYesHoldsOnlyForTheWorkTheUserSaw(t *testing.T) {
	lost := func(id string) string {
		return ng.ApprovalDetails{Harness: "fake", Running: true, Lost: &ng.Lost{ID: id}}.Encode()
	}
	for name, tt := range map[string]struct {
		shown   string
		removed bool
	}{
		"the same":   {ng.ApprovalDetails{Harness: "fake", Model: agenttest.Scratch().Model, Token: agenttest.Joined(agenttest.Scratch()).HubToken}.Encode(), true},
		"other work": {lost("0123456789abcdef"), false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			w.docker = agenttest.LeadsWorker()
			w.docker.Standing.Shown = tt.shown
			request := agenttest.Asked(ng.RequestRemove)

			result, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", For: &request})

			if err != nil || result.Failed() == tt.removed || (w.docker.Container == ng.ContainerMissing) != tt.removed {
				t.Errorf("Run() = %+v, %v leaving it %q, want it removed: %t", result, err, w.docker.Container, tt.removed)
			}
		})
	}
}
