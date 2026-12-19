package agent

import (
	"errors"
	"slices"
	"testing"
	"time"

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
