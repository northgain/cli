package hub

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/northgain/cli/internal/ng"
)

// takeBack takes worker back from splitEpic, as the user's ng does in the hub's container.
func takeBack(t *testing.T, hub testHub) {
	t.Helper()
	moved, err := hub.store.HandWorker(t.Context(), ng.Handover{Worker: hubAgent(worker, ng.RoleWorker), From: splitEpic}, calledAt())
	if err != nil || !moved {
		t.Fatalf("HandWorker = %t, %v, want the worker taken back", moved, err)
	}
}

func hubAgent(target string, role ng.HubRole) ng.HubAgent {
	return ng.HubAgent{Target: target, Role: role, TokenHash: ng.HashToken(ng.NewSecret(tokenOf(target)))}
}

func TestHub_EveryToolRefusesAWorkerThatWasTakenBack(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	session := connect(t, hub.url, tokenOf(splitEpic), protocols()[0])
	theirs := connect(t, hub.url, tokenOf(worker), protocols()[0])
	asked := sent(t, call(t, theirs, "ng_ask", map[string]any{"to": splitEpic, "text": "Ready to merge?"}))

	takeBack(t, hub)

	for _, tool := range []string{"ng_message", "ng_ask"} {
		if got := refused(t, call(t, session, tool, map[string]any{"to": worker, "text": "Hello"})); got != ng.ErrNoSuchAgent.Error() {
			t.Errorf("%s was told %q, want %q", tool, got, ng.ErrNoSuchAgent)
		}
	}
	if got := refused(t, call(t, session, "ng_answer", map[string]any{"question": asked, "text": "Yes."})); got != ng.ErrNoOpenQuestion.Error() {
		t.Errorf("ng_answer was told %q, want %q", got, ng.ErrNoOpenQuestion)
	}
	if got := refused(t, call(t, theirs, "ng_message", map[string]any{"to": splitEpic, "text": "Hello"})); got != ng.ErrNoSuchAgent.Error() {
		t.Errorf("the worker's ng_message was told %q, want %q", got, ng.ErrNoSuchAgent)
	}
	for _, tool := range []string{"ng_request_stop", "ng_request_restart", "ng_logs", "ng_diff"} {
		got := structured[refusal](t, call(t, session, tool, map[string]any{"worker": worker}))
		if len(got.Problems) != 1 || got.Problems[0].Summary != ng.NotYourWorker(worker).Summary {
			t.Errorf("%s was told %+v, want that it has no such worker", tool, got)
		}
	}
}

// A start, whose name may be free, and a removal, which may be done already, are refused on the Mac by how the hub says they stand.
func TestHub_ARequestTheMacDecidesStandsAgainstAWorkerThatWasTakenBack(t *testing.T) {
	for tool, arguments := range map[string]map[string]any{
		"ng_request_remove": {"worker": worker}, "ng_request_start": {"worker": worker, "repos": []string{}, "instruction": "Fix it."},
	} {
		t.Run(tool, func(t *testing.T) {
			hub := newTestHub(t, Hub.tools)
			takeBack(t, hub)

			got := structured[refusal](t, reading(t, hub, tool, arguments, func(request ng.HubRequest) ng.RequestAnswer {
				standing, found, err := hub.store.BeginRequest(t.Context(), request.Key, ng.WorkerRun{Running: true}, calledAt())
				if err != nil || !found {
					t.Fatalf("BeginRequest = %t, %v", found, err)
				}
				refusal := standing.Refused(request, ng.Agent{Target: worker, HubToken: hubAgent(worker, ng.RoleWorker).TokenHash}, true)
				if refusal == nil {
					return ng.RequestAnswer{Said: "It was carried out."}
				}
				return ng.RequestAnswer{Problems: []ng.Diagnostic{*refusal}}
			}))

			if len(got.Problems) != 1 || got.Problems[0].Severity != ng.SeverityError {
				t.Errorf("%s was told %+v, want it refused", tool, got)
			}
		})
	}
}

func TestHub_ARequestUnderWayIsRefusedOnceItsWorkerIsTakenBack(t *testing.T) {
	for _, tool := range []string{"ng_request_stop", "ng_request_remove", "ng_logs", "ng_diff"} {
		t.Run(tool, func(t *testing.T) {
			hub := newTestHub(t, Hub.tools)
			session := connect(t, hub.url, tokenOf(splitEpic), protocols()[0])
			answered := make(chan *mcp.CallToolResult, 1)
			go func() {
				result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: map[string]any{"worker": worker}})
				if err != nil {
					t.Error(err)
				}
				answered <- result
			}()
			key := waitForRequest(t, hub.store)
			if _, _, err := hub.store.TakeRequest(t.Context(), key, calledAt()); err != nil {
				t.Fatal(err)
			}

			takeBack(t, hub)
			kept, err := hub.store.AnswerRequest(t.Context(), key, ng.RequestAnswer{Said: "What the worker wrote."}.Encode(), calledAt())

			if got := structured[refusal](t, <-answered); len(got.Problems) != 1 || got.Problems[0].Summary != ng.NotYourWorker(worker).Summary {
				t.Errorf("%s was told %+v, want that it has no such worker", tool, got)
			}
			if err != nil || kept {
				t.Errorf("AnswerRequest = %t, %v, want what was read dropped", kept, err)
			}
		})
	}
}
