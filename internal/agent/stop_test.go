package agent

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

// stoppedAt is when the user stops an agent in the tests.
func stoppedAt() time.Time { return time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC) }

func (w *world) stop() Stop {
	return Stop{Locks: w.locks, Containers: w.docker, Requests: w.docker, Hub: agenttest.Hub(), UserStops: w.stops, Now: stoppedAt}
}

func TestStop_StopsARunningAgentAndASecondRunPlansNothing(t *testing.T) {
	w := newWorld()
	w.docker = ready()

	first, firstErr := w.stop().Run(t.Context(), StopInput{Target: "scratch"})
	second, secondErr := w.stop().Run(t.Context(), StopInput{Target: "scratch"})

	if firstErr != nil || !reflect.DeepEqual(first.Agent, agenttest.Scratch()) || !first.Found || !slices.Equal(first.Actions, []ng.EndAction{ng.RecordUserStop, ng.StopContainer}) {
		t.Errorf("first Run() = %+v, %v, want worker scratch found and stopped", first, firstErr)
	}
	if secondErr != nil || !second.Found || len(second.Actions) != 0 {
		t.Errorf("second Run() = %+v, %v, want it found with nothing planned", second, secondErr)
	}
	if want := []string{"stop ng-scratch"}; !slices.Equal(w.docker.Calls, want) {
		t.Errorf("calls = %v, want %v", w.docker.Calls, want)
	}
	if w.docker.Container != ng.ContainerStopped || w.locks.Released != 2 {
		t.Errorf("container is %q and the lock was released %d times, want stopped and 2", w.docker.Container, w.locks.Released)
	}
}
