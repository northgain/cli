#!/bin/sh
# Fails when Go code outside a seam's package names what that seam hides, or when any Go file uses cgo.
set -eu
cd "$(dirname "$0")/.."

# Only this checkout's own files: agent worktrees and other ignored trees are not ng's source.
sources() {
	git ls-files --cached --others --exclude-standard '*.go' | sed 's|^|./|'
}

failed=0

# cmd/ng wires the adapters in and the architecture test lists the packages, so there the package name alone is allowed.
harness=$(sources | grep -v '^\./internal/harness/claudecode/' | xargs grep -HniE 'claude|anthropic' |
	grep -vE '^\./cmd/ng/[^:]*:[0-9]+:[^"]*("github\.com/northgain/cli/internal/harness/claudecode"|claudecode\.[A-Za-z]+)[^"]*$' |
	grep -vE '^\./architecture_test\.go:[0-9]+:[^"]*"internal/harness/claudecode"[^"]*"?[^"]*$' || true)
if [ -n "$harness" ]; then
	echo "Only internal/harness/claudecode may name the harness:"
	echo "$harness"
	failed=1
fi

tracker=$(sources | grep -v '^\./internal/tracker/github/' | xargs grep -HniE 'api\.github\.com|graphql|sub_?issues|projects?v2|blocked_?by|issue_dependencies|linkedbranches|/issues|"gh", *"(api|issue|project)"' || true)
if [ -n "$tracker" ]; then
	echo "Only internal/tracker/github may name GitHub's issue, project or dependency APIs:"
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
