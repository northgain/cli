#!/bin/sh
# Fails when Go code outside a seam's package names what that seam hides, or when any Go file uses cgo.
set -eu
cd "$(dirname "$0")/.."

# Only this checkout's own files: agent worktrees and other ignored trees are not ng's source.
sources() {
	git ls-files --cached --others --exclude-standard '*.go' | sed 's|^|./|'
}

failed=0

# names prints each Go line that matches the words $2, outside the harness packages $1.
# cmd/ng wires the adapters in and the architecture test lists the packages, so there the package name alone is allowed.
names() {
	packages=$1 words=$2
	sources | grep -vE "^\./internal/harness/($packages)/" | xargs grep -HniE "$words" |
		grep -vE "^\./cmd/ng/[^:]*:[0-9]+:[^\"]*(\"github\.com/northgain/cli/internal/harness/($packages)\"|($packages)\.[A-Za-z]+)[^\"]*\$" |
		grep -vE "^\./architecture_test\.go:[0-9]+:[^\"]*\"internal/harness/($packages)\"[^\"]*\"?[^\"]*\$" || true
}

# OpenCode logs in to Anthropic too, so Anthropic may be named by either harness.
claude=$(names claudecode claude; names 'claudecode|opencode' anthropic)
if [ -n "$claude" ]; then
	echo "Only internal/harness/claudecode may name the harness:"
	echo "$claude"
	failed=1
fi

opencode=$(names opencode opencode)
if [ -n "$opencode" ]; then
	echo "Only internal/harness/opencode may name the harness:"
	echo "$opencode"
	failed=1
fi

# ng update reads its own latest release, so internal/release alone may name that one address.
tracker=$(sources | xargs grep -HniE 'api\.github\.com|graphql|sub_?issues|projects?v2|blocked_?by|issue_dependencies|linkedbranches|/issues|"gh", *"(api|issue|project)"' |
	grep -vE '^\./internal/release/release\.go:[0-9]+:[^"]*"https://api\.github\.com/repos/northgain/cli/releases/latest"[^"]*$' || true)
if [ -n "$tracker" ]; then
	echo "No Go code names GitHub's issue, project or dependency APIs; a tracker's script does:"
	echo "$tracker"
	failed=1
fi

cgo=$(sources | xargs grep -HnE '^(import[[:space:]]+)?[[:space:]]*"C"$' || true)
if [ -n "$cgo" ]; then
	echo "No cgo: the hub is a static Linux binary built from this source:"
	echo "$cgo"
	failed=1
fi

exit "$failed"
