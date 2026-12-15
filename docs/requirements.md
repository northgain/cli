# ng requirements

Date: 2026-12-15. Draft, to be grilled.
`ng` is NorthGain's engineering CLI.
It descends from `pf` (`docs/dev-cli-review.md`) and keeps its sandbox and its hub, drops what Pathfinder needed and NorthGain does not, and fixes onboarding.
Every line is `v1` or `v2`.

## Shape

- v1. One binary, `ng`, macOS on Apple silicon, installed from a GitHub release with a checksum. Linux later only if a second machine needs it.
- v1. One repo: `northgain/northgain`. Apps are directories in it, not repos. An agent's checkout holds the whole stack.
- v1. App definitions live in the repo under `.ng/apps/<name>/` (`app.toml`, optional `Dockerfile`, `setup.sh`), read from the branch the agent runs. Nothing is copied into `~/.config`.
- v1. A ticket is a GitHub issue number. Branches are `ng-<number>-<slug>`. Container, role and volume names derive from the number and the app.
- v1. Settings in `~/.config/ng/config.toml`, strict, never rewritten by ng except keys ng owns, comments preserved.
- v1. Secrets in the macOS Keychain only. Exactly one secret is ng's own: the Claude token. GitHub comes from `gh auth`.

## Agents

- v1. Kinds: worker (issue plus app), named (no issue), orchestrator (epic), review (pull request). Server-only copies of another app are not needed: a worker runs the whole stack from its own checkout.
- v1. Commands: `start`, `new`, `review`, `attach`, `ls`, `status`, `logs`, `exec`, `diff`, `rm`, `watch`, and `down` / `up` for stop everything and resume.
- v1. Sandbox as pf: cap-drop ALL plus the four boot caps, no-new-privileges, firewall applied as root then every capability dropped, fail-closed boot, no Docker socket, every exec as `agent`, secrets by env name never argv, Claude Code and codegraph pinned and checksummed.
- v1. Firewall allows public internet plus listed services. An outbound allowlist through a proxy is v2.
- v1. Shared `ng-postgres` 17 and `ng-redis` 7 with a role, database and ACL user per agent, admin only through `docker exec`, superuser refused over the network. No OpenSearch.
- v1. `ng-proxy` on 127.0.0.1 with `http://<app>.<id>.ng.localhost:<port>`, two-port trust model, same URL works inside the container.
- v1. Mirror clone with `--reference --dissociate`, idempotent boot script, `--continue` on restart, supervised dev server with backoff, seed once.
- v1. Status from Claude Code hooks: working, blocked with the question, waiting, done. Atomic files in the container, reported to the hub.
- v1. Agents get the repo's own `CLAUDE.md`, skills and agents from their checkout. ng adds a short system prompt that says what ng runs for them and how to reach the hub, nothing else. Writing style, status tables and QA rules belong to the repo.
- v1. Prompts are embedded Markdown templates in one package, with tests.
- v1. Worker opens a draft pull request with a title and body template from the repo, labels it, and links the issue with a closing keyword.
- v2. Mobile apps: `ios/` and `android/` are "no serve, no services" apps whose agents edit code only; builds run on Xcode Cloud and Gradle outside the container.

## Hub

- v1. `ng-hub` container runs the same binary, serves MCP over HTTP, one random token per agent passed by env, stored as a hash, revoked on remove and for vanished containers.
- v1. Role-scoped tool sets: worker, orchestrator, review. Caller identity comes only from the token.
- v1. Messaging: `ng_siblings`, `ng_message`, `ng_ask`, `ng_answer`, `ng_inbox`, `ng_ack`. Workers reach their issue's siblings and their epic's orchestrator. The orchestrator reaches its epic's workers.
- v1. Delivery wakes the receiver with a fixed line, never the message text, and never while it is blocked on a question. Unacked messages are re-woken once after 15 minutes and reported to the sender and orchestrator after 15 more. A message that was never delivered is reported too (pf never did).
- v1. Every tool call is audited with a size cap on stored results and a retention window.
- v1. Epics are GitHub parent issues with sub-issues. Order comes from GitHub issue dependencies (blocked by). States come from open or closed with a reason, and the Project's Status field.
- v1. `ng start <epic>` hands the epic to the hub, which starts each sub-issue once its blockers are closed or merged, within a global cap, fairly across epics, skipping anything not labeled `v1`.
- v1. Each epic gets an orchestrator agent that plans first, adds dependencies with a comment saying why, answers workers from what the epic settles, asks Nick the rest, and records decisions on the epic issue.
- v1. The hub watches pull requests: wakes a worker on CI failure and on review comments including Nick's own (pf skipped the token's login), removes workers on merge, removes the orchestrator when the epic is done.
- v1. Re-running `ng start <epic>` is always safe and only starts what is missing.
- v1. `ng hub status`, `ng hub logs -f`, `ng hub stop`.
- v2. Stacked sub-issues that start from a blocker's green branch.
- v2. Taking over a sub-issue assigned to someone else. One person for now.
- v2. Reconcile as a pure planner over a snapshot plus an executor. v1 may port pf's loop with the Linear parts swapped.
- Open. Whether the hub holds the Docker socket to start sub-issues, as pf's does, or signals an `ng` process on the Mac that holds it. Grill this first.

## Brain and knowledge

- v2. Second brain: cards from sessions, error-to-fix lookup on a failed command, recent cards on restart. Design exists in pf; carry it only after the hub has run real epics.
- v1. In its place, the repo's own `docs/` and memory are what agents read.

## Engineering commands pf never had

- v1. `ng gen`: Buf lint, breaking check, Connect generators, sqlc.
- v1. `ng db`: Postgres up, `migrate up`, `migrate down`, `reset`, `psql`, using goose, against the shared container or an agent's database.
- v1. `ng test`, `ng lint`, `ng build` for the Go API and the Solid web app, the same commands CI runs.
- v1. `ng deploy <env>`: blue-green over SSH to the RackNerd box with the Caddy flip, `ng rollback`, Tuesday to Thursday guard with `--force`.
- v2. `ng release`: tag, notes, GitHub release for ng itself and for the product.
- v2. `ng flags`: list rollout flags older than 60 days.

## Onboarding

This is where pf hurt most, so these are requirements, not nice-to-haves.

- v1. Install is one command from the README that downloads the release, verifies the checksum, puts `ng` on the PATH, and prints the next command. The binary is codesigned and notarized so a browser download also runs.
- v1. `ng setup` is the only setup path. No wizards. It works the same whether a person or a Claude runs it: a checklist of checks, each `ok`, `missing`, `broken` or `optional`, each open one with the exact command that fixes it, and `--json` for agents.
- v1. `ng setup` is idempotent and resumable. Running it after any step is always safe. It never blocks on input.
- v1. `ng setup --fix` performs every fix that needs no secret and no install: writes config, creates the mirror, pulls images, starts services. Installs via Homebrew ask once.
- v1. Prerequisite checks are complete: Docker Desktop running with enough memory and disk, tmux version, `gh` installed and authenticated with the scopes ng needs, Xcode command line tools, PATH, shell completion.
- v1. The only secret ng asks for is the Claude token. `ng setup token` runs `claude setup-token` itself on a pseudo-terminal, captures the token, stores it in the Keychain, and prints only "saved". No Terminal.app window, no dialog, nothing in chat.
- v1. If a dialog is ever needed, the command returns at once with "dialog open" and the next `ng setup` reports the result, so no caller needs a 10-minute timeout.
- v1. No app definitions to copy and no TODOs to fill: they are in the repo. No env file to find: `.ng/apps/<name>/env.example` is in the repo and `ng setup` copies it once.
- v1. Setup ends with a real test: `ng setup` starts a throwaway agent, streams its boot log with progress, verifies the app set up and served, and removes it. A failure shows the log and the fix, not "look at docker logs".
- v1. Every check names what it checked and the exact value it saw, so a broken check is debuggable from its own line.
- v1. `ng doctor` is `ng setup` for an installed machine: it also checks the hub, services, orphaned resources, image staleness, and disk use, and offers `--fix`.
- v1. `ng update` replaces the binary, then rebuilds images and restarts the hub on the next command, telling the user what it did.
- v1. `ng uninstall` removes every container, volume, network, image, Keychain entry and config directory it created, with a confirmation.
- v1. The monorepo carries a `/ng-setup` skill, so a Claude in the repo knows how to drive setup without the checklist having to teach it.
- v2. Linux support for a second developer or the prod box.

## Working rules carried from pf

- v1. Docker through the CLI, but every list and inspect goes through typed helpers parsing `--format '{{json .}}'`, and tests fake those helpers, not argv.
- v1. One service interface so start, remove, attach, kill and down iterate a list.
- v1. `command.Runner` as the single seam, `fakeRunner` tests, Docker-tagged tests, a base-image shell test with its own tag.
- v1. CI as pf: pinned actions, tidy and gofmt gates, lint versions from `mise.toml`, release script that refuses unless clean, green and tagged.
- v1. ADRs in `docs/adr/`, short, dated, superseded ones kept.
- v1. Tickets for ng itself in GitHub Issues on `northgain/cli`, labeled `v1` or `v2`.

## Left out of ng, on purpose

| pf feature | Why it is out | Return |
| --- | --- | --- |
| tmux Workers screen with floating panes, process-per-modal, synthesized mouse clicks, drag-resize | 11.7k lines, tmux 3.8 only, untestable in CI, the part most likely to break on an upgrade | Maybe v2 as in-process Bubble Tea overlays, after `watch` shows which keys matter |
| Review Log page and `pf review` standup notes | One developer, no standup | No |
| Brain page in the TUI | The brain itself is v2 | With the brain |
| Second brain | Speculative value before real epics have run | v2 |
| OAuth MCP proxy and sign-ins through the hub | No OAuth-only MCP server in our stack | If one appears |
| Obsidian vault clone and work log | Team feature; our docs are in the repo | No |
| Study sessions and `--grill` into Linear | Our grilling runs in Claude Code with the repo open | No |
| Interactive code review walk, posting reviews, GIFs | A plain review agent kind reads the pull request and reports; posting is by hand | Maybe v2 |
| Server-only copies of other apps and `needs` | One monorepo, one checkout runs the stack | No |
| Claude picks which apps a ticket needs | One app per worker is chosen by the issue's label or path | No |
| OpenSearch | Not in our stack | No |
| Linear: token, MCP server, branch names, relations | GitHub Issues is the tracker | No |
| Stacked sub-issues, take-over of a teammate's ticket | One person, sequential merges are fine | v2 |
| `pf config` wizards beside `pf claude` | One setup path | No |
| App definitions in `~/.config/pf/apps` with TODOs, and `make examples` sync | Definitions live in the repo | No |
| Build secrets per app, MCP token library per app | None needed yet; add when an app lists one | When needed |
| Drag-and-drop files and Ctrl+V images into the attached session | Nice, 550 lines of relay logic, not core | v2 |
| VS Code attach settings | Unused | No |
| Simplified Technical English, status table, QA prompt in the CLI | Belongs in the repo's `CLAUDE.md` | No |
| Django SQL (`CREATEDB`, `test_*` drop), PHI rules, Pathfinder version pins | Not ours | No |
| Public internet from agents | Kept for v1, allowlist proxy is v2 | v2 |
| `plan.md` as the backlog | GitHub Issues | No |

## Open questions for the grill

1. Hub with the Docker socket, or a Mac-side `ng` daemon that the hub signals.
2. Does a web worker need the API running in its container by default, or only when its slice says so.
3. Do GitHub issue dependencies exist on the free org plan, or do we parse "Blocked by #n".
4. Where does the Project Status field get written: by ng, by the worker, or by a GitHub workflow.
5. Can `claude setup-token` be driven on a pty reliably, or does it refuse without a real terminal.
