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

// CountWorkers counts each worker that runs, as containers say, or that starting names as being started, once.
func CountWorkers(target string, containers []AgentContainer, starting []string) RunningWorkers {
	var counted RunningWorkers
	others := slices.Clone(starting)
	for _, container := range containers {
		listed, found := container.Listed()
		if !found || listed.Kind != WorkerKind || !container.State.Up() {
			continue
		}
		others = append(others, listed.Target)
		counted.Itself = counted.Itself || listed.Target == target
	}
	slices.Sort(others)
	counted.Others = slices.DeleteFunc(slices.Compact(others), func(other string) bool { return other == target })
	return counted
}

// refuseOverLimit never refuses a restart that ng run was cut off in: the worker ran when it was asked for, and would be left stopped.
func (asked StartRequest) refuseOverLimit(settings StartSettings, found StartSnapshot) *Diagnostic {
	cutShort := asked.For.Action == RequestRestart && found.Standing.WasRunning && !found.Container.Up()
	if found.Workers.Itself || cutShort || len(found.Workers.Others) < settings.MaxWorkers {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonLimitReached,
		Summary:  "An orchestrator starts a worker only while fewer than " + strconv.Itoa(settings.MaxWorkers) + " run on the user's Mac, and " + strconv.Itoa(len(found.Workers.Others)) + " run or are starting",
		Fix:      "stop a worker of yours that is done with ng_request_stop, or ask the user to stop one or to raise max_workers in config.toml",
	}
}
