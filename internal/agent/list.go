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
	// Waking is how a message reaches the agents, which the list says beside them.
	Waking Waking
	// Approvals is nil for a caller that does not ask which requests wait for the user.
	Approvals Approvals
}

// ListInput asks for every agent.
type ListInput struct{}

// ListResult is every agent, by kind, then oldest first, and whether a message wakes them.
type ListResult struct {
	Agents []ng.ListedAgent
	Waking ng.WakingReport
	// Approvals is each request that waits for the user, oldest first, and ApprovalsUnread why ng could not read them.
	Approvals       []ng.Approval
	ApprovalsUnread *ng.Diagnostic
}

// Run lists the agents. A container ng labelled that is not an agent's is left out.
// An agent whose status cannot be read, or not in time, is listed as running, with why, so it never hides the others.
func (l List) Run(ctx context.Context, _ ListInput) (ListResult, error) {
	agents, containers, err := l.agents(ctx)
	if err != nil {
		return ListResult{}, err
	}
	hub := l.Waking.Hub
	found := hub.Report(hub.Found(containers))
	var result ListResult
	var reading sync.WaitGroup
	if l.Approvals != nil && found.State == ng.HubAnswering {
		reading.Go(func() { result.Approvals, result.ApprovalsUnread = l.approvals(ctx, agents) })
	}
	// What was read beside it replaces each agent in a list of its own.
	result.Agents = l.read(ctx, slices.Clone(agents))
	reading.Wait()
	result.Waking = ng.ReportWaking(found, l.Waking.runner(ctx), result.Agents)
	if err := ctx.Err(); err != nil {
		return ListResult{}, fmt.Errorf("read what the agents are doing: %w", err)
	}
	return result, nil
}

// approvals asks the hub only when an orchestrator is listed, since no one else makes requests.
func (l List) approvals(ctx context.Context, agents []ng.ListedAgent) ([]ng.Approval, *ng.Diagnostic) {
	if !slices.ContainsFunc(agents, func(a ng.ListedAgent) bool { return a.Kind == ng.OrchestratorKind }) {
		return nil, nil
	}
	reading, cancel := context.WithTimeout(ctx, mostReading)
	defer cancel()
	waiting, err := l.Approvals.HubApprovals(reading, l.Waking.Hub)
	if err != nil {
		return nil, &ng.Diagnostic{
			Severity: ng.SeverityWarning, Reason: ng.ReasonCheckFailed,
			Summary: "ng could not read which requests wait for your yes", Detail: ng.Printable(err.Error()), Fix: "ng ls",
		}
	}
	return waiting, nil
}

// agents is every agent, by kind, then oldest first, with what each running one is doing not read yet, and every container listed.
func (l List) agents(ctx context.Context) ([]ng.ListedAgent, []ng.AgentContainer, error) {
	containers, err := l.Containers.ListAgents(ctx)
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // the adapter says what it listed
	}
	agents := agentsIn(containers)
	slices.SortFunc(agents, func(a, b ng.ListedAgent) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), a.Created.Compare(b.Created), cmp.Compare(a.Target, b.Target))
	})
	return agents, containers, nil
}

// read is agents with what each running one is doing, side by side, since each is a run of docker and the list waits for them all.
func (l List) read(ctx context.Context, agents []ng.ListedAgent) []ng.ListedAgent {
	var reads sync.WaitGroup
	for i, agent := range agents {
		if agent.State == ng.AgentRunning {
			reads.Go(func() { agents[i] = l.doing(ctx, agent) })
		}
	}
	reads.Wait()
	return l.lookAgain(ctx, agents)
}

func (l List) doing(ctx context.Context, agent ng.ListedAgent) ng.ListedAgent {
	reading, cancel := context.WithTimeout(ctx, mostReading)
	defer cancel()
	signalled, err := l.Containers.Activity(reading, agent.Container())
	if err != nil {
		return agent.NotRead(err)
	}
	return agent.Doing(signalled)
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
