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

	want := &TicketChildren{Ticket: "ng-190", Children: []ChildShown{
		{Ticket: "ng-1", Title: "done", Parent: "ng-190"},
		{Ticket: "ng-2", Title: "ready", Open: true, Parent: "ng-190"},
		{Ticket: "ng-3", Title: "waits", Open: true, Parent: "ng-2", WaitsFor: []string{"ng-2"}, MayWaitFor: []string{"ng-900", elsewhere}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ChildrenOf() = %+v, want %+v", got, want)
	}
}

func TestRequestAnswer_LeavesOutClosedChildrenFirstAndCountsThem(t *testing.T) {
	const closed, open = 200, 50
	all := TicketChildren{Ticket: "ng-190"}
	for i := range closed + open {
		all.Children = append(all.Children, ChildShown{Ticket: "ng-" + strconv.Itoa(i+1), Title: strings.Repeat("é", mostTitle), Open: i >= closed, Parent: "ng-190"})
	}
	all.Children[closed].MayWaitFor = []string{"https://tracker.example/" + strings.Repeat("x", mostRead)}

	got, err := ParseRequestAnswer(RequestAnswer{Children: &all}.Encode())

	if err != nil || got.Children == nil {
		t.Fatalf("the answer reads back as %+v, %v", got, err)
	}
	kept := map[bool]int{}
	for _, child := range got.Children.Children {
		kept[child.Open]++
	}
	if size := len(encoded(got.Children)); size > mostRead+len(`,"left":9999`) {
		t.Errorf("the children take %d bytes, want about %d at most", size, mostRead)
	}
	if kept[true] != open-1 || kept[false] == 0 || kept[false] == closed || got.Children.Left != closed+open-len(got.Children.Children) {
		t.Errorf("it keeps %d open and %d closed and counts %d left out; want every open one but the one too large to fit, then closed ones", kept[true], kept[false], got.Children.Left)
	}
}

func TestOwnChildrenUnread_SaysWhenTheTrackerNeedsInstalling(t *testing.T) {
	on := TicketOn{Ticket: Ticket{Prefix: "ng", Number: 190}, Tracker: TrackerFile{Tracker: "fake"}}
	seed := func(state ShippedState) *TrackerSeed {
		return &TrackerSeed{Name: "fake", Files: []ShippedFile{{State: state}}}
	}
	for name, tt := range map[string]struct {
		seed *TrackerSeed
		want string
	}{
		"one ng does not ship": {want: "fake could not give the children of ng-190"},
		"one as ng ships it":   {seed: seed(ShippedCurrent), want: "fake could not give the children of ng-190"},
		"an outdated one":      {seed: seed(ShippedOutdated), want: "fake could not give the children of ng-190, and that tracker is outdated on the user's Mac"},
		"one that is gone":     {seed: seed(ShippedMissing), want: "fake could not give the children of ng-190, and that tracker is not installed on the user's Mac"},
	} {
		if got := OwnChildrenUnread(on, tt.seed).Summary; got != tt.want {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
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
