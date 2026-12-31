package ng

import (
	"errors"
	"strings"
	"time"
)

const (
	// MostHubText is the most bytes of one text the hub keeps.
	MostHubText = 64 << 10
	// MostInboxText is the most bytes of text one look at an inbox returns, so two long messages never make an inbox too large to read.
	MostInboxText = MostHubText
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

// HubMessageKind says what a message asks of its recipient: an answer, for a question, or only that it is acknowledged.
type HubMessageKind string

// The kinds of message agents send one another.
const (
	MessagePlain    HubMessageKind = "message"
	MessageQuestion HubMessageKind = "question"
	MessageAnswer   HubMessageKind = "answer"
)

// HubMessage is what one agent sent another through the hub. A zero time is a step that has not happened.
// A question is open until it is answered, and any other message until it is acknowledged.
type HubMessage struct {
	ID   int64
	Kind HubMessageKind
	// Question is the question an answer answers, and 0 for any other kind.
	Question int64
	From     string
	To       string
	Text     string
	SentAt   time.Time
	WokenAt  time.Time
	ReadAt   time.Time
	AckedAt  time.Time
}

// FitInbox keeps the oldest of an inbox's messages whose texts fit in MostInboxText, always at least one, and says whether more wait behind them.
func FitInbox(messages []HubMessage) ([]HubMessage, bool) {
	total := 0
	for i, m := range messages {
		total += len(m.Text)
		if i > 0 && total > MostInboxText {
			return messages[:i], true
		}
	}
	return messages, false
}

// CheckHubText refuses the text of a message or an answer that holds nothing, or that is longer than the hub keeps.
func CheckHubText(text string) error {
	if strings.TrimSpace(text) == "" {
		return ErrEmptyText
	}
	if len(text) > MostHubText {
		return ErrTextTooLong
	}
	return nil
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
	// ErrEmptyText is returned for a message or an answer that holds nothing.
	ErrEmptyText = errors.New("the text is empty")
	// ErrNoSuchAgent refuses an agent the caller may not reach in the words used for one that does not exist, so a refusal says nothing of who else runs.
	ErrNoSuchAgent = errors.New("there is no agent of that name that you may reach")
	// ErrNoOpenQuestion is returned for answering anything but an open question sent to the caller, in one wording whatever the cause.
	ErrNoOpenQuestion = errors.New("you have no open question of that ID; a message is closed with ng_ack")
	// ErrNoOpenMessage is returned for acknowledging anything but an open message sent to the caller, in one wording whatever the cause.
	ErrNoOpenMessage = errors.New("you have no open message of that ID; a question is closed with ng_answer")
)
