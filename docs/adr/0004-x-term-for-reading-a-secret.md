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

- ng uses `term.IsTerminal`, `term.MakeRaw`, `term.Restore`, and `term.NewTerminal` with its `ReadLine` for an answer that is shown, and nothing else.
  Changed 2026-12-16: a secret is read by ng's own key reader in `internal/cli/secret.go`, not `ReadPassword`, because `ReadPassword` cannot tell where a paste ends.
- The prompt itself changes the terminal and puts it back, before and after the read, so no ordering of a cancel and the read can leave the terminal changed.
  `term.ReadPassword` on a file descriptor was rejected for this: it changes the terminal inside the read, and a cancel that lands first leaves echo off after ng exits.
- While the prompt waits the terminal hands every key to ng, so Ctrl-C arrives as a key and not a signal.
  The prompt returns `context.Canceled` for it, the same as for a context that ended.
  The context itself is still live, so the command that asked must stop on that error and start nothing more.
- The secret prompt turns the terminal's paste markers on while it reads, and off after.
  A paste of one line that ends in a line end ends the answer, as Enter would.
  A paste of several lines is refused whole and asked for again, so none of it is left unread for the shell to run after ng exits.
  A terminal that does not mark pastes is caught only when keys arrive with the line end, in the same read.
  A paste such a terminal splits across reads can leave its later lines for the shell. The terminals ng is used in mark pastes.
- A read from a terminal cannot be interrupted.
  A cancelled prompt leaves its read behind, and that read would take the next line typed.
  So ng exits after a cancelled prompt and never asks again in the same process.
  What that read writes goes through the prompt's own goroutine, so it can write nothing once the prompt has returned.
- The prompt reads from a file descriptor, so its tests run it on a pseudo-terminal opened with `creack/pty`.
  `architecture_test.go` lets a test import a module another package owns.
- `ng.Secret` holds what was typed, and prints `[redacted]`.
- The static Linux build still passes with cgo off.
