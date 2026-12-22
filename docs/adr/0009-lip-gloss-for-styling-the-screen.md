# 9. Lip Gloss for styling the screen

Date: 2026-12-22.
Status: accepted.

## Context

The screen's design has bordered panels side by side, eleven colours, bold, reversed chips, titles cut with an ellipsis, and dialogs drawn over the list.
Every one of those needs the width of text as the terminal shows it, where a wide character takes two cells and a colour code takes none.
`CODING_STANDARDS.md` puts the standard library first, requires an ADR for every third-party module, and forbids cgo.

## Decision

The screen is styled and laid out with `charm.land/lipgloss/v2`.
Only `internal/screen` imports it.
What a command prints is still coloured with `paint` in `internal/cli`.

## Why the standard library is not enough

`len` counts bytes and `unicode/utf8` counts runes; neither is the number of cells a terminal uses.
The standard library has no colours, no borders, and no way to put one block of text beside or over another.

## Options weighed

- **Our own helpers, as `paint` is.** Enough for a coloured word, but panels need cell widths, cutting and wrapping of styled text, and drawing one block over another.
- **`charmbracelet/x/ansi` alone.** It measures and cuts styled text, and leaves borders, layout and layers to ng. Lip Gloss is built on it.
- **Lip Gloss.** Chosen. Made to go with Bubble Tea, pure Go, MIT, and it adds no module that Bubble Tea does not already bring.

## Consequences

- A Lip Gloss canvas is also what a live session is drawn onto (ADR 10), so a session is never pasted in as text. A test in `internal/screen` proves the two fit.
- Bubble Tea lowers the design's colours to what the terminal can show, so ng names each colour once.
- Lip Gloss and Bubble Tea are upgraded together, since they share `ultraviolet`.
