package agent

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Lister reads the agents' containers, and what a running one is doing.
type Lister interface {
	ListAgents(ctx context.Context) ([]ng.AgentContainer, error)
	Activity(ctx context.Context, container string) (ng.Activity, error)
}

// mostReading is how long each read may take, since Docker can hang on a single container. A list with an unread agent makes one read more.
const mostReading = 5 * time.Second

// List lists every agent and how it is doing.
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
// An agent whose status cannot be read, or not in time, is listed as running, with why, so it never hides the others.
func (l List) Run(ctx context.Context, _ ListInput) (ListResult, error) {
	containers, err := l.Containers.ListAgents(ctx)
	if err != nil {
		return ListResult{}, err //nolint:wrapcheck // the adapter says what it listed
	}
	result := ListResult{Agents: agentsIn(containers)}
	// Side by side, since each is a run of docker and the list waits for them all.
	var reads sync.WaitGroup
	for i, agent := range result.Agents {
		if agent.State != ng.AgentRunning {
			continue
		}
		reads.Go(func() {
			reading, cancel := context.WithTimeout(ctx, mostReading)
			defer cancel()
			signalled, err := l.Containers.Activity(reading, agent.Container())
			if err != nil {
				result.Agents[i] = agent.NotRead(err)
				return
			}
			result.Agents[i] = agent.Doing(signalled)
		})
	}
	reads.Wait()
	result.Agents = l.lookAgain(ctx, result.Agents)
	if err := ctx.Err(); err != nil {
		return ListResult{}, fmt.Errorf("read what the agents are doing: %w", err)
	}
	slices.SortFunc(result.Agents, func(a, b ng.ListedAgent) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), a.Created.Compare(b.Created), cmp.Compare(a.Target, b.Target))
	})
	return result, nil
}

func agentsIn(containers []ng.AgentContainer) []ng.ListedAgent {
	var agents []ng.ListedAgent
	for _, container := range containers {
		if agent, found := container.Listed(); found {
			agents = append(agents, agent)
		}
	}
	return agents
}

// lookAgain corrects each agent that could not be read because it stopped or was removed since it was listed.
func (l List) lookAgain(ctx context.Context, agents []ng.ListedAgent) []ng.ListedAgent {
	unread := func(a ng.ListedAgent) bool { return a.Unread != nil }
	if !slices.ContainsFunc(agents, unread) {
		return agents
	}
	looking, cancel := context.WithTimeout(ctx, mostReading)
	defer cancel()
	containers, err := l.Containers.ListAgents(looking)
	if err != nil {
		// Each agent already says why it could not be read.
		return agents
	}
	now := agentsIn(containers)
	var corrected []ng.ListedAgent
	for _, agent := range agents {
		if !unread(agent) {
			corrected = append(corrected, agent)
			continue
		}
		at := slices.IndexFunc(now, func(a ng.ListedAgent) bool { return a.Target == agent.Target })
		switch {
		case at < 0:
		case now[at].State == ng.AgentRunning:
			corrected = append(corrected, agent)
		default:
			corrected = append(corrected, now[at])
		}
	}
	return corrected
}
