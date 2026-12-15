# ng

NorthGain's engineering CLI, in Go.
Runs Claude Code agents in locked-down Docker containers against `northgain/monorepo`, with a hub for messaging and epic orchestration.

Read `docs/STATUS.md` first. It says where work stopped and what is next.

## Documents

- `ARCHITECTURE.md` - how the binary is built: the layers, what each owns, and the patterns every package follows. Read it before writing Go.
- `CODING_STANDARDS.md` - code-level rules that apply everywhere. Not written yet; it follows `ARCHITECTURE.md`.
- `docs/project.md` - the one-page brief: functional and non-functional requirements. Mirrored as the epic issue #3.
- `docs/requirements.md` - the long form, every line `v1` or `v2`, with every decision dated.
- `docs/dev-cli-review.md` - the review of `pf` (`~/Developer/work/dev-cli`), the predecessor this lifts from.
- `docs/adr/` - decisions with lasting trade-offs, once they exist.

## Rules

- Tickets are GitHub Issues on this repo, board https://github.com/orgs/northgain/projects/2. Every ticket is `v1` or `v2`. Hierarchy is sub-issues: epic, feature, slice. There is no Linear team.
- Plain dashes only. Never an em dash. One sentence per line in long markdown.
- Follow Go conventions. When a pattern from another language conflicts with one, the Go convention wins.
- Prefer quality, simplicity, robustness and ease of human review over development cost.
- Nothing outside `internal/harness/claudecode` names Claude Code. Nothing outside `internal/tracker/github` names GitHub's issue, project or dependency APIs.
- Nick wants short replies, bullets, one decision at a time, detail in files.
