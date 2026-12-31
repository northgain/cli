package agent

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func (w *world) pickKind() PickKind {
	return PickKind{Settings: w.settings, Tickets: w.start().Tickets}
}

func TestPickKind_PicksFromTheTicketsChildrenAndStartsNothing(t *testing.T) {
	w := newWorld()
	w.tracker.Tree = []ng.TicketChild{{Ticket: "api-43", Title: "Part", Open: true, Parent: "api-42", Blockers: []string{}}}

	result, err := w.pickKind().Run(t.Context(), PickKindInput{Target: "api-42"})

	want := &ng.KindPick{Ticket: ng.Ticket{Prefix: "api", Number: 42}, Kind: ng.OrchestratorKind, Open: 1}
	if err != nil || !reflect.DeepEqual(result.Pick, want) || len(result.Diagnostics) != 0 {
		t.Errorf("Run() = %+v, %v, want %+v", result, err, want)
	}
	mirror := monorepo().Mirror(mirrorsDir)
	if want := []string{"fetch " + mirror, "read " + mirror, "get fake api-42", "children fake api-42"}; !slices.Equal(w.tracker.Calls, want) {
		t.Errorf("tracker calls = %q, want %q", w.tracker.Calls, want)
	}
	if len(w.docker.Calls) != 0 {
		t.Errorf("docker calls = %q, want none", w.docker.Calls)
	}
}

func TestPickKind_SaysWhyItCannotPick(t *testing.T) {
	tests := []struct {
		name   string
		target string
		setup  func(w *world)
		want   ng.Diagnostic
	}{
		{
			name:   "children that cannot be read",
			target: "api-42",
			setup:  func(w *world) { w.tracker.ChildrenErr = errors.New("offline") },
			want: func() ng.Diagnostic {
				d := ng.ChildrenUnread(ng.TicketOn{Ticket: ng.Ticket{Prefix: "api", Number: 42}, Tracker: agenttest.APIFile()}, nil)
				d.Detail = "offline"
				return d
			}(),
		},
		{
			name:   "a ticket the tracker cannot get",
			target: "api-42",
			setup:  func(w *world) { w.tracker.GetErr = errors.New("no such issue") },
			want: ng.Diagnostic{
				Severity: ng.SeverityError, Reason: ng.ReasonCheckFailed, Summary: "fake could not get api-42", Detail: "no such issue",
				Fix: "check api-42 exists, and the settings in " + agenttest.APIFile().Where(),
			},
		},
		{
			name:   "a prefix no tracker file defines",
			target: "web-1",
			setup:  func(*world) {},
			want:   ng.NeedsKind("web-1"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			tt.setup(w)

			result, err := w.pickKind().Run(t.Context(), PickKindInput{Target: tt.target})

			if err != nil || result.Pick != nil || !slices.Equal(result.Diagnostics, []ng.Diagnostic{tt.want}) {
				t.Errorf("Run() = %+v, %v, want only %+v", result, err, tt.want)
			}
		})
	}
}
