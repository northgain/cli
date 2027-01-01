package hub

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/store"
)

// waitForRequest is the one open request of the store, once there is one.
func waitForRequest(t *testing.T, agents *store.Store) string {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	var key string
	err := agents.WatchWork(ctx, time.Millisecond, func(work ng.HubWork) error {
		if len(work.Requests) > 0 {
			key = work.Requests[0]
			stop()
		}
		return nil
	})
	if key == "" {
		t.Fatalf("no request came: %v", err)
	}
	return key
}

func TestHub_AnOrchestratorsRequestIsKeptWithItsTokenAndAnsweredOnce(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	session := connect(t, hub.url, tokenOf(splitEpic), protocols()[0])
	answered := make(chan *mcp.CallToolResult, 1)
	go func() {
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ng_request_start", Arguments: map[string]any{"worker": "303", "repos": []string{}, "instruction": "Fix it.", "user_agreed": true}})
		if err != nil {
			t.Error(err)
		}
		answered <- result
	}()
	key := waitForRequest(t, hub.store)

	kept, found, err := hub.store.TakeRequest(t.Context(), key, calledAt())
	if err != nil || !found {
		t.Fatalf("TakeRequest = %t, %v, want it taken", found, err)
	}
	warning := ng.Diagnostic{Severity: ng.SeverityWarning, Reason: ng.ReasonUnusable, Summary: "A warning", Fix: "ng setup"}
	answer := ng.RequestAnswer{Said: "Started worker 303.", Problems: []ng.Diagnostic{warning}}
	if _, err := hub.store.AnswerRequest(t.Context(), key, answer.Encode(), calledAt()); err != nil {
		t.Fatal(err)
	}

	got := structured[requested](t, <-answered)
	if !got.Done || got.Said != answer.Said || !slices.Equal(got.Problems, []problem{{Severity: ng.SeverityWarning, Summary: "A warning", Fix: "ng setup"}}) {
		t.Errorf("the tool answered %+v, want what ng run said", got)
	}
	if kept.Orchestrator != splitEpic || kept.OrchestratorToken != ng.HashToken(ng.NewSecret(tokenOf(splitEpic))) || kept.Details != `{"repos":[],"instruction":"Fix it."}` || !kept.UserAgreed {
		t.Errorf("it kept %+v, want who asked, by its token, its choices and that the user agreed", kept)
	}
}

func TestHub_RefusesARequestForAnothersWorkerWithItsFix(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	session := connect(t, hub.url, tokenOf(splitEpic), protocols()[0])
	for _, tool := range []string{"ng_request_stop", "ng_request_restart"} {
		got := structured[requested](t, call(t, session, tool, map[string]any{"worker": otherWorker}))

		if got.Done || len(got.Problems) != 1 || got.Problems[0].Fix == "" {
			t.Errorf("%s of another's worker = %+v, want it refused with a fix", tool, got)
		}
	}
}

func TestHub_StoppingEndsACallThatWaitsForAnAnswerAndKeepsItsRequest(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	session := connect(t, hub.url, tokenOf(splitEpic), protocols()[0])
	answered := make(chan *mcp.CallToolResult, 1)
	go func() {
		result, err := session.CallTool(context.WithoutCancel(t.Context()), &mcp.CallToolParams{Name: "ng_request_restart", Arguments: map[string]any{"worker": worker}})
		if err != nil {
			t.Error(err)
		}
		answered <- result
	}()
	key := waitForRequest(t, hub.store)

	if err := hub.stop(); err != nil {
		t.Errorf("serve: %v", err)
	}

	if said := refused(t, <-answered); !strings.Contains(said, ng.ErrStillAsked.Error()) {
		t.Errorf("the waiting call was told %q, want %q", said, ng.ErrStillAsked)
	}
	if kept, _, err := hub.store.Request(t.Context(), key); err != nil || kept.State != ng.RequestWaiting {
		t.Errorf("the request is %q, %v, want it waiting still", kept.State, err)
	}
}
