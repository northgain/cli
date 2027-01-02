package store

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/northgain/cli/internal/ng"
)

// team opens a store in which worker and sibling are orchestrator's.
func team(t *testing.T) *Store {
	t.Helper()
	store := open(t, filepath.Join(t.TempDir(), "hub.db"))
	putAgents(t, store)
	for _, one := range []string{worker, sibling} {
		if err := store.SetOrchestrator(t.Context(), one, orchestrator); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func plain(from, to string) ng.HubMessage {
	return ng.HubMessage{Kind: ng.MessagePlain, From: from, To: to, Text: "Rebased.", SentAt: minutes(0)}
}

// watched is the messages the store tells an ng run of.
func watched(t *testing.T, store *Store) []ng.UnclosedMessage {
	t.Helper()
	shown := errors.New("shown")
	var unclosed []ng.UnclosedMessage
	err := store.WatchWork(t.Context(), time.Millisecond, func(work ng.HubWork) error {
		unclosed = work.Unclosed
		return shown
	})
	if !errors.Is(err, shown) {
		t.Fatal(err)
	}
	return unclosed
}

func TestReportMessage_TellsTheSenderAndTheOrchestratorOnce(t *testing.T) {
	tests := []struct {
		name     string
		from, to string
		gone     string
		want     []string
	}{
		{name: "a worker's message to a sibling", from: worker, to: sibling, want: []string{worker, orchestrator}},
		{name: "the orchestrator's own message", from: orchestrator, to: worker, want: []string{orchestrator}},
		{name: "a message to the orchestrator", from: worker, to: orchestrator, want: []string{worker}},
		{name: "a receiver that is gone", from: worker, to: sibling, gone: sibling, want: []string{worker, orchestrator}},
		{name: "a sender that is gone", from: worker, to: sibling, gone: worker, want: []string{orchestrator}},
		{name: "an orchestrator whose worker is now another's", from: other, to: worker, want: []string{other}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := team(t)
			id := send(t, store, plain(tt.from, tt.to))
			if tt.gone != "" {
				if err := store.RemoveAgent(t.Context(), agent(tt.gone)); err != nil {
					t.Fatal(err)
				}
			}

			for range 2 {
				if err := store.ReportMessage(t.Context(), id, "It was not acknowledged.", minutes(30)); err != nil {
					t.Fatal(err)
				}
			}

			var told []string
			for _, target := range targets() {
				messages, _, err := store.OpenMessages(t.Context(), target, minutes(31))
				if err != nil {
					t.Fatal(err)
				}
				for _, m := range messages {
					if m.From == ng.HubSender && m.Text == "It was not acknowledged." && m.SentAt.Equal(minutes(30)) {
						told = append(told, target)
					}
				}
			}
			slices.Sort(told)
			slices.Sort(tt.want)
			if !slices.Equal(told, tt.want) {
				t.Errorf("told %v, want %v, once each", told, tt.want)
			}
		})
	}
}

func TestReportMessage_LeavesAClosedMessageAndTheHubsOwnAlone(t *testing.T) {
	store := team(t)
	closed := send(t, store, plain(worker, sibling))
	if err := store.Ack(t.Context(), closed, sibling, minutes(1)); err != nil {
		t.Fatal(err)
	}
	reported := send(t, store, plain(worker, orchestrator))
	if err := store.ReportMessage(t.Context(), reported, "It was not acknowledged.", minutes(30)); err != nil {
		t.Fatal(err)
	}
	report := watched(t, store)

	for _, id := range []int64{closed, report[0].ID} {
		if err := store.ReportMessage(t.Context(), id, "Again.", minutes(60)); err != nil {
			t.Fatal(err)
		}
	}

	if after := watched(t, store); len(report) != 1 || report[0].From != ng.HubSender || report[0].To != worker || !slices.Equal(after, report) {
		t.Errorf("the watch showed %+v, then %+v; want the one report to %s both times", report, after, worker)
	}
}

func TestWatchWork_TellsOfAMessageUntilItIsClosedOrReported(t *testing.T) {
	store := team(t)
	sent := plain(orchestrator, worker)
	want := ng.UnclosedMessage{Kind: ng.MessagePlain, From: orchestrator, To: worker, SentAt: minutes(0)}
	first, second := want, want
	first.ID, second.ID = send(t, store, sent), send(t, store, sent)
	unread := watched(t, store)

	if _, _, err := store.OpenMessages(t.Context(), worker, minutes(1)); err != nil {
		t.Fatal(err)
	}
	for _, at := range []int{15, 20} {
		if err := store.MarkWoken(t.Context(), worker, ng.WakeFor{Chased: first.ID}, minutes(at)); err != nil {
			t.Fatal(err)
		}
	}
	chased := watched(t, store)
	if err := store.Ack(t.Context(), second.ID, worker, minutes(21)); err != nil {
		t.Fatal(err)
	}
	acked := watched(t, store)

	if !slices.Equal(unread, []ng.UnclosedMessage{first, second}) {
		t.Errorf("at first it showed %+v, want %+v and %+v", unread, first, second)
	}
	first.Read, second.Read, first.ChasedAt = true, true, minutes(15)
	if !slices.Equal(chased, []ng.UnclosedMessage{first, second}) {
		t.Errorf("once one was chased it showed %+v, want %+v and %+v", chased, first, second)
	}
	if !slices.Equal(acked, []ng.UnclosedMessage{first}) {
		t.Errorf("once one was closed it showed %+v, want %+v", acked, first)
	}
}

func TestWatchWork_AFloodToOneAgentLeavesRoomForAnothersMessages(t *testing.T) {
	store := team(t)
	for range ng.MostUnclosed + 1 {
		send(t, store, plain(worker, sibling))
	}
	last := send(t, store, plain(sibling, worker))

	unclosed := watched(t, store)

	if len(unclosed) != ng.MostUnclosed+1 || unclosed[len(unclosed)-1].ID != last || unclosed[0].ID != 1 {
		t.Errorf("it showed %d messages, %+v last; want the oldest %d of the flood and message %d", len(unclosed), unclosed[len(unclosed)-1], ng.MostUnclosed, last)
	}
}
