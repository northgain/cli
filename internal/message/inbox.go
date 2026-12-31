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

// InboxResult is the caller's open questions and messages, oldest first.
type InboxResult struct {
	Messages []ng.HubMessage
}

// Run lists the caller's open questions and messages, and records the first time each was read.
func (i Inbox) Run(ctx context.Context, in InboxInput) (InboxResult, error) {
	messages, err := i.Mailbox.OpenMessages(ctx, in.Caller.Target, in.At)
	if err != nil {
		return InboxResult{}, fmt.Errorf("read the inbox of %s: %w", in.Caller.Target, err)
	}
	return InboxResult{Messages: messages}, nil
}
