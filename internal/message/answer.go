package message

import (
	"context"
	"fmt"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// Answer closes a question by sending its asker the answer.
type Answer struct {
	Mailbox Mailbox
}

// AnswerInput names the caller, as the hub knows it from its token, the question it answers and the answer.
type AnswerInput struct {
	Caller   ng.HubAgent
	Question int64
	Text     string
	At       time.Time
}

// AnswerResult is the ID of the answer kept.
type AnswerResult struct {
	ID int64
}

// Run refuses text the hub cannot keep, then, with ng.ErrNoOpenQuestion, anything but an open question to the caller. The mailbox refuses an asker out of its reach so too.
func (a Answer) Run(ctx context.Context, in AnswerInput) (AnswerResult, error) {
	if err := ng.CheckHubText(in.Text); err != nil {
		return AnswerResult{}, fmt.Errorf("check the text: %w", err)
	}
	question, open, err := a.Mailbox.OpenQuestion(ctx, in.Question, in.Caller.Target)
	if err != nil {
		return AnswerResult{}, fmt.Errorf("find question %d: %w", in.Question, err)
	}
	if !open {
		return AnswerResult{}, ng.ErrNoOpenQuestion
	}

	id, err := a.Mailbox.AnswerQuestion(ctx, in.Question, ng.HubMessage{From: in.Caller.Target, To: question.From, Text: in.Text, SentAt: in.At})
	if err != nil {
		return AnswerResult{}, fmt.Errorf("answer question %d: %w", in.Question, err)
	}
	return AnswerResult{ID: id}, nil
}
