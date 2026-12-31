package message

import (
	"errors"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestAck_ClosesAMessageOnceAndOnlyForItsRecipient(t *testing.T) {
	tests := []struct {
		name    string
		caller  ng.HubAgent
		message int64
		want    error
	}{
		{name: "its recipient acknowledges a message", caller: orchestratorAgent("split-epic"), message: 2},
		{name: "another agent's message is refused", caller: workerAgent("301"), message: 2, want: ng.ErrNoOpenMessage},
		{name: "a question is refused", caller: orchestratorAgent("split-epic"), message: 1, want: ng.ErrNoOpenMessage},
		{name: "a message that does not exist is refused", caller: orchestratorAgent("split-epic"), message: 9, want: ng.ErrNoOpenMessage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			box := asked()
			a := Ack{Mailbox: box}

			err := a.Run(t.Context(), AckInput{Caller: tt.caller, Message: tt.message, At: answeredAt()})

			if !errors.Is(err, tt.want) {
				t.Fatalf("Run error = %v, want %v", err, tt.want)
			}
			if tt.want != nil {
				return
			}
			if !box.messages[1].AckedAt.Equal(answeredAt()) {
				t.Errorf("acknowledged at %s, want %s", box.messages[1].AckedAt, answeredAt())
			}
			if again := a.Run(t.Context(), AckInput{Caller: tt.caller, Message: tt.message, At: answeredAt()}); !errors.Is(again, ng.ErrNoOpenMessage) {
				t.Errorf("a second Run: %v, want %v", again, ng.ErrNoOpenMessage)
			}
		})
	}
}
