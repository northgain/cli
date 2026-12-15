#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

go mod tidy -diff
go vet -tags docker ./...
golangci-lint run ./...
./scripts/check-seams.sh
./scripts/check-adrs.sh
go test -race -tags docker ./...
# The hub runs this same source as a static Linux binary.
CGO_ENABLED=0 GOOS=linux go build -o /dev/null ./cmd/ng
go build -o /dev/null ./cmd/ng
