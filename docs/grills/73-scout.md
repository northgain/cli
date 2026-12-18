# Scout: 73 - Walking skeleton: ng setup boots a throwaway agent

Goal: the last step of `ng setup` boots one real agent in a locked-down container, shows its progress, and removes it.
Predecessor: `pf` at `/Users/nick/Developer/work/dev-cli`.

## 1. What exists in ng today

- `cmd/ng/main.go`: wiring only.
- `internal/command/runner.go:51-66`: `Runner` has `Run` and `RunWithInput` only.
  It waits for the process and keeps the first MiB of each stream.
  It cannot set a child's environment, stream output while it runs, or start a detached process.
- `internal/docker/probe.go`: checks only that `docker version` reports a server.
  No memory, disk, image, container, network or label calls exist.
- `internal/tmux/probe.go`: tmux version only.
- `internal/tracker/github/probe.go`: GitHub probe.
- `internal/keychain/keychain.go:35-135`: `Get`, `Set`, `Has`, `Delete` for one account; secret goes on stdin.
- `internal/ng/secret.go`: `Secret` prints `[redacted]`.
- `internal/ng/harness.go:21-30`: the `Harness` interface has `ID`, `Name`, `Providers` only.
  No install fragment, configure, command or status methods yet.
  `LoginAccount` (line 91) makes the Keychain account `harness.provider`.
- `internal/harness/claudecode/claudecode.go:26-34`: one provider, `anthropic`, token prefix `sk-ant-oat`, account `claude-code.anthropic`.
- `internal/ng/setup.go`: pure `PlanSetup`; its only action is `WriteDefaultConfig` (line 116).
  No boot step exists.
- `internal/setup/setup.go` (343 lines), with `add.go`, `login.go`, `logout.go`, `list.go`, `remove.go`: the setup use case.
- `internal/cli/setup.go`, `setup_menu.go`: the setup command and menu.
- `internal/config/files.go` and `internal/config/config.toml`: `WriteDefault`, `Find`, and the settings file template.
- `architecture_test.go:29-52`: the import table.
  It names `internal/agent`, which does not exist yet.
- `skills/ng-setup/SKILL.md:195-221`: the config keys table.
- Missing entirely: `internal/agent`, `internal/store`, a container adapter, any image or Dockerfile, any streaming, any status reader.
- `docs/adr/`: ADRs 0001 to 0006 only.
  None covers images, containers, the harness seam, or the runner.

## 2. SETTLED

- Sandbox: every capability dropped, add back only NET_ADMIN, SETUID, SETGID, SETPCAP; `no-new-privileges`; firewall applied as root, then capabilities dropped; fail-closed; no Docker socket; every exec as `agent` (docs/requirements.md:28; docs/project.md NFR 1).
- Firewall policy: public internet open; private ranges, the Mac, cloud metadata and other containers blocked; allowlist through a proxy is v2 (docs/requirements.md:29, 225).
- Secrets: the Claude token is only in the Keychain (CODING_STANDARDS.md, Secrets).
- A secret reaches a process by environment variable name, never as an argument (CODING_STANDARDS.md, Secrets; requirements.md:28).
- Only the Claude token is a secret in v1; GitHub comes from `gh auth` (requirements.md:14, 16; project.md functional 14).
- The Claude token is pasted from `claude setup-token`; ng never runs a harness to log in (requirements.md:156-157).
- A worker container holds the user's `gh auth` token (requirements.md:20).
  The throwaway has no repo, so see CALL on whether it gets that token.
- Setup ends by booting a real throwaway agent, streams its log with progress, verifies the app is set up and served, then removes it; a failure shows the log and the fix (requirements.md:169).
- Setup shows progress as "step N of M" and is safe to run again after any step or failure (requirements.md:150; project.md NFR 3).
- `ng setup --check` only reports and writes nothing (requirements.md:97).
  So the boot never runs under `--check` or `ng doctor` (requirements.md:170).
- ng never installs anything on the Mac; setup looks and reports (requirements.md:153; memory note "never install software").
- Setup pulls images as one of its own fixes (requirements.md:154).
- Harnesses are optional; setup never starts a harness login by itself; harness checks are warnings (requirements.md:111).
- Agent kinds: worker (issue), named (no issue), orchestrator (epic), review (pull request) (requirements.md:24).
  A throwaway is not one of these four kinds.
- Named agents default to `sonnet` (requirements.md:48).
- Names derive from one naming function in `internal/ng`; a container name is `ng-42-api`, a role `ng_42_api` (requirements.md:15; CODING_STANDARDS.md, Input).
- Every container ng creates carries a label tying it to ng and to its agent (CODING_STANDARDS.md, Processes and Docker).
- Docker lists and inspects go through typed helpers parsing `--format '{{json .}}'`; existence is decided by a filtered list, never by error text (CODING_STANDARDS.md, Processes and Docker).
- Every process starts through `command.Runner` with the caller's context; arguments are separate values; a value that could start with `-` is validated (CODING_STANDARDS.md, Processes and Docker).
- Plan, then apply: snapshot (adapters read what exists), plan (pure function), apply (use case through adapters), under a per-agent lock; every action tolerates "already exists" and "already gone"; no rollback; a rerun finishes what is left (ARCHITECTURE.md, Plan, then apply).
- A use case never imports an adapter or another use case; it reaches both through interfaces it declares; `cmd/ng` wires them (ARCHITECTURE.md, The stack and Use cases).
  Consequence: `internal/setup` cannot call `internal/agent` directly.
- Exit codes: 0 success, 1 error, 2 ran but left work it could not do, 130 Ctrl-C (ARCHITECTURE.md, Errors).
- Nothing outside `internal/harness/claudecode` names Claude Code, its files or its flags; CI greps for it (requirements.md:42; scripts/check-seams.sh).
  So the Claude-specific boot edits (`~/.claude.json`, `settings.json`, `claude mcp add`) belong in that package, not in the generic boot.
- The harness interface covers install (Dockerfile fragment and version pin), auth, configure, command, and status (requirements.md:40).
- Status comes from Claude Code hooks, written as atomic files in the container (requirements.md:33).
- Prompts, PR templates and skills are files under `~/.config/ng/`; ng hard-codes no prompt text (requirements.md:34, 16; CODING_STANDARDS.md, Files and configuration).
- App definitions live in the repo under `.ng/apps/<name>/` (`app.toml`, optional `Dockerfile`, `setup.sh`), read from the branch the agent runs (requirements.md:13).
- Tests: `command.Runner` is the one fake seam; Docker-tagged tests run real Docker; a base-image shell test has its own tag; tests run under `-race` (requirements.md:194-196; CODING_STANDARDS.md, Testing).
- Isolation: an agent reaches only its own resources, verified by tests that try to cross (project.md NFR 2).
- Platform: macOS on Apple silicon, Docker Desktop, Linux is v2 (requirements.md:11).
  So the image is built for the host architecture only.
- Config: strict keys, comments kept, ng rewrites only keys it owns (requirements.md:182).
  A change that adds or changes a setting updates `skills/ng-setup/SKILL.md` in the same pull request (AGENTS.md, Rules).
- Free tiers only (project.md NFR 10).
- `ng update` rebuilds images (requirements.md:171).

## 3. CALL

- Throwaway kind: a named agent with a reserved name such as `setup`, no issue, no repo; say so in the grill's answer to Q1, since "throwaway" is not a kind.
- Base image: slim. Install only what the boot needs: tmux, socat, iptables, iproute2, jq, util-linux (setpriv), curl, ca-certificates, procps.
  pf's base (`agent/base/Dockerfile`) also installs gcc, libc6-dev, make, postgresql-client, gnupg, git, gh and lazygit, which only apps need.
  Measure the size before and after.
- Pins: base image by digest, not `debian:trixie-slim`; Claude Code and codegraph downloads verified by sha256 (requirements.md:28 says "pinned and checksummed"; pf checksums only lazygit).
  Tag images by a hash of their files, not `:dev` (pf `internal/agents/images.go`, `baseImage`).
- Token: passed by env name only.
  Requires a `command.Cmd` environment field, which the open GIT_DIR issue in docs/STATUS.md also needs; add it once and fix both.
- Token exposure: a value passed with `-e NAME` from the environment is visible to `docker inspect` on the Mac.
  This is what the settled env rule implies; note it in the security section of the PR, do not add a file to hide it.
- Throwaway gets only the Claude token, not the `gh auth` token, since it clones nothing.
- Firewall: built like pf's `init-firewall.sh`. It resolves every allowed host before changing rules, sets DROP first, and rejects the container's own networks, gateway, and private ranges. ip6 is blocked. Allowlist comes from `app.toml` services plus the hub address later; empty for the throwaway.
  Add a test that a container cannot reach a private address on the Docker network and cannot reach the Mac.
- Fail-closed boot: refuse to start if the firewall cannot be set, and check the SETPCAP bit first, as pf's `pf-agent-init` does.
- Launch detached (`docker run -d`) so the container outlives the ng process; the context only stops the `docker` client call.
- Agent runs Claude with permissions bypassed inside the container, as pf does; the container and firewall are the only confinement, so the bypass is acceptable only with the firewall test above.
- Limits on every agent container: `--pids-limit`, `--memory`, `--init`. pf sets none (only its proxy has `--read-only`, `internal/agents/proxy.go:58`).
  Try a read-only root filesystem with a writable home in the test; drop it if Claude will not boot.
- Progress lines: the plan's steps each print with elapsed time; the log is streamed under the step that produced it.
  Needs a streaming method on `command.Runner`; today it only returns captured output.
- Success signal: the check passes only when the throwaway's hook reports a status, never on a status the boot script writes itself (pf writes `done` for an unprompted Claude, `agent/base/pf-agent-start`).
- Name collisions: the plan's per-agent lock covers the throwaway name. Two `ng setup` runs wait on the lock; a second run never removes the first run's agent.
- Naming: the throwaway name must not look like an issue number or a name that holds an app name (pf `internal/agents/names.go` checks both).
- Speed: no clone, no codegraph, one write of the Claude config per boot instead of several `jq` passes and `claude mcp` calls.
  Set a boot target only after measuring the skeleton.
- Tests: fake `command.Runner` for the plan and boot, Docker-tagged test for real boot and removal, firewall test (Docker-tagged), and a second-run-plans-nothing test per ARCHITECTURE.md Testing.
  Golden files for the progress screen.
- Commands: the boot appears under `ng setup` only; `--check` and `--json` report the throwaway's check state without booting.

## 4. QUESTIONS

### Q1. What the throwaway agent is

The setup check has to boot one agent, but no document says what it is, what it runs, or when it goes.

| Option | What it does | Cost |
| --- | --- | --- |
| 1 ⭐ No-repo named agent `setup` on the ng-built image | Boots Claude with no prompt, proves the image, token, firewall and Claude start; removed when the run succeeds, kept when it fails | Seconds once the image exists; does not check any app |
| 2 Named agent `setupcheck` on the monorepo's default branch | Clones `northgain/monorepo`, runs the app's `.ng/apps/<app>/setup.sh`, starts its server, checks it answers | Minutes on first run; needs `.ng/apps/` (not written yet) and the `gh` token inside |
| 3 Option 1, kept until the next `ng setup` or `ng rm` | Same as 1, but a running token-holding container stays behind | Leftover container and Claude token in use |

- Example 1: `ng ls` shows `ng-setup` running, Claude idle, then the run removes it.
- Example 2: `ng-setupcheck-api` clones the monorepo and runs `.ng/apps/api/setup.sh` before the check passes.
- Example 3: after `ng setup`, `ng ls` still lists `ng-setup` with an open session.

Why 1: requirements.md:169 says "app set up and served", but no app definition exists yet, so option 2 cannot be built before `.ng/apps/` is.
Option 1 proves the chain in seconds; option 2 becomes the check once apps exist.
Until apps exist it conflicts with requirements.md:169; the grill should record the answer there.

pf did: option 2 with the fixed name `setupcheck` (`internal/agents/setuptest.go`).
It got wrong: a fixed name lets two runs remove each other's agent, and "success" accepted any status, including one the boot wrote itself.

### Q2. Where the agent image comes from

The image has to exist before the first boot, and its build is the slowest part of setup.

| Option | What it does | Cost |
| --- | --- | --- |
| 1 ⭐ Build locally from files embedded in the ng binary | Tagged by a hash of its files; base pinned by digest; every download checksummed | First `ng setup` spends minutes building; no registry, no storage quota |
| 2 Pull a prebuilt image from GitHub's registry | The release script builds and pushes it; pinned by digest | Needs a publish step and a registry account; GitHub's free plan has a small package quota, so a 1.5 GB image may not fit (verify before choosing) |
| 3 Pull a pinned base, build the thin layer locally | Base from the registry, ng files on top | Two sources to pin and trust |

- Example 1: `docker build -t ng-agent-base:<hash>` runs once and `ng update` rebuilds it.
- Example 2: `docker pull ghcr.io/northgain/ng-agent@sha256:<digest>` in setup's pull step.
- Example 3: `FROM ghcr.io/northgain/ng-base@sha256:<digest>` then a local layer.

Why 1: it adds no second trust root and no publish step, and it needs nothing the free plan limits.
Keep the base slim, or the build stays slow whichever option is picked.

pf did: built locally from embedded files, tagged `:dev`, base `debian:trixie-slim` unpinned, Claude fetched by `curl | bash`, codegraph by `curl | sh` from GitHub raw (`agent/base/Dockerfile`).
It got wrong: no digest or checksum on most downloads; a base rebuild rebuilds every app image (`internal/agents/images.go`, `ensureImages` seed); about 1.5 GB per image.

### Q3. Who boots the throwaway: setup directly, or the runner

`docs/STATUS.md` says the Mac-side `ng run` process "owns Docker", but setup cannot import the agent use case, so it needs another route.

| Option | What it does | Cost |
| --- | --- | --- |
| 1 ⭐ Setup calls the agent start use case through an interface setup declares; `cmd/ng` wires it | Same plan, apply and per-agent lock the runner uses; the runner later calls the same use case | The runner does not own that one boot until it exists |
| 2 Setup records a "run this agent" request and waits for the runner | The runner must be installed and running before setup can finish | Setup depends on a background service that may not be running |
| 3 Setup starts the runner's loop for one pass | Puts a long-running loop inside a setup step | Mixes a server loop into a one-off step |

- Example 1: `setup.Run` calls `s.Agents.Start(ctx, agent.StartInput{Name: "setup", Kind: named})`.
- Example 2: `ng setup` writes `runs/setup.json` and waits for `ng run` to pick it up.
- Example 3: `ng setup` calls `runner.Loop(ctx, once: true)`.

Why 1: the runner and its launchd service do not exist in the skeleton, and option 1 uses the exact plan and apply that the runner will later reuse.
It breaks "the runner owns Docker" only until the runner exists.

pf did: the throwaway ran through the `agents` package, called from the CLI (`internal/agents/setuptest.go`, `internal/cli/claude.go`).
It got wrong nothing here; the problem is that ng's layering forbids that shape.

### Q4. Does the skeleton need the hub, and how does ng know Claude is up

requirements.md:33 says status is "reported to the hub", but the hub is not in the skeleton and the throwaway has no issue to message about.

| Option | What it does | Cost |
| --- | --- | --- |
| 1 ⭐ No hub; the hook writes a status file in the container; ng reads it with one `docker exec` | Proves Claude's hook works; the hub later receives the same status | Setup reads one file, no network service |
| 2 Build a minimal hub first | Proves the hub's token and status path too | A second container, a token table and a database in the skeleton |
| 3 No status; ng waits a fixed time | Simplest code | Proves nothing about Claude |

- Example 1: the hook writes `working` to `/home/agent/.ng/status`; ng reads it and the check passes.
- Example 2: the hub stores a hashed token for `ng-setup` before the boot.
- Example 3: wait 20 seconds and check the container is still running.

Why 1: the hub adds a container, a token table and a database without changing what setup has to prove; the status file is what the hub will read later.

pf did: a status file written by Claude hooks plus a POST to the hub (`agent/base/pf-status`); the boot script also wrote `done` itself (`agent/base/pf-agent-start`).
It got wrong: the boot's own `done` counted as success.

### Q5. Where per-agent state lives before the hub exists

Desired state is meant to live in the hub (requirements.md:69), but the hub comes later and the skeleton still needs to find its agent again.

| Option | What it does | Cost |
| --- | --- | --- |
| 1 ⭐ Docker labels are the record | Name, app and kind are labels; the plan reads a filtered list each time | Nothing to migrate; labels cannot hold a desired state that differs from actual |
| 2 A SQLite file under `~/.local/share/ng/` | Holds desired state now; the hub takes it over later | A second source of truth to migrate |
| 3 One JSON file per agent under `~/.config/ng/agents/` | Easy to read | A user-editable file ng must never overwrite |

- Example 1: `docker ps --filter label=ng.agent=setup` finds the throwaway.
- Example 2: `~/.local/share/ng/state.db` row `setup, run`.
- Example 3: `~/.config/ng/agents/setup.json`.

Why 1: the throwaway is removed in the same run, so nothing needs remembering, and the snapshot the plan needs is already Docker state.
A file adds a second copy that the later hub must reconcile.

pf did: labels carry everything a restart needs (`internal/agents/start.go`, `ticketLabel`, `appLabel`).
It got wrong: some labels were not rewritten when an agent was replaced (docs/dev-cli-review.md, "Volume labels are not rewritten").

### Q6. What setup does when no harness is logged in

Harnesses are optional, so a setup run can reach the boot step with no Claude token, and the docs do not say what that step does.

| Option | What it does | Cost |
| --- | --- | --- |
| 1 ⭐ The boot check is open and printed as `✗ Throwaway agent`, with the fix `ng harness add claude-code`; no boot; exit 2 | Matches "ran, and left work it could not do" | The run ends with exit 2 until a harness is added |
| 2 Skip the boot with exit 0 and a warning, like other harness checks | Setup finishes cleanly | Hides that nothing was proven |
| 3 Refuse to finish until a harness is logged in | Every setup proves the boot | Breaks "harnesses are optional" (requirements.md:111) |

- Example 1: `✗ Throwaway agent` then `Fix: ng harness add claude-code`, exit 2.
- Example 2: `! Throwaway agent skipped: no harness`, exit 0.
- Example 3: `setup needs a harness before it can finish`, exit 1.

Why 1: exit 2 is the code the errors section reserves for work left undone, and the boot still gets its proof on the next run.
The same check covers Docker not running, with its fix.

pf did: setup asked for each secret in turn (`internal/setup/setup.go`, `askToken`).
It got wrong: it treated the Claude token as required for setup, which ng does not (requirements.md:111).

### Q7. Ctrl-C or a failed check during the throwaway

ARCHITECTURE.md says an interrupted run is left partly done, but a token-holding agent left running after Ctrl-C is not something the user asked for.

| Option | What it does | Cost |
| --- | --- | --- |
| 1 ⭐ Ctrl-C removes the throwaway and exits 130; a failed check keeps it so its log can be read, and prints the command that reads it | Stated as the one exception to "no rollback" | Cleanup must still run after Ctrl-C, with its own timeout |
| 2 Leave it; the next `ng setup` removes it | Matches ARCHITECTURE.md's "no rollback" literally | A token-holding container keeps running after Ctrl-C |
| 3 Remove on any failure, log included | Nothing left behind | The log that requirements.md:169 wants is gone |

- Example 1: Ctrl-C at "Starting ng-setup" removes `ng-setup` and exits 130; a failed check prints `ng agent logs setup`.
- Example 2: after Ctrl-C, `ng ls` shows `ng-setup` running until the next `ng setup`.
- Example 3: a failed check prints only `the throwaway's check failed`.

Why 1: requirements.md:169 says a failure shows the log, and a cancelled run should not leave a token in use.
This is an explicit exception to ARCHITECTURE.md, so the grill should record it.

pf did: an interrupted test removes its agent with a two-minute cleanup context that ignores cancellation (`internal/agents/setuptest.go`); a failure keeps the agent.
It got wrong: nothing; this is the behaviour to keep, but the docs do not say so.

### Q8. What "showing its progress" shows

requirements.md:169 says the log "streams with progress", and requirements.md:150 says "step 3 of 9"; the two are not the same thing.

| Option | What it does | Cost |
| --- | --- | --- |
| 1 ⭐ Step lines from the plan, each with elapsed time; the container's log lines stream under the step that made them | Shows both, as requirements.md:150 and 169 ask | Needs a streaming method on `command.Runner` |
| 2 Step lines only; the log printed only on failure | Quiet and short | Hides the boot's own output, the thing 169 names |
| 3 Raw container log only | No new step model | No "step 3 of 9"; hard to tell where a hang is |

- Example 1: `[4/6] Firewall applied (0.4 s)` then `  | Claude starting`.
- Example 2: `[4/6] Firewall applied (0.4 s)`; on failure the last 40 log lines print.
- Example 3: `Claude starting` with nothing else.

Why 1: it is the only option that meets both requirements, and the stream is needed anyway for `ng logs -f`.

pf did: a spinner per step (`internal/cli/cli.go`, `spinnerStep`) and a status file; no log stream.
It got wrong: the spinner shows only the step title, so a stall looks like progress.

### Q9. Whether tmux runs inside the container

Attach (requirements.md:4) and nudges (requirements.md:7, 55) both need a way to type into Claude; the choice sets how the skeleton is built.

| Option | What it does | Cost |
| --- | --- | --- |
| 1 ⭐ tmux runs Claude inside the container; attach is `docker exec -it ... tmux attach`; nudges use `send-keys` | Proven by pf; detach works; nudges are plain keys | tmux in the image; the wake path depends on tmux |
| 2 Claude is the container's main process; attach is `docker attach` | No tmux in the image | Cannot type into a running Claude, so nudges need another path |
| 3 Claude inside a Mac-side tmux session, attached with `tmux attach` | Works without a container tmux | Claude stops being in the sandbox's process tree; the Mac's tmux is then a dependency of attach |

- Example 1: `docker exec -it -u agent ng-setup tmux attach -t agent`.
- Example 2: `docker attach ng-setup`.
- Example 3: `tmux new-session -d -s ng-setup "docker exec -it ng-setup claude"`.

Why 1: it is what pf proved, and requirements.md:7 needs typed input to wake an agent.
Option 2 would need a new wake path before messaging works.

pf did: tmux in the container, `send-keys` for wake (`internal/agents/wake.go`).
It got wrong: nothing here; its floating-pane screen on the Mac is a different question and is dropped (requirements.md:205).

### Q10. Does setup check memory and disk now

requirements.md:152 says the Docker check looks for enough memory and disk; `internal/docker/probe.go` only checks that the daemon answers.

| Option | What it does | Cost |
| --- | --- | --- |
| 1 ⭐ Add memory and disk checks in the skeleton's pull request | Fails early, with the value seen, before a boot that would fail later | Two more Docker calls, parsed through the typed helper |
| 2 Defer to a later slice | Skeleton stays small | A failed boot shows a Docker error, not the cause |
| 3 Check only that the image exists | Cheapest | Says nothing about the machine |

- Example 1: `✗ Docker has 2 GB of memory; agents need 6 GB. Fix: raise it in Docker Desktop settings.`
- Example 2: setup proceeds; the boot fails with `Cannot allocate memory`.
- Example 3: `✓ Docker image ng-agent-base found`.

Why 1: the boot is the first thing that needs the memory, so the check belongs in front of it; the threshold must be a config key and SKILL.md must name it (AGENTS.md).

pf did: not checked by this scout; do not cite it for this question.

### Q11. Which harnesses the base image installs

requirements.md:40 says Claude Code is the only v1 harness; requirements.md:44-45 and 130 (dated 2026-12-16) make OpenCode a v1 harness. Line 40 is not marked superseded, and docs/project.md:57 still lists "a second harness" under Not in v1.

| Option | What it does | Cost |
| --- | --- | --- |
| 1 ⭐ Base image installs Claude Code only; each harness adds its own Dockerfile fragment when it is added | Keeps the skeleton on one harness; matches the per-harness install in requirements.md:40 | OpenCode's image layer is built when `ng harness add opencode` runs |
| 2 Base image installs both harnesses | One image for every harness | Bigger image; the skeleton carries OpenCode it does not test |
| 3 Base image installs none; every harness installs on first boot | Smallest base | Slowest first boot; a network install at every start |

- Example 1: `ng harness add opencode` rebuilds `ng-agent-opencode:<hash>` with its fragment.
- Example 2: `ng-agent-base:<hash>` contains `claude` and `opencode`.
- Example 3: the first boot runs `curl ... | sh` for each harness.

Why 1: it follows the per-harness fragment rule and keeps the boot fast; the docs must also mark requirements.md:40 superseded and fix project.md:57.

pf did: one harness, installed in the base image.
It got wrong: nothing; pf never had two.

## 5. Contradictions

- docs/requirements.md:40 (Claude Code is the only v1 harness) against requirements.md:44-45 and 130 (OpenCode is v1); project.md:57 still lists a second harness under Not in v1.
  Answer: Q11.
- docs/STATUS.md says the `ng run` process owns Docker; requirements.md:69 says the runner reconciles; setup cannot reach the runner through the layering rules.
  Answer: Q3.
- requirements.md:169 says ng verifies the app is set up and served; the skeleton has no app, so "served" has no meaning yet.
  Answer: Q1.
- ARCHITECTURE.md says an interrupted run is never rolled back; pf removes its test agent on interrupt, and requirements.md:107 says Ctrl-C undoes nothing in the setup menu.
  Answer: Q7.
- requirements.md:152 says the Docker check looks at memory and disk; `internal/docker/probe.go` checks only that the daemon answers.
  Answer: Q10.
- requirements.md:28 says the harness and codegraph are pinned and checksummed; pf's Dockerfile checksums only lazygit (`agent/base/Dockerfile`).
  Not a conflict between docs, so it is a CALL in section 3.

## 6. Terminology flags

- "setup" means `ng setup` (the command), an app's `setup.sh` (what the app does to get ready), and the setup check (the throwaway).
  Use "app setup" for `setup.sh` in the grill.
- "boot" and "start" are both used for starting an agent (requirements.md:169 "boots", 25 "start").
  Pick one for the code: `Start` for the use case, "boot" only in prose.
- "status" means Claude's hook state (requirements.md:33), the Project's Status field (requirements.md:10, 64), and the `✓` `✗` lines in the setup checklist.
- "base" means the shared agent image (pf `agent/base`) and a base branch (pf `PF_BASE`, stacked work, which ng does not have).
- "throwaway" is not an agent kind (requirements.md:24 lists four); it is a named agent with a reserved name.
- "served" means the app's server answers, not that Claude started; pf's check used the second meaning.
- "progress" means the step count (requirements.md:150) and the streamed log (requirements.md:169); Q8 separates them.
- "desired state" is used for the stored record (requirements.md:26, 69) and for the plan's target; say which one a sentence means.
