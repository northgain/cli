package agent

import (
	"reflect"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func (w *world) stop() Stop {
	return Stop{Locks: w.locks, Containers: w.docker, Requests: w.docker, Hub: agenttest.Hub(), UserStops: w.stops, Now: agenttest.StoppedAt}
}

func TestStop_StopsARunningAgentAndASecondRunOnlyRecordsItAgain(t *testing.T) {
	w := newWorld()
	w.docker = ready()

	first, firstErr := w.stop().Run(t.Context(), StopInput{Target: "scratch"})
	second, secondErr := w.stop().Run(t.Context(), StopInput{Target: "scratch"})

	if firstErr != nil || !reflect.DeepEqual(first.Agent, agenttest.Scratch()) || !first.Found || !slices.Equal(first.Actions, []ng.EndAction{ng.RecordUserStop, ng.StopContainer}) {
		t.Errorf("first Run() = %+v, %v, want worker scratch found and stopped", first, firstErr)
	}
	if secondErr != nil || !second.Found || !slices.Equal(second.Actions, []ng.EndAction{ng.RecordUserStop}) {
		t.Errorf("second Run() = %+v, %v, want it found and only the record set again", second, secondErr)
	}
	if want := []string{"stop ng-scratch"}; !slices.Equal(w.docker.Calls, want) {
		t.Errorf("calls = %v, want %v", w.docker.Calls, want)
	}
	if w.docker.Container != ng.ContainerStopped || w.locks.Released != 2 {
		t.Errorf("container is %q and the lock was released %d times, want stopped and 2", w.docker.Container, w.locks.Released)
	}
}
