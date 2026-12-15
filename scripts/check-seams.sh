#!/bin/sh
# Fails when Go code outside a seam's package names what that seam hides.
set -eu
cd "$(dirname "$0")/.."

failed=0

# cmd/ng wires the adapters in, so there the package name alone is allowed.
harness=$(find . -name '*.go' -not -path './internal/harness/claudecode/*' -exec grep -HniE 'claude|anthropic' {} + |
	grep -vE '^\./cmd/ng/[^:]*:[0-9]+:[^"]*("github\.com/northgain/cli/internal/harness/claudecode"|claudecode\.[A-Za-z]+)[^"]*$' || true)
if [ -n "$harness" ]; then
	echo "Only internal/harness/claudecode may name the harness:"
	echo "$harness"
	failed=1
fi

tracker=$(find . -name '*.go' -not -path './internal/tracker/github/*' -exec grep -HniE 'api\.github\.com|graphql|sub_?issues|projects?v2|blockedby|linkedbranches' {} + || true)
if [ -n "$tracker" ]; then
	echo "Only internal/tracker/github may name GitHub's issue, project or dependency APIs:"
	echo "$tracker"
	failed=1
fi

exit "$failed"
