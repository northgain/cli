package message

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
)

func TestInbox_ListsWhatIsOpenOnEveryCallAndKeepsWhenItWasFirstRead(t *testing.T) {
	box := asked()
	box.messages = append(box.messages, ng.HubMessage{ID: 3, Kind: ng.KindMessage, From: "301", To: "302", Text: "Not yours.", SentAt: sentAt()})
	i := Inbox{Mailbox: box}

	first, err := i.Run(t.Context(), InboxInput{Caller: orchestratorAgent("split-epic"), At: answeredAt()})
	if err != nil {
		t.Fatal(err)
	}
	second, err := i.Run(t.Context(), InboxInput{Caller: orchestratorAgent("split-epic"), At: answeredAt().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}

	want := asked().messages
	for n := range want {
		want[n].ReadAt = answeredAt()
	}
	for _, got := range [][]ng.HubMessage{first.Messages, second.Messages} {
		if !slices.Equal(got, want) {
			t.Errorf("Run = %+v, want %+v", got, want)
		}
	}
}

func TestInbox_PassesOnAStoreFailure(t *testing.T) {
	broken := errors.New("disk I/O error")
	i := Inbox{Mailbox: &mailbox{err: broken}}

	_, err := i.Run(t.Context(), InboxInput{Caller: workerAgent("301"), At: answeredAt()})

	if !errors.Is(err, broken) {
		t.Errorf("Run error = %v, want it to wrap %v", err, broken)
	}
}
