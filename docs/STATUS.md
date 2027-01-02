# Status

Updated 2027-01-02. Feature #190, the hub, has 17 slices. #203, run the hub in a container with `ng hub` commands, merged as pull request #231. #206, agents message, ask and answer each other, merged as pull request #239. #204, a new agent reaches the hub and no other agent, merged as pull request #243. #205, Claude Code and OpenCode connect to the hub, merged as pull request #256. #218, `ng start` picks a ticket's kind, merged as pull request #244. #207, `ng run` wakes an agent that has a message, is three pull requests: the first, waking, merged as pull request #265; #254, its LaunchAgent, merged as pull request #266; #255, the stash of unsent text, merged as pull request #271. #208, an orchestrator starts, stops and restarts its workers, is two pull requests: the first, the requests, merged as pull request #268; the second, `max_workers` and the user's own stop, merged as pull request #269. #209, an orchestrator removes a worker after a check, merged as pull request #282. #212, an orchestrator reads its workers' logs and diffs, merged as pull request #283. #213, an orchestrator lists its ticket's children, merged as pull request #284. #210, hand a worker to an orchestrator and take it back, merged as pull request #285. #272, the count of running workers on the screen's top bar, merged as pull request #273. #214, chase unanswered messages and let the user approve, is two pull requests: the first, chasing, merged as pull request #280; the second, `approve_requests`, is in review on the branch `214-approve-requests`. #211, `ng logs` and `ng diff` read an agent without starting it, merged as pull request #247.
#144 this repo's `.ng` folder merged as pull request #155. #141 an agent says what it is doing merged as pull request #150. #140 the screen's libraries merged as pull request #148. #135 merged as pull request #138.
Feature #104, shared services as data. #105, a service's files, merged. #106, `ng service start`, `stop` and `restart`, merged as pull request #236. #107, `ng check` reports services whose copies differ and prefixes two tracker files define, merged as pull request #235. #246, each repo has its own services, merged as pull request #253. #245, read the services an app uses from its `app.toml`, is in review on the branch `245-app-toml-services`.
Feature #139 is one screen for every agent, slices #140 to #146, in the order its issue lists, and #149, which drops the Mac's tmux from `ng setup`. #142, `ng` opens a live list of agents, merged as pull request #153. #143, type to an agent beside the list, merged as pull request #154. #152, the screen says when Docker is frozen, is v2. #145, files, screenshots and copied text, merged as pull request #170. #146, start, stop and remove an agent from the screen, merged as pull request #176. #177, pick which repos a new agent loads, merged as pull request #178. #147, a worker's row and the session's header show its ticket's title, was reopened 2026-12-30 and is in progress on the branch `147-ticket-title`. #149, `ng setup` stops asking for tmux on the Mac, is in review on the branch `149-no-mac-tmux`. Next: QA of #149. #185, the screen fits a light or dark terminal (`v2`, built early because Nick asked), is in review on the branch `185-screen-themes`. #183, a click selects a pane or a worker, is in review on the branch `183-click-select`. #191, a new agent starts on the latest default branch and ng makes no branch, is in progress on the branch `191-default-branch`.
Feature #156, release ng and update it, slices #157 to #161 (#160 and #161 are v2). #157 `scripts/deploy` merged as pull requests #171 and #172, and released ng v0.0.1 2026-12-28; decided 2026-12-28 (on #157): ng is released from the Mac, not GitHub Actions. The repo is public since 2026-12-28. #158 `ng update` merged as pull request #173; accepted 2026-12-29 (on #158): it trusts the release's own checksum, and signing releases is still to be ticketed. #159, install from the README, is in review on the branch `ng-159`. #161, the screen says when a newer ng is out (`v2`), is in review as pull request #195.
Decided 2026-12-28 (on #144): every pinned version carries a `<name>:v<version>` tag (`CODING_STANDARDS.md`, Dependencies), and the worker's tools are baked into its image, not downloaded at start.
Decided 2026-12-22 (on #140): the screen replaces the planned `ng watch`, and ng has no limit on its lines of Go.
Decided 2026-12-22 (on #135): on this Mac a kind's own `Dockerfile`, `prompt.md` and `agent.toml` may be links, and `.DS_Store` and `.git` are left out of its image.

## Where we are

- Repo created, private, under the `northgain` org. Labels `v1 v2 feature slice epic`. Board linked.
- Requirements drafted and grilled: `docs/requirements.md`. Brief for review: `docs/project.md`, also issue #3.
- Review agents in `.claude/agents/`: `review-correctness`, `review-security`, `review-golang-standards` (comments folded in). Shared thread rule in `docs/review/settled-threads.md`.
- `ARCHITECTURE.md` grilled and decided 2026-12-15: layer stack, use-case shape, interfaces, plan then apply (promoted to v1), diagnostics and exit codes, package layout, tests by layer. `CODING_STANDARDS.md` written and approved. `CLAUDE.md` is only `@AGENTS.md`.
- Merged 2026-12-15: #4 linter config and CI (`mise run check`, `architecture_test.go`, seam and ADR scripts, pre-push hook), #6 commands on Cobra (`docs/adr/0001-cobra-for-commands.md`, the Commands section of `ARCHITECTURE.md`), #8 the banner on `ng` (`v2`, built early because Nick asked).
- `ng` today has `version`, `help` and `completion`, with golden-file tests.
- Added 2026-12-15: a fourth review agent, `review-cleanliness` (duplicated logic and tests, dead code). `scripts/check.sh` prints one line for each step and its output only on failure.
- Added 2026-12-20 (in pull request #118): a fifth review agent, `review-staff`, a strict staff engineer who judges a change as a whole: decisions kept, reuse validated, patterns, data structures and where code lives. It runs on Opus, and AGENTS.md step 2 runs it with the other `review-*` agents.
- Decided 2026-12-15: ng never installs anything, and neither does an agent working here. Checklist marks are a plain `✓` and `✗`, not emoji.
- Decided 2026-12-15, all recorded in `requirements.md` with the word "Decided":
  Go. Hub schedules and serves MCP, a Mac-side `ng run` process under launchd owns Docker and reconciles desired state, so start and stop work on command.
  Every worker runs the full stack from its own checkout.
  Native GitHub sub-issues and issue dependencies, verified on the free org.
  The runner alone writes the Project Status field.
  ng drives `claude setup-token` on a pty; one secret. Superseded 2026-12-16: the user pastes the token.
  Agents hold the user's own `gh auth` token.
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
  Not started: #23 and #25 to #36. When work resumes, #23 and #25 are the unblocked ones.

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
2. Done 2026-12-20: #73, the walking skeleton, closed with every slice merged. #101 merged as pull request #118, which also fixed #100.
   Decided 2026-12-20 (on #101): a login's state is in the setup menu's words everywhere, and `ng harness ls --json` and `ng harness add --json` use them (`requirements.md`).
   #116 `ng repo add` is pull request #119, QA passed 2026-12-20. Merge it if it is still open.
   Decided 2026-12-20 (on #116): a repo is named by its host and path, and `config.toml` lists each as a `[[repos]]` table holding `url`.
   It also makes `git fetch` prune, for the brain too, and `ng setup` makes a missing mirror. Follow-ups #120 and #121 came from its staff review.
   #111 trackers are files is pull request #122, approved by review-staff; QA skipped on Nick's call 2026-12-20. Merge it once CI passes.
   Decided 2026-12-20 (on #111): ng hands a tracker's script its settings file unread on standard input, and two apps in one repo that share a prefix are refused. The script's contract is in `skills/ng-setup/SKILL.md`.
   The `Tracker` Go interface is gone; `internal/tracker` runs a tracker's script and `internal/gh` holds setup's `gh` check.
   #112 the `github-projects` seed merged as pull request #124.
   #113 `ng start` takes a ticket is pull request #126, QA passed 2026-12-21. Merge it once CI passes.
   Decided 2026-12-21 (on #113): every decision is in `docs/requirements.md`, Shape. #125 makes fetches of one mirror take turns, before the hub starts agents side by side.
   #114 the clone and the branch is pull request #128, QA passed 2026-12-21. Merge it once CI passes.
   Decided 2026-12-21 (on #114): the clone is its own start step, and a start whose harness never came up finishes a clone an earlier start left undone. ADR 0007 names the one read-only mount, the mirror at `/mirror`.
   Decided 2026-12-21: an app that needs another repo's app runs it inside its own sandbox, feature #127, not shaped yet.
   Next: #115.
   History of #73, grilled 2026-12-17: `ng start worker <name>` starts a named agent in the sandbox. Slices #74 to #84 (#84 is `v2`), ordered on the board.
   #75 agent names, labels and the start plan is pull request #88, QA passed 2026-12-17. Merge it if it is still open.
   `PlanStart` differs from #75's text: an existing agent keeps its labelled harness and model, and the snapshot carries what the harness said of itself. The pull request says how.
   #76 config, the default harness and the worker kind is pull request #89, QA passed 2026-12-17. Merge it if it is still open.
   It grew on Nick's call 2026-12-17: `ng harness default`, the `*` in `ng harness ls` and the menu, and kind files that follow ng's newer text while unedited.
   Next: #77 and #78 can start at once. #79 is the first slice that starts a container, and waits on all of #74 to #78.
   #77 product review 2026-12-17: an agent gets every stored login of its harness, the prompt is fixed when the agent is created, `ready` does not prove the login, and the harness version is pinned with self-update off (`requirements.md`, Harness and model). #77's text was updated to match.
   #77 harnesses, what starting an agent needs, is pull request #91, QA passed 2026-12-18. Merge it if it is still open.
   It pins Claude Code 2.1.345 and OpenCode 2.6.3, and adds `internal/harness/harnesstest`. OpenCode 2 has no model flag, so its model goes in its config file.
   #78 ng-base, the agent image and its sandbox, is pull request #92, QA passed 2026-12-18. Merge it if it is still open.
   Product review 2026-12-18 (on #78): agents run on one network named `ng`, boot waits for the harness and the container stops when it quits, Apple silicon only in v1, and older unused `ng-base` images are removed. #79 inherits a note on #79.
   Decided 2026-12-18: QA steps follow the layout in `AGENTS.md`.
   #79 `ng start <kind> <name>` is pull request on branch `79-start-agent`, QA passed 2026-12-18. Merge it if it is still open.
   Product review 2026-12-18 (on #79): the per-agent lock is an OS lock that a crash cannot orphan, `ready_seconds` defaults to 120 and stays out of `config.toml`, and resuming a stopped agent moved here from #81.
   Decided 2026-12-18: a setting with a sensible default stays out of the `config.toml` ng writes (`CODING_STANDARDS.md`).
   #80 `ng attach` is on branch `80-ng-attach`, QA passed 2026-12-18. Merge its pull request if it is still open. `ng start` now ends with `Attach with: ng attach <name>`.
   #94 (`v2`): an attached harness shows 256 colours, not full colour.
   #81 `ng stop` and `ng rm` is on branch `81-stop-and-rm`, QA passed 2026-12-18. Merge its pull request if it is still open. A failed new start's fix is now `ng rm <name>`, and ng finds an agent by its container's name and labels together.
   Product review 2026-12-18 (on #81): `ng rm` on a running agent asks, then removes it, and says its conversation and unpushed work are lost. An end-of-life cleanup before `ng rm` waits for the brain work.
   #82 `ng ls` is on branch `82-ng-ls`, QA passed 2026-12-18. Merge its pull request if it is still open. Rows are ordered by kind, then oldest first, and failed means the container ended with an error.
   It also gives agent containers `KILL`, so `ng stop` ends cleanly; an agent created before it shows failed after a stop until it is removed and started again.
   #83 isolation tests is on branch `83-isolation-tests`, QA passed 2026-12-18. Merge its pull request if it is still open.
   Product review 2026-12-18 (on #83): the firewall and capability checks moved out of the sandbox tests into `cmd/ng/isolation_test.go`, so each rule is tested once, and every check opens its hole to show its probe can succeed.
   #90 `ng start` checks the agent's login is on branch `90-login-check`, QA passed 2026-12-19. Merge its pull request if it is still open.
   Product review 2026-12-19 (on #90): the check runs inside the agent with curl, `ng harness ls` and `ng setup --check` show only what is stored, no provider in the model checks every login, and a running agent's `ng start` checks its login again.
   The reuse audit on #90 opened #99 and #100 (drifts) and #101 (near-duplicates to merge).
   #84 (`v2`) a kind's own `Dockerfile` is pull request #103, QA passed again 2026-12-19 after the kind's `Dockerfile` moved to `ARG BASE` / `FROM ${BASE}`. Merge it if it is still open.
   Ideated 2026-12-19: shared services as data behind a service interface, recorded in `requirements.md` (Agents). Feature #104, slices #105 to #109, Order 5.2 to 5.24. #108 also waits on agents getting the code.
   Grilled 2026-12-19: agents on a ticket get the code, feature #110. ng works on any number of repos, and a tracker is a script on the Mac with settings in each repo, so ng names no tracker. Slices #116, #111 to #115, Order 5.14 to 5.19. #108 waits on #114.
   #99 a malformed login is pull request #117, QA passed again 2026-12-20. Merge it if it is still open.
   Product review 2026-12-19 (on #99): a malformed login beside a good one warns and starts with the good one, and a malformed or missing login the model needs refuses the start before anything is made.
   Decided 2026-12-19 (on #84): every `Dockerfile` ng loads starts `ARG BASE` / `FROM ${BASE}` and never names ng, and an agent's image is a chain: `ng-base`, then the kind, then each app. Apps are not shaped yet.
   Product review 2026-12-19 (on #84): a kind's `Dockerfile` is trusted fully at the user's own risk, an agent keeps the image it was made from, and the build sees only the `Dockerfile`. ng-base and kind images share `ng.Image` and one set of image methods on `docker.CLI`.
   #74 runner environment and streaming is pull request #85, QA passed 2026-12-17. Merge it if it is still open. It also fixes git obeying an inherited `GIT_DIR`.
   #74, #75, #76 and #77 can be dispatched at once.
   #86 (`v1`), one building block for each job, is pull request #87, QA passed 2026-12-17. Merge it if it is still open. Merge it before the next slice, so that slice uses the building blocks table in `ARCHITECTURE.md` and the sharpened `review-cleanliness`.
   Decided 2026-12-17: setup never starts a container; kinds are roles with folders under `~/.config/ng/agents/`; ng owns `ng-base` (ADR 0007); the harness is picked at start; default model is per harness.
3. Grill what is left: the exact command tree, the `~/.config/ng` file layout, how `ng deploy` authenticates to the RackNerd box, what the review kind does in v1, launchd details for `ng run`.
4. Write the next ADRs into `docs/adr/`: runner owns Docker, harness seam, tracker seam, desired state, config as files.
5. Shape the epic #3 into ordered feature sub-issues on this repo. The shape-epic skill writes to Linear, so shape in a plain session and create issues with `gh`.
6. Walking skeleton first: #73. Done 2026-12-20.

## Open issues

Known problems with no ticket yet. Each one says when it has to be dealt with.

- Two edits of `config.toml` a moment apart can lose one, since nothing locks the file between its read and its write. Found by the review of #116. Deal with it before the runner or the hub writes the file.
- ng builds with the user's active buildx builder, so a builder that is not the docker driver breaks `ng-base` and kind builds. Found by the code review of #84; a note, not a ticket, on Nick's call 2026-12-19. Deal with it if anyone switches Docker's builder.

## How to work here

- Nick wants short replies. Bullets. One decision at a time. Detail in files.
- Every decision is dated and written into `requirements.md` the moment it is made, then pushed.
- Commit and push after each doc change; this repo has no branch protection on the free plan.
- Code is different: reviews, then QA steps to Nick, then his approval, then push. See `AGENTS.md`.
