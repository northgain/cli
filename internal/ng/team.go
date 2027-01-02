package ng

import (
	"fmt"
	"slices"
)

// HubWorker is a worker the hub knows, and the orchestrator that has it.
// Its JSON is what the hidden ng hub watch prints for the ng on the Mac.
type HubWorker struct {
	HubAgent
	Orchestrator string `json:"orchestrator"`
}

// TeamWorker is one worker of an orchestrator, and how it is doing.
type TeamWorker struct {
	Target string
	// Listed is nil for one whose container is gone, or was made again since and is not the orchestrator's.
	Listed *ListedAgent
}

// TeamOf is each worker of orchestrator among known, in known's order, as found among agents.
func TeamOf(orchestrator string, known []HubWorker, agents []ListedAgent) []TeamWorker {
	var team []TeamWorker
	for _, worker := range known {
		if worker.Orchestrator != orchestrator {
			continue
		}
		one := TeamWorker{Target: worker.Target}
		if at := slices.IndexFunc(agents, func(a ListedAgent) bool { return a.HubAgent() == worker.HubAgent }); at >= 0 {
			one.Listed = &agents[at]
		}
		team = append(team, one)
	}
	return team
}

// TeamCount is how many workers an orchestrator has, and how many of them are in each state its row names.
type TeamCount struct {
	Workers, Working, Blocked, Done int
}

// Words is the count as an orchestrator's row says it, every state each time so the numbers stay in one place.
func (c TeamCount) Words() string {
	if c.Workers == 0 {
		return "No workers yet"
	}
	return fmt.Sprintf("%d working, %d blocked, %d done", c.Working, c.Blocked, c.Done)
}

// CountTeam counts the workers of a team. One that is stopped, or waits for its first work, is only among Workers.
func CountTeam(team []TeamWorker) TeamCount {
	count := TeamCount{Workers: len(team)}
	for _, worker := range team {
		if worker.Listed == nil {
			continue
		}
		switch worker.Listed.State {
		case AgentWorking:
			count.Working++
		case AgentBlocked:
			count.Blocked++
		case AgentDone:
			count.Done++
		}
	}
	return count
}
