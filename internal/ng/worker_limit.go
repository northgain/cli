package ng

import (
	"slices"
	"strconv"
)

// UserStop is ng's record, on the Mac, that the user stopped a worker, which its orchestrator may then not start.
type UserStop struct {
	// Token is the hash of the stopped worker's hub token, so one made again under its name is not held by it.
	Token TokenHash
	// Unread means the record is there and ng could not read it.
	Unread bool
}

// stops reports whether the record is of this very agent, as far as ng can tell.
func (s *UserStop) stops(found Agent) bool {
	return s != nil && (s.Unread || s.Token == found.HubToken)
}

// PlanUserStop is PlanStop for the user, which also records the stop of a worker that an orchestrator could start, before anything stops.
// One already stopped is recorded too, since its orchestrator may be who stopped it.
func PlanUserStop(found Agent, state ContainerState, before *UserStop) ([]EndAction, *Diagnostic) {
	actions, refused := PlanStop(found, state)
	recorded := before != nil && !before.Unread && before.Token == found.HubToken
	if refused != nil || state == ContainerMissing || found.Kind != WorkerKind || !found.HasHubToken() || recorded {
		return actions, refused
	}
	return append([]EndAction{RecordUserStop}, actions...), nil
}

// OtherWorkers is every worker but target that runs, as containers say, or that starting names as being started, each once.
func OtherWorkers(target string, containers []AgentContainer, starting []string) []string {
	others := slices.Clone(starting)
	for _, container := range containers {
		if listed, found := container.Listed(); found && listed.Kind == WorkerKind && container.State.Up() {
			others = append(others, listed.Target)
		}
	}
	slices.Sort(others)
	return slices.DeleteFunc(slices.Compact(others), func(other string) bool { return other == target })
}

// refuseUserStopped refuses to start a worker the user stopped, unless its orchestrator says they agreed.
func (asked StartRequest) refuseUserStopped(found StartSnapshot) *Diagnostic {
	if asked.For.UserAgreed || found.Container == ContainerMissing || !found.UserStop.stops(found.Existing) {
		return nil
	}
	refused := Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonStoppedByUser,
		Summary:  "The user stopped " + found.Existing.Named() + ", so it stays stopped",
		Fix:      "ask the user, and once they agree call ng_request_start with user_agreed",
	}
	if found.UserStop.Unread {
		refused.Reason, refused.Summary = ReasonCheckFailed, "ng cannot tell whether the user stopped "+found.Existing.Named()+", so it stays as it is"
	}
	return &refused
}

// refuseOverLimit refuses a start that would have more workers run at once than the settings let an orchestrator have. A worker that runs adds none.
func refuseOverLimit(settings StartSettings, found StartSnapshot) *Diagnostic {
	if found.Container.Up() || len(found.OtherWorkers) < settings.MaxWorkers {
		return nil
	}
	return &Diagnostic{
		Severity: SeverityError,
		Reason:   ReasonLimitReached,
		Summary:  "An orchestrator starts a worker only while fewer than " + strconv.Itoa(settings.MaxWorkers) + " run on the user's Mac, and " + strconv.Itoa(len(found.OtherWorkers)) + " run or are starting",
		Fix:      "stop a worker of yours that is done with ng_request_stop, or ask the user to stop one or to raise max_workers in config.toml",
	}
}
