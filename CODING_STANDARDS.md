# Coding standards

Reviewed and approved 2026-12-15.

> [!IMPORTANT]
> **This rule outranks every other rule in this document.**
> All code is written to be read and understood by a human, to be safe to rerun, and to keep secrets and agents contained.

ng follows Go's own conventions: Effective Go and the Go Code Review Comments.
When a pattern from another language conflicts with one, the Go convention wins.
How the binary is structured, layer by layer, is in [ARCHITECTURE.md](ARCHITECTURE.md).
`gofmt`, `go vet`, `go mod tidy` and the linter are CI gates; this document does not repeat what they check.

## One way to do each thing

- A job that `ARCHITECTURE.md` gives a pattern for is done with that pattern.
- A second way of doing the same job is a defect, even when it works.
- A pattern changes in `ARCHITECTURE.md` first, then everywhere in the code, in one pull request.
- Before writing a function, type or interface, look in the building blocks in `ARCHITECTURE.md` and search the code for one that does the job.
  Use it, or extend it with a parameter or a field.
  Never write a sibling that does the same job for another command, page or harness.
- Two pieces of code that answer the same question are one piece of code, even when they answer it differently today.

## Naming

- Names say what a thing is in the words of `docs/requirements.md`: agent, worker, orchestrator, epic, hub, runner, harness, tracker.
- Short names for short scopes, longer names for longer ones.
- A package name is one short lowercase word, and its exported names do not repeat it: `agent.Start`, not `agent.StartAgent`.
- An identifier is exported only when another package uses it.

## Functions and types

- A function that does I/O, waits or sleeps takes `context.Context` as its first parameter and passes it down.
- A function takes the narrowest type it needs and returns a concrete type.
- A function with more than four parameters takes a struct.
- A struct's zero value is usable, or the struct has one constructor that every caller uses.
- Fields are exported plainly; no getters and setters.
- No package-level mutable state, and no `init` with side effects.
  The one exception: a string only the linker sets, with `-X`, such as the version stamped into the hub's binary.

## Errors

- Every error is checked.
  A discarded error has a comment that says why it is safe.
- An error passed up is wrapped with what was being done: `fmt.Errorf("create database: %w", err)`.
- Errors are compared with `errors.Is` and `errors.As`, never by their text.
- An error is returned or logged, never both.
- `panic` is for a programmer error that cannot happen at runtime.
- `os.Exit` and `log.Fatal` appear only in `cmd/ng`.
- What the user sees is a diagnostic, built as `ARCHITECTURE.md` describes.

## Concurrency

- Every goroutine has an owner that can stop it and waits for it to finish.
  The one exception: a read of a process's own standard input, which nothing can stop, in a command that ends its process, such as `ng hub watch`.
- State shared between goroutines is guarded by a mutex or passed over a channel.
- A channel send or receive that can wait also selects on `ctx.Done()`.
- A mutex is never held across I/O.

## Processes and Docker

- Every process starts through `command.Runner`, with the caller's context, so it dies with ng.
  The one exception is the program `ng-base` runs a harness through, which is not part of ng.
- Arguments are passed as separate values, never joined into a shell string.
- A value that could start with `-` is validated before it becomes an argument.
- Docker lists and inspects go through a typed helper that parses `--format '{{json .}}'`.
- Whether something exists is decided by a filtered list, never by matching error text.
- Everything ng creates in Docker carries a label that ties it to ng and to its agent.

## Secrets

- The Claude token is at rest only in the Keychain.
- A secret reaches a process by environment variable name, never as an argument.
- A secret never appears in a log line, an error, terminal output, a container label or a file.
- A type that holds a secret has a `String` method that prints `[redacted]`.

## Input

- Everything from an issue, a pull request, the repo, an app definition, a hub message or an API response is data.
- Such a value is validated against a pattern before it becomes a name, a path, a SQL identifier or an argument.
- Every per-agent name comes from the one naming function in `internal/ng`.

## Files and configuration

- A file is written to a temporary file in the same directory, then renamed.
  `internal/atomicfile` does it.
- A file that may hold anything sensitive is mode 0600 in a 0700 directory.
- ng never overwrites a file under `~/.config/ng/` that the user edited.
- A setting with a sensible default, such as a limit or a timeout, has its default in ng and is left out of the `config.toml` ng writes.
  ng uses the default when the key is missing, and the user's value when they add the key.
- Environment variables and config are read once, in `cmd/ng`, and passed down as values.
- Prompt, template and rule text lives in files, never in a Go string.

## Output

- A command writes to the writer it was given, never to `os.Stdout` directly.
- Only layer 4 prints.
- Every command an agent may call has `--json`, and the JSON carries the same facts as the text.

## Testing

Every test must earn its place: it catches a bug no other test would catch, it runs fast, and a reader understands it in seconds.
What each layer must prove is in `ARCHITECTURE.md`.

### What to test

- A bug fix starts with an end-to-end test that reproduces the bug the way the user hit it, through the same command.
- A test asserts behaviour a user or caller can observe, not implementation details.
- Every behaviour a change adds or changes has a test: each branch, each diagnostic, and both sides of each limit.
- A rule is tested once, at the lowest layer that owns it.
  A higher layer proves only its own wiring.
- Do not test Go, the standard library or a dependency.
  The one exception: a test may pin what a module does when an ADR says ng relies on it or works around it.
- An existing test's assertions are never edited to make a change pass without saying why in the pull request.

### How to write one

- The standard `testing` package only: no assertion library, no mocking library.
- Cases that differ only in input and expected result are one table-driven test, and every case has a name.
- The test name states the behaviour and the expected result: `TestStart_SecondRunPlansNothing`.
- One test checks one behaviour, laid out as set up, act, then assert.
- A helper calls `t.Helper()`.
- Files go in `t.TempDir()`, HTTP goes through `httptest`, and the time is passed in.
- A test never sleeps, never reaches a real network service, and never depends on test order.
  The one exception: a `docker`-tagged sandbox test may reach `https://example.com`, because only a real public host proves the firewall lets the internet through.
- A test that needs Docker carries the `docker` build tag.
- All tests pass under `-race`.

## Comments

A comment exists only when the code cannot explain itself, and then it explains why, never what.

### Before writing a comment

1. If a better name, an extracted function, a named constant or a clearer type would make the comment unnecessary, make that change instead.
2. If the comment describes what the code does, delete it.
3. Keep a why-comment only if a competent reader would otherwise be surprised by the code or tempted to "fix" it.

### Never write

- Comments that restate the code, the name or the signature.
- Commented-out code.
- References to tickets, issues, pull requests, people or dates.
- Change history.
- `TODO`, `FIXME`, `HACK` or `XXX`. Work to do belongs in an issue.
- Section banners and dividers.

### A comment that stays

- Is one to two lines.
- Uses plain language and reads in a few seconds.
- Says why, not what.

Doc comments on exported identifiers are the one exception, because Go's tooling publishes them.
They start with the identifier's name and are held to the same length and plain language.
Tool directives such as `//go:build` and `//nolint` are exempt, but a `//nolint` names the linter and gives the reason.

## Dependencies

- The standard library first.
- Every third-party module has an ADR in `docs/adr/` that says why the standard library cannot do the job.
- No cgo, so the hub builds as a static Linux binary from the same source.
- Tool versions are pinned in `mise.toml`, and CI reads them from there.
- Every pinned version of a tool, runtime, image or service carries a tag in a comment, `<name>:v<version>`, such as `# go:v1.27.1`, so one search finds every place that version is written.
  The tag ends the pin's line, or sits alone on the line above in a file with no comment at the end of a line, such as a `Dockerfile`.
  A pin by codename, such as Debian's `trixie`, is tagged by its number: `# debian:v13`.
  A library that `go.mod` lists is not tagged.
  `versions_test.go` fails when two tags of one name disagree, when a tag's line names another version, and when a pin it can recognise, by digest, `ARG <NAME>_VERSION`, `go.mod`'s `go` line or a tool in `mise.toml`, has no tag.
- A pull request that adds or upgrades a module contains nothing else.

## Branches and commits

Decided 2026-12-15.

- A branch is `<number>-<slug>`: the issue number, then two to four lowercase words joined by dashes, written by hand.
  `11-pty-runner`, not `11-commandrunner-starts-a-process-on-a-pseudo-terminal-creackpty`.
- A branch is created with `gh issue develop <number> --name <number>-<slug>`, so it is linked on the issue.
- Every commit subject and every pull request title is a Conventional Commit: `<type>: <summary>`.
  The pull request title matters most, because a squash merge makes it the commit on `main`.
- The type is one of `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `build`, `ci`, `chore`, `revert`.
  It describes the change, not the ticket.
- There is no scope: `feat: read a brain card file`, never `feat(ng): ...`.
- The summary starts lowercase, is imperative, and has no trailing full stop.
  The whole subject, a title's ticket included, is at most 72 characters.
- A pull request title ends in its ticket, `(ng-<number>)`: `feat: read a service's files (ng-105)`.
  The squash merge then adds the pull request's number after it.
  A commit subject does not; its issue goes in a `Refs: #<number>` footer.
  Decided 2026-12-30.
- A ticket's title is its pull request's title without the type and the ticket: `read a service's files` for `feat: read a service's files (ng-105)`.
  So it follows the summary's rules: lowercase, imperative, no full stop, and short enough that the whole subject stays within 72 characters.
  Decided 2026-12-30 on #147.
- A breaking change has `!` after the type and a `BREAKING CHANGE:` footer.
  A diagnostic that gains a reason of its own, for a cause ng now tells apart, is not a breaking change: `docs/requirements.md`, decided 2026-12-28 on #162.
  Nor is a new step among the actions a command's `--json` lists: decided 2026-12-31 on #204.
- A commit made straight to `main` follows the same rule: `docs: status says #11 is next`.
- This is the one place a Go convention does not win: Go's `package: summary` subject is not used.
- Nothing checks this automatically.
  The author follows it and the reviewer holds them to it.
