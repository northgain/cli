package agent

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func (w *world) remove() Remove {
	return Remove{Locks: w.locks, Containers: w.docker, Cleanup: w.docker, Hubs: w.start().Hubs, UserStops: w.stops}
}

// asker gives the one answer yes to every question, and keeps each question.
type asker struct {
	yes   bool
	asked []RemoveQuestion
}

func (a *asker) ConfirmRemoveAgent(_ context.Context, question RemoveQuestion) (bool, error) {
	a.asked = append(a.asked, question)
	return a.yes, nil
}

func TestRemove_YesRemovesAndASecondRunPlansNothing(t *testing.T) {
	w := newWorld()
	w.docker = ready()

	first, firstErr := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Yes: true})
	second, secondErr := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Yes: true})

	if firstErr != nil || !reflect.DeepEqual(first.Agent, agenttest.Scratch()) || !first.Found || !slices.Equal(first.Actions, []ng.EndAction{ng.RemoveContainer, ng.RevokeHubToken}) {
		t.Errorf("first Run() = %+v, %v, want worker scratch found, removed and its token revoked", first, firstErr)
	}
	if secondErr != nil || second.Found || len(second.Actions) != 0 {
		t.Errorf("second Run() = %+v, %v, want nothing found and nothing planned", second, secondErr)
	}
	if want := []string{"remove ng-scratch", "leave-hub scratch"}; !slices.Equal(w.docker.Calls, want) {
		t.Errorf("calls = %v, want %v", w.docker.Calls, want)
	}
	if w.locks.Released != 2 {
		t.Errorf("the lock was released %d times, want 2", w.locks.Released)
	}
}

func TestRemove_AsksWhetherTheAgentRunsThenRemovesOnYes(t *testing.T) {
	tests := []struct {
		name        string
		container   ng.ContainerState
		wantRunning bool
	}{
		{name: "a running agent", container: ng.ContainerRunning, wantRunning: true},
		{name: "a stopped agent", container: ng.ContainerStopped},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			w.docker.Container, w.docker.Labels = tt.container, agenttest.Scratch().Labels()
			ask := &asker{yes: true}

			result, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Ask: ask})

			want := []RemoveQuestion{{Agent: agenttest.Scratch(), Running: tt.wantRunning}}
			if !reflect.DeepEqual(ask.asked, want) {
				t.Errorf("asked %+v, want %+v", ask.asked, want)
			}
			if err != nil || w.docker.Container != ng.ContainerMissing || len(result.Actions) != 2 {
				t.Errorf("Run() = %+v, %v with the container %q, want it removed and its token revoked", result, err, w.docker.Container)
			}
		})
	}
}

func TestRemove_DeclinedRemovesNothing(t *testing.T) {
	w := newWorld()
	w.docker = ready()

	result, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Ask: &asker{}})

	if err != nil || !result.Declined || len(result.Actions) != 0 || len(w.docker.Calls) != 0 {
		t.Errorf("Run() = %+v, %v with calls %v, want it declined and nothing removed", result, err, w.docker.Calls)
	}
}

func TestRemove_NoOneToAskAndNoYesRemovesNothing(t *testing.T) {
	w := newWorld()
	w.docker = ready()

	_, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch"})

	if !errors.Is(err, ng.ErrNoOneToAsk) || len(w.docker.Calls) != 0 {
		t.Errorf("Run() = %v with calls %v, want ErrNoOneToAsk and nothing removed", err, w.docker.Calls)
	}
}

func TestRemove_RemovesEveryReaderLeftOfTheAgentEvenOnceItIsGone(t *testing.T) {
	for _, docker := range []*agenttest.Docker{ready(), {}} {
		w := newWorld()
		w.docker = docker
		w.docker.ReadersThere = []ng.Reader{{Name: "ng-scratch_read-0a1b2c3d", Created: readNow()}}

		got, err := w.remove().Run(t.Context(), RemoveInput{Target: "scratch", Yes: true})

		if err != nil || len(got.Diagnostics) != 0 || len(w.docker.ReadersThere) != 0 {
			t.Errorf("Run(found %t) = %+v, %v, readers left %+v, want every reader removed", got.Found, got, err, w.docker.ReadersThere)
		}
	}
}
