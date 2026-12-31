package ng

import (
	"reflect"
	"strings"
	"testing"
)

func TestPickKind(t *testing.T) {
	root := Ticket{Prefix: "ng", Number: 190}
	tests := []struct {
		name     string
		children []TicketChild
		want     KindPick
	}{
		{
			name: "open children start an orchestrator",
			children: []TicketChild{
				{Ticket: "ng-198", Open: false, Parent: "ng-190"},
				{Ticket: "ng-199", Open: true, Parent: "ng-190"},
				{Ticket: "https://tracker.example/other/4", Open: true, Parent: "ng-190"},
			},
			want: KindPick{Ticket: root, Kind: OrchestratorKind, Open: 2},
		},
		{
			name:     "only closed children start a worker",
			children: []TicketChild{{Ticket: "ng-198", Open: false, Parent: "ng-190"}},
			want:     KindPick{Ticket: root, Kind: WorkerKind},
		},
		{
			name: "no children start a worker",
			want: KindPick{Ticket: root, Kind: WorkerKind},
		},
		{
			name: "only an open grandchild starts a worker",
			children: []TicketChild{
				{Ticket: "ng-198", Open: false, Parent: "ng-190"},
				{Ticket: "ng-205", Open: true, Parent: "ng-198"},
			},
			want: KindPick{Ticket: root, Kind: WorkerKind},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PickKind(root, tt.children); got != tt.want {
				t.Errorf("PickKind = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestKindPick_Words(t *testing.T) {
	tests := []struct {
		name string
		pick KindPick
		want string
	}{
		{
			name: "many open children",
			pick: KindPick{Ticket: Ticket{Prefix: "ng", Number: 190}, Kind: OrchestratorKind, Open: 17},
			want: "ng-190 has 17 open child tickets, so this starts an orchestrator. To start a worker instead: ng start worker ng-190",
		},
		{
			name: "one open child",
			pick: KindPick{Ticket: Ticket{Prefix: "ng", Number: 190}, Kind: OrchestratorKind, Open: 1},
			want: "ng-190 has 1 open child ticket, so this starts an orchestrator. To start a worker instead: ng start worker ng-190",
		},
		{
			name: "none",
			pick: KindPick{Ticket: Ticket{Prefix: "ng", Number: 147}, Kind: WorkerKind},
			want: "ng-147 has no open child tickets, so this starts a worker.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.pick.Words(); got != tt.want {
				t.Errorf("Words = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseChildrenReply(t *testing.T) {
	root := Ticket{Prefix: "ng", Number: 190}
	tests := []struct {
		name  string
		reply string
		want  []TicketChild
	}{
		{
			name:  "no children is an empty list",
			reply: `{"children": []}`,
			want:  []TicketChild{},
		},
		{
			name: "children of children, one in another repo, and a blocker outside the ticket",
			reply: `{"children": [
				{"ticket": "ng-198", "title": "Add the orchestrator kind", "open": false, "parent": "ng-190", "blockers": []},
				{"ticket": "ng-218", "title": "Pick the kind", "open": true, "parent": "ng-190", "blockers": ["ng-198", "ng-7"]},
				{"ticket": "https://tracker.example/other/4", "title": "Elsewhere", "open": true, "parent": "ng-218",
				 "blockers": ["https://tracker.example/other/3"]}
			]}`,
			want: []TicketChild{
				{Ticket: "ng-198", Title: "Add the orchestrator kind", Open: false, Parent: "ng-190", Blockers: []string{}},
				{Ticket: "ng-218", Title: "Pick the kind", Open: true, Parent: "ng-190", Blockers: []string{"ng-198", "ng-7"}},
				{
					Ticket: "https://tracker.example/other/4", Title: "Elsewhere", Open: true, Parent: "ng-218",
					Blockers: []string{"https://tracker.example/other/3"},
				},
			},
		},
		{
			name:  "a title loses what would drive the terminal and stays on one line",
			reply: `{"children": [{"ticket": "ng-198", "title": "Add\u001b[2J the\nkind", "open": true, "parent": "ng-190", "blockers": []}]}`,
			want:  []TicketChild{{Ticket: "ng-198", Title: "Add[2J the kind", Open: true, Parent: "ng-190", Blockers: []string{}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseChildrenReply(root, []byte(tt.reply))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseChildrenReply = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParseChildrenReply_RefusesWhatItCannotUse(t *testing.T) {
	root := Ticket{Prefix: "ng", Number: 190}
	child := func(fields string) string { return `{"children": [` + fields + `]}` }
	tests := []struct {
		name, reply, want string
	}{
		{"not JSON", `children: none`, "is not one JSON object"},
		{"two objects", `{"children": []} {}`, "holds more than one JSON object"},
		{"no children key", `{}`, "has no children"},
		{"null children", `{"children": null}`, "has no children"},
		{"an unknown key", `{"children": [], "more": 1}`, "is not one JSON object"},
		{"a child with no ticket", child(`{"title": "x", "open": true, "parent": "ng-190", "blockers": []}`), "has a child with no ticket"},
		{"a child with no title", child(`{"ticket": "ng-1", "open": true, "parent": "ng-190", "blockers": []}`), "ng-1 has no title"},
		{"a child with a blank title", child(`{"ticket": "ng-1", "title": " ", "open": true, "parent": "ng-190", "blockers": []}`), "ng-1 has an empty title"},
		{"a child with no open", child(`{"ticket": "ng-1", "title": "x", "parent": "ng-190", "blockers": []}`), "ng-1 has no open"},
		{"a child with no parent", child(`{"ticket": "ng-1", "title": "x", "open": true, "blockers": []}`), "ng-1 has no parent"},
		{"a child with null blockers", child(`{"ticket": "ng-1", "title": "x", "open": true, "parent": "ng-190", "blockers": null}`), "ng-1 has no blockers"},
		{"a ticket of another prefix", child(`{"ticket": "api-1", "title": "x", "open": true, "parent": "ng-190", "blockers": []}`), `names "api-1", which is neither`},
		{"an address that is not https", child(`{"ticket": "http://example.com/1", "title": "x", "open": true, "parent": "ng-190", "blockers": []}`), "is neither"},
		{"an address with a token", child(`{"ticket": "https://x:tok@example.com/1", "title": "x", "open": true, "parent": "ng-190", "blockers": []}`), "is neither"},
		{"an address with a space", child(`{"ticket": "https://example.com/a b", "title": "x", "open": true, "parent": "ng-190", "blockers": []}`), "is neither"},
		{"an address with no host", child(`{"ticket": "https:///x", "title": "x", "open": true, "parent": "ng-190", "blockers": []}`), "is neither"},
		{"an option", child(`{"ticket": "-rf", "title": "x", "open": true, "parent": "ng-190", "blockers": []}`), "is neither"},
		{"a blocker that is neither", child(`{"ticket": "ng-1", "title": "x", "open": true, "parent": "ng-190", "blockers": ["--force"]}`), `names "--force", which is neither`},
		{"the ticket itself", child(`{"ticket": "ng-190", "title": "x", "open": true, "parent": "ng-190", "blockers": []}`), "lists ng-190 as its own child"},
		{
			"a child listed twice",
			child(`{"ticket": "ng-1", "title": "x", "open": true, "parent": "ng-190", "blockers": []},
			{"ticket": "ng-1", "title": "x", "open": true, "parent": "ng-190", "blockers": []}`),
			"lists ng-1 twice",
		},
		{
			"two children under each other and not the ticket",
			child(`{"ticket": "ng-1", "title": "x", "open": true, "parent": "ng-2", "blockers": []},
			{"ticket": "ng-2", "title": "x", "open": true, "parent": "ng-1", "blockers": []}`),
			"ng-1 is under itself",
		},
		{"an address with a bidi override", child(`{"ticket": "https://example.com/\u202e", "title": "x", "open": true, "parent": "ng-190", "blockers": []}`), "is neither"},
		{"a parent outside the tree", child(`{"ticket": "ng-1", "title": "x", "open": true, "parent": "ng-2", "blockers": []}`), "ng-1 has the parent ng-2, which it does not list"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseChildrenReply(root, []byte(tt.reply))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("ParseChildrenReply = %v, want an error holding %q", err, tt.want)
			}
		})
	}
}

func TestChildrenUnread(t *testing.T) {
	on := TicketOn{Ticket: Ticket{Prefix: "ng", Number: 190}, Tracker: TrackerFile{Tracker: "github-projects"}}
	seed := func(state ShippedState) *TrackerSeed {
		return &TrackerSeed{Name: "github-projects", Dir: "/config/trackers/github-projects", Files: []ShippedFile{{State: state}}}
	}
	const nameIt = "name the kind: ng start worker ng-190 or ng start orchestrator ng-190"
	tests := []struct {
		name string
		seed *TrackerSeed
		fix  string
	}{
		{name: "a current script, as offline, only says to name the kind", seed: seed(ShippedCurrent), fix: nameIt},
		{name: "an outdated script says to install the tracker again", seed: seed(ShippedOutdated), fix: nameIt + ", or update the tracker: ng setup, then Install tracker"},
		{
			name: "an edited script says where to add the command",
			seed: seed(ShippedEdited),
			fix:  nameIt + ", or add the children command to the script you edited in /config/trackers/github-projects",
		},
		{name: "a script ng does not ship says to add the command", fix: nameIt + ", or give the github-projects tracker a script that has the children command"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ChildrenUnread(on, tt.seed)

			want := Diagnostic{
				Severity: SeverityError,
				Reason:   ReasonCheckFailed,
				Summary:  "github-projects could not give the children of ng-190, so ng cannot pick the agent's kind",
				Fix:      tt.fix,
			}
			if got != want {
				t.Errorf("ChildrenUnread =\n%+v, want\n%+v", got, want)
			}
		})
	}
}
