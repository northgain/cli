package ng

import (
	"slices"
	"strconv"
)

// RunningWorkers is the workers that run on this Mac as the limit counts them, beside the one a request is for.
type RunningWorkers struct {
	// Others is every other worker that runs or is being started.
	Others []string
	// Itself means the worker the request is for runs already, so its start or restart adds none.
	Itself bool
}

// Room is how many more workers may start before limit.
func (r RunningWorkers) Room(limit int) int {
	return max(0, limit-len(r.Others))
}

// WorkerCap is how many workers run on this Mac, and the limit an orchestrator's start is refused at. The user may start more than the limit.
type WorkerCap struct {
	Running, Limit int
}

// WorkersUp names each worker that runs, whoever started it, as the limit counts them.
func WorkersUp(containers []AgentContainer) []string {
	var up []string
	for _, container := range containers {
		if listed, found := container.Listed(); found && listed.Kind == WorkerKind && container.State.Up() {
			up = append(up, listed.Target)
		}
	}
	return up
}

// CountWorkers counts each worker that runs, as containers say, or that starting names as being started, once.
func CountWorkers(target string, containers []AgentContainer, starting []string) RunningWorkers {
	up := WorkersUp(containers)
	all := slices.Concat(up, starting)
	slices.Sort(all)
	return RunningWorkers{
		Others: slices.DeleteFunc(slices.Compact(all), func(other string) bool { return other == target }),
		Itself: slices.Contains(up, target),
	}
}

// refuseOverLimit never refuses a restart that ng run was cut off in: the worker ran when it was asked for, and would be left stopped.
func (asked StartRequest) refuseOverLimit(settings StartSettings, found StartSnapshot) *Diagnostic {
	cutShort := asked.For.Action == RequestRestart && found.Standing.WasRunning && !found.Container.Up()
	if found.Workers.Itself || cutShort || found.Workers.Room(settings.MaxWorkers) > 0 {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonLimitReached,
		Summary:  "An orchestrator starts a worker only while fewer than " + strconv.Itoa(settings.MaxWorkers) + " run on the user's Mac, and " + strconv.Itoa(len(found.Workers.Others)) + " run or are starting",
		Fix:      "stop a worker of yours that is done with ng_request_stop, or ask the user to stop one or to raise max_workers in config.toml",
	}
}
