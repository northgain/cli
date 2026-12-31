package message

import (
	"context"
	"fmt"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Ack closes a message that asks no answer.
type Ack struct {
	Mailbox Mailbox
}

// AckInput names the caller, as the hub knows it from its token, and the message it acknowledges.
type AckInput struct {
	Caller  ng.HubAgent
	Message int64
	At      time.Time
}

// Run acknowledges an open message to the caller, and refuses anything else with ng.ErrNoOpenMessage.
func (a Ack) Run(ctx context.Context, in AckInput) error {
	if err := a.Mailbox.Ack(ctx, in.Message, in.Caller.Target, in.At); err != nil {
		return fmt.Errorf("acknowledge message %d: %w", in.Message, err)
	}
	return nil
}
