# Review of dev-cli (`pf`) before building `ng`

Date: 2026-12-15.
Subject: `wellstone-solutions/dev-cli` at commit of 2026-12-10, the Pathfinder developer CLI.
Purpose: decide what the NorthGain CLI lifts, redesigns, and drops.
Method: one full read of the README, all 28 ADRs, the plan files, the container scripts, and the config docs, plus three independent package-level reviews (agents and containers, hub and brain, CLI and TUI and setup).
Every file reference is under the dev-cli repo root.

## The numbers

| Fact | Value |
| --- | --- |
| Go lines | 60,695 (about 33k non-test, 27k test) |
| Commits | 311 over 21 active days, one author |
| Direct dependencies | 14 |
| Packages | 28, every non-test package has tests |
| Build, vet, unit suite | all pass on Go 1.27.3 |
| Non-test Go files mentioning pathfinder, bridge, wellstone or opensearch | 104 of about 190 |
| Non-test Go files mentioning linear | 44 |
| Plan documents | 4,121 lines across PLAN.md, PLAN-2 to PLAN-12, DESIGN-PLAN |
| ADRs | 28, superseded ones kept and linked |

## What pf is

A macOS CLI that runs Claude Code agents in locked-down Docker containers, one per Linear ticket and app.
Around that core it grew: a hub container holding the Docker socket that serves MCP tools and orchestrates Linear epics, a second brain of Haiku-written cards searched with BM25, an OAuth proxy for MCP servers, a tmux floating-pane TUI, an interactive code review mode, a standup note writer, an Obsidian vault integration, and a Claude-driven setup flow.

## What is genuinely good

These are the parts worth copying, in order of value to NorthGain.

### The sandbox

This is the crown jewel and it is right.

- `docker run` with `--cap-drop ALL`, adding back only `NET_ADMIN`, `SETUID`, `SETGID`, `SETPCAP`, plus `--security-opt no-new-privileges` (`internal/agents/start.go:569`).
- `pf-agent-init` checks that `CAP_SETPCAP` is really present by reading `/proc/self/status`, applies the firewall as root, then `setpriv --inh-caps=-all --bounding-set=-all --no-new-privs` into the `agent` user.
  The agent cannot undo the firewall.
- `init-firewall.sh` resolves every allowed `host:port` before touching a rule, sets policy DROP first, allows loopback and established, allows only the listed services, rejects the container's own subnets, the gateway, every RFC1918 and metadata range, and blocks IPv6 entirely.
  Any failure refuses to start.
  `--refresh` keeps the old rules or blocks everything.
- No Docker socket in any agent.
  Every `docker exec` is `-u agent`.
- Secrets reach containers as `-e NAME` with the value in pf's own environment, never on a command line.
  Passwords go to `psql`, `redis-cli` and `curl` on stdin.

### Per-agent principals in shared services

One `pf-postgres`, one `pf-redis`, one `pf-opensearch` on a private network.
Each agent gets its own role and database, its own Redis ACL user fenced to a key prefix, its own OpenSearch user fenced to an index prefix.
Admin passwords are generated at container creation, live only in that container's environment, and pf acts as admin only through `docker exec`.
Postgres gets a `pg_hba` reject rule so the superuser cannot log in over the network at all.
This is cheap, and `rm` can find leftovers by principal name.

### Idempotent boot and status

- `pf-agent-start` is safe on every `docker start`: `.partial` then `mv` for clones, JSON written through temp files, stale status cleared, `--continue` chosen by whether a transcript exists.
- `pf-serve` is a tiny supervisor with its own process group, exponential backoff, a restart file, and log rotation.
- `pf-seed` is gated by a `pf:unseeded` comment on the database, so seeding runs exactly once.
- `pf-status` runs on every Claude Code hook event, writes `~/.pf-status` and `~/.pf-question` under `flock` through atomic renames, and POSTs to the hub with a nanosecond sequence.
  Its detection of "needs you" covers `AskUserQuestion`, permission prompts, idle, and API failures.

### Build and release hygiene

- Images are built from an embedded filesystem tarred in memory with a content hash stored as a label.
  A build is skipped when the label matches, and the base hash seeds every app hash.
- CI pins every action by SHA, reads lint tool versions from `mise.toml`, checks `go mod tidy` drift, pins the shellcheck tarball by sha256, and cancels in-progress runs only off `main`.
- golangci runs with `default: none` and an explicit list, so upgrades add nothing silently.
- `scripts/release` refuses unless on a clean `main` equal to origin with CI green, builds, verifies the binary prints its version, writes notes from conventional commits, tags, and creates the release with `--verify-tag`.
  A bash test harness exercises the refusals.
- `pf update` downloads with `gh`, verifies the checksum, runs `--version`, and renames atomically over itself.

### Testability

- `command.Runner` is the single seam for every external process.
  Tests use a `fakeRunner`; `_docker_test.go` files behind a build tag hit real Docker; `agent/base/test.sh` is a 500-line black-box test of the image's firewall and boot.
  Three layers, each honest about what it proves.
- Hub tests run the real MCP server over HTTP against a real SQLite in a temp directory with an injectable clock, and are named for behaviour.
- `internal/sqlitedb` is small and correct: WAL, `busy_timeout`, `_txlock=immediate`, one connection, migrate under lock with a re-read of `user_version`, refuse newer schemas.

### Setup and secrets

- Claude drives setup (ADR 0027): a read-only checklist command the agent re-runs until every line is `ok`.
  Idempotent, resumable, and the agent never sees a secret.
- Secrets go through an `osascript` dialog with a hidden answer into the Keychain, chunked past the 3 KB limit with rollback.
  The Claude token comes from `claude setup-token` in a separate Terminal window via a `.command` file, which needs no automation permission.
- Config is strict TOML.
  Unknown keys are recorded and `Save` refuses to write while any exist, so an older pf never trims a newer file.

### Design discipline

- Every resource name derives from one `Names` struct, with tests proving kinds cannot collide.
- Untrusted text is fenced before it reaches a terminal: ANSI, control and bidi characters stripped from ticket titles, questions, PR check names.
- Links are allowlisted before `open`.
- Error messages say what to do next.
- Labels on containers carry everything a restart needs, so `docker start` after a reboot needs neither Linear nor GitHub.
- ADRs are short, dated, and never deleted.

## What is weak

### Scope outran use

The status board in `docs/PLAN.md` has many rows reading "Built; waiting on a first real X": the epic orchestrator, two-app messaging, the OAuth end-to-end, the setup hand checks.
The hub, orchestrator, stacked pull requests, second brain, OAuth proxy, vault, interactive review with GIFs, standup log, drag-and-drop relay, and the tmux screen are together well over half the code and most of the untested-in-anger surface.
The plan files became the backlog because there was no tracker, and `CLAUDE.md` tells every session to read all 4,121 lines first.

### God objects

- `agents.Agents` is the receiver of about 120 methods across 35 files and mixes config, injected functions, and test hooks.
- `hub.Agents` is a 27-method interface mixing Docker, Linear, GitHub, Claude and config (`internal/hub/hub.go:30-56`).
  `internal/agents` imports `internal/hub/store` and `internal/hub` imports `internal/agents`, so the two are mutually dependent.
- `tui.List` has about 70 fields and is a value type copied on every update that also carries pointers so copies can share locks (`internal/tui/list.go:30-112`).
- `start()` is 160 lines with 8 parameters and three optional modes threaded through nil checks (`internal/agents/start.go:60-219`).
- `remove.go` `find` inventories five places, wakes services conditionally, and builds inventories twice.
- `reconcile.go` is a 725-line pass over a `round` struct that intertwines slot accounting, notifications and lifecycle.

### Copy-paste where an interface belongs

`postgres.go`, `redis.go` and `opensearch.go` are the same shape three times: ensure, wait, create principal, drop principal, find, list.
Adding a fourth store means another 200-line copy plus edits in `remove.go`, `server.go`, `start.go`, `kill.go`, `down.go` and `attach.go`.

### The Docker CLI tax

Output is parsed from `--format` templates with `strings.Cut` in about 25 places.
Tests assert on exact argv strings, so reordering a flag breaks dozens of tests, and `fakeRunner` has Redis and OpenSearch answers baked in.
Races the code acknowledges (remove re-checks ownership, kill re-lists, wake re-reads status) are narrowed, not closed.

### The tmux screen

11.7k lines.
Each modal is a separate `pf` process in a floating tmux pane, with results passed back through tmux options and `wait-for`.
Clicks are synthesized by tmux bindings into a program that never asked for mouse mode.
It requires tmux 3.8 floating panes, polls `pane_active` every 2 seconds inside the user's tmux, refits panes every 2 seconds, and its tests cannot run in CI because Ubuntu has no tmux 3.8.
ADR 0019 itself says an upgrade of tmux or Bubble Tea can break it silently.

### Polling and growth

- Reconcile walks the whole Linear tree and asks GitHub per repo and branch every 60 seconds per epic.
  No ETags, no use of the rate-limit cost the GitHub batch query already returns.
- Every orchestrator tool call re-reads the epic from Linear under a mutex while doing network I/O.
- Nothing has retention: the audit log stores full tool results including inbox bodies and card text, `cards.raw` keeps full segment text, done segments and finished epics' rows stay forever.
  `pf brain forget` does not touch the audit log.

### Prompts in two languages

System prompt text lives in Go string concatenation (`start.go:623-675`, `orchestrator.go`, `study.go`) and in bash heredocs (`pf-agent-start:189-282`).
The combined prompt is tested only by a Docker test grepping for phrases.
Some of it (Simplified Technical English, the status table, QA rules) belongs in a repo's `CLAUDE.md`, not in the CLI.

### Unpinned installs

The Dockerfile pins Claude Code and codegraph versions but installs both through `curl | bash` with no checksum, while lazygit is checksummed.
The plan lists this as known.

### Token exposure, accepted on purpose

A worker holds the user's GitHub token, Linear key, Claude OAuth token, build secrets and MCP tokens.
Agents have the whole public internet.
A code review runs untrusted pull request code with the same tokens (ADR 0020 reversed ADR 0017).
OAuth refresh tokens sit in plaintext SQLite in the hub volume (ADR 0024).
Each is a recorded trade-off, not an oversight, and each is fine for one person on one Mac.

## Defects found

Confirmed means the reviewer checked the behaviour or the code path is unambiguous.
Plausible means the reading is sound but it was not executed.

| Defect | Where | Status |
| --- | --- | --- |
| A second `pf` while any modal or the diff pane is open kills the whole screen. `existing()` treats `window_panes != 2` as "list died", and floating panes count. | `internal/tui/shell.go:150-180` | Confirmed on tmux 3.8a |
| `config.toml` comments are destroyed on every save, including the save that bare `pf` does as a side effect of opening the screen. ADR 0004 chose TOML for hand-editing with comments. | `internal/config/config.go:307`, `internal/cli/ui.go:75-91` | Confirmed |
| Undelivered messages are never reported to the sender. Re-wake needs `read_at` or `delivered_at`; a receiver that can never be woken has both NULL, so the message is retried forever and nobody is told. | `internal/hub/store/followups.go:17-20` | Confirmed by reading |
| The developer's own pull request comments never wake an agent, because feedback from the token's login is skipped. For a solo developer that is every review. | `internal/github/pulls.go:213-223`, `internal/hub/feedback.go:45` | Confirmed by reading |
| Redaction before Haiku and storage knows the three named tokens, build secrets and MCP tokens, but not the values in the app's own env file. A key without a `token`, `secret` or `password` suffix passes through. | `internal/hub/brain.go:146-161` | Confirmed by reading |
| `LINEAR_API_KEY` and `PF_HUB_TOKEN` are passed as `--header` arguments on `claude mcp add`, visible in the container's process list. The rest of the code is careful about exactly this. | `agent/base/pf-agent-start:293,298` | Confirmed |
| Recreating `pf-postgres` or `pf-redis` after a port change `rm -f`s the container with agents attached, and does not refresh agent firewalls; only hub and proxy recreation do. | `internal/agents/postgres.go:39-44`, `redis.go:59-64` | Plausible |
| `CREATEDB` on agent roles plus `REVOKE CONNECT FROM PUBLIC` run only at agent start, so a database an agent creates later is connectable by every other agent's role until the next start. | `agent/agent-db.sql:16-17` | Confirmed by reading |
| A config hash error is swallowed when building the hub, so the hub starts with no config and epic children fail later with an unrelated message. | `internal/agents/hubinputs.go:97-100` | Confirmed |
| `pf_take_over` and `pf_add_app` enforce "only after the user said yes" in prose. ADR 0007 says no tool starts a container; `pf_add_app` does. | `internal/hub/hub.go:91-117`, `addapp.go` | Confirmed |
| `WaitGroup.Add` inside a `tea.Cmd` goroutine races `Wait` after the program quits. | `internal/tui/feed.go:108,115`, `list.go:737` | Plausible |
| Prefix validation forbids `1` and `2` but the screen now binds `1` to `4`. | `internal/config/config.go:229` | Confirmed |
| Volume labels are not rewritten when a real agent replaces a server-only agent, so the orphan scan misses it. | `internal/agents/start.go:156-161`, `server.go:396` | Plausible |
| The audit log duplicates inbox and card text with no cap. | `internal/hub/hub.go:205` | Confirmed |
| `ticketPattern` is `^[A-Z]+-[0-9]+$`, Linear's shape. Every GitHub issue number fails it. | `internal/agents/names.go:14` | Confirmed, and a hard blocker for reuse |

## Where Pathfinder and Linear are load-bearing

### Linear

- Ticket identity itself: the regex above, `TicketID`, `IsTicket`, and every container, role, volume and index name built from it.
- The git branch comes from Linear's `branchName`, fetched with GraphQL inside the container at boot (`pf-agent-start:65-86`).
- `LINEAR_API_KEY` is required for every Claude agent and the Linear MCP server is hard-coded.
- The hub's epic model: sub-issues, blocked-by relations, assignee checks, state types `completed` and `canceled`, comments and description edits.
- First prompts: "Use the linear-ticket skill to pick up ENG-123".
- The standup note reads the user's Linear issues.

Roughly 80 percent of the orchestration survives a tracker swap behind a small interface: read epic tree, add and remove blocker, assign, comment, append decision, branch for child.
GitHub has native sub-issues, native issue dependencies ("blocked by" with create and delete endpoints), closed state with a reason, and Projects v2 status fields.
The branch convention must be ours, since GitHub issues have no canonical branch.

### Pathfinder

- OpenSearch is a Pathfinder need.
  Deleting it is easy and reveals how much of `remove.go` is per-service boilerplate.
- App equals repo.
  NorthGain is one monorepo with `api/ proto/ web/ ios/ android/`.
  The planned but unbuilt `.pf/` folder in the repo (ADR 0012) is the model we want.
- Django assumptions in the SQL (`CREATEDB` for test databases, drop `test_*`), PHI and PII rules in the pull request skill, version pins tied to pathfinder-api's compose file, app names in error text and test data, the vault, Simplified Technical English and the status table prompt.
- Mobile builds cannot run in a Linux container, so `ios/` and `android/` need a "no serve, no services" kind or stay outside agents.

### NorthGain needs that pf lacks

- Deploy: blue-green over SSH to the RackNerd box with a Caddy flip and rollback (ADR 05 and 15 in northgain).
- Codegen and migration gates: Buf lint and breaking, Connect generators, goose up-down-up, sqlc, the RLS leak suite.
- GitHub Issues and Projects as the only tracker, with `v1` and `v2` labels on every ticket.
- Postgres 17 and Redis 7 only.

## Recommendation for `ng`

### Lift nearly verbatim

- `agent/base/init-firewall.sh`, `pf-agent-init`, `pf-serve`, `pf-seed`, `pf-env.sh`, the `unseeded` database comment pattern.
- `internal/command` and the `fakeRunner` pattern, the Docker build tag, a base-image shell test with its own tag.
- `internal/agents/images.go`: embedded context, content hash label, prune by label.
- `postgres.go` and `redis.go`, behind a service interface.
- The `Names` approach with a GitHub-shaped id.
- `internal/sqlitedb`, if anything needs SQLite.
- `internal/relay` and `internal/proxy`.
- `pf-status` and the hook-driven status model.
- The setup checklist shape, the secret dialog, the Keychain layer, strict TOML.
- The release script, Makefile, CI workflow, golangci allowlist, mise pinning, version from VCS, self-update.
- The fencing helpers and URL allowlist.
- The app definition contract: `about`, `cache`, `serve`, `seed`, `needs` with `{app}` placeholders, `services.*.env`, and the `ARG BASE / FROM ${BASE}` Dockerfile rule.

### Redesign

- One service interface so start, remove, attach, kill and down iterate a list.
- An explicit agent kind enum, each kind owning its prompt, env, mounts and labels.
- Prompts as embedded Markdown templates in one place, and most of the opinionated text moved to the repo's `CLAUDE.md`.
- A tracker interface with a GitHub Issues implementation using `gh`, sub-issues, issue dependencies and Projects fields.
  Branch convention `ng-123-short-slug`.
- App definitions in the monorepo under `.ng/`, read from the default branch, not in `~/.config`.
- Typed Docker helpers using `--format '{{json .}}'` so tests fake parsed structs, not argv.
- Pin and checksum the Claude Code and codegraph installs.
- Never put a token on a `claude mcp add` command line.
- Fix the config save so it never rewrites a hand-edited file.
- Reconcile, if it comes, as a pure planner over a snapshot plus an executor.

### Drop for v1

- The hub as a root container with the Docker socket.
  Start with no hub.
  A single-ticket loop on the Mac can watch pull request merge, CI failure and review comments, remove on merge and wake on failure.
  Multi-agent messaging and the epic orchestrator wait for the first epic we actually want to run in parallel.
  The hub reviewer's design shows how and most of it ports.
- The tmux floating-pane screen.
  Start with `ng ls`, `ng watch` (the existing 200-line Bubble Tea list with attach), and `ng attach` in whatever tmux the user already runs.
  Add a screen only after the solo workflow shows which five keys get pressed.
- The second brain, OAuth MCP proxy, vault, study sessions, interactive code review mode, standup log, GIFs, editor attach.
  The error-to-fix lookup and recent-cards-on-restart are the only brain features with clear value, and both can come back later.
- OpenSearch, Django SQL, PHI text, STE prompt.

### Base stack

Cobra stays.
Charm `huh` and `lipgloss` stay for prompts, spinners and tables.
Bubble Tea only for a `watch`-sized list.
BurntSushi/toml, go-keyring, creack/pty stay.
The MCP SDK, modernc SQLite and x/oauth2 are dropped until a hub exists; together they roughly double build time and dependency surface.
Reuse `gh auth` instead of pasting a GitHub token, so setup has one secret dialog, the Claude token.

### Net

The container and security layer is high quality and should be reused with minimal change.
The orchestration layer is where the complexity and the Pathfinder and Linear coupling live, and it is worth rebuilding smaller around explicit kinds, a service interface and a tracker interface.
Target for `ng` v1: under 15k lines of Go, one binary, no hub, GitHub Issues only, and a deploy command pf never had.
