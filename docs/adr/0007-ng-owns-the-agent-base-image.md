# 7. ng owns the agent base image, kinds extend it

Date: 2026-12-17.
Status: accepted.

## Context

With the agent Dockerfile hard-coded, adding a tool means changing ng.
An editable Dockerfile under `~/.config/ng/` would fix that, but ng never overwrites a file the user edited.
A user who edited it would stop getting firewall fixes and harness upgrades, and could remove the sandbox by accident.

## Decision

ng builds `ng-base` from files inside the binary: the sandbox, the firewall, the boot script and every harness ng supports, each download pinned and checksummed.
The image is tagged by a hash of its files, so a new ng rebuilds it and an unchanged one never does.
An agent kind may add an optional `Dockerfile` in `~/.config/ng/agents/<kind>/`; a kind without one runs on `ng-base` as it is.
Amended 2026-12-19: the `Dockerfile` starts `ARG BASE` then `FROM ${BASE}`, never naming ng, and ng passes the image below it as `BASE`: `ng-base`, then the kind, then each app's `Dockerfile`.

A kind's `Dockerfile` is the user's own code and is trusted as such.
Amended 2026-12-22: the repo an agent clones, or an app in it, may ship the kind's `Dockerfile` too, and ng builds it without asking, from the folder it is in.
The `docker run` flags (dropped capabilities, `no-new-privileges`, no Docker socket, no Mac mount) still bound what any image can do.
Amended 2026-12-21 (on #114): an agent on a ticket has one Mac mount, its repo's mirror, read-only at `/mirror`, which it clones from. It holds only what the agent's gh token can already read.
Amended 2026-12-29 (on #177): an agent that clones several repos has one such mount for each, the first at `/mirror` and the others at `/mirrors/2` and on. They are the only Mac mounts, all read-only.
ng does not force its own boot script or user on a kind's image, so a `Dockerfile` that sets `ENTRYPOINT` or `USER` skips the firewall and keeps the boot capabilities, at the user's own risk (decided 2026-12-19).

Amended 2026-12-22 (on #141): `ng-base` has a build stage that compiles ng's own activity program from source inside ng, with a Go image pinned by digest.
The harness runs through that program, and no Go reaches the finished image.
A Linux binary built ahead and packed into ng was rejected, because a plain `go build` or `go run` of ng would leave it out.

## Considered options

- The whole Dockerfile written once as a default the user may edit: rejected, because an edited copy never gets ng's security fixes.
- Hard-coded: rejected, because a kind that needs a tool would install it on every start.
- One image layer per harness: rejected, because the harness is picked when an agent starts, so any agent may need any harness.

Industry standard practice is a maintained base image extended with `FROM`, as Dev Containers and Docker's official images do.
