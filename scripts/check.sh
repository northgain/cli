#!/bin/sh
# Every check CI runs. A step that passes prints one line; its output is shown only when it fails.
set -eu
cd "$(dirname "$0")/.."

if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
	bold=$(printf '\033[1m') green=$(printf '\033[32m') red=$(printf '\033[31m') dim=$(printf '\033[2m') plain=$(printf '\033[0m')
	clear_line=$(printf '\r\033[K')
else
	bold='' green='' red='' dim='' plain='' clear_line=''
fi

output=$(mktemp)
trap 'rm -f "$output"' EXIT
passed=0

pass() {
	printf '%s%s✅ %s%s\n' "$clear_line" "$green" "$1" "$plain"
	passed=$((passed + 1))
}

fail() {
	printf '%s%s❌ %s%s\n\n' "$clear_line" "$red$bold" "$1" "$plain"
	cat "$output"
	printf '\n%s❌ FAILED: %s%s\n' "$red$bold" "$1" "$plain"
	exit 1
}

step() {
	label=$1
	shift
	# The waiting line is drawn over, so it is only worth printing where a line can be redrawn.
	[ -z "$clear_line" ] || printf '%s⏳ %s%s' "$dim" "$label" "$plain"
	if "$@" >"$output" 2>&1; then
		pass "$label"
	else
		fail "$label"
	fi
}

# Prints one aligned row for each package: status, time or cached, package.
tests() {
	module=$(go list -m)
	printf '\n%sTests%s\n' "$bold" "$plain"
	if go test -race -tags docker ./... >"$output" 2>&1; then
		awk -F '\t' -v module="$module" -v green="$green" -v dim="$dim" -v plain="$plain" '
			$1 ~ /^(ok|\?) *$/ && NF >= 2 {
				result = "ok"; took = $3; color = green
				if (took == "(cached)") { took = "cached" }
				if ($1 ~ /^\?/) { result = "-"; took = "no tests"; color = dim }
				package = $2
				if (package == module) { package = "." } else { sub("^" module "/", "", package) }
				printf "  %s%-2s%s  %s%-8s%s  %s\n", color, result, plain, dim, took, plain, package
				next
			}
			{ print }
		' "$output"
		pass "tests"
	else
		# Only the packages that failed are worth reading.
		grep -vE '^(ok|\?) *	' "$output" >"$output.failed" || true
		mv "$output.failed" "$output"
		fail "tests"
	fi
}

step "go.mod is tidy" go mod tidy -diff
step "go vet" go vet -tags docker ./...
step "lint" golangci-lint run ./...
step "seams" ./scripts/check-seams.sh
step "every module has an ADR" ./scripts/check-adrs.sh
# The hub runs this same source as a static Linux binary.
step "static Linux build" env CGO_ENABLED=0 GOOS=linux go build -o /dev/null ./cmd/ng
step "build" go build -o /dev/null ./cmd/ng
tests

printf '\n%s✅ All %d checks passed%s\n' "$green$bold" "$passed" "$plain"
