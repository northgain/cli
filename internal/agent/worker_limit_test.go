package agent

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

// runningWorkers is so many workers that run beside scratch.
func runningWorkers(count int) []ng.AgentContainer {
	var containers []ng.AgentContainer
	for i := range count {
		containers = append(containers, agenttest.Container(fmt.Sprintf("other-%d", i), ng.ContainerRunning))
	}
	return containers
}

// whyRefused is the reason a start was refused, and empty when it was not.
func whyRefused(result StartResult) ng.Reason {
	by, _ := ng.StoppedBy(result.Diagnostics)
	return by.Reason
}

func TestStart_ForARequestCountsWorkersThatRunAndThoseBeingStarted(t *testing.T) {
	tests := []struct {
		name     string
		running  int
		starting []string
		want     ng.Reason
	}{
		{name: "one fewer than the limit", running: 4, starting: []string{"soon"}},
		{name: "as many as the limit", running: 5, starting: []string{"soon"}, want: ng.ReasonLimitReached},
		{name: "one that runs and is still being started is one", running: 5, starting: []string{"other-0"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := requestWorld()
			w.docker.Listed, w.locks.Starting = runningWorkers(tt.running), tt.starting

			result, err := carryOut(t, w, ng.RequestStart)

			if err != nil || whyRefused(result) != tt.want || result.Running != (tt.want == "") {
				t.Errorf("Run() = %+v, %v; want it refused: %q", result, err, tt.want)
			}
			if tt.want != "" && len(changes(w.docker.Calls)) != 0 {
				t.Errorf("a refused start changed %q", w.docker.Calls)
			}
		})
	}
}

func TestStart_ForARequestChangesNothingWhenTheWorkersCannotBeCounted(t *testing.T) {
	w := requestWorld()
	w.docker.ListErr = errors.New("docker is down")

	_, err := carryOut(t, w, ng.RequestStart)

	if !errors.Is(err, w.docker.ListErr) || len(changes(w.docker.Calls)) != 0 {
		t.Errorf("Run() = %v after %q, want the failure and nothing changed", err, w.docker.Calls)
	}
}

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
	request.UserAgreed = true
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

func TestStop_AnOrchestratorsOwnIsNotTakenForTheUsers(t *testing.T) {
	w := workerWorld()
	request := agenttest.Asked(ng.RequestStop)

	result, err := w.stop().Run(t.Context(), StopInput{Target: "scratch", For: &request})

	if err != nil || result.Failed() || w.docker.Container != ng.ContainerStopped || len(w.stops.Kept) != 0 {
		t.Errorf("Run() = %+v, %v with %v kept; want it stopped and nothing recorded", result, err, w.stops.Kept)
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
