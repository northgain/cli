package message

import (
	"errors"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestSend_SendsAQuestionAsOne(t *testing.T) {
	box := &mailbox{}
	s := Send{Mailbox: box}

	result, err := s.Run(t.Context(), SendInput{Caller: workerAgent("301"), To: "split-epic", Text: "Which table?", Question: true, At: sentAt()})

	if err != nil || result.ID != 1 || len(box.sent) != 1 || box.sent[0].Kind != ng.MessageQuestion {
		t.Errorf("Run = %+v, %v, sent %+v; want one question", result, err, box.sent)
	}
}

func TestSend_RefusesTextTheHubCannotKeepBeforeLookingAnyoneUp(t *testing.T) {
	s := Send{Mailbox: &mailbox{err: errors.New("the store must not be asked")}}

	_, err := s.Run(t.Context(), SendInput{Caller: workerAgent("301"), To: "split-epic", Text: " \n", At: sentAt()})

	if !errors.Is(err, ng.ErrEmptyText) {
		t.Errorf("Run error = %v, want %v", err, ng.ErrEmptyText)
	}
}

func TestSend_PassesOnARefusalOrAStoreFailure(t *testing.T) {
	for _, want := range []error{ng.ErrNoSuchAgent, errors.New("disk I/O error")} {
		t.Run(want.Error(), func(t *testing.T) {
			s := Send{Mailbox: &mailbox{err: want}}

			_, err := s.Run(t.Context(), SendInput{Caller: workerAgent("301"), To: "split-epic", Text: "Hello", At: sentAt()})

			if !errors.Is(err, want) {
				t.Errorf("Run error = %v, want it to wrap %v", err, want)
			}
		})
	}
}
