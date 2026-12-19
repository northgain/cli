package agent

import (
	"cmp"
	"context"
	"slices"

	"github.com/northgain/cli/internal/ng"
)

// Lister reads the agents' containers.
type Lister interface {
	ListAgents(ctx context.Context) ([]ng.AgentContainer, error)
}

// List lists every agent and how its container is doing.
type List struct {
	Containers Lister
}

// ListInput asks for every agent.
type ListInput struct{}

// ListResult is every agent, by kind, then oldest first.
type ListResult struct {
	Agents []ng.ListedAgent
}

// Run lists the agents. A container ng labelled that is not an agent's is left out.
func (l List) Run(ctx context.Context, _ ListInput) (ListResult, error) {
	containers, err := l.Containers.ListAgents(ctx)
	if err != nil {
		return ListResult{}, err //nolint:wrapcheck // the adapter says what it listed
	}
	result := ListResult{Agents: []ng.ListedAgent{}}
	for _, container := range containers {
		if agent, found := container.Listed(); found {
			result.Agents = append(result.Agents, agent)
		}
	}
	slices.SortFunc(result.Agents, func(a, b ng.ListedAgent) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), a.Created.Compare(b.Created), cmp.Compare(a.Target, b.Target))
	})
	return result, nil
}
