package agent

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func TestStop_TheUsersHoldsAgainstItsOrchestratorUntilTheyAgree(t *testing.T) {
	w := workerWorld()
	// The user's stop asks the hub nothing.
	w.docker.BeginErr = errors.New("the hub is down")
	stopped, stopErr := w.stop().Run(t.Context(), StopInput{Target: "scratch"})
	w.docker.BeginErr = nil
	w.docker.Calls = nil

	refused, refusedErr := carryOut(t, w, ng.RequestRestart)
	refusedCalls := changes(w.docker.Calls)
	_, still := w.stops.Kept["scratch"]
	request := agenttest.Asked(ng.RequestRestart)
	request.UserAgreed, request.AskedAt = true, agenttest.StoppedAt().Add(time.Minute)
	asked, _ := request.StartRequest()
	agreed, agreedErr := w.start().Run(t.Context(), StartInput{Request: asked})

	if stopErr != nil || stopped.Failed() || !slices.Equal(stopped.Actions, []ng.EndAction{ng.RecordUserStop, ng.StopContainer}) {
		t.Errorf("the user's stop = %+v, %v; want it recorded, then done", stopped, stopErr)
	}
	if refusedErr != nil || whyRefused(refused) != ng.ReasonStoppedByUser || len(refusedCalls) != 0 || !still {
		t.Errorf("the orchestrator's start = %+v, %v after %q, with the record kept %t; want it refused and the record kept", refused, refusedErr, refusedCalls, still)
	}
	if agreedErr != nil || !agreed.Running || len(w.stops.Kept) != 0 {
		t.Errorf("the start the user agreed to = %+v, %v with %v kept; want it running and the record gone", agreed, agreedErr, w.stops.Kept)
	}
}

func TestUserStop_ARecordNgCannotReachHoldsBackTheOrchestratorAndNeverTheUser(t *testing.T) {
	w := workerWorld()
	w.stops.ReadErr, w.stops.WriteErr = errors.New("half a file"), errors.New("the disk is full")

	requested, requestedErr := carryOut(t, w, ng.RequestRestart)
	untouched := len(changes(w.docker.Calls)) == 0
	stopped, stopErr := w.stop().Run(t.Context(), StopInput{Target: "scratch"})
	started, startErr := w.start().Run(t.Context(), StartInput{Request: ng.StartRequest{Target: "scratch", Kind: "worker"}})

	if requestedErr != nil || !requested.Failed() || !untouched {
		t.Errorf("the orchestrator's restart = %+v, %v; want it refused and nothing changed", requested, requestedErr)
	}
	for name, problems := range map[string][]ng.Diagnostic{"stop": stopped.Diagnostics, "start": started.Diagnostics} {
		if ng.Stopped(problems) || !slices.ContainsFunc(problems, func(d ng.Diagnostic) bool { return strings.Contains(d.Detail, "the disk is full") }) {
			t.Errorf("the user's %s said %+v; want only a warning of the record", name, problems)
		}
	}
	if stopErr != nil || startErr != nil || !slices.Contains(w.docker.Calls, "stop ng-scratch") || !started.Running {
		t.Errorf("the user's stop = %v and start = %v after %q; want both done", stopErr, startErr, w.docker.Calls)
	}
}

func TestRemove_ForgetsThatTheUserStoppedTheAgent(t *testing.T) {
	w := workerWorld()
	if _, err := w.stop().Run(t.Context(), StopInput{Target: "scratch"}); err != nil {
		t.Fatal(err)
	}

	result, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Yes: true})

	if err != nil || result.Failed() || len(w.stops.Kept) != 0 {
		t.Errorf("Run() = %+v, %v with %v kept; want the record gone with the worker", result, err, w.stops.Kept)
	}
}

func TestStart_ForARequestShowsNoPathOfTheUsersMac(t *testing.T) {
	w := workerWorld()
	w.docker.Container, w.docker.Runs = ng.ContainerStopped, false
	w.stops.Kept = map[string]ng.UserStop{"scratch": {Token: ng.HashToken(ng.NewSecret("before"))}}
	w.stops.WriteErr = errors.New("remove /Users/dev/.local/state/ng/stopped/scratch.json: denied")

	result, err := carryOut(t, w, ng.RequestRestart)

	if err != nil || !result.Running || len(result.Diagnostics) != 1 || strings.Contains(result.Diagnostics[0].Detail, "/Users") {
		t.Errorf("Run() = %+v, %v; want it running with a warning that names no path", result, err)
	}
}

func TestStop_TheUsersSecondHoldsAgainstAnAgreementBetweenTheTwo(t *testing.T) {
	w := workerWorld()
	stop := w.stop()
	_, firstErr := stop.Run(t.Context(), StopInput{Target: "scratch"})
	request := agenttest.Asked(ng.RequestRestart)
	request.UserAgreed, request.AskedAt = true, agenttest.StoppedAt().Add(time.Minute)
	stop.Now = func() time.Time { return agenttest.StoppedAt().Add(2 * time.Minute) }
	_, secondErr := stop.Run(t.Context(), StopInput{Target: "scratch"})
	asked, _ := request.StartRequest()

	result, err := w.start().Run(t.Context(), StartInput{Request: asked})

	if firstErr != nil || secondErr != nil || err != nil || whyRefused(result) != ng.ReasonStoppedByUser {
		t.Errorf("Run() = %+v, %v after stops that gave %v and %v; want it refused by the second", result, err, firstErr, secondErr)
	}
}
