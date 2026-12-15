# ng architecture

Draft, being grilled.
This document defines how the `ng` binary is built: its layers, what each layer owns, and the patterns every package follows.
What ng does is in `docs/project.md` and `docs/requirements.md`.

## The stack

Decided 2026-12-15.
Each layer may import the layers below it, never above.

| # | Layer | Owns | Never |
| --- | --- | --- | --- |
| 5 | `cmd/ng` | Wiring: build adapters, hand them to commands | Logic |
| 4 | Commands | Flags, calling one use case, rendering text or `--json`, exit codes | Docker, GitHub, files, decisions |
| 3 | Use cases | One verb each (`start`, `stop`, `setup`): the order of steps and when to stop | Printing, reading flags or env, naming Docker or GitHub |
| 2 | Domain | Pure types and rules: agent names, desired and actual state, what differs | Any I/O, any import outside the standard library |
| 1 | Adapters | One outside thing each: Docker, tracker, harness, Keychain, store, tmux | Importing each other, deciding anything |
| 0 | `command.Runner` | Starting processes | Everything else |

The hub's MCP server and the `ng run` loop are edges at layer 4, beside the commands.
They call the same use cases.
