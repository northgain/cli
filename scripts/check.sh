#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
	bold=$(printf '\033[1m') green=$(printf '\033[32m') red=$(printf '\033[31m') dim=$(printf '\033[2m') plain=$(printf '\033[0m')
else
	bold='' green='' red='' dim='' plain=''
fi

passed=0

step() {
	label=$1
	shift
	printf '%s▶ %s%s\n' "$bold" "$label" "$plain"
	if "$@"; then
		printf '%s  ✅ %s%s\n' "$green" "$label" "$plain"
		passed=$((passed + 1))
	else
		printf '\n%s❌ FAILED: %s%s\n' "$red$bold" "$label" "$plain"
		printf '%s   %s%s\n' "$dim" "$*" "$plain"
		exit 1
	fi
}

# Prints one aligned row for each package: status, time or cached, package.
tests() {
	status=$(mktemp)
	{
		go test -race -tags docker ./... 2>&1
		echo $? >"$status"
	} | awk -F '\t' -v green="$green" -v red="$red" -v dim="$dim" -v plain="$plain" '
		$1 ~ /^(ok|FAIL|\?) *$/ && NF >= 2 {
			result = $1; sub(/ +$/, "", result)
			took = $3
			color = green
			if (took == "(cached)") { took = "cached" }
			if (result == "?") { result = "-"; took = "no tests"; color = dim }
			if (result == "FAIL") { color = red }
			printf "  %s%-4s%s  %s%-8s%s  %s\n", color, result, plain, dim, took, plain, $2
			next
		}
		{ print }
	'
	code=$(cat "$status")
	rm -f "$status"
	return "$code"
}

step "go.mod is tidy" go mod tidy -diff
step "go vet" go vet -tags docker ./...
step "lint" golangci-lint run ./...
step "seams" ./scripts/check-seams.sh
step "every module has an ADR" ./scripts/check-adrs.sh
step "tests" tests
# The hub runs this same source as a static Linux binary.
step "static Linux build" env CGO_ENABLED=0 GOOS=linux go build -o /dev/null ./cmd/ng
step "build" go build -o /dev/null ./cmd/ng

printf '\n%s✅ All %d checks passed%s\n' "$green$bold" "$passed" "$plain"
