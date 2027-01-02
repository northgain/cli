package message

import (
	"context"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Mailbox keeps the messages agents send one another, and closes each only for its recipient.
type Mailbox interface {
	// Send and AnswerQuestion refuse an agent the sender does not reach as they keep the message, so none slips past the move of either.
	Send(ctx context.Context, message ng.HubMessage) (int64, error)
	OpenQuestion(ctx context.Context, id int64, recipient string) (ng.HubMessage, bool, error)
	AnswerQuestion(ctx context.Context, question int64, answer ng.HubMessage) (int64, error)
	OpenMessages(ctx context.Context, recipient string, at time.Time) ([]ng.HubMessage, bool, error)
	Ack(ctx context.Context, id int64, recipient string, at time.Time) error
}
