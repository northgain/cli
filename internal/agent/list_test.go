package agent

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func TestList_ListsAgentsByKindThenOldestFirst(t *testing.T) {
	first := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	container := func(target, kind string, created time.Time) ng.AgentContainer {
		agent := ng.Agent{Target: target, Kind: kind, Harness: "fake"}
		return ng.AgentContainer{Name: agent.Container(), Labels: agent.Labels(), State: ng.ContainerRunning, Created: created}
	}
	w := newWorld()
	w.docker.Listed = []ng.AgentContainer{
		container("alpha", "worker", first.Add(time.Hour)),
		container("zulu", "worker", first),
		container("mike", "griller", first),
		container("bravo", "griller", first),
	}

	result, err := List{Containers: w.docker}.Run(t.Context(), ListInput{})

	var got []string
	for _, listed := range result.Agents {
		got = append(got, listed.Target)
	}
	if want := []string{"bravo", "mike", "zulu", "alpha"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("Run() listed %v, %v, want %v", got, err, want)
	}
}

func TestList_ReportsWhyDockerCouldNotList(t *testing.T) {
	w := newWorld()
	w.docker.ListErr = errors.New("docker is not running")

	_, err := List{Containers: w.docker}.Run(t.Context(), ListInput{})

	if !errors.Is(err, w.docker.ListErr) {
		t.Errorf("Run() error = %v, want %v", err, w.docker.ListErr)
	}
}

func TestList_SaysWhatEachRunningAgentIsDoing(t *testing.T) {
	question := ng.Activity{State: ng.AgentBlocked, BlockedOn: ng.BlockedOnQuestion, Message: "Tea or coffee?"}
	busy := errors.New("docker is busy")
	tests := []struct {
		name     string
		state    ng.ContainerState
		signals  ng.Activity
		fails    error
		want     ng.Activity
		wantRead bool
	}{
		{name: "a harness that signals is doing what it says", state: ng.ContainerRunning, signals: question, want: question, wantRead: true},
		{name: "a harness that never signalled is only running", state: ng.ContainerRunning, want: ng.Activity{State: ng.AgentRunning}, wantRead: true},
		{name: "a stopped agent's last signal no longer counts", state: ng.ContainerStopped, signals: question, want: ng.Activity{State: ng.AgentStopped}, wantRead: true},
		{name: "an agent whose status cannot be read is running, with why", state: ng.ContainerRunning, fails: busy, want: ng.Activity{State: ng.AgentRunning}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agent := ng.Agent{Target: "alpha", Kind: "worker", Harness: "fake"}
			w := newWorld()
			w.docker.Listed = []ng.AgentContainer{{Name: "ng-alpha", Labels: agent.Labels(), State: tt.state}}
			w.docker.Activities = map[string]ng.Activity{"ng-alpha": tt.signals}
			w.docker.ActivityErrs = map[string]error{"ng-alpha": tt.fails}

			result, err := List{Containers: w.docker}.Run(t.Context(), ListInput{})

			if err != nil || len(result.Agents) != 1 {
				t.Fatalf("Run() = %+v, %v, want one agent", result, err)
			}
			got := result.Agents[0]
			if got.Activity != tt.want {
				t.Errorf("activity = %+v, want %+v", got.Activity, tt.want)
			}
			if read := got.Unread == nil; read != tt.wantRead {
				t.Errorf("diagnostic = %+v, want none %t", got.Unread, tt.wantRead)
			}
		})
	}
}

func TestList_OneAgentThatDockerHangsOnHidesNoOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var listed []ng.AgentContainer
		for _, target := range []string{"alpha", "bravo"} {
			agent := ng.Agent{Target: target, Kind: "worker", Harness: "fake"}
			listed = append(listed, ng.AgentContainer{Name: agent.Container(), Labels: agent.Labels(), State: ng.ContainerRunning})
		}
		w := newWorld()
		w.docker.Listed, w.docker.ActivityHangs = listed, "ng-alpha"
		w.docker.Activities = map[string]ng.Activity{"ng-bravo": {State: ng.AgentDone}}

		result, err := List{Containers: w.docker}.Run(t.Context(), ListInput{})

		if err != nil || len(result.Agents) != 2 {
			t.Fatalf("Run() = %+v, %v, want both agents", result, err)
		}
		alpha, bravo := result.Agents[0], result.Agents[1]
		if alpha.State != ng.AgentRunning || alpha.Unread == nil || bravo.State != ng.AgentDone {
			t.Errorf("alpha is %q, unread %+v, and bravo %q; want alpha running, with why, and bravo done", alpha.State, alpha.Unread, bravo.State)
		}
	})
}

func TestList_AgentThatEndedWhileItWasReadIsListedAsItIsNow(t *testing.T) {
	agent := ng.Agent{Target: "alpha", Kind: "worker", Harness: "fake"}
	running := ng.AgentContainer{Name: agent.Container(), Labels: agent.Labels(), State: ng.ContainerRunning}
	stopped := running
	stopped.State = ng.ContainerStopped
	tests := []struct {
		name string
		now  []ng.AgentContainer
		want []ng.AgentState
	}{
		{name: "stopped", now: []ng.AgentContainer{stopped}, want: []ng.AgentState{ng.AgentStopped}},
		{name: "removed", now: nil, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			w.docker.Listed = []ng.AgentContainer{running}
			ending := endingLister{Docker: w.docker, now: tt.now}

			result, err := List{Containers: ending}.Run(t.Context(), ListInput{})

			var got []ng.AgentState
			for _, listed := range result.Agents {
				got = append(got, listed.State)
				if listed.Unread != nil {
					t.Errorf("listed with %+v, want no diagnostic", listed.Unread)
				}
			}
			if err != nil || !slices.Equal(got, tt.want) {
				t.Errorf("Run() listed %v, %v, want %v", got, err, tt.want)
			}
		})
	}
}

// endingLister is a Docker whose containers become now as soon as one is read.
type endingLister struct {
	*agenttest.Docker
	now []ng.AgentContainer
}

func (l endingLister) Activity(context.Context, string) (ng.Activity, error) {
	l.Listed = l.now
	return ng.Activity{}, errors.New("the container is not running")
}
