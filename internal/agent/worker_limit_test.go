package agent

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func runningWorkers(count int) []ng.AgentContainer {
	var containers []ng.AgentContainer
	for i := range count {
		containers = append(containers, agenttest.Container(fmt.Sprintf("other-%d", i), ng.ContainerRunning))
	}
	return containers
}

func whyRefused(result StartResult) ng.Reason {
	by, _ := ng.StoppedBy(result.Diagnostics)
	return by.Reason
}

func TestStart_ForARequestCountsWorkersThatRunAndThoseBeingStarted(t *testing.T) {
	w := requestWorld()
	w.docker.Listed, w.locks.Starting = runningWorkers(5), []string{"soon"}

	result, err := carryOut(t, w, ng.RequestStart)

	if err != nil || whyRefused(result) != ng.ReasonLimitReached || len(changes(w.docker.Calls)) != 0 {
		t.Errorf("Run() = %+v, %v after %q; want it refused by the limit and nothing changed", result, err, w.docker.Calls)
	}
}

func TestStart_ForARequestHoldsItsPlaceUntilTheWorkerIsReadyAndNoLonger(t *testing.T) {
	w := requestWorld()
	held := map[string]bool{}
	w.docker.OnCall = func(call string) { held[call] = slices.Contains(w.locks.Reserved, "scratch") }

	result, err := carryOut(t, w, ng.RequestStart)

	if err != nil || !result.Running || !held["create ng-scratch"] || !held["boot ng-scratch"] || len(w.locks.Reserved) != 0 {
		t.Errorf("Run() = %+v, %v with its place held at %v and %v after; want it held as the worker is made and boots, and then let go", result, err, held, w.locks.Reserved)
	}
}

func TestStart_ARestartCutOffAfterItsStopIsFinishedThoughTheLimitIsReachedSince(t *testing.T) {
	w := workerWorld()
	w.docker.BootFails = "cut off"
	if _, err := carryOut(t, w, ng.RequestRestart); err != nil {
		t.Fatal(err)
	}
	stopped := w.docker.Container == ng.ContainerStopped
	w.docker.BootFails, w.docker.Listed = "", runningWorkers(6)

	result, err := carryOut(t, w, ng.RequestRestart)

	if !stopped || err != nil || !result.Running {
		t.Errorf("Run() = %+v, %v after the worker was left stopped: %t; want it running again", result, err, stopped)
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

func TestStart_ForARequestThatIsRefusedHoldsNoPlace(t *testing.T) {
	w := workerWorld()
	w.docker.Standing.Owner = "other"

	result, err := carryOut(t, w, ng.RequestRestart)

	if err != nil || !result.Failed() || w.locks.Reservations != 0 {
		t.Errorf("Run() = %+v, %v having held %d places; want it refused and none held", result, err, w.locks.Reservations)
	}
}
