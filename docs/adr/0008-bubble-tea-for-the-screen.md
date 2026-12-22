# 8. Bubble Tea for the screen

Date: 2026-12-22.
Status: accepted.

## Context

`ng` with nothing after it will open one screen that lists every agent, changes as they do, and lets the user type to any of them beside the list.
It has to read keys, mouse events and pastes, follow the window's size, redraw without flicker, and give the terminal back as it found it, even after a crash.
`CODING_STANDARDS.md` puts the standard library first, requires an ADR for every third-party module, and forbids cgo.

## Decision

The screen is a `charm.land/bubbletea/v2` program.
Only `internal/screen` imports it.

## Why the standard library is not enough

The standard library reads bytes from a terminal and writes bytes to it.
It has no raw mode, no key, mouse or paste decoding, no window size, and nothing that redraws only what changed.
`golang.org/x/term`, which ng already has, adds raw mode and the size, and none of the rest.

## Options weighed

- **`x/term` and our own escape sequences.** No new module, but ng would own a key decoder and a renderer, the two parts where terminals differ most.
- **`gdamore/tcell`.** Mature and well used, but it is a grid of cells and an event queue.
  The state, the order of updates and the timing of redraws would be ours to design.
- **`rivo/tview`.** Ready-made widgets on tcell. Its widgets keep their own state and share it through locks, and the design's rows and panels are not its widgets.
- **tmux panes, as pf did.** No Go module, but pf's screen is 6,700 lines without its tests, needs tmux 3.8 and cannot be tested in CI.
- **Bubble Tea.** Chosen. The most used Go framework for full-screen terminal programs, pure Go, MIT.
  All state is one value changed in one function, so a test sends a message and reads the result, with no terminal.

## Consequences

- An update must never wait: one that calls Docker freezes the screen. Slow work runs in a command and comes back as a message.
- Version 2 asks the terminal to report keys in full, so it tells shift+enter from enter where the terminal can. A test in `internal/screen` pins that it reads the sequence.
- Its core is `charmbracelet/ultraviolet`, which has no tagged release. ng never imports it by name, and it is upgraded only by upgrading Bubble Tea, Lip Gloss or cvt.
- Bubble Tea, Lip Gloss and cvt share most of their dependencies. Together they bring 16 indirect modules, and take the macOS binary from 9.4 MB to 12.6 MB and the static Linux binary from 9.3 MB to 12.4 MB.
  The binary grows when the screen is wired into `cmd/ng`, not before.
- The static Linux build still passes with cgo off.
