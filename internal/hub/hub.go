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
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/northgain/cli/internal/message"
	"github.com/northgain/cli/internal/ng"
	"github.com/northgain/cli/internal/request"
)

const (
	// mostRequestBytes is far above any call a tool takes, and keeps one request from filling the hub's memory.
	mostRequestBytes = 1 << 20
	// mostReading and mostWriting keep a client that stalls from holding a connection open. Writing counts from when the call was read, so it outlasts the longest call.
	mostReading  = 30 * time.Second
	mostWriting  = ng.MostHubCall + time.Minute
	mostStopping = 10 * time.Second
)

// What a TokenInfo holds of its caller beside its name.
const (
	roleKey = "role"
	hashKey = "token_hash"
)

var (
	// errNoAnswer is all a caller is told when the store cannot say whose a token is, since the middleware sends the text.
	errNoAnswer = errors.New("the hub could not check the token")
	// errNotAudited refuses a call before it runs, so no call goes unrecorded.
	errNotAudited = errors.New("the hub could not audit the call")
)

// Store is what the hub keeps of its callers: whose each token is, and the audit of every call.
type Store interface {
	AgentByToken(ctx context.Context, token ng.Secret) (ng.HubAgent, bool, error)
	Record(ctx context.Context, call ng.HubCall) (int64, error)
	RecordAnswer(ctx context.Context, id int64, output string) error
}

// Data is everything the hub keeps: its callers and their audit, the teams, the messages, and the requests.
type Data interface {
	Store
	message.Teams
	message.Mailbox
	request.Requests
}

// Hub serves the agents' tools. Make one with New.
type Hub struct {
	store    Store
	siblings message.Siblings
	send     message.Send
	answer   message.Answer
	inbox    message.Inbox
	ack      message.Ack
	ask      request.Ask
	version  string
	// logger is where the hub reports what it cannot tell a caller, and discards it when nil.
	logger *slog.Logger
	// now tells the time, and is time.Now when nil.
	now func() time.Time
	// stopping is closed once the hub is told to stop.
	stopping <-chan struct{}
}

// New makes a hub that serves every tool over data, and reports what it cannot tell a caller to log, or discards it when log is nil.
func New(data Data, version string, log *slog.Logger) Hub {
	return Hub{
		store:    data,
		siblings: message.Siblings{Teams: data},
		send:     message.Send{Teams: data, Mailbox: data},
		answer:   message.Answer{Teams: data, Mailbox: data},
		inbox:    message.Inbox{Mailbox: data},
		ack:      message.Ack{Mailbox: data},
		ask:      request.Ask{Workers: data, Requests: data, Waiting: &request.Waiting{}},
		version:  version,
		logger:   log,
	}
}

// Serve answers agents at address until ctx is done, then lets the calls in progress finish.
// It calls serving with the address it listens on, once it does.
func (h Hub) Serve(ctx context.Context, address string, serving func(address string)) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("serve the hub: %w", err)
	}
	serving(listener.Addr().String())
	return h.serve(ctx, listener, Hub.tools)
}

// serve returns only once every connection has ended, even one cut off after mostStopping, so the store outlives every call.
// It counts connections, not requests: net/http reports a new one before Serve can return, so none is counted while serve waits.
func (h Hub) serve(ctx context.Context, listener net.Listener, tools func(Hub) []tool) error {
	h.stopping = ctx.Done()
	var connections sync.WaitGroup
	server := &http.Server{
		Handler:      http.MaxBytesHandler(h.handler(tools(h)), mostRequestBytes),
		ReadTimeout:  mostReading,
		WriteTimeout: mostWriting,
		ErrorLog:     slog.NewLogLogger(h.log().Handler(), slog.LevelError),
		ConnState: func(_ net.Conn, state http.ConnState) {
			switch state {
			case http.StateNew:
				connections.Add(1)
			case http.StateClosed, http.StateHijacked:
				connections.Done()
			}
		},
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	select {
	case err := <-served:
		err = errors.Join(err, server.Close())
		connections.Wait()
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
	connections.Wait()
	if stopped != nil {
		return fmt.Errorf("stop the hub: %w", stopped)
	}
	return nil
}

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
	caller, found, err := h.store.AgentByToken(ctx, ng.NewSecret(token))
	if err != nil {
		// A caller that hung up mid-check is no fault of the store's.
		if ctx.Err() == nil {
			h.log().ErrorContext(ctx, "check a token", "error", err)
		}
		return nil, errNoAnswer
	}
	if !found {
		return nil, auth.ErrInvalidToken
	}
	// Every tool handler sees the TokenInfo, so it names the caller and never holds the token.
	return &auth.TokenInfo{UserID: caller.Target, Extra: map[string]any{roleKey: caller.Role, hashKey: caller.TokenHash}}, nil
}

func callerOf(info *auth.TokenInfo) (ng.HubAgent, bool) {
	if info == nil {
		return ng.HubAgent{}, false
	}
	role, hasRole := info.Extra[roleKey].(ng.HubRole)
	hash, hasHash := info.Extra[hashKey].(ng.TokenHash)
	return ng.HubAgent{Target: info.UserID, Role: role, TokenHash: hash}, hasRole && hasHash
}

func (h Hub) server(caller ng.HubAgent, tools []tool, schemas *mcp.SchemaCache) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "ng-hub", Version: h.version}, &mcp.ServerOptions{SchemaCache: schemas})
	for _, t := range tools {
		if slices.Contains(t.roles, caller.Role) {
			t.add(server, caller)
		}
	}
	server.AddReceivingMiddleware(h.audit(caller))
	return server
}

// audit records a call before it runs, so a call that acts is never reported as failed, then records the answer.
// It sees calls to tools the caller lacks too, so a refused call is audited.
func (h Hub) audit(caller ng.HubAgent) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			call, ok := req.(*mcp.CallToolRequest)
			if !ok {
				return next(ctx, method, req)
			}
			// A caller that hangs up mid-call is still audited.
			auditing := context.WithoutCancel(ctx)
			id, err := h.store.Record(auditing, ng.HubCall{At: h.clock(), Caller: caller.Target, Tool: call.Params.Name, Input: string(call.Params.Arguments)})
			if err != nil {
				h.log().ErrorContext(ctx, "audit a call", "caller", caller.Target, "tool", call.Params.Name, "error", err)
				return nil, errNotAudited
			}
			result, err := next(ctx, method, req)
			if answerErr := h.store.RecordAnswer(auditing, id, said(result, err)); answerErr != nil {
				h.log().ErrorContext(ctx, "audit an answer", "caller", caller.Target, "tool", call.Params.Name, "error", answerErr)
			}
			return result, err
		}
	}
}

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

func (h Hub) clock() time.Time {
	if h.now == nil {
		return time.Now()
	}
	return h.now()
}

func (h Hub) log() *slog.Logger {
	if h.logger == nil {
		return slog.New(slog.DiscardHandler)
	}
	return h.logger
}
