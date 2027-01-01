package ng

import "time"

// UserStop is ng's record, on the Mac, that the user stopped a worker, which its orchestrator may then not start.
type UserStop struct {
	// Token is the hash of the stopped worker's hub token, so one made again under its name is not held by it.
	Token TokenHash
	// At is when the user stopped it.
	At time.Time
	// Unread means the record is there and ng could not read it.
	Unread bool
}

func (s *UserStop) names(found Agent) bool {
	return s != nil && !s.Unread && s.Token == found.HubToken
}

// PlanUserStop is PlanStop for the user, which also records the stop of a worker that an orchestrator could start, before anything stops.
// One already stopped is recorded too, since its orchestrator may be who stopped it.
func PlanUserStop(found Agent, state ContainerState, before *UserStop) ([]EndAction, *Diagnostic) {
	actions, refused := PlanStop(found, state)
	if refused != nil || state == ContainerMissing || found.Kind != WorkerKind || !found.HasHubToken() || before.names(found) {
		return actions, refused
	}
	return append([]EndAction{RecordUserStop}, actions...), nil
}

// refuseUserStopped refuses to start a worker the user stopped, unless its orchestrator says they agreed.
// They agreed to lift only a stop from before the request, and only for one run, so a later stop holds when the request is carried out or joined late.
func (asked StartRequest) refuseUserStopped(found StartSnapshot, ranSince bool) *Diagnostic {
	if found.UserStop == nil || found.Container == ContainerMissing || asked.For.UserAgreed && !ranSince && !found.UserStop.At.After(asked.For.MadeAt) {
		return nil
	}
	refused := Diagnostic{Severity: SeverityError, Fix: "ask the user, and once they agree call ng_request_start with user_agreed"}
	switch {
	case found.UserStop.Unread:
		refused.Reason, refused.Summary = ReasonCheckFailed, "ng cannot tell whether the user stopped "+found.Existing.Named()+", so it stays as it is"
	case found.UserStop.names(found.Existing):
		refused.Reason, refused.Summary = ReasonStoppedByUser, "The user told ng to stop "+found.Existing.Named()+", so ng does not start it"
	default:
		return nil
	}
	return &refused
}
