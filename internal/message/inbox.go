package message

import (
	"context"
	"fmt"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Inbox lists what was sent to an agent and is still open.
type Inbox struct {
	Mailbox Mailbox
}

// InboxInput names the caller, as the hub knows it from its token.
type InboxInput struct {
	Caller ng.HubAgent
	At     time.Time
}

// InboxResult is the oldest of the caller's open questions and messages that fit in one look, and whether more wait behind them.
type InboxResult struct {
	Messages []ng.HubMessage
	More     bool
}

// Run lists the oldest of the caller's open questions and messages, and records the first time each was read.
func (i Inbox) Run(ctx context.Context, in InboxInput) (InboxResult, error) {
	messages, more, err := i.Mailbox.OpenMessages(ctx, in.Caller.Target, in.At)
	if err != nil {
		return InboxResult{}, fmt.Errorf("read the inbox of %s: %w", in.Caller.Target, err)
	}
	return InboxResult{Messages: messages, More: more}, nil
}
