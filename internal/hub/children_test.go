package hub

import (
	"reflect"
	"testing"

	"github.com/northgain/cli/internal/ng"
)

func TestHub_OnlyTheChildrenOfTheCallersOwnTicketCanBeAskedFor(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	session := connect(t, hub.url, tokenOf(splitEpic), protocols()[0])
	for _, argument := range []string{"ticket", "worker", "orchestrator"} {
		named := call(t, session, "ng_children", map[string]any{argument: otherEpic})

		if !named.IsError {
			t.Errorf("ng_children with a %s = %+v, want it refused, since it takes nothing", argument, named)
		}
	}
	var asked ng.HubRequest

	reading(t, hub, "ng_children", nil, func(request ng.HubRequest) ng.RequestAnswer {
		asked = request
		return ng.RequestAnswer{}
	})

	if asked.Action != ng.RequestChildren || asked.Orchestrator != splitEpic || asked.Worker != splitEpic || asked.Details != "" || asked.OrchestratorToken != ng.HashToken(ng.NewSecret(tokenOf(splitEpic))) {
		t.Errorf("it asked for %+v, want the caller's own children, by its token", asked)
	}
}

func TestHub_ChildrenAreGivenWithWhatEachWaitsForAndWhoseWordsTheTitlesAre(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	found := ng.ChildrenShown{Ticket: "api-42", Left: 2, LeftOpen: 1, Children: []ng.ChildShown{
		{Ticket: "api-44", Title: "Serve tea", Open: true, Parent: "api-42", WaitsFor: []string{"api-43"}, MayWaitFor: []string{"api-7"}},
	}}

	got := structured[childrenView](t, reading(t, hub, "ng_children", nil, func(ng.HubRequest) ng.RequestAnswer { return ng.RequestAnswer{Children: &found} }))

	want := childrenView{Notice: childrenNotice, Ticket: "api-42", Left: 2, LeftOpen: 1, Children: []childView{
		{Ticket: "api-44", Title: "Serve tea", Open: true, Parent: "api-42", WaitsFor: []string{"api-43"}, MayWaitFor: []string{"api-7"}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ng_children gave %+v, want %+v", got, want)
	}
}
