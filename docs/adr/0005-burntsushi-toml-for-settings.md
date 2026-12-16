# 5. BurntSushi/toml for the settings file

Date: 2026-12-15.
Status: accepted.

## Context

ng's settings are in `~/.config/ng/config.toml`.
`docs/requirements.md` says the file is strict: a key ng does not know is an error, not a setting silently ignored.
The first key is `harness`, the harness the user picked in `ng setup`.
`CODING_STANDARDS.md` puts the standard library first, requires an ADR for every third-party module, and forbids cgo.

## Decision

`internal/config` reads the settings file with `github.com/BurntSushi/toml`.
Only `internal/config` imports it.

## Why the standard library is not enough

The standard library has no TOML reader.
It reads JSON, but JSON has no comments, and the settings file is one a person edits and annotates.
A reader written by hand for the one key ng has today would not be strict, and would become a second way to read the file as soon as a real one was needed.

## Options weighed

- **A hand-written reader for one key.** No dependency, but it cannot tell a mistyped key from a comment, and TOML's strings, tables and arrays are more than a line match can read safely.
- **`pelletier/go-toml` v2.** The other common module. Strict mode is built in.
  Slightly less used, and nothing ng needs that the choice below lacks.
- **`BurntSushi/toml`.** The most used TOML module in Go, and the one `pf` used.
  Pure Go, no cgo, and no dependencies of its own.
  A syntax error carries its line, and `MetaData.Keys` lists every key in the file.

## Consequences

- A file that is not TOML, or that has a key ng does not know, makes the Config item of the setup checklist broken.
  ng says what is wrong and never rewrites the file to make it read.
- A syntax error names its line. A key ng does not know is named, but the module does not give its line.
- The module matches a key to a field whatever its letter case, and TOML keys are case-sensitive.
  So ng compares every key in the file to the names it knows, exactly, and does not rely on the module to find the unknown ones.
- The module reads and does not edit. No Go module rewrites TOML and keeps its comments.
  When ng writes a key it owns, it changes that one line itself and reads the file again to prove it still parses.
- Each setting is added to the settings type by the slice that uses it.
- The static Linux build still passes with cgo off.
