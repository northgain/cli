package message

import (
	"context"
	"fmt"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Send keeps a message or a question from one agent to another on its team.
type Send struct {
	Teams   Teams
	Mailbox Mailbox
}

// SendInput names the caller, as the hub knows it from its token, and what it sends to whom.
type SendInput struct {
	Caller   ng.HubAgent
	To       string
	Text     string
	Question bool
	At       time.Time
}

// SendResult is the ID of the message kept.
type SendResult struct {
	ID int64
}

// Run refuses text the hub cannot keep, then an agent the caller may not reach, with ng.ErrNoSuchAgent whether it exists or not.
func (s Send) Run(ctx context.Context, in SendInput) (SendResult, error) {
	if err := ng.CheckHubText(in.Text); err != nil {
		return SendResult{}, fmt.Errorf("check the text: %w", err)
	}
	ok, err := reaches(ctx, s.Teams, in.Caller, in.To)
	if err != nil {
		return SendResult{}, err
	}
	if !ok {
		return SendResult{}, ng.ErrNoSuchAgent
	}
	kind := ng.MessagePlain
	if in.Question {
		kind = ng.MessageQuestion
	}
	id, err := s.Mailbox.Send(ctx, ng.HubMessage{Kind: kind, From: in.Caller.Target, To: in.To, Text: in.Text, SentAt: in.At})
	if err != nil {
		return SendResult{}, fmt.Errorf("send a %s to %s: %w", kind, in.To, err)
	}
	return SendResult{ID: id}, nil
}
