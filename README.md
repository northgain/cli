# ng

NorthGain's engineering CLI.
One tool to build, run, test, review and ship everything in the `northgain` organization, with Claude Code agents working in isolated Docker containers.

Status: design.
The review of its predecessor, `pf` (wellstone-solutions/dev-cli), and the decisions that follow from it live in `docs/`.

## Development

Tools are pinned in `mise.toml`.

```sh
mise install      # Go and the linter
mise run hooks    # once per clone: run the checks before every push
mise run check    # format, vet, lint, seam and ADR checks, every test under -race, build
```

How the code is structured is in `ARCHITECTURE.md`; the rules every file follows are in `CODING_STANDARDS.md`.
