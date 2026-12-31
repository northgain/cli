# 12. The MCP Go SDK for the hub

Date: 2026-12-30.
Status: accepted.

## Context

ADR 11 makes the hub a container on the agents' network that serves MCP, and the only thing agents talk to.
Each agent's harness is an MCP client that reaches the hub over HTTP, with its own random token.
The hub must refuse a caller without a known token, give each caller the tools of its role and no others, and keep answering connected agents when it restarts, as `ng update` restarts it.
`CODING_STANDARDS.md` puts the standard library first, requires an ADR for every third-party module, and forbids cgo, because the hub is a static Linux binary built from this source.

## Decision

`internal/hub` serves MCP with `github.com/modelcontextprotocol/go-sdk`, at v1.9.1.
Only `internal/hub` imports it.

The hub runs it stateless, keeping nothing between one request and the next, so a restart is invisible to the agents.
Decided 2026-12-30 by Nick, over sessions that each agent would have to notice were lost and open again.

The docs read were those of v1.9.1: its `README.md`, `CONTRIBUTING.md`, `docs/server.md` and `docs/protocol.md`, and the code of `mcp/streamable.go` and `auth/auth.go`.

ng relies on three things it does, and `internal/hub/libraries_test.go` pins each on a stand-in hub.
The second and third are pinned for a client on the newest protocol with a handshake, `2025-11-25`, which harnesses speak today, and on the first with none, `2026-07-28`:

- `auth.RequireBearerToken` answers 401 to a request with no bearer token, or one the hub's own check refuses.
  It reads only the `Authorization` header, so this holds for every protocol version.
  ng's tokens carry no expiry, since one lasts until its agent is removed, so the hub sets `AllowMissingExpiration`.
- `mcp.NewStreamableHTTPHandler` asks for a server on each request, with the request's context, so the hub builds one with only the tools of the caller's role.
  A tool another role has is neither listed nor callable.
- With `StreamableHTTPOptions.Stateless`, the handler keeps no session between requests, so a client that was connected carries on after the hub is replaced.
  With sessions, a `2025-11-25` client is cut off once the hub is replaced, and a `2026-07-28` client cannot connect at all.

## Why the standard library is not enough

The standard library has `net/http` and `encoding/json`, which carry MCP, but nothing of MCP itself.
MCP is JSON-RPC 2.0 over the streamable HTTP transport: the handshake, version negotiation across five protocol versions, server-sent event streams, the tool schemas clients read, and the errors each method returns.
Writing it from `net/http` is the hand-written server weighed below.

## Options weighed

- **A hand-written server on `net/http`.** No dependency, but ng would own JSON-RPC, the streamable transport, the handshake and its negotiation, JSON Schema for every tool, and keeping up with a spec that changes several times a year.
  Each harness's client is written against the spec as the SDKs read it, so every place ng read it differently would surface as a harness that cannot call the hub, with nothing but our own tests to catch it.
- **`github.com/mark3labs/mcp-go`.** A community SDK, pure Go, that came before the official one.
  It would do the job, but it is not the project's own, so it is not held to the spec as each version lands, and ng would gain nothing for the risk.
- **`github.com/modelcontextprotocol/go-sdk`.** Chosen.
  The official SDK, kept under the MCP project and run against the spec's conformance suite.
  It is pure Go, it has bearer-token middleware and a server per request in the box, and its `CONTRIBUTING.md` keeps breaking changes out of v1.
- **Sessions.** The hub could send an agent a message of its own between the agent's calls, over a stream the session holds open.
  But a restarted hub knows none of its sessions, and each harness must notice and open a new one, which some may do badly.
  The protocol version `2026-07-28` has no sessions at all, and this SDK accepts it only in stateless mode, so stateless is where the spec is going.

## Consequences

- It brings seven modules ng did not have: `github.com/google/jsonschema-go`, `github.com/segmentio/encoding`, `github.com/segmentio/asm`, `github.com/yosida95/uritemplate/v3`, `golang.org/x/oauth2` and `golang.org/x/time` in `go.mod`, and `github.com/golang-jwt/jwt/v5` in `go.sum` only.
  `go.sum` also names `github.com/google/go-cmp`, which only the SDK's tests use.
- The binary does not grow until the hub is wired into `cmd/ng`, since only tests import the module for now.
- It needs no cgo, and the static Linux build still passes with cgo off.
- A stateless hub cannot send an agent a request or a message of its own between the agent's calls.
  ng never needs to: it wakes an agent by typing one fixed line, as `docs/requirements.md` decides, and the agent then calls the hub.
- A call in flight, or sent the instant the hub goes down, fails as on any lost connection, and the agent's harness gets an error.
  Once the hub is back, the next call is answered.
- A token revoked when its agent is removed is refused at the next request, since nothing outlives one.
- Every tool handler sees the request's headers and its `auth.TokenInfo`, so `TokenInfo.UserID` names the agent and never holds its token, and the hub keeps both out of its audit and logs.
- The middleware sends the caller the text of whatever error the hub's check returns, so the check returns `auth.ErrInvalidToken` itself, never wrapped, for a token it refuses.
  When the store cannot say whose a token is, it returns one fixed sentence, which the middleware answers with 500, and the hub logs the cause.
  Changed 2026-12-31 (on #202): a 401 there would tell a harness its token is bad when it is not.
- The SDK marks stateless mode as still being defined by the spec.
  The test of a client that carries on after a restart fails if an upgrade changes what ng relies on.
- Building a server for each request costs a schema for each tool on each call.
  The SDK's `SchemaCache` shares them between servers, once the hub has real tools.
