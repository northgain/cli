package store

import (
	"strings"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
)

const shownStop = `{"harness":"fake","running":true}`

// waitingFor has the user asked about request, as an ng run does.
func waitingFor(t *testing.T, store *Store, request ng.HubRequest) ng.HubRequest {
	t.Helper()
	if _, err := store.AddRequest(t.Context(), request); err != nil {
		t.Fatalf("AddRequest: %v", err)
	}
	if _, found, err := store.TakeRequest(t.Context(), request.Key, true, minutes(0)); err != nil || !found {
		t.Fatalf("TakeRequest = %t, %v", found, err)
	}
	if standing := begin(t, store, request.Key, minutes(0)); !standing.NeedsYes || standing.Expired {
		t.Fatalf("BeginRequest = %+v, want it to wait for the user", standing)
	}
	if err := store.ShowRequest(t.Context(), request.Key, shownStop, minutes(0)); err != nil {
		t.Fatalf("ShowRequest: %v", err)
	}
	return request
}

func ran() ng.WorkerRun { return ng.WorkerRun{Started: minutes(-5), Running: true} }

func begin(t *testing.T, store *Store, key string, at time.Time) ng.RequestStanding {
	t.Helper()
	standing, found, err := store.BeginRequest(t.Context(), key, ran(), at)
	if err != nil || !found {
		t.Fatalf("BeginRequest = %t, %v", found, err)
	}
	return standing
}

func decide(t *testing.T, store *Store, key string, yes bool, at time.Time) bool {
	t.Helper()
	decided, err := store.DecideRequest(t.Context(), key, yes, at)
	if err != nil {
		t.Fatalf("DecideRequest: %v", err)
	}
	return decided
}

func approvals(t *testing.T, store *Store) []ng.Approval {
	t.Helper()
	waiting, err := store.Approvals(t.Context(), minutes(1))
	if err != nil {
		t.Fatalf("Approvals: %v", err)
	}
	return waiting
}

func TestDecideRequest_AYesLetsItBeginOnceAndANoClosesItAndTellsWhoAsked(t *testing.T) {
	for name, yes := range map[string]bool{"yes": true, "no": false} {
		t.Run(name, func(t *testing.T) {
			store := team(t)
			request := waitingFor(t, store, asked(1, ng.RequestStop, ""))
			waited := approvals(t, store)

			first, second := decide(t, store, request.Key, yes, minutes(10)), decide(t, store, request.Key, !yes, minutes(11))

			if len(waited) != 1 || waited[0].Key != request.Key || waited[0].Shown != shownStop || len(approvals(t, store)) != 0 || !first || second {
				t.Errorf("%+v waited and the answers were kept %t, then %t; want the one request, and only the first answer", waited, first, second)
			}
			_, told := openTo(t, store, orchestrator)
			kept, _, err := store.Request(t.Context(), request.Key)
			if err != nil {
				t.Fatal(err)
			}
			if yes {
				if standing := begin(t, store, request.Key, minutes(12)); standing.NeedsYes || standing.Shown != shownStop || standing.Expired || len(told) != 0 {
					t.Errorf("it stands %+v with %q told, want it begun and nothing told before it is done", standing, told)
				}
				return
			}
			if kept.Answer != ng.Declined().Encode() || len(told) != 1 || !strings.Contains(told[0], "The user said no") {
				t.Errorf("it is %+v and told %q, want the no kept and told", kept, told)
			}
		})
	}
}

func TestTakeRequest_OnlyOneNotBegunThatDoesMoreThanReadWaitsForTheUser(t *testing.T) {
	store := team(t)
	begun, read := takenRequest(t, store, asked(1, ng.RequestStop, "")), asked(2, ng.RequestDiff, "")
	begin(t, store, begun.Key, minutes(1))
	if _, err := store.AddRequest(t.Context(), read); err != nil {
		t.Fatal(err)
	}
	held := waitingFor(t, store, asked(3, ng.RequestRestart, ""))

	for _, take := range []struct {
		key      string
		needsYes bool
	}{{begun.Key, true}, {read.Key, true}, {held.Key, false}} {
		if _, found, err := store.TakeRequest(t.Context(), take.key, take.needsYes, minutes(1)); err != nil || !found {
			t.Fatalf("TakeRequest = %t, %v", found, err)
		}
	}

	for key, want := range map[string]bool{begun.Key: false, read.Key: false, held.Key: true} {
		if got := begin(t, store, key, minutes(1)).NeedsYes; got != want {
			t.Errorf("request %s needs a yes: %t, want %t", key, got, want)
		}
	}
}

func TestBeginRequest_AnUnansweredRequestExpiresOnceTheUserHadTheirTime(t *testing.T) {
	for name, tt := range map[string]struct {
		approved bool
		after    time.Duration
		expired  bool
	}{
		"while the user has time":        {after: ng.UserAnswersWithin},
		"after it":                       {after: ng.UserAnswersWithin + time.Millisecond, expired: true},
		"soon after a yes":               {approved: true, after: ng.MostHubCall},
		"long after a yes no run got to": {approved: true, after: ng.MostHubCall + time.Millisecond, expired: true},
	} {
		t.Run(name, func(t *testing.T) {
			store := team(t)
			request := waitingFor(t, store, asked(1, ng.RequestStop, ""))
			if tt.approved {
				decide(t, store, request.Key, true, minutes(0))
			}

			at := minutes(0).Add(tt.after)
			standing := begin(t, store, request.Key, at)

			if standing.Expired != tt.expired {
				t.Errorf("it stands %+v, want it expired: %t", standing, tt.expired)
			}
			if !tt.approved && decide(t, store, request.Key, true, at) == tt.expired {
				t.Errorf("a yes then was kept: %t, want %t", tt.expired, !tt.expired)
			}
		})
	}
}

func TestBeginRequest_OneThatWaitsIsPlannedFromHowItsWorkerIsNow(t *testing.T) {
	store := team(t)
	request := waitingFor(t, store, asked(1, ng.RequestStop, ""))

	if standing := begin(t, store, request.Key, minutes(1)); !standing.LastRun.Equal(ran().Started) || !standing.WasRunning {
		t.Errorf("it stands %+v, want the run the worker is in", standing)
	}
}

func TestAnswerRequest_TellsWhatCameOfOneTheUserWasAskedAboutOnce(t *testing.T) {
	store := team(t)
	approved, plain := waitingFor(t, store, asked(1, ng.RequestStop, "")), takenRequest(t, store, asked(2, ng.RequestRestart, ""))
	decide(t, store, approved.Key, true, minutes(1))

	for _, key := range []string{approved.Key, approved.Key, plain.Key} {
		if _, err := store.AnswerRequest(t.Context(), key, ng.RequestAnswer{Said: "Stopped worker 42."}.Encode(), minutes(2)); err != nil {
			t.Fatal(err)
		}
	}
	hand(t, store, ng.Handover{Worker: agent(worker), From: orchestrator, To: agent(other)})

	_, told := openTo(t, store, orchestrator)
	about := 0
	for _, text := range told {
		if strings.Contains(text, "The user said yes") && strings.Contains(text, "Stopped worker 42.") {
			about++
		}
	}
	if about != 1 || len(told) != 2 {
		t.Errorf("it was told %q, want what came of the first request once, and that the worker moved", told)
	}
}

func TestHandWorker_ClosesARequestThatWaitsForTheUserAndTellsWhoAsked(t *testing.T) {
	store := team(t)
	request := waitingFor(t, store, asked(1, ng.RequestStop, ""))

	hand(t, store, ng.Handover{Worker: agent(worker), From: orchestrator})

	_, told := openTo(t, store, orchestrator)
	if len(approvals(t, store)) != 0 || decide(t, store, request.Key, true, minutes(6)) || len(told) != 2 {
		t.Errorf("it still waits, or %q was told; want it closed and told beside the move", told)
	}
}

func TestRemoveAgent_ClosesWhatTheOrchestratorAskedTheUser(t *testing.T) {
	store := team(t)
	request := waitingFor(t, store, asked(1, ng.RequestStop, ""))

	if err := store.RemoveAgent(t.Context(), agent(orchestrator), minutes(1)); err != nil {
		t.Fatal(err)
	}

	if len(approvals(t, store)) != 0 || decide(t, store, request.Key, true, minutes(2)) {
		t.Error("the request of a removed orchestrator still waits for the user")
	}
}

func TestRemoveAgent_ClosesWhatTheUserWasAskedToDoToTheWorkerAndTellsWhoAsked(t *testing.T) {
	store := team(t)
	stop, start := waitingFor(t, store, asked(1, ng.RequestStop, "")), waitingFor(t, store, asked(2, ng.RequestStart, "{}"))

	if err := store.RemoveAgent(t.Context(), agent(worker), minutes(1)); err != nil {
		t.Fatal(err)
	}

	_, told := openTo(t, store, orchestrator)
	if waiting := approvals(t, store); len(waiting) != 1 || waiting[0].Key != start.Key || decide(t, store, stop.Key, true, minutes(2)) {
		t.Errorf("%+v still wait, want only the start", waiting)
	}
	if len(told) != 1 || !strings.Contains(told[0], "was removed meanwhile") {
		t.Errorf("it was told %q, want that the worker was removed", told)
	}
}

func TestShowRequest_AsksNothingForAnOrchestratorThatIsGone(t *testing.T) {
	store := team(t)
	request := asked(1, ng.RequestStop, "")
	if _, err := store.AddRequest(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.TakeRequest(t.Context(), request.Key, true, minutes(0)); err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveAgent(t.Context(), agent(orchestrator), minutes(0)); err != nil {
		t.Fatal(err)
	}

	err := store.ShowRequest(t.Context(), request.Key, shownStop, minutes(0))

	if waiting := approvals(t, store); err != nil || len(waiting) != 0 {
		t.Errorf("ShowRequest() = %v and %+v wait, want none", err, waiting)
	}
}

func TestApprovals_LeavesOutWhatTheUserCanNoLongerAnswer(t *testing.T) {
	store := team(t)
	waitingFor(t, store, asked(1, ng.RequestStop, ""))

	last, err := store.Approvals(t.Context(), minutes(0).Add(ng.UserAnswersWithin))
	late, lateErr := store.Approvals(t.Context(), minutes(0).Add(ng.UserAnswersWithin+time.Millisecond))

	if err != nil || lateErr != nil || len(last) != 1 || len(late) != 0 {
		t.Errorf("%d wait in time and %d after it, %v, %v; want one, then none", len(last), len(late), err, lateErr)
	}
}

func TestAddRequest_JoinsOneTheUserWasAskedAboutUntilItsAnswerWasRead(t *testing.T) {
	store := team(t)
	first := waitingFor(t, store, asked(1, ng.RequestStop, ""))
	takenRequest(t, store, asked(2, ng.RequestRestart, ""))
	again := func(n int, at time.Time) string {
		request := asked(n, ng.RequestStop, "")
		request.MadeAt = at
		kept, err := store.AddRequest(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		return kept.Key
	}

	whileWaiting := again(3, minutes(2))
	// The time to answer counts from the last time it was asked for.
	kept := decide(t, store, first.Key, false, minutes(2).Add(ng.UserAnswersWithin))

	if whileWaiting != first.Key || !kept {
		t.Errorf("the same call while it waits made %s, and an answer in time was kept: %t; want it joined", whileWaiting, kept)
	}
}

func TestAddRequest_GivesATellingAnswerAgainOnlyUntilItsMessageIsRead(t *testing.T) {
	store := team(t)
	first := waitingFor(t, store, asked(1, ng.RequestStop, ""))
	decide(t, store, first.Key, false, minutes(1))
	// A call that was given the answer does not end that.
	if err := store.HearAnswer(t.Context(), first.Key); err != nil {
		t.Fatal(err)
	}
	late := asked(2, ng.RequestStop, "")
	late.MadeAt = minutes(1).Add(2 * ng.AnswerKeptFor)
	unread, err := store.AddRequest(t.Context(), late)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.OpenMessages(t.Context(), orchestrator, late.MadeAt); err != nil {
		t.Fatal(err)
	}

	late.Key = asked(3, ng.RequestStop, "").Key
	read, err := store.AddRequest(t.Context(), late)

	if err != nil || unread.Key != first.Key || read.Key != late.Key {
		t.Errorf("before the message was read the call got %s, and after it %s, %v; want the answer, then a request of its own", unread.Key, read.Key, err)
	}
}
