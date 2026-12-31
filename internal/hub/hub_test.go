package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/northgain/cli/internal/message"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/store"
)

// These tests also pin what the hub relies on in the MCP Go SDK; docs/adr/0012-mcp-go-sdk-for-the-hub.md says why.

// Two orchestrators, each with workers, so a test can see that nothing crosses between them.
const (
	splitEpic   = "split-epic"
	otherEpic   = "other-epic"
	worker      = "301"
	sibling     = "302"
	otherWorker = "401"
)

// protocols are the newest MCP version with a handshake, which harnesses speak today, and the first with none.
func protocols() []string {
	return []string{"2025-11-25", "2026-07-28"}
}

func tokenOf(target string) string {
	return target + "-token-0c2a9b8e7d6c5b4a39286f1d"
}

func calledAt() time.Time {
	return time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
}

func newHub(agents *store.Store) Hub {
	return Hub{
		Store:    agents,
		Siblings: message.Siblings{Teams: agents},
		Send:     message.Send{Teams: agents, Mailbox: agents},
		Answer:   message.Answer{Teams: agents, Mailbox: agents},
		Inbox:    message.Inbox{Mailbox: agents},
		Ack:      message.Ack{Mailbox: agents},
		Version:  "test",
		now:      calledAt,
	}
}

// testHub is a hub serving on a real port, over a real store holding every agent of the tests.
type testHub struct {
	url   string
	store *store.Store
	// stop tells the hub to stop and returns what Serve returned.
	stop func() error
}

func newTestHub(t *testing.T, tools func(Hub) []tool) testHub {
	t.Helper()
	return newTestHubOn(t, openStore(t), tools)
}

func newTestHubOn(t *testing.T, agents *store.Store, tools func(Hub) []tool) testHub {
	t.Helper()
	h := newHub(agents)
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	served := make(chan error, 1)
	go func() { served <- h.serve(ctx, listener, tools(h)) }()
	stop := sync.OnceValue(func() error {
		cancel()
		return <-served
	})
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("serve: %v", err)
		}
	})
	return testHub{url: "http://" + listener.Addr().String(), store: agents, stop: stop}
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	return openStoreAt(t, filepath.Join(t.TempDir(), "hub.db"))
}

// openStoreAt opens a store at path holding every agent of the tests, and closes it when the test ends, if it is still open.
func openStoreAt(t *testing.T, path string) *store.Store {
	t.Helper()
	agents, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := agents.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, a := range []ng.HubAgent{
		{Target: splitEpic, Role: ng.RoleOrchestrator},
		{Target: otherEpic, Role: ng.RoleOrchestrator},
		{Target: worker, Role: ng.RoleWorker},
		{Target: sibling, Role: ng.RoleWorker},
		{Target: otherWorker, Role: ng.RoleWorker},
	} {
		if err := agents.PutAgent(t.Context(), a, ng.NewSecret(tokenOf(a.Target))); err != nil {
			t.Fatal(err)
		}
	}
	for worker, orchestrator := range map[string]string{worker: splitEpic, sibling: splitEpic, otherWorker: otherEpic} {
		if err := agents.SetOrchestrator(t.Context(), worker, orchestrator); err != nil {
			t.Fatal(err)
		}
	}
	return agents
}

func TestHub_RefusesARequestWithoutAKnownToken(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	if err := hub.store.RemoveAgent(t.Context(), sibling); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name          string
		authorization string
		want          int
	}{
		{name: "no token", authorization: "", want: http.StatusUnauthorized},
		{name: "an unknown token", authorization: "Bearer " + tokenOf("nobody"), want: http.StatusUnauthorized},
		{name: "a revoked token", authorization: "Bearer " + tokenOf(sibling), want: http.StatusUnauthorized},
		{name: "a known token sent as a password", authorization: "Basic " + tokenOf(worker), want: http.StatusUnauthorized},
		{name: "a known token", authorization: "Bearer " + tokenOf(worker), want: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status := post(t, hub.url, tt.authorization, initialize())

			if status != tt.want {
				t.Errorf("status = %d, want %d", status, tt.want)
			}
		})
	}
}

func TestHub_GivesAWorkerNoOrchestratorTool(t *testing.T) {
	hub := newTestHub(t, func(h Hub) []tool { return append(h.tools(), orchestratorsOnly(nil)) })
	callers := []struct {
		name   string
		caller string
		want   []string
	}{
		{name: "a worker", caller: worker, want: messaging()},
		{name: "an orchestrator", caller: splitEpic, want: append(messaging(), "orchestrators_only")},
	}
	for _, protocol := range protocols() {
		for _, tt := range callers {
			t.Run(protocol+"/"+tt.name, func(t *testing.T) {
				session := connect(t, hub.url, tokenOf(tt.caller), protocol)

				listed, err := session.ListTools(t.Context(), nil)
				if err != nil {
					t.Fatal(err)
				}
				_, called := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "orchestrators_only"})

				var names []string
				for _, tool := range listed.Tools {
					names = append(names, tool.Name)
				}
				slices.Sort(names)
				if !slices.Equal(names, tt.want) {
					t.Errorf("listed %v, want %v", names, tt.want)
				}
				var refusal *jsonrpc.Error
				refused := errors.As(called, &refusal) && refusal.Code == jsonrpc.CodeInvalidParams
				if mayCall := slices.Contains(tt.want, "orchestrators_only"); refused == mayCall {
					t.Errorf("calling orchestrators_only: %v, want it refused as an unknown tool: %t", called, !mayCall)
				}
			})
		}
	}
}

func TestHub_SiblingsNamesOnlyTheCallersOwnTeam(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	tests := []struct {
		name   string
		caller string
		want   siblings
	}{
		{name: "a worker", caller: worker, want: siblings{Orchestrator: splitEpic, Workers: []string{sibling}}},
		{name: "an orchestrator", caller: splitEpic, want: siblings{Workers: []string{worker, sibling}}},
		{name: "a worker of the other orchestrator", caller: otherWorker, want: siblings{Orchestrator: otherEpic, Workers: []string{}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session := connect(t, hub.url, tokenOf(tt.caller), protocols()[0])

			result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ng_siblings"})
			if err != nil {
				t.Fatal(err)
			}

			got := siblingsIn(t, result)
			if got.Orchestrator != tt.want.Orchestrator || !slices.Equal(got.Workers, tt.want.Workers) {
				t.Errorf("ng_siblings = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestHub_ANameInACallNeverChangesWhoIsCalling(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	session := connect(t, hub.url, tokenOf(worker), protocols()[0])

	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ng_siblings", Arguments: map[string]any{"target": otherWorker, "caller": otherEpic}})
	if err != nil {
		t.Fatal(err)
	}

	answer, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(answer), otherEpic) || (!result.IsError && !strings.Contains(string(answer), splitEpic)) {
		t.Errorf("ng_siblings naming %s answered %s, want the caller's own team or a refusal", otherWorker, answer)
	}
}

func TestHub_AuditsEachCallOnceWithItsAnswerAndNoToken(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	session := connect(t, hub.url, tokenOf(worker), protocols()[0])

	if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ng_siblings"}); err != nil {
		t.Fatal(err)
	}

	calls := audited(t, hub.store)
	if len(calls) != 1 {
		t.Fatalf("audit holds %d calls, want 1: %+v", len(calls), calls)
	}
	call := calls[0]
	if call.Caller != worker || call.Tool != "ng_siblings" || !call.At.Equal(calledAt()) || !strings.Contains(call.Output, sibling) {
		t.Errorf("audited %+v, want %s calling ng_siblings at %s, with its answer", call, worker, calledAt())
	}
	if row := fmt.Sprint(call); strings.Contains(row, tokenOf(worker)) {
		t.Errorf("audit row holds the caller's token: %s", row)
	}
}

func TestHub_AuditsARefusedCall(t *testing.T) {
	hub := newTestHub(t, func(h Hub) []tool { return append(h.tools(), orchestratorsOnly(nil)) })
	session := connect(t, hub.url, tokenOf(worker), protocols()[0])

	_, called := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "orchestrators_only"})

	calls := audited(t, hub.store)
	if called == nil || len(calls) != 1 || calls[0].Tool != "orchestrators_only" || calls[0].Output == "" {
		t.Errorf("call: %v, audit %+v; want one refused call audited with why", called, calls)
	}
}

func TestHub_RefusesARequestBodyOverTheLimit(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	tests := []struct {
		name   string
		padded int
		want   int
	}{
		{name: "at the limit", padded: mostRequestBytes, want: http.StatusOK},
		{name: "over the limit", padded: mostRequestBytes + 1, want: http.StatusRequestEntityTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := initialize()
			body = body[:len(body)-1] + `,"pad":"` + strings.Repeat("x", tt.padded-len(body)-len(`,"pad":""`)) + `"}`

			status := post(t, hub.url, "Bearer "+tokenOf(worker), body)

			if status != tt.want {
				t.Errorf("a body of %d bytes: status = %d, want %d", len(body), status, tt.want)
			}
		})
	}
}

func TestHub_StoppingLetsACallInProgressFinish(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	hub := newTestHub(t, func(Hub) []tool { return []tool{waiting(entered, release)} })
	session := connect(t, hub.url, tokenOf(worker), protocols()[0])
	answered := make(chan error, 1)
	go func() {
		_, err := session.CallTool(context.WithoutCancel(t.Context()), &mcp.CallToolParams{Name: "waits"})
		answered <- err
	}()
	<-entered

	stopped := make(chan error, 1)
	go func() { stopped <- hub.stop() }()
	waitUntilRefused(t, strings.TrimPrefix(hub.url, "http://"))
	close(release)

	if err := <-answered; err != nil {
		t.Errorf("the call in progress: %v", err)
	}
	if err := <-stopped; err != nil {
		t.Errorf("serve: %v", err)
	}
}

// TestHub_AClientCarriesOnAfterTheHubIsReplaced proves a stateless hub keeps nothing a client needs back.
func TestHub_AClientCarriesOnAfterTheHubIsReplaced(t *testing.T) {
	agents := openStore(t)
	for _, protocol := range protocols() {
		t.Run(protocol, func(t *testing.T) {
			var current atomic.Pointer[http.Handler]
			first := newHub(agents).handler(newHub(agents).tools())
			current.Store(&first)
			hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				(*current.Load()).ServeHTTP(w, r)
			}))
			t.Cleanup(hub.Close)
			session := connect(t, hub.URL, tokenOf(worker), protocol)
			if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ng_siblings"}); err != nil {
				t.Fatal(err)
			}

			hub.CloseClientConnections()
			second := newHub(agents).handler(newHub(agents).tools())
			current.Store(&second)
			_, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ng_siblings"})

			if err != nil {
				t.Errorf("call after the hub was replaced: %v", err)
			}
		})
	}
}

func TestHub_SaysItCouldNotCheckATokenWhenTheStoreFails(t *testing.T) {
	hub := newTestHub(t, Hub.tools)
	if err := hub.store.Close(); err != nil {
		t.Fatal(err)
	}

	status := post(t, hub.url, "Bearer "+tokenOf(worker), initialize())

	if status != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", status, http.StatusInternalServerError)
	}
}

// unaudited is the store with an audit that fails.
type unaudited struct {
	*store.Store
}

func (unaudited) Record(context.Context, ng.HubCall) (int64, error) {
	return 0, errors.New("disk I/O error")
}

func TestHub_RefusesACallItCouldNotAuditBeforeItRuns(t *testing.T) {
	agents := openStore(t)
	h := newHub(agents)
	h.Store = unaudited{agents}
	var ran atomic.Bool
	server := httptest.NewServer(h.handler([]tool{orchestratorsOnly(&ran)}))
	t.Cleanup(server.Close)
	session := connect(t, server.URL, tokenOf(splitEpic), protocols()[0])

	_, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "orchestrators_only"})

	if err == nil || !strings.Contains(err.Error(), errNotAudited.Error()) || ran.Load() {
		t.Errorf("CallTool error = %v, tool ran: %t; want it refused with %q before it ran", err, ran.Load(), errNotAudited)
	}
}

func TestServe_SaysWhereItListensThenStopsWhenTold(t *testing.T) {
	h := newHub(openStore(t))
	ctx, stop := context.WithCancel(t.Context())
	listening := make(chan string, 1)
	served := make(chan error, 1)

	go func() { served <- h.Serve(ctx, "127.0.0.1:0", func(address string) { listening <- address }) }()
	address := <-listening
	status := post(t, "http://"+address, "Bearer "+tokenOf(worker), initialize())
	stop()

	if status != http.StatusOK {
		t.Errorf("status = %d, want %d", status, http.StatusOK)
	}
	if err := <-served; err != nil {
		t.Errorf("Serve: %v", err)
	}
}

func TestServe_FailsOnAnAddressItCannotListenOn(t *testing.T) {
	h := Hub{now: calledAt}

	err := h.Serve(t.Context(), "127.0.0.1:not-a-port", func(string) { t.Error("said it listens") })

	if err == nil {
		t.Error("Serve succeeded, want it to fail")
	}
}

// orchestratorsOnly stands in for a tool only an orchestrator has, which this slice does not ship. It marks ran when called.
func orchestratorsOnly(ran *atomic.Bool) tool {
	return tool{roles: []ng.HubRole{ng.RoleOrchestrator}, add: func(server *mcp.Server, _ ng.HubAgent) {
		mcp.AddTool(server, &mcp.Tool{Name: "orchestrators_only"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			if ran != nil {
				ran.Store(true)
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "done"}}}, nil, nil
		})
	}}
}

// waiting is a tool that says it was called, then answers only once released.
func waiting(entered chan<- struct{}, release <-chan struct{}) tool {
	return tool{roles: []ng.HubRole{ng.RoleWorker}, add: func(server *mcp.Server, _ ng.HubAgent) {
		mcp.AddTool(server, &mcp.Tool{Name: "waits"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			close(entered)
			<-release
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "done"}}}, nil, nil
		})
	}}
}

// waitUntilRefused returns once the hub has closed its port, which it does first as it stops.
func waitUntilRefused(t *testing.T, address string) {
	t.Helper()
	for {
		conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
		if err != nil {
			return
		}
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func audited(t *testing.T, agents *store.Store) []ng.AuditedCall {
	t.Helper()
	calls, err := agents.Calls(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return calls
}

func siblingsIn(t *testing.T, result *mcp.CallToolResult) siblings {
	t.Helper()
	if result.IsError {
		t.Fatalf("ng_siblings failed: %+v", result.Content)
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var got siblings
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func initialize() string {
	return `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"` + protocols()[0] + `","capabilities":{},"clientInfo":{"name":"agent","version":"test"}}}`
}

func post(t *testing.T, url, authorization, body string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	resp, err := (&http.Client{Timeout: time.Minute}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode
}

// connect opens an MCP session as an agent's harness does, sending its token on every request.
func connect(t *testing.T, url, token, protocol string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "test"}, nil)
	transport := &mcp.StreamableClientTransport{Endpoint: url, HTTPClient: &http.Client{Transport: bearer{token: token, base: &http.Transport{DisableKeepAlives: true}}}}
	session, err := client.Connect(t.Context(), transport, &mcp.ClientSessionOptions{ProtocolVersion: protocol})
	if err != nil {
		t.Fatal(err)
	}
	if got := session.InitializeResult().ProtocolVersion; got != protocol {
		t.Fatalf("negotiated protocol %s, want %s", got, protocol)
	}
	t.Cleanup(func() {
		if err := session.Close(); err != nil {
			t.Error(err)
		}
	})
	return session
}

// bearer opens a new connection for each request: a pooled one a replaced hub dropped
// could be reused before the client notices, which the seconds of a real restart give it time to.
type bearer struct {
	token string
	base  *http.Transport
}

func (b bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+b.token)
	resp, err := b.base.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("send with a bearer token: %w", err)
	}
	return resp, nil
}

func TestVerify_LogsAStoreFailureButNotACallerThatHungUp(t *testing.T) {
	tests := []struct {
		name    string
		hungUp  bool
		wantLog bool
	}{
		{name: "a store failure", wantLog: true},
		{name: "a caller that hung up", hungUp: true, wantLog: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agents := openStore(t)
			if err := agents.Close(); err != nil {
				t.Fatal(err)
			}
			var logged strings.Builder
			h := newHub(agents)
			h.Log = slog.New(slog.NewTextHandler(&logged, nil))
			ctx, cancel := context.WithCancel(t.Context())
			if tt.hungUp {
				cancel()
			}
			defer cancel()

			_, err := h.verify(ctx, tokenOf(worker), nil)

			if !errors.Is(err, errNoAnswer) || (logged.Len() > 0) != tt.wantLog {
				t.Errorf("verify error = %v, logged %q; want %v, logged: %t", err, logged.String(), errNoAnswer, tt.wantLog)
			}
		})
	}
}

// messaging is the tools every agent has, in order.
func messaging() []string {
	return []string{"ng_ack", "ng_answer", "ng_ask", "ng_inbox", "ng_message", "ng_siblings"}
}
