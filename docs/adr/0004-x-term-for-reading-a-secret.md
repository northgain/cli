# 4. golang.org/x/term for reading a secret

Date: 2026-12-15.
Status: accepted.

## Context

`ng setup` asks the user for a harness's sign-in code.
The code is a secret, so the terminal must not show it while it is typed.
`CODING_STANDARDS.md` puts the standard library first, requires an ADR for every third-party module, and forbids cgo.

## Decision

`internal/cli` reads a secret with `golang.org/x/term`.
Only `internal/cli` imports it.

## Why the standard library is not enough

The standard library has no call that reads or changes a terminal's modes.
Turning echo off takes `ioctl` calls on the terminal's `termios` settings, whose numbers and fields differ between macOS and Linux.
The `syscall` package is frozen and does not wrap them.

## Options weighed

- **`stty` through `command.Runner`.** No dependency, but two more processes for each prompt, each handed the user's real terminal as its input.
  Echo stays off when ng dies between the two.
  ng could not tell whether its input is a terminal without a third.
- **Hand-written `ioctl` calls.** No dependency, but ng would own `unsafe` code for each operating system, with nothing but our own tests to catch a wrong constant.
  ADR 3 rejected the same approach for the same reason.
- **`golang.org/x/term`.** Written and kept by the Go team, and the industry standard for this: the GitHub CLI and Docker read passwords with it.
  Pure Go, no cgo.
  It brings `golang.org/x/sys`, also the Go team's, as its one dependency.

## Consequences

- ng uses `term.IsTerminal`, `term.GetState`, `term.ReadPassword` and `term.Restore`, and nothing else.
- A read from a terminal cannot be interrupted.
  When Ctrl-C ends a prompt, ng puts the terminal back as it was and returns, and the read ends with the process.
- The prompt reads from a file descriptor, so its tests run it on a pseudo-terminal opened with `creack/pty`.
- `ng.Secret` holds what was typed, and prints `[redacted]`.
- The static Linux build still passes with cgo off.
