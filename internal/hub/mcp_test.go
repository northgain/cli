package hub

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// These tests pin what the hub relies on in the MCP Go SDK, as docs/adr/0012-mcp-go-sdk-for-the-hub.md says.

const (
	orchestratorToken = "orchestrator-token"
	workerToken       = "worker-token"
)

// tools names the tools the caller of each known token is given.
func tools() map[string][]string {
	return map[string][]string{
		orchestratorToken: {"orchestrators_only"},
		workerToken:       {"workers_only"},
	}
}

// newHub serves MCP to known tokens only, giving each caller its own tools and keeping nothing between requests.
func newHub() http.Handler {
	given := tools()
	verify := func(_ context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		if _, ok := given[token]; !ok {
			return nil, auth.ErrInvalidToken
		}
		return &auth.TokenInfo{UserID: token}, nil
	}
	serve := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		return serverWith(given[auth.TokenInfoFromContext(r.Context()).UserID])
	}, &mcp.StreamableHTTPOptions{Stateless: true})
	// ng's tokens last until the agent is removed, so they carry no expiry.
	return auth.RequireBearerToken(verify, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})(serve)
}

func serverWith(tools []string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "ng-hub", Version: "test"}, nil)
	for _, name := range tools {
		mcp.AddTool(server, &mcp.Tool{Name: name}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: name}}}, nil, nil
		})
	}
	return server
}

func TestHub_RefusesARequestWithoutAKnownToken(t *testing.T) {
	hub := httptest.NewServer(newHub())
	t.Cleanup(hub.Close)
	tests := []struct {
		name          string
		authorization string
		want          int
	}{
		{name: "no token", authorization: "", want: http.StatusUnauthorized},
		{name: "a wrong token", authorization: "Bearer wrong-token", want: http.StatusUnauthorized},
		{name: "a known token sent as a password", authorization: "Basic " + workerToken, want: http.StatusUnauthorized},
		{name: "a known token", authorization: "Bearer " + workerToken, want: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"agent","version":"test"}}}`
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

func TestHub_GivesEachCallerItsOwnTools(t *testing.T) {
	hub := httptest.NewServer(newHub())
	t.Cleanup(hub.Close)
	tests := []struct {
		name    string
		token   string
		listed  string
		refused string
	}{
		{name: "orchestrator", token: orchestratorToken, listed: "orchestrators_only", refused: "workers_only"},
		{name: "worker", token: workerToken, listed: "workers_only", refused: "orchestrators_only"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session := connect(t, hub.URL, tt.token)

			listed, err := session.ListTools(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			_, refusal := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tt.refused})

			if len(listed.Tools) != 1 || listed.Tools[0].Name != tt.listed {
				t.Errorf("listed %v, want only %s", toolNames(listed.Tools), tt.listed)
			}
			if refusal == nil {
				t.Errorf("calling %s succeeded, want it refused", tt.refused)
			}
		})
	}
}

func TestHub_AClientCarriesOnAfterTheHubIsReplaced(t *testing.T) {
	first := httptest.NewServer(newHub())
	session := connect(t, first.URL, workerToken)
	if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "workers_only"}); err != nil {
		t.Fatal(err)
	}
	first.CloseClientConnections()
	first.Close()
	serveAt(t, first.Listener.Addr().String(), newHub())

	_, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "workers_only"})

	if err != nil {
		t.Errorf("call after the hub was replaced: %v", err)
	}
}

// serveAt serves handler at addr, where a hub served before, until the test ends.
func serveAt(t *testing.T, addr string, handler http.Handler) {
	t.Helper()
	var config net.ListenConfig
	listener, err := config.Listen(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(handler)
	if err := server.Listener.Close(); err != nil {
		t.Fatal(err)
	}
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
}

// connect opens an MCP session to url as the caller of token, closed when the test ends.
func connect(t *testing.T, url, token string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "test"}, nil)
	transport := &mcp.StreamableClientTransport{Endpoint: url, HTTPClient: &http.Client{Transport: bearer(token)}}
	session, err := client.Connect(t.Context(), transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := session.Close(); err != nil {
			t.Error(err)
		}
	})
	return session
}

// bearer sends each request with its token, as an agent's harness does.
type bearer string

func (b bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+string(b))
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("send with a bearer token: %w", err)
	}
	return resp, nil
}

func toolNames(tools []*mcp.Tool) []string {
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return names
}
