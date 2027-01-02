package agent

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/northgain/cli/internal/agent/agenttest"
	"github.com/northgain/cli/internal/ng"
)

func childrenWorld(target string) *world {
	w := requestWorld()
	w.docker.Container, w.docker.Labels = ng.ContainerRunning, agenttest.LeadOn(target).Labels()
	w.tracker.Tree = []ng.TicketChild{{Ticket: "api-43", Title: "Part", Open: true, Parent: "api-42"}}
	return w
}

func (w *world) children(t *testing.T) (ChildrenResult, error) {
	t.Helper()
	use := Children{Containers: w.docker, Settings: w.settings, Tickets: w.start().Tickets, Requests: w.docker, Hub: agenttest.Hub()}
	return use.Run(t.Context(), ChildrenInput{For: agenttest.Asked(ng.RequestChildren)})
}

func TestChildren_AreThoseOfTheTicketTheOrchestratorsContainerNamesAsTheyAreNow(t *testing.T) {
	w := childrenWorld("api-42")
	if _, err := w.children(t); err != nil {
		t.Fatal(err)
	}
	w.tracker.Tree[0].Open = false
	w.tracker.Calls, w.docker.Calls = nil, nil

	got, err := w.children(t)

	want := &ng.ChildrenShown{Ticket: "api-42", Children: []ng.ChildShown{{Ticket: "api-43", Title: "Part", Parent: "api-42"}}}
	if err != nil || len(got.Diagnostics) != 0 || !reflect.DeepEqual(got.Found, want) {
		t.Errorf("Run() = %+v, %v, want %+v", got, err, want)
	}
	mirror := monorepo().Mirror(mirrorsDir)
	if want := []string{"fetch " + mirror, "read " + mirror, "children fake api-42"}; !slices.Equal(w.tracker.Calls, want) {
		t.Errorf("tracker calls = %q, want %q", w.tracker.Calls, want)
	}
	if !slices.Equal(w.docker.Calls, []string{"begin-request"}) {
		t.Errorf("docker calls = %q, want nothing changed", w.docker.Calls)
	}
}

func TestChildren_AreRefusedWithWhy(t *testing.T) {
	tests := []struct {
		name   string
		target string
		change func(w *world)
		want   string
	}{
		{name: "to an orchestrator on a name", target: "lead", want: "you have no ticket"},
		{name: "to one the hub no longer knows", target: "api-42", change: func(w *world) { w.docker.Standing.Stands = false }, want: "is gone"},
		{name: "to one whose container is gone", target: "api-42", change: func(w *world) { w.docker.Container, w.docker.Labels = ng.ContainerMissing, nil }, want: "is gone"},
		{name: "to one whose name an agent made since has", target: "api-42", change: func(w *world) {
			again := agenttest.LeadOn("api-42")
			again.HubToken = ng.HashToken(ng.NewSecret("made again"))
			w.docker.Labels = again.Labels()
		}, want: "is gone"},
		{name: "for a prefix no file defines any more", target: "api-42", change: func(w *world) { w.tracker.OnMac = nil }, want: "No tracker file defines the prefix api any more"},
		{name: "for a prefix two files define", target: "api-42", change: func(w *world) {
			w.tracker.OnMac = []ng.TrackerFile{agenttest.APIFile(), agenttest.APIFile()}
		}, want: "two tracker files define"},
		{name: "while a repo's tracker files cannot be read", target: "api-42", change: func(w *world) { w.tracker.Origins = nil }, want: "could not read the tracker files of one repo or more"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := childrenWorld(tt.target)
			if tt.change != nil {
				tt.change(w)
			}

			got, err := w.children(t)

			if err != nil || got.Found != nil || len(got.Diagnostics) != 1 || !strings.Contains(got.Diagnostics[0].Summary, tt.want) || !ng.Stopped(got.Diagnostics) {
				t.Errorf("Run() = %+v, %v, want it refused since %q", got, err, tt.want)
			}
			if slices.ContainsFunc(w.tracker.Calls, func(call string) bool { return strings.HasPrefix(call, "children") }) {
				t.Errorf("tracker calls = %q, want its script not run", w.tracker.Calls)
			}
		})
	}
}

func TestChildren_AScriptThatFailsIsAProblemWithItsOwnWordsInTheDetailAlone(t *testing.T) {
	w := childrenWorld("api-42")
	w.tracker.ChildrenErr = fmt.Errorf("%w: no script at /Users/dev/.config/ng", ng.ErrTrackerNotInstalled)

	got, err := w.children(t)

	if err != nil || got.Found != nil || len(got.Diagnostics) != 1 {
		t.Fatalf("Run() = %+v, %v, want one problem", got, err)
	}
	if told := ng.ReadProblem(got.Diagnostics[0]); got.Diagnostics[0].Detail != w.tracker.ChildrenErr.Error() || told.Detail != "" || !strings.HasSuffix(told.Summary, "is not installed on the user's Mac") || strings.Contains(told.Fix, "ng setup") {
		t.Errorf("it says %+v, and the orchestrator is told %+v; want why for the user alone", got.Diagnostics[0], told)
	}
}
