# 10. cvt for a live session

Date: 2026-12-22.
Status: accepted.

## Context

The user types to an agent in a panel beside the list.
A harness draws as if it owned a whole terminal: it moves the cursor, clears lines and switches screens.
Written straight to the user's terminal, that would draw over the list.
So ng has to keep a terminal in memory, let the harness draw on it, and copy its cells into the panel.
`CODING_STANDARDS.md` puts the standard library first, requires an ADR for every third-party module, and forbids cgo.

## Decision

A live session is drawn from a `charm.land/cvt` terminal emulator.
Only `internal/screen` imports it.

## Why the standard library is not enough

The standard library has no terminal emulator.
One is a parser for hundreds of escape sequences, with scrolling, wide characters, two screens and input modes behind it.

## Options weighed

- **tmux on the Mac.** tmux is the emulator and ng only arranges panes.
  Such a screen runs to thousands of lines, needs tmux 3.8, cannot be tested in CI, and needs a relay for dropped files.
- **Hand the whole terminal over, as `ng attach` does.** No emulator, but the list is gone while the user types. `ng attach` still works this way.
- **`hinshun/vt10x`.** Pure Go, but its last commit is from March 2022.
- **`charmbracelet/x/vt`.** The same makers' emulator in their experimental repository, still version 0.
- **cvt.** Chosen. Version 1, pure Go and Apache 2.0.
  Bubble Tea's own tests use it, so the two are kept working together; its code is in ng's binary only because the screen imports it.
  It draws onto the Lip Gloss canvas the rest of the screen is on.

## Measured

A throwaway program on branch `spike-live-session` showed an agent's session inside a Bubble Tea screen, on 2026-12-22.
The times are at 120 frames a second, Bubble Tea's default being 60, with a script in place of a harness: one that echoes keys, and a busy one that also repaints 15 lines every 30 ms.

- From key to screen the median was 4 ms, where a plain attach takes 1 to 2 ms.
- With a busy agent, the slowest 5% of keys took 13 ms.
- The text in the panel was the same as what the agent's own tmux held.
- Nick typed in it and dropped files on it.

## Consequences

- The screen sets `tea.WithFPS(120)`. At the default a key waits longer for the next frame while an agent prints, and the times above do not hold.
- cvt sends shift+enter as a plain Enter, which submits a prompt where the user wanted a new line.
  It has no support for the protocols that tell the two apart. The screen sends Escape then Enter itself, which the spike used for a new line.
  A test in `internal/screen` asks cvt for both protocols and pins what it sends, so an upgrade that adds either fails the test.
  The workaround can go then, once the tmux in the container is also set to ask for them.
  Amended 2026-12-31 (on #233): cvt 1.1.0 takes both protocols, and sends shift+enter as `\x1b[13;2u` or `\x1b[27;2;13~` to a program that asks. The container's tmux asks for neither, so it still gets a plain Enter and the workaround stays.
- What cvt sends goes through a pipe with no buffer. The screen must always be reading it, or a write of the harness's output blocks at the first question the harness asks its terminal.
  What it reads waits in memory for the agent, so an agent that reads nothing holds up neither the emulator nor the screen.
  Past 16 MiB ng leaves the session.
- What an agent draws is not trusted.
  cvt repeats a character or erases as often as it is told while it holds its lock, so ng drops such a sequence past 1000.
  Amended 2026-12-31 (on #233): cvt 1.1.0 decodes and keeps kitty and sixel images, up to hundreds of MB, while it holds its lock. The screen draws none, so ng drops both before cvt decodes them; cvt still reads each one, at most 4 MB, first.
  ng then answers no kitty graphics query, so a program learns from the silence that images are not shown, and cvt still says it takes sixel, so a program that sends one costs only that read.
  cvt writes a link's address to the user's terminal as it is, for every cell the link is on, so ng drops every link.
  None is lost by that: the tmux in the container passes links only to a terminal it knows takes them, and `xterm-256color` is not one.
  cvt keeps 10,000 lines that scrolled off, so ng keeps one.
  It keeps any number of marks on one character, so ng draws `?` for a character of more than 64 bytes.
  It keeps as text some control characters, and some that turn text around, which the user's terminal could obey, so ng draws none.
  cvt panics on a tab stop past the edge of a window made narrower, so ng turns a panic while it draws into the end of that session.
  Amended 2026-12-31 (on #233): cvt 1.1.0 no longer panics there, and fixes the other panics fuzzing found. ng still turns a panic into the end of the session, since what an agent draws is not trusted, but no known input causes one, so no test does. Nick decided to keep it untested: without it, a panic would crash ng and leave the terminal as the screen had set it.
- cvt ends a character with each write, so a mark at the start of the next one is lost.
  The screen holds the last character of a read back until more arrives, for at most 2 ms.
- The harness's output arrives on one goroutine and is drawn on another, so the screen uses `cvt.SafeEmulator`, which locks.
  It leaves some methods of the plain emulator unlocked, among them `WriteString`, `SendKeys`, `String`, `Focus` and `Blur`, so the screen never calls those.
  `io.WriteString` picks `WriteString` by itself, so the screen writes with `Write`.
- Bubble Tea, Lip Gloss and cvt are upgraded together, since the three share `ultraviolet`.
