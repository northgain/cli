package message

import (
	"context"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// mailbox is a canned fake of the store's messages: it records what each use case passes on and answers what a test sets.
// The rules of which messages are open live in the store and are tested there.
type mailbox struct {
	// question and open are what OpenQuestion answers.
	question ng.HubMessage
	open     bool
	// inbox and more are what OpenMessages answers.
	inbox []ng.HubMessage
	more  bool
	// ackErr is what Ack answers.
	ackErr error
	err    error

	sent     []ng.HubMessage
	answered []int64
	looked   []string
	acked    []ackCall
}

type ackCall struct {
	id        int64
	recipient string
	at        time.Time
}

func (f *mailbox) Send(_ context.Context, message ng.HubMessage) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	f.sent = append(f.sent, message)
	return int64(len(f.sent)), nil
}

func (f *mailbox) OpenQuestion(_ context.Context, id int64, recipient string) (ng.HubMessage, bool, error) {
	if f.err != nil {
		return ng.HubMessage{}, false, f.err
	}
	if !f.open || f.question.ID != id || f.question.To != recipient {
		return ng.HubMessage{}, false, nil
	}
	return f.question, true, nil
}

func (f *mailbox) AnswerQuestion(ctx context.Context, question int64, answer ng.HubMessage) (int64, error) {
	f.answered = append(f.answered, question)
	return f.Send(ctx, answer)
}

func (f *mailbox) OpenMessages(_ context.Context, recipient string, at time.Time) ([]ng.HubMessage, bool, error) {
	if f.err != nil {
		return nil, false, f.err
	}
	f.looked = append(f.looked, recipient+" at "+at.Format(time.RFC3339))
	return f.inbox, f.more, nil
}

func (f *mailbox) Ack(_ context.Context, id int64, recipient string, at time.Time) error {
	if f.err != nil {
		return f.err
	}
	f.acked = append(f.acked, ackCall{id: id, recipient: recipient, at: at})
	return f.ackErr
}

func sentAt() time.Time {
	return time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
}

func workerAgent(target string) ng.HubAgent {
	return ng.HubAgent{Target: target, Role: ng.RoleWorker}
}

func orchestratorAgent(target string) ng.HubAgent {
	return ng.HubAgent{Target: target, Role: ng.RoleOrchestrator}
}
