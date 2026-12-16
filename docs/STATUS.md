# Status

Updated 2026-12-15. First code is on `main`: the linter and CI, Cobra, and the banner.

## Where we are

- Repo created, private, under the `northgain` org. Labels `v1 v2 feature slice epic`. Board linked.
- `pf` reviewed in depth: `docs/dev-cli-review.md`.
- Requirements drafted and grilled: `docs/requirements.md`. Brief for review: `docs/project.md`, also issue #3.
- Review agents ported from pf into `.claude/agents/`: `review-correctness`, `review-security`, `review-golang-standards` (comments folded in). Shared thread rule in `docs/review/settled-threads.md`.
- `ARCHITECTURE.md` grilled and decided 2026-12-15: layer stack, use-case shape, interfaces, plan then apply (promoted to v1), diagnostics and exit codes, package layout, tests by layer. `CODING_STANDARDS.md` written and approved. `CLAUDE.md` is only `@AGENTS.md`.
- Merged 2026-12-15: #4 linter config and CI (`mise run check`, `architecture_test.go`, seam and ADR scripts, pre-push hook), #6 commands on Cobra (`docs/adr/0001-cobra-for-commands.md`, the Commands section of `ARCHITECTURE.md`), #8 the banner on `ng` (`v2`, built early because Nick asked).
- `ng` today has `version`, `help` and `completion`, with golden-file tests.
- Added 2026-12-15: a fourth review agent, `review-cleanliness` (duplicated logic and tests, dead code). `scripts/check.sh` prints one line for each step and its output only on failure.
- Decided 2026-12-15: ng never installs anything, and neither does an agent working here. Checklist marks are a plain `✓` and `✗`, not emoji.
- Decided 2026-12-15, all recorded in `requirements.md` with the word "Decided":
  Go. Hub schedules and serves MCP, a Mac-side `ng run` process under launchd owns Docker and reconciles desired state, so start and stop work on command.
  Every worker runs the full stack from its own checkout.
  Native GitHub sub-issues and issue dependencies, verified on the free org.
  The runner alone writes the Project Status field.
  ng drives `claude setup-token` on a pty; one secret.
  Agents hold the user's own `gh auth` token, as pf did.
  Claude Code is the only harness, behind a `Harness` interface; OpenCode is the likely second.
  GitHub Issues and Projects is the only tracker, behind a `Tracker` interface; Linear is a future adapter.
  Branches `<number>-<slug>` via `gh issue develop --name`, the slug short and hand-written.
  Model and effort selectable in four layers, aliases `opus` and `sonnet` as defaults.
  Prompts, PR templates, skills and rules are files under `~/.config/ng/`; app definitions live in the monorepo under `.ng/apps/`.
  Onboarding is a plain step-by-step conversation, no wizard, `--check` and `--json` for agents.
- Decided 2026-12-15: every commit subject and pull request title is a Conventional Commit with no scope, and nothing enforces it but the author and the reviewer. `CODING_STANDARDS.md`, Branches and commits.
- Decided 2026-12-15: the second brain is Markdown cards in a shared git repo, `northgain/brain`, with a local search index, all managed by `ng brain`. `docs/adr/0002-brain-is-cards-in-git.md`. Grilled 2026-12-15: no decision cards, no inbox, a 0 to 10 score that sets how fast a card fades. Epic #14, `v2`, built early beside v1 because Nick asked. Features #15 to #19, slices #20 to #36. #20, #21 and #22 are unblocked.

## Next

1. #12 `ng setup` picks a harness and signs in (`v1`) was started 2026-12-15 and split: it needs two modules, and each lands first in its own pull request.
   #43 (`v1`) asks for a secret without echo with `golang.org/x/term`: built on branch `43-no-echo-prompt`, reviewed, waiting for Nick's QA.
   #44 (`v1`) reads `config.toml` strictly with `BurntSushi/toml`: built on branch `44-strict-config`, stacked on #43, reviewed, waiting for Nick's QA.
   Neither is pushed. After both merge, build #12; read the notes from #11 in its comments first.
   For #12: a Ctrl-C at the secret prompt returns `context.Canceled` while the context is still live, so setup must stop on it and ask nothing more; writing the `harness` key changes one line and reads the file back.
   Then #13, the macOS dialog for a Claude driving the sign-in (`v1`).
   #40 (`v2`) is the Linux follow-up from the review of #11.
2. Grill what is left: the exact command tree, the `~/.config/ng` file layout, how `ng deploy` authenticates to the RackNerd box, what the review kind does in v1, launchd details for `ng run`.
3. Write the next ADRs into `docs/adr/`: runner owns Docker, harness seam, tracker seam, desired state, config as files.
4. Shape the epic #3 into ordered feature sub-issues on this repo. The shape-epic skill writes to Linear, so shape in a plain session and create issues with `gh`.
5. Walking skeleton first: `ng setup` to a booted throwaway agent, nothing else.

## How to work here

- Nick wants short replies. Bullets. One decision at a time. Detail in files.
- Every decision is dated and written into `requirements.md` the moment it is made, then pushed.
- Commit and push after each doc change; this repo has no branch protection on the free plan.
- Code is different: reviews, then QA steps to Nick, then his approval, then push. See `AGENTS.md`.
