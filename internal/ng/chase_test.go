package ng

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

const chaseHub = "ng-hub"

func sentAt() time.Time { return time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC) }

func after(minutes int) time.Time { return sentAt().Add(time.Duration(minutes) * time.Minute) }

func receiver(state AgentState) ListedAgent { return listedAt(state, sentAt().Add(-time.Hour)) }

func unclosed(edit func(*UnclosedMessage)) UnclosedMessage {
	m := UnclosedMessage{ID: 7, Kind: MessagePlain, From: "lead", To: "api-42", SentAt: sentAt(), Read: true}
	if edit != nil {
		edit(&m)
	}
	return m
}

func chasedAt(minutes int) func(*UnclosedMessage) {
	return func(m *UnclosedMessage) { m.ChasedAt = after(minutes) }
}

// TestChase_WhatIsDueAtEachTime is the whole timing of a message that is not closed: what ng does for it at a time, for a receiver in a state.
func TestChase_WhatIsDueAtEachTime(t *testing.T) {
	gone := ListedAgent{}
	elsewhere, unread := receiver(AgentDone), receiver(AgentDone).NotRead(errors.New("docker is busy"))
	elsewhere.Hub = "ng-hub-other"
	tests := []struct {
		name       string
		message    UnclosedMessage
		receiver   ListedAgent
		held       HoldReason
		unsure     time.Duration
		seen       time.Duration
		now        time.Time
		wantChased bool
		wantReport bool
	}{
		{name: "nothing just before 15 minutes", message: unclosed(nil), receiver: receiver(AgentDone), now: after(15).Add(-time.Second)},
		{name: "chased at 15 minutes", message: unclosed(nil), receiver: receiver(AgentDone), now: after(15), wantChased: true},
		{name: "a working receiver is chased too", message: unclosed(nil), receiver: receiver(AgentWorking), now: after(15), wantChased: true},
		{name: "never chased twice", message: unclosed(chasedAt(15)), receiver: receiver(AgentDone), now: after(29)},
		{name: "reported 15 minutes after it was chased", message: unclosed(chasedAt(15)), receiver: receiver(AgentDone), seen: 15 * time.Minute, now: after(30), wantReport: true},
		{name: "not before, when it was chased late", message: unclosed(chasedAt(25)), receiver: receiver(AgentDone), seen: 15*time.Minute - time.Second, now: after(39)},
		{name: "nor while ng run saw it for less, however long ago that was", message: unclosed(chasedAt(15)), receiver: receiver(AgentDone), seen: time.Minute, now: after(600)},
		{name: "chased and then gone it is reported by the clock", message: unclosed(chasedAt(15)), receiver: gone, now: after(30), wantReport: true},
		{name: "a blocked receiver is not chased", message: unclosed(nil), receiver: receiver(AgentBlocked), now: after(29)},
		{name: "one blocked for 30 minutes is reported", message: unclosed(nil), receiver: receiver(AgentBlocked), now: after(30), wantReport: true},
		{name: "one stopped for 30 minutes is reported", message: unclosed(nil), receiver: receiver(AgentStopped), now: after(30), wantReport: true},
		{name: "one whose status was not read for 15 minutes is reported", message: unclosed(nil), receiver: unread, unsure: 15 * time.Minute, now: after(30), wantReport: true},
		{name: "not one whose status was not read for less", message: unclosed(nil), receiver: unread, unsure: 15*time.Minute - time.Second, now: after(600)},
		{name: "nor one that is starting", message: unclosed(nil), receiver: receiver(AgentStarting), now: after(600)},
		{name: "one it failed to wake for 15 minutes is reported", message: unclosed(nil), receiver: receiver(AgentDone), held: HeldByFailure, unsure: 15 * time.Minute, now: after(600), wantChased: true, wantReport: true},
		{name: "one it failed to wake once is tried again", message: unclosed(nil), receiver: receiver(AgentDone), held: HeldByFailure, now: after(600), wantChased: true},
		{name: "one that is gone is reported", message: unclosed(nil), receiver: gone, now: after(30), wantReport: true},
		{name: "one of another hub is reported", message: unclosed(nil), receiver: elsewhere, now: after(30), wantReport: true},
		{name: "one whose wake is held is reported", message: unclosed(nil), receiver: receiver(AgentDone), held: HeldByDraft, now: after(30), wantChased: true, wantReport: true},
		{name: "one that can be woken is first chased, however late", message: unclosed(nil), receiver: receiver(AgentDone), now: after(600), wantChased: true},
		{name: "the hub's own report is chased", message: unclosed(func(m *UnclosedMessage) { m.From = HubSender }), receiver: receiver(AgentDone), now: after(15), wantChased: true},
		{name: "and never reported", message: unclosed(func(m *UnclosedMessage) { m.From = HubSender }), receiver: receiver(AgentStopped), now: after(600)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agents, open := []ListedAgent{tt.receiver}, []UnclosedMessage{tt.message}
			holds := map[string]WakeHold{}
			if tt.held != "" {
				holds["api-42"] = WakeHold{Target: "api-42", Reason: tt.held}
			}
			sightings := []Sighting{
				{Target: "api-42", Standing: StandsUnsure, From: tt.now.Add(-tt.unsure), To: tt.now},
				{Target: "api-42", Standing: StandsReady, From: tt.now.Add(-tt.seen), To: tt.now},
			}

			wakes := PlanWakes(chaseHub, WakeSnapshot{Agents: agents, Unclosed: open, Now: tt.now})
			reports := PlanReports(chaseHub, ChaseSnapshot{Agents: agents, Unclosed: open, Holds: holds, Sightings: sightings, Now: tt.now})

			if chased := len(wakes) == 1 && wakes[0].Chased == 7; chased != tt.wantChased || len(wakes) > 1 {
				t.Errorf("PlanWakes() = %+v, want it chased %t", wakes, tt.wantChased)
			}
			if (len(reports) == 1) != tt.wantReport {
				t.Errorf("PlanReports() = %+v, want it reported %t", reports, tt.wantReport)
			}
		})
	}
}

func TestPlanWakes_OneWakeChasesEveryMessageDueAndIsToldAgainAlone(t *testing.T) {
	due := unclosed(nil)
	later := unclosed(func(m *UnclosedMessage) { m.ID, m.SentAt = 8, after(1) })
	young := unclosed(func(m *UnclosedMessage) { m.ID, m.SentAt, m.Read = 9, after(10), false })
	found := WakeSnapshot{
		Agents:   []ListedAgent{receiver(AgentDone)},
		Pending:  []PendingMessages{{Target: "api-42", Newest: 9, WokenAt: after(10)}},
		Unclosed: []UnclosedMessage{due, later, young},
		Now:      after(16),
	}

	first := PlanWakes(chaseHub, found)
	found.Woken = map[string]Woken{"api-42": {Created: receiver(AgentDone).Created, Untold: WakeFor{Chased: 8}, At: after(16)}}
	untold := PlanWakes(chaseHub, found)

	if want := (WakeFor{Chased: 8}); len(first) != 1 || first[0].WakeFor != want || first[0].Sent {
		t.Errorf("PlanWakes() = %+v, want one wake for %+v", first, want)
	}
	if len(untold) != 1 || !untold[0].Sent {
		t.Errorf("once woken and the hub not told, PlanWakes() = %+v, want it only told", untold)
	}
}

func TestWatchReceivers_CountsTheTimeAReceiverCouldNotBeWoken(t *testing.T) {
	const gap = 8 * time.Second
	open := []UnclosedMessage{unclosed(nil)}
	var sightings []Sighting
	look := func(state AgentState, from, to time.Time) {
		for at := from; !at.After(to); at = at.Add(5 * time.Second) {
			sightings = WatchReceivers(chaseHub, ChaseSnapshot{Agents: []ListedAgent{receiver(state)}, Unclosed: open, Sightings: sightings, Now: at}, gap)
		}
	}

	look(AgentBlocked, after(0), after(5))
	look(AgentWorking, after(5).Add(5*time.Second), after(8))
	look(AgentStopped, after(8), after(20))
	// ng run was down here, and saw nothing.
	look(AgentStopped, after(25), after(28))

	report := PlanReports(chaseHub, ChaseSnapshot{Agents: []ListedAgent{receiver(AgentStopped)}, Unclosed: open, Sightings: sightings, Now: after(30)})
	if len(sightings) != 4 || len(report) != 1 || report[0].Blocked != 5*time.Minute || report[0].Stopped != 15*time.Minute {
		t.Errorf("reported %+v from %+v, want 5 minutes blocked and 15 stopped", report, sightings)
	}
	flipping := []Sighting(nil)
	for i, state := range []AgentState{AgentDone, AgentBlocked, AgentDone} {
		flipping = WatchReceivers(chaseHub, ChaseSnapshot{Agents: []ListedAgent{receiver(state)}, Unclosed: open, Sightings: flipping, Now: after(0).Add(time.Duration(i) * 5 * time.Second)}, gap)
	}
	if len(flipping) != 3 || flipping[2].To.Sub(flipping[2].From) != 5*time.Second {
		t.Errorf("one that stands another way at each look gives %+v, want no time lost between", flipping)
	}
	if left := WatchReceivers(chaseHub, ChaseSnapshot{Agents: []ListedAgent{receiver(AgentStopped)}, Sightings: sightings, Now: after(31)}, gap); len(left) != 0 {
		t.Errorf("with every message closed it kept %+v, want nothing", left)
	}
}

func TestWatchReceivers_CountsOnlyTimeAfterTheMessageWasSent(t *testing.T) {
	older := unclosed(func(m *UnclosedMessage) { m.ID, m.SentAt = 6, after(-20) })
	sightings := []Sighting{{Target: "api-42", Standing: StandsBlocked, From: after(-20), To: after(10)}}

	reports := PlanReports(chaseHub, ChaseSnapshot{Agents: []ListedAgent{receiver(AgentBlocked)}, Unclosed: []UnclosedMessage{older, unclosed(nil)}, Sightings: sightings, Now: after(30)})

	if len(reports) != 2 || reports[0].Blocked != 30*time.Minute || reports[1].Blocked != 10*time.Minute {
		t.Errorf("PlanReports() = %+v, want 30 minutes blocked for the older and 10 for the newer", reports)
	}
}

func TestReport_TextSaysWhatHappenedAndHowLongTheReceiverWasAway(t *testing.T) {
	tests := []struct {
		name   string
		report Report
		want   []string
		not    []string
	}{
		{
			name:   "read and not acknowledged",
			report: Report{Message: unclosed(chasedAt(15)), Receiver: StandsReady, At: after(30)},
			want:   []string{"Message 7 from lead to api-42", "2027-01-02 09:00 UTC", "was not acknowledged in 30 minutes", "api-42 has read it", "woke api-42 for it again at 2027-01-02 09:15 UTC"},
			not:    []string{"stopped", "blocked", "never"},
		},
		{
			name: "never delivered to a receiver that was stopped and blocked",
			report: Report{
				Message:  unclosed(func(m *UnclosedMessage) { m.Read = false }),
				Receiver: StandsStopped, Stopped: 20 * time.Minute, Blocked: time.Minute + 20*time.Second, At: after(30),
			},
			want: []string{"never delivered", "stopped for 20 minutes", "blocked on the user for 1 minute.", "It is stopped now", "could not wake api-42 for it again"},
			not:  []string{"has read it"},
		},
		{
			name:   "a question to a blocked receiver",
			report: Report{Message: unclosed(func(m *UnclosedMessage) { m.Kind = MessageQuestion }), Receiver: StandsBlocked, Blocked: 30 * time.Minute, At: after(30)},
			want:   []string{"Question 7", "was not answered in", "blocked on the user for 30 minutes", "It is blocked on the user now"},
			not:    []string{"stopped for"},
		},
		{
			name:   "a receiver that is gone",
			report: Report{Message: unclosed(func(m *UnclosedMessage) { m.Kind, m.Read = MessageAnswer, false }), Receiver: StandsGone, At: after(30)},
			want:   []string{"Answer 7", "never delivered", "no longer reaches the hub"},
			not:    []string{"could not wake", "now."},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.report.Text()

			missing := slices.DeleteFunc(tt.want, func(s string) bool { return strings.Contains(got, s) })
			wrong := slices.DeleteFunc(tt.not, func(s string) bool { return !strings.Contains(got, s) })
			if err != nil || len(missing) > 0 || len(wrong) > 0 || strings.Contains(got, "\n") {
				t.Errorf("Text() = %q, %v; lacks %q and should not hold %q", got, err, missing, wrong)
			}
		})
	}
}

func TestReportTeam_NotesAreForTheSenderAndOneOrchestratorButNeverTheReceiver(t *testing.T) {
	lead := TeamPlace{Target: "lead", Role: RoleOrchestrator}
	other := TeamPlace{Target: "other", Role: RoleOrchestrator}
	first := TeamPlace{Target: "201", Role: RoleWorker, Orchestrator: "lead"}
	second := TeamPlace{Target: "202", Role: RoleWorker, Orchestrator: "lead"}
	const report, outOfReach = "It is blocked.", "can no longer reach one another"
	tests := []struct {
		name string
		to   string
		team ReportTeam
		want []string
		says string
	}{
		{name: "a worker's message to a sibling", to: "202", team: ReportTeam{Sender: first, Receiver: second}, want: []string{"201", "lead"}, says: report},
		{name: "the orchestrator's own message", to: "202", team: ReportTeam{Sender: lead, Receiver: second}, want: []string{"lead"}, says: report},
		{name: "a message to the orchestrator", to: "lead", team: ReportTeam{Sender: first, Receiver: lead}, want: []string{"201"}, says: report},
		{name: "a message to an orchestrator that is gone", to: "lead", team: ReportTeam{Sender: first}, want: []string{"201"}, says: report},
		{name: "a receiver that is gone", to: "202", team: ReportTeam{Sender: first}, want: []string{"201", "lead"}, says: report},
		{name: "a sender that is gone", to: "202", team: ReportTeam{Receiver: second}, want: []string{"lead"}, says: report},
		{name: "a sender with no orchestrator any more", to: "202", team: ReportTeam{Sender: TeamPlace{Target: "201", Role: RoleWorker}, Receiver: second}, want: []string{"201"}, says: outOfReach},
		{name: "an orchestrator whose worker is now another's", to: "202", team: ReportTeam{Sender: other, Receiver: second}, want: []string{"other"}, says: outOfReach},
		{name: "no one left", to: "202"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			notes, err := tt.team.Notes(HubMessage{ID: 7, To: tt.to}, report)

			var told []string
			for _, note := range notes {
				told = append(told, note.To)
				if !strings.Contains(note.Text, tt.says) {
					t.Errorf("%s is told %q, want it to say %q", note.To, note.Text, tt.says)
				}
			}
			if err != nil || !slices.Equal(told, tt.want) {
				t.Errorf("Notes() are for %v, %v, want %v", told, err, tt.want)
			}
		})
	}
}
