# ng project brief

Date: 2026-12-15. One page for review.
The long form with every decision is `requirements.md`.

## What ng is

NorthGain's engineering CLI.
One Go binary that runs Claude Code agents in locked-down Docker containers against the `northgain/monorepo`, lets them talk to each other and to an orchestrator through a hub, and carries the everyday engineering commands: generate, migrate, test, deploy.
Written for one developer today, shaped so a second person or a second harness fits later.

## Functional requirements

Agents
1. Start an agent on a GitHub issue, on a name with no issue, on a pull request for review, or on an epic, which gets an orchestrator.
2. Every worker runs the whole stack from its own checkout: API, web, its own Postgres database and Redis user.
3. See every agent with its actual and desired state. Start, stop and remove any agent or whole epic on command. Stop keeps the container and the conversation.
4. One screen lists every agent and what it is doing, shows at once which one has a question, and lets you type to any of them beside the list. Attach to an agent's live session from the command line too, read its logs, run a command in its checkout, open a diff.
5. Reach any agent's app from the Mac at `http://<app>.<id>.ng.localhost`.
6. Stop everything and resume everything with two commands.

Hub
7. Agents message their issue's siblings and their epic's orchestrator, ask questions, get answers, acknowledge. Unacknowledged and undelivered messages are chased and reported.
8. An orchestrator runs a group of workers on a ticket at any level or a named task: it decides when each starts, stops, restarts and is removed, within a cap, sees what each is doing, answers what it can and asks the user the rest.
9. Workers are woken on CI failure and review comments, including the developer's own, and removed on merge.
10. The runner alone moves the Project Status field: In Progress on start, In Review on pull request, Done by GitHub on merge.

Engineering
11. `gen`: Buf lint and breaking, Connect, sqlc. `db`: migrate up, down, reset, psql. `test`, `lint`, `build` as CI runs them.
12. `deploy` blue-green to the RackNerd box with the Caddy flip and `rollback`.

Setup and configuration
13. Install is one command with a checksum. `ng setup` is the only setup path: a plain conversation, one step at a time, each step explaining itself, resumable, the same for a person or a Claude.
14. One secret, the Claude token: the user runs `claude setup-token` and pastes the token. ng never runs a harness to log in. GitHub through `gh auth`.
15. Setup checks that its dependencies, Docker first, are installed and running. It never starts a container.
16. Every prompt, pull request template, skill and rule is a file under `~/.config/ng/`, written as a default on first run and never overwritten once edited.
17. Model and effort are selectable per kind in config, per agent on start, inside the session, and on a running agent by command.
18. `doctor`, `update`, `uninstall`.

## Non-functional requirements

1. Security: no Docker socket or Mac mount in any container. An agent holds the Claude token and the user's `gh auth` token, by env only. The hub's MCP server holds only agent tokens. Agents run with every capability dropped behind a fail-closed firewall. Secrets never appear on a command line or in chat.
2. Isolation: an agent reaches only its own database, Redis keys and ticket's apps. Verified by tests that try to cross.
3. Robustness: every start, stop and setup step is idempotent and safe to rerun. The scheduler works from GitHub and desired state, never from memory.
4. Simplicity: one service interface, one harness interface, one tracker interface. No TUI beyond the list of agents and their live sessions.
5. Testability: one process seam faked in unit tests, Docker-tagged tests for the real thing, a base-image shell test, and the hub tested over real HTTP and SQLite.
6. Reviewability: flat Go, comments only for why, prompts as Markdown templates, every decision an ADR.
7. Portability of intent: Claude Code is the only harness and GitHub Issues and Projects the only tracker in v1, each behind an interface. Nothing outside their packages names them, CI enforces it, and Linear or another tracker is a new adapter, not a change to the hub or runner.
8. Configurability: nothing a user might want to change is hard-coded. Defaults are files.
9. Operability: `ng ls` and `ng status` explain why anything is not as expected. Failures show the log and the fix.
10. Cost: free tiers only. The Claude plan pays for agents; no API key is required.
11. Platform: macOS on Apple silicon, Docker Desktop, tmux. Linux is v2.
12. Release: signed, notarized, checksummed, from a script that refuses unless `main` is clean and CI is green.

## Not in v1

Second brain, OAuth MCP proxy, vault, study sessions, interactive review walk, stacked sub-issues, take-over, tmux screen, a second harness, Linux.

## Decided so far

Go.
The orchestrator decides, the hub carries its requests, the Mac-side runner owns Docker.
Full stack per worker.
Native sub-issues and dependencies.
Runner writes Project Status.
The user pastes the token `claude setup-token` prints.
Claude Code behind a harness seam.
GitHub behind a tracker seam, Linear a future adapter.
ng makes no branch: an agent starts on the default branch and names its own by the repo's rules.
