package ng

import (
	"errors"
	"time"
)

// Role says which of the hub's tools an agent may call.
type Role string

// The roles the hub gives agents.
const (
	RoleWorker       Role = "worker"
	RoleOrchestrator Role = "orchestrator"
)

// HubAgent is an agent the hub knows, by its target. The hub knows who calls only from the agent's token.
type HubAgent struct {
	Target string
	Role   Role
}

// Message is what one agent sent another through the hub. A zero time is a step that has not happened.
type Message struct {
	ID      int64
	From    string
	To      string
	Text    string
	SentAt  time.Time
	WokenAt time.Time
	ReadAt  time.Time
	AckedAt time.Time
}

// MessageStep is what happens to a message after it is sent.
type MessageStep int

// The steps of a message, in the order they happen.
const (
	MessageWoken MessageStep = iota + 1
	MessageRead
	MessageAcked
)

// RequestAction is what an orchestrator asks ng to do to one of its workers.
type RequestAction string

// The actions an orchestrator may request.
const (
	RequestStart   RequestAction = "start"
	RequestStop    RequestAction = "stop"
	RequestRestart RequestAction = "restart"
	RequestRemove  RequestAction = "remove"
)

// Request is what an orchestrator asked ng to do, and ng's answer. A zero AnsweredAt is a request not yet answered.
type Request struct {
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

// HubCall is one call to a tool of the hub, as its audit keeps it.
type HubCall struct {
	At     time.Time
	Caller string
	Tool   string
	Input  string
	Output string
}

var (
	// ErrHasOrchestrator is returned for a worker that another orchestrator already has.
	ErrHasOrchestrator = errors.New("the worker already has an orchestrator")
	// ErrTextTooLong is returned for text longer than the hub keeps.
	ErrTextTooLong = errors.New("the text is longer than the hub keeps")
)
