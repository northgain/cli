package message

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// mailbox is a fake of the store's messages, keeping only what the use cases send and read.
type mailbox struct {
	messages []ng.HubMessage
	err      error
}

func (f *mailbox) Send(_ context.Context, message ng.HubMessage) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	message.ID = int64(len(f.messages) + 1)
	f.messages = append(f.messages, message)
	return message.ID, nil
}

func (f *mailbox) OpenQuestion(_ context.Context, id int64, recipient string) (ng.HubMessage, bool, error) {
	for _, m := range f.messages {
		if m.ID == id && m.To == recipient && m.Kind == ng.KindQuestion && !f.answered(id) {
			return m, true, f.err
		}
	}
	return ng.HubMessage{}, false, f.err
}

func (f *mailbox) AnswerQuestion(ctx context.Context, question int64, answer ng.HubMessage) (int64, error) {
	asked, open, err := f.OpenQuestion(ctx, question, answer.From)
	if err != nil {
		return 0, err
	}
	if !open || asked.From != answer.To {
		return 0, ng.ErrNoOpenQuestion
	}
	answer.Kind, answer.Question = ng.KindAnswer, question
	return f.Send(ctx, answer)
}

func (f *mailbox) OpenMessages(_ context.Context, recipient string, at time.Time) ([]ng.HubMessage, error) {
	if f.err != nil {
		return nil, f.err
	}
	var open []ng.HubMessage
	for i, m := range f.messages {
		closed := m.Kind == ng.KindQuestion && f.answered(m.ID) || m.Kind != ng.KindQuestion && !m.AckedAt.IsZero()
		if m.To != recipient || closed {
			continue
		}
		if m.ReadAt.IsZero() {
			f.messages[i].ReadAt = at
		}
		open = append(open, f.messages[i])
	}
	return open, nil
}

func (f *mailbox) Ack(_ context.Context, id int64, recipient string, at time.Time) error {
	if f.err != nil {
		return f.err
	}
	for i, m := range f.messages {
		if m.ID == id && m.To == recipient && m.Kind != ng.KindQuestion && m.AckedAt.IsZero() {
			f.messages[i].AckedAt = at
			return nil
		}
	}
	return ng.ErrNoOpenMessage
}

func (f *mailbox) answered(question int64) bool {
	return slices.ContainsFunc(f.messages, func(m ng.HubMessage) bool { return m.Question == question })
}

func sentAt() time.Time {
	return time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
}

func workerAgent(target string) ng.HubAgent {
	return ng.HubAgent{Target: target, Role: ng.RoleWorker}
}

func orchestratorAgent(target string) ng.HubAgent {
	return ng.HubAgent{Target: target, Role: ng.RoleOrchestrator}
}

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
			if tt.want != nil {
				if len(box.messages) != 0 {
					t.Errorf("a refused message was kept: %+v", box.messages)
				}
				return
			}
			want := []ng.HubMessage{{ID: 1, Kind: ng.KindMessage, From: tt.caller.Target, To: tt.to, Text: "Is the schema settled?", SentAt: sentAt()}}
			if !slices.Equal(box.messages, want) {
				t.Errorf("kept %+v, want %+v", box.messages, want)
			}
		})
	}
}

func TestSend_AQuestionIsKeptAsOne(t *testing.T) {
	box := &mailbox{}
	s := Send{Teams: twoTeams(), Mailbox: box}

	id, err := s.Run(t.Context(), SendInput{Caller: workerAgent("301"), To: "split-epic", Text: "Which table?", Question: true, At: sentAt()})

	if err != nil {
		t.Fatal(err)
	}
	if len(box.messages) != 1 || box.messages[0].Kind != ng.KindQuestion || id.ID != box.messages[0].ID {
		t.Errorf("kept %+v with ID %d, want one question", box.messages, id.ID)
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
