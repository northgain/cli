// Package hub serves MCP to agents over HTTP. It knows each caller only from its token, and gives it only its role's tools.
package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/northgain/cli/internal/message"
	"github.com/northgain/cli/internal/ng"
)

const (
	// mostRequestBytes is the largest request body the hub reads, far above any call a tool takes.
	mostRequestBytes = 1 << 20
	// mostReading and mostWriting bound one request, so a client that stalls cannot hold a connection open.
	mostReading = 30 * time.Second
	mostWriting = 30 * time.Second
	// mostStopping is how long calls in progress have to finish once the hub is told to stop.
	mostStopping = 10 * time.Second
)

// roleKey holds the caller's role in what the token check hands each request.
const roleKey = "role"

var (
	// errNoAnswer is all a caller is told when the store cannot say whose a token is, since the middleware sends the text.
	errNoAnswer = errors.New("the hub could not check the token")
	// errNotAudited replaces the answer to a call the hub could not audit, so no call goes unrecorded.
	errNotAudited = errors.New("the hub could not audit the call")
)

// Store is what the hub keeps of its callers: whose each token is, and the audit of every call.
type Store interface {
	AgentByToken(ctx context.Context, token ng.Secret) (ng.HubAgent, bool, error)
	Record(ctx context.Context, call ng.HubCall) error
}

// Hub serves the agents' tools. Log is where it reports what it cannot tell a caller, and discards it when nil.
type Hub struct {
	Store    Store
	Siblings message.Siblings
	Now      func() time.Time
	Version  string
	Log      *slog.Logger
}

// Serve answers agents at address until ctx is done, then lets the calls in progress finish.
// It calls serving with the address it listens on, once it does.
func (h Hub) Serve(ctx context.Context, address string, serving func(address string)) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("serve the hub: %w", err)
	}
	serving(listener.Addr().String())
	return h.serve(ctx, listener, h.tools())
}

func (h Hub) serve(ctx context.Context, listener net.Listener, tools []tool) error {
	server := &http.Server{
		Handler:      http.MaxBytesHandler(h.handler(tools), mostRequestBytes),
		ReadTimeout:  mostReading,
		WriteTimeout: mostWriting,
		ErrorLog:     slog.NewLogLogger(h.log().Handler(), slog.LevelError),
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	select {
	case err := <-served:
		return fmt.Errorf("serve the hub: %w", err)
	case <-ctx.Done():
	}
	stopping, cancel := context.WithTimeout(context.WithoutCancel(ctx), mostStopping)
	defer cancel()
	stopped := server.Shutdown(stopping)
	if stopped != nil {
		stopped = errors.Join(stopped, server.Close())
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		stopped = errors.Join(stopped, err)
	}
	if stopped != nil {
		return fmt.Errorf("stop the hub: %w", stopped)
	}
	return nil
}

// handler checks the token, then serves MCP with a server holding only the caller's tools, keeping nothing between requests.
func (h Hub) handler(tools []tool) http.Handler {
	schemas := mcp.NewSchemaCache()
	serve := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		caller, ok := callerOf(auth.TokenInfoFromContext(r.Context()))
		// The SDK answers a nil server with an error; only a request that skipped the token check gets one.
		if !ok {
			return nil
		}
		return h.server(caller, tools, schemas)
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	// ng's tokens last until the agent is removed, so they carry no expiry.
	return auth.RequireBearerToken(h.verify, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})(serve)
}

// verify returns auth.ErrInvalidToken itself, never wrapped, for a token it refuses, as the middleware answers only that with 401.
func (h Hub) verify(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
	caller, found, err := h.Store.AgentByToken(ctx, ng.NewSecret(token))
	if err != nil {
		h.log().ErrorContext(ctx, "check a token", "error", err)
		return nil, errNoAnswer
	}
	if !found {
		return nil, auth.ErrInvalidToken
	}
	// Every tool handler sees the TokenInfo, so it names the caller and never holds the token.
	return &auth.TokenInfo{UserID: caller.Target, Extra: map[string]any{roleKey: caller.Role}}, nil
}

func callerOf(info *auth.TokenInfo) (ng.HubAgent, bool) {
	if info == nil {
		return ng.HubAgent{}, false
	}
	role, ok := info.Extra[roleKey].(ng.HubRole)
	return ng.HubAgent{Target: info.UserID, Role: role}, ok
}

// server is an MCP server for one request, with the tools of the caller's role and every call audited.
func (h Hub) server(caller ng.HubAgent, tools []tool, schemas *mcp.SchemaCache) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "ng-hub", Version: h.Version}, &mcp.ServerOptions{SchemaCache: schemas})
	for _, t := range tools {
		if slices.Contains(t.roles, caller.Role) {
			t.add(server, caller)
		}
	}
	server.AddReceivingMiddleware(h.audit(caller))
	return server
}

// audit records each tool call, refused ones too, and fails a call it could not record.
func (h Hub) audit(caller ng.HubAgent) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			call, ok := req.(*mcp.CallToolRequest)
			if !ok {
				return next(ctx, method, req)
			}
			result, err := next(ctx, method, req)
			record := ng.HubCall{At: h.now(), Caller: caller.Target, Tool: call.Params.Name, Input: string(call.Params.Arguments), Output: said(result, err)}
			// A caller that hangs up mid-call is still audited.
			if recordErr := h.Store.Record(context.WithoutCancel(ctx), record); recordErr != nil {
				h.log().ErrorContext(ctx, "audit a call", "caller", caller.Target, "tool", call.Params.Name, "error", recordErr)
				return nil, errNotAudited
			}
			return result, err
		}
	}
}

// said is what the hub answered a call, as the audit keeps it.
func said(result mcp.Result, err error) string {
	if err != nil {
		return err.Error()
	}
	text, err := json.Marshal(result)
	if err != nil {
		return fmt.Sprintf("the answer could not be read: %v", err)
	}
	return string(text)
}

func (h Hub) now() time.Time {
	if h.Now == nil {
		return time.Now()
	}
	return h.Now()
}

func (h Hub) log() *slog.Logger {
	if h.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return h.Log
}
