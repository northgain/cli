# ng architecture

Draft, being grilled.
This document defines how the `ng` binary is built: its layers, what each layer owns, and the patterns every package follows.
What ng does is in `docs/project.md` and `docs/requirements.md`.
Code-level rules that apply everywhere will live in `CODING_STANDARDS.md`.

## The stack

Decided 2026-12-15.
Each layer may import the layers below it, never above.

| # | Layer | Owns | Never |
| --- | --- | --- | --- |
| 5 | `cmd/ng` | Wiring: build adapters, hand them to commands | Logic |
| 4 | Commands | Flags, calling one use case, rendering text or `--json`, exit codes | Docker, GitHub, files, decisions |
| 3 | Use cases | One verb each (`start`, `stop`, `setup`): the order of steps and when to stop | Printing, reading flags or env, naming Docker or GitHub |
| 2 | Domain | Pure types and rules: agent names, desired and actual state, what differs | Any I/O, any import outside the standard library |
| 1 | Adapters | One outside thing each: Docker, tracker, harness, Keychain, store, tmux | Importing each other, deciding anything |
| 0 | `command.Runner` | Starting processes | Everything else |

The hub's MCP server and the `ng run` loop are edges at layer 4, beside the commands.
They call the same use cases.

## Use cases

Decided 2026-12-15.
Every use case has this one shape.

```go
type Start struct {
    Tracker    Tracker
    Containers Containers
    Store      Store
}

type StartInput struct {
    Issue int
    Model string
}

type StartResult struct {
    Agent   domain.Agent
    Created bool
}

func (s Start) Run(ctx context.Context, in StartInput) (StartResult, error)
```

- One struct per use case, in its own file, with one public method named `Run`.
- Dependencies are interface fields, set once in `cmd/ng`.
- Input and result are plain structs.
- A use case never prints, reads a flag, or reads the environment.
- A command builds the input, calls `Run`, and renders the result.

## Go conventions win

Decided 2026-12-15.
ng follows Go's own conventions.
When a pattern from another language conflicts with one, the Go convention wins.

## Interfaces

Decided 2026-12-15.

- An interface is declared in the package that uses it, and lists only the methods that package calls.
- An adapter never names the interface it satisfies.
- An interface has at most about five methods.
- Three interfaces are swap points with several users, so each is declared once, in the domain layer: `Harness`, `Tracker`, and the service interface.

```go
// in the start use case's file
type Containers interface {
    Find(ctx context.Context, name string) (domain.Container, bool, error)
    Create(ctx context.Context, spec domain.ContainerSpec) error
}
```
