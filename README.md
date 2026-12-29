# ng

NorthGain's engineering CLI.
One tool to build, run, test, review and ship everything in the `northgain` organization, with Claude Code agents working in isolated Docker containers.

Status: design.
The requirements and the decisions behind them live in `docs/`.

## Install

ng runs on a Mac with Apple silicon.
Paste these lines into a terminal.
They download the latest release and its checksum, check the binary against it, move it into `~/.local/bin`, and print its version.
If the checksum differs, they stop and install nothing.

```sh
curl -fsSL --proto '=https' --fail-early -O https://github.com/northgain/cli/releases/latest/download/ng-darwin-arm64 -O https://github.com/northgain/cli/releases/latest/download/checksums.txt &&
shasum -a 256 -c checksums.txt &&
chmod +x ng-darwin-arm64 && mkdir -p ~/.local/bin && mv ng-darwin-arm64 ~/.local/bin/ng && rm checksums.txt && ~/.local/bin/ng version
```

If typing `ng` later says `command not found: ng`, put `~/.local/bin` on your PATH:

```sh
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc && exec zsh
```

## Development

Tools are pinned in `mise.toml`.

```sh
mise install      # Go and the linter
mise run hooks    # once per clone: run the checks before every push
mise run check    # format, vet, lint, seam and ADR checks, every test under -race, build
```

How the code is structured is in `ARCHITECTURE.md`; the rules every file follows are in `CODING_STANDARDS.md`.
