# Status

Updated 2026-12-17. First code is on `main`: the linter and CI, Cobra, and the banner.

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
  ng drives `claude setup-token` on a pty; one secret. Superseded 2026-12-16: the user pastes the token.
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
   Decided 2026-12-16, then superseded the same day by pasted tokens: the sign-in took the browser callback or a pasted code.
   Grilled 2026-12-16: several harnesses, one login per provider, `ng harness` commands, and a "What next?" menu in `ng setup`. OpenCode promoted to `v1`. #51 closed, replaced by slices #52 to #59.
   #52 merged as pull request #60.
   #53 `ng harness login` merged as pull request #61.
   It also fixed ng counting `/dev/null` as a terminal, which made `ng setup < /dev/null` start a login.
   #54 `ng harness logout` merged as pull request #62.
   #55 `ng harness add` merged as pull request #63.
   #56 `ng harness ls` (`v2`, built early) merged as pull request #64.
   It also made `ng setup` ask a Keychain that gave no answer only once per look.
   Decided 2026-12-16: ng never runs a harness to log in. Each provider's token is pasted, checked and stored (`requirements.md`, Onboarding). #68 does it, and #59 and #13 were rewritten to match.
   #68 pasted logins is pull request #69, QA passed 2026-12-16. Merge it if it is still open. It also fixes a paste holding a line end at the token prompt.
   #59 OpenCode is pull request #70, QA passed 2026-12-16. Merge it if it is still open. Harnesses now describe their providers as data, `ng.Provider`.
   #58 setup menu is pull request #71, QA passed 2026-12-16. Merge it if it is still open.
   Decided 2026-12-16: harnesses are optional. `ng setup` never picks a harness or logs in by itself, harness checks are warnings, and its menu is Harnesses and Exit.
   The menu's rules are pure functions in `internal/ng`, `HarnessActions` and `LogoutProviders`; QA passed again 2026-12-16.
   #57 `ng harness rm` is pull request #72, QA passed 2026-12-17. Merge it if it is still open. It also adds `commandError`, `printThenReturn`, `writeJSON` and `askerFor` in `internal/cli`, and `editHarnesses` in `internal/config`.
   Next: the next slice by the board's Order field, which holds the order of every open slice.
   #13, the macOS dialog for a Claude driving the login, closed as not planned 2026-12-16 on Nick's call. With no terminal, `ng setup` asks nothing.
   #40 (`v2`) is the Linux follow-up from the review of #11.
   #65 (`v1`) merged as pull request #67. An entry that is there never passes for no login, a picked harness is never added without a checked login, one good login makes a harness ready everywhere, and `ng harness add` uses setup's one login check.
   #66 closed as not reproducible 2026-12-17 on Nick's call. #65's look without `-w` covers the symptom; a new ticket opens if `missing` shows again with a stored login.
   Never lock the Keychain in a QA step: in #56's QA it locked Nick out.
2. #73, the walking skeleton, grilled 2026-12-17: `ng start worker <name>` starts a named agent in the sandbox. Slices #74 to #84 (#84 is `v2`), ordered on the board.
   #74 runner environment and streaming is pull request #85, QA passed 2026-12-17. Merge it if it is still open. It also fixes git obeying an inherited `GIT_DIR`.
   #74, #75, #76 and #77 can be dispatched at once.
   Decided 2026-12-17: setup never starts a container; kinds are roles with folders under `~/.config/ng/agents/`; ng owns `ng-base` (ADR 0007); the harness is picked at start; default model is per harness.
3. Grill what is left: the exact command tree, the `~/.config/ng` file layout, how `ng deploy` authenticates to the RackNerd box, what the review kind does in v1, launchd details for `ng run`.
4. Write the next ADRs into `docs/adr/`: runner owns Docker, harness seam, tracker seam, desired state, config as files.
5. Shape the epic #3 into ordered feature sub-issues on this repo. The shape-epic skill writes to Linear, so shape in a plain session and create issues with `gh`.
6. Walking skeleton first: #73.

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
