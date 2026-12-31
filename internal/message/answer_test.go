package message

import (
	"errors"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// asked is a mailbox holding one question, from worker 301 to its orchestrator, and one plain message to it.
func asked() *mailbox {
	return &mailbox{messages: []ng.HubMessage{
		{ID: 1, Kind: ng.KindQuestion, From: "301", To: "split-epic", Text: "Which table?", SentAt: sentAt()},
		{ID: 2, Kind: ng.KindMessage, From: "302", To: "split-epic", Text: "Done.", SentAt: sentAt()},
	}}
}

func answeredAt() time.Time {
	return sentAt().Add(time.Minute)
}

func TestAnswer_SendsTheAnswerToTheAskerOnce(t *testing.T) {
	box := asked()
	a := Answer{Teams: twoTeams(), Mailbox: box}
	in := AnswerInput{Caller: orchestratorAgent("split-epic"), Question: 1, Text: "The messages table.", At: answeredAt()}

	first, err := a.Run(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	_, second := a.Run(t.Context(), in)

	want := ng.HubMessage{ID: 3, Kind: ng.KindAnswer, Question: 1, From: "split-epic", To: "301", Text: "The messages table.", SentAt: answeredAt()}
	if first.ID != 3 || len(box.messages) != 3 || box.messages[2] != want {
		t.Errorf("kept %+v with ID %d, want the answer %+v", box.messages, first.ID, want)
	}
	if !errors.Is(second, ng.ErrNoOpenQuestion) || len(box.messages) != 3 {
		t.Errorf("a second answer: %v, with %d messages kept, want %v and nothing more", second, len(box.messages), ng.ErrNoOpenQuestion)
	}
}

func TestAnswer_RefusesAllButAnOpenQuestionToTheCallerFromItsTeam(t *testing.T) {
	tests := []struct {
		name     string
		teams    teams
		caller   ng.HubAgent
		question int64
	}{
		{name: "another agent's question", teams: twoTeams(), caller: workerAgent("302"), question: 1},
		{name: "a plain message", teams: twoTeams(), caller: orchestratorAgent("split-epic"), question: 2},
		{name: "a question that does not exist", teams: twoTeams(), caller: orchestratorAgent("split-epic"), question: 9},
		{name: "a question from a worker taken back since", teams: teams{orchestrators: map[string]string{"302": "split-epic"}},
			caller: orchestratorAgent("split-epic"), question: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			box := asked()
			a := Answer{Teams: tt.teams, Mailbox: box}

			_, err := a.Run(t.Context(), AnswerInput{Caller: tt.caller, Question: tt.question, Text: "Yes.", At: answeredAt()})

			if !errors.Is(err, ng.ErrNoOpenQuestion) || len(box.messages) != 2 {
				t.Errorf("Run error = %v, with %d messages kept, want %v and nothing more", err, len(box.messages), ng.ErrNoOpenQuestion)
			}
		})
	}
}

func TestAnswer_RefusesTextTheHubCannotKeep(t *testing.T) {
	a := Answer{Teams: twoTeams(), Mailbox: asked()}

	_, err := a.Run(t.Context(), AnswerInput{Caller: orchestratorAgent("split-epic"), Question: 1, Text: "", At: answeredAt()})

	if !errors.Is(err, ng.ErrEmptyText) {
		t.Errorf("Run error = %v, want %v", err, ng.ErrEmptyText)
	}
}

func TestAnswer_PassesOnAStoreFailure(t *testing.T) {
	broken := errors.New("disk I/O error")
	box := asked()
	box.err = broken
	a := Answer{Teams: twoTeams(), Mailbox: box}

	_, err := a.Run(t.Context(), AnswerInput{Caller: orchestratorAgent("split-epic"), Question: 1, Text: "Yes.", At: answeredAt()})

	if !errors.Is(err, broken) {
		t.Errorf("Run error = %v, want it to wrap %v", err, broken)
	}
}
