package hub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// These tests pin what the hub relies on in the MCP Go SDK, on a stand-in hub; docs/adr/0012-mcp-go-sdk-for-the-hub.md says why.

const (
	sdkOrchestratorToken = "orchestrator-token"
	sdkWorkerToken       = "worker-token"
)

// sdkProtocols are the newest version with a handshake, which harnesses speak today, and the first with none.
func sdkProtocols() []string {
	return []string{"2025-11-25", "2026-07-28"}
}

func sdkHub() http.Handler {
	callers := map[string]string{sdkOrchestratorToken: "orchestrator", sdkWorkerToken: "worker"}
	tools := map[string][]string{"orchestrator": {"orchestrators_only"}, "worker": {"workers_only"}}
	verify := func(_ context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		caller, ok := callers[token]
		if !ok {
			return nil, auth.ErrInvalidToken
		}
		// Every tool handler sees the TokenInfo, so it names the caller and never holds the token.
		return &auth.TokenInfo{UserID: caller}, nil
	}
	serve := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		info := auth.TokenInfoFromContext(r.Context())
		// Only a handler mounted without the token check sees no TokenInfo, and the SDK refuses a nil server.
		if info == nil {
			return nil
		}
		return sdkServer(tools[info.UserID])
	}, &mcp.StreamableHTTPOptions{Stateless: true})
	// ng's tokens last until the agent is removed, so they carry no expiry.
	return auth.RequireBearerToken(verify, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})(serve)
}

func sdkServer(names []string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "ng-hub", Version: "test"}, nil)
	for _, name := range names {
		mcp.AddTool(server, &mcp.Tool{Name: name}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: name}}}, nil, nil
		})
	}
	return server
}

// TestLibraries_RefuseARequestWithoutAKnownToken proves the token is checked before any MCP is read.
func TestLibraries_RefuseARequestWithoutAKnownToken(t *testing.T) {
	hub := sdkServe(t, sdkHub())
	tests := []struct {
		name          string
		authorization string
		want          int
	}{
		{name: "no token", authorization: "", want: http.StatusUnauthorized},
		{name: "a wrong token", authorization: "Bearer wrong-token", want: http.StatusUnauthorized},
		{name: "a known token sent as a password", authorization: "Basic " + sdkWorkerToken, want: http.StatusUnauthorized},
		{name: "a known token", authorization: "Bearer " + sdkWorkerToken, want: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"` + sdkProtocols()[0] + `","capabilities":{},"clientInfo":{"name":"agent","version":"test"}}}`
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, hub.URL, strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			if tt.authorization != "" {
				req.Header.Set("Authorization", tt.authorization)
			}

			resp, err := hub.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			if err := resp.Body.Close(); err != nil {
				t.Fatal(err)
			}

			if resp.StatusCode != tt.want {
				t.Errorf("status = %d, want %d", resp.StatusCode, tt.want)
			}
		})
	}
}

// TestLibraries_GiveEachCallerItsOwnTools proves a tool of another role is neither listed nor callable.
func TestLibraries_GiveEachCallerItsOwnTools(t *testing.T) {
	hub := sdkServe(t, sdkHub())
	callers := []struct {
		name    string
		token   string
		listed  string
		refused string
	}{
		{name: "orchestrator", token: sdkOrchestratorToken, listed: "orchestrators_only", refused: "workers_only"},
		{name: "worker", token: sdkWorkerToken, listed: "workers_only", refused: "orchestrators_only"},
	}
	for _, protocol := range sdkProtocols() {
		for _, tt := range callers {
			t.Run(protocol+"/"+tt.name, func(t *testing.T) {
				session := sdkConnect(t, hub.URL, tt.token, protocol)

				listed, err := session.ListTools(t.Context(), nil)
				if err != nil {
					t.Fatal(err)
				}
				_, called := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tt.refused})

				var names []string
				for _, tool := range listed.Tools {
					names = append(names, tool.Name)
				}
				if !slices.Equal(names, []string{tt.listed}) {
					t.Errorf("listed %v, want only %s", names, tt.listed)
				}
				var refusal *jsonrpc.Error
				if !errors.As(called, &refusal) || refusal.Code != jsonrpc.CodeInvalidParams {
					t.Errorf("calling %s: %v, want it refused as an unknown tool", tt.refused, called)
				}
			})
		}
	}
}

// TestLibraries_AClientCarriesOnAfterTheHubIsReplaced proves a stateless hub keeps nothing a client needs back.
func TestLibraries_AClientCarriesOnAfterTheHubIsReplaced(t *testing.T) {
	for _, protocol := range sdkProtocols() {
		t.Run(protocol, func(t *testing.T) {
			var current atomic.Pointer[http.Handler]
			first := sdkHub()
			current.Store(&first)
			hub := sdkServe(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				(*current.Load()).ServeHTTP(w, r)
			}))
			session := sdkConnect(t, hub.URL, sdkWorkerToken, protocol)
			if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "workers_only"}); err != nil {
				t.Fatal(err)
			}

			hub.CloseClientConnections()
			second := sdkHub()
			current.Store(&second)
			_, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "workers_only"})

			if err != nil {
				t.Errorf("call after the hub was replaced: %v", err)
			}
		})
	}
}

// sdkServe drops open streams before closing, since a server that kept a session holds one open and Close would wait on it.
func sdkServe(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	hub := httptest.NewServer(handler)
	t.Cleanup(func() {
		hub.CloseClientConnections()
		hub.Close()
	})
	return hub
}

// sdkConnect opens an MCP session as an agent's harness does, sending its token on every request.
func sdkConnect(t *testing.T, url, token, protocol string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "test"}, nil)
	transport := &mcp.StreamableClientTransport{Endpoint: url, HTTPClient: &http.Client{Transport: sdkBearer{token: token, base: &http.Transport{DisableKeepAlives: true}}}}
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

// sdkBearer opens a new connection for each request: a pooled one the replaced hub dropped
// could be reused before the client notices, which the seconds of a real restart give it time to.
type sdkBearer struct {
	token string
	base  *http.Transport
}

func (b sdkBearer) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+b.token)
	resp, err := b.base.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("send with a bearer token: %w", err)
	}
	return resp, nil
}
