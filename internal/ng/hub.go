package ng

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	// MostHubText is the most bytes of one text the hub keeps.
	MostHubText = 64 << 10
	// MostInbox is the most bytes one look at an inbox returns, by HubMessage.InboxSize, so no flood of messages makes it too large to read.
	MostInbox = MostHubText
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
// Its JSON is what the hidden ng hub agents prints for the ng on the Mac.
type HubAgent struct {
	Target string  `json:"agent"`
	Role   HubRole `json:"role"`
	// TokenHash is the hash of the token the agent calls with.
	TokenHash TokenHash `json:"token_hash"`
}

// HubMessageKind says what a message asks of its recipient: an answer, for a question, or only that it is acknowledged.
type HubMessageKind string

// The kinds of message agents send one another.
const (
	MessagePlain    HubMessageKind = "message"
	MessageQuestion HubMessageKind = "question"
	MessageAnswer   HubMessageKind = "answer"
)

func (k HubMessageKind) known() bool {
	return k == MessagePlain || k == MessageQuestion || k == MessageAnswer
}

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

// inboxEntry is far above what an inbox entry holds besides its text and sender: its ID, kind, time, field names and notice.
const inboxEntry = 512

// InboxSize is how many bytes the message takes in an inbox, its text counted as JSON escapes it, which can make it six times longer.
func (m HubMessage) InboxSize() int {
	text, _ := json.Marshal(m.Text) //nolint:errcheck // a string always encodes
	return len(text) + len(m.From) + inboxEntry
}

// FitsInbox reports whether a message of next bytes, by InboxSize, fits in a look at an inbox that holds sofar: always the first, then any within MostInbox.
func FitsInbox(sofar, next int) bool {
	return sofar == 0 || sofar+next <= MostInbox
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
	// ErrTooManyRequests refuses a request from an orchestrator that has RequestAction.MostOpen like it waiting.
	ErrTooManyRequests = errors.New("you have too many requests ng has not answered yet; wait for one of them")
	// ErrTooManyWaiting refuses a call while RequestAction.MostOpen of its orchestrator's calls like it wait for an answer.
	ErrTooManyWaiting = errors.New("too many of your calls wait for ng already; wait for one of them")
	// ErrStillAsked ends a caller's wait for a request that is still open. Asking the same again joins it, but for a read, which is asked anew.
	ErrStillAsked = errors.New("ng has not answered yet, and goes on with what you asked: make the same call again to wait for it")
	// ErrRequestGone is returned for a request whose store was made again while it waited.
	ErrRequestGone = errors.New("the hub lost your request: ng_siblings says which workers you have now")
	// ErrNoOpenMessage is returned for acknowledging anything but an open message sent to the caller, in one wording whatever the cause.
	ErrNoOpenMessage = errors.New("you have no open message of that ID; a question is closed with ng_answer")
)
