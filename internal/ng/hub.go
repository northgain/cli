package ng

import (
	"errors"
	"time"
)

const (
	// MostHubText is the most bytes of one text the hub keeps.
	MostHubText = 64 << 10
	// HubCallsKept is how long the hub's audit keeps a call.
	HubCallsKept = 30 * 24 * time.Hour
)

// HubRole says which of the hub's tools an agent may call.
type HubRole string

// The roles the hub gives agents.
const (
	RoleWorker       HubRole = WorkerKind
	RoleOrchestrator HubRole = OrchestratorKind
)

// Known reports whether the role is one the hub gives.
func (r HubRole) Known() bool {
	return r == RoleWorker || r == RoleOrchestrator
}

// RoleOf is the role the hub gives an agent of a kind: an orchestrator's, or a worker's for every other kind.
func RoleOf(kind string) HubRole {
	if kind == OrchestratorKind {
		return RoleOrchestrator
	}
	return RoleWorker
}

// HubAgent is an agent the hub knows, by its target. The hub knows who calls only from the agent's token.
type HubAgent struct {
	Target string
	Role   HubRole
}

// HubMessage is what one agent sent another through the hub. A zero time is a step that has not happened.
type HubMessage struct {
	ID      int64
	From    string
	To      string
	Text    string
	SentAt  time.Time
	WokenAt time.Time
	ReadAt  time.Time
	AckedAt time.Time
}

// RequestAction is what an orchestrator asks ng to do to one of its workers.
type RequestAction string

// The actions an orchestrator may request.
const (
	RequestStart   RequestAction = "start"
	RequestStop    RequestAction = "stop"
	RequestRestart RequestAction = "restart"
	RequestRemove  RequestAction = "remove"
)

// Known reports whether the action is one an orchestrator may request.
func (a RequestAction) Known() bool {
	switch a {
	case RequestStart, RequestStop, RequestRestart, RequestRemove:
		return true
	}
	return false
}

// HubRequest is what an orchestrator asked ng to do, and ng's answer. A zero AnsweredAt is a request not yet answered.
type HubRequest struct {
	ID           int64
	Orchestrator string
	Worker       string
	Action       RequestAction
	// Details holds the choices the action takes, such as a start's, as the hub received them.
	Details    string
	MadeAt     time.Time
	Answer     string
	AnsweredAt time.Time
}

// HubCall is one call to a tool of the hub: who asked what, and when.
type HubCall struct {
	At     time.Time
	Caller string
	Tool   string
	Input  string
}

// AuditedCall is a call as the hub's audit keeps it, with what the hub answered.
type AuditedCall struct {
	HubCall
	Output string
}

var (
	// ErrHasOrchestrator is returned for a worker that another orchestrator already has.
	ErrHasOrchestrator = errors.New("the worker already has an orchestrator")
	// ErrTextTooLong is returned for a text longer than MostHubText.
	ErrTextTooLong = errors.New("the text is longer than the hub keeps")
)
