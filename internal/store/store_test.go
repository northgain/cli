package store

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/sqlitefile"
)

const (
	orchestrator = "split-epic"
	other        = "other-epic"
	worker       = "201"
	sibling      = "202"
)

func agent(target string) ng.HubAgent {
	if target == orchestrator || target == other {
		return ng.HubAgent{Target: target, Role: ng.RoleOrchestrator, TokenHash: ng.HashToken(token(target))}
	}
	return ng.HubAgent{Target: target, Role: ng.RoleWorker, TokenHash: ng.HashToken(token(target))}
}

// remade is the agent made again, with a new token.
func remade(target string, token ng.Secret) ng.HubAgent {
	again := agent(target)
	again.TokenHash = ng.HashToken(token)
	return again
}

func token(target string) ng.Secret {
	return ng.NewSecret(target + "-token-6f1d0c2a9b8e7d6c5b4a3928")
}

// minutes counts from when the tests send their first message.
func minutes(n int) time.Time {
	return time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC).Add(time.Duration(n) * time.Minute)
}

func TestStore_WhatIsWrittenIsReadBackAfterReopening(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.db")
	first := open(t, path)
	putAgents(t, first)
	if err := first.SetOrchestrator(t.Context(), worker, orchestrator); err != nil {
		t.Fatalf("SetOrchestrator: %v", err)
	}
	message := ng.HubMessage{Kind: ng.MessagePlain, From: orchestrator, To: worker, Text: "Take the store slice.", SentAt: minutes(0)}
	message.ID = send(t, first, message)
	message.WokenAt, message.ReadAt = minutes(1), minutes(2)
	if err := first.MarkWoken(t.Context(), worker, ng.WakeFor{Newest: message.ID}, message.WokenAt); err != nil {
		t.Fatalf("MarkWoken: %v", err)
	}
	if _, _, err := first.OpenMessages(t.Context(), worker, message.ReadAt); err != nil {
		t.Fatalf("OpenMessages: %v", err)
	}
	request := takenRequest(t, first, asked(1, ng.RequestStart, `{"model":"opus"}`))
	request.State, request.Answer = ng.RequestAnswered, "started"
	answer(t, first, request.Key, request.Answer, minutes(1))
	call := ng.HubCall{At: minutes(0), Caller: orchestrator, Tool: "ng_message", Input: `{"to":"201"}`}
	callID, err := first.Record(t.Context(), call)
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	audited := ng.AuditedCall{HubCall: call, Output: `{"id":1}`}
	if err := first.RecordAnswer(t.Context(), callID, audited.Output); err != nil {
		t.Fatalf("RecordAnswer: %v", err)
	}
	closeStore(t, first)

	again := open(t, path)

	if got, found, err := again.AgentByToken(t.Context(), token(worker)); err != nil || !found || got != agent(worker) {
		t.Errorf("AgentByToken = %+v, %t, %v, want %+v", got, found, err, agent(worker))
	}
	if got, found, err := again.OrchestratorOf(t.Context(), worker); err != nil || !found || got != orchestrator {
		t.Errorf("OrchestratorOf = %q, %t, %v, want %q", got, found, err, orchestrator)
	}
	messages, _, err := again.OpenMessages(t.Context(), worker, minutes(9))
	if err != nil || !slices.Equal(messages, []ng.HubMessage{message}) {
		t.Errorf("OpenMessages = %+v, %v, want [%+v]", messages, err, message)
	}
	if got, found, err := again.Request(t.Context(), request.Key); err != nil || !found || got != request {
		t.Errorf("Request = %+v, %t, %v, want %+v", got, found, err, request)
	}
	calls, err := again.Calls(t.Context())
	if err != nil || !slices.Equal(calls, []ng.AuditedCall{audited}) {
		t.Errorf("Calls = %+v, %v, want [%+v]", calls, err, call)
	}
}

func TestSetOrchestrator_RefusesASecondOrchestratorForOneWorker(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	if err := store.SetOrchestrator(t.Context(), worker, orchestrator); err != nil {
		t.Fatalf("SetOrchestrator: %v", err)
	}

	err := store.SetOrchestrator(t.Context(), worker, other)

	if !errors.Is(err, ng.ErrHasOrchestrator) {
		t.Errorf("SetOrchestrator to a second orchestrator: %v, want %v", err, ng.ErrHasOrchestrator)
	}
	if err := store.SetOrchestrator(t.Context(), worker, orchestrator); err != nil {
		t.Errorf("SetOrchestrator to the same orchestrator again: %v, want it to change nothing", err)
	}
	if got, found, err := store.OrchestratorOf(t.Context(), worker); err != nil || !found || got != orchestrator {
		t.Errorf("OrchestratorOf = %q, %t, %v, want %q", got, found, err, orchestrator)
	}
	_, err = store.db.ExecContext(t.Context(), `INSERT INTO worker_orchestrator (worker, orchestrator) VALUES (?, ?)`, worker, other)
	if err == nil {
		t.Error("the database took a second orchestrator written past the store, want it refused")
	}
}

func TestWorkersOf_ListsOnlyTheOrchestratorsOwnWorkersInOrder(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	for _, w := range []string{sibling, worker} {
		if err := store.SetOrchestrator(t.Context(), w, orchestrator); err != nil {
			t.Fatalf("SetOrchestrator: %v", err)
		}
	}
	tests := []struct {
		name         string
		orchestrator string
		want         []string
	}{
		{name: "an orchestrator with workers", orchestrator: orchestrator, want: []string{worker, sibling}},
		{name: "an orchestrator with none", orchestrator: other, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := store.WorkersOf(t.Context(), tt.orchestrator)

			if err != nil || !slices.Equal(got, tt.want) {
				t.Errorf("WorkersOf(%s) = %q, %v, want %q", tt.orchestrator, got, err, tt.want)
			}
		})
	}
}

func TestAgentByToken_FindsItsAgentAndTheFileHoldsNoToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.db")
	store := open(t, path)
	putAgents(t, store)

	got, found, err := store.AgentByToken(t.Context(), token(orchestrator))

	if err != nil || !found || got != agent(orchestrator) {
		t.Errorf("AgentByToken = %+v, %t, %v, want %+v", got, found, err, agent(orchestrator))
	}
	if _, found, err := store.AgentByToken(t.Context(), token("nobody")); err != nil || found {
		t.Errorf("AgentByToken of a token no agent has = %t, %v, want none", found, err)
	}
	closeStore(t, store)
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range targets() {
		if bytes.Contains(file, []byte(token(target).Reveal())) {
			t.Errorf("the store's file holds the token of %s, want only its hash", target)
		}
	}
}

func TestPutAgent_ANewTokenMakesANewAgentWithNoOrchestratorOrWorkers(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	for _, w := range []string{worker, sibling} {
		if err := store.SetOrchestrator(t.Context(), w, orchestrator); err != nil {
			t.Fatal(err)
		}
	}
	newToken := ng.NewSecret("201-token-remade-a9b8c7d6e5f40312a1b2c3d4e5")

	if err := store.PutAgent(t.Context(), remade(worker, newToken), minutes(1)); err != nil {
		t.Fatalf("PutAgent of the remade worker: %v", err)
	}
	if err := store.PutAgent(t.Context(), remade(orchestrator, ng.NewSecret("split-epic-token-remade-0f1e2d3c4b5a")), minutes(1)); err != nil {
		t.Fatalf("PutAgent of the remade orchestrator: %v", err)
	}

	if _, found, err := store.AgentByToken(t.Context(), token(worker)); err != nil || found {
		t.Errorf("AgentByToken of the old token = %t, %v, want none", found, err)
	}
	if got, found, err := store.AgentByToken(t.Context(), newToken); err != nil || !found || got != remade(worker, newToken) {
		t.Errorf("AgentByToken of the new token = %+v, %t, %v, want %+v", got, found, err, remade(worker, newToken))
	}
	for _, w := range []string{worker, sibling} {
		if got, found, err := store.OrchestratorOf(t.Context(), w); err != nil || found {
			t.Errorf("OrchestratorOf %s = %q, %t, %v, want none", w, got, found, err)
		}
	}
}

func TestPutAgent_AgainWithTheSameTokenChangesNothing(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	if err := store.SetOrchestrator(t.Context(), worker, orchestrator); err != nil {
		t.Fatal(err)
	}

	putAgents(t, store)

	if got, found, err := store.OrchestratorOf(t.Context(), worker); err != nil || !found || got != orchestrator {
		t.Errorf("OrchestratorOf = %q, %t, %v, want %q", got, found, err, orchestrator)
	}
}

func TestPutAgent_RefusesARoleTheHubDoesNotGive(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))

	err := store.PutAgent(t.Context(), ng.HubAgent{Target: worker, Role: "review", TokenHash: ng.HashToken(token(worker))}, minutes(1))

	if !errors.Is(err, errUnknownRole) {
		t.Errorf("PutAgent: %v, want %v", err, errUnknownRole)
	}
}

func TestPutAgent_RefusesAnAgentWithNoToken(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))

	err := store.PutAgent(t.Context(), ng.HubAgent{Target: worker, Role: ng.RoleWorker}, minutes(1))

	if !errors.Is(err, errNoToken) {
		t.Errorf("PutAgent: %v, want %v", err, errNoToken)
	}
}

func TestRemoveAgent_RevokesItsTokenAndLinksButKeepsItsMessages(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	if err := store.SetOrchestrator(t.Context(), worker, orchestrator); err != nil {
		t.Fatal(err)
	}
	sent := ng.HubMessage{Kind: ng.MessagePlain, From: worker, To: orchestrator, Text: "Done.", SentAt: minutes(0)}
	sent.ID = send(t, store, sent)

	if err := store.RemoveAgent(t.Context(), agent(orchestrator), minutes(1)); err != nil {
		t.Fatalf("RemoveAgent: %v", err)
	}

	if _, found, err := store.AgentByToken(t.Context(), token(orchestrator)); err != nil || found {
		t.Errorf("AgentByToken of a removed agent = %t, %v, want none", found, err)
	}
	if _, found, err := store.OrchestratorOf(t.Context(), worker); err != nil || found {
		t.Errorf("OrchestratorOf a removed orchestrator's worker = %t, %v, want none", found, err)
	}
	sent.ReadAt = minutes(1)
	if messages, _, err := store.OpenMessages(t.Context(), orchestrator, sent.ReadAt); err != nil || !slices.Equal(messages, []ng.HubMessage{sent}) {
		t.Errorf("OpenMessages to a removed agent = %+v, %v, want [%+v], for whoever reports it undelivered", messages, err, sent)
	}
}

func TestOpenMessages_ListsOnlyOpenOnesAndKeepsTheFirstTimeEachWasRead(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	question := send(t, store, ng.HubMessage{Kind: ng.MessageQuestion, From: orchestrator, To: worker, Text: "Ready?", SentAt: minutes(0)})
	unread := send(t, store, ng.HubMessage{Kind: ng.MessagePlain, From: sibling, To: worker, Text: "Rebased.", SentAt: minutes(0)})
	acked := send(t, store, ng.HubMessage{Kind: ng.MessagePlain, From: sibling, To: worker, Text: "Done.", SentAt: minutes(0)})
	answered := send(t, store, ng.HubMessage{Kind: ng.MessageQuestion, From: sibling, To: worker, Text: "Merged?", SentAt: minutes(0)})
	send(t, store, ng.HubMessage{Kind: ng.MessagePlain, From: orchestrator, To: sibling, Text: "Not yours.", SentAt: minutes(0)})
	if err := store.Ack(t.Context(), acked, worker, minutes(1)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AnswerQuestion(t.Context(), answered, ng.HubMessage{From: worker, To: sibling, Text: "Yes.", SentAt: minutes(1)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.OpenMessages(t.Context(), worker, minutes(2)); err != nil {
		t.Fatal(err)
	}

	messages, _, err := store.OpenMessages(t.Context(), worker, minutes(60))

	want := []ng.HubMessage{
		{ID: question, Kind: ng.MessageQuestion, From: orchestrator, To: worker, Text: "Ready?", SentAt: minutes(0), ReadAt: minutes(2)},
		{ID: unread, Kind: ng.MessagePlain, From: sibling, To: worker, Text: "Rebased.", SentAt: minutes(0), ReadAt: minutes(2)},
	}
	if err != nil || !slices.Equal(messages, want) {
		t.Errorf("OpenMessages = %+v, %v, want %+v", messages, err, want)
	}
}

func TestStore_RefusesAZeroTime(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	message := send(t, store, ng.HubMessage{Kind: ng.MessagePlain, From: orchestrator, To: worker, Text: "Ready?", SentAt: minutes(0)})
	question := send(t, store, ng.HubMessage{Kind: ng.MessageQuestion, From: orchestrator, To: worker, Text: "Ready?", SentAt: minutes(0)})
	request := takenRequest(t, store, asked(1, ng.RequestStop, "")).Key
	tests := []struct {
		name  string
		write func() error
	}{
		{name: "PutAgent", write: func() error { return store.PutAgent(t.Context(), agent(worker), time.Time{}) }},
		{name: "RemoveAgent", write: func() error { return store.RemoveAgent(t.Context(), agent(worker), time.Time{}) }},
		{name: "HandWorker", write: func() error {
			_, err := store.HandWorker(t.Context(), ng.Handover{Worker: agent(worker), To: agent(orchestrator)}, time.Time{})
			return err
		}},
		{name: "LinkWorker", write: func() error {
			_, err := store.LinkWorker(t.Context(), request, agent(worker).TokenHash, time.Time{})
			return err
		}},
		{name: "Send", write: func() error {
			_, err := store.Send(t.Context(), ng.HubMessage{Kind: ng.MessagePlain, From: orchestrator, To: worker, Text: "Ready?"})
			return err
		}},
		{name: "MarkWoken", write: func() error { return store.MarkWoken(t.Context(), worker, ng.WakeFor{Newest: message}, time.Time{}) }},
		{name: "ReportMessage", write: func() error { return store.ReportMessage(t.Context(), message, "It was not read.", time.Time{}) }},
		{name: "OpenMessages", write: func() error {
			_, _, err := store.OpenMessages(t.Context(), worker, time.Time{})
			return err
		}},
		{name: "Ack", write: func() error { return store.Ack(t.Context(), message, worker, time.Time{}) }},
		{name: "AnswerQuestion", write: func() error {
			_, err := store.AnswerQuestion(t.Context(), question, ng.HubMessage{From: worker, To: orchestrator, Text: "Yes."})
			return err
		}},
		{name: "AddRequest", write: func() error {
			untimed := asked(2, ng.RequestStop, "")
			untimed.MadeAt = time.Time{}
			_, err := store.AddRequest(t.Context(), untimed)
			return err
		}},
		{name: "BeginRequest", write: func() error {
			_, _, err := store.BeginRequest(t.Context(), request, ng.WorkerRun{Started: minutes(0)}, time.Time{})
			return err
		}},
		{name: "AnswerRequest", write: func() error {
			_, err := store.AnswerRequest(t.Context(), request, "stopped", time.Time{})
			return err
		}},
		{name: "Record", write: func() error {
			_, err := store.Record(t.Context(), ng.HubCall{Caller: worker, Tool: "ng_inbox"})
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.write(); !errors.Is(err, errNoTime) {
				t.Errorf("%s with no time: %v, want %v", tt.name, err, errNoTime)
			}
		})
	}
	answer(t, store, request, "stopped", minutes(1))
}

func TestRecordAnswer_FillsInTheCallsOutput(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	id, err := store.Record(t.Context(), ng.HubCall{At: minutes(0), Caller: worker, Tool: "ng_siblings"})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}

	if err := store.RecordAnswer(t.Context(), id, `{"workers":["202"]}`); err != nil {
		t.Fatalf("RecordAnswer: %v", err)
	}

	calls, err := store.Calls(t.Context())
	if err != nil || len(calls) != 1 || calls[0].Output != `{"workers":["202"]}` {
		t.Errorf("Calls = %+v, %v, want one call with its answer", calls, err)
	}
}

func TestRecord_DeletesCallsOlderThanTheAuditKeeps(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	now := minutes(0).Add(90 * 24 * time.Hour)
	tooOld := ng.HubCall{At: now.Add(-ng.HubCallsKept - time.Millisecond), Caller: worker, Tool: "ng_inbox"}
	justKept := ng.HubCall{At: now.Add(-ng.HubCallsKept), Caller: worker, Tool: "ng_inbox"}
	newest := ng.HubCall{At: now, Caller: worker, Tool: "ng_ack"}
	for _, call := range []ng.HubCall{tooOld, justKept} {
		if _, err := store.Record(t.Context(), call); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := store.Record(t.Context(), newest); err != nil {
		t.Fatalf("Record: %v", err)
	}

	calls, err := store.Calls(t.Context())
	if err != nil {
		t.Fatalf("Calls: %v", err)
	}
	if want := []ng.AuditedCall{{HubCall: justKept}, {HubCall: newest}}; !slices.Equal(calls, want) {
		t.Errorf("Calls = %+v, want %+v", calls, want)
	}
}

func TestStore_TextAnAgentGaveOverTheLimitIsRefused(t *testing.T) {
	atLimit := strings.Repeat("a", ng.MostHubText)
	overLimit := atLimit + "a"
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	tests := []struct {
		name  string
		store func(text string) error
	}{
		{name: "a message's text", store: func(text string) error {
			_, err := store.Send(t.Context(), ng.HubMessage{Kind: ng.MessagePlain, From: orchestrator, To: worker, Text: text, SentAt: minutes(0)})
			return err
		}},
		{name: "a message's recipient", store: func(text string) error {
			_, err := store.Send(t.Context(), ng.HubMessage{Kind: ng.MessagePlain, From: orchestrator, To: text, SentAt: minutes(0)})
			return err
		}},
		{name: "a request's details", store: func(text string) error {
			_, err := store.AddRequest(t.Context(), asked(1, ng.RequestStart, text))
			return err
		}},
		{name: "an agent's target", store: func(text string) error {
			return store.PutAgent(t.Context(), ng.HubAgent{Target: text, Role: ng.RoleWorker, TokenHash: ng.HashToken(token(worker))}, minutes(1))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.store(overLimit); !errors.Is(err, ng.ErrTextTooLong) {
				t.Errorf("over the limit: %v, want %v", err, ng.ErrTextTooLong)
			}
			if err := tt.store(atLimit); err != nil {
				t.Errorf("at the limit: %v", err)
			}
		})
	}
}

func TestStore_TextNgWroteOverTheLimitIsCutBeforeACharacter(t *testing.T) {
	atLimit := strings.Repeat("a", ng.MostHubText)
	accented := strings.Repeat("a", ng.MostHubText-1) + "é"
	cutAccented := accented[:ng.MostHubText-1]
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	id := takenRequest(t, store, asked(1, ng.RequestRemove, "")).Key

	answer(t, store, id, accented, minutes(1))
	call := ng.HubCall{At: minutes(0), Caller: accented, Tool: accented, Input: atLimit}
	callID, err := store.Record(t.Context(), call)
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if err := store.RecordAnswer(t.Context(), callID, accented); err != nil {
		t.Fatalf("RecordAnswer: %v", err)
	}

	if got, _, err := store.Request(t.Context(), id); err != nil || got.Answer != cutAccented {
		t.Errorf("the answer is %d bytes, %v, want %d", len(got.Answer), err, len(cutAccented))
	}
	calls, err := store.Calls(t.Context())
	if err != nil || len(calls) != 1 {
		t.Fatalf("Calls = %d calls, %v, want one", len(calls), err)
	}
	want := ng.AuditedCall{HubCall: ng.HubCall{At: call.At, Caller: cutAccented, Tool: cutAccented, Input: atLimit}, Output: cutAccented}
	if calls[0] != want {
		t.Errorf("the call holds texts of %d, %d, %d and %d bytes, want %d, %d, %d and %d",
			len(calls[0].Caller), len(calls[0].Tool), len(calls[0].Input), len(calls[0].Output),
			len(want.Caller), len(want.Tool), len(want.Input), len(want.Output))
	}
}

func TestOpen_RefusesAStoreItCannotUseByName(t *testing.T) {
	tests := []struct {
		name  string
		write func(t *testing.T, path string)
		want  error
		words string
	}{
		{
			name: "a store a newer ng wrote",
			write: func(t *testing.T, path string) {
				t.Helper()
				store := open(t, path)
				if _, err := store.db.ExecContext(t.Context(), fmt.Sprintf(`PRAGMA user_version = %d`, len(schema().Upgrades)+1)); err != nil {
					t.Fatal(err)
				}
				closeStore(t, store)
			},
			want:  errNewerStore,
			words: "the hub's store was written by a newer ng",
		},
		{
			name: "another of ng's files",
			write: func(t *testing.T, path string) {
				t.Helper()
				db, err := sqlitefile.Open(t.Context(), path, sqlitefile.Schema{ApplicationID: 1, Upgrades: []string{`CREATE TABLE cards (path TEXT)`}})
				if err != nil {
					t.Fatal(err)
				}
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
			},
			want:  errNotStore,
			words: "is not the hub's store",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "hub.db")
			tt.write(t, path)

			_, err := Open(t.Context(), path)

			if !errors.Is(err, tt.want) || !strings.Contains(err.Error(), tt.words) || !strings.Contains(err.Error(), path) {
				t.Errorf("Open: %v, want it to name %s and say %q", err, path, tt.words)
			}
		})
	}
}

func targets() []string {
	return []string{orchestrator, other, worker, sibling}
}

func open(t *testing.T, path string) *Store {
	t.Helper()
	store, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { closeStore(t, store) })
	return store
}

// closeStore is harmless on a store already closed, as open's cleanup closes it again.
func closeStore(t *testing.T, store *Store) {
	t.Helper()
	if err := store.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func putAgents(t *testing.T, store *Store) {
	t.Helper()
	for _, target := range targets() {
		if err := store.PutAgent(t.Context(), agent(target), minutes(1)); err != nil {
			t.Fatalf("PutAgent %s: %v", target, err)
		}
	}
}

func send(t *testing.T, store *Store, message ng.HubMessage) int64 {
	t.Helper()
	id, err := store.Send(t.Context(), message)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	return id
}

func answer(t *testing.T, store *Store, key, text string, at time.Time) {
	t.Helper()
	kept, err := store.AnswerRequest(t.Context(), key, text, at)
	if err != nil || !kept {
		t.Fatalf("AnswerRequest = %t, %v, want it kept", kept, err)
	}
}

func TestAnswerQuestion_KeepsOneAnswerFromItsRecipientToItsAsker(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	question := send(t, store, ng.HubMessage{Kind: ng.MessageQuestion, From: worker, To: orchestrator, Text: "Which table?", SentAt: minutes(0)})
	message := send(t, store, ng.HubMessage{Kind: ng.MessagePlain, From: worker, To: orchestrator, Text: "Done.", SentAt: minutes(0)})
	reply := ng.HubMessage{From: orchestrator, To: worker, Text: "The messages table.", SentAt: minutes(1)}
	tests := []struct {
		name     string
		question int64
		answer   ng.HubMessage
	}{
		{name: "a plain message", question: message, answer: reply},
		{name: "a question to another agent", question: question, answer: ng.HubMessage{From: sibling, To: worker, Text: "Mine.", SentAt: minutes(1)}},
		{name: "a question sent by another agent", question: question, answer: ng.HubMessage{From: orchestrator, To: sibling, Text: "Yours.", SentAt: minutes(1)}},
		{name: "a question that does not exist", question: message + 1, answer: reply},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := store.AnswerQuestion(t.Context(), tt.question, tt.answer); !errors.Is(err, ng.ErrNoOpenQuestion) {
				t.Errorf("AnswerQuestion: %v, want %v", err, ng.ErrNoOpenQuestion)
			}
		})
	}

	id, err := store.AnswerQuestion(t.Context(), question, reply)
	if err != nil {
		t.Fatalf("AnswerQuestion: %v", err)
	}
	_, again := store.AnswerQuestion(t.Context(), question, reply)

	if !errors.Is(again, ng.ErrNoOpenQuestion) {
		t.Errorf("a second AnswerQuestion: %v, want %v", again, ng.ErrNoOpenQuestion)
	}
	want := ng.HubMessage{ID: id, Kind: ng.MessageAnswer, Question: question, From: orchestrator, To: worker, Text: reply.Text, SentAt: minutes(1), ReadAt: minutes(2)}
	if messages, _, err := store.OpenMessages(t.Context(), worker, minutes(2)); err != nil || !slices.Equal(messages, []ng.HubMessage{want}) {
		t.Errorf("the asker's OpenMessages = %+v, %v, want only %+v", messages, err, want)
	}
}

func TestAck_ClosesOnlyAnOpenMessageToItsRecipient(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	question := send(t, store, ng.HubMessage{Kind: ng.MessageQuestion, From: orchestrator, To: worker, Text: "Ready?", SentAt: minutes(0)})
	message := send(t, store, ng.HubMessage{Kind: ng.MessagePlain, From: orchestrator, To: worker, Text: "Rebase.", SentAt: minutes(0)})
	tests := []struct {
		name      string
		id        int64
		recipient string
	}{
		{name: "a question", id: question, recipient: worker},
		{name: "another agent's message", id: message, recipient: sibling},
		{name: "a message that does not exist", id: message + 1, recipient: worker},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := store.Ack(t.Context(), tt.id, tt.recipient, minutes(1)); !errors.Is(err, ng.ErrNoOpenMessage) {
				t.Errorf("Ack: %v, want %v", err, ng.ErrNoOpenMessage)
			}
		})
	}

	if err := store.Ack(t.Context(), message, worker, minutes(1)); err != nil {
		t.Fatalf("Ack: %v", err)
	}

	if err := store.Ack(t.Context(), message, worker, minutes(2)); !errors.Is(err, ng.ErrNoOpenMessage) {
		t.Errorf("a second Ack: %v, want %v", err, ng.ErrNoOpenMessage)
	}
}

func TestSend_RefusesAnAnswerOrAKindNgDoesNotKnow(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	for _, kind := range []ng.HubMessageKind{ng.MessageAnswer, "", "note"} {
		t.Run(string(kind), func(t *testing.T) {
			_, err := store.Send(t.Context(), ng.HubMessage{Kind: kind, From: orchestrator, To: worker, Text: "Ready?", SentAt: minutes(0)})

			if !errors.Is(err, errNotSent) {
				t.Errorf("Send: %v, want %v", err, errNotSent)
			}
		})
	}
}

func TestOpen_UpgradesAStoreOfTheFirstVersionAndKeepsItsMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.db")
	first := schema()
	first.Upgrades = first.Upgrades[:1]
	db, err := sqlitefile.Open(t.Context(), path, first)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(t.Context(), `INSERT INTO messages (sender, recipient, text, sent_at, woken_at) VALUES (?, ?, ?, ?, ?)`,
		orchestrator, worker, "Take the store slice.", millis(minutes(0)), millis(minutes(1)))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	store := open(t, path)

	messages, _, err := store.OpenMessages(t.Context(), worker, minutes(2))
	want := ng.HubMessage{ID: 1, Kind: ng.MessagePlain, From: orchestrator, To: worker, Text: "Take the store slice.", SentAt: minutes(0), WokenAt: minutes(1), ReadAt: minutes(2)}
	if err != nil || !slices.Equal(messages, []ng.HubMessage{want}) {
		t.Errorf("OpenMessages = %+v, %v, want [%+v]", messages, err, want)
	}
}

func TestOpenMessages_LeavesWhatDoesNotFitUnreadAndSaysSo(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	first := send(t, store, ng.HubMessage{Kind: ng.MessagePlain, From: orchestrator, To: worker, Text: strings.Repeat("a", ng.MostInbox/2), SentAt: minutes(0)})
	waiting := send(t, store, ng.HubMessage{Kind: ng.MessagePlain, From: sibling, To: worker, Text: strings.Repeat("a", ng.MostInbox), SentAt: minutes(0)})
	// A short message after a long one that does not fit waits its turn, and is not read ahead of it.
	send(t, store, ng.HubMessage{Kind: ng.MessagePlain, From: sibling, To: worker, Text: "Rebased.", SentAt: minutes(0)})

	kept, more, err := store.OpenMessages(t.Context(), worker, minutes(1))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Ack(t.Context(), first, worker, minutes(2)); err != nil {
		t.Fatal(err)
	}
	next, _, err := store.OpenMessages(t.Context(), worker, minutes(3))

	if len(kept) != 1 || kept[0].ID != first || !more {
		t.Errorf("the first look kept %d messages, more %t; want only message %d, and more", len(kept), more, first)
	}
	if err != nil || len(next) != 1 || next[0].ID != waiting || !next[0].ReadAt.Equal(minutes(3)) {
		t.Errorf("the next look = %+v, %v; want message %d first read at %s", next, err, waiting, minutes(3))
	}
}

func TestRemoveAgent_KeepsTheAgentWhenItsTokenIsAnother(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)

	if err := store.RemoveAgent(t.Context(), remade(worker, ng.NewSecret("a token made since")), minutes(1)); err != nil {
		t.Fatalf("RemoveAgent: %v", err)
	}

	if got, found, err := store.AgentByToken(t.Context(), token(worker)); err != nil || !found || got != agent(worker) {
		t.Errorf("AgentByToken = %+v, %t, %v, want %+v still known", got, found, err, agent(worker))
	}
}

func TestAgents_ListsEveryAgentByTarget(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)

	got, err := store.Agents(t.Context())

	want := []ng.HubAgent{agent(orchestrator), agent(other), agent(sibling), agent(worker)}
	slices.SortFunc(want, func(a, b ng.HubAgent) int { return strings.Compare(a.Target, b.Target) })
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("Agents() = %+v, %v, want %+v", got, err, want)
	}
}

func TestWatchWork_ShowsUnreadMessagesAndOpenRequestsOnEachChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.db")
	store, other := open(t, path), open(t, path)
	send(t, store, ng.HubMessage{Kind: ng.MessagePlain, From: orchestrator, To: worker, Text: "One.", SentAt: minutes(0)})
	newest := send(t, store, ng.HubMessage{Kind: ng.MessageQuestion, From: orchestrator, To: worker, Text: "Two?", SentAt: minutes(0)})
	toSibling := send(t, store, ng.HubMessage{Kind: ng.MessagePlain, From: orchestrator, To: sibling, Text: "Three.", SentAt: minutes(0)})
	request := asked(1, ng.RequestStop, "")
	// Each step changes the store from another connection, as the hub does, once the step before was shown.
	steps := []struct {
		change func() error
		want   []ng.PendingMessages
		asked  []string
	}{
		{want: []ng.PendingMessages{{Target: worker, Newest: newest}, {Target: sibling, Newest: toSibling}}},
		{change: func() error { return other.MarkWoken(t.Context(), worker, ng.WakeFor{Newest: newest}, minutes(1)) }, want: []ng.PendingMessages{{Target: worker, Newest: newest, WokenAt: minutes(1)}, {Target: sibling, Newest: toSibling}}},
		{change: func() error { _, _, err := other.OpenMessages(t.Context(), sibling, minutes(1)); return err }, want: []ng.PendingMessages{{Target: worker, Newest: newest, WokenAt: minutes(1)}}},
		{change: func() error { _, err := other.AddRequest(t.Context(), request); return err }, want: []ng.PendingMessages{{Target: worker, Newest: newest, WokenAt: minutes(1)}}, asked: []string{request.Key}},
		{change: func() error { _, err := other.WithdrawRequest(t.Context(), request.Key); return err }, want: []ng.PendingMessages{{Target: worker, Newest: newest, WokenAt: minutes(1)}}},
	}
	errDone := errors.New("shown it all")
	at := 0

	err := store.WatchWork(t.Context(), time.Millisecond, func(got ng.HubWork) error {
		want := slices.Clone(steps[at].want)
		slices.SortFunc(want, func(a, b ng.PendingMessages) int { return strings.Compare(a.Target, b.Target) })
		if !slices.Equal(got.Pending, want) || !slices.Equal(got.Requests, steps[at].asked) {
			t.Errorf("step %d showed %+v, want %+v and the requests %v", at, got, want, steps[at].asked)
		}
		if at++; at == len(steps) {
			return errDone
		}
		return steps[at].change()
	})

	if !errors.Is(err, errDone) {
		t.Errorf("WatchWork() = %v, want what show returned", err)
	}
}

func TestWatchWork_ShowsWhoseEachWorkerIsOnEachChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hub.db")
	store, other := open(t, path), open(t, path)
	for _, one := range []ng.HubAgent{agent(orchestrator), agent(worker), agent(sibling)} {
		if err := store.PutAgent(t.Context(), one, minutes(1)); err != nil {
			t.Fatal(err)
		}
	}
	errDone := errors.New("shown it all")
	first := ng.HubWorker{HubAgent: agent(worker), Orchestrator: orchestrator}
	wants := [][]ng.HubWorker{nil, {first}, nil}
	changes := []func() error{
		func() error { return other.SetOrchestrator(t.Context(), worker, orchestrator) },
		func() error { return other.RemoveAgent(t.Context(), agent(worker), minutes(1)) },
		func() error { return errDone },
	}
	at := 0

	err := store.WatchWork(t.Context(), time.Millisecond, func(got ng.HubWork) error {
		if !slices.Equal(got.Workers, wants[at]) {
			t.Errorf("step %d showed %+v, want %+v", at, got.Workers, wants[at])
		}
		at++
		return changes[at-1]()
	})

	if !errors.Is(err, errDone) {
		t.Errorf("WatchWork() = %v, want what show returned", err)
	}
}

func TestMarkWoken_MarksOnlyUnreadMessagesUpToTheOneItIsFor(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	read := send(t, store, ng.HubMessage{Kind: ng.MessagePlain, From: orchestrator, To: worker, Text: "Zero.", SentAt: minutes(0)})
	if _, _, err := store.OpenMessages(t.Context(), worker, minutes(0)); err != nil {
		t.Fatal(err)
	}
	first := send(t, store, ng.HubMessage{Kind: ng.MessagePlain, From: orchestrator, To: worker, Text: "One.", SentAt: minutes(0)})
	later := send(t, store, ng.HubMessage{Kind: ng.MessagePlain, From: orchestrator, To: worker, Text: "Two.", SentAt: minutes(0)})

	if err := store.MarkWoken(t.Context(), worker, ng.WakeFor{Newest: first}, minutes(1)); err != nil {
		t.Fatal(err)
	}

	messages, _, err := store.OpenMessages(t.Context(), worker, minutes(2))
	if err != nil || len(messages) != 3 || messages[0].ID != read || !messages[0].WokenAt.IsZero() || !messages[1].WokenAt.Equal(minutes(1)) || messages[2].ID != later || !messages[2].WokenAt.IsZero() {
		t.Errorf("OpenMessages() = %+v, %v; want only message %d woken", messages, err, first)
	}
}
