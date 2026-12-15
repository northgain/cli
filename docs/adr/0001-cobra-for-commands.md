# 1. Cobra for commands

Date: 2026-12-15.
Status: accepted.

## Context

ng needs nested commands (`ng hub status`, `ng db migrate up`), flags, help text and shell completion.
`CODING_STANDARDS.md` puts the standard library first, and requires an ADR for every third-party module.

## Decision

Commands are built on `github.com/spf13/cobra`.

## Why the standard library is not enough

The `flag` package parses flags for one command.
Nested commands, generated help, "did you mean" suggestions and shell completion would all be ours to write and maintain, and shell completion is a v1 requirement.

## Options weighed

- **Standard library `flag`.** No dependency, but everything above becomes our code.
- **urfave/cli.** Simpler than Cobra, with a smaller community and weaker completion.
- **Kong.** Commands as tagged structs, which fits our input structs, but a much smaller community.
- **hashicorp/cli.** Very small, and no shell completion of its own.
- **Cobra.** The industry standard: Kubernetes, Docker and the GitHub CLI use it, so its behaviour is what users already expect.

## Consequences

- Cobra brings `github.com/spf13/pflag`, and `github.com/inconshreveable/mousetrap` on Windows only.
- Cobra's own idiom is package-level command variables wired in `init`. ng does not follow it: each command is built by a constructor, as `ARCHITECTURE.md` describes, so there is no package-level state.
- Help and error text come from Cobra, so an upgrade can change the golden files.
