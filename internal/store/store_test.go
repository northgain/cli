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
	worker       = "201"
	sibling      = "202"
)

// agent is how the tests put target in the store: an orchestrator, or else a worker.
func agent(target string) ng.HubAgent {
	if target == orchestrator {
		return ng.HubAgent{Target: target, Role: ng.RoleOrchestrator}
	}
	return ng.HubAgent{Target: target, Role: ng.RoleWorker}
}

func token(target string) ng.Secret {
	return ng.NewSecret(target + "-token-6f1d0c2a9b8e7d6c5b4a3928")
}

// minutes is a time the given number of minutes after the first message the tests send.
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
	message := ng.Message{From: orchestrator, To: worker, Text: "Take the store slice.", SentAt: minutes(0)}
	message.ID = send(t, first, message)
	for step, at := range map[ng.MessageStep]*time.Time{
		ng.MessageWoken: &message.WokenAt, ng.MessageRead: &message.ReadAt, ng.MessageAcked: &message.AckedAt,
	} {
		*at = minutes(int(step))
		if err := first.Mark(t.Context(), message.ID, step, *at); err != nil {
			t.Fatalf("Mark %d: %v", step, err)
		}
	}
	request := ng.Request{
		Orchestrator: orchestrator, Worker: worker, Action: ng.RequestStart,
		Details: `{"kind":"worker"}`, MadeAt: minutes(0),
	}
	request.ID = makeRequest(t, first, request)
	request.Answer, request.AnsweredAt = "started", minutes(1)
	if err := first.Answer(t.Context(), request.ID, request.Answer, request.AnsweredAt); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	call := ng.HubCall{At: minutes(0), Caller: orchestrator, Tool: "ng_message", Input: `{"to":"201"}`, Output: `{"id":1}`}
	if err := first.Record(t.Context(), call); err != nil {
		t.Fatalf("Record: %v", err)
	}
	closeStore(t, first)

	again := open(t, path)

	if got, found, err := again.AgentByToken(t.Context(), token(worker)); err != nil || !found || got != agent(worker) {
		t.Errorf("AgentByToken = %+v, %t, %v, want %+v", got, found, err, agent(worker))
	}
	if got, found, err := again.OrchestratorOf(t.Context(), worker); err != nil || !found || got != orchestrator {
		t.Errorf("OrchestratorOf = %q, %t, %v, want %q", got, found, err, orchestrator)
	}
	messages, err := again.Messages(t.Context(), worker)
	if err != nil || len(messages) != 1 || messages[0] != message {
		t.Errorf("Messages = %+v, %v, want [%+v]", messages, err, message)
	}
	if got, found, err := again.Request(t.Context(), request.ID); err != nil || !found || got != request {
		t.Errorf("Request = %+v, %t, %v, want %+v", got, found, err, request)
	}
	calls, err := again.Calls(t.Context())
	if err != nil || len(calls) != 1 || calls[0] != call {
		t.Errorf("Calls = %+v, %v, want [%+v]", calls, err, call)
	}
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

// closeStore closes the store; closing it again when the test ends is harmless.
func closeStore(t *testing.T, store *Store) {
	t.Helper()
	if err := store.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

func putAgents(t *testing.T, store *Store) {
	t.Helper()
	for _, target := range []string{orchestrator, worker, sibling} {
		if err := store.PutAgent(t.Context(), agent(target), token(target)); err != nil {
			t.Fatalf("PutAgent %s: %v", target, err)
		}
	}
}

func send(t *testing.T, store *Store, message ng.Message) int64 {
	t.Helper()
	id, err := store.Send(t.Context(), message)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	return id
}

func makeRequest(t *testing.T, store *Store, request ng.Request) int64 {
	t.Helper()
	id, err := store.AddRequest(t.Context(), request)
	if err != nil {
		t.Fatalf("AddRequest: %v", err)
	}
	return id
}

func TestSetOrchestrator_RefusesASecondOrchestratorForOneWorker(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	other := ng.HubAgent{Target: "other-epic", Role: ng.RoleOrchestrator}
	if err := store.PutAgent(t.Context(), other, ng.NewSecret("other-token-1f2e3d4c5b6a79880716253443526170")); err != nil {
		t.Fatal(err)
	}
	if err := store.SetOrchestrator(t.Context(), worker, orchestrator); err != nil {
		t.Fatalf("SetOrchestrator: %v", err)
	}

	err := store.SetOrchestrator(t.Context(), worker, other.Target)

	if !errors.Is(err, ng.ErrHasOrchestrator) {
		t.Errorf("SetOrchestrator to a second orchestrator: %v, want %v", err, ng.ErrHasOrchestrator)
	}
	if err := store.SetOrchestrator(t.Context(), worker, orchestrator); err != nil {
		t.Errorf("SetOrchestrator to the same orchestrator again: %v, want it to change nothing", err)
	}
	if got, found, err := store.OrchestratorOf(t.Context(), worker); err != nil || !found || got != orchestrator {
		t.Errorf("OrchestratorOf = %q, %t, %v, want %q", got, found, err, orchestrator)
	}
	_, err = store.db.ExecContext(t.Context(), `INSERT INTO orchestrators (worker, orchestrator) VALUES (?, ?)`, worker, other.Target)
	if err == nil {
		t.Error("the database took a second orchestrator written past the store, want it refused")
	}
}

func TestClearOrchestrator_LetsAnotherOrchestratorHaveTheWorker(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	if err := store.SetOrchestrator(t.Context(), worker, orchestrator); err != nil {
		t.Fatal(err)
	}

	if err := store.ClearOrchestrator(t.Context(), worker); err != nil {
		t.Fatalf("ClearOrchestrator: %v", err)
	}

	if _, found, err := store.OrchestratorOf(t.Context(), worker); err != nil || found {
		t.Errorf("OrchestratorOf = %t, %v, want none", found, err)
	}
	if err := store.SetOrchestrator(t.Context(), worker, sibling); err != nil {
		t.Errorf("SetOrchestrator after the worker was taken back: %v", err)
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
	if _, found, err := store.AgentByToken(t.Context(), ng.NewSecret("a-token-no-agent-was-given-000000")); err != nil || found {
		t.Errorf("AgentByToken of a token no agent has = %t, %v, want none", found, err)
	}
	closeStore(t, store)
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []ng.Secret{token(orchestrator), token(worker), token(sibling)} {
		if bytes.Contains(file, []byte(token.Reveal())) {
			t.Errorf("the store's file holds the token of an agent, want only its hash")
		}
	}
}

func TestPutAgent_ANewTokenReplacesTheOld(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	newToken := ng.NewSecret("worker-token-remade-a9b8c7d6e5f40312a1b2c3d4e5")

	if err := store.PutAgent(t.Context(), agent(worker), newToken); err != nil {
		t.Fatalf("PutAgent: %v", err)
	}

	if _, found, err := store.AgentByToken(t.Context(), token(worker)); err != nil || found {
		t.Errorf("AgentByToken of the old token = %t, %v, want none", found, err)
	}
	if got, found, err := store.AgentByToken(t.Context(), newToken); err != nil || !found || got != agent(worker) {
		t.Errorf("AgentByToken of the new token = %+v, %t, %v, want %+v", got, found, err, agent(worker))
	}
}

func TestPutAgent_RefusesAnEmptyToken(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))

	err := store.PutAgent(t.Context(), agent(worker), ng.NewSecret(""))

	if err == nil {
		t.Error("PutAgent took an empty token, want it refused")
	}
}

func TestRemoveAgent_RevokesItsTokenAndForgetsWhatWasItsAlone(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	if err := store.SetOrchestrator(t.Context(), worker, orchestrator); err != nil {
		t.Fatal(err)
	}
	send(t, store, ng.Message{From: worker, To: orchestrator, Text: "Done.", SentAt: minutes(0)})

	if err := store.RemoveAgent(t.Context(), orchestrator); err != nil {
		t.Fatalf("RemoveAgent: %v", err)
	}

	if _, found, err := store.AgentByToken(t.Context(), token(orchestrator)); err != nil || found {
		t.Errorf("AgentByToken of a removed agent = %t, %v, want none", found, err)
	}
	if _, found, err := store.OrchestratorOf(t.Context(), worker); err != nil || found {
		t.Errorf("OrchestratorOf a removed orchestrator's worker = %t, %v, want none", found, err)
	}
	if messages, err := store.Messages(t.Context(), orchestrator); err != nil || len(messages) != 0 {
		t.Errorf("Messages to a removed agent = %+v, %v, want none", messages, err)
	}
}

func TestMark_KeepsTheFirstTime(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	id := send(t, store, ng.Message{From: orchestrator, To: worker, Text: "Ready?", SentAt: minutes(0)})
	if err := store.Mark(t.Context(), id, ng.MessageRead, minutes(1)); err != nil {
		t.Fatal(err)
	}

	if err := store.Mark(t.Context(), id, ng.MessageRead, minutes(1).Add(time.Hour)); err != nil {
		t.Fatalf("Mark: %v", err)
	}

	messages, err := store.Messages(t.Context(), worker)
	if err != nil || len(messages) != 1 || !messages[0].ReadAt.Equal(minutes(1)) {
		t.Errorf("Messages = %+v, %v, want one read at %s", messages, err, minutes(1))
	}
}

func TestRecord_DeletesCallsOlderThanTheAuditKeeps(t *testing.T) {
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	now := minutes(0).Add(90 * 24 * time.Hour)
	tooOld := ng.HubCall{At: now.Add(-callsKept - time.Millisecond), Caller: worker, Tool: "ng_inbox"}
	justKept := ng.HubCall{At: now.Add(-callsKept), Caller: worker, Tool: "ng_inbox"}
	newest := ng.HubCall{At: now, Caller: worker, Tool: "ng_ack"}
	for _, call := range []ng.HubCall{tooOld, justKept} {
		if err := store.Record(t.Context(), call); err != nil {
			t.Fatal(err)
		}
	}

	if err := store.Record(t.Context(), newest); err != nil {
		t.Fatalf("Record: %v", err)
	}

	calls, err := store.Calls(t.Context())
	if err != nil {
		t.Fatalf("Calls: %v", err)
	}
	if want := []ng.HubCall{justKept, newest}; !slices.Equal(calls, want) {
		t.Errorf("Calls = %+v, want %+v", calls, want)
	}
}

func TestStore_TextOverTheLimitIsRefusedOrCut(t *testing.T) {
	atLimit := strings.Repeat("a", mostText)
	overLimit := atLimit + "a"
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	request := makeRequest(t, store, ng.Request{Orchestrator: orchestrator, Worker: worker, Action: ng.RequestStop, MadeAt: minutes(0)})
	refusals := []struct {
		name  string
		store func(text string) error
	}{
		{name: "a message", store: func(text string) error {
			_, err := store.Send(t.Context(), ng.Message{From: orchestrator, To: worker, Text: text, SentAt: minutes(0)})
			return err
		}},
		{name: "a request's details", store: func(text string) error {
			_, err := store.AddRequest(t.Context(), ng.Request{Orchestrator: orchestrator, Worker: worker, Action: ng.RequestStart, Details: text, MadeAt: minutes(0)})
			return err
		}},
		{name: "a request's answer", store: func(text string) error {
			return store.Answer(t.Context(), request, text, minutes(1))
		}},
	}
	for _, tt := range refusals {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.store(overLimit); !errors.Is(err, ng.ErrTextTooLong) {
				t.Errorf("over the limit: %v, want %v", err, ng.ErrTextTooLong)
			}
			if err := tt.store(atLimit); err != nil {
				t.Errorf("at the limit: %v", err)
			}
		})
	}
	t.Run("a call's input and output", func(t *testing.T) {
		accented := strings.Repeat("a", mostText-1) + "é"
		if err := store.Record(t.Context(), ng.HubCall{At: minutes(0), Tool: "ng_logs", Input: atLimit, Output: accented}); err != nil {
			t.Fatalf("Record: %v", err)
		}
		calls, err := store.Calls(t.Context())
		if err != nil || len(calls) != 1 {
			t.Fatalf("Calls = %+v, %v, want one", calls, err)
		}
		if calls[0].Input != atLimit {
			t.Errorf("input at the limit was cut to %d bytes, want it whole", len(calls[0].Input))
		}
		if want := accented[:mostText-1]; calls[0].Output != want {
			t.Errorf("output over the limit is %d bytes, want %d, cut before the character it would split", len(calls[0].Output), len(want))
		}
	})
}

func TestOpen_RefusesAStoreItCannotUseByName(t *testing.T) {
	tests := []struct {
		name  string
		write func(t *testing.T, path string)
		want  string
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
			want: "the hub's store was written by a newer ng",
		},
		{
			name: "a brain index",
			write: func(t *testing.T, path string) {
				t.Helper()
				db, err := sqlitefile.Open(t.Context(), path, sqlitefile.Schema{ApplicationID: 0x6e676269, Upgrades: []string{`CREATE TABLE built_from (id INTEGER)`}})
				if err != nil {
					t.Fatal(err)
				}
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
			},
			want: "is not the hub's store",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "hub.db")
			tt.write(t, path)

			_, err := Open(t.Context(), path)

			if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), path) {
				t.Errorf("Open: %v, want it to name %s and say %q", err, path, tt.want)
			}
		})
	}
}
