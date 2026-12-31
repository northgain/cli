package message

import (
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestInbox_ListsWhatTheStoreKeepsForTheCaller(t *testing.T) {
	open := []ng.HubMessage{{ID: 7, Kind: ng.MessageQuestion, From: "301", To: "split-epic", Text: "Which table?"}}
	box := &mailbox{inbox: open, more: true}
	i := Inbox{Mailbox: box}

	result, err := i.Run(t.Context(), InboxInput{Caller: orchestratorAgent("split-epic"), At: sentAt()})

	if err != nil || !slices.Equal(result.Messages, open) || !result.More || !slices.Equal(box.looked, []string{"split-epic at 2026-12-31T09:00:00Z"}) {
		t.Errorf("Run = %+v, %v, looked %v; want the caller's messages, more, and one look at its time", result, err, box.looked)
	}
}

func TestInbox_PassesOnAStoreFailure(t *testing.T) {
	broken := errors.New("disk I/O error")
	i := Inbox{Mailbox: &mailbox{err: broken}}

	_, err := i.Run(t.Context(), InboxInput{Caller: workerAgent("301"), At: sentAt()})

	if !errors.Is(err, broken) {
		t.Errorf("Run error = %v, want it to wrap %v", err, broken)
	}
}
