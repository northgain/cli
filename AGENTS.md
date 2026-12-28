# ng

NorthGain's engineering CLI, in Go.
Runs Claude Code agents in locked-down Docker containers against `northgain/monorepo`, with a hub for messaging and epic orchestration.

Read `docs/STATUS.md` first. It says where work stopped and what is next.

## Documents

- `ARCHITECTURE.md` - how the binary is built: the layers, what each owns, and the patterns every package follows.
- `CODING_STANDARDS.md` - code-level rules that apply everywhere.
- `docs/project.md` - the one-page brief: functional and non-functional requirements. Mirrored as the epic issue #3.
- `docs/requirements.md` - the long form, every line `v1` or `v2`, with every decision dated.
- `docs/dev-cli-review.md` - the review of `pf` (`~/Developer/work/dev-cli`), the predecessor this lifts from.
- `docs/adr/` - decisions with lasting trade-offs, once they exist.
- `docs/junk-drawer.md` - things we may get to, and that may never be a problem. Not tickets.

Both are loaded into every session, and every line of Go follows them:

@ARCHITECTURE.md
@CODING_STANDARDS.md

## Before code is complete

These steps run in order, every time code changes.
Never say the work is code complete, ready, or done before step 4.

1. Tests, `gofmt`, `go vet` and the linter pass locally.
   An agent in ng's sandbox has no Docker, so `scripts/check.sh` skips the tests that need it: leave those to CI, and say so when you report.
2. All `review-*` agents run and are fixed.
   `review-staff` then runs again on the fixed code, until it approves the change as it stands.
   Where a finding seems wrong, talk it through with the agent and give it the reasons; a decision it accepts stands, one it does not is fixed.
3. Run `/code-review medium`.
   Fix what it finds.
4. Tell Nick the work is ready for QA, and give the QA steps: the exact commands to run, in order, and what he should see after each.
   Say what the reviews found and what was fixed, and name anything left open.
   Each step is laid out the same way, so a command pastes cleanly:
   - The first line is "Step N, <one short sentence>." ending in a hard line break (`\`).
   - Then each command or user action on its own line, in inline code, ending in `\`.
     No list dash, and no separator between steps.
   - A command longer than 100 characters goes in a fenced code block, split with `\`, and every continuation line is indented two spaces.
   - The last line is "Expectations: <one short sentence or the exact output>", quoting what Docker or ng really prints, never a paraphrase.
   - A blank line separates steps.
5. Wait.
   Nick runs QA himself and approves.
   Then mark the pull request ready for review.

## Pushing

- Code is pushed, and its pull request opened as a draft, only once `review-staff` has approved the code it holds.
- A pull request is marked ready for review only once Nick has run QA and said he approves.
- Committing locally is fine.
- An approval covers the change he tested. Anything changed after it needs QA and approval again.
- A change that touches only documents is pushed after each change, with no QA.

## Rules

- Tickets are GitHub Issues on this repo, board https://github.com/orgs/northgain/projects/2. Every ticket is `v1` or `v2`. Hierarchy is sub-issues: epic, feature, slice. There is no Linear team.
- Plain dashes only. Never an em dash. One sentence per line in long markdown.
- A branch is `<number>-<slug>` with a short hand-written slug. Every commit subject and pull request title is a Conventional Commit with no scope. `CODING_STANDARDS.md` has the rule.
- Before writing a function, type or interface, check the building blocks in `ARCHITECTURE.md` and search the code. Reuse or extend; never write a sibling.
- Follow Go conventions. When a pattern from another language conflicts with one, the Go convention wins.
- Prefer quality, simplicity, robustness and ease of human review over development cost.
- Nothing outside `internal/harness/claudecode` names Claude Code, and nothing outside `internal/harness/opencode` names OpenCode. No Go code names a tracker or GitHub's issue, project or dependency APIs; a tracker's script does.
- `skills/ng-setup/SKILL.md` holds every config file and key ng knows. A change that adds or changes a setting, a config file or `ng setup` updates it in the same pull request, and states only what the code does today.
- Nick wants short replies, bullets, one decision at a time, detail in files.
