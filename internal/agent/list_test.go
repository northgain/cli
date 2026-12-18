package agent

import (
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestList_ListsEachAgentByNameAndLeavesOutOtherContainers(t *testing.T) {
	notes := ng.Agent{Target: "notes", Kind: "worker", Harness: "fake"}
	w := newWorld()
	w.docker.Listed = []ng.AgentContainer{
		{Name: "ng-scratch", Labels: scratchWorker().Labels(), State: ng.ContainerRunning},
		{Name: "ng-other", Labels: ng.ImageLabels(), State: ng.ContainerRunning},
		{Name: "ng-notes", Labels: notes.Labels(), State: ng.ContainerStopped, ExitCode: 1},
	}

	result, err := List{Containers: w.docker}.Run(t.Context(), ListInput{})

	want := []ng.ListedAgent{{Agent: notes, State: ng.AgentFailed}, {Agent: scratchWorker(), State: ng.AgentRunning}}
	if err != nil || !slices.Equal(result.Agents, want) {
		t.Errorf("Run() = %+v, %v, want %+v", result, err, want)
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
