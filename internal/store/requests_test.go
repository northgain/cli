package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// asked is the n-th request of the tests, orchestrator's for worker.
func asked(n int, action ng.RequestAction, details string) ng.HubRequest {
	return ng.HubRequest{
		Key: fmt.Sprintf("%032x", n), Orchestrator: orchestrator, OrchestratorToken: agent(orchestrator).TokenHash, Worker: worker,
		Action: action, Details: details, MadeAt: minutes(0), State: ng.RequestWaiting,
	}
}

func takenRequest(t *testing.T, store *Store, request ng.HubRequest) ng.HubRequest {
	t.Helper()
	if _, err := store.AddRequest(t.Context(), request); err != nil {
		t.Fatalf("AddRequest: %v", err)
	}
	taken, found, err := store.TakeRequest(t.Context(), request.Key, false, minutes(0))
	if err != nil || !found {
		t.Fatalf("TakeRequest = %t, %v, want it taken", found, err)
	}
	return taken
}

func storeWithAgents(t *testing.T) *Store {
	t.Helper()
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	return store
}

func TestAddRequest_JoinsOnlyAnIdenticalOneOfTheSameOrchestratorThatIsOpen(t *testing.T) {
	first, stop, read := asked(1, ng.RequestStart, `{"model":"opus"}`), asked(3, ng.RequestStop, ""), asked(4, ng.RequestDiff, "")
	change := func(edit func(*ng.HubRequest)) ng.HubRequest {
		again := asked(2, ng.RequestStart, `{"model":"opus"}`)
		edit(&again)
		return again
	}
	tests := []struct {
		name string
		// answered and heard are how far the first one got, and between is a request made after it.
		answered, heard bool
		between         *ng.HubRequest
		again           ng.HubRequest
		joins           bool
	}{
		{name: "the same again", again: change(func(*ng.HubRequest) {}), joins: true},
		{name: "the same once the answer was heard", answered: true, heard: true, again: change(func(*ng.HubRequest) {})},
		{name: "the same while no call heard the answer", joins: true, answered: true,
			again: change(func(r *ng.HubRequest) { r.MadeAt = minutes(1).Add(ng.AnswerKeptFor) })},
		{name: "the same long after an answer no call heard", answered: true,
			again: change(func(r *ng.HubRequest) { r.MadeAt = minutes(1).Add(ng.AnswerKeptFor + time.Millisecond) })},
		{name: "the same after another request for the worker", again: change(func(*ng.HubRequest) {}), between: &stop},
		{name: "the same after a read of the worker", again: change(func(*ng.HubRequest) {}), between: &read, joins: true},
		{name: "another action", again: change(func(r *ng.HubRequest) { r.Action = ng.RequestStop })},
		{name: "other choices", again: change(func(r *ng.HubRequest) { r.Details = "{}" })},
		{name: "the same once the user agreed", again: change(func(r *ng.HubRequest) { r.UserAgreed = true })},
		{name: "another worker", again: change(func(r *ng.HubRequest) { r.Worker = sibling })},
		{name: "another orchestrator", again: change(func(r *ng.HubRequest) { r.Orchestrator, r.OrchestratorToken = other, agent(other).TokenHash })},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := storeWithAgents(t)
			takenRequest(t, store, first)
			if tt.answered {
				answer(t, store, first.Key, "started", minutes(1))
			}
			if tt.heard {
				if err := store.HearAnswer(t.Context(), first.Key); err != nil {
					t.Fatal(err)
				}
			}
			if tt.between != nil {
				takenRequest(t, store, *tt.between)
			}

			kept, err := store.AddRequest(t.Context(), tt.again)

			if joined := kept.Key == first.Key; err != nil || joined != tt.joins || kept.UserAgreed != tt.again.UserAgreed {
				t.Errorf("AddRequest = %+v, %v, want it joined: %t", kept, err, tt.joins)
			}
		})
	}
}

func TestAddRequest_RefusesOneOrchestratorTooManyOpenOnes(t *testing.T) {
	for _, tt := range []struct{ action, besides ng.RequestAction }{{ng.RequestStart, ng.RequestLogs}, {ng.RequestLogs, ng.RequestStart}} {
		t.Run(string(tt.action), func(t *testing.T) {
			store := storeWithAgents(t)
			for n := range tt.action.MostOpen() {
				if _, err := store.AddRequest(t.Context(), asked(n, tt.action, fmt.Sprint(n))); err != nil {
					t.Fatalf("request %d: %v", n, err)
				}
			}
			another := asked(100, tt.action, "one more")
			another.Orchestrator, another.OrchestratorToken = other, agent(other).TokenHash

			_, err := store.AddRequest(t.Context(), asked(99, tt.action, "one more"))
			_, anotherErr := store.AddRequest(t.Context(), another)
			_, besidesErr := store.AddRequest(t.Context(), asked(101, tt.besides, "one more"))

			if !errors.Is(err, ng.ErrTooManyRequests) || anotherErr != nil || besidesErr != nil {
				t.Errorf("AddRequest = %v, another orchestrator's %v, and a %s %v; want only the first refused", err, anotherErr, tt.besides, besidesErr)
			}
		})
	}
}

func TestAddRequest_ReadsAreEachTheirOwnAndKeptOnlyWhileACallCanWaitForThem(t *testing.T) {
	store := storeWithAgents(t)
	first, again, late := asked(1, ng.RequestLogs, "{}"), asked(2, ng.RequestLogs, "{}"), asked(3, ng.RequestStop, "")
	takenRequest(t, store, first)
	answer(t, store, first.Key, "a long page", minutes(1))
	again.MadeAt = minutes(1).Add(ng.AnswerKeptFor)
	late.MadeAt = again.MadeAt.Add(time.Millisecond)

	kept, err := store.AddRequest(t.Context(), again)
	_, heldWhileHeard, heldErr := store.Request(t.Context(), first.Key)
	_, lateErr := store.AddRequest(t.Context(), late)
	_, held, goneErr := store.Request(t.Context(), first.Key)

	if errors.Join(err, heldErr, lateErr, goneErr) != nil || kept.Key != again.Key || !heldWhileHeard || held {
		t.Errorf("the second read is %+v, and the first was held %t then %t, %v; want a read of its own, and the first held for %s alone", kept, heldWhileHeard, held, errors.Join(err, heldErr, lateErr, goneErr), ng.AnswerKeptFor)
	}
}

func TestAddRequest_RefusesWhatNgCannotCarryOut(t *testing.T) {
	store := storeWithAgents(t)
	badKey, noToken := asked(1, ng.RequestStop, ""), asked(1, ng.RequestStop, "")
	badKey.Key, noToken.OrchestratorToken = "--rm", ng.TokenHash{}
	for name, tt := range map[string]struct {
		request ng.HubRequest
		want    error
	}{
		"a key that is an option": {badKey, nil},
		"no token":                {noToken, errNoToken},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := store.AddRequest(t.Context(), tt.request); err == nil || tt.want != nil && !errors.Is(err, tt.want) {
				t.Errorf("AddRequest: %v, want it refused, with %v", err, tt.want)
			}
		})
	}
}

func TestAddRequest_DeletesClosedOnesOlderThanTheAuditKeeps(t *testing.T) {
	store := storeWithAgents(t)
	closed, open := asked(1, ng.RequestStop, ""), asked(2, ng.RequestRestart, "")
	takenRequest(t, store, closed)
	answer(t, store, closed.Key, "stopped", minutes(1))
	takenRequest(t, store, open)
	later := asked(3, ng.RequestStop, "")
	later.MadeAt = closed.MadeAt.Add(ng.HubCallsKept + time.Minute)

	takenRequest(t, store, later)

	_, closedKept, closedErr := store.Request(t.Context(), closed.Key)
	_, openKept, openErr := store.Request(t.Context(), open.Key)
	if closedErr != nil || openErr != nil || closedKept || !openKept {
		t.Errorf("the closed one is there %t, %v, and the open one %t, %v; want only the open one", closedKept, closedErr, openKept, openErr)
	}
}

func TestRequest_IsEitherTakenOrWithdrawn(t *testing.T) {
	store := storeWithAgents(t)
	first, second := asked(1, ng.RequestStop, ""), asked(2, ng.RequestRestart, "")
	takenRequest(t, store, first)
	if _, err := store.AddRequest(t.Context(), second); err != nil {
		t.Fatal(err)
	}

	tookBack, err := store.WithdrawRequest(t.Context(), first.Key)
	withdrew, secondErr := store.WithdrawRequest(t.Context(), second.Key)
	_, taken, takeErr := store.TakeRequest(t.Context(), second.Key, false, minutes(0))

	if tookBack || err != nil || !withdrew || secondErr != nil || taken || takeErr != nil {
		t.Errorf("withdrew a taken one %t, %v, a waiting one %t, %v, and took it after %t, %v; want only the waiting one withdrawn", tookBack, err, withdrew, secondErr, taken, takeErr)
	}
	if _, again, err := store.TakeRequest(t.Context(), first.Key, false, minutes(0)); !again || err != nil {
		t.Errorf("TakeRequest again = %t, %v, want it given again, for an ng run that died with it", again, err)
	}
}

func TestBeginRequest_KeepsWhenTheWorkerRanTheFirstTimeAlone(t *testing.T) {
	store := storeWithAgents(t)
	if err := store.SetOrchestrator(t.Context(), worker, orchestrator); err != nil {
		t.Fatal(err)
	}
	request := takenRequest(t, store, asked(1, ng.RequestRestart, ""))
	ran := minutes(0).Add(123456789 * time.Nanosecond)
	want := ng.RequestStanding{LastRun: ran, WasRunning: true, Stands: true, Owner: orchestrator, WorkerToken: agent(worker).TokenHash}

	first, found, err := store.BeginRequest(t.Context(), request.Key, ng.WorkerRun{Started: ran, Running: true}, minutes(1))
	// Long after it was begun, it is still finished.
	again, foundAgain, againErr := store.BeginRequest(t.Context(), request.Key, ng.WorkerRun{Started: minutes(9)}, minutes(0).Add(2*ng.MostHubCall))

	if err != nil || !found || first != want {
		t.Errorf("BeginRequest = %+v, %t, %v, want %+v", first, found, err, want)
	}
	if againErr != nil || !foundAgain || again != want {
		t.Errorf("BeginRequest again = %+v, %t, %v, want %+v", again, foundAgain, againErr, want)
	}
}

func TestBeginRequest_SaysHowItStandsNow(t *testing.T) {
	tests := []struct {
		name   string
		change func(ctx context.Context, store *Store) error
		at     time.Time
		want   ng.RequestStanding
	}{
		{name: "a worker no one was given", at: minutes(1), want: ng.RequestStanding{Stands: true, WorkerToken: agent(worker).TokenHash}},
		{name: "no such worker", at: minutes(1), change: func(ctx context.Context, s *Store) error { return s.RemoveAgent(ctx, agent(worker), minutes(1)) }, want: ng.RequestStanding{Stands: true}},
		{name: "an orchestrator removed", at: minutes(1), change: func(ctx context.Context, s *Store) error { return s.RemoveAgent(ctx, agent(orchestrator), minutes(1)) }, want: ng.RequestStanding{WorkerToken: agent(worker).TokenHash}},
		{name: "an orchestrator made again", at: minutes(1), change: func(ctx context.Context, s *Store) error {
			return s.PutAgent(ctx, remade(orchestrator, ng.NewSecret("another")), minutes(1))
		}, want: ng.RequestStanding{WorkerToken: agent(worker).TokenHash}},
		{name: "as long as a harness waits", at: minutes(0).Add(ng.MostHubCall), want: ng.RequestStanding{Stands: true, WorkerToken: agent(worker).TokenHash}},
		{name: "longer than a harness waits", at: minutes(0).Add(ng.MostHubCall + time.Second), want: ng.RequestStanding{Stands: true, WorkerToken: agent(worker).TokenHash, Expired: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := storeWithAgents(t)
			request := takenRequest(t, store, asked(1, ng.RequestStart, "{}"))
			if tt.change != nil {
				if err := tt.change(t.Context(), store); err != nil {
					t.Fatal(err)
				}
			}

			got, found, err := store.BeginRequest(t.Context(), request.Key, ng.WorkerRun{}, tt.at)

			if err != nil || !found || got != tt.want {
				t.Errorf("BeginRequest = %+v, %t, %v, want %+v", got, found, err, tt.want)
			}
		})
	}
}

func TestLinkWorker_GivesTheWorkerToTheOrchestratorThatAsked(t *testing.T) {
	made := ng.HashToken(ng.NewSecret("a worker just made"))
	tests := []struct {
		name   string
		change func(ctx context.Context, store *Store) error
		linked bool
		want   string
	}{
		{name: "one the hub does not know", linked: true, want: orchestrator, change: func(ctx context.Context, s *Store) error { return s.RemoveAgent(ctx, agent(worker), minutes(1)) }},
		{name: "one another start made known", linked: true, want: orchestrator, change: func(ctx context.Context, s *Store) error {
			return s.PutAgent(ctx, ng.HubAgent{Target: worker, Role: ng.RoleWorker, TokenHash: made}, minutes(1))
		}},
		{name: "one of another orchestrator", want: other, change: func(ctx context.Context, s *Store) error {
			if err := s.PutAgent(ctx, ng.HubAgent{Target: worker, Role: ng.RoleWorker, TokenHash: made}, minutes(1)); err != nil {
				return err
			}
			return s.SetOrchestrator(ctx, worker, other)
		}},
		{name: "an orchestrator that is gone", change: func(ctx context.Context, s *Store) error { return s.RemoveAgent(ctx, agent(orchestrator), minutes(1)) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := storeWithAgents(t)
			request := takenRequest(t, store, asked(1, ng.RequestStart, "{}"))
			if err := tt.change(t.Context(), store); err != nil {
				t.Fatal(err)
			}

			linked, err := store.LinkWorker(t.Context(), request.Key, made, minutes(1))
			again, againErr := store.LinkWorker(t.Context(), request.Key, made, minutes(1))

			if err != nil || againErr != nil || linked != tt.linked || again != tt.linked {
				t.Errorf("LinkWorker = %t, %v, then %t, %v, want %t both times", linked, err, again, againErr, tt.linked)
			}
			if owner, _, err := store.OrchestratorOf(t.Context(), worker); err != nil || owner != tt.want {
				t.Errorf("the worker's orchestrator is %q, %v, want %q", owner, err, tt.want)
			}
		})
	}
}

func TestAnswerRequest_KeepsOnlyTheFirstToOneTaken(t *testing.T) {
	store := storeWithAgents(t)
	request := takenRequest(t, store, asked(1, ng.RequestStop, ""))
	answer(t, store, request.Key, "stopped", minutes(1))
	waiting := asked(2, ng.RequestStop, "")
	if _, err := store.AddRequest(t.Context(), waiting); err != nil {
		t.Fatal(err)
	}

	for name, key := range map[string]string{"answered": request.Key, "not taken": waiting.Key, "unknown": asked(3, ng.RequestStop, "").Key} {
		if kept, err := store.AnswerRequest(t.Context(), key, "stopped again", minutes(2)); err != nil || kept {
			t.Errorf("AnswerRequest to one %s = %t, %v, want it not kept", name, kept, err)
		}
	}
	if got, _, err := store.Request(t.Context(), request.Key); err != nil || got.Answer != "stopped" || got.State != ng.RequestAnswered {
		t.Errorf("Request = %+v, %v, want the first answer", got, err)
	}
}

func TestTakeRequest_WithdrawsOneNoRunTookInTimeThoughNoOneWaitsForIt(t *testing.T) {
	store := storeWithAgents(t)
	request := asked(1, ng.RequestStart, "{}")
	if _, err := store.AddRequest(t.Context(), request); err != nil {
		t.Fatal(err)
	}

	_, late, lateErr := store.TakeRequest(t.Context(), request.Key, false, request.MadeAt.Add(ng.UntakenFor+time.Millisecond))
	after, _, err := store.Request(t.Context(), request.Key)

	if late || errors.Join(lateErr, err) != nil || after.State != ng.RequestWithdrawn {
		t.Errorf("TakeRequest = %t, %v leaving it %s, want it withdrawn", late, errors.Join(lateErr, err), after.State)
	}
}

func TestStarting_IsOnlyForAnOpenStartOfTheSameOrchestrator(t *testing.T) {
	store := storeWithAgents(t)
	request := takenRequest(t, store, asked(1, ng.RequestStart, "{}"))
	starting := func(orchestrator ng.TokenHash, worker string) bool {
		t.Helper()
		found, err := store.Starting(t.Context(), orchestrator, worker)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}

	open, others, another := starting(request.OrchestratorToken, worker), starting(agent(other).TokenHash, worker), starting(request.OrchestratorToken, sibling)
	answer(t, store, request.Key, "started", minutes(1))
	answered := starting(request.OrchestratorToken, worker)

	if !open || others || another || answered {
		t.Errorf("Starting = %t, for another orchestrator %t, another worker %t, once answered %t; want only the first", open, others, another, answered)
	}
}

func TestAddRequest_JoinedWaitsAsIfMadeNowAndKeepsWhenItWasFirstAsked(t *testing.T) {
	store := storeWithAgents(t)
	first, again := asked(1, ng.RequestStart, "{}"), asked(2, ng.RequestStart, "{}")
	again.MadeAt = first.MadeAt.Add(ng.UntakenFor)
	_, err := store.AddRequest(t.Context(), first)
	_, againErr := store.AddRequest(t.Context(), again)

	got, taken, takeErr := store.TakeRequest(t.Context(), first.Key, false, again.MadeAt.Add(ng.UntakenFor))

	if errors.Join(err, againErr, takeErr) != nil || !taken || !got.AskedAt.Equal(first.MadeAt) {
		t.Errorf("TakeRequest = %+v, %t, %v, want it taken while the second call waits, asked at %v", got, taken, errors.Join(err, againErr, takeErr), first.MadeAt)
	}
}

func TestAddRequest_AsksAnewForOneNoRunTookInTime(t *testing.T) {
	store := storeWithAgents(t)
	first, again := asked(1, ng.RequestStart, "{}"), asked(2, ng.RequestStart, "{}")
	again.MadeAt = first.MadeAt.Add(ng.UntakenFor + time.Millisecond)
	if _, err := store.AddRequest(t.Context(), first); err != nil {
		t.Fatal(err)
	}

	kept, err := store.AddRequest(t.Context(), again)

	if err != nil || kept.Key != again.Key {
		t.Errorf("AddRequest = %+v, %v, want a request of its own", kept, err)
	}
}
