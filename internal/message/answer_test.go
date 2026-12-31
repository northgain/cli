package message

import (
	"errors"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

// asked is a mailbox holding one open question, from worker 301 to its orchestrator.
func asked() *mailbox {
	return &mailbox{open: true, question: ng.HubMessage{ID: 7, Kind: ng.MessageQuestion, From: "301", To: "split-epic", Text: "Which table?", SentAt: sentAt()}}
}

func TestAnswer_SendsTheAnswerToTheAsker(t *testing.T) {
	box := asked()
	a := Answer{Teams: twoTeams(), Mailbox: box}

	result, err := a.Run(t.Context(), AnswerInput{Caller: orchestratorAgent("split-epic"), Question: 7, Text: "The messages table.", At: sentAt()})

	want := []ng.HubMessage{{From: "split-epic", To: "301", Text: "The messages table.", SentAt: sentAt()}}
	if err != nil || result.ID != 1 || !slices.Equal(box.answered, []int64{7}) || !slices.Equal(box.sent, want) {
		t.Errorf("Run = %+v, %v, answered %v with %+v; want question 7 answered with %+v", result, err, box.answered, box.sent, want)
	}
}

func TestAnswer_RefusesAQuestionThatIsNotOpenOrWhoseAskerIsOutOfReach(t *testing.T) {
	tests := []struct {
		name  string
		box   *mailbox
		teams teams
	}{
		{name: "a question the store has no open one of", box: &mailbox{}, teams: twoTeams()},
		{name: "a question from a worker taken back since", box: asked(), teams: teams{orchestrators: map[string]string{"302": "split-epic"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := Answer{Teams: tt.teams, Mailbox: tt.box}

			_, err := a.Run(t.Context(), AnswerInput{Caller: orchestratorAgent("split-epic"), Question: 7, Text: "Yes.", At: sentAt()})

			if !errors.Is(err, ng.ErrNoOpenQuestion) || len(tt.box.sent) != 0 {
				t.Errorf("Run error = %v, sent %+v; want %v and nothing sent", err, tt.box.sent, ng.ErrNoOpenQuestion)
			}
		})
	}
}

func TestAnswer_RefusesTextTheHubCannotKeep(t *testing.T) {
	a := Answer{Teams: twoTeams(), Mailbox: asked()}

	_, err := a.Run(t.Context(), AnswerInput{Caller: orchestratorAgent("split-epic"), Question: 7, Text: "", At: sentAt()})

	if !errors.Is(err, ng.ErrEmptyText) {
		t.Errorf("Run error = %v, want %v", err, ng.ErrEmptyText)
	}
}

func TestAnswer_PassesOnAStoreFailure(t *testing.T) {
	broken := errors.New("disk I/O error")
	box := asked()
	box.err = broken
	a := Answer{Teams: twoTeams(), Mailbox: box}

	_, err := a.Run(t.Context(), AnswerInput{Caller: orchestratorAgent("split-epic"), Question: 7, Text: "Yes.", At: sentAt()})

	if !errors.Is(err, broken) {
		t.Errorf("Run error = %v, want it to wrap %v", err, broken)
	}
}
