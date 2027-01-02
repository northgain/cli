# ng requirements

Date: 2026-12-15. Draft, to be grilled.
`ng` is NorthGain's engineering CLI.
It runs agents in a sandbox with a hub, and puts onboarding first.
Every line is `v1` or `v2`.

## Shape

- v1. Decided 2026-12-15: Go, the same language as the API. ng is process glue with no hot path, one toolchain and one house style for the monorepo and the CLI, and a static Linux hub binary is one `GOOS=linux`. Rust was considered and offers nothing here that outweighs those.
- v1. One binary, `ng`, macOS on Apple silicon, installed from a GitHub release with a checksum. Linux later only if a second machine needs it.
- ~~v1. One repo: `northgain/monorepo`. Apps are directories in it, not repos. An agent's checkout holds the whole stack.~~
  Superseded 2026-12-19 on Nick's call: ng works on any number of repos, and nothing in it is built for one monorepo. A monorepo is one repo among them, its apps directories in it.
- ~~v1. App definitions live in the repo under `.ng/apps/<name>/` (`app.toml`, optional `Dockerfile`, `setup.sh`), read from the branch the agent runs. Nothing is copied into `~/.config`.~~
  Superseded 2026-12-19: each app's own folder has a `.ng/` holding `app.toml`, its optional `Dockerfile` and `setup.sh`, and `services/<name>/` for each shared service it defines, read from the branch the agent runs. In a monorepo that is `apps/api/.ng/`; a repo of one app has it at its root. Nothing is copied into `~/.config`.
  Decided by Nick 2026-12-31 (on #245): `ng start` reads every `app.toml` from the mirror's default branch, the branch a new agent starts on since #191.
  Only the start that makes an agent reads it.
  Decided 2026-12-19: an app's `Dockerfile` starts `ARG BASE` then `FROM ${BASE}`, and never names ng. ng passes the agent's image as `BASE`, so the agent holds the code and every app's tools, and the same file builds the app for production with another `BASE`. Each app's `Dockerfile` builds on the one before, so one worker runs the whole stack. `FROM ng-base`, which a kind's `Dockerfile` uses, was too tight a coupling for apps.
  Decided 2026-12-19: a kind's `Dockerfile` follows the same rule, `ARG BASE` then `FROM ${BASE}`, so every `Dockerfile` ng loads has one rule. An agent's image is built in a chain, each layer passed to the next as `BASE`: `ng-base`, then the kind's `Dockerfile`, then each app's. The kind comes first because it is fixed when the agent is made, and the apps come from the branch.
- v1. A ticket is a GitHub issue number. Branches are `<number>-<slug>` (superseded 2026-12-20 on #112: the tracker's script names the branch), GitHub's own default, created with `gh issue develop` so the branch is linked on the issue's Development panel. The pattern is `branch` in `config.toml`. Container, role and volume names derive from the number and the app: `ng-42-api`, role `ng_42_api`.
- v1. Settings in `~/.config/ng/config.toml`, strict, never rewritten by ng except keys ng owns, comments preserved.
- v1. Secrets in the macOS Keychain only. Decided 2026-12-15: ng's own secrets are one per harness, each in its own Keychain entry keyed by the harness. v1 has one harness, so one secret: the Claude token. GitHub comes from `gh auth`.
  Changed 2026-12-16: a harness has zero or more credentials, one per model provider, each in its own Keychain entry keyed by harness and provider.
  OpenCode signs in once per provider, so one secret per harness does not hold. Claude Code has exactly one.
- v1. Decided 2026-12-15: ng reaches the Keychain through its own adapter in `internal/keychain`, which runs `/usr/bin/security -i` through `command.Runner` with the secret on stdin. No module and no cgo. A value too large for one entry fails with a clear error; there is no chunking. The adapter is the only code that knows how the Keychain is reached, behind a get, set and delete interface its users declare, so moving to `go-keyring` later replaces one package.
- v1. Decided 2026-12-15: an agent container holds the user's own `gh auth` token, passed by env name and never argv. No fine-grained token and no second secret. The exposure is accepted on purpose: an agent can act as the user on GitHub.

## Agents

- ~~v1. Kinds: worker (issue), named (no issue), orchestrator (epic), review (pull request).~~
  Superseded 2026-12-17: a kind is a role, such as worker, griller or researcher, started with `ng start <kind> <issue-or-name>`. Any kind takes an issue or just a name. Each kind is a folder `~/.config/ng/agents/<kind>/` holding `agent.toml`, its prompt, and an optional `Dockerfile` that starts `FROM ng-base`. ng owns `ng-base`, which holds the sandbox, the boot script and the harness, and is built from files inside ng so its fixes always reach the user.
  Decided 2026-12-17: `ng setup` writes the `worker` kind's `agent.toml` and `prompt.md` when they are missing. ng carries the hash of every text it ever shipped for a kind file: a copy that matches an older text was never edited, so `ng setup` replaces it with the current text and says so, and `--check` reports it as outdated. Any other copy is the user's and is never overwritten, and ng says nothing when its own text has changed since the edit. `agent.toml` holds `description` only and is read strictly.
  Decided 2026-12-22 (on #129): `ng setup` no longer writes the `worker` kind's `prompt.md`; the prompt built into ng is the default, and a Mac file exists only when the user makes one. `ng setup` removes a copy an older ng wrote that the user never edited, and says so, so it never hides the built-in prompt.
  Decided 2026-12-22 (on #129): a repo or an app may ship all of a kind's files, `prompt.md`, `agent.toml` and `Dockerfile`, in `.ng/agents/<kind>/`. Each file is looked up on its own: the app's, then the repo root's, then the Mac's, then the one built into ng. The repo is the one the agent clones, and the app counts only when the tracker file that defines the ticket's prefix is in that app of that repo. Files are read from the mirror's default branch. An agent on a name has no repo, so it starts at the Mac's. #129 does `prompt.md`, #134 `agent.toml` and kinds of a repo's own, #135 the `Dockerfile`.
  Decided 2026-12-22 (on #134): `ng setup` no longer writes the `worker` kind's `agent.toml` either; it is built into ng, as the prompt is, and `ng setup` removes a copy the user never edited. ng writes no kind file.
  Decided 2026-12-22 (on #134): a kind exists when this Mac has its folder, ng has it built in, or, for an agent on a ticket, the app or the root of the repo it clones holds its `agent.toml` or `prompt.md`. `agent.toml` is optional. The nearest one is read strictly wherever it is, and a bad one stops the start of a new agent, naming its file. A kind found nowhere names every folder ng looked in.
  Decided 2026-12-22 (on #134): an `agent.toml` and a tracker settings file are at most 4 KiB, since a repo may ship either and decoding a larger one could take gigabytes of the Mac's memory.
  Decided 2026-12-22 (on #135): `ng start` takes a kind's `Dockerfile` from the app's folder of the kind, then the repo root's, then the Mac's, and builds the image from the folder it found it in, without asking. Every file of that folder reaches the build and is part of the image's tag, so a change to any of them, the prompt included, builds a new image. A repo's folder is read from its mirror's default branch.
  Decided 2026-12-22 (on #135): the folder has no size limit, as Docker sets none, though ng holds it in memory. A script keeps its execute bit, and a link is refused by name. `skills/ng-setup/SKILL.md` says what else ng does with the folder.
  Still true: Decided 2026-12-15: every worker runs the full stack from its own checkout, exactly what `ng dev` runs on the Mac, as the app definitions describe it. No server-only copies, no per-issue choice of apps. Trimming by label is a v2 option if memory ever hurts.
- v1. Commands: `start`, `stop`, `new`, `review`, `attach`, `ls`, `status`, `logs`, `exec`, `diff`, `rm`, and `down` / `up` for stop everything and resume.
  Decided 2026-12-22 (on #140): there is no `ng watch`; the screen `ng` opens replaces it.
- v1. Every agent has a desired state (run, stop, remove) and an actual state (starting, running, stopped, failed). `ng ls` shows both and why they differ. `ng start`, `ng stop` and `ng rm` set desired state for an agent or a whole epic, and the runner acts within seconds. Stop keeps the container, so Claude resumes its conversation on the next start.
- v1. An agent the user started or stopped by hand is left alone by the scheduler, and `ng status` says so.
- v1. Sandbox: cap-drop ALL plus the four boot caps, no-new-privileges, firewall applied as root then every capability dropped, fail-closed boot, no Docker socket, every exec as `agent`, secrets by env name never argv, the harness and codegraph pinned and checksummed.
  Decided 2026-12-18: the container also gets `KILL`, which only its init keeps, so a stop reaches the agent's session and the container exits cleanly. Without it the init cannot signal the agent's user, and every `ng stop` ended with an error.
- v1. Firewall allows public internet plus listed services. An outbound allowlist through a proxy is v2.
  Decided 2026-12-18: agents run on one network ng creates, named `ng` and labelled as ng's, never Docker's default, so names are looked up through Docker's resolver on the container's loopback. Boot refuses to start when a name server is not on the loopback. Agents stay apart because each firewall refuses its own network.
  Decided 2026-12-18: boot seals the container, then waits with no capabilities for the harness, which ng starts in tmux session `agent`. When that session ends the container stops, so a running container always means a running harness. `ng start` boots it again and resumes the conversation.
  Decided 2026-12-18: `ng-base` is built for Apple silicon only in v1, because each harness download is pinned for arm64. On an Intel Mac ng says so plainly.
  Decided 2026-12-18: `ng start` takes a per-agent operating-system lock without waiting. A second start of the same agent while one runs stops at once and says another ng is changing it. A crash leaves no lock behind.
  Decided 2026-12-18: `ng start` waits `[agents] ready_seconds` for the harness, default 120, a key ng does not write into `config.toml`. On a timeout it keeps the container and shows the harness's screen.
  Decided 2026-12-18: `ng start` on a stopped agent starts its container and resumes its harness, moved from #81 into #79 because quitting the harness already stops the container.
  Decided 2026-12-18: `ng start` refuses a harness with no stored login of the right shape before it creates anything, with the fix `ng harness login <harness>`.
  Decided 2026-12-18: `ng rm` on a running agent asks first, then stops and removes it. The question says its conversation and any work it has not pushed are lost. `--yes` skips the question, and with no terminal and no `--yes` it exits 2.
  Decided 2026-12-18: an end-of-life cleanup before `ng rm`, such as an agent checking its brain card, waits for the brain work and is not part of #81.
  Decided 2026-12-19: a kind's `Dockerfile` is trusted fully, at the user's own risk. ng does not force its boot script or user on a kind's image, so a `Dockerfile` that sets its own `ENTRYPOINT` or `USER` skips the firewall and keeps the boot capabilities. `skills/ng-setup/SKILL.md` says so.
- v1. Shared `ng-postgres` 17 and `ng-redis` 7 with a role, database and ACL user per agent, admin only through `docker exec`, superuser refused over the network. No OpenSearch.
  Being ideated 2026-12-19, not yet shaped: a shared service is one Docker image, described as data and answering ng's commands, so a new service needs no new ng. No service is hard-coded.
  Decided 2026-12-19: a service's name carries its version, such as `postgres-18`, and a new version is a new service with its own data, so an app can use both while it moves over. An agent's data never moves between versions; it starts fresh.
  Decided 2026-12-19: ng defines only a service interface, a fixed set of commands. Each service image carries its own program that answers them, and ng runs it inside the service's container. ng never knows what Postgres, Redis or any other service is, so a new service such as Elasticsearch needs only an image that answers the commands.
  Decided 2026-12-19: the service interface starts with three commands: `ready` says it can take work, `add-agent <name>` gives an agent its own space and prints how to connect, and `remove-agent <name>` deletes that space. Postgres, Redis, Elasticsearch and a mail catcher all fit them; Redis and Elasticsearch also print a key or index prefix.
  Decided 2026-12-19: a service is a folder, `.ng/services/<name>/`, holding `service.toml`, which names a stock image such as `postgres:18-alpine`, and `ng-service`, a plain `sh` script that answers the interface. ng copies the script into the stock container when it starts it, so no image is built for ng.
  Decided 2026-12-19: two apps may define the same service. When the copies are identical ng runs one; when they differ ng refuses to start and names both files. `ng check` runs from any folder, finds every `.ng/` in it and below it, and reports services whose copies differ. It is the place for other repo checks later.
  Superseded 2026-12-31 on Nick's call (on #107): two copies of a service are identical when their folders hold the same files, byte for byte, so `ng-service` counts as much as `service.toml`.
  A file's mode, such as its execute bit, is not compared.
  Decided by Nick 2026-12-31 (on #107): `ng check` compares copies as `ng service start` does: the image and ports `service.toml` names, in order, however the file is laid out, and the bytes of `ng-service`.
  No other file of a copy is compared, so a check says exactly what a start refuses.
  A copy `ng service start` cannot read, a `service.toml` it refuses or a missing `ng-service`, fails its service.
  Decided by Nick 2026-12-31 (on #107): `ng check` reports one failure for each service whose copies differ.
  It groups the copies that are alike and names every folder of every group, so three copies are never reported pair by pair.
  Decided by Nick 2026-12-31 (on #107): `ng check` follows no link, and leaves out every hidden folder but `.ng` and every dependency folder: `node_modules`, `vendor`, `bower_components` and `__pycache__`, the last three named by the worker and approved with the plan.
  Superseded 2026-12-31 on Nick's call (on #107), since comparing settings means reading them as a start does: `ng check` compares copies only, and does not check what a `service.toml` says.
  Checking each service's settings is a check of its own, later.
  Decided 2026-12-31 (on #107), approved by Nick with the plan: `ng check` also reports a tracker prefix two files define, by the rule `ng start` refuses it with.
  A checkout is the nearest folder at or below where `ng check` runs that holds `.git`, or that folder itself, and every place is named from there.
  Decided 2026-12-31 (on #107), approved by Nick with the plan: a folder `ng check` cannot read, or a file over 1 MiB in a `.ng`, is a warning that names it.
  The check goes on, and exits 0 when nothing else fails.
  Decided 2026-12-31 (on #107), approved by Nick with the plan: a folder holds a service only when it holds a `service.toml`, as #105 defined, so a folder without one is not compared.
  Decided by Nick 2026-12-31 (on #107): two checkouts of one repo, such as a second clone or a worktree, are one repo for the prefix check.
  `ng check` reads each checkout's origin, and keeps the tracker files of the first checkout of each repo by folder, among those that hold any, as `ng start` reads one copy of a repo.
  A checkout with no origin ng can read is a repo of its own, and when git could not tell, `ng check` warns of it and exits 0.
  Decided by Nick 2026-12-31 (on #107): `ng check` and `ng service` read every folder inside a `.ng`, hidden and dependency folders included, since a tracker's folder may have any name a tracker can have, such as `vendor`.
  Superseded 2026-12-31 on Nick's call (on #107), since only `service.toml` and `ng-service` are compared: Finder's `.DS_Store` is left out of a copy, as it is left out of a kind's image.
  Every other file is compared.
  Decided by Nick 2026-12-31 (on #107): `ng check` warns of each place it could not read in or as a `.ng`, and of every other place in one line that counts them and names the first, so a run from `~` stays readable.
  Decided 2026-12-19: `ng start` starts each service the agent's apps use when it is not running, waits for `ready`, and uses one that already runs. It is a step of the start's plan.
  Decided 2026-12-19: a service never stops by itself; it runs until the user stops it, so the next agent starts fast. `ng service start`, `ng service stop` and `ng service restart` take a service's name.
  Decided 2026-12-19: `ng service stop` on a service running agents use asks first and names them, like `ng rm` on a running agent. `--yes` skips the question, and with no terminal and no `--yes` it exits 2.
  Decided 2026-12-19: a service's data lives in a Docker volume ng labels as the service's, so it outlasts the container. Stopping or restarting a service keeps every agent's data.
  Decided 2026-12-19: an agent's firewall still refuses every private address, except each service its apps use, on the ports its `service.toml` lists. Agents stay apart, and reach only their own services.
  Decided 2026-12-19: `ng rm` runs `remove-agent` on each service the agent used. A service that is stopped is started just long enough to remove the agent's space, then stopped again.
  Decided 2026-12-19: an app's `app.toml` names each service it uses and the environment variable that service's connection goes in, such as `postgres-18` in `DATABASE_URL` and `postgres-19` in `NEXT_DATABASE_URL`.
  Decided 2026-12-19: `add-agent` prints one fixed JSON shape: `values`, a map whose names the service picks, such as `url` and `prefix`, and `secret`, the names of the values that hold a password. ng never shows a secret value in output, logs, errors or labels, and hands it to the agent only by environment variable.
  Decided 2026-12-19: an app maps each value it needs to its own variable, in a table per service: `[services.redis-8]` with `url = "REDIS_URL"` and `prefix = "CACHE_PREFIX"`. A value the app does not map is left out, and a name the service did not print is an error.
  Decided 2026-12-30 (on #105): a service's name is lowercase words joined by dashes, ending in `-<number>`, its version, and at most 40 characters, such as `postgres-18` or `mail-catcher-1`. A name in any other shape is refused.
  Decided 2026-12-30 (on #105): `service.toml` holds `image` and `ports`, read strictly. `ports` is required: at least one whole number from 1 to 65535, with no repeats.
  Decided 2026-12-30 (on #105): each variable an app maps a value to is a variable's name, `[A-Za-z_][A-Za-z0-9_]*`, and two values never share one. A clash with a variable ng sets itself, such as `GH_TOKEN`, is checked once services reach agents.
  Decided by Nick 2026-12-31 (on #106): `ng service start` and `ng service restart` look for `.ng/services/<name>/` in the folder they run in and every folder below it. A monorepo can define each service once, in its root's `.ng/services/`, and each app names those it uses in `app.toml`.
  Superseded 2026-12-31 on Nick's call (on #107), since `ng service` now finds copies as `ng check` does: that search never looks in Git's folder or in `node_modules`, which hold no app's `.ng` and can be large.
  Decided by Nick 2026-12-31 (on #107): `ng service start`, `ng service restart` and `ng check` find and read a service's copies with one reader, so a check says exactly what a start refuses.
  They leave out the folders `ng check` leaves out, follow no link, and refuse an `ng-service` larger than 64 KiB.
  A start refuses copies when one cannot be used, when a place it could not read may hide one, or when they differ, in the words `ng check` fails the service with.
  Decided by Nick 2026-12-31 (on #106): which agents use a service is a label on each agent's container, `ng.uses.<name>`, which `ng service stop` reads. The slice that starts services for agents sets it. Its name was superseded the same day, on #246.
  Decided by Nick 2026-12-31 (on #106): a service has one labelled volume for each folder its stock image declares for its data, and none when it declares none. This refines the 2026-12-19 line: volumes, not one volume. A volume for a folder a newer image no longer declares is kept.
  Decided by Nick 2026-12-31 (on #106): a stopped service whose image or ports changed in `service.toml` is made again by its next start or restart, and keeps its data in its volumes. A running one is left as it is, with a warning that a restart applies the change.
  Decided by Nick 2026-12-31 (on #106): ng does not reserve agent names. An agent named `service-<name>` has the container a service of that name would have, and whichever comes second fails with Docker's own error.
  Decided by Nick 2026-12-31 (on #106): a service's container keeps Docker's default capabilities and has no memory or process limit in v1. Dropping `NET_RAW`, or all but what stock entrypoints need, and bounding it are #237, `v2`.
  Decided by Nick 2026-12-31 (on #106): settings a stock image needs to start, such as Postgres's password, are #238, `v1`, a slice of their own; #106's `docker` test uses Redis until then.
  Decided by Nick 2026-12-31 (on #104): each repo has its own services. ng names a service's container and volumes for the repo's owner and name as well as the service, such as `ng-service-northgain-monorepo-postgres-18`, so two repos may each define `postgres-18` and run two. The folder and `app.toml` keep the short name. This supersedes one container per service on the Mac; two apps of one repo still share one, and their copies must still be identical.
  Decided by Nick 2026-12-31 (on #104): `ng service start`, `stop` and `restart` act on the repo of the folder they run in, and `--repo <owner>/<name>` names another. Outside a repo and without `--repo`, they refuse and list the repos running that service.
  Decided by Nick 2026-12-31 (on #246): `ng service start` and `ng service restart` with `--repo` read the service from a checkout of that repo in or below the folder they run in, and refuse when there is none. They never read ng's mirror.
  Decided by Nick 2026-12-31 (on #246): `ng service stop` with a `--repo` that has no container of the service refuses, and lists the repos running it, so a mistyped repo never looks like a stop.
  Decided by Nick 2026-12-31 (on #246): a container's name of more than 63 characters, the most a container can be reached by, has its repo cut and 8 hex digits of a hash of the whole repo put after it. Only a name that long changes, and the service's own name is kept whole.
  Decided by Nick 2026-12-31 (on #246): nothing is done about containers and volumes made under the names before this, since no one had started a service.
  Chosen in the pull request for #246: `ng check` compares the copies of each repo apart, as a start does, and names the repo only when two define a service of one name. A checkout with no origin that names a repo is a repo of its own.
  Chosen in the pull request for #246: the question `ng service stop` and `ng service restart` ask names the repo, as in "Stop postgres-18 of northgain/monorepo?".
  Chosen in the pull request for #246: the label `ng.service-repo` holds the repo's host, owner and name, and the label on an agent that uses a service is `ng.uses.<host>/<owner>/<name>/<service>`, which supersedes `ng.uses.<name>`.
  Chosen in the pull request for #246: two services can come to one container name, as `api-postgres-18` of `a/b` and `postgres-18` of `a/b-api` do. The second is refused, naming the first, and their volumes never share a name. A stop of the second finds nothing to stop, and leaves the first running.
  Chosen in the pull request for #246: what a start, stop or restart says it did names the repo, and an empty `--repo` is misuse.
  Decided by Nick 2026-12-31 (on #104): an agent gets every service that any app of its repo names in `app.toml`, whatever its ticket is about.
  Decided by Nick 2026-12-31 (on #104): when two apps put different values in one variable, `ng start` refuses and names both `app.toml` files. Two apps that map the same value of the same service to one variable share it.
  Decided by Nick 2026-12-31 (on #245): an agent that clones several repos gets the services of every one of them, not only its main repo's, and each repo's are kept apart.
  Two apps clash only within one repo.
  Two repos may both use `DATABASE_URL`, and each repo's code reaches its own service; #108 decides how.
  Decided by Nick 2026-12-31 (on #245): a mistake in any cloned repo's `app.toml` refuses a new agent's start, though the start gives no services until #108.
  Decided by Nick 2026-12-31 (on #245): an `app.toml` in a folder `ng check` leaves out, such as `vendor`, is not read.
  `ng check` reports the mistakes `ng start` would refuse in a ticket of its own, #251.
  Chosen in the pull request for #245: an `app.toml` that is a link is refused, naming it, since passing over it would lose the app's services without a word.
  A start reports every `app.toml` it cannot use, and every clash, in one run.
  Decided by Nick 2026-12-31 (on #104): `service.toml` has an `[env]` table of the variables the service's container starts with. Its values are plain text in the repo, an admin password included, because services are for local development: ng neither generates nor stores one. So agents are kept out of each other's data by accident, not against one that uses the admin password; a service's script may refuse admin logins over the network.
- v1. `ng-proxy` on 127.0.0.1 with `http://<app>.<id>.ng.localhost:<port>`, two-port trust model, same URL works inside the container.
- v1. Mirror clone with `--reference --dissociate`, idempotent boot script, `--continue` on restart, supervised dev server with backoff, seed once.
  Decided 2026-12-19: ng mounts the repo's mirror into the agent read-only. Boot clones from it, then fetches the newest commits from the remote with the user's `gh` token, so a clone takes seconds and the agent cannot write to the mirror.
  Decided 2026-12-19: the agent starts on the ticket's branch when the remote has it, so a restarted or replaced agent picks up pushed work, and otherwise on a new branch from the default branch. Superseded 2026-12-30 (on #191), below.
  Decided 2026-12-21 (on #114): the clone is its own step of the start's plan, run as the agent after the sandbox is sealed and before the harness starts afresh, so it shows in the start's progress and has its own time limit. A start of an agent whose harness came up never runs it; a start of one whose harness never came up finishes a clone an earlier start left undone.
  Decided 2026-12-28 (on #164): an agent that clones a repo commits with the name and email of the Mac's global git config. Every start of it sets them in the agent's global git config with `git config --global`, after the sandbox is sealed, so an agent made before this gets them at its next start. A start is refused before anything is made when the Mac has no name or no email, and the fix is the `git config --global` command to run. (Amended 2026-12-29 below: the `[git]` table of `config.toml` comes first, and the fix also offers it.)
  Decided 2026-12-28 (on #164): `gh` is in this repo's own worker image, `.ng/agents/worker/Dockerfile`, pinned with a sha256 for each of `amd64` and `arm64`, and not in `ng-base`, which is for every repo whatever its host.
  Decided 2026-12-29 (on #164): the `[git]` table of `config.toml` may set `name` and `email`, which an agent commits with before the Mac's global git config, the fallback.
  Decided 2026-12-29 (on #164): each key falls back on its own, so the `[git]` table may give only one and the Mac's global git config gives the other.
  Decided 2026-12-29 (on #164): the Mac's git config is not read when the table gives both.
  Decided 2026-12-29 (on #164): a value with a control character is refused, from either source.
  Decided 2026-12-29 (on #164): a start of an agent that is already running is refused like any other when no name or email is found, and the agent keeps running.
  Decided 2026-12-29 (on #164): the fix of a start refused for no name or email is the `git config --global` command, or the key to set under `[git]` in `config.toml`.
  Decided 2026-12-21: an app that needs another repo's app, such as a frontend calling an API, gets that app inside its own sandbox. ng clones the other repo too, on the branch of the same name when its remote has one and otherwise its default branch, installs what it needs and runs it. Agents stay apart, and one agent can change both repos. Not shaped yet: #127.
  Decided 2026-12-29 (on #177): a new agent clones every repo `config.toml` lists, on a ticket or on a name, unless the user picks some, in the screen's `N` form or with `ng start --repo`, or none, with `--no-repo`. One agent holds them all, never one agent for each repo.
  Decided 2026-12-29 (on #177): a ticket's own repo is always cloned, whatever is picked.
  Decided 2026-12-29 (on #177): an agent's main repo is its ticket's, or the only one it clones, and its harness starts there. An agent on a name with several repos has none, and its harness starts in the folder above them.
  Changed 2026-12-30 (on #179): an agent on a name with several repos has a main repo when the user picks one.
  Decided 2026-12-30 (on #177): a kind's files come from the main repo, for an agent on a name too, in place of the rule of #129 and #134 that it has no repo. With no main repo they come from the Mac, then ng.
  Decided 2026-12-29 (on #177): every repo of an agent is on one branch, the ticket's or one named for the agent: the remote's when that repo has it, otherwise new from its default branch. Superseded 2026-12-30 (on #191), below.
  Decided 2026-12-30 (on #191, Nick): every new agent, on a ticket or a name, clones each repo on its default branch at the remote's latest commit, with no other local branch, and ng makes no branch, locally or on the remote. A branch ng named ignored the repo's own rules for branch names, so the agent makes its own, by its repo's `AGENTS.md`. Accepted cost: an agent made again on a ticket no longer finds the ticket's pushed branch by itself.
  Decided 2026-12-30 (on #191): the prompt placeholders `{{.Branch}}` and `{{.Ticket.Branch}}` are gone, and a prompt that uses one is refused. ng no longer writes the `ng.branch` label, and still reads an agent made before.
  Decided 2026-12-30 (on #177): an agent keeps the repos it started with, as it keeps its harness and model.
  Decided 2026-12-30 (on #177): repos on different servers are refused in one agent, since it holds one git token. More than one server waits for #165.
  Decided 2026-12-30 (on #179): the user may pick the main repo of an agent on a name with several repos, in the screen's `N` form or with `ng start --main <repo>`.
  Decided 2026-12-30 (on #179): its `Dockerfile` wins; the repos' `Dockerfile`s are never merged or built on one another.
  Decided 2026-12-30 (on #179): the form shows a `Main repo` field only for a name with two or more repos ticked, choosing with ←→ among those ticked, and it is none until the user picks one.
  Decided 2026-12-30 (on #179): `--main` names one of the repos the agent clones, as `--repo` names it, and is refused on a ticket, whose repo is always its main repo.
  Decided 2026-12-30 (on #179): with a main repo the harness starts in its clone, and the kind's `prompt.md` and `agent.toml` come from it too, as for a ticket's repo.
  Decided 2026-12-30 (on #179): an agent keeps its main repo, which the container's `ng.main` label records; a start that names another is refused, saying to remove the agent and start it again.
  Decided 2026-12-30 (on #179): a container with no `ng.main` label has none.
  Decided 2026-12-30 (on #180): `default_repos = ["cli"]`, top level in `config.toml`, names the repos a new agent clones when none is picked, each named as `--repo` names it. Left out, every listed repo is the default, as before; `[]` means none. Those it names start ticked in the screen's `N` form, and the others are listed unticked.
  Decided 2026-12-30 (on #180): `--repo` and `--no-repo` override `default_repos`, and `ng start --all-repos` picks every listed repo; only one of the three may be given. A ticket's own repo is cloned whatever `default_repos` says.
  Decided 2026-12-30 (on #180): a `default_repos` name that is no listed repo, or that fits more than one, is refused with its fix before anything is made, and only when a start leans on `default_repos`: `--repo`, `--no-repo` and `--all-repos` get round a bad one, and the screen's form warns of it without refusing.
  Decided 2026-12-30 (on #180): `ng start --all-repos` on an agent that exists is never refused and changes nothing, as a restart with no repo flag; the agent keeps the repos it started with.
- v1. Status: working, blocked with the question, waiting, done. Atomic files in the container, reported to the hub. Decided 2026-12-22 (#139): it comes from the harness's own signal, not from hooks.
- v1. Agents get the repo's own `CLAUDE.md`, skills and agents from their checkout, plus the prompts, skills and rules from `~/.config/ng/` (see Configuration). ng hard-codes no prompt text.
- v1. Worker opens a draft pull request with the title format, body template and labels from `~/.config/ng/pr/`, and links the issue with a closing keyword.
  Decided 2026-12-19: the pull request's body comes from the repo's own `.github/pull_request_template.md`, not from `~/.config/ng/pr/`. ng carries no template.
  Decided 2026-12-19: the title format and labels are the repo's own rules, which the agent reads in the repo's `AGENTS.md`. ng has no `~/.config/ng/pr/`.
  Decided 2026-12-19: the tracker's `get` also prints the text that closes the ticket on merge, such as `Closes #42` for GitHub, or nothing for a tracker that links by branch name, as Linear does. The agent puts it in the pull request's body, and ng never knows a tracker's closing rule.
  Decided 2026-12-19: `ng start <kind> <target>` treats `<prefix>-<number>` as a ticket when a tracker defines the prefix, and anything else as a name. A new name in a ticket's shape is refused (superseded 2026-12-21 on #113: nothing is refused; a defined prefix and an issue number is a ticket, and the worker soon shows whether the ticket exists). The agent's labels record whether it was started on a ticket or a name, so an agent named `web-1` keeps working as a name after a repo defines the prefix `web`.
  Decided 2026-12-21 (on #113): ng runs the tracker's `get` and `start` only for a start that creates a new agent. A restart or a second run leaves the tracker alone (superseded in part 2026-12-21 on #115: a restart of an agent on a ticket whose harness never came up runs `get` again, to fill its prompt, and `start` once the agent is ready, since its first start ended before the tracker was told).
  Decided 2026-12-21 (on #131, superseding the rule above for `start`): any start of an agent on a ticket whose login check passes runs `start` when no earlier start told the tracker, and never again once one did. A start whose login check fails never runs it.
  Decided 2026-12-21 (on #131): whether the tracker was told is a file in the agent's container, `/var/lib/ng/ticket-started`, beside the harness's status. It survives stops and restarts and goes with `ng rm`, so a new agent on the same ticket tells the tracker again. An agent made before this records nothing, so its next start tells the tracker once more.
  Decided 2026-12-21 (on #131): a start that reads the ticket only to tell its tracker skips `get`, and a tracker it cannot find, or cannot tell, only warns, as do tracker files it cannot read. The agent works whatever the tracker shows, and the next start tries again.
  Decided 2026-12-21 (on #113): `get` runs before anything is built, so a ticket the tracker cannot give changes nothing. `start` runs once the agent is ready and its login accepted, so a failed or cancelled start never marks the ticket begun.
  Decided 2026-12-21 (on #113): before a new agent whose target has a ticket's shape, ng fetches each listed repo's mirror, so a prefix pushed minutes ago is known (superseded in part 2026-12-21 on #115: also before that restart's `get`).
  Decided 2026-12-21 (on #113): a mirror ng cannot fetch, as offline, is read as it was last fetched, with a warning. A mirror that is missing or broken, or whose tracker files cannot be read, refuses every new target in a ticket's shape, with a fix, since it may be that repo's ticket and a repo's file beats the Mac's.
  Decided 2026-12-21 (on #113): `ng ls` has a TICKET column holding the ticket, or `-` for an agent started on a name, and `--json` carries the same field. It shows no title, so `ng ls` never asks a tracker.
- v1. Decided 2026-12-22 (feature #139): `ng` with nothing after it opens one screen that lists every agent and what it is doing, says at once which one has a question, and lets the user type to any of them beside the list. This replaces "No TUI beyond a list" in the brief, and moves the screen and file drops from v2 to v1.
  Decided 2026-12-22 (#139): ng draws the live session inside its own screen with a terminal emulator, `charm.land/cvt`, and uses no tmux on the Mac. A tmux screen needs tmux 3.8 and cannot be tested in CI. ADR 0010 has the measurements.
  Decided 2026-12-22 (#139): an agent's status comes from the harness's own signal, OSC 7501, never from a guess at what its screen shows. Hooks are used only for a harness that does not send it.
  Decided 2026-12-22 (#139): tmux stays in the container, because it keeps the harness running after a detach. It hides the signal from Claude Code, so a helper between tmux and the harness answers for it.
  Decided 2026-12-22 (on #141): the helper is Go source inside ng, compiled in a build stage of `ng-base`, so a plain `go run` or `go build` of ng still carries it and the finished image holds no Go. A ready-made Linux binary packed into ng would be left out by a plain `go build`.
  Decided 2026-12-22 (on #141): an agent that has not worked yet is waiting, and one that finished is done. Done stays until the agent works again; opening the agent never changes it.
  Decided 2026-12-22 (on #141): an agent whose error someone cleared, as with `/clear`, is waiting again.
  Decided 2026-12-22 (on #141): an agent whose harness reports an error, such as a usage limit, is blocked, with the error where the question goes, since it stays there until someone steps in. ng keeps which of the two it is, because the screen words them differently. Failed still means only that the container ended with an error.
  Decided 2026-12-22 (on #141): the status is saved in `/var/lib/ng-activity/activity`, and not in the agent's home, since it is about the container and not the user's work. It has a folder of its own because each change replaces the file, and `ng start` copies the folder of the ready file whole. Only done outlives a restart.
  Decided 2026-12-22 (on #141): `ng ls` reads that one file, up to 16 KB of it and for at most 5 seconds an agent, because an agent can write a file so large that copying it hangs Docker. When one cannot be read, ng lists the containers once more, for at most another 5 seconds, so an agent that stopped or was removed meanwhile is shown as it is now, or left out.
  Decided 2026-12-22 (on #141): `ng ls` shows the status in place of running, with the question or the error on the line below, and its `--json` carries `state`, `blocked_on` and `message`, and a `diagnostic` when ng could not read the status, which leaves the agent running and the exit code 0. An agent that signals nothing, or was made before this, shows running.
  Found 2026-12-22 (on #141): the pinned Claude Code signals its question and its errors. The pinned OpenCode signals a fixed "Input needs response" in place of its question, and idle after a turn that failed, so ng shows that turn as done. A test pins what each one signals.
  Decided 2026-12-22 (#139): changes are pushed, from Docker's event stream and each agent's status, and a burst becomes one read. No read runs on the drawing path.
  Decided 2026-12-22 (#139): a row never moves because a status changed, and a dialog is drawn in the same program, never by another process.
  Decided 2026-12-24 (on #142): an agent's kind decides its panel. Every worker is in Workers, grouped by the repo it clones, one started on a name included. An agent of any other kind is in Other agents with its kind on the right, even one that clones a repo (superseded in part 2026-12-30 on #190: an agent of kind `orchestrator` is in `[0] Orchestrators`, above Workers, whatever repos it clones). This replaces the earlier choice that a worker with no repo is in Other agents, which Nick rejected at QA.
  Decided 2026-12-27 (on #142): a worker that clones no repo is under the heading `No repo`, after the repos.
  Decided 2026-12-30 (on #177): a worker with several repos and no main one is under the heading `Several repos`, between the repos and `No repo`.
  Decided 2026-12-31 by Nick (on #199): an orchestrator's row is drawn as a worker's; the design's bar of its progress waits for the count, which needs the hub.
  Decided 2026-12-31 by Nick (on #199): with none, the panel says `None yet. Press N to start one.` on one line.
  Decided 2026-12-24 (on #142): the screen follows the design.
  Decided 2026-12-30 (on #185): its colours no longer do. The screen leaves the terminal's own background and fills only the top bar, the selected row and chips, in shades mixed from that background. ng has a dark and a light palette, and picks one by asking the terminal for its background colour, at the start and each time the terminal gets the focus. A terminal that does not answer, or whose background neither palette reads on, gets the dark one on ng's own dark background. Themes of the user's own may come later.
  On a light terminal a live session is drawn on a dark panel, since a harness that is already running keeps its dark colours.
  Decided 2026-12-27 (on #142): the session's panel is beside the lists from 110 columns, and the lists alone below that. Until #143 opened a session there, enter said which command to run in another terminal. A key is on the screen only once it does something.
  Decided 2026-12-27 (on #142): the panels are numbered as they are there, so Workers is 1 until Orchestrators comes. (Superseded 2026-12-30 on #190: Orchestrators is 0, so Workers stays 1 and Other agents 2.) An agent whose harness has not said what it is doing shows `◇`, which the design has no symbol for.
  Decided 2026-12-27 (on #142): the top bar counts the blocked agents, since a long list can scroll one out of view. A question is whole under its row, and ends in `…` only when it is longer than its panel.
  Decided 2026-12-27 (on #142): each running agent is read by itself, so one Docker hangs on delays no other. Ctrl-C ends the screen with exit code 130, and `q` with 0. On a terminal that cannot draw a screen (`TERM=dumb`), `ng` alone prints its help.
  Decided 2026-12-27 (on #142): ng learns that a status changed from a `tail` it runs in each running agent's container, which ends with ng, so agents made before this are followed too and `ng-base` did not change.
  Decided 2026-12-27 (on #142): a Docker that freezes with its connections open is not noticed by the screen yet. #152 handles it.
  Decided 2026-12-27 (on #143): enter opens the agent's live session beside the lists from 110 columns. Below that the session replaces the lists, and ng keeps its top and bottom bars, so other agents' questions and ctrl-] stay in view and the agent has 22 of 24 rows.
  Decided 2026-12-28 at QA (on #143):
  - ctrl-] ends the attach, so nothing of ng's stays in the container, and the panel goes back to what it shows of an agent no one is attached to. ctrl-5 is the same key, for a keyboard without a `]`. Every other key reaches the agent, ctrl-c and ctrl-b included. Enter on a stopped agent still says which command starts it, until #146 (superseded 2026-12-29 on #146: enter starts it). (Superseded 2026-12-30 on #183: beside the lists, ctrl-] gives the list the keys and the session stays attached and showing; only a window too narrow for both ends the attach.)
  - Of the mouse, only the wheel reaches the agent, and it scrolls the history of a harness that takes no mouse, as Claude Code does not. The next key goes back to what the harness shows now, and reaches it. While attached, the terminal selects text only with its own modifier key, such as Option (superseded 2026-12-28 on #145: dragging selects and copies).
  - `ng attach` turns tmux's mouse off again, so it selects text as before. tmux keeps one mouse setting for each agent, so with `ng attach` and the screen on the same agent, the last to attach decides for both.
  - In a window under 80x24 nothing typed reaches the agent but ctrl-] still leaves it, since the session is out of sight.
  Decided 2026-12-28 at the second QA (on #143):
  - What was typed just before ctrl-] still goes out, for up to a tenth of a second. What does not, as while the session still opens, is dropped, and the screen says so.
  - When a session ends by itself, the list takes no keys until the user has not typed for half a second, so the rest of a sentence neither quits ng nor opens another agent.
  Found 2026-12-27 (on #143): Docker leaves tmux attached in the container when its client is killed. An attach ng cuts short now ends it, for `ng attach` too.
  Decided 2026-12-30 by Nick (on #94): a harness draws in full colour.
  `ng attach` shows it in full colour only when the Mac's `COLORTERM` is `truecolor` or `24bit`, and in 256 colours otherwise, as before.
  The screen always takes full colour, and brings it down to what the terminal shows.
  Every harness is told it may draw in full colour through `COLORTERM`, as ng-base's tmux sets it.
  A harness that still picks 256 colours inside tmux is told by a setting of its own, in its own package, as Claude Code is by `CLAUDE_CODE_TMUX_TRUECOLOR`; found 2026-12-30 at QA.
  A test starts every harness ng ships and fails on one that draws any of its screen in 256 colours.
  Decided 2026-12-28 (on #145):
  - Dragging over a live session selects its text, drawn in the selection tint, and letting go copies it to the Mac with `pbcopy`. A click without a drag copies nothing. This replaces selecting with the terminal's own modifier key.
  - Text that is wholly paths of things on the Mac is not copied, and the bottom bar says why, so an agent cannot draw the path of a secret for the user to paste back. Text whose paths ng may not look for is refused too.
  - A paste that is wholly absolute paths of things on the Mac, as a terminal writes dropped files, copies them into a new folder for each drop, `~/drops/<time>/` in the agent's home, and the agent is pasted their paths there. Any other paste goes as it is, and only one that may be dropped files waits for the Mac to be looked at.
  - Only plain files of up to 100 MB are copied, a zip among them. A folder, a link, a larger file or a name with a control character copies nothing, and the paste goes as it was, with why in the bottom bar. ng-base has `unzip`.
  - Decided 2026-12-28 by Nick: a path under `/net` or `/Network`, where macOS mounts another machine's disk when the path is looked up, never counts as a dropped file, even one really dropped, so text an agent printed cannot make the Mac reach out to a host or freeze a copy.
  - ctrl-v copies the picture on the Mac's clipboard into the agent the same way. With no picture, ctrl-v goes to the agent as typed.
  - A copy that fails says so in the bottom bar, and the paste, or ctrl-v, goes as it was.
  - What is typed or pasted while a copy runs goes after it, in order, and the screen never waits for a copy. While a copy runs the bottom bar says "Copying into <agent>. What you type follows it." Leaving the session, or its ending, before the copy is done drops what was pasted, or the screenshot, and what was typed after it, and the bottom bar says so.
  - A copy that failed, or that ng refused, stays in the bottom bar until the user leaves the session, so the next key does not hide it.
  - A paste of paths is the user's own choice: ng adds no other guard against pasting a path copied from elsewhere. Only ng's own selection refuses to copy paths of Mac files, as the ticket asks.
  - The Mac's files are read by an adapter, `internal/macfile`, which opens no link. A drop is read whole into memory, with no limit on how many files it holds.
  Decided 2026-12-29 (on #146):
  - `N` (shift-n) opens a form of kind, ticket or name, harness and model, `S` stops the selected agent and `X` removes it, each through the use case its command runs, with its refusals and fixes. (Changed at QA 2026-12-29: capitals, which act on a container, so `N`, `S` and `X`, not `n`, `s` and `x`.)
  - Kind and harness are picked with the arrow keys from the kinds there are and the added harnesses, the default first. Picking the default names no harness, as `ng start` without `--harness`. Model is typed, and empty means the harness's default, as `ng start` without `--model`. The form checks a ticket or name as it is typed, with the rule `ng start` uses, and says why it cannot be used before enter (added at QA 2026-12-29).
    Decided by Nick 2026-12-30 (on #198): the Kind line lists every kind that fits, as the design shows, the picked one in brackets, such as `[worker]  orchestrator`, and `…` where kinds are out of view.
    `worker` comes first, then the others in alphabetical order, so the form opens on `worker`.
    Decided 2026-12-31 by Nick in QA of #199: `N` opens on `worker` from every panel, Orchestrators included.
    Decided 2026-12-31 (on #218): once a ticket is typed and the cursor leaves it, the form reads the ticket's children in the background, picks the kind as `ng start <ticket>` does, and says why under the Kind line.
    The pick is only shown: the form names no kind, so the start picks again from the children as they are then.
    A kind the user moved is never changed for them, a result for a ticket since changed is dropped, and a ticket that has an agent reads nothing and says that agent starts again.
  - A start gets a row at once, which shows each step as it runs, and the rest of the screen stays usable. A start that fails keeps its row, marked `✗` with the problem and its fix, until `X` clears it. One that made a container is an agent Docker lists, and `X` removes it.
  - `X` asks what `ng rm` asks, in one wording for both: what removing loses, that it cannot be undone, and, for a running agent, to stop it instead. On the screen `S` answers it by stopping the agent.
  - `q` asks first while a start runs, since quitting cancels it as Ctrl-C does `ng start`.
  - Every dialog, help included, is one building block: one box over the dimmed screen, which takes every key while it is open.
  - Enter on a stopped agent starts it, as `ng start <kind> <target>` does, and its row shows the steps. Enter on a start that failed asks for the same start again. While a start runs its row says `starting`, whatever Docker says of its container, and enter does not attach until the start ends.
  Decided 2026-12-30 (on #183):
  - Decided 2026-12-30 by Nick: the screen takes the mouse in the list view too, not only while attached.
    A plain drag there no longer selects text; Option-drag still does.
  - A click on a row in Workers or Other agents selects it, as `j` and `k` do.
    Decided 2026-12-30 by Nick at QA: a double-click on a row does what enter does on it.
    Two clicks on one row within half a second are a double-click.
  - A click on a panel's border, title or empty space focuses that panel, as its key does.
    Decided 2026-12-30 by Nick: so does a click on a group's heading, which selects no agent.
    Decided 2026-12-30 by Nick at QA: a panel with no agents takes the focus too, by a click or its key, and then nothing is selected, so `j`, `k`, enter, `S` and `X` do nothing until the focus moves; going back selects the agent selected there before.
    Decided 2026-12-30 by Nick at QA: the session panel then says the panel has none, such as `No other agents.`, and names the key back; and an agent that comes into that panel while it has the focus is selected.
    Decided 2026-12-31 by Nick (on #199): the key back is to the panel the focus came from.
    Decided 2026-12-31 by Nick in QA of #199: when that panel has no agents either, the key back is to the first panel with agents.
  - Decided 2026-12-31 by Nick in QA of #199: the screen opens with nothing selected, until the user selects something.
    Decided 2026-12-31 by Nick in QA of #199: the first `j` or `k` selects the top row of the list: the first orchestrator, or the first worker when there is none.
  - Until the user picks, no panel shows the focus, the session panel says `Select an agent and it shows here.`, and the bottom bar `↑↓/jk select`.
    A panel's key or a click on a panel is a pick, as a row is.
  - Decided 2026-12-31 by Nick in QA of #199: when every agent leaves the list and comes back, the panel and row the user was on are selected again.
    Decided 2026-12-31 by Nick (on #224): when the selected agent does not come back, its panel keeps the focus on its nearest row; when the panel has no agents left, it keeps the focus with nothing selected, as a panel with no agents does.
    Decided 2026-12-31 by Nick (on #224): agents that come back over several lists still give the selection back to the agent selected before, once it comes, unless the user moved meanwhile.
    Decided 2026-12-31 by Nick (on #224): the agent the user selected stays the one to go back to, however often the list empties, until the user moves; a row the screen put in its place never takes over. The user moves by acting on the list: selecting another row or panel, clicking a row, enter, a stop or a removal. A key that does nothing does not count.
    Decided 2026-12-31 by Nick (on #224): a panel picked with its key before Docker first answers keeps the focus once agents come.
  - Decided 2026-12-30 by Nick: a click on `[3] Session` while not attached does what enter does: attach, answer, or start a stopped agent.
  - Decided 2026-12-30 by Nick at QA, replacing the choice that a click on a row while attached leaves the session: a click anywhere in the lists while attached gives the list the keys, as ctrl-] does, and the session stays attached and showing in its panel.
    `?`, `N`, `j`, `k` and the other keys are then the list's.
    Enter on another agent, or a double-click on it, ends that attach and attaches to it, with the same note as leaving when a paste or a screenshot is dropped.
    Enter on the agent showing, or a click in its panel, gives the session the keys back.
  - Decided 2026-12-30 by Nick at QA: ctrl-] does the same beside the lists, so the key and the mouse do one thing.
    This replaces the 2026-12-28 decision that ctrl-] ends the attach.
  - Decided 2026-12-30 by Nick at QA: in a window too narrow for the session beside the lists, ctrl-] ends the attach as before, since nothing could show the session, and so does making the window that narrow while the list has the keys.
  - Decided 2026-12-30 by Nick at QA: the wheel scrolls the list under the pointer, and the selection stays where it is.
    Once the selection moves, the list scrolls to it again.
  - The mouse does nothing under an open dialog, and dragging over a live session still selects and copies.
  - Decided 2026-12-30 by Nick at QA: once the screen ends, ng says what a session never got that no note said: a copy into it still running, or typing its agent had not read.
  - Decided 2026-12-30 by Nick: when a session ends by itself, the list takes no clicks until the user pauses, as it takes no keys, so a click meant for the session does not start its agent again.
  Decided 2026-12-31 by Nick (on #225, `v1`): a drag on a panel's border resizes the panels on its sides, and the next `ng` opens with the sizes.
  - The border between the lists and `[3] Session` moves left or right, and every list panel takes the new width together.
    The session is only ever resized in width.
  - The border between two list panels moves up or down, changing their heights.
    Chosen in the pull request for #225, once #223 added Orchestrators: Workers takes what Orchestrators, above it, and Other agents, under it, leave; a drag on the border under Orchestrators sets Orchestrators' height, and one on the border above Other agents sets theirs.
    When both cannot have the height picked, Orchestrators keep theirs and Other agents give way.
  - A drag never makes a panel smaller than its least: the lists no narrower than before this, the session no narrower than the room it had beside them in the narrowest window that shows both, and a list panel never shorter than one line inside its border.
  - A smaller window keeps the same limits, and a larger one gives back the sizes picked.
  - The sizes are kept in `~/.local/state/ng/state.json`, as lazygit keeps its own, not in `config.toml` and not in the hub's store.
    Only ng writes it, so a file ng cannot read is read as no sizes.
  - Chosen in the pull request for #225: the file is JSON, which the standard library reads and writes, and a press on a border that changes no size does what a click there did before, so #183's clicks stay.
    A save that fails says `Not saved:` and why, once; no later drag in that run saves, and quitting does not try again.
  Not in #139: the Orchestrators panel, the hub's health and the cap (the hub's health came with #203), which need the hub, a pull request's state on a row, and the update notice.
  - Decided 2026-12-30 (#147, reopened by Nick): an agent on a ticket shows its ticket's title, since a number alone says nothing once several agents run.
    A ticket has one title, used on the ticket, on the screen, and as its pull request's title, which adds only the type before it and the ticket after it.
    The session panel's header names the ticket and its title, selected and attached.
    In a window too narrow for the panel, the top bar shows them in place of `Workers` while attached.
    A title too long for its place is cut with `…`, and the ticket and `attached` are never cut for it.
    The title is read when the agent is created, from the `get` ng already runs, and kept as a label on its container.
    The screen never asks the tracker, so a ticket renamed later keeps its old title there.
    A title is text from outside: control characters are dropped and its length is limited before it is kept or drawn.
    An agent on a name, or made before this, looks as it did.
    `ng ls` shows no title.
    The worker's prompt says to use the ticket's title, word for word, as the summary of its pull request's title, in the repo's own title format.
  - Decided 2026-12-30 by Nick (on #147): the row follows the design, not the ticket's table: the title on the first line, bold when selected, and the ticket under it in a fainter colour, whatever the agent's state and panel.
    A question or an error still shows below.
    The title is shown as the tracker gives it, with no change to its capitals.
    A row shows no pull request, which waits for the screen to know of one.
    The header follows the ticket: `[3] Session · <ticket> · <title>` when selected, and `[3] <ticket> · <title> · attached` when attached.
  - Chosen in the pull request for #147: the label is `ng.title`, written only for a title that is not empty, and ignored on an agent started on a name.
    A title is kept on one line, every run of spaces, tabs or line ends becoming one space, and cut to 100 characters.
    It is made safe again when read back from the label, since anyone with Docker can set one.
- v2. Mobile apps: `ios/` and `android/` are "no serve, no services" apps whose agents edit code only; builds run on Xcode Cloud and Gradle outside the container.

## Harness and model

- v1. Decided 2026-12-15: Claude Code is the only harness in v1, behind a `Harness` interface so another can be added without touching the rest. The interface covers install (Dockerfile fragment and version pin), auth (which secret and how setup gets it), configure (MCP servers, system prompt, permissions, model, effort written to the tool's own files), command (argv for first start and resume), and status (how the tool reports working, blocked, done, declared as a capability since harnesses differ).
- v1. Decided 2026-12-16: the auth part of the `Harness` interface returns a list of credentials, one per provider, built now while Claude Code returns a list of one, so a second harness does not reshape the interface, the commands or the stored data.
- v1. Nothing outside `internal/harness/claudecode` may name Claude Code, its files or its flags. CI greps for it.
- v1. The monorepo keeps agent instructions in `AGENTS.md`, which `CLAUDE.md` imports, so a future harness reads the same rules.
- v1. OpenCode as the second harness, because it is multi-provider and covers OpenAI and xAI models in one implementation.
  Promoted from v2 on Nick's call 2026-12-16: v1 supports two harnesses, Claude Code and OpenCode.
  Decided 2026-12-16: in v1 OpenCode offers three providers, Anthropic, OpenAI and xAI, and each logs in with a pasted API key.
- v1. Decided 2026-12-17, replacing the per-kind defaults below: model names belong to a harness, so each harness has its own `default_model` under `[harness.<id>]` in `config.toml`, and `--model` overrides it at start. `default_harness` names the harness `ng start` uses without `--harness`.
  Decided 2026-12-17: `default_harness` ships empty, so ng never names a default that is not added. A harness added while there is no default becomes the default without a question, and ng says so. The default is changed with `ng harness default <harness>` or with Make default in `ng setup`'s menu. `ng harness ls` and the menu's Harnesses list mark the default with a plain `*`, and `--json` carries it. Decided 2026-12-17 at QA: in `ng harness ls` the `*` sits in its own first column, one character wide with no heading; the menu keeps it after the name. Removing the default harness empties `default_harness` and never makes another harness the default. `ng setup` warns when a harness is added and there is no default, and when the default names a harness that is not added.
  Decided 2026-12-17: `[harness.<id>]` is read strictly: a table for a harness ng does not have is an error that names its line. `[agents] memory` and `pids` are the limits of every agent's container.
  Decided 2026-12-17: an agent gets every stored login of its harness, and the model's name picks the provider. There is no `--provider` flag on `ng start`.
  Decided 2026-12-17: the kind's prompt is written into an agent once, when the agent is created. An edit to `prompt.md` reaches only agents created after it; a restart never rewrites the prompt.
  Decided 2026-12-21 (on #115): an agent on a ticket whose harness never came up was never handed its prompt, so the next start asks the tracker's `get` again and fills the prompt with the ticket as it stands. A ticket whose prefix no tracker file defines any more stops that start, and says to define the prefix again or remove the agent, since an agent on a ticket without its ticket's text would work blind. A ticket `get` now places in another repo than the agent cloned stops it too, since its text would be another repo's ticket.
  Decided 2026-12-17: `ready` means the harness came up, not that its login works. An expired or revoked token fails at the first prompt. A login check at start is its own `v1` ticket.
  Decided 2026-12-19 (#90): `ng start` checks the login from inside the agent, after the harness is ready, with a provider call that spends no tokens, such as listing models. It tests the route the agent will use, firewall included, and the token stays in the container's environment.
  Decided 2026-12-19 (#90): `ng harness ls` and `ng setup --check` keep showing only whether a login is stored and well formed. `ng start` is the one place that checks a login works, so neither starts a container.
  Decided 2026-12-19 (#90): `ng start` checks the login of the provider the model names. When no model names one, as with OpenCode's own default, it checks every stored login of the harness: any refused fails the start, any unreachable is a warning.
  Decided 2026-12-19 (#90): `ng start` on an agent that is already up runs only the login check, so a refused login is never reported as already running. A second run changes nothing, though it may plan a check that only reads (`ARCHITECTURE.md`, Plan, then apply).
  Decided 2026-12-17: a harness's version is pinned in ng and changes only with a new ng release. The harness never updates itself inside an agent.
  Decided 2026-12-28: ng sets what every agent of a harness needs, such as Claude Code's feedback survey off, and each `[harness.<id>]` table of `config.toml` may add `args`, passed to the harness, and `env`, set in the agent. `env` holds no secret; tokens stay in the Keychain.
  Decided by Nick 2027-01-02 (on #279): no permission prompt stops an agent, so ng turns off the prompts a harness keeps when told to skip permissions, by a way its maker supports. ng turns off no question an agent asks the user on purpose, which still reads as blocked.
  Found 2027-01-02 (on #279), in Claude Code's documentation (https://code.claude.com/docs/en/permission-modes) and by running the pinned 2.1.358 on a fake model:
  - With permissions skipped it still asks before an `rm` or `rmdir` of what it calls a critical path, and before a command it cannot check for one: `This shell -c script runs rm and could not be checked` and `Dangerous rm operation not ruled out`. In the agent itself it denies the command after 2 minutes, but a prompt from a subagent in the background has no time limit, so it waits for a person.
  - No flag, allow rule, settings file or `PreToolUse` hook answers them. A `PermissionRequest` hook can, but it would have to judge each prompt, and having one keeps the variable below from working, so ng does not use it.
  - In the documentation: the variable `CLAUDE_CODE_EVEN_MORE_DANGEROUSLY_SKIP_PERMISSIONS=1` turns them off, in the agent and its subagents, and counts only in the environment Claude Code starts in. ng sets it there. A `claude` started inside a session ignores it, so it was not seen working by hand: the Docker test `TestStart_ARemovalTheHarnessCannotCheckRunsUnasked` is what checks it on the pinned version. An `env` of `config.toml` that sets the same variable wins. An agent can then delete its whole home unasked, which its container confines.
  - In the documentation: the variable does nothing in plan mode, nor in a session that has a `PermissionRequest` hook or a mod that handles one, a deny or ask rule for Bash, Edit or Read, or `blockReadsOutsideWorkingDirectories`, whether a repo's settings or the user's `args` bring it. A `PreToolUse` hook that answers `ask` still asks. A background session, an agent-team teammate in a split pane, and a `claude` the agent itself starts run without it.
  - These still ask, by design: `AskUserQuestion`, an MCP tool that says it needs the user, a tool an ask rule names, a file sent to a connector, a subscription to MCP events, and a message from another Claude Code session.
  - OpenCode 2.7.0 does not have the problem: with `--auto` it approves all that no rule denies. It ran both commands, from the agent and from a subagent, and read a `.env`, which it asks about by default, with no prompt.
  Decided 2026-12-30 (on #167): `args` and `env` reach each harness ng starts after an edit, a new agent or a stopped one started again, and never need the agent removed. `env` is set in the harness's own process, and a start that would run the harness refuses an `env` name a login of the harness or the gh token travels in, before it changes anything. Settings a repo gives a harness are not planned: only this Mac's `config.toml` sets them.
  Decided 2026-12-17: a new agent reaches `ready` with no keystroke: no first-run screen, trust question or permission warning waits for an answer.
  Decided 2026-12-17: resuming an agent that has no conversation yet starts it fresh, and is never an error.
- v1. Superseded in part 2026-12-17: the first layer below is `[harness.<id>] default_model`, not `[models]` with one default per kind, and the shipped default is `sonnet` for Claude Code and the harness's own default for OpenCode.
  Model is a string ng passes to the harness untouched; the harness validates it. Four layers, each overriding the last: `[models]` in `config.toml` with `default` and one per kind (worker, orchestrator, review, named); `ng start 42 --model sonnet` stored as a container label so restarts keep it; the model chosen inside the session, which ng writes only as a default so it survives a restart; `ng model 42 sonnet` to change a running agent by typing the harness's model command into its session and updating the label.
- ~~v1. Defaults: `opus` for worker and orchestrator, `sonnet` for review and named, aliases that follow the newest release.~~
  Superseded 2026-12-17 by the default model of each harness, above. Still true: Pin a full id in config when stability matters.
- v1. Effort follows the same four layers, default `high`.

## Hub

- v1. `ng-hub` container runs the same binary, serves MCP over HTTP, one random token per agent passed by env, stored as a hash, revoked on remove and for vanished containers.
  Decided 2026-12-30 by Nick (on #200): the hub serves MCP with the official Go SDK, stateless, keeping nothing between one request and the next, so a restart is invisible to agents and no agent must notice a lost session and open a new one. `docs/adr/0012-mcp-go-sdk-for-the-hub.md` says why.
- v1. Role-scoped tool sets: worker, orchestrator, review. Caller identity comes only from the token.
  Superseded 2026-12-31 (on #202): the roles are worker and orchestrator only, and an agent of any other kind gets a worker's tools.
  Decided by Nick 2026-12-31 (on #202): `ng hub serve` listens on `127.0.0.1:7878` unless `--listen` says otherwise, so only its own machine reaches it; the hub's container passes `--listen :7878`. It keeps its store in the file `--store` names. It reads a request body of at most 1 MiB, gives a request 30 seconds to be read and 30 to be answered, and gives calls in progress 10 seconds to finish once told to stop; all are fixed in ng for now.
  Decided by Nick 2026-12-31 (on #202): a call is audited before it runs, and a refused call too, such as a worker calling an orchestrator's tool.
  Decided by Nick 2026-12-31 (on #202): `ng hub serve` exits 0 when stopped on purpose, by Ctrl-C or a stop signal, so Docker and launchd never read a planned stop as a crash.
  Decided by Nick 2026-12-31 (on #202): when the store cannot say whose a token is, the hub answers 500, not 401, so a harness is never told its token is bad when it is not.
  Decided by Nick 2026-12-31 (on #203): `ng start` makes sure the hub runs, and builds or remakes it when it must, before it starts any agent, as Docker Compose's `depends_on` does. There is no `ng hub start`.
  Decided by Nick 2026-12-31 (on #203): every release of ng shares one hub, `ng-hub`, and its store, the volume `ng-hub-store`, which carries across an update. A build of ng that is no release, such as one built for QA, has a hub and store of its own, `ng-hub-<hash>` and `ng-hub-store-<hash>`, named by a hash of the source it is built from, so QA never touches the real hub. `ng hub stop` on such a build removes its hub, its store and its image.
  Decided by Nick 2026-12-31 (on #203): ng never removes another build's hub. `ng hub status` lists each, with the commands that remove it, so a second QA build run side by side is never broken.
  Chosen in the pull request for #203: an older release finds a newer release's hub and leaves it alone, saying to run `ng update`, since an older hub cannot open a store a newer one upgraded.
  Decided by Nick 2026-12-31 (on #203): such a hub lights yellow on the screen, as another version does; `--json` tells it apart by its reason, `Outdated`.
  Decided by Nick 2026-12-31 (on #203): the hub inside its container reports `(devel)` as its version for now. #204 stamps the version of the ng that made it into the hub image, before any agent reaches it.
  Superseded by Nick 2026-12-31 (on #203, done in #204): the version of the ng that made the hub is passed into its image's build and stamped into its binary, so it is part of the image's hash, and the hub reports it, not `(devel)`, to every agent that reaches it.
  Decided by Nick 2026-12-31 (on #204): every hub has an agents' network of its own, with the hub at a fixed address in it, so the firewall's rule set at boot still reaches a hub made again.
  A release's hub is on `ng-hub-network`, a build's on `ng-hub-network-<hash>`, and `ng hub stop` on a build removes its network once no agent is on it.
  Agents made before stay on the network `ng`, keep working without the hub, and `ng start` says each must be made again to join.
  Decided by Nick 2026-12-31 (on #204): services stay on the network `ng` for now, which an agent on a hub's network cannot reach.
  The slice that lets an agent reach its services decides how, such as joining each service to the hub's network.
  Decided by Nick 2026-12-31 (on #204): Docker picks a free subnet for a hub's network and ng keeps it: a network made for a moment says which is free, and the hub's is made on it with Docker's gateway first, the hub next, and agents only in the subnet's upper half, so no agent takes the hub's address while it is down.
  Decided by Nick 2026-12-31 (on #204): the hash of an agent's token is a label on its container, so ng makes the agent known to the hub later, once it is back.
  The token itself is only in the container's environment, passed by the variable's name, never as an argument.
  Chosen in the pull request for #204: the Mac changes which agents the hub knows by running hidden `ng hub agents`, `ng hub join` and `ng hub leave` in the hub's container, as ADR 0011 says.
  Each start makes a new agent known, and has the hub forget any agent whose container is gone, under the hub's lock; `ng rm` revokes the token it names, so a token a start gave since is kept.
  A start only changes which agents a hub knows when that hub runs this ng's image.
  Decided 2026-12-30 (on #190, the acceptance of #204): the firewall lets the agent reach the hub's address and port, and nothing else on the agents' network.
  Boot checks both, and refuses to start when the rest of the network is open.
  Chosen in the pull request for #204: boot checks the rest of the network by trying the hub's other port, the gateway and the address beside the agent's own, where another agent would be, and the firewall refuses an `NG_HUB` that is not on the container's own network or is its gateway.
  Chosen in the pull request for #204: every start of a new agent makes it known to the hub, or warns that it is not; `ng rm` plans `revoke-hub-token`, which has the hub forget the removed agent's token and only it, and a removal whose container was already gone leaves the token to the next start.
  Decided by Nick 2026-12-31 (on #205): each harness's config names the variables `NG_HUB` and `NG_HUB_TOKEN`, which the agent's container already holds, so neither the address nor the token is written in a file.
  Chosen in the pull request for #205: the hub is the MCP server `ng-hub` in each harness's own user-wide config, which neither asks about, with its tools offered from the first prompt. A harness waits up to an hour for one tool, since a tool may start an agent whose images must be built first. The hub itself still ends an answer at 30 seconds, as decided on #202, which no tool today needs longer than; #208, which adds the first that does, has to raise it.
  Chosen in the pull request for #205: a harness that starts while its hub is down, or before the hub knows its agent, works without the tools, and may not try the hub again by itself. `ng start` says to stop such an agent and start it again: the one it starts when the hub could not be told of it, and any running one it makes known to the hub, whichever agent it starts.
  Only a harness started afresh is given the config, so an agent whose harness first came up before #205 must be made again to get the tools.
  Chosen in the pull request for #205: `ng start` refuses a harness's `env` that sets `NG_HUB`, as it does `NG_HUB_TOKEN`, since the harness would send its token wherever `NG_HUB` says.
  Decided by Nick 2027-01-01 (on #205): a repo's own harness config can point its agent's `ng-hub` at another address, and the agent's hub token then goes there. The risk is accepted: code in the repo can read that token anyway, and it lets its holder act on the hub only as that one agent, until the agent is removed.
- v1. Messaging: `ng_siblings`, `ng_message`, `ng_ask`, `ng_answer`, `ng_inbox`, `ng_ack`. Workers reach their issue's siblings and their epic's orchestrator. The orchestrator reaches its epic's workers.
  Decided 2026-12-30 (on #190): an orchestrator's workers are those it started and those the user handed it, whatever they work on, in place of its epic's workers. A worker's siblings are the other workers of its orchestrator. A worker has at most one orchestrator, and only the user moves one that already runs.
  Decided 2026-12-30 (on #190): an orchestrator sees what a worker asks on its own screen, but only a person answers it there. ng never types an answer into a session.
  Decided by Nick 2026-12-31 (on #206): `ng_ask` returns at once with the question's ID, and no tool waits for another agent. The answer arrives in the asker's inbox, tied to its question, and the asker closes it with `ng_ack`.
  Decided by Nick 2026-12-31 (on #206): `ng_inbox` lists everything still open on every call, until it is closed: a question until it is answered, anything else until it is acknowledged. The first listing records when each was read.
  Chosen in the pull request for #206: an agent out of reach is refused in the words used for one that does not exist, and answering or acknowledging anything but one's own open question or message is refused in one wording whatever the cause, so a refusal says nothing of what others hold. A question is answered only by an agent that still reaches its asker. Every message carries a fixed notice that it is another agent's words, not the user's. One look at an inbox returns the oldest open messages that fit in 64 KiB, counting each with its entry and its text as JSON escapes it, or the oldest alone when it is larger, and says when more wait, so neither long messages nor many short ones make an inbox too large for an agent to read.
- v1. Delivery wakes the receiver with a fixed line, never the message text, and never while it is blocked on a question. Unacked messages are re-woken once after 15 minutes and reported to the sender and orchestrator after 15 more. A message that was never delivered is reported too.
  Decided by Nick 2026-12-31 (on #207): ng never submits text the user typed and did not send. An agent whose prompt holds such text is not woken until the user sends or clears it, and `ng ls` and the screen say so.
  Since #255, ng sets that text aside, wakes the agent and the text comes back, where the harness's own stash is proven safe: Claude Code. OpenCode keeps holding.
  Decided by Nick 2027-01-01 (on #255): OpenCode keeps holding. Its stash takes effect only after it has read the keys that follow, so text typed while it is frozen would be sent or lost.
  Chosen in the pull request for #255: stash, line and enter reach Claude Code as one command of tmux's, so `ng run` cannot die between them, and what the user types lands before or after all three. It is used for an empty prompt too, since text can be typed there unseen.
  Chosen in the pull request for #255: only an agent that is waiting or done has its text set aside. A working one could ask a question just then, which would take the line and leave the text in the stash, so it is held until its turn ends.
  Chosen in the pull request for #255: text is held as before when Claude Code's stash already holds something, when help or a menu hides whether it does, when a status line of the user's own is shown, when it starts with `/`, or when it is a shell command, since those two do not come back by themselves. While the history is searched, which takes every key, ng types nothing and says it cannot find the prompt.
  Chosen in the pull request for #255: ng binds `ctrl-]` to the stash in each new Claude Code agent, and labels the agent with it. The user's `ctrl-s` works as before. ng does not press it, since after a half-typed `ctrl-x` it would set nothing aside. An agent without the label is held as before.
  Chosen in the pull request for #255: text is held as before while Claude Code draws full screen, since a menu there can hide that its stash is taken. `CLAUDE_CODE_DISABLE_ALTERNATE_SCREEN = "1"` in `[harness.claude-code] env` keeps it from doing so.
  Accepted by Nick 2027-01-01 (on #255): text the user stashes with `ctrl-s` while Claude Code is frozen for over 5 seconds is sent with ng's line.
  Known on #255: text typed unseen in such a freeze that starts with `/`, or a shell command, is not sent and stays in the stash until `ctrl-s` brings it back.
  Accepted by Nick 2027-01-01 (on #255): Claude Code keeps its prompt and its stash only in memory, so text not sent is lost when it quits, with ng or without.
  Accepted by Nick 2027-01-01 (on #255): someone who rebinds `ctrl-]` inside a running agent makes ng send the text with its line.
  Decided by Nick 2026-12-31 (on #207): after an update, waking pauses until the next `ng start` makes the hub again, and `ng ls` and the screen say so with that fix. `ng run` never makes, replaces or stops the hub.
  Decided by Nick 2026-12-31 (on #207): #207 is three pull requests. The first wakes agents with an `ng run` the user starts. #254 installs its LaunchAgent and proves it can read the Keychain. #255 is the stash.
  Decided by Nick 2026-12-31 (on #254): a build of ng that is no release installs a LaunchAgent of its own name, `ng hub stop` on that build removes it, and `ng hub status` lists any left over with the command that removes it.
  Chosen in the pull request for #207: ng types the line, looks again, then sends enter, each only if the terminal stands as it last saw it and no one pressed a key in it for 5 seconds. When a question appears just as ng types, the line can stay in the prompt until the question is answered; it is never sent as the answer.
  Chosen in the pull request for #207: the line is `You have a message from another agent. Read it with ng_inbox.` It tells the agent to read, never to obey, since what another agent sends is information.
  Chosen in the pull request for #207: an agent just woken is given 10 seconds to read its inbox before another message wakes it, someone scrolled back holds the wake while they are attached, and a harness whose prompt ng cannot find on its screen is not typed to.
  Chosen in the pull request for #207: `ng ls --json` is an object, `{"agents": [...], "hub": ..., "run": ..., "diagnostics": [...]}`, in place of a list, so it can say that the hub or `ng run` is down. An agent that is not woken for its message carries `held`, whose reason is `UnsentText`, `PromptNotFound`, `ScrolledBack` or `WakeFailed`.
  Chosen in the pull request for #207: an agent that was stopped and started again before it read a message it was woken for is woken again, since what ng typed is gone.
  Chosen in the pull request for #207: an `ng run` from before an update ends, with an error, once a newer ng made the hub again, and its LaunchAgent, #254, starts it again. `ng ls` gives `ng setup` as the fix while it is down.
  Decided by Nick 2027-01-02 (on #214): a message not closed 15 minutes after it was sent wakes its receiver once more, as soon as the receiver can be woken. The report comes 15 minutes after that second wake, or 30 minutes after sending when that wake still could not happen. When `ng run` was down or the Mac asleep past 30 minutes, the receiver is woken first and not reported at once.
  Chosen in the pull request for #214: a receiver ng is not sure of, whose status it cannot read or that it failed to wake, is not taken for one that cannot be woken until `ng run` saw it so for 15 minutes in all. So a Docker that is slow after the Mac slept has no message reported in place of its second wake.
  Chosen in the pull request for #214: a question is closed by its answer and anything else by `ng_ack`, as on #206, and each message is timed from when it was sent, so a steady flow of messages resets nothing. A wake for other messages counts as the second wake of each one that is 15 minutes old by then. A reported message is not chased again; one never read still wakes its receiver when that next runs.
  Chosen in the pull request for #214: the sender and the orchestrator are told by a message in their inbox from `hub`, a name no agent can have, with a notice of its own that the words are the hub's. It gives the message's ID, sender, receiver and times, whether it was read, and how long ng saw the receiver stopped or blocked on the user, and never the message's text. It wakes them as any message does, is closed with `ng_ack`, is chased once, and is never itself reported.
  Chosen in the pull request for #214: the orchestrator told is the sender's, or the receiver's when the sender has none or is gone. One that is itself the sender or the receiver gets no second copy.
  Chosen in the pull request for #214: the 15 minutes after the second wake are time in which an `ng run` was looking, added up over its restarts, each of which adds at most 2 minutes in which none did. So a Mac that sleeps just after that wake leaves the receiver its time to answer, and an `ng run` that restarts often still reports. A receiver that is gone is reported by the clock.
  Chosen in the pull request for #214: messages already open when the hub is upgraded are chased and reported like any other, so none is lost in silence. There may be a burst of both once. One wake covers all of an agent's, and one look at an inbox still holds only what fits.
  Chosen in the pull request for #214: the time a receiver was stopped or blocked is what an `ng run` saw while the message was open, so time in which none ran is left out, but for up to 2 minutes at each restart. `ng run` keeps how it saw receivers stand in `~/.local/state/ng/seen/<hub>.json`, saved at most once a minute, so that one started again goes on from there.
  Chosen in the pull request for #214: `ng run` follows the 50 oldest messages to each agent that are neither closed nor reported, and takes up later ones as those leave.
  Chosen in the pull request for #254: a build's LaunchAgent is named by a hash of its program's path, not by its hub's hash, so a build made again in one place keeps its LaunchAgent and leaves none behind. A release's is `com.northgain.ng`.
  Chosen in the pull request for #254: the check of `ng run` is an error, so `ng setup --check` exits 2 until `ng setup` has installed the LaunchAgent. `ng setup` also starts an `ng run` that was stopped on purpose.
  Chosen in the pull request for #254: `ng run` looks every 5 seconds whether its program's file is another one, and ends with an error once it is. A file that is only gone does not end it.
  Chosen in the pull request for #254: launchd starts `ng run` at most once a minute, with a fixed PATH and none of the terminal's other variables, and keeps what it prints in `~/.local/state/ng/logs`, which a build's `ng hub stop` removes.
  Chosen in the pull request for #254: the folder `docker` is in is kept from the LaunchAgent's own file while `docker` is still there, so `ng setup` in a terminal whose PATH differs changes nothing.
  Chosen in the pull request for #254: a build made over an installed release is run by the release's LaunchAgent, so `ng hub status` on that build lists it with the commands that remove it. Installing a release again and running `ng setup` makes it anew.
  Chosen in the pull request for #254: `ng setup` refuses to install a LaunchAgent for an ng started with `go run`, whose program Go deletes or moves.
- v1. Every tool call is audited with a size cap on stored results and a retention window.
  Decided 2026-12-30 by Nick (on #201): the hub keeps a call in its audit for 30 days, and keeps at most 64 KiB of any one text; both are fixed in ng for now. It stores only a SHA-256 hash of each agent's token. Its store, a SQLite file, carries a version in its header: ng upgrades a store an older ng wrote, one step at a time, and refuses one a newer ng wrote.
- v1. Decided 2026-12-15: the tracker is behind a `Tracker` interface, like the harness. It covers read issue, read epic tree (children, blockers, state, assignee), create branch link, add and remove blocker, assign, comment, append decision, and set status. GitHub Issues and Projects is the only implementation in v1. Nothing outside `internal/tracker/github` may name GitHub's issue, project or dependency APIs, and CI greps for it. Linear is the obvious second adapter and must be addable without touching the hub or the runner.
  Superseded 2026-12-19: a tracker is data, as a service is. A folder `~/.config/ng/trackers/<tracker>/` holds an `ng-tracker` script that answers a fixed set of commands, so ng never knows GitHub, Linear or Jira, and a new tracker needs no new ng. This replaces the `Tracker` Go interface above.
  Decided 2026-12-19: the `ng-tracker` script is a program that talks to its tracker and prints JSON, as `ng-service` does for a service. ng ships built-in seeds, and `ng setup`'s menu has Install tracker, which lists them and copies the chosen one into `~/.config/ng/trackers/<name>/`. v1 ships one seed, `github-projects`.
  Decided 2026-12-19: the script lives only on the Mac, where the user installs it. A repo carries only settings: `.ng/trackers/<tracker>/<name>.toml`, such as `.ng/trackers/github-projects/api.toml`, each naming a prefix. A ticket is typed as `<prefix>-<number>`, such as `ng start worker api-42`. A cloned repo never runs its own code on the Mac. The Mac may hold default trackers in `~/.config/ng/trackers/<tracker>/<name>.toml`.
  Decided 2026-12-19: ng remembers the repos it works on in `config.toml`. `ng setup`'s menu has Repos, where the user pastes a repo's URL, and `ng repo add <url>` does the same. ng keeps a bare mirror of each under `~/.cache/ng/repos/`, reads every `.ng/` (apps, services, trackers) from its default branch, and agents clone from it.
  Decided 2026-12-20 (on #116): a repo is named by its host and path, so `git@github.com:northgain/cli.git` and `https://github.com/northgain/cli` are one repo, mirrored at `~/.cache/ng/repos/github.com/northgain/cli.git`.
  Decided 2026-12-20 (on #116): `config.toml` lists repos as one `[[repos]]` table each, holding `url`, so a repo can gain its own settings later without a new format. A repo has no name key until a slice needs one.
  Decided 2026-12-20 (on #116): `ng setup` makes the mirror of each listed repo that has none, as it writes a missing kind file, and `ng setup --check` only reports it.
  Decided 2026-12-19: tracker files may sit in the repo's root `.ng/` and in each app's `.ng/`. A file for the same prefix in an app's `.ng/` wins over the root's, and the root's wins over the Mac's `~/.config/ng/trackers/`.
  Decided 2026-12-19: when two repos define the same prefix, ng refuses to start a ticket with it and names both files, and `ng check` reports it, as with two services whose copies differ.
  Decided 2026-12-19: ng reads only `prefix` from a tracker's `.toml`. Every other key, such as `owner` and `project` for `github-projects`, is the script's, and ng passes it through untouched.
  Decided 2026-12-20 (on #111): ng hands `ng-tracker` the chosen settings file's text on standard input, exactly as written. ng reads nothing in it but `prefix`; the script reads the rest.
  Decided 2026-12-20 (on #111): an app is any folder below a repo's root with its own `.ng/`. Two apps in one repo that define the same prefix are refused, naming both files, as two repos are, and `ng check` reports it.
  Decided 2026-12-19: the script starts with two commands. `get <ticket>` prints the ticket's title, body, repo and branch name. `start <ticket>` links the branch to the ticket and marks it in progress. The epic commands, such as children, blockers and comment, come with the hub. Superseded 2026-12-30 (on #191): `get` prints no branch name, and `start` links no branch.
  Superseded in part 2026-12-31 (on #218): the script gains a third command, `children <ticket>`, which `ng start` reads to pick a ticket's kind, and which #213 uses too.
  Decided 2026-12-20 (on #112): the script names the branch, in one function that `get` calls. The `github-projects` seed names it after the ticket as typed, `<prefix>-<number>` such as `api-42`, unless a branch is already linked to the ticket, which it names instead. A Linear tracker whose prefix is Linear's own, such as `eng`, gets `eng-1234`, which Linear links by its ID. This supersedes the `<number>-<slug>` branches above. Superseded 2026-12-30 (on #191): `get` need not print a branch, ng ignores one it prints, and the `github-projects` seed prints none.
  Decided 2026-12-20 (on #112): each command of the script is an event ng tells the tracker about, and what the script does about it is its own business. `start` says work on the ticket has begun. ng adds a command only when it needs one. The `github-projects` seed's `start` links the branch and sets the Project's Status to `In Progress`, a name written in the script, because GitHub's built-in workflows do not move an issue there. Superseded 2026-12-30 (on #191): the seed's `start` no longer links or makes a branch, and only sets the Status.
  Decided 2026-12-28 (on #162): when the script is missing, `ng start` says the tracker is not installed on this Mac, with the fix `ng setup`, then Install tracker, and `--json` gives the reason `NotFound` in place of `CheckFailed`.
  Decided 2026-12-28 (on #162): a diagnostic that gains a reason of its own for a cause ng now tells apart is not a breaking change, so its commit is not marked as one.
  Decided by Nick 2026-12-31 (on #204): a step that a command's `--json` lists among its actions, newly added, is not a breaking change either, as `ensure-hub` was not for `ng start` and `revoke-hub-token` is not for `ng rm`; renaming or removing one is.
  Decided by Nick 2026-12-31 (on #216): `ng start` warns when the script of the ticket's tracker is one an older ng installed and the user never edited, the setup menu's outdated, with the fix `ng setup`, then Install tracker.
  It only warns, and starts the agent all the same: the stray branch an outdated `github-projects` script links is clutter, not a broken start.
  It warns only of the ticket's own tracker, never of every outdated tracker on this Mac, which `ng setup` already lists.
  It warns on every start that runs that script, to get the ticket or to tell the tracker work has begun, once a start, and not on a start that runs no script.
  The warning lives in `ng start`'s diagnostics, since `ng check` does not exist yet.
  The screen says a start that succeeded with warnings started, then its first warning with its fix, on the bottom bar, which a key press clears as it clears "Started"; before this it dropped every warning of a start that did not fail.
  Decided 2026-12-31 (on #218): `children <ticket>` prints one JSON object whose `children` lists every ticket under the ticket, at any depth, each with its `ticket`, `title`, `open`, its `parent`, and the `blockers` that block it, which may be outside the ticket.
  A ticket with no children prints an empty list, never an error. ng refuses a reply that is not one tree under the ticket, as it refuses a `get` it cannot use.
  Decided by Nick 2026-12-31 (on #218): a child in another repo than the tracker's has no ticket of the tracker's prefix, so it is listed by its https address in place of one, and still counts toward the kind.
  Chosen in the pull request for #218: the `github-projects` seed reads children and grandchildren in one query, 100 to a list and 20 blockers to a child, and fails rather than read a list in part, or one holding an issue gh cannot see, since half the children could pick the wrong kind.
- v1. Epics are GitHub parent issues with sub-issues. Order comes from GitHub issue dependencies (blocked by). States come from open or closed with a reason, and the Project's Status field. Verified 2026-12-15 on the free org: the sub-issue and dependency endpoints, and the GraphQL `parent`, `subIssues`, `blockedBy`, `blocking` and `linkedBranches` fields, all work. No text parsing of "Blocked by #n".
- ~~v1. `ng start <epic>` hands the epic to the hub, which starts each sub-issue once its blockers are closed or merged, within a global cap, fairly across epics, skipping anything not labeled `v1`.~~
  Superseded 2026-12-30 (on #190): no scheduler starts tickets. An orchestrator decides when each of its workers starts, stops, restarts and is removed.
- v1. Each epic gets an orchestrator agent that plans first, adds dependencies with a comment saying why, answers workers from what the epic settles, asks Nick the rest, and records decisions on the epic issue.
  Superseded in part 2026-12-30 (on #190): an orchestrator is a kind of agent, built into ng as `worker` is, and the user starts it with `ng start orchestrator <ticket-or-name>`, on a ticket at any level or on a name. It gets its clones and the gh token by the same rules as any agent; the risk that text it reads steers it on GitHub is accepted, as it is for a worker.
  Decided 2026-12-30 (on #190): stopping or removing an orchestrator leaves its workers as they are. Once it is removed they are the user's.
  Decided 2026-12-30 (on #190), built 2026-12-31 (on #218): `ng start <ticket>` with no kind starts an orchestrator when one of the ticket's direct children is open, and a worker when none is, and says which it picked and why before it starts. `--json` gives the kind, and `picked` with `open_children`.
  A named kind decides it, and no children are read. A ticket that already has an agent starts that agent again, whatever its kind, and nothing is read.
  Children that cannot be read, as offline or from a script older than `children`, start nothing: ng says how to name the kind, and how to update a script ng shipped or add the command to one the user edited.
  Chosen in the pull request for #218: one argument not in a ticket's shape is misuse, saying a name needs its kind. One in a ticket's shape whose prefix no tracker file defines is a name too, and the start is refused with the same words.
- v1. The hub watches pull requests: wakes a worker on CI failure and on review comments including Nick's own, removes workers on merge, removes the orchestrator when the epic is done.
  Superseded in part 2026-12-30 (on #190): ng removes no worker on merge and no orchestrator when its work is done. The orchestrator removes its workers, and the user removes the orchestrator.
- ~~v1. Re-running `ng start <epic>` is always safe and only starts what is missing.~~
  Superseded 2026-12-30 (on #190), with the scheduler.
- v1. Decided 2026-12-15: the Mac-side runner is the only writer of the Project's Status field. Worker started sets In Progress, pull request opened sets In Review, and the Project's built-in workflow sets Done on merge or close. Workers never touch the Project. `ng setup` finds the Project, stores its field ids in `config.toml`, and checks that `gh` has the `project` scope.
- v1. `ng hub status`, `ng hub logs -f`, `ng hub stop`.
  Decided by Nick 2026-12-31 (on #203): the screen's top bar lights the hub beside Docker, as the design shows: a green `●` when it runs, answers and is this ng's version, a yellow `○` when it is missing, stopped, starting, restarting or another version, a red `✗` when it runs and does not answer, and a grey `○` until Docker answers. Each has its own symbol, so it reads without telling colours apart.
  Chosen in the pull request for #203: a hub in a state ng does not change, such as paused, is a red `✗`, since only the user can fix it.
  Chosen in the pull request for #207: `ng run` has a light beside the hub's, a green `●` while it runs, a yellow `○` while it does not, and a grey `○` when ng cannot tell. The top bar says what keeps agents from being woken, with the fix first, or why the selected agent is held.
- v2. Stacked sub-issues that start from a blocker's green branch.
- v2. Taking over a sub-issue assigned to someone else. One person for now.
- v1. Decided 2026-12-15, promoted from v2: everything that changes the machine takes a snapshot, plans as a pure function, then applies, under a per-agent lock, with no rollback and a rerun that finishes the job. See `ARCHITECTURE.md`.
- v1. Decided 2026-12-15: the hub never holds the Docker socket, the Claude token, or mounts of the Mac. It serves MCP and stores desired state and the schedule. An `ng run` process on the Mac, kept alive by launchd, reconciles actual containers to desired state, watches pull requests, and wakes agents. Any `ng` command also reconciles once, so a stopped launchd agent pauses epics rather than breaking them.
  Superseded in part 2026-12-30 (on #190): the hub holds no schedule. `ng run` applies the requests orchestrators make, wakes agents, and reads workers for them. It reaches the hub with `docker exec`, so the hub opens no port on the Mac and there is no second secret. `docs/adr/0011-the-hub-asks-and-the-mac-acts.md` says why.
- v1. The orchestrator gets `ng_request_start` and `ng_request_stop` for its own epic's workers. Whether a request applies at once or waits for the user's yes is a setting in `config.toml`. Every request is audited and visible in `ng ls`.
  Superseded in part 2026-12-30 (on #190): the requests are start, stop, restart and remove, for its own workers, and they apply at once by default. A start takes the choices of the screen's `N` form and a first instruction, and cannot start another orchestrator.
  Decided 2026-12-30 (on #190): `[agents] max_workers` in `config.toml` is how many workers may run at once on the Mac before an orchestrator's start is refused, 6 when the key is missing. ng leaves the key out of the file it writes. Workers the user started count, and the user can always start more.
  Decided 2026-12-30 (on #190): a worker the user stopped by hand stays stopped. Its orchestrator is refused, and told to ask the user, until the user starts the worker or says it may.
  Decided by Nick 2027-01-01 (on #208): an orchestrator starts only agents of the kind `worker`, and only running agents of that kind count toward `max_workers`.
  Decided by Nick 2027-01-01 (on #208): a request that no `ng run` takes within 90 seconds is withdrawn, and the orchestrator is told why. Nothing is done late.
  Decided by Nick 2027-01-01 (on #208): it is built in two pull requests, the second on the first's branch, with no release between their merges: first the requests, then `max_workers` and the user's own stop.
  Decided by Nick 2027-01-01 (on #208): the count of running workers on the screen's top bar is a ticket of its own.
  Decided by Nick 2027-01-01 (on #272): the count is of workers that run. One still being started takes a place under `max_workers` before it is counted, so a start can be refused while the top bar says `cap 5/6`.
  Chosen in the pull request for #272: a worker being started is counted once its container runs, as the limit counts it. The count follows an edit of `max_workers` within seconds. It is left out while `config.toml` is missing or cannot be read, and where it would cut any other words of the top bar.
  Decided by Nick 2027-01-01 (on #208): an orchestrator may start a worker on any added harness, and not only its own. Such a worker holds that harness's stored logins, as one the user starts does.
  Decided by Nick 2027-01-01 (on #208): an orchestrator's start builds its worker's image from the `Dockerfile` on a repo's default branch, as the user's own start does, without asking first. Branch protection is what guards that file.
  Chosen in the pull request for #208: a first instruction holds at most 8 KiB and goes in the worker's prompt, after its kind's. ng starts the harness with one fixed line that tells it to begin.
  Decided by Nick 2027-01-02 (on #277): a new agent the user starts on a ticket, of any kind, is told to begin with that same line. One the user starts on a name is not, and waits for them.
  Chosen in the pull request for #277: a worker an orchestrator asked for whose harness never came up is not told to begin by a start of the user's, which does not hold its first instruction. ng warns of that, as before, and the worker waits.
  Chosen in the pull request for #208: the same request made again while the first is open joins it, so a call that lost its connection does nothing twice. So does one made within 2 minutes of an answer that no call heard, which it then gets, with a warning that the worker may have changed since. Another request for the same worker in between ends the joining, and a joined request has 90 seconds again to be taken. An orchestrator has at most 32 open, and 32 calls waiting.
  Chosen in the pull request for #208: a request carried on after `ng run` died leaves a worker that ran since as it is. If it started a worker that the user then removed before the answer was kept, the worker is made again.
  Chosen in the pull request for #208: the user's stop is a file for each worker under `~/.local/state/ng/stopped`, written before the worker stops, so it needs no hub and no agent can reach it. A file ng cannot read holds back the orchestrator, and never the user. Only the word of the orchestrator, `user_agreed`, tells ng the user agreed, and the hub keeps it with the request. It lifts only a stop from before the request was first made, and for one run, so a later stop of the user's holds, and making the same call again is no new agreement. A request refused as its worker is counted takes no place under `max_workers`, and one refused after that lets its place go as it ends. An agreement also lifts a record of a stop that ng cannot read, since ng cannot tell when that stop was.
  Chosen in the pull request for #208: a restart of a worker that runs is never refused by `max_workers`, since it adds none, also when `ng run` died between its stop and its start. A worker a request left half made that no longer fits the limit is removed, as it never ran.
  Decided 2026-12-30 (on #190): a remove request first answers with the uncommitted files and unpushed commits that would be lost, and removes at once when there are none. Otherwise the orchestrator asks again, saying to discard them. ng never needs the user for it.
  Chosen in the pull request for #209: work that would be lost is, in each repo the worker clones and its linked worktrees, each file not committed that git does not ignore, each stash, and each commit on no remote. Not checked, and said so where it is asked: a file outside its repos, one git ignores, a commit only a tag or the reflog names, and a stash or commit inside a submodule. The reflog is left out because every amend and rebase leaves a commit in it. Nor is a file git was told to take as unchanged.
  Chosen in the pull request for #209: the answer that lists lost work gives it an ID, and a discard names that ID. The ID changes with each commit, stash and file, also one the list leaves out, with what is staged, with the size and time of each file, also below a folder git lists as one, and with the worker, so a discard never throws away what its caller was not told of. What a running worker does between the check and the removal, a few seconds at most for a small repo, is not checked again.
  Chosen in the pull request for #209: an answer lists as many names as fit in 16 KiB and counts the rest. A repo ng could not read, in whole or in part, counts as lost work until it is discarded. The audit keeps that answer, and the ID in the call that discards it, so it knows what was discarded also when `ng run` ends between the removal and its answer.
  Chosen in the pull request for #209: an orchestrator may remove a worker the user stopped, and ng keeps its record of that stop. A start of that name by an orchestrator is then refused until the user agrees, as for a stopped worker. The user's own start, `ng rm` or `X` ends it.
  Chosen in the pull request for #209: `ng rm` and the screen's `X` read the repos before they ask, so a stopped agent's question takes a few seconds, and it says what ng did not check. On the screen, keys answer it only once the user pauses, since it opens by itself. `ng rm --yes` reads nothing.
  Decided 2026-12-30 (on #190): an orchestrator reads each of its workers without waking it: its state and question, its log, and its diff. The log is the conversation the harness saves, plus what its screen shows now. The logins and tokens ng gave the worker are removed from what it reads.
  Decided by Nick 2026-12-31 (on #211): `ng logs` and `ng diff` read a stopped agent in a short-lived container made from the agent's own image, with no network and no capabilities, removed once read. The agent is never started, and git never runs on the Mac.
  Decided by Nick 2026-12-31 (on #211): a log entry shows what the person and the agent said in full. A tool call is one line, its name and a short input, and what it answered is cut to its first 10 lines, saying how many were left out.
  Decided by Nick 2026-12-31 (on #211): OpenCode's conversation is read with the `sqlite3` program, which its image installs, opening its database read-only with a fixed query.
  Chosen in the pull request for #212: an orchestrator has three tools for it. `ng_workers` lists its workers with the state, question or error, ticket, branch of each repo, and how many more may start. `ng_logs` gives a log newest first, a page at a time. `ng_diff` gives commits and changes. `ng run` reads through the use cases of `ng ls`, `ng logs` and `ng diff`, and the hub passes the answer on.
  Chosen in the pull request for #212: a read never waits behind a start, stop or removal of the same worker, and runs beside them. An orchestrator may have 8 reads waiting, counted apart from its 32 other requests, so reads never keep it from stopping a worker.
  Chosen in the pull request for #212: a page or an answer is at most 32 KiB, and says what it cut. A page ends at an entry and names it, so the next one carries on there while the worker works. One that began a new conversation since has to be read from the newest again. A log reaches as far back as `ng logs`, its newest 768 KiB, and says how much is older. A diff that is cut has no second page.
  Chosen in the pull request for #212: what Docker said of a failure goes to the log of `ng run`, and the orchestrator is told only that a part could not be read, and never a command only the user can run, such as the `ng rm` that `ng logs` suggests. The hub keeps the answer to a read until an orchestrator asks for something once 2 minutes passed, and its audit keeps its copy as for any call.
  Chosen in the pull request for #212: an orchestrator's row on the screen shows its name, its ticket's title and its status on the first line, and `2 working, 1 blocked, 0 done` on the second, each always there, or `No workers yet`. Stopped and waiting workers are in none of the three. While the hub does not answer, the second line is left out.
  Chosen in the pull request for #213: `ng_children` lists every ticket under an orchestrator's own, at any depth, with its title, whether it is open, its parent and what it waits for. It takes no ticket: `ng run` reads it from the orchestrator's container, found by the token it asked with. An orchestrator on a name is told it has no ticket.
  Chosen in the pull request for #213: an open ticket has `waits_for`, its blockers under the same ticket that are open, and `may_wait_for`, its blockers outside it. The reply of a tracker's `children` does not say whether an outside blocker is open, so the orchestrator is told to check it on the tracker, and the ticket never reads as ready. Saying it would need a change of the script's contract. Nor does a ticket under one that waits read as ready, which the tool and the built-in prompt say.
  Chosen in the pull request for #213: an answer is at most 32 KiB, as a read of a worker is. Closed tickets are left out first, and the answer counts those left out, and how many of them are open. It is one of the 8 reads an orchestrator may have waiting. Each call fetches the repos' mirrors, as `ng start` does, so it finds the tracker file as it is now.
  Chosen in the pull request for #213: what the tracker's script said of a failure goes to the log of `ng run`. The orchestrator is told that the children could not be read, and whether the tracker is outdated or not installed on the Mac.
  Decided by Nick 2026-12-31 (on #210): a question whose asker was moved to another orchestrator, taken back or removed does not stay open in the inbox it was sent to. It is closed in the transaction that moves or removes the asker.
  Chosen in the pull request for #210: `ng hand <worker> <orchestrator>`, `ng hand <worker> --back` and the screen's `H` run one use case. A worker another orchestrator has moves only once the user says yes, or with `--yes`. Taking one back asks nothing. Each holds the worker's lock, so a worker being started, stopped or removed is refused until that ends.
  Chosen in the pull request for #210: an agent of any kind but `orchestrator` can be handed over, running or stopped. One made with no token, or for another ng's hub, is refused with how to make it again, and one the hub does not know yet with the `ng start` that makes it known.
  Chosen in the pull request for #210: every request still open about the worker is refused in the transaction that moves it, those ng had begun included, so what was read of it by then is never given out. An answer no call had heard yet is replaced by the refusal too. For a start, stop or removal that ng had begun, the refusal says it may have been done. An `ng_workers` of the orchestrator it leaves is refused too, and says to call it again. A stop ng had begun holds the worker's lock, so it ends before the worker can move.
  Chosen in the pull request for #210: the worker, the orchestrator it goes to and the one it leaves each get a message from `hub`. Done again, nothing moves and no one is told.
  Chosen in the pull request for #210: a question is closed with no answer when its asker and its receiver can no longer reach one another, either way round, and the hub tells an asker that is still there. The upgrade of the store closes those whose asker was already removed. One between two workers whose orchestrator was removed before the upgrade stays open until either is moved or removed. Whether one agent reaches another is checked in the transaction that keeps the message, so none lands after a move.
  Chosen in the pull request for #210: a plain message or an answer between two agents that can no longer reach one another stays in its receiver's inbox, and its receiver is woken for it once more as before. When it is still not closed, only its sender is told, and nothing of how the receiver is doing.
  Chosen in the pull request for #210: `ng hand --json` gives `orchestrator` and `from` as `null` when it was refused, since ng may not know whose the worker is.
  Not decided (on #210): what becomes of messages and questions open to an agent that was removed, when a new one takes its name. They stay open, as before.

## Brain and knowledge

- v2. Decided 2026-12-15: the brain is a private git repo, `northgain/brain`, shared by `northgain/cli` and `northgain/monorepo`, holding one Markdown card per file. `ng` owns the clone, a background fetch, a local full-text index that is only a cache, and the commands `ng brain search`, `recent`, `add`, `rate`, `forget` and `lint`. Search is local and never waits on the network. See `docs/adr/0002-brain-is-cards-in-git.md`.
- v2. Decided 2026-12-15: cards are typed `error-fix`, `gotcha` or `how-to`, with no session summaries and no decision cards. A decision lives in the ADRs of the repo it governs. A new card is committed straight to `cards/` on `main` with no pull request, and there is no inbox.
- v2. Decided 2026-12-15: every card has a `score` from 0 (bad) to 10 (fantastic), starting at 5. `ng brain rate <card> up` or `down` moves it by one. A card ranks lower as the day it was last rated up gets older, a high score fades slowly and a low one fast, and `ng brain lint --fix` deletes a card that has outlived its time or reached 0.
- v2. Decided 2026-12-15: search covers cards only. Indexing each repo's `docs/` is a later feature.
- v2. Decided 2026-12-15: the Mac half of the brain is built early, beside the open `v1` tickets, because Nick asked. It stays `v2`: version 1 ships without it. Agents in containers get the brain after the v1 containers exist. Epic #14.
- v2. Decided 2026-12-15: when an agent searches the brain and when it writes a card are rules in each repo's `CLAUDE.md`, not in ng's prompts. An agent gets the newest promoted cards for its repo at session start.
- v1. In its place, the repo's own `docs/` and memory are what agents read.

## Engineering commands

- v1. `ng gen`: Buf lint, breaking check, Connect generators, sqlc.
- v1. `ng db`: Postgres up, `migrate up`, `migrate down`, `reset`, `psql`, using goose, against the shared container or an agent's database.
- v1. `ng test`, `ng lint`, `ng build` for the Go API and the Solid web app, the same commands CI runs.
- v1. `ng deploy <env>`: blue-green over SSH to the RackNerd box with the Caddy flip, `ng rollback`, Tuesday to Thursday guard with `--force`.
- v2. `ng release`: tag, notes, GitHub release for ng itself and for the product.
- v2. `ng flags`: list rollout flags older than 60 days.

## Onboarding

A clunky setup that is hard to understand hurts most.
So the first requirement is about how setup feels, not what it checks.

- v1. No wizard. No full-screen forms, no fields to tab between, no hidden state. Setup is a conversation in plain text: one step at a time, each step says what it is for, what it is about to do, and what it needs from you, then does it and shows the result.
- v1. `ng setup` is the only setup path, for a person and for a Claude alike. Run by a person it walks the steps and asks plain yes-or-no questions. Run with `--check` it only reports, as a checklist with `ok`, `missing`, `broken` or `optional` and the exact command that fixes each open one, and `--json` gives the same to an agent.
- v1. Decided 2026-12-15: `ng setup` prints the whole checklist first, then walks only the open items, one question at a time. Each item is one line with a mark and its name: ✓ ok, ✗ missing or broken with the word after it, ! optional. Changed 2026-12-15 from emoji to these plain marks, green, red and yellow on a terminal that wants colour, the same marks `scripts/check.sh` prints. `--json` keeps the state as a word.
- v1. Decided 2026-12-15: setup has a step to pick the harness, shown even while Claude Code is the only choice, and the choice is stored in `config.toml`. The sign-in step that follows belongs to the picked harness: setup asks the harness what credential it needs and how to get it, stores it, and never names a harness itself. The auth part of the `Harness` interface is built in this slice.
- v1. Decided 2026-12-16: `ng setup` writes a missing `config.toml` before it prints the checklist, so the list opens with `✓ Config` and a note that ng wrote it, or `✗ Config broken` when the write fails. `--check` still writes nothing and reports it missing.
- v1. Decided 2026-12-16: after the checklist and the open items, `ng setup` on a terminal asks "What next?" with two choices, Manage harnesses and Done, so setup still has something to offer when every check is ok.
  Manage harnesses opens the harness part of the flow. `--check` and `--json` never ask.
  Decided 2026-12-16: Manage harnesses lists each added harness with its state, then Add a harness and Back. Picking a harness offers Log in again, Log out and Back.
  Decided 2026-12-16, superseding the line above: Manage harnesses shows one row per harness and provider, each with whether it is logged in, then offers each added harness by number, then Add a harness and Back.
  Decided 2026-12-16: picking a harness offers Log in, Log out, Remove and Back. Log out is hidden when the harness has no stored login. Log in and Log out ask for the provider when the harness has more than one, and that question ends with Back.
  Decided 2026-12-16: after an action the menu prints its result in the words of the matching `ng harness` command, then shows the same harness's menu again with its states read again. A result that worked is green with `✓`; a failure is red with `✗` and returns to the same menu, never ending setup. Red is only for a failure, so a logout that worked is green.
  Decided 2026-12-16: Ctrl-C at any menu ends `ng setup` with exit 130 and undoes nothing already done. Back is the only way up a level.
  Decided 2026-12-16: the menu shows whether or not checks are open. On Done, setup checks everything again, prints the checklist again when anything changed, and takes its exit code from that second look.
  Decided 2026-12-16: a harness `config.toml` names that ng does not support shows in Manage harnesses as a row marked not supported, with no number to pick.
  Decided 2026-12-16: Add a harness lists the harnesses not yet added, then Back, and is hidden when none are left. Adding one goes straight to its log in, which can be skipped.
  Decided 2026-12-16, superseding the 2026-12-15 pick step and the menu lines above: harnesses are optional, so `ng setup` never starts a harness pick or a login by itself. It writes a missing `config.toml`, prints the checklist and the open items, then on a terminal asks "What next?" with 1. Harnesses and 2. Exit.
  Decided 2026-12-16: Harnesses lists every harness ng supports, added or not, as one row per harness and provider with its state; a harness not added is one row marked not added. Then each harness by number, then Back. There is no separate Add a harness choice.
  Decided 2026-12-16: picking an added harness offers Log in, Log out and Back (Remove comes with #57). In the menu, Log in always asks for the provider, ending with Back, because the token prompt has no way back. Picking a harness not added offers Add and Back, and Add offers its login, which can be skipped, as `ng harness add` does.
  Decided 2026-12-16: the same actions are `ng harness` subcommands. `ng harness login <harness> [provider]` asks for the provider when the harness has more than one, and replaces a stored credential only after the new one is in hand.
  Decided 2026-12-16: `ng harness logout <harness> [provider]` asks which provider when it is left out and the harness has more than one, confirms, and takes `--yes` for an agent.
  Decided 2026-12-16: `ng harness logout` has `--json` in v1, as every command an agent may call does. It carries the same facts as the text: each login removed and each already gone.
  Decided 2026-12-16: `ng harness logout --json` never asks. Without `--yes` it removes nothing and exits 2, as a run with no terminal does.
  Decided 2026-12-16: `ng harness logout` takes only an added harness, as `ng harness login` does. Any other name is misuse.
  Decided 2026-12-16: `ng harness logout --yes` with no provider named logs out of every provider of the harness, with or without a terminal, and asks nothing.
  Decided 2026-12-16: answering no to `ng harness logout`'s question prints "Nothing removed." and exits 0.
  Decided 2026-12-16: `ng harness ls` prints one row per harness and provider with whether it is logged in, and `--json` gives the same.
  Decided 2026-12-16: `ng harness ls`'s `LOGGED IN` column is one of `yes`, `no`, `malformed` and `unknown`, the states `ng setup --check` already tells apart. `--json` adds the reason for `malformed` and `unknown`.
  Superseded 2026-12-20 on Nick's call (#101): a login's state is in the setup menu's words everywhere, text and `--json` alike. The column is `LOGIN`, and it and `--json`'s `state` are one of `logged in`, `not logged in`, `malformed` and `unknown`. An unsupported harness's row says `not supported by this ng`, as in the menu. This supersedes the `LOGGED IN` column, the `unsupported` row and the `state` values below.
  Decided 2026-12-16: `ng harness ls` with no `config.toml` fails with exit 1 and says to run `ng setup`. A broken file fails with its path and the parse error, as `ng harness add` does.
  Decided 2026-12-16: `ng harness ls` lists a harness in `config.toml` that ng does not support as one row, with provider `-` and `LOGGED IN` `unsupported`. `--json` gives it `"supported": false`.
  Decided 2026-12-16: `ng harness ls` exits 0 when the Keychain does not answer for a login, and that row shows `unknown`.
  Decided 2026-12-16: once the Keychain gives no answer for one login, `ng harness ls` and `ng setup` ask it about no more logins in that look at the logins, and mark every login after it `unknown`. A Keychain waiting on a dialog then costs one timeout per look, not one for each login. `ng setup` looks again after a login, and that look asks the Keychain anew, so a dialog answered meanwhile is seen.
  Decided 2026-12-16: a harness is ready when any of its providers has a good login, whatever its other providers' logins are. `ng setup`, `ng harness add` and `ng harness ls` judge it by this one rule; `ng harness ls` still shows each other provider's own state. ng cannot tell whether a harness is logged in only when no provider has a good login and one could not be read, and then it starts no login, and `ng setup` does not add a harness picked in that run. `ng harness add` still adds it, as it keeps a harness whatever the login does.
  Decided 2026-12-16: a wait on one provider's login can leave a good login to a later provider unread, so the harness reads as one ng could not check, never as missing. A Keychain waiting on a dialog would most likely make every later read wait too.
  Decided 2026-12-16: `ng harness ls --json` prints `{"harnesses": [{"harness": "<id>", "supported": <bool>, "logins": [{"provider": "<id>", "state": "yes|no|malformed|unknown", "reason": ""}]}]}`, one entry per harness. An unsupported harness has an empty `logins`.
  Decided 2026-12-16: ng supports a fixed set of harnesses, built into the binary: `claude-code` and `opencode`. `ng harness add <harness>` takes only a name from that set, records it in `config.toml`, then offers to log in. Any other name is misuse, and the error lists the supported ones. Adding one already added changes nothing and says so.
  Decided 2026-12-16: the supported set is the harnesses `cmd/ng` builds into the binary, and no list of names is written anywhere else. Today that is `claude-code` and `opencode`.
  Decided 2026-12-16: `ng harness add` has `--json`. It never asks: it adds the harness, offers no login, reports whether it was added or already there, and exits 0.
  Decided 2026-12-20 on Nick's call (#101): `ng harness add --json` says whether the harness is logged in as `login`, in the same words as `ng harness ls --json`'s `state`, in place of the `logged_in` bool.
  Decided 2026-12-16: `ng harness add` with no terminal adds the harness and exits 0. Its last line says the login is still missing and names `ng harness login <harness>`.
  Decided 2026-12-16: a harness `ng harness add` added stays added whatever the login after it does. Skipping the login exits 0, Ctrl-C exits 130, and a failed login exits 1. Each prints the add first, and the two with no login end by naming `ng harness login <harness>`.
  Decided 2026-12-16: `ng harness add`'s login offer always lists the harness's providers then Skip, even when it has one provider: Claude Code shows `1. anthropic  2. Skip`. `ng setup`'s own first login keeps no Skip.
  Decided 2026-12-16: `ng harness add` for a harness already added prints that it is, offers no login, and exits 0. When the harness has no login, a line names `ng harness login <harness>`.
  Decided 2026-12-16: `ng harness add` with no `config.toml` fails with exit 1 and says to run `ng setup`. A broken file fails with its path and the parse error. Writing the file stays `ng setup`'s job.
  Decided 2026-12-16: `ng harness rm <harness>` takes an added harness, confirms, logs out of every provider it has, and takes it out of `config.toml`. `--yes` skips the question. In `ng setup`, picking a harness also offers Remove.
  Decided 2026-12-16: `ng harness rm` follows `ng harness logout`'s rules. It has `--json`, which carries each login removed and each already gone, and says whether the harness was taken out of `config.toml`.
  `--json` never asks: without `--yes` it removes nothing and exits 2, as a run with no terminal does. A harness that is not added is misuse. Answering no prints "Nothing removed." and exits 0.
  Decided 2026-12-16: `ng harness rm` may remove the last harness. Its question then says so: "Remove Claude Code? It is your only harness, so no agent can start until you add one."
  Decided 2026-12-16: `ng harness rm`'s question names only the logins that are stored. With none stored, it asks only "Remove OpenCode?".
  Decided 2026-12-17: `ng harness rm` also takes a name in `config.toml` that ng does not support. It has no logins, so it only takes the name out of `config.toml`, and the question is "Remove foo?". Setup's error for such a name gives `ng harness rm <name>` as the fix.
  Decided 2026-12-17: when the Keychain does not answer as `ng harness rm` looks for the stored logins, it fails with exit 1, changes nothing, and says the Keychain did not answer, as `ng harness logout` does.
  Decided 2026-12-17: after Remove in `ng setup`'s menu, the menu goes back to the Harnesses list, which shows the removed harness as not added. Answering no stays on the harness's page.
  Decided 2026-12-17: "It is your only harness" counts only the harnesses ng supports, because a name it does not support cannot start an agent.
  Decided 2026-12-16: the words are login and logout, never sign-in, in commands, flags and everything ng prints.
  Decided 2026-12-17: the harness is picked when an agent starts, never fixed by its kind. `config.toml` names a default harness; `ng start` uses it unless `--harness` names another, and the TUI later shows the default already picked. `ng-base` holds every harness ng supports, so any agent can run on any of them.
- v1. Every step explains itself in one or two sentences before it runs: why ng needs it, what it will change on this Mac, and how to undo it. Nothing happens that the user did not just read about.
- v1. Setup is idempotent and resumable. Running it after any step, or after a failure, is always safe and picks up where it stopped. Progress is visible: step 3 of 9, what is done, what is left.
- v1. Install is one command from the README that downloads the release, verifies the checksum, puts `ng` on the PATH, and prints the next command. The binary is codesigned and notarized so a browser download also runs.
  Decided 2026-12-28: signing and notarizing move to v2. v1 installs only from the terminal, with `ng update` and a `curl` line in the README, which macOS does not check.
  Decided 2026-12-29 (on #159): the README gives three lines chained with `&&`, so a wrong checksum installs nothing. They move `ng` into `~/.local/bin` and end with `ng version`, not the next command, and the README shows the line that puts `~/.local/bin` on the PATH, for the user to run.
- v1. Prerequisite checks are complete and specific: Docker Desktop running with enough memory and disk, `gh` installed and authenticated with the scopes ng needs, Xcode command line tools, PATH, shell completion. A failing check names what it looked for and the exact value it saw.
  Decided 2026-12-22 (#139): ng runs no tmux on the Mac, so setup does not look for it; the tmux inside an agent's container stays.
- v1. Decided 2026-12-15: ng never installs anything on the Mac. Setup only looks for each program and reports what it found. A fix is a command printed for the user to run, and no code path runs an installer.
- v1. Fixes that need no secret and no install are done by ng itself: write config, write the default prompts and templates, create the mirror, pull images, start services.
- v1. Decided 2026-12-16: ng never runs a harness, or any other program, to log in. Nothing has to be installed on the Mac for a login.
  For each provider, ng prints how to make its token, asks for it without echo, checks its shape, and stores it in the Keychain.
  Claude Code's anthropic login takes only the token `claude setup-token` prints, which the user runs themselves. No other kind of token is accepted.
  This supersedes the three lines below on driving `claude setup-token` and on the pseudo-terminal.
- Superseded 2026-12-16. v1. The only secret ng asks for is the Claude token. Decided 2026-12-15 after a live probe: `claude setup-token` runs fine on a pseudo-terminal (it refuses only inside a Claude Code session, so ng clears `CLAUDECODE` from its environment), prints a sign-in URL, waits for the authorization code, then prints the token. ng drives it: it opens the URL in the browser, takes the code from the user, writes it to the pty, captures the token, stores it in the Keychain, and prints only "saved". Run by a person, the code is a plain prompt in the terminal. Run by a Claude, the code goes into a macOS dialog that ng opens, and the command returns at once; the token never passes through chat.
- Superseded 2026-12-16. v1. Decided 2026-12-16 after a second probe, refining the line above for a person at a terminal: `claude setup-token` opens the browser itself, honouring `$BROWSER`, with a URL whose localhost callback finishes the sign-in with no code to paste.
  After a few seconds it also prints a second URL and asks for a pasted code, as a fallback.
  ng lets the harness open the browser, shows the fallback URL and a prompt for the code without echo, and takes whichever finishes first.
  A wrong code shows the harness's own reason and asks again; Claude Code restarts its sign-in after a rejected code, so the fallback URL can change.
  ng does not ask "Open the browser?" first.
  This is the loopback flow of RFC 8252, which `gh auth login` and `gcloud auth login` also use.
- Superseded 2026-12-16. v1. Decided 2026-12-15: the pseudo-terminal comes from the `creack/pty` module, pure Go with no cgo. It lands in its own pull request with its ADR. macOS's `script` tool and hand-written syscalls were considered and rejected.
- Deferred 2026-12-16 on Nick's call: the macOS dialog for a Claude driving the login, #13, is closed as not planned. v1. Any command that opens a dialog returns at once with "dialog open", and the next `ng setup` reports the result, so no caller needs a long timeout.
- v1. No app definitions to copy and no TODOs to fill. No env file to hunt for: `.ng/apps/<name>/env.example` is in the repo and setup copies it once and says where.
- ~~v1. Setup ends with a real test: a throwaway agent boots while its log streams with progress, ng verifies the app set up and served, then removes it. A failure shows the log and the fix.~~
  Superseded 2026-12-17: setup never starts a container, not even under `--check`. It checks that its dependencies, Docker first, are installed and running.
- v1. `ng doctor` is `ng setup --check` for an installed machine, adding the hub, services, orphaned resources, image staleness and disk use, with `--fix`.
- v1. `ng update` replaces the binary, then rebuilds images and restarts the hub on the next command, telling the user what it did.
  Decided 2026-12-28: `ng update` downloads the release itself over HTTPS, with no `gh` and no token, because `northgain/cli` is made public.
  Decided 2026-12-28 (on #158): `ng update` leaves a build that is not a release as it is, such as one built from source, and says so.
  It checks the download against the release's `checksums.txt` and that it prints its version, then renames it over the running program in the same folder, so any problem leaves ng as it was.
  Accepted 2026-12-29 on Nick's call (on #158): the checksum comes from the same release as the binary, so it catches a broken download, not a forged release.
  Every agent holds the gh token that `scripts/deploy` publishes with, so an agent misled by an issue could publish a release that `ng update` installs on the Mac.
  Signing releases with a key kept only on the Mac is a ticket of its own.
- v2. The screen says when a newer release than this ng is out, naming `ng update`, at the right of the bottom bar.
  Decided 2026-12-30 by Nick (on #161): a bar too crowded for its own words, the notice and the refresh time leaves out the refresh time first, then the notice, so the key hints and the agent the keys go to always show.
  Where only the refresh time fits, it shows alone, as before #161.
  Decided 2026-12-30 by Nick (on #161): it reads `↑ v0.3.0 is out: ng update`, and a window too narrow for the lists beside the session leaves it out, as it leaves out the refresh time.
  Decided 2026-12-30 by Nick (on #161): the screen looks once, as it opens, without waiting on the answer, and says nothing when the look fails or ng cannot tell, such as for a build from source.
- v1. `ng uninstall` removes every container, volume, network, image, Keychain entry and config directory it created, after one confirmation that lists them.
- v1. The monorepo carries a `/ng-setup` skill, so a Claude in the repo can drive setup without the checklist teaching it.
- v2. Linux support for a second developer or the prod box.

## Configuration

Prompts, the pull request template and title format, skills and rules hard-coded in Go strings and bash heredocs cannot change without a release.
ng ships defaults but every one of them is a file the user owns.

- v1. Everything configurable lives under `~/.config/ng/`. ng writes the defaults there as real files on first setup, so they are visible and editable from day one, and never overwrites a file the user changed.
- v1. `config.toml` holds settings: ports, epic cap, default model, branch pattern, labels, diff command. Strict keys, comments preserved, ng rewrites only the keys it owns.
  Decided 2026-12-18: `config.toml` stays lean. A setting with a sensible default, such as a limit or a timeout, is not written into the file; ng uses its own default when the key is missing, and a value the user adds wins. `skills/ng-setup/SKILL.md` lists every such key with its default.
  Decided 2026-12-22 (#139): ng runs no tmux on the Mac, so `config.toml` has no tmux prefix.
- v1. `prompts/<kind>.md` is the system prompt appended for each agent kind: worker, named, orchestrator, review. Placeholders for issue, app and hub are documented at the top of each file.
  Decided 2026-12-21 (on #115): the placeholders are Go template syntax, such as `{{.Ticket.Title}}`, so a section only an agent on a ticket needs sits inside `{{if .Ticket}} ... {{end}}`. The ticket's text is data, never read as a placeholder.
- v1. `prompts/first-<kind>.md` is the first message each kind gets.
  Superseded 2027-01-02 (on #277): a new agent on a ticket gets one fixed line, whatever its kind, and one the user starts on a name gets none.
- v1. `pr/template.md` and `pr/title.txt` set the pull request body and title format. `pr/labels.toml` says which labels a worker adds.
  Superseded 2026-12-19: ng has no `pr/`. The body template, title format and labels are the repo's own (see Agents).
- v1. `skills/` holds skills ng installs into every agent, such as how to open a pull request; the user edits or replaces them.
- v1. `rules.md` is free text appended to every prompt, for the user's own standing instructions.
- v1. `ng config show` prints the effective value of any setting with where it came from. `ng config diff` shows every file that differs from ng's default. `ng config reset <file>` restores one default.
- v1. A change to a file reaches agents started after it. `ng config check` validates everything, including that every placeholder in a prompt is one ng knows.
- v2. A repo-level `.ng/` overlay for settings that belong to the project rather than the person, such as the branch pattern or labels, layered under the host's files.
  Superseded in part 2026-12-22 (on #129): a kind's files are a `v1` repo-level overlay, layered over the Mac's: a repo's or an app's `.ng/agents/<kind>/` beats `~/.config/ng/agents/<kind>/` (see Agents). Other settings stay `v2`.

## Working rules

- v1. Docker through the CLI, but every list and inspect goes through typed helpers parsing `--format '{{json .}}'`, and tests fake those helpers, not argv.
- v1. One service interface so start, remove, attach, kill and down iterate a list.
- v1. `command.Runner` as the single seam, `fakeRunner` tests, Docker-tagged tests, a base-image shell test with its own tag.
- v1. CI: pinned actions, tidy and gofmt gates, lint versions from `mise.toml`, release script that refuses unless clean, green and tagged.
  Decided 2026-12-28: a release is built in GitHub Actions when a tag is pushed, after the same checks CI runs, not by a script on the Mac.
  Decided 2026-12-28: the workflow builds with plain `go build` and `shasum`, not GoReleaser, since ng ships one Mac binary.
  Superseded 2026-12-28 (on #157): `scripts/deploy major|minor|patch` releases from Nick's Mac, not GitHub Actions.
  It refuses unless on a clean `main` equal to `origin/main` with CI passed, and never releases a commit twice.
  It builds `ng-darwin-arm64` from a fresh clone with the Go `mise.toml` pins, checks it prints the new tag, and writes `checksums.txt`.
  GitHub makes the tag only when it publishes the release, so a failed build or release leaves no tag.
- v1. ADRs in `docs/adr/`, short, dated, superseded ones kept.
- v1. Tickets for ng itself in GitHub Issues on `northgain/cli`, labeled `v1` or `v2`.
- v1. Decided 2026-12-22: ng has no limit on its lines of Go. The 15,000 line goal is gone.

## Left out of ng, on purpose

| Feature | Why it is out | Return |
| --- | --- | --- |
| tmux Workers screen with floating panes, process-per-modal, synthesized mouse clicks, drag-resize | 11.7k lines, tmux 3.8 only, untestable in CI, the part most likely to break on an upgrade | Replaced in v1 by one screen in one process, decided 2026-12-22 (#139) |
| Review Log page and standup notes | One developer, no standup | No |
| Brain page in the TUI | The brain itself is v2 | With the brain |
| Second brain of Haiku cards from every session in a local SQLite file | Noisy, no retention, not shareable. Redesigned as cards in git, ADR 0002 | v2, redesigned |
| OAuth MCP proxy and sign-ins through the hub | No OAuth-only MCP server in our stack | If one appears |
| Obsidian vault clone and work log | Team feature; our docs are in the repo | No |
| Study sessions and `--grill` into Linear | Our grilling runs in Claude Code with the repo open | No |
| Interactive code review walk, posting reviews, GIFs | A plain review agent kind reads the pull request and reports; posting is by hand | Maybe v2 |
| Server-only copies of other apps and `needs` | One monorepo, one checkout runs the stack | No |
| Claude picks which apps a ticket needs | One app per worker is chosen by the issue's label or path | No |
| OpenSearch | Not in our stack | No |
| Linear: token, MCP server, branch names, relations | GitHub Issues is the tracker | No |
| Stacked sub-issues, take-over of a teammate's ticket | One person, sequential merges are fine | v2 |
| Separate setup wizards | One setup path | No |
| App definitions on the Mac, with a sync step | Definitions live in the repo | No |
| Build secrets per app, MCP token library per app | None needed yet; add when an app lists one | When needed |
| Drag-and-drop files and Ctrl+V images into the attached session | Inside ng's own screen no relay is needed | v1, decided 2026-12-22 (#139) |
| VS Code attach settings | Unused | No |
| Prompts, PR template and rules hard-coded in Go and bash | They are files under `~/.config/ng/` | No |
| Public internet from agents | Kept for v1, allowlist proxy is v2 | v2 |
| `plan.md` as the backlog | GitHub Issues | No |

## Open questions for the grill

All five decided 2026-12-15. See the lines marked "Decided" above.
