package message

import (
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestAck_AcknowledgesAsTheCaller(t *testing.T) {
	box := &mailbox{}
	a := Ack{Mailbox: box}

	err := a.Run(t.Context(), AckInput{Caller: workerAgent("301"), Message: 7, At: sentAt()})

	if err != nil || !slices.Equal(box.acked, []ackCall{{id: 7, recipient: "301", at: sentAt()}}) {
		t.Errorf("Run = %v, acked %+v; want message 7 acknowledged by 301", err, box.acked)
	}
}

func TestAck_PassesOnARefusalOrAStoreFailure(t *testing.T) {
	broken := errors.New("disk I/O error")
	for _, want := range []error{ng.ErrNoOpenMessage, broken} {
		t.Run(want.Error(), func(t *testing.T) {
			a := Ack{Mailbox: &mailbox{ackErr: want}}

			err := a.Run(t.Context(), AckInput{Caller: workerAgent("301"), Message: 7, At: sentAt()})

			if !errors.Is(err, want) {
				t.Errorf("Run error = %v, want it to wrap %v", err, want)
			}
		})
	}
}
