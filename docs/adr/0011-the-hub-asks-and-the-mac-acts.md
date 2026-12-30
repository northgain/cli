# 11. The hub asks and the Mac acts

Date: 2026-12-30.
Status: accepted.

## Context

An orchestrator is an agent that starts, stops, restarts, removes and reads other agents.
All of that needs Docker, and starting an agent also needs the Keychain, the settings and the repos' mirrors, which are on the Mac.
An orchestrator reads text from tickets, repos and other agents, and any of it may be hostile.
Whoever holds the Docker socket controls the user's Mac.

## Decision

- Agents talk to a hub, a container on their own network that serves MCP. It stores messages and requests, and holds no Docker socket, no harness login and no gh token.
- `ng run`, on the Mac and kept alive by launchd, carries each request out through the use cases the user's own commands call, so the same refusals, locks and plans apply.
- `ng run` reaches the hub with `docker exec`. The hub calls nothing on the Mac.
- Each agent has its own random token, and the hub knows who is calling, and what they may do, from it alone.
- A request names an agent and a choice ng already offers. None carries a command, a path or a Docker argument.
- The orchestrator decides what runs. ng holds the limits: whose workers they are, how many may run at once, and a worker the user stopped.

## Options weighed

- **The hub holds the Docker socket.** One process fewer, but a flaw in what agents call would give away the Mac, and the hub would need the Keychain's logins.
- **A server on the Mac that agents call.** No container, but every agent's firewall would need a hole to the Mac, which it exists to refuse.
- **A port on 127.0.0.1 for `ng run`.** Faster than `docker exec`, but it needs a secret of its own, and anything on the Mac could try it.
- **A scheduler in ng that starts tickets as their blockers close.** Planned first and dropped: the order is a judgement, and an orchestrator that cannot act on its own is too limited.

## What it costs

- Two more long-running processes. While either is down agents keep working, but an orchestrator cannot reach its workers.
- A request waits for `ng run`, so its answer is not instant.
- The firewall gets one exception, to the hub's address and port. Agents still cannot reach each other.
- An agent's token is set when its container is made, so one made before the hub must be made again to join.

Industry standard practice is to keep the Docker socket out of any container that handles untrusted input.
