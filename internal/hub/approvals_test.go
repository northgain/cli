package hub

import (
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/northgain/cli/internal/ng"
)

func TestHub_ARequestThatWaitsForTheUserEndsItsCallAndItsAnswerComesAsAMessage(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	session := connect(t, hub.url, tokenOf(splitEpic), protocols()[0])
	arguments := map[string]any{"worker": worker}
	answered := make(chan *mcp.CallToolResult, 1)
	go func() {
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ng_request_stop", Arguments: arguments})
		if err != nil {
			t.Error(err)
		}
		answered <- result
	}()
	key := waitForRequest(t, hub.store)
	if _, found, err := hub.store.TakeRequest(t.Context(), key, true, calledAt()); err != nil || !found {
		t.Fatalf("TakeRequest = %t, %v", found, err)
	}
	if err := hub.store.ShowRequest(t.Context(), key, ng.ApprovalDetails{Running: true}.Encode(), calledAt()); err != nil {
		t.Fatal(err)
	}

	first := structured[requested](t, <-answered)
	if decided, err := hub.store.DecideRequest(t.Context(), key, false, calledAt()); err != nil || !decided {
		t.Fatalf("DecideRequest = %t, %v", decided, err)
	}
	again := structured[requested](t, call(t, session, "ng_request_stop", arguments))
	messages, _, err := hub.store.OpenMessages(t.Context(), splitEpic, calledAt())

	if first.Done || len(first.Problems) != 1 || first.Problems[0].Summary != ng.AwaitsUser(ng.HubRequest{}).Summary {
		t.Errorf("the call was told %+v, want that the user has to say yes first", first)
	}
	if again.Done || len(again.Problems) == 0 || again.Problems[0].Summary != ng.Declined().Problems[0].Summary {
		t.Errorf("the same call after the no was told %+v, want the no", again)
	}
	if err != nil || len(messages) != 1 || messages[0].From != ng.HubSender || !strings.Contains(messages[0].Text, "The user said no") {
		t.Errorf("it was sent %+v, %v; want one message of the no", messages, err)
	}
}
