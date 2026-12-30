# 6. modernc.org/sqlite for the brain index

Date: 2026-12-15.
Status: accepted.

## Context

ADR 2 makes the brain a set of Markdown cards in git, searched through a local full-text index that is only a cache.
Search runs on every failed command, so it must answer in milliseconds, rank by BM25, and never touch the network.
ADR 2 left the engine to the slice that adds it.
`CODING_STANDARDS.md` puts the standard library first, requires an ADR for every third-party module, and forbids cgo, because the hub is a static Linux binary built from this source.

## Decision

`internal/brainindex` keeps the index in a SQLite file and searches it with SQLite's FTS5, through `modernc.org/sqlite`.
Only `internal/brainindex` imports it.

Amended 2026-12-30 (on #201): the hub's store keeps its agents, messages, requests and audit in a SQLite file through the same module.
`internal/sqlitefile` alone imports it, and opens a file for `internal/brainindex` and `internal/store` alike: private to its user, marked as ng's in its header, and refused when it is not its kind or a newer ng wrote it.
A store an older ng wrote is upgraded, one step at a time, to the version this ng writes.

## Why the standard library is not enough

The standard library has `database/sql`, which is only the interface a driver plugs into; it ships no database.
It has no full-text index, no tokenizer, no stemmer and no BM25.
Building those from `strings` and `sort` is the hand-written index weighed below.

## Options weighed

- **A hand-written index.** No dependency, but ng would own a tokenizer, a stemmer, BM25, an on-disk format and the locking that lets two ng processes use one file.
  Each is a place to be subtly wrong, with nothing but our own tests to catch it.
  Reading every card on every search needs none of that, but its cost grows with the brain and it runs on every failed command.
- **`mattn/go-sqlite3`.** The most used SQLite driver in Go.
  It is the C library behind cgo, which the coding standards forbid and the static Linux build cannot link.
  Full-text search is also off unless every build passes the `sqlite_fts5` tag, so a plain `go build` gives a binary that fails at the first search.
- **`blevesearch/bleve`.** Pure Go and built for search.
  It is a second storage engine with its own file format and a large tree of dependencies, and the hub needs SQLite anyway for its messages.
  Two engines in one binary to do what one does.
- **`modernc.org/sqlite`.** Chosen.
  SQLite's own C source translated to Go, so it is pure Go and needs no cgo and no build tag.
  FTS5 is compiled in: the build line recorded at the top of each `lib/sqlite_<os>_<arch>.go` has `-DSQLITE_ENABLE_FTS5`.
  It is a `database/sql` driver, so the code that uses it is written against the standard library.

## Consequences

- The module is large. Linking it takes the macOS binary from 5.5 MB to 11.4 MB, and the static Linux binary from 5.6 MB to 11.5 MB.
  The binary grows when the first command that opens the index is wired into `cmd/ng`, not before.
- It brings eight indirect modules: `modernc.org/libc`, `modernc.org/mathutil`, `modernc.org/memory`, `github.com/dustin/go-humanize`, `github.com/google/uuid`, `github.com/mattn/go-isatty`, `github.com/ncruces/go-strftime` and `github.com/remyoudompheng/bigfft`.
  `go.sum` also names the translator's own modules, which are not built into ng.
- `modernc.org/sqlite` pins the exact `modernc.org/libc` it was translated against.
  The two are upgraded together, by upgrading `modernc.org/sqlite` alone, never `libc` by itself.
- The translated code is slower than the C library.
  The index holds a few thousand short cards, so a search still takes milliseconds.
- A test in `internal/brainindex` creates an FTS5 table and runs a `MATCH` query, so a build without the engine fails the tests and never reaches a user.
- The index file carries an application id and a schema version in its SQLite header.
  ng refuses a file that is not its index, or that a newer ng wrote, and says to delete it; it never repairs a cache.
  Amended 2026-12-30 (on #201): an index an older ng wrote is upgraded, as the store is, through the upgrades `internal/sqlitefile` runs.
- The hub uses this module for its own store, through `internal/sqlitefile`, which `architecture_test.go` names as the module's one owner.
- The static Linux build still passes with cgo off.
