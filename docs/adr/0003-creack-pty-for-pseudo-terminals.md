# 3. creack/pty for pseudo-terminals

Date: 2026-12-15.
Status: accepted for tests, and since 2026-12-22 for `internal/screen`.
Superseded 2026-12-16 for `internal/command`: ng no longer runs a harness to log in, so the runner opens no pseudo-terminal.
Tests still use `creack/pty` to run a prompt on a terminal.

## Changed 2026-12-22: the screen shows a live session

`internal/screen` may import `creack/pty`, and no other package's code may; `architecture_test.go` checks it.
It draws an agent's live session, and `docker exec --tty` shows one only on a terminal, so the screen opens a pseudo-terminal for it and sets its size.
The process still starts through `command.Runner`, never through `pty.Start`.
It needs a session of its own with the pseudo-terminal as its controlling terminal, or a resize never reaches it; the runner gains that when the screen shows its first session.
The sections below are the decision of 2026-12-15, kept as it was made.

## Context

`ng setup` drives a harness's sign-in command, and that command only runs on a terminal.
ng must start it on a pseudo-terminal, read what it prints, and write the answer it waits for.
`CODING_STANDARDS.md` puts the standard library first, requires an ADR for every third-party module, and forbids cgo.

## Decision

`command.Runner` opens pseudo-terminals with `github.com/creack/pty`.
Only `internal/command` imports it, and tests that need a terminal to run against.

## Why the standard library is not enough

The standard library has no call that opens a pseudo-terminal.
`os/exec` can attach a process to a terminal that already exists, but making one takes `ioctl` calls whose numbers and steps differ between macOS and Linux.
`golang.org/x/term` reads and sets the state of a terminal; it does not open one.

## Options weighed

- **macOS's `script` tool.** No dependency, but a second process sits between ng and the child and writes its own characters into the child's output.
  Its flags differ between macOS and Linux, so each system would need its own arguments.
  ng would not own the terminal, so it could not set its size or its modes later.
- **Hand-written syscalls.** No dependency, but ng would own `unsafe` `ioctl` code for each operating system and architecture, with nothing but our own tests to catch a wrong constant.
  That code is what `creack/pty` already is.
- **`creack/pty`.** The industry standard for this in Go: the GitHub CLI, Docker and most terminal tools written in Go use it.
  Pure Go, no cgo, and no dependencies of its own.

## Consequences

- `internal/command` no longer imports only the standard library. `ARCHITECTURE.md` and `architecture_test.go` name this one module as its exception.
- ng uses only `pty.Open`. It starts the process itself through `os/exec`, in a session of its own, so the process and every child still on its terminal are killed when the caller's context ends.
- A pseudo-terminal echoes what is written to it, and ends lines with a carriage return and a newline. A caller that reads the output must expect both.
- The static Linux build still passes with cgo off.
