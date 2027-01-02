package store

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/sqlitefile"
)

func question(from, to string) ng.HubMessage {
	return ng.HubMessage{Kind: ng.MessageQuestion, From: from, To: to, Text: "Which table?", SentAt: minutes(0)}
}

func hand(t *testing.T, store *Store, over ng.Handover) bool {
	t.Helper()
	moved, err := store.HandWorker(t.Context(), over, minutes(5))
	if err != nil {
		t.Fatalf("HandWorker: %v", err)
	}
	return moved
}

func openTo(t *testing.T, store *Store, recipient string) (questions []int64, told []string) {
	t.Helper()
	messages, _, err := store.OpenMessages(t.Context(), recipient, minutes(6))
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range messages {
		if message.From == ng.HubSender {
			told = append(told, message.Text)
		} else if message.Kind == ng.MessageQuestion {
			questions = append(questions, message.ID)
		}
	}
	return questions, told
}

func TestHandWorker_MovesTheWorkerAndTellsEachOnceHoweverOftenItRuns(t *testing.T) {
	tests := []struct {
		name string
		over ng.Handover
		// had is the worker's orchestrator before, and empty for none.
		had, want string
		told      []string
	}{
		{name: "handed over", over: ng.Handover{Worker: agent(worker), To: agent(other)}, want: other, told: []string{worker, other}},
		{name: "moved", had: orchestrator, over: ng.Handover{Worker: agent(worker), From: orchestrator, To: agent(other)}, want: other, told: []string{worker, orchestrator, other}},
		{name: "taken back", had: orchestrator, over: ng.Handover{Worker: agent(worker), From: orchestrator}, told: []string{worker, orchestrator}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := storeWithAgents(t)
			if tt.had != "" {
				if err := store.SetOrchestrator(t.Context(), worker, tt.had); err != nil {
					t.Fatal(err)
				}
			}

			first, again := hand(t, store, tt.over), hand(t, store, tt.over)

			if owner, _, err := store.OrchestratorOf(t.Context(), worker); err != nil || owner != tt.want || !first || !again {
				t.Errorf("HandWorker = %t, then %t, leaving the worker to %q, %v; want it %q's both times", first, again, owner, err, tt.want)
			}
			for _, target := range targets() {
				_, told := openTo(t, store, target)
				if want := slices.Contains(tt.told, target); len(told) > 1 || (len(told) == 1) != want {
					t.Errorf("the hub told %s %q, want one message: %t", target, told, want)
				}
			}
		})
	}
}

func TestHandWorker_ChangesNothingWhenItIsNotAsFoundAnyMore(t *testing.T) {
	gone := ng.NewSecret("a token from before")
	for name, over := range map[string]ng.Handover{
		"a worker made again":              {Worker: remade(worker, gone), From: orchestrator, To: agent(other)},
		"an orchestrator made again":       {Worker: agent(worker), From: orchestrator, To: remade(other, gone)},
		"a worker another has by now":      {Worker: agent(worker), From: sibling, To: agent(other)},
		"a worker found to be no one's":    {Worker: agent(worker), To: agent(other)},
		"a worker to an agent of its kind": {Worker: agent(worker), From: orchestrator, To: ng.HubAgent{Target: sibling, Role: ng.RoleOrchestrator, TokenHash: agent(sibling).TokenHash}},
	} {
		t.Run(name, func(t *testing.T) {
			store := team(t)

			moved := hand(t, store, over)

			_, told := openTo(t, store, worker)
			if owner, _, err := store.OrchestratorOf(t.Context(), worker); err != nil || moved || owner != orchestrator || len(told) != 0 {
				t.Errorf("HandWorker = %t, leaving the worker to %q, %v, told %q; want nothing changed", moved, owner, err, told)
			}
		})
	}
}

func TestHandWorker_ClosesOnlyTheQuestionsNoOneCanAnswerAndTellsTheirAskers(t *testing.T) {
	store := team(t)
	toLead, toSibling := send(t, store, question(worker, orchestrator)), send(t, store, question(worker, sibling))
	send(t, store, question(orchestrator, worker))
	send(t, store, question(sibling, worker))
	others := send(t, store, question(sibling, orchestrator))

	hand(t, store, ng.Handover{Worker: agent(worker), From: orchestrator})

	want := map[string]struct {
		open []int64
		told int
	}{
		// Each is told of each question of its own, and the worker and its orchestrator of the move.
		worker: {told: 3}, orchestrator: {open: []int64{others}, told: 2}, sibling: {told: 1},
	}
	for target, want := range want {
		if open, told := openTo(t, store, target); !slices.Equal(open, want.open) || len(told) != want.told {
			t.Errorf("%s has the questions %v open and was told %q, want %v and %d messages", target, open, told, want.open, want.told)
		}
	}
	for _, closed := range []int64{toLead, toSibling} {
		if _, err := store.AnswerQuestion(t.Context(), closed, ng.HubMessage{From: orchestrator, To: worker, Text: "Too late.", SentAt: minutes(7)}); err == nil {
			t.Errorf("question %d took an answer once it was closed", closed)
		}
	}
}

func TestHandWorker_RefusesEveryRequestStillOpenAboutTheWorker(t *testing.T) {
	store := team(t)
	unheard, begun := takenRequest(t, store, asked(7, ng.RequestRestart, "")), takenRequest(t, store, asked(8, ng.RequestStop, ""))
	answer(t, store, unheard.Key, "Restarted.", minutes(1))
	if _, found, err := store.BeginRequest(t.Context(), begun.Key, ng.WorkerRun{Running: true}, minutes(1)); err != nil || !found {
		t.Fatalf("BeginRequest = %t, %v", found, err)
	}
	taken := takenRequest(t, store, asked(1, ng.RequestStart, "{}"))
	waiting, read := asked(2, ng.RequestStop, ""), asked(3, ng.RequestDiff, "")
	workers := asked(6, ng.RequestWorkers, "")
	workers.Worker = orchestrator
	ofSibling, ofOther := asked(4, ng.RequestStop, ""), asked(5, ng.RequestStart, "{}")
	ofSibling.Worker = sibling
	ofOther.Orchestrator, ofOther.OrchestratorToken = other, agent(other).TokenHash
	for _, request := range []ng.HubRequest{waiting, read, workers, ofSibling, ofOther} {
		if _, err := store.AddRequest(t.Context(), request); err != nil {
			t.Fatal(err)
		}
	}

	hand(t, store, ng.Handover{Worker: agent(worker), From: orchestrator, To: agent(other)})

	refusal := ng.RequestAnswer{Problems: []ng.Diagnostic{*ng.NotYourWorker(worker)}}.Encode()
	for name, tt := range map[string]struct {
		request ng.HubRequest
		state   ng.RequestState
		answer  string
	}{
		"taken": {taken, ng.RequestAnswered, refusal}, "waiting": {waiting, ng.RequestAnswered, refusal}, "a read": {read, ng.RequestAnswered, refusal},
		"answered and not heard": {unheard, ng.RequestAnswered, refusal},
		"begun":                  {begun, ng.RequestAnswered, ng.RequestAnswer{Problems: []ng.Diagnostic{*ng.LostMidRequest(worker)}}.Encode()},
		"a read of every worker": {workers, ng.RequestAnswered, ng.RequestAnswer{Problems: []ng.Diagnostic{*ng.WorkersChanged()}}.Encode()},
		"about another worker":   {ofSibling, ng.RequestWaiting, ""}, "of its new orchestrator": {ofOther, ng.RequestWaiting, ""},
	} {
		if kept, _, err := store.Request(t.Context(), tt.request.Key); err != nil || kept.State != tt.state || kept.Answer != tt.answer {
			t.Errorf("%s: the request is %q with %q, %v; want %q with %q", name, kept.State, kept.Answer, err, tt.state, tt.answer)
		}
	}
	if linked, err := store.LinkWorker(t.Context(), taken.Key, agent(worker).TokenHash, minutes(6)); err != nil || linked {
		t.Errorf("LinkWorker of the start that was open = %t, %v; want it refused", linked, err)
	}
}

func TestForgottenAgent_LeavesNoQuestionOfItsOpenAndKeepsTheOnesToIt(t *testing.T) {
	again := remade(worker, ng.NewSecret("a token made since"))
	for name, forget := range map[string]func(*Store) error{
		"removed":    func(s *Store) error { return s.RemoveAgent(t.Context(), agent(worker), minutes(5)) },
		"made again": func(s *Store) error { return s.PutAgent(t.Context(), again, minutes(5)) },
	} {
		t.Run(name, func(t *testing.T) {
			store := team(t)
			send(t, store, question(worker, orchestrator))
			toIt := send(t, store, question(orchestrator, worker))

			if err := forget(store); err != nil {
				t.Fatal(err)
			}

			open, _ := openTo(t, store, orchestrator)
			kept, _ := openTo(t, store, worker)
			if len(open) != 0 || !slices.Equal(kept, []int64{toIt}) {
				t.Errorf("open to its orchestrator are %v and to it %v, want none and %d", open, kept, toIt)
			}
		})
	}
}

func TestForgottenOrchestrator_LeavesNoQuestionBetweenItsWorkersOpen(t *testing.T) {
	again := remade(orchestrator, ng.NewSecret("a token made since"))
	for name, forget := range map[string]func(*Store) error{
		"removed":    func(s *Store) error { return s.RemoveAgent(t.Context(), agent(orchestrator), minutes(5)) },
		"made again": func(s *Store) error { return s.PutAgent(t.Context(), again, minutes(5)) },
	} {
		t.Run(name, func(t *testing.T) {
			store := team(t)
			send(t, store, question(worker, sibling))

			if err := forget(store); err != nil {
				t.Fatal(err)
			}

			open, _ := openTo(t, store, sibling)
			if _, told := openTo(t, store, worker); len(open) != 0 || len(told) != 1 {
				t.Errorf("the sibling has %v open and the asker was told %q, want none and one message", open, told)
			}
		})
	}
}

func TestReportMessage_SaysNothingOfAWorkerToAnOrchestratorThatLostIt(t *testing.T) {
	store := team(t)
	id := send(t, store, plain(orchestrator, worker))
	hand(t, store, ng.Handover{Worker: agent(worker), From: orchestrator})
	if !slices.ContainsFunc(watched(t, store), func(m ng.UnclosedMessage) bool { return m.ID == id }) {
		t.Errorf("message %d is not watched any more, so its receiver would not be woken for it again", id)
	}

	if err := store.ReportMessage(t.Context(), id, "It is blocked on the user now.", minutes(30)); err != nil {
		t.Fatal(err)
	}

	_, told := openTo(t, store, orchestrator)
	if len(told) != 2 || strings.Contains(told[1], "blocked") || !strings.Contains(told[1], "not closed in time") {
		t.Errorf("its old orchestrator was told %q, want the move, then only that its message was not closed", told)
	}
}

func TestStore_RefusesAMessageAndAnAnswerToAnAgentOutOfReach(t *testing.T) {
	store := team(t)
	toIt := send(t, store, question(sibling, worker))
	if err := store.RemoveAgent(t.Context(), agent(worker), minutes(1)); err != nil {
		t.Fatal(err)
	}
	if err := store.PutAgent(t.Context(), remade(worker, ng.NewSecret("a token made since")), minutes(2)); err != nil {
		t.Fatal(err)
	}

	_, sendErr := store.Send(t.Context(), question(orchestrator, worker))
	_, answerErr := store.AnswerQuestion(t.Context(), toIt, ng.HubMessage{From: worker, To: sibling, Text: "Yes.", SentAt: minutes(3)})

	if !errors.Is(sendErr, ng.ErrNoSuchAgent) || !errors.Is(answerErr, ng.ErrNoOpenQuestion) {
		t.Errorf("Send: %v and AnswerQuestion: %v, want %v and %v", sendErr, answerErr, ng.ErrNoSuchAgent, ng.ErrNoOpenQuestion)
	}
}

func TestOpen_ClosesTheQuestionsOfAgentsRemovedBeforeTheUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.db")
	before := schema()
	before.Upgrades = before.Upgrades[:6]
	db, err := sqlitefile.Open(t.Context(), path, before)
	if err != nil {
		t.Fatal(err)
	}
	old := &Store{db: db}
	putAgents(t, old)
	for _, one := range []string{worker, sibling} {
		if err := old.SetOrchestrator(t.Context(), one, orchestrator); err != nil {
			t.Fatal(err)
		}
	}
	send(t, old, question(sibling, orchestrator))
	kept := send(t, old, question(worker, orchestrator))
	// As an ng from before the upgrade removed an agent.
	if _, err := db.ExecContext(t.Context(), `DELETE FROM agents WHERE target = ?`, sibling); err != nil {
		t.Fatal(err)
	}
	closeStore(t, old)

	store := open(t, path)

	if open, _ := openTo(t, store, orchestrator); !slices.Equal(open, []int64{kept}) {
		t.Errorf("open to the orchestrator are %v, want only %d", open, kept)
	}
}
