package message

import (
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestSend_ReachesOnlyTheCallersTeam(t *testing.T) {
	tests := []struct {
		name   string
		caller ng.HubAgent
		to     string
		want   error
	}{
		{name: "a worker reaches its orchestrator", caller: workerAgent("301"), to: "split-epic"},
		{name: "a worker reaches a sibling", caller: workerAgent("301"), to: "302"},
		{name: "a worker does not reach itself", caller: workerAgent("301"), to: "301", want: ng.ErrNoSuchAgent},
		{name: "a worker does not reach another team's worker", caller: workerAgent("301"), to: "401", want: ng.ErrNoSuchAgent},
		{name: "a worker does not reach another orchestrator", caller: workerAgent("301"), to: "other-epic", want: ng.ErrNoSuchAgent},
		{name: "a worker with no orchestrator reaches no one", caller: workerAgent("501"), to: "301", want: ng.ErrNoSuchAgent},
		{name: "a worker does not reach an agent that does not exist", caller: workerAgent("301"), to: "999", want: ng.ErrNoSuchAgent},
		{name: "an orchestrator reaches its worker", caller: orchestratorAgent("split-epic"), to: "303"},
		{name: "an orchestrator does not reach another's worker", caller: orchestratorAgent("split-epic"), to: "401", want: ng.ErrNoSuchAgent},
		{name: "an orchestrator does not reach another orchestrator", caller: orchestratorAgent("split-epic"), to: "other-epic", want: ng.ErrNoSuchAgent},
		{name: "an orchestrator does not reach itself", caller: orchestratorAgent("split-epic"), to: "split-epic", want: ng.ErrNoSuchAgent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			box := &mailbox{}
			s := Send{Teams: twoTeams(), Mailbox: box}

			_, err := s.Run(t.Context(), SendInput{Caller: tt.caller, To: tt.to, Text: "Is the schema settled?", At: sentAt()})

			if !errors.Is(err, tt.want) {
				t.Fatalf("Run error = %v, want %v", err, tt.want)
			}
			var want []ng.HubMessage
			if tt.want == nil {
				want = []ng.HubMessage{{Kind: ng.MessagePlain, From: tt.caller.Target, To: tt.to, Text: "Is the schema settled?", SentAt: sentAt()}}
			}
			if !slices.Equal(box.sent, want) {
				t.Errorf("sent %+v, want %+v", box.sent, want)
			}
		})
	}
}

func TestSend_SendsAQuestionAsOne(t *testing.T) {
	box := &mailbox{}
	s := Send{Teams: twoTeams(), Mailbox: box}

	result, err := s.Run(t.Context(), SendInput{Caller: workerAgent("301"), To: "split-epic", Text: "Which table?", Question: true, At: sentAt()})

	if err != nil || result.ID != 1 || len(box.sent) != 1 || box.sent[0].Kind != ng.MessageQuestion {
		t.Errorf("Run = %+v, %v, sent %+v; want one question", result, err, box.sent)
	}
}

func TestSend_RefusesTextTheHubCannotKeepBeforeLookingAnyoneUp(t *testing.T) {
	s := Send{Teams: teams{err: errors.New("the store must not be asked")}, Mailbox: &mailbox{}}

	_, err := s.Run(t.Context(), SendInput{Caller: workerAgent("301"), To: "split-epic", Text: " \n", At: sentAt()})

	if !errors.Is(err, ng.ErrEmptyText) {
		t.Errorf("Run error = %v, want %v", err, ng.ErrEmptyText)
	}
}

func TestSend_PassesOnAStoreFailure(t *testing.T) {
	broken := errors.New("disk I/O error")
	s := Send{Teams: twoTeams(), Mailbox: &mailbox{err: broken}}

	_, err := s.Run(t.Context(), SendInput{Caller: workerAgent("301"), To: "split-epic", Text: "Hello", At: sentAt()})

	if !errors.Is(err, broken) {
		t.Errorf("Run error = %v, want it to wrap %v", err, broken)
	}
}
