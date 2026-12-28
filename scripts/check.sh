#!/bin/sh
# Every check CI runs. A step prints one line; its output is shown only when it fails.
set -eu
cd "$(dirname "$0")/.."

if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
	bold=$(printf '\033[1m') green=$(printf '\033[32m') red=$(printf '\033[31m') dim=$(printf '\033[2m') plain=$(printf '\033[0m')
	clear_line=$(printf '\r\033[K')
else
	bold='' green='' red='' dim='' plain='' clear_line=''
fi

output=$(mktemp)
running=''
passed=0

cleanup() {
	# A step runs in the background so the spinner can turn; it must not outlive the script.
	[ -z "$running" ] || kill "$running" 2>/dev/null || true
	rm -f "$output" "$output.failed"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

frame() {
	case $(($1 % 10)) in
	0) printf '⠋' ;; 1) printf '⠙' ;; 2) printf '⠹' ;; 3) printf '⠸' ;; 4) printf '⠼' ;;
	5) printf '⠴' ;; 6) printf '⠦' ;; 7) printf '⠧' ;; 8) printf '⠇' ;; 9) printf '⠏' ;;
	esac
}

# Runs the command, with a spinner where a line can be redrawn, and leaves its output in $output.
run() {
	label=$1
	shift
	"$@" >"$output" 2>&1 &
	running=$!
	if [ -n "$clear_line" ]; then
		turn=0
		while kill -0 "$running" 2>/dev/null; do
			printf '%s%s%s %s%s' "$clear_line" "$dim" "$(frame "$turn")" "$label" "$plain"
			turn=$((turn + 1))
			sleep 0.1
		done
	fi
	status=0
	wait "$running" || status=$?
	running=''
	return "$status"
}

pass() {
	printf '%s%s✓%s %s\n' "$clear_line" "$green" "$plain" "$1"
	passed=$((passed + 1))
}

fail() {
	printf '%s%s✗ %s%s\n\n' "$clear_line" "$red" "$1" "$plain"
	cat "$output"
	printf '\n%s✗ FAILED: %s%s\n' "$red$bold" "$1" "$plain"
	exit 1
}

step() {
	if run "$@"; then
		pass "$1"
	else
		fail "$1"
	fi
}

tests() {
	tags=docker
	# Set only in an agent's sandbox, which has no Docker. CI never sets it, so CI runs every test.
	[ -z "${CHECK_WITHOUT_DOCKER:-}" ] || tags=''
	if run "tests" go test -race -tags "$tags" ./...; then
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
[ -n "$tags" ] || printf '%s- tests that need Docker: left to CI%s\n' "$dim" "$plain"

printf '\n%s✓ All %d checks passed%s\n' "$green$bold" "$passed" "$plain"
