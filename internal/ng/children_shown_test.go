package ng

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestChildrenOf_SaysWhatEachOpenOneWaitsFor(t *testing.T) {
	const elsewhere = "https://tracker.example/other/4"
	children := []TicketChild{
		{Ticket: "ng-1", Title: "done", Parent: "ng-190", Blockers: []string{"ng-2", "ng-900"}},
		{Ticket: "ng-2", Title: "ready", Open: true, Parent: "ng-190", Blockers: []string{"ng-1"}},
		{Ticket: "ng-3", Title: "waits", Open: true, Parent: "ng-2", Blockers: []string{"ng-1", "ng-2", "ng-900", elsewhere}},
	}

	got := ChildrenOf(Ticket{Prefix: "ng", Number: 190}, children)

	want := &ChildrenShown{Ticket: "ng-190", Children: []ChildShown{
		{Ticket: "ng-1", Title: "done", Parent: "ng-190"},
		{Ticket: "ng-2", Title: "ready", Open: true, Parent: "ng-190"},
		{Ticket: "ng-3", Title: "waits", Open: true, Parent: "ng-2", WaitsFor: []string{"ng-2"}, MayWaitFor: []string{"ng-900", elsewhere}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ChildrenOf() = %+v, want %+v", got, want)
	}
}

func TestRequestAnswer_LeavesOutClosedChildrenFirstAndCountsTheOpenOnesItLeavesOut(t *testing.T) {
	const closed, open = 200, 50
	tooLarge := []string{"https://tracker.example/" + strings.Repeat("x", mostRead)}
	tests := []struct {
		name string
		// blockers is what the first open one waits for elsewhere.
		blockers   []string
		openKept   int
		keepClosed bool
	}{
		{name: "every open one fits", openKept: open, keepClosed: true},
		{name: "an open one does not fit, so no closed one takes its place", blockers: tooLarge, openKept: open - 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			all := ChildrenShown{Ticket: "ng-190"}
			for i := range closed + open {
				all.Children = append(all.Children, ChildShown{Ticket: "ng-" + strconv.Itoa(i+1), Title: strings.Repeat("é", mostTitle), Open: i >= closed, Parent: "ng-190"})
			}
			all.Children[closed].MayWaitFor = tt.blockers

			got, err := ParseRequestAnswer(RequestAnswer{Children: &all}.Encode())

			if err != nil || got.Children == nil {
				t.Fatalf("the answer reads back as %+v, %v", got, err)
			}
			kept := map[bool]int{}
			for _, child := range got.Children.Children {
				kept[child.Open]++
			}
			if size := len(encoded(got.Children)); size > mostRead {
				t.Errorf("the children take %d bytes, want at most %d", size, mostRead)
			}
			if kept[true] != tt.openKept || (kept[false] > 0) != tt.keepClosed || kept[false] == closed {
				t.Errorf("it keeps %d open and %d closed, want %d open, and some closed: %t", kept[true], kept[false], tt.openKept, tt.keepClosed)
			}
			if got.Children.LeftOpen != open-kept[true] || got.Children.Left != closed+open-len(got.Children.Children) {
				t.Errorf("it counts %d left out, %d of them open, beside %d open and %d closed", got.Children.Left, got.Children.LeftOpen, kept[true], kept[false])
			}
		})
	}
}

func TestOwnChildrenUnread_SaysWhatIsWrongWithTheTracker(t *testing.T) {
	on := TicketOn{Ticket: Ticket{Prefix: "ng", Number: 190}, Tracker: TrackerFile{Tracker: "fake"}}
	outdated := &TrackerSeed{Name: "fake", Files: []ShippedFile{{State: ShippedOutdated}}}
	for _, tt := range []struct {
		name      string
		seed      *TrackerSeed
		installed bool
		want      string
	}{
		{name: "one that is current or not ng's", installed: true, want: ""},
		{name: "one not ng's that is not installed", want: ", since that tracker is not installed on the user's Mac"},
		{name: "one of ng's with only its script missing", seed: outdated, want: ", since that tracker is not installed on the user's Mac"},
		{name: "an outdated one", seed: outdated, installed: true, want: ", and that tracker is outdated on the user's Mac"},
	} {
		if got, want := OwnChildrenUnread(on, tt.seed, tt.installed).Summary, "fake could not give the children of ng-190"+tt.want; got != want {
			t.Errorf("%s: %q, want %q", tt.name, got, want)
		}
	}
}

func TestRequestFailed_NamesWhatARequestAboutItsOwnOrchestratorWasFor(t *testing.T) {
	for action, want := range map[RequestAction]string{
		RequestChildren: "ng could not read the children of your ticket, for a reason on the user's Mac",
		RequestWorkers:  "ng could not read your workers, for a reason on the user's Mac",
	} {
		if got := RequestFailed(HubRequest{Worker: "ng-190", Action: action}).Summary; got != want {
			t.Errorf("%s: %q, want %q", action, got, want)
		}
	}
}
