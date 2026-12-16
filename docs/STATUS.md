# Status

Updated 2026-12-16. First code is on `main`: the linter and CI, Cobra, and the banner.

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
- Decided 2026-12-15: the second brain is Markdown cards in a shared git repo, `northgain/brain`, with a local search index, all managed by `ng brain`. `docs/adr/0002-brain-is-cards-in-git.md`. Grilled 2026-12-15: no decision cards, no inbox, a 0 to 10 score that sets how fast a card fades. Epic #14, `v2`, built early beside v1 because Nick asked. Features #15 to #19, slices #20 to #36.
- **Brain work is paused, on Nick's call, 2026-12-15.** Do not dispatch a brain slice until he says to resume.
  Merged: #20 card read and check, #21 score and fade rules, #22 index package, #24 `ng brain sync`. The private repo `northgain/brain` exists with a README and an empty `cards/` folder.
  Not started: #23 and #25 to #36. When work resumes, #23 and #25 are the unblocked ones, and the `GIT_DIR` item under "Open issues" comes before #25.

## Next

1. #12 `ng setup` picks a harness and signs in (`v1`) merged as pull request #50.
   Decided 2026-12-16: the sign-in takes the browser callback or a pasted code, whichever finishes first (`requirements.md`).
   Grilled 2026-12-16: several harnesses, one login per provider, `ng harness` commands, and a "What next?" menu in `ng setup`. OpenCode promoted to `v1`. #51 closed, replaced by slices #52 to #59.
   #52 merged as pull request #60.
   #53 `ng harness login` is pull request #61, QA passed 2026-12-16. Merge it if it is still open.
   It also fixed ng counting `/dev/null` as a terminal, which made `ng setup < /dev/null` start a login.
   #54 `ng harness logout` is pull request #62, QA passed 2026-12-16. Merge it if it is still open.
   #55 `ng harness add` is pull request #63, QA passed 2026-12-16. Merge it if it is still open.
   #56 `ng harness ls` (`v2`, built early) is pull request #64, QA passed 2026-12-16. Merge it if it is still open.
   It also made `ng setup` ask a Keychain that gave no answer only once per look.
   Next: #59, then #58.
   #13, the macOS dialog for a Claude driving the login (`v1`), is still open. With no terminal, `ng setup` asks nothing and exits 2 today.
   Known and left on Nick's call: a paste holding a line end at the code prompt stops setup instead of asking again. One QA run of step 9 hung after a made-up code and was never reproduced; the rerun passed.
   #40 (`v2`) is the Linux follow-up from the review of #11.
   Found in #56's QA, no ticket yet: with the Keychain locked, `ng setup` showed Claude Code's stored login as `missing` and started a new login, where it should say it could not check. The likely cause is `security` answering a locked Keychain with the same "not found" status 44 that `internal/keychain` reads as no login.
   Found in #56's review, no ticket yet: `ng setup` adds a harness picked while its login reads `unknown`, without a checked login. And `Add.loggedIn` in `internal/setup/add.go` is a second login check with no Keychain timeout.
   Never lock the Keychain in a QA step: in #56's QA it locked Nick out.
2. Grill what is left: the exact command tree, the `~/.config/ng` file layout, how `ng deploy` authenticates to the RackNerd box, what the review kind does in v1, launchd details for `ng run`.
3. Write the next ADRs into `docs/adr/`: runner owns Docker, harness seam, tracker seam, desired state, config as files.
4. Shape the epic #3 into ordered feature sub-issues on this repo. The shape-epic skill writes to Linear, so shape in a plain session and create issues with `gh`.
5. Walking skeleton first: `ng setup` to a booted throwaway agent, nothing else.

## Open issues

Known problems with no ticket yet. Each one says when it has to be dealt with.

- **`ng` obeys an inherited `GIT_DIR`.**
  Git sets `GIT_DIR` while a hook runs, and it overrides the `-C <dir>` that `internal/git` passes.
  So `ng brain sync` run from a git hook, or from a shell that exports `GIT_DIR`, acts on that other repo instead of the brain clone.
  The likely result is a wrong "not a clone" error; the worst is a fetch and fast-forward in the wrong repo.
  The fix is for `command.Runner` to let a caller clear or set a child's environment, and for `internal/git` to clear the variables `git rev-parse --local-env-vars` lists.
  The same change lets `internal/git` set `GIT_TERMINAL_PROMPT=0`, so git never stops to ask for a password.
  Found 2026-12-15 while building #24. Left as is on Nick's call. It must be fixed before #25, which runs git in the background on every command.
- **The pre-push hook hands git's environment to the checks.**
  `.githooks/pre-push` runs `scripts/check.sh` with `GIT_DIR` set, so a test that runs real `git` without clearing it acts on this repo.
  On 2026-12-15 that pushed #24's unreviewed commits and a junk commit to `main`; `main` was put back the same hour.
  The tests in `internal/git` now clear the variables themselves. The hook should clear them too, so the next such test cannot do it again.

## How to work here

- Nick wants short replies. Bullets. One decision at a time. Detail in files.
- Every decision is dated and written into `requirements.md` the moment it is made, then pushed.
- Commit and push after each doc change; this repo has no branch protection on the free plan.
- Code is different: reviews, then QA steps to Nick, then his approval, then push. See `AGENTS.md`.
