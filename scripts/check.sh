#!/bin/sh
# Every check CI runs. Run it with `mise run check`.
set -eu
cd "$(dirname "$0")/.."

go mod tidy -diff
go vet ./...
golangci-lint run ./...
./scripts/check-seams.sh
go test -race ./...
go build -o /dev/null ./cmd/ng
